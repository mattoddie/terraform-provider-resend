package domain

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// forgeDisableWarning is the warning destroying resend_domain_forge gives.
const forgeDisableWarning = "Resend Forge cannot be disabled through the API; it remains enabled for this domain"

// forgeLabel matches a Forge return-path label as the API accepts it, in
// lower case: a letter first, a letter or digit last, at most 63 characters.
var forgeLabel = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)

var (
	_ resource.Resource              = (*domainForgeResource)(nil)
	_ resource.ResourceWithConfigure = (*domainForgeResource)(nil)
)

// NewDomainForgeResource returns the resend_domain_forge resource.
func NewDomainForgeResource() resource.Resource { return &domainForgeResource{} }

type domainForgeResource struct {
	client *clients.Clients
}

type domainForgeModel struct {
	ID               types.String `tfsdk:"id"`
	DomainID         types.String `tfsdk:"domain_id"`
	CustomReturnPath types.String `tfsdk:"custom_return_path"`
	Records          types.Map    `tfsdk:"records"`
}

// setRecords sets records from the domain's records, keyed as resend_domain
// keys them.
func (m *domainForgeModel) setRecords(d resend.Domain) diag.Diagnostics {
	var diags diag.Diagnostics
	m.Records, diags = recordsValue(KeyRecords(d.Records))
	return diags
}

func (r *domainForgeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_forge"
}

func (r *domainForgeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Enables Resend Forge on a domain, moving sending (via a return-path `CNAME` " +
			"record) and receiving (via a new `MX` value) onto Forge. Publish the records in `records`, then " +
			"verify them with `resend_domain_verification` or the `resend_domain_verify` action, setting " +
			"`scope = [\"forge\"]` as Resend recommends, so that only the Forge records are checked; email " +
			"flows over the current records until then. Until the Forge records are verified they are " +
			"`pending` and a verified domain's `status` is `partially_verified`. Forge cannot be disabled through the API: destroying this resource only " +
			"removes it from state, with a warning. Domains on a dedicated IP or with legacy DKIM cannot use " +
			"Forge.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the domain; the same as `domain_id`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"domain_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the domain to enable Forge on, usually `resend_domain.<name>.id`. " +
					"Changing it forces a new resource (Forge stays enabled on the previous domain).",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"custom_return_path": schema.StringAttribute{
				MarkdownDescription: "The subdomain label of the Forge return path: `forge` gives a `CNAME` " +
					"at `forge.<domain>`. Lower-case letters, digits and hyphens, starting with a letter and " +
					"ending with a letter or digit, at most 63 characters; it must differ from the current " +
					"return path and name a host without DNS records. When omitted, Resend picks a free " +
					"label. Resend never returns it, so changing it forces a new resource, which cannot " +
					"change the label already set. Ignored for receive-only domains.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(forgeLabel, "must be a lower-case DNS label of at most 63 characters"),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"records": schema.MapNestedAttribute{
				MarkdownDescription: "Every DNS record of the domain once Forge is enabled, keyed as in " +
					"`resend_domain`: the Forge return-path `CNAME` is `spf_cname`, and a receiving domain's " +
					"`receiving_mx` has the new Forge value, replacing your current `MX` record. Refreshed " +
					"on every read. `resend_domain` shows `spf_cname` in `extra_records`.",
				Computed:     true,
				NestedObject: schema.NestedAttributeObject{Attributes: recordAttributes()},
			},
		},
	}
}

func (r *domainForgeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (r *domainForgeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainForgeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := plan.DomainID.ValueString()
	enabled, err := r.client.SDK.DomainForge.EnableWithContext(ctx, url.PathEscape(id), &resend.EnableDomainForgeRequest{
		CustomReturnPath: plan.CustomReturnPath.ValueString(),
	})
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Enabling Forge", err)
		return
	}

	// Forge is enabled from here on, so state is always saved.
	state := plan
	state.ID = types.StringValue(id)
	defer func() { resp.Diagnostics.Append(resp.State.Set(ctx, &state)...) }()

	d, err := r.client.SDK.Domains.GetWithContext(ctx, url.PathEscape(id))
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading the domain after enabling Forge", err)
		d = enabled // The enable response is the full domain too.
	}
	resp.Diagnostics.Append(state.setRecords(d)...)
	warnOnForgeLabel(&resp.Diagnostics, plan.CustomReturnPath, d)
}

// warnOnForgeLabel warns when the domain's Forge return-path record is not at
// the configured label. Enabling Forge again keeps the label Resend set the
// first time, so a new custom_return_path (or one set after enabling Forge
// without it) does not take effect.
func warnOnForgeLabel(diags *diag.Diagnostics, label types.String, d resend.Domain) {
	if label.IsNull() || label.IsUnknown() {
		return
	}
	want := label.ValueString()
	for _, rec := range d.Records {
		if rec.Record != resend.RecordTypeSPF || rec.Type != "CNAME" {
			continue
		}
		if rec.Name == want || strings.HasPrefix(rec.Name, want+".") {
			return
		}
		diags.AddAttributeWarning(path.Root("custom_return_path"), "Forge kept its earlier return path",
			fmt.Sprintf("Forge was already enabled on domain %s with the return path %q, and Resend cannot change it, "+
				"so it kept that label instead of %q. Publish the spf_cname record in records as it is, and set "+
				"custom_return_path to %q (or remove it) to match.", d.Name, rec.Name, want, rec.Name))
		return
	}
}

// Read checks that the domain still exists and refreshes its records. The
// API does not say whether Forge is enabled.
func (r *domainForgeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainForgeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, err := r.client.SDK.Domains.GetWithContext(ctx, url.PathEscape(state.DomainID.ValueString()))
	if resendx.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading domain", err)
		return
	}
	resp.Diagnostics.Append(state.setRecords(d)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is never called: every argument forces replacement.
func (r *domainForgeResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
}

// Delete removes the resource from state with a warning: Forge cannot be
// disabled.
func (r *domainForgeResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning(forgeDisableWarning,
		"Removing resend_domain_forge only removes it from Terraform state. Forge stays enabled on the domain, "+
			"and its records are still needed.")
}
