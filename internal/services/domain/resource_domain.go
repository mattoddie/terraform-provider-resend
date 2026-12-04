package domain

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ resource.Resource                     = (*domainResource)(nil)
	_ resource.ResourceWithConfigure        = (*domainResource)(nil)
	_ resource.ResourceWithImportState      = (*domainResource)(nil)
	_ resource.ResourceWithIdentity         = (*domainResource)(nil)
	_ resource.ResourceWithModifyPlan       = (*domainResource)(nil)
	_ resource.ResourceWithConfigValidators = (*domainResource)(nil)
)

// NewDomainResource returns the resend_domain resource.
func NewDomainResource() resource.Resource { return &domainResource{} }

type domainResource struct {
	client *clients.Clients
}

type domainModel struct {
	ID                types.String            `tfsdk:"id"`
	Name              tfx.LowercaseEqualValue `tfsdk:"name"`
	Region            types.String            `tfsdk:"region"`
	CustomReturnPath  types.String            `tfsdk:"custom_return_path"`
	TLS               types.String            `tfsdk:"tls"`
	OpenTracking      types.Bool              `tfsdk:"open_tracking"`
	ClickTracking     types.Bool              `tfsdk:"click_tracking"`
	TrackingSubdomain tfx.LowercaseEqualValue `tfsdk:"tracking_subdomain"`
	Capabilities      types.Object            `tfsdk:"capabilities"`
	Status            types.String            `tfsdk:"status"`
	DNSProvider       types.String            `tfsdk:"dns_provider"`
	CreatedAt         types.String            `tfsdk:"created_at"`
	Records           types.Map               `tfsdk:"records"`
	ExtraRecords      types.Map               `tfsdk:"extra_records"`
}

// setFromAPI copies the attributes the API returns for a domain. tls,
// custom_return_path and dns_provider are not among them, and records are set
// by setRecords.
func (m *domainModel) setFromAPI(d resend.Domain) {
	m.ID = types.StringValue(d.Id)
	m.Name = tfx.NewLowercaseEqualValue(d.Name)
	m.Region = types.StringValue(d.Region)
	m.Status = types.StringValue(d.Status)
	m.CreatedAt = types.StringValue(d.CreatedAt)
	m.OpenTracking = types.BoolValue(d.OpenTracking)
	m.ClickTracking = types.BoolValue(d.ClickTracking)
	m.TrackingSubdomain = tfx.NewLowercaseEqualNull()
	if d.TrackingSubdomain != "" {
		m.TrackingSubdomain = tfx.NewLowercaseEqualValue(d.TrackingSubdomain)
	}
	m.Capabilities = capabilitiesValue(d.Capabilities)
}

// setTracking sets open_tracking and click_tracking from a GET response. A
// flag the response leaves out keeps prior (the plan, or state on refresh),
// or is null when prior is unknown or null (after import), rather than
// reading as false and showing a change that was never made.
func (m *domainModel) setTracking(d resendx.Domain, priorOpen, priorClick types.Bool) {
	m.OpenTracking = trackingValue(d.OpenTracking, priorOpen)
	m.ClickTracking = trackingValue(d.ClickTracking, priorClick)
}

func trackingValue(got *bool, prior types.Bool) types.Bool {
	if got != nil {
		return types.BoolValue(*got)
	}
	if prior.IsUnknown() {
		return types.BoolNull()
	}
	return prior
}

// setRecords sets records and extra_records from the API's records.
//
// When planned holds known keys (Create, and Update after a change to
// capabilities or tracking_subdomain), records gets exactly those keys; a
// missing planned key is an error, as Terraform would otherwise fail with an
// unexplained inconsistent result.
//
// Otherwise (Read, import, the list resource) the keys follow from the
// domain's settings, and a missing expected key is only a warning: an error
// would block every refresh, plan and destroy until a provider fix.
func (m *domainModel) setRecords(apiRecords []resend.Record, planned types.Map) diag.Diagnostics {
	keyed := KeyRecords(apiRecords)
	promised := !planned.IsNull() && !planned.IsUnknown()
	var keys []string
	if promised {
		keys = slices.Sorted(maps.Keys(planned.Elements()))
	} else {
		sending, receiving, _ := capabilityFlags(m.Capabilities)
		keys = plannedKeys(sending, receiving, m.TrackingSubdomain.ValueString(), slices.Collect(maps.Keys(keyed)))
	}
	records, extra, missing := splitRecords(keyed, keys)

	var diags diag.Diagnostics
	if len(missing) > 0 {
		summary := "Resend did not return the expected DNS records"
		detail := fmt.Sprintf("The provider expected the records %s for domain %s, but Resend returned no record for %s. "+
			"The provider's record-key rules no longer match the Resend API; please report this at "+
			"https://github.com/mattoddie/terraform-provider-resend/issues.",
			strings.Join(keys, ", "), m.Name.ValueString(), strings.Join(missing, ", "))
		if promised {
			diags.AddError(summary, detail+" The domain itself was saved to state.")
		} else {
			diags.AddWarning(summary, detail+" The missing keys are left out of records.")
		}
	}
	var d diag.Diagnostics
	m.Records, d = recordsValue(records)
	diags.Append(d...)
	m.ExtraRecords, d = recordsValue(extra)
	diags.Append(d...)
	return diags
}

func (r *domainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain"
}

func (r *domainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Manages a Resend domain or subdomain you send email from, receive email at, or " +
			"both. Publish the DNS records in `records` with your DNS provider, then use " +
			"`resend_domain_verification` to wait for Resend to verify them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the domain, assigned by Resend.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The domain name, for example `mail.example.com`. Resend stores it in " +
					"lower case; a change of case alone is not a change. Changing it forces a new domain.",
				Required:   true,
				CustomType: tfx.LowercaseEqualType{},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIf(requiresReplaceUnlessCaseOnly,
						"Changing the name, other than its case, forces a new domain.",
						"Changing the name, other than its case, forces a new domain."),
				},
			},
			"region": schema.StringAttribute{
				MarkdownDescription: "The region Resend sends this domain's email from: `us-east-1`, " +
					"`eu-west-1`, `sa-east-1` or `ap-northeast-1`. The API default is `us-east-1`. Changing " +
					"a configured value forces a new domain; removing it keeps the current region.",
				Optional:   true,
				Computed:   true,
				Validators: regionValidators(),
				PlanModifiers: []planmodifier.String{
					tfx.UseNonNullStateForUnknownString(),
					stringplanmodifier.RequiresReplaceIfConfigured(),
				},
			},
			"custom_return_path": schema.StringAttribute{
				MarkdownDescription: "The subdomain used for the Return-Path address: `outbound` gives " +
					"`outbound.<name>`, where the `spf_mx` and `spf_txt` records go. The API default is " +
					"`send`. Resend never returns it, so changes outside Terraform go undetected and it is " +
					"null after import. Changing a configured value forces a new domain; setting it when " +
					"null (after import) only records it in state. Sent in lower case; a change of case " +
					"alone is recorded in state only.",
				Optional:   true,
				Computed:   true,
				Validators: returnPathValidators(),
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIf(requiresReplaceUnlessStateNullOrCaseOnly,
						"Changing a known value, other than by case, forces a new domain.",
						"Changing a known value, other than by case, forces a new domain."),
				},
			},
			"tls": schema.StringAttribute{
				MarkdownDescription: "How Resend delivers this domain's email: `opportunistic` (the API " +
					"default) uses TLS when the receiving server supports it and sends unencrypted " +
					"otherwise; `enforced` sends only over TLS. Updated in place. The API never returns it, " +
					"so changes outside Terraform go undetected, and it is null after import until " +
					"configured.",
				Optional:      true,
				Computed:      true,
				Validators:    []validator.String{stringvalidator.OneOf(tlsOptions...)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"open_tracking": schema.BoolAttribute{
				MarkdownDescription: "Whether Resend tracks opens of emails from this domain. The API " +
					"default is `false`. Updated in place; removing it keeps the current setting. If " +
					"Resend's response leaves it out, the known value is kept (null after import).",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"click_tracking": schema.BoolAttribute{
				MarkdownDescription: "Whether Resend tracks clicks on links in HTML emails from this domain. " +
					"The API default is `false`. Updated in place; removing it keeps the current setting. If " +
					"Resend's response leaves it out, the known value is kept (null after import).",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"tracking_subdomain": schema.StringAttribute{
				MarkdownDescription: "The subdomain of `name` that serves open and click tracking links, for " +
					"example `links`. Setting it adds the `tracking` record to `records`. Resend stores it in " +
					"lower case; a change of case alone is not a change. Changing it is done in place. Once " +
					"set, Resend does not let it be removed, so removing it from the configuration is an error " +
					"at plan time; to remove it, destroy the domain and create it again.",
				Optional:   true,
				CustomType: tfx.LowercaseEqualType{},
				Validators: trackingSubdomainValidators(),
			},
			"capabilities": schema.SingleNestedAttribute{
				MarkdownDescription: "What the domain is set up for; at least one capability must be " +
					"enabled. When omitted, the domain is created with the API defaults (sending enabled, " +
					"receiving disabled) and the current settings are kept afterwards. Updated in place.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
				Attributes: map[string]schema.Attribute{
					"sending": schema.StringAttribute{
						MarkdownDescription: "`enabled` (the default) or `disabled`. Sending needs the `spf_mx`, " +
							"`spf_txt` and `dkim` records.",
						Optional:   true,
						Computed:   true,
						Default:    stringdefault.StaticString(capabilityEnabled),
						Validators: []validator.String{stringvalidator.OneOf(capStatuses...)},
					},
					"receiving": schema.StringAttribute{
						MarkdownDescription: "`enabled` or `disabled` (the default). Receiving needs the " +
							"`receiving_mx` record.",
						Optional:   true,
						Computed:   true,
						Default:    stringdefault.StaticString(capabilityDisabled),
						Validators: []validator.String{stringvalidator.OneOf(capStatuses...)},
					},
				},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "The verification status of the domain: `not_started`, `pending`, `verified`, " +
					"`partially_verified`, `partially_failed` or `failed`.",
				Computed: true,
			},
			"dns_provider": schema.StringAttribute{
				MarkdownDescription: "The DNS provider Resend detected, for example `Cloudflare`. Reported " +
					"only at creation, so null after import.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the domain was created, as the API returns it (for example " +
					"`2023-04-26 20:21:26.347412+00`).",
				Computed:      true,
				PlanModifiers: []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"records": schema.MapNestedAttribute{
				MarkdownDescription: "The DNS records to publish, keyed by purpose. Keys follow from the " +
					"configuration, so they are known at plan time and `for_each` works in the apply that " +
					"creates the domain: `spf_mx`, `spf_txt` and `dkim` when sending is enabled, " +
					"`receiving_mx` when receiving is enabled, and `tracking` when `tracking_subdomain` is " +
					"set. An imported domain with legacy DKIM (three CNAME records) has `dkim_1`, `dkim_2` " +
					"and `dkim_3` instead of `dkim`. Any other record Resend returns is in `extra_records`.",
				Computed:     true,
				NestedObject: schema.NestedAttributeObject{Attributes: recordAttributes()},
			},
			"extra_records": schema.MapNestedAttribute{
				MarkdownDescription: "Other DNS records Resend returns, keyed the same way: `tracking_caa` " +
					"for the CAA record Resend may add for a tracking subdomain, and `<kind>_1`, `<kind>_2`, " +
					"... for record kinds this provider does not know yet. Usually empty. Unlike `records`, " +
					"its keys are not known until apply.",
				Computed:     true,
				NestedObject: schema.NestedAttributeObject{Attributes: recordAttributes()},
			},
		},
	}
}

// recordAttributes is the schema of one DNS record in records and
// extra_records.
func recordAttributes() map[string]schema.Attribute {
	str := func(name string) schema.Attribute {
		return schema.StringAttribute{MarkdownDescription: recordAttrDescriptions[name], Computed: true}
	}
	return map[string]schema.Attribute{
		"name":     str("name"),
		"type":     str("type"),
		"value":    str("value"),
		"ttl":      str("ttl"),
		"priority": schema.Int64Attribute{MarkdownDescription: recordAttrDescriptions["priority"], Computed: true},
		"status":   str("status"),
	}
}

// replacing reports whether the plan replaces the domain because of name,
// region or custom_return_path, as their plan modifiers decide.
func replacing(state, plan, config domainModel) bool {
	if !strings.EqualFold(state.Name.ValueString(), plan.Name.ValueString()) || plan.Name.IsUnknown() {
		return true
	}
	if !config.Region.IsNull() && !plan.Region.Equal(state.Region) {
		return true
	}
	return !state.CustomReturnPath.IsNull() && !config.CustomReturnPath.IsNull() &&
		(config.CustomReturnPath.IsUnknown() || !strings.EqualFold(state.CustomReturnPath.ValueString(), config.CustomReturnPath.ValueString()))
}

func requiresReplaceUnlessCaseOnly(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = !strings.EqualFold(req.StateValue.ValueString(), req.PlanValue.ValueString())
}

func requiresReplaceUnlessStateNullOrCaseOnly(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = !req.StateValue.IsNull() && !req.ConfigValue.IsNull() &&
		!strings.EqualFold(req.StateValue.ValueString(), req.ConfigValue.ValueString())
}

func (r *domainResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = tfx.IDIdentitySchema("The ID of the domain, assigned by Resend.")
}

func (r *domainResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{capabilitiesValidator{}}
}

func (r *domainResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

// ModifyPlan plans records with known keys whenever their keys may change (on
// create, and when capabilities or tracking_subdomain change), so for_each
// over records works in the same apply; their values are unknown until apply.
// Otherwise records and extra_records keep their current values.
func (r *domainResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan, config domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state *domainModel
	if !req.State.Raw.IsNull() {
		state = &domainModel{}
		resp.Diagnostics.Append(req.State.Get(ctx, state)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	if state != nil && !state.TrackingSubdomain.IsNull() && plan.TrackingSubdomain.IsNull() && !replacing(*state, plan, config) {
		resp.Diagnostics.AddAttributeError(path.Root("tracking_subdomain"), "Tracking subdomain cannot be removed",
			fmt.Sprintf("Domain %s has tracking_subdomain %q. Resend lets a tracking subdomain be changed but never "+
				"removed, so it must stay in the configuration (it may be changed to another subdomain). If it "+
				"really must go, destroy the domain (for example with terraform destroy -target) and apply again "+
				"without it; the new domain's DNS records then need verifying again.",
				state.Name.ValueString(), state.TrackingSubdomain.ValueString()))
		return
	}

	if state != nil && plan.Capabilities.Equal(state.Capabilities) && plan.TrackingSubdomain.Equal(state.TrackingSubdomain) {
		plan.Records, plan.ExtraRecords = state.Records, state.ExtraRecords
		resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
		return
	}

	caps := plan.Capabilities
	if caps.IsUnknown() && config.Capabilities.IsNull() {
		// Being created without capabilities: the API defaults apply.
		caps = types.ObjectNull(capabilitiesAttrTypes)
	}
	sending, receiving, ok := capabilityFlags(caps)
	plan.ExtraRecords = types.MapUnknown(recordObjectType)
	if !ok || plan.TrackingSubdomain.IsUnknown() {
		plan.Records = types.MapUnknown(recordObjectType)
	} else {
		var existing []string
		if state != nil {
			existing = slices.Collect(maps.Keys(state.Records.Elements()))
		}
		plan.Records = plannedRecordsValue(plannedKeys(sending, receiving, plan.TrackingSubdomain.ValueString(), existing))
	}
	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}

func (r *domainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	params := &resend.CreateDomainRequest{
		Name:              plan.Name.ValueString(),
		Region:            plan.Region.ValueString(),
		CustomReturnPath:  strings.ToLower(plan.CustomReturnPath.ValueString()),
		TrackingSubdomain: strings.ToLower(plan.TrackingSubdomain.ValueString()),
		OpenTracking:      tfx.KnownBoolPointer(plan.OpenTracking),
		ClickTracking:     tfx.KnownBoolPointer(plan.ClickTracking),
		Capabilities:      capabilitiesRequest(plan.Capabilities),
	}
	created, err := r.client.SDK.Domains.CreateWithContext(ctx, params)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Creating domain", err)
		return
	}

	// The domain exists from here on, so state is always saved. Start from
	// the create response, then read the domain back: fields the response
	// leaves out (omitempty bools, capabilities) must not land as zero values.
	state := plan
	state.setFromAPI(resend.Domain{
		Id:                created.Id,
		Name:              created.Name,
		CreatedAt:         created.CreatedAt,
		Status:            created.Status,
		Region:            created.Region,
		OpenTracking:      created.OpenTracking,
		ClickTracking:     created.ClickTracking,
		TrackingSubdomain: created.TrackingSubdomain,
		Capabilities:      created.Capabilities,
	})
	state.DNSProvider = tfx.StringOrNull(created.DnsProvider) // Only the create response has it.
	if state.CustomReturnPath.IsUnknown() {
		state.CustomReturnPath = types.StringValue(defaultReturnPath)
	}
	if state.TLS.IsUnknown() {
		state.TLS = types.StringValue(defaultTLS)
	}
	defer tfx.SaveCreated(ctx, resp, &state, created.Id)

	// The SDK's create request lacks tls, so a non-default value is set with
	// an update. If that fails the domain is saved but tainted, and its
	// replacement gets a new DKIM key. Creating through resendx instead would
	// re-implement the SDK's create for one field.
	if tls := state.TLS.ValueString(); tls != defaultTLS {
		if err := r.client.X.UpdateDomain(ctx, created.Id, resendx.UpdateDomainRequest{Tls: &tls}); err != nil {
			tfx.AddError(&resp.Diagnostics, "Setting tls on the new domain", err)
			state.TLS = types.StringValue(defaultTLS)
		}
	}

	d, err := r.client.X.GetDomain(ctx, created.Id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading the new domain", err)
		resp.Diagnostics.Append(state.setRecords(created.Records, plan.Records)...)
		return
	}
	state.setFromAPI(d.Domain)
	state.setTracking(d, plan.OpenTracking, plan.ClickTracking)
	resp.Diagnostics.Append(state.setRecords(d.Records, plan.Records)...)
}

func (r *domainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, err := r.client.X.GetDomain(ctx, state.ID.ValueString())
	if resendx.IsNotFound(err) {
		tfx.RemoveResource(ctx, resp, state.ID.ValueString())
		return
	}
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading domain", err)
		return
	}
	priorOpen, priorClick := state.OpenTracking, state.ClickTracking
	state.setFromAPI(d.Domain)
	state.setTracking(d, priorOpen, priorClick)
	resp.Diagnostics.Append(state.setRecords(d.Records, types.MapNull(recordObjectType))...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	tfx.SetIdentityID(ctx, resp.Identity, d.Id, &resp.Diagnostics)
}

func (r *domainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()

	// Only changed settings are sent. name (case only) and
	// custom_return_path (case only, or after import) change in state alone.
	var params resendx.UpdateDomainRequest
	changed := false
	if !plan.OpenTracking.Equal(state.OpenTracking) {
		params.OpenTracking, changed = plan.OpenTracking.ValueBoolPointer(), true
	}
	if !plan.ClickTracking.Equal(state.ClickTracking) {
		params.ClickTracking, changed = plan.ClickTracking.ValueBoolPointer(), true
	}
	if !plan.TLS.Equal(state.TLS) && !plan.TLS.IsNull() {
		params.Tls, changed = plan.TLS.ValueStringPointer(), true
	}
	// ModifyPlan refuses removing tracking_subdomain, which Resend does not
	// allow, so only a new value is sent.
	if !plan.TrackingSubdomain.IsNull() && !plan.TrackingSubdomain.Equal(state.TrackingSubdomain) {
		ts := strings.ToLower(plan.TrackingSubdomain.ValueString())
		params.TrackingSubdomain, changed = &ts, true
	}
	if !plan.Capabilities.Equal(state.Capabilities) {
		params.Capabilities, changed = capabilitiesRequest(plan.Capabilities), true
	}
	if changed {
		if err := r.client.X.UpdateDomain(ctx, id, params); err != nil {
			tfx.AddError(&resp.Diagnostics, "Updating domain", err)
			return
		}
	}

	d, err := r.client.X.GetDomain(ctx, id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading domain after update", err)
		return
	}
	newState := plan
	newState.setFromAPI(d.Domain)
	newState.setTracking(d, plan.OpenTracking, plan.ClickTracking)
	if tfx.FullyKnown(plan.Records) && !plan.ExtraRecords.IsUnknown() {
		// The record keys did not change: keep the planned (prior) records,
		// as the plan promised. The next refresh picks up new statuses.
		newState.Records, newState.ExtraRecords = plan.Records, plan.ExtraRecords
	} else {
		resp.Diagnostics.Append(newState.setRecords(d.Records, plan.Records)...)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	tfx.SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
}

func (r *domainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.SDK.Domains.RemoveWithContext(ctx, url.PathEscape(state.ID.ValueString())); err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Deleting domain", err)
	}
}

// ImportState imports by domain ID or by domain name (any case), or by
// identity.
func (r *domainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	tfx.ImportIDOrIdentity(ctx, req, resp, func(ctx context.Context, v string) (string, error) {
		if !strings.Contains(v, ".") {
			return v, nil // An ID: domain names always contain a dot.
		}
		d, ok, err := findDomainByName(ctx, r.client.X, v)
		if err != nil || !ok {
			return "", err
		}
		return d.Id, nil
	})
}

// capabilitiesValidator requires at least one capability to be enabled,
// counting an omitted sending as enabled and an omitted receiving as
// disabled, as their defaults do.
type capabilitiesValidator struct{}

func (capabilitiesValidator) Description(context.Context) string {
	return "at least one of capabilities.sending and capabilities.receiving must be enabled"
}

func (v capabilitiesValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (capabilitiesValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var caps types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("capabilities"), &caps)...)
	if resp.Diagnostics.HasError() || caps.IsNull() {
		return
	}
	if sending, receiving, ok := capabilityFlags(caps); ok && !sending && !receiving {
		resp.Diagnostics.AddAttributeError(path.Root("capabilities"), "No capability enabled",
			`At least one of capabilities.sending and capabilities.receiving must be "enabled". `+
				"An omitted sending is enabled and an omitted receiving is disabled.")
	}
}
