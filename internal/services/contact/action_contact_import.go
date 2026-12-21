package contact

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/actionvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ action.Action                     = (*importAction)(nil)
	_ action.ActionWithConfigure        = (*importAction)(nil)
	_ action.ActionWithConfigValidators = (*importAction)(nil)
)

// Import polling interval and timeout; tests shorten both (see export_test.go).
var (
	importPollInterval = 5 * time.Second
	importTimeout      = 30 * time.Minute
)

// maxCSVBytes is Resend's limit on an imported CSV file, 50 MB.
const maxCSVBytes = 50 * 1024 * 1024

// NewContactImportAction returns the resend_contact_import action.
func NewContactImportAction() action.Action { return &importAction{} }

type importAction struct {
	client *clients.Clients
}

type importActionModel struct {
	CSV        types.String       `tfsdk:"csv"`
	CSVFile    types.String       `tfsdk:"csv_file"`
	ColumnMap  map[string]string  `tfsdk:"column_map"`
	OnConflict types.String       `tfsdk:"on_conflict"`
	SegmentIDs []string           `tfsdk:"segment_ids"`
	Topics     []importTopicModel `tfsdk:"topics"`
}

type importTopicModel struct {
	ID           string `tfsdk:"id"`
	Subscription string `tfsdk:"subscription"`
}

func (a *importAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_contact_import"
}

func (a *importAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Imports contacts from a CSV file (at most 50 MB), optionally adding them to " +
			"segments and subscribing them to topics, and waits for the import to finish, polling every 5 " +
			"seconds for at most 30 minutes. It reports how many contacts were created, updated, skipped and " +
			"failed. Imported contacts are not managed by Terraform. Set exactly one of `csv` and " +
			"`csv_file`; the first row names the columns. The `resend_contact_imports` data source lists " +
			"past imports.",
		Attributes: map[string]schema.Attribute{
			"csv": schema.StringAttribute{
				MarkdownDescription: "The CSV content. Exactly one of `csv` and `csv_file` must be set.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"csv_file": schema.StringAttribute{
				MarkdownDescription: "The path of a CSV file, read when the action runs. Exactly one of `csv` and " +
					"`csv_file` must be set.",
				Optional:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"column_map": schema.MapAttribute{
				MarkdownDescription: "Maps contact fields (`email`, `first_name`, `last_name`, " +
					"`unsubscribed`) to CSV column names, such as `{ email = \"Email\", first_name = \"First " +
					"Name\" }`. Without it, Resend matches columns named after the fields.",
				Optional:    true,
				ElementType: types.StringType,
			},
			"on_conflict": schema.StringAttribute{
				MarkdownDescription: "What to do with a row whose email already belongs to a contact: `skip` it " +
					"(the default) or `upsert` (update the contact).",
				Optional:   true,
				Validators: []validator.String{stringvalidator.OneOf("upsert", "skip")},
			},
			"segment_ids": schema.ListAttribute{
				MarkdownDescription: "The IDs of segments to add the imported contacts to.",
				Optional:            true,
				ElementType:         types.StringType,
			},
			"topics": schema.ListNestedAttribute{
				MarkdownDescription: "Topic subscriptions to give the imported contacts.",
				Optional:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": schema.StringAttribute{
						MarkdownDescription: "The ID of the topic.",
						Required:            true,
					},
					"subscription": schema.StringAttribute{
						MarkdownDescription: "`opt_in` (subscribed) or `opt_out` (not subscribed).",
						Required:            true,
						Validators:          []validator.String{stringvalidator.OneOf("opt_in", "opt_out")},
					},
				}},
			},
		},
	}
}

func (a *importAction) ConfigValidators(context.Context) []action.ConfigValidator {
	return []action.ConfigValidator{
		actionvalidator.ExactlyOneOf(path.MatchRoot("csv"), path.MatchRoot("csv_file")),
	}
}

func (a *importAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *importAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	resp.Diagnostics.Append(tfx.RevalidateAction(ctx, a, req.Config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var config importActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Always send on_conflict so the documented default holds whatever Resend's is.
	onConflict := "skip"
	if !config.OnConflict.IsNull() {
		onConflict = config.OnConflict.ValueString()
	}
	params := &resend.CreateContactImportRequest{OnConflict: onConflict}
	if config.CSVFile.IsNull() {
		params.File = []byte(config.CSV.ValueString())
	} else {
		file := config.CSVFile.ValueString()
		// Check the size first, so a path to a large file of the wrong kind
		// fails clearly instead of being read into memory and uploaded.
		info, err := os.Stat(file)
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("csv_file"), "Reading the CSV file", err.Error())
			return
		}
		if !info.Mode().IsRegular() || info.Size() > maxCSVBytes {
			resp.Diagnostics.AddAttributeError(path.Root("csv_file"), "Reading the CSV file",
				fmt.Sprintf("%s must be a regular file of at most 50 MB; it is %d bytes.", file, info.Size()))
			return
		}
		data, err := os.ReadFile(file) //nolint:gosec // G304: csv_file is a path the practitioner chose to read
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("csv_file"), "Reading the CSV file", err.Error())
			return
		}
		params.File, params.Filename = data, filepath.Base(file)
	}
	if len(config.ColumnMap) > 0 {
		params.ColumnMap = map[string]any{}
		for k, v := range config.ColumnMap {
			params.ColumnMap[k] = v
		}
	}
	for _, id := range config.SegmentIDs {
		params.Segments = append(params.Segments, resend.ContactImportSegment{Id: id})
	}
	for _, t := range config.Topics {
		params.Topics = append(params.Topics, resend.TopicSubscriptionUpdate{Id: t.ID, Subscription: t.Subscription})
	}

	created, err := a.client.SDK.Contacts.Imports.CreateWithContext(ctx, params)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Creating contact import", err)
		return
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf("Contact import %s started", created.Id)})
	a.wait(ctx, created.Id, resp)
}

// wait polls the import until it is no longer queued or in progress, and
// reports the outcome.
func (a *importAction) wait(ctx context.Context, id string, resp *action.InvokeResponse) {
	deadline := time.Now().Add(importTimeout)
	last := resend.ContactImportStatus("")
	for {
		imp, err := a.client.SDK.Contacts.Imports.GetWithContext(ctx, url.PathEscape(id))
		if err != nil {
			summary, detail := resendx.Describe(err)
			resp.Diagnostics.AddError("Reading contact import "+id+": "+summary,
				detail+"\n\nThe provider stopped waiting, but the import goes on in Resend; check it there.")
			return
		}
		switch imp.Status {
		case resend.ContactImportStatusCompleted:
			resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf("Contact import %s completed: %s", id, describeCounts(imp.Counts))})
			return
		case resend.ContactImportStatusFailed:
			resp.Diagnostics.AddError("Contact import failed",
				fmt.Sprintf("Resend reports contact import %s as failed (%s).", id, describeCounts(imp.Counts)))
			return
		case resend.ContactImportStatusQueued, resend.ContactImportStatusInProgress, "processing":
		default:
			resp.Diagnostics.AddWarning("Unknown contact import status",
				fmt.Sprintf("Resend reports contact import %s as %q, which the provider does not know; it stopped waiting (%s).",
					id, imp.Status, describeCounts(imp.Counts)))
			return
		}
		if imp.Status != last {
			resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf("Contact import %s is %s", id, imp.Status)})
			last = imp.Status
		}
		if time.Now().After(deadline) {
			resp.Diagnostics.AddError("Contact import still running",
				fmt.Sprintf("Contact import %s is still %s after %s. It goes on in Resend; check it there.", id, imp.Status, importTimeout))
			return
		}
		select {
		case <-ctx.Done():
			resp.Diagnostics.AddError("Contact import not followed to the end",
				fmt.Sprintf("Stopped waiting for contact import %s (%v). It goes on in Resend; check it there.", id, ctx.Err()))
			return
		case <-time.After(importPollInterval):
		}
	}
}

// describeCounts summarises an import's counts.
func describeCounts(c *resend.ContactImportCounts) string {
	if c == nil {
		return "no counts reported"
	}
	return fmt.Sprintf("%d rows: %d created, %d updated, %d skipped, %d failed", c.Total, c.Created, c.Updated, c.Skipped, c.Failed)
}
