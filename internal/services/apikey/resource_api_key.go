package apikey

import (
	"context"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ resource.Resource                     = (*apiKeyResource)(nil)
	_ resource.ResourceWithConfigure        = (*apiKeyResource)(nil)
	_ resource.ResourceWithImportState      = (*apiKeyResource)(nil)
	_ resource.ResourceWithIdentity         = (*apiKeyResource)(nil)
	_ resource.ResourceWithConfigValidators = (*apiKeyResource)(nil)
)

// NewAPIKeyResource returns the resend_api_key resource.
func NewAPIKeyResource() resource.Resource { return &apiKeyResource{} }

type apiKeyResource struct {
	client *clients.Clients
}

type apiKeyModel struct {
	ID         types.String `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	Permission types.String `tfsdk:"permission"`
	DomainID   types.String `tfsdk:"domain_id"`
	Token      types.String `tfsdk:"token"`
	CreatedAt  types.String `tfsdk:"created_at"`
	LastUsedAt types.String `tfsdk:"last_used_at"`
}

// setFromAPI copies the attributes the API returns for a key. permission,
// domain_id and token are not among them.
func (m *apiKeyModel) setFromAPI(k resend.ApiKey) {
	m.ID = types.StringValue(k.Id)
	m.Name = types.StringValue(k.Name)
	m.CreatedAt = types.StringValue(k.CreatedAt)
	m.LastUsedAt = lastUsedAt(k)
}

func (r *apiKeyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api_key"
}

func (r *apiKeyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Manages a Resend API key. Resend returns the secret `token` only at creation, " +
			"so it is stored in state (sensitive) and is null after import. To keep it out of state, use the " +
			"`resend_api_key` ephemeral resource; the secrets and state guide covers both.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the API key, assigned by Resend.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the API key. Names are not unique. Updated in place.",
				Required:            true,
				Validators:          nameValidators(),
			},
			"permission": schema.StringAttribute{
				MarkdownDescription: "`full_access` (the API default) can use every endpoint; " +
					"`sending_access` can only send email. Changing it, including removing it, forces " +
					"replacement. The API never returns it, so changes outside Terraform go undetected. " +
					"After import it is null and stays null while unset; setting it then only records it in " +
					"state and does not replace the key.",
				Optional:   true,
				Computed:   true,
				Validators: permissionValidators(),
				PlanModifiers: []planmodifier.String{
					defaultPermission{},
					stringplanmodifier.RequiresReplaceIf(requiresReplaceUnlessStateNull,
						"Changing a known value forces a new key.", "Changing a known value forces a new key."),
				},
			},
			"domain_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the domain a `sending_access` key is restricted to; without " +
					"it the key can send from every domain. Allowed only when `permission` is " +
					"`sending_access`. Changing it forces replacement. The API never returns it, so changes " +
					"outside Terraform go undetected; after import it is null, so setting it on an imported " +
					"key replaces the key.",
				Optional:      true,
				Validators:    domainIDValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"token": schema.StringAttribute{
				MarkdownDescription: "The secret API key, starting with `re_`. Returned only at creation, so " +
					"null after import. Stored in state in plain text: protect your state, or use the " +
					"`resend_api_key` ephemeral resource.",
				Computed:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the key was created, as the API returns it (for example " +
					"`2023-04-06T23:09:49.093947+00:00`).",
				Computed:      true,
				PlanModifiers: []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"last_used_at": schema.StringAttribute{
				MarkdownDescription: "When the key was last used, as the API returns it; null if never. " +
					"Refreshed on every plan; a change to it alone produces no diff.",
				Computed: true,
			},
		},
	}
}

// defaultPermission plans an unset permission as the API default,
// full_access, except for an imported key, whose permission is null in state
// (the API never returns it) and stays null until it is configured.
type defaultPermission struct{}

func (defaultPermission) Description(context.Context) string {
	return "An unset permission is full_access, except after import."
}

func (m defaultPermission) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (defaultPermission) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	var stateValue types.String
	if req.State.Raw.IsNull() {
		resp.PlanValue = types.StringValue(permissionFull) // Being created.
		return
	}
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, req.Path, &stateValue)...)
	if stateValue.IsNull() {
		resp.PlanValue = types.StringNull() // Imported.
		return
	}
	resp.PlanValue = types.StringValue(permissionFull)
}

// requiresReplaceUnlessStateNull replaces the key when a value the state holds
// changes. A null state value (after import, as the API never returns
// permission) is only filled in.
func requiresReplaceUnlessStateNull(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = !req.StateValue.IsNull() && !req.PlanValue.Equal(req.StateValue)
}

func (r *apiKeyResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = tfx.IDIdentitySchema("The ID of the API key, assigned by Resend.")
}

func (r *apiKeyResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{domainIDValidator{}}
}

func (r *apiKeyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (r *apiKeyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan apiKeyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.SDK.ApiKeys.CreateWithContext(ctx, &resend.CreateApiKeyRequest{
		Name:       plan.Name.ValueString(),
		Permission: plan.Permission.ValueString(),
		DomainId:   plan.DomainID.ValueString(),
	})
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Creating API key", err)
		return
	}

	// The key exists from here on, with a token that cannot be read again, so
	// state is always saved.
	state := plan
	state.ID = types.StringValue(created.Id)
	state.Token = types.StringValue(created.Token)
	state.CreatedAt = types.StringNull()
	state.LastUsedAt = types.StringNull()
	defer tfx.SaveCreated(ctx, resp, &state, created.Id)

	// The create response has only the id and the token; read the key back.
	k, ok, err := findAPIKey(ctx, r.client.SDK, created.Id)
	switch {
	case err != nil:
		tfx.AddError(&resp.Diagnostics, "Reading the new API key", err)
	case !ok:
		resp.Diagnostics.AddError("Reading the new API key",
			fmt.Sprintf("Resend created the API key %s but does not list it. The key was saved to state.", created.Id))
	default:
		state.setFromAPI(k)
	}
}

func (r *apiKeyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state apiKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// There is no endpoint for one key: list them all and find this one.
	k, ok, err := findAPIKey(ctx, r.client.SDK, state.ID.ValueString())
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading API key", err)
		return
	}
	if !ok {
		tfx.RemoveResource(ctx, resp, state.ID.ValueString())
		return
	}
	// permission, domain_id and token are not returned and keep their state.
	state.setFromAPI(k)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	tfx.SetIdentityID(ctx, resp.Identity, k.Id, &resp.Diagnostics)
}

func (r *apiKeyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state apiKeyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()

	// Only the name is updatable. permission and domain_id change in state
	// alone, when they were null after an import.
	if !plan.Name.Equal(state.Name) {
		if _, err := r.client.SDK.ApiKeys.UpdateWithContext(ctx, url.PathEscape(id), &resend.UpdateApiKeyRequest{Name: plan.Name.ValueString()}); err != nil {
			tfx.AddError(&resp.Diagnostics, "Updating API key", err)
			return
		}
	}

	k, ok, err := findAPIKey(ctx, r.client.SDK, id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading API key after update", err)
		return
	}
	if !ok {
		resp.Diagnostics.AddError("Reading API key after update", fmt.Sprintf("Resend no longer lists the API key %s.", id))
		return
	}
	newState := plan
	if newState.Token.IsUnknown() {
		newState.Token = types.StringNull() // Only after an import, which has no token.
	}
	newState.setFromAPI(k)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	tfx.SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
}

func (r *apiKeyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state apiKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.SDK.ApiKeys.RemoveWithContext(ctx, url.PathEscape(state.ID.ValueString())); err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Deleting API key", err)
	}
}

// ImportState imports by API key ID, or by identity. Key names are not
// unique, so there is no natural key.
func (r *apiKeyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	tfx.ImportIDOrIdentity(ctx, req, resp, nil)
}

// domainIDValidator allows domain_id only with permission sending_access.
type domainIDValidator struct{}

func (domainIDValidator) Description(context.Context) string {
	return "domain_id can only be set when permission is sending_access"
}

func (v domainIDValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (domainIDValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var domainID, permission types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("domain_id"), &domainID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("permission"), &permission)...)
	if resp.Diagnostics.HasError() {
		return
	}
	validateDomainID(domainID, permission, path.Root("domain_id"), &resp.Diagnostics)
}
