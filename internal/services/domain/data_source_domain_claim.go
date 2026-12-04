package domain

import (
	"context"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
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
	_ datasource.DataSource                     = (*domainClaimDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*domainClaimDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*domainClaimDataSource)(nil)
)

// NewDomainClaimDataSource returns the resend_domain_claim data source.
func NewDomainClaimDataSource() datasource.DataSource { return &domainClaimDataSource{} }

type domainClaimDataSource struct {
	client *clients.Clients
}

type domainClaimDataSourceModel struct {
	DomainID      types.String `tfsdk:"domain_id"`
	Name          types.String `tfsdk:"name"`
	ID            types.String `tfsdk:"id"`
	Status        types.String `tfsdk:"status"`
	Region        types.String `tfsdk:"region"`
	Record        types.Object `tfsdk:"record"`
	BlockedReason types.String `tfsdk:"blocked_reason"`
	FailureReason types.String `tfsdk:"failure_reason"`
	CreatedAt     types.String `tfsdk:"created_at"`
	ExpiresAt     types.String `tfsdk:"expires_at"`
}

// claimRecordAttrTypes is the object type of a claim's ownership record.
var claimRecordAttrTypes = map[string]attr.Type{
	"type":  types.StringType,
	"name":  types.StringType,
	"value": types.StringType,
	"ttl":   types.StringType,
}

func (d *domainClaimDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_claim"
}

func (d *domainClaimDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.Attribute {
		return schema.StringAttribute{MarkdownDescription: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the latest claim for a domain, such as one the `resend_domain_claim` action " +
			"started, to follow its status and get the `TXT` ownership record to publish. Look it up by the " +
			"placeholder domain the claim created, by `domain_id` or by `name`; set exactly one. Each read " +
			"returns the claim's status at that moment.",
		Attributes: map[string]schema.Attribute{
			"domain_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the placeholder domain the claim created. Exactly one of " +
					"`domain_id` and `name` must be set.",
				Optional:   true,
				Computed:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the claimed domain, in any case; the placeholder domain is " +
					"found by listing the team's domains. Exactly one of `domain_id` and `name` must be set.",
				Optional:   true,
				Computed:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"id": str("The ID of the claim."),
			"status": str("The status of the claim: `pending` while Resend verifies the ownership record, " +
				"`verified` or `completed` once it has gone through, or `blocked`, `expired`, `superseded`, " +
				"`canceled` or `failed` when it will not."),
			"region": str("The region the claimed domain sends from, for example `us-east-1`."),
			"record": schema.SingleNestedAttribute{
				MarkdownDescription: "The `TXT` record that proves ownership of the domain, to publish with " +
					"your DNS provider; null if Resend's response leaves it out.",
				Computed: true,
				Attributes: map[string]schema.Attribute{
					"type":  str("The DNS record type, `TXT`."),
					"name":  str("The host name of the record."),
					"value": str("The value of the record."),
					"ttl":   str("The time to live Resend suggests, for example `Auto`."),
				},
			},
			"blocked_reason": str("Why the claim is blocked, for example `grace_period`, " +
				"`recent_owner_activity` or `pending_scheduled_emails`; null otherwise."),
			"failure_reason": str("Why the claim failed; null otherwise."),
			"created_at":     str("When the claim was created, as the API returns it."),
			"expires_at": str("When the claim expires if its ownership record is not verified by then, as " +
				"the API returns it."),
		},
	}
}

func (d *domainClaimDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("domain_id"), path.MatchRoot("name")),
	}
}

func (d *domainClaimDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *domainClaimDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config domainClaimDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := config.DomainID.ValueString()
	if config.DomainID.IsNull() {
		found, ok, err := findDomainByName(ctx, d.client.X, config.Name.ValueString())
		if err != nil {
			tfx.AddError(&resp.Diagnostics, "Looking up domain", err)
			return
		}
		if !ok {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Domain not found",
				fmt.Sprintf("No Resend domain is named %q, so there is no claim for it.", config.Name.ValueString()))
			return
		}
		id = found.Id
	}
	claim, err := d.client.SDK.DomainClaims.GetWithContext(ctx, url.PathEscape(id))
	if resendx.IsNotFound(err) {
		at := path.Root("domain_id")
		if config.DomainID.IsNull() {
			at = path.Root("name")
		}
		resp.Diagnostics.AddAttributeError(at, "Domain claim not found",
			fmt.Sprintf("Resend has no claim for the domain with the ID %q.", id))
		return
	}
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading domain claim", err)
		return
	}

	state := domainClaimDataSourceModel{
		DomainID:      types.StringValue(id),
		Name:          config.Name, // Keeps the configured spelling.
		ID:            types.StringValue(claim.Id),
		Status:        types.StringValue(claim.Status),
		Region:        tfx.StringOrNull(claim.Region),
		Record:        claimRecordValue(claim.Record),
		BlockedReason: tfx.StringOrNull(claim.BlockedReason),
		FailureReason: tfx.StringOrNull(claim.FailureReason),
		CreatedAt:     tfx.StringOrNull(claim.CreatedAt),
		ExpiresAt:     tfx.StringOrNull(claim.ExpiresAt),
	}
	if claim.DomainId != "" {
		state.DomainID = types.StringValue(claim.DomainId)
	}
	if state.Name.IsNull() {
		state.Name = types.StringValue(claim.Name)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// claimRecordValue converts a claim's ownership record to an object value,
// null when the response has none.
func claimRecordValue(r *resend.DomainClaimRecord) types.Object {
	if r == nil {
		return types.ObjectNull(claimRecordAttrTypes)
	}
	return types.ObjectValueMust(claimRecordAttrTypes, map[string]attr.Value{
		"type":  types.StringValue(r.Type),
		"name":  types.StringValue(r.Name),
		"value": types.StringValue(r.Value),
		"ttl":   types.StringValue(r.Ttl),
	})
}
