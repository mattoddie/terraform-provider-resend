package automation

import (
	"context"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource              = (*runsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*runsDataSource)(nil)
)

// runStatuses are the statuses of an automation run.
var runStatuses = []string{
	resend.AutomationRunStatusRunning, resend.AutomationRunStatusCompleted,
	resend.AutomationRunStatusFailed, resend.AutomationRunStatusCancelled,
}

// NewAutomationRunsDataSource returns the resend_automation_runs data source.
func NewAutomationRunsDataSource() datasource.DataSource { return &runsDataSource{} }

type runsDataSource struct {
	client *clients.Clients
}

type runsDataSourceModel struct {
	AutomationID types.String `tfsdk:"automation_id"`
	Status       types.List   `tfsdk:"status"`
	Runs         types.List   `tfsdk:"runs"`
}

type runsItem struct {
	ID          types.String `tfsdk:"id"`
	Status      types.String `tfsdk:"status"`
	StartedAt   types.String `tfsdk:"started_at"`
	CompletedAt types.String `tfsdk:"completed_at"`
	CreatedAt   types.String `tfsdk:"created_at"`
}

var runsItemAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"status":       types.StringType,
	"started_at":   types.StringType,
	"completed_at": types.StringType,
	"created_at":   types.StringType,
}

func (d *runsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_automation_runs"
}

func (d *runsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists an automation's runs, newest first: one each time its trigger event " +
			"started it for a contact. Useful in a `check` block that warns about failed runs.",
		Attributes: map[string]schema.Attribute{
			"automation_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the automation whose runs to list.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"status": schema.ListAttribute{
				MarkdownDescription: "Only list runs with one of these statuses: `running`, `completed`, " +
					"`failed` or `cancelled`. Omit to list all.",
				ElementType: types.StringType,
				Optional:    true,
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.ValueStringsAre(stringvalidator.OneOf(runStatuses...)),
				},
			},
			"runs": schema.ListNestedAttribute{
				MarkdownDescription: "The runs, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": schema.StringAttribute{MarkdownDescription: "The ID of the run.", Computed: true},
					"status": schema.StringAttribute{
						MarkdownDescription: "The status: `running`, `completed`, `failed` or `cancelled`.",
						Computed:            true,
					},
					"started_at": schema.StringAttribute{
						MarkdownDescription: "When the run started, as the API returns it; null if it has not started.",
						Computed:            true,
					},
					"completed_at": schema.StringAttribute{
						MarkdownDescription: "When the run ended, as the API returns it; null while it runs.",
						Computed:            true,
					},
					"created_at": schema.StringAttribute{MarkdownDescription: "When the run was created, as the API returns it.", Computed: true},
				}},
			},
		},
	}
}

func (d *runsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *runsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config runsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var statuses []string
	resp.Diagnostics.Append(config.Status.ElementsAs(ctx, &statuses, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := config.AutomationID.ValueString()
	runs, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.AutomationRunListItem, bool, error) {
		resp, err := d.client.SDK.Automations.ListRunsWithContext(ctx, url.PathEscape(id), &resend.ListAutomationRunsOptions{
			Status: statuses, Limit: opts.Limit, After: opts.After, Before: opts.Before,
		})
		return resp.Data, resp.HasMore, err
	}, func(r resend.AutomationRunListItem) string { return r.Id })
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("automation_id"), "Automation not found",
				fmt.Sprintf("No Resend automation has the ID %q.", id))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Listing automation runs", err)
		return
	}
	items := []runsItem{}
	for _, r := range runs {
		items = append(items, runsItem{
			ID: types.StringValue(r.Id), Status: types.StringValue(r.Status),
			StartedAt: types.StringPointerValue(r.StartedAt), CompletedAt: types.StringPointerValue(r.CompletedAt),
			CreatedAt: types.StringValue(r.CreatedAt),
		})
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: runsItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	config.Runs = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
