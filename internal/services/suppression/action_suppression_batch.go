package suppression

import (
	"context"
	"fmt"
	"regexp"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/actionvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ action.Action                     = (*batchAddAction)(nil)
	_ action.ActionWithConfigure        = (*batchAddAction)(nil)
	_ action.Action                     = (*batchRemoveAction)(nil)
	_ action.ActionWithConfigure        = (*batchRemoveAction)(nil)
	_ action.ActionWithConfigValidators = (*batchRemoveAction)(nil)
)

// batchSize is the most entries one batch request takes.
const batchSize = 100

// uuidPattern matches a suppression ID.
var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// emailsAttribute is a set of email addresses, described by description.
func emailsAttribute(description string, required bool) schema.SetAttribute {
	return schema.SetAttribute{
		MarkdownDescription: description,
		Required:            required,
		Optional:            !required,
		ElementType:         types.StringType,
		Validators: []validator.Set{
			setvalidator.SizeAtLeast(1),
			setvalidator.ValueStringsAre(stringvalidator.RegexMatches(regexp.MustCompile(emailPattern), "must be an email address")),
		},
	}
}

// chunks splits a set's values, sorted, into requests of at most batchSize.
func chunks(ctx context.Context, set types.Set) ([][]string, error) {
	var all []string
	if d := set.ElementsAs(ctx, &all, false); d.HasError() {
		return nil, fmt.Errorf("reading the set: %v", d)
	}
	slices.Sort(all)
	return slices.Collect(slices.Chunk(all, batchSize)), nil
}

// requests describes how many requests n batches take.
func requests(n int) string {
	if n == 1 {
		return "1 request"
	}
	return fmt.Sprintf("%d requests", n)
}

// NewSuppressionBatchAddAction returns the resend_suppression_batch_add
// action.
func NewSuppressionBatchAddAction() action.Action { return &batchAddAction{} }

type batchAddAction struct {
	client *clients.Clients
}

type batchAddModel struct {
	Emails types.Set `tfsdk:"emails"`
}

func (a *batchAddAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_suppression_batch_add"
}

func (a *batchAddAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Suppresses many email addresses at once, so Resend stops sending to them, in " +
			"requests of up to 100. Addresses already suppressed are left as they are, so running it again is " +
			"harmless. The suppressions are not managed by Terraform; use `resend_suppression` for addresses " +
			"Terraform should own.",
		Attributes: map[string]schema.Attribute{
			"emails": emailsAttribute("The addresses to suppress; Resend trims and lower-cases them. Any number: "+
				"the action sends them 100 per request, and a failed request stops it, leaving the earlier ones "+
				"suppressed.", true),
		},
	}
}

func (a *batchAddAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *batchAddAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	resp.Diagnostics.Append(tfx.RevalidateAction(ctx, a, req.Config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var config batchAddModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	batches, err := chunks(ctx, config.Emails)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("emails"), "Reading the addresses", err.Error())
		return
	}
	done := 0
	for i, emails := range batches {
		if _, err := a.client.SDK.Suppressions.Batch.AddWithContext(ctx, &resend.BatchAddSuppressionsRequest{Emails: emails}); err != nil {
			tfx.AddError(&resp.Diagnostics, fmt.Sprintf("Suppressing addresses (request %d of %d; %d addresses suppressed before it)", i+1, len(batches), done), err)
			return
		}
		done += len(emails)
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf("Suppressed %d addresses in %s", done, requests(len(batches)))})
}

// NewSuppressionBatchRemoveAction returns the resend_suppression_batch_remove
// action.
func NewSuppressionBatchRemoveAction() action.Action { return &batchRemoveAction{} }

type batchRemoveAction struct {
	client *clients.Clients
}

type batchRemoveModel struct {
	Emails types.Set `tfsdk:"emails"`
	IDs    types.Set `tfsdk:"ids"`
}

func (a *batchRemoveAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_suppression_batch_remove"
}

func (a *batchRemoveAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Removes many suppressions at once, by email address or by suppression ID, in " +
			"requests of up to 100, so Resend can send to those addresses again. Entries that are not " +
			"suppressed are skipped, not an error, and the action reports how many were removed. A " +
			"suppression Terraform manages as a `resend_suppression` is added again by the next apply. Set " +
			"exactly one of `emails` and `ids`.",
		Attributes: map[string]schema.Attribute{
			"emails": emailsAttribute("The suppressed addresses to remove, ignoring case. Any number: the "+
				"action sends them 100 per request, and a failed request stops it, leaving the earlier ones "+
				"removed. Exactly one of `emails` and `ids` must be set.", false),
			"ids": schema.SetAttribute{
				MarkdownDescription: "The IDs of the suppressions to remove, as UUIDs. Sent 100 per request, like " +
					"`emails`. Exactly one of `emails` and `ids` must be set.",
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(uuidPattern, "must be a suppression ID (a UUID)")),
				},
			},
		},
	}
}

func (a *batchRemoveAction) ConfigValidators(context.Context) []action.ConfigValidator {
	return []action.ConfigValidator{
		actionvalidator.ExactlyOneOf(path.MatchRoot("emails"), path.MatchRoot("ids")),
	}
}

func (a *batchRemoveAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *batchRemoveAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	resp.Diagnostics.Append(tfx.RevalidateAction(ctx, a, req.Config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var config batchRemoveModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	byID := !config.IDs.IsNull()
	set, attr := config.Emails, "emails"
	if byID {
		set, attr = config.IDs, "ids"
	}
	batches, err := chunks(ctx, set)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root(attr), "Reading the entries", err.Error())
		return
	}
	given, removed := 0, 0
	for i, keys := range batches {
		body := &resend.BatchRemoveSuppressionsRequest{Emails: keys}
		if byID {
			body = &resend.BatchRemoveSuppressionsRequest{Ids: keys}
		}
		out, err := a.client.SDK.Suppressions.Batch.RemoveWithContext(ctx, body)
		if err != nil {
			tfx.AddError(&resp.Diagnostics, fmt.Sprintf("Removing suppressions (request %d of %d; %d removed before it)", i+1, len(batches), removed), err)
			return
		}
		given += len(keys)
		for _, d := range out.Data {
			if d.Deleted {
				removed++
			}
		}
	}
	msg := fmt.Sprintf("Removed %d suppressions in %s", removed, requests(len(batches)))
	if skipped := given - removed; skipped > 0 {
		msg += fmt.Sprintf("; %d of the %d %s given were not suppressed", skipped, given, attr)
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: msg})
}
