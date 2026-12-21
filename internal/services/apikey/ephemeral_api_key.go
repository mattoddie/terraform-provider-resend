package apikey

import (
	"context"
	"encoding/json"
	"net/url"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ ephemeral.EphemeralResource                   = (*apiKeyEphemeral)(nil)
	_ ephemeral.EphemeralResourceWithConfigure      = (*apiKeyEphemeral)(nil)
	_ ephemeral.EphemeralResourceWithClose          = (*apiKeyEphemeral)(nil)
	_ ephemeral.EphemeralResourceWithValidateConfig = (*apiKeyEphemeral)(nil)
)

// privateKeyID is the private-data key that carries the key's id from Open to
// Close.
const privateKeyID = "api_key_id"

// NewAPIKeyEphemeralResource returns the resend_api_key ephemeral resource.
func NewAPIKeyEphemeralResource() ephemeral.EphemeralResource { return &apiKeyEphemeral{} }

type apiKeyEphemeral struct {
	client *clients.Clients
}

type apiKeyEphemeralModel struct {
	ID         types.String `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	Permission types.String `tfsdk:"permission"`
	DomainID   types.String `tfsdk:"domain_id"`
	Token      types.String `tfsdk:"token"`
}

func (e *apiKeyEphemeral) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api_key"
}

func (e *apiKeyEphemeral) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Creates a short-lived Resend API key and deletes it when Terraform is done " +
			"with it, so the token never reaches state or plan files. Plan and apply each create and delete " +
			"their own key; if Terraform is killed first, the key is left behind. Requires Terraform 1.10 or " +
			"later. Ephemeral values can only be used where Terraform allows them, such as provider " +
			"configuration and write-only attributes.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the API key. Names are not unique.",
				Required:            true,
				Validators:          nameValidators(),
			},
			"permission": schema.StringAttribute{
				MarkdownDescription: "`full_access` (the API default) can use every endpoint; " +
					"`sending_access` can only send email.",
				Optional:   true,
				Computed:   true,
				Validators: permissionValidators(),
			},
			"domain_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the domain a `sending_access` key is restricted to; without it the key can " +
					"send from every domain. Allowed only when `permission` is `sending_access`.",
				Optional:   true,
				Validators: domainIDValidators(),
			},
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the API key, assigned by Resend.",
				Computed:            true,
			},
			"token": schema.StringAttribute{
				MarkdownDescription: "The secret API key, starting with `re_`. It exists only for the duration of the run.",
				Computed:            true,
				Sensitive:           true,
			},
		},
	}
}

func (e *apiKeyEphemeral) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	e.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (e *apiKeyEphemeral) ValidateConfig(ctx context.Context, req ephemeral.ValidateConfigRequest, resp *ephemeral.ValidateConfigResponse) {
	var config apiKeyEphemeralModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	validateDomainID(config.DomainID, config.Permission, path.Root("domain_id"), &resp.Diagnostics)
}

// Open creates the key and returns its id and token. The id also goes to
// private data, for Close.
func (e *apiKeyEphemeral) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var config apiKeyEphemeralModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	permission := config.Permission.ValueString()
	if config.Permission.IsNull() {
		permission = permissionFull
	}

	_, diags := createWithHandover(ctx, e.client.SDK, &resend.CreateApiKeyRequest{
		Name:       config.Name.ValueString(),
		Permission: permission,
		DomainId:   config.DomainID.ValueString(),
	}, func(created resend.CreateApiKeyResponse) diag.Diagnostics {
		var diags diag.Diagnostics
		id, err := json.Marshal(created.Id)
		if err != nil {
			diags.AddError("Encoding the API key ID", err.Error())
			return diags
		}
		diags.Append(resp.Private.SetKey(ctx, privateKeyID, id)...)
		if diags.HasError() {
			return diags
		}
		config.ID = types.StringValue(created.Id)
		config.Permission = types.StringValue(permission)
		config.Token = types.StringValue(created.Token)
		diags.Append(resp.Result.Set(ctx, &config)...)
		return diags
	})
	resp.Diagnostics.Append(diags...)
}

// cleanupTimeout bounds the deletion of a key that could not be handed over.
const cleanupTimeout = 30 * time.Second

// createWithHandover creates a key and passes it to handover, which stores it
// where Close will find it. Terraform does not call Close when Open fails, so
// when handover reports an error the key is deleted here.
func createWithHandover(ctx context.Context, sdk *resend.Client, params *resend.CreateApiKeyRequest,
	handover func(resend.CreateApiKeyResponse) diag.Diagnostics) (resend.CreateApiKeyResponse, diag.Diagnostics) {
	var diags diag.Diagnostics
	created, err := sdk.ApiKeys.CreateWithContext(ctx, params)
	if err != nil {
		tfx.AddError(&diags, "Creating API key", err)
		return created, diags
	}
	diags.Append(handover(created)...)
	if diags.HasError() {
		// Delete even if the run was interrupted, which cancels ctx: otherwise a
		// full-access key nobody holds would stay active.
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
		defer cancel()
		if _, err := sdk.ApiKeys.RemoveWithContext(cleanupCtx, url.PathEscape(created.Id)); err != nil && !resendx.IsNotFound(err) {
			tfx.AddError(&diags, "Deleting the API key that could not be opened", err)
		}
	}
	return created, diags
}

// Close deletes the key Open created.
func (e *apiKeyEphemeral) Close(ctx context.Context, req ephemeral.CloseRequest, resp *ephemeral.CloseResponse) {
	raw, diags := req.Private.GetKey(ctx, privateKeyID)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(deleteFromPrivate(ctx, e.client.SDK, raw)...)
}

// deleteFromPrivate deletes the key whose JSON-encoded id is raw, as Open
// stored it. A key that is already gone is not an error.
func deleteFromPrivate(ctx context.Context, sdk *resend.Client, raw []byte) diag.Diagnostics {
	var diags diag.Diagnostics
	var id string
	if len(raw) == 0 {
		diags.AddError("Reading the API key ID", "The ID of the API key to delete is missing from Terraform's private data.")
		return diags
	}
	if err := json.Unmarshal(raw, &id); err != nil {
		diags.AddError("Reading the API key ID", "The ID of the API key to delete in Terraform's private data is not valid: "+err.Error())
		return diags
	}
	if id == "" {
		diags.AddError("Reading the API key ID", "The ID of the API key to delete in Terraform's private data is empty.")
		return diags
	}
	if _, err := sdk.ApiKeys.RemoveWithContext(ctx, url.PathEscape(id)); err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&diags, "Deleting API key", err)
	}
	return diags
}
