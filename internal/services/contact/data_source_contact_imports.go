package contact

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

const (
	// defaultImportsLimit applies without a limit, so a refresh does not
	// read the account's whole import history.
	defaultImportsLimit = 100
	// maxImportsLimit bounds limit.
	maxImportsLimit = 1000
)

var (
	_ datasource.DataSource              = (*contactImportsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*contactImportsDataSource)(nil)
)

// NewContactImportsDataSource returns the resend_contact_imports data source.
func NewContactImportsDataSource() datasource.DataSource { return &contactImportsDataSource{} }

type contactImportsDataSource struct {
	client *clients.Clients
}

type contactImportsModel struct {
	Status  types.String         `tfsdk:"status"`
	Limit   types.Int64          `tfsdk:"limit"`
	Imports []contactImportModel `tfsdk:"imports"`
}

type contactImportModel struct {
	ID          types.String       `tfsdk:"id"`
	Status      types.String       `tfsdk:"status"`
	CreatedAt   types.String       `tfsdk:"created_at"`
	CompletedAt types.String       `tfsdk:"completed_at"`
	Counts      *importCountsModel `tfsdk:"counts"`
}

type importCountsModel struct {
	Total   types.Int64 `tfsdk:"total"`
	Created types.Int64 `tfsdk:"created"`
	Updated types.Int64 `tfsdk:"updated"`
	Skipped types.Int64 `tfsdk:"skipped"`
	Failed  types.Int64 `tfsdk:"failed"`
}

// importStatuses are the statuses of a contact import.
var importStatuses = []string{
	string(resend.ContactImportStatusQueued),
	string(resend.ContactImportStatusInProgress),
	string(resend.ContactImportStatusCompleted),
	string(resend.ContactImportStatusFailed),
}

func (d *contactImportsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_contact_imports"
}

func (d *contactImportsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	count := func(what string) schema.Int64Attribute {
		return schema.Int64Attribute{MarkdownDescription: what, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the account's newest contact imports, such as those the " +
			"`resend_contact_import` action starts, optionally of one status, one request per 100 imports.",
		Attributes: map[string]schema.Attribute{
			"status": schema.StringAttribute{
				MarkdownDescription: "Only list imports with this status: `queued`, `in_progress`, `completed` or " +
					"`failed`. Omit to list all.",
				Optional:   true,
				Validators: []validator.String{stringvalidator.OneOf(importStatuses...)},
			},
			"limit": schema.Int64Attribute{
				MarkdownDescription: "How many of the newest imports to read, 1 to 1000. Resend filters by " +
					"`status`, so with `status` set these are the newest imports of that status. Defaults to 100.",
				Optional:   true,
				Validators: []validator.Int64{int64validator.Between(1, maxImportsLimit)},
			},
			"imports": schema.ListNestedAttribute{
				MarkdownDescription: "The imports, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": schema.StringAttribute{MarkdownDescription: "The ID of the import.", Computed: true},
					"status": schema.StringAttribute{
						MarkdownDescription: "`queued`, `in_progress`, `completed` or `failed`.",
						Computed:            true,
					},
					"created_at": schema.StringAttribute{MarkdownDescription: "When the import was created, as the API returns it.", Computed: true},
					"completed_at": schema.StringAttribute{
						MarkdownDescription: "When the import finished, as the API returns it; null while it runs.",
						Computed:            true,
					},
					"counts": schema.SingleNestedAttribute{
						MarkdownDescription: "How many rows the import read and what became of them; null when " +
							"Resend reports none, as for an import still running.",
						Computed: true,
						Attributes: map[string]schema.Attribute{
							"total":   count("The rows read."),
							"created": count("The contacts created."),
							"updated": count("The existing contacts updated (with `on_conflict = \"upsert\"`)."),
							"skipped": count("The rows skipped, such as those for existing contacts with `on_conflict = \"skip\"`."),
							"failed":  count("The rows that could not be imported, such as those with an invalid email."),
						},
					},
				}},
			},
		},
	}
}

func (d *contactImportsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *contactImportsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config contactImportsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	limit := defaultImportsLimit
	if !config.Limit.IsNull() {
		limit = int(config.Limit.ValueInt64())
	}
	status := config.Status.ValueString()
	found, err := tfx.ListUpTo(ctx, limit, func(ctx context.Context, opts *resend.ListOptions) ([]resendx.ContactImport, bool, error) {
		return d.client.X.ListContactImports(ctx, status, opts)
	}, func(i resendx.ContactImport) string { return i.ID })
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing contact imports", err)
		return
	}
	config.Imports = []contactImportModel{}
	for _, i := range found {
		m := contactImportModel{
			ID:          types.StringValue(i.ID),
			Status:      types.StringValue(i.Status),
			CreatedAt:   types.StringValue(i.CreatedAt),
			CompletedAt: types.StringPointerValue(i.CompletedAt),
		}
		if c := i.Counts; c != nil {
			m.Counts = &importCountsModel{
				Total:   types.Int64Value(int64(c.Total)),
				Created: types.Int64Value(int64(c.Created)),
				Updated: types.Int64Value(int64(c.Updated)),
				Skipped: types.Int64Value(int64(c.Skipped)),
				Failed:  types.Int64Value(int64(c.Failed)),
			}
		}
		config.Imports = append(config.Imports, m)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
