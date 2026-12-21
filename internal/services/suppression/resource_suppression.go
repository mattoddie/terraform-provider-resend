package suppression

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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

var (
	_ resource.Resource                = (*suppressionResource)(nil)
	_ resource.ResourceWithConfigure   = (*suppressionResource)(nil)
	_ resource.ResourceWithImportState = (*suppressionResource)(nil)
	_ resource.ResourceWithIdentity    = (*suppressionResource)(nil)
)

// NewSuppressionResource returns the resend_suppression resource.
func NewSuppressionResource() resource.Resource { return &suppressionResource{} }

type suppressionResource struct {
	client *clients.Clients
}

func (r *suppressionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_suppression"
}

func (r *suppressionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Manages a suppression: an address Resend will not send to. Resend adds them after " +
			"bounces and complaints; this resource adds one by hand (origin `manual`). Creating one for an " +
			"already-suppressed address fails; import it instead. **Destroying it, even if imported, lets Resend " +
			"send to the address again, including one known to bounce or complain.**",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the suppression, assigned by Resend.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"email": schema.StringAttribute{
				MarkdownDescription: "The address to suppress; unique in the account. Resend lower-cases it, so " +
					"case-only changes are ignored. **Changing it, other than its case, forces a new suppression.** " +
					"Also accepted as the import ID.",
				Required:   true,
				CustomType: tfx.LowercaseEqualType{},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIf(requiresReplaceUnlessCaseOnly, emailReplaceDescription, emailReplaceDescription),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(emailPattern), "must be an email address"),
				},
			},
			"origin": schema.StringAttribute{
				MarkdownDescription: "Why the address is suppressed: `manual` (API or dashboard, including this " +
					"resource), or `bounce` or `complaint` (added by Resend).",
				Computed:      true,
				PlanModifiers: []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"source_id": schema.StringAttribute{
				MarkdownDescription: "The event that caused it, such as the bounced email; null for `manual`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the suppression was created, as the API returns it.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
		},
	}
}

const emailReplaceDescription = "Changing the email, other than its case, forces a new suppression."

func requiresReplaceUnlessCaseOnly(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = !strings.EqualFold(req.StateValue.ValueString(), req.PlanValue.ValueString())
}

func (r *suppressionResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = tfx.IDIdentitySchema("The ID of the suppression, assigned by Resend.")
}

func (r *suppressionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (r *suppressionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan suppressionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Adding is an upsert, so refuse an existing suppression rather than
	// silently adopt (and later delete) it; only import adopts.
	email := plan.Email.ValueString()
	switch existing, err := r.findExisting(ctx, email); {
	case err == nil:
		resp.Diagnostics.AddAttributeError(path.Root("email"), "Address is already suppressed",
			fmt.Sprintf("%s is already suppressed (origin %s, id %s). To manage it with Terraform, import it: "+
				"terraform import resend_suppression.<name> %s", email, existing.Origin, existing.Id, existing.Id))
		return
	case !resendx.IsNotFound(err):
		tfx.AddError(&resp.Diagnostics, "Checking whether the address is suppressed", err)
		return
	}
	added, err := r.client.SDK.Suppressions.AddWithContext(ctx, &resend.AddSuppressionRequest{Email: email})
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Creating suppression", err)
		return
	}

	// A non-manual origin means someone else suppressed it since the check:
	// don't save state, so Terraform never owns (and deletes) it.
	s, getErr := r.client.SDK.Suppressions.GetWithContext(ctx, added.Id)
	if getErr == nil && s.Origin != resend.SuppressionOriginManual {
		resp.Diagnostics.AddAttributeError(path.Root("email"), "Address is already suppressed",
			fmt.Sprintf("%s was suppressed (origin %s, id %s) while it was being added. To manage it with "+
				"Terraform, import it: terraform import resend_suppression.<name> %s", email, s.Origin, s.Id, s.Id))
		return
	}

	// The suppression exists, so state is always saved; a failed read-back
	// taints it.
	state := plan
	state.ID = types.StringValue(added.Id)
	state.Origin = types.StringNull()
	state.SourceID = types.StringNull()
	state.CreatedAt = types.StringNull()
	defer tfx.SaveCreated(ctx, resp, &state, added.Id)
	if getErr != nil {
		tfx.AddError(&resp.Diagnostics, "Reading the new suppression", getErr)
		return
	}
	state.setFromGet(s)
}

func (r *suppressionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state suppressionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.client.SDK.Suppressions.GetWithContext(ctx, state.ID.ValueString())
	if err != nil {
		if resendx.IsNotFound(err) {
			tfx.RemoveResource(ctx, resp, state.ID.ValueString())
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading suppression", err)
		return
	}
	state.setFromGet(s)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	tfx.SetIdentityID(ctx, resp.Identity, s.Id, &resp.Diagnostics)
}

// Update runs only for a case-only email change, so it writes nothing: it
// keeps the email as written and reads the suppression back.
func (r *suppressionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state suppressionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	newState := state
	newState.Email = plan.Email
	s, err := r.client.SDK.Suppressions.GetWithContext(ctx, state.ID.ValueString())
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading suppression after update", err)
		return
	}
	newState.setFromGet(s)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	tfx.SetIdentityID(ctx, resp.Identity, state.ID.ValueString(), &resp.Diagnostics)
}

func (r *suppressionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state suppressionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.SDK.Suppressions.RemoveWithContext(ctx, state.ID.ValueString()); err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Deleting suppression", err)
	}
}

// ImportState imports by suppression ID, email or identity.
func (r *suppressionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	tfx.ImportIDOrIdentity(ctx, req, resp, func(ctx context.Context, idOrEmail string) (string, error) {
		s, err := r.client.SDK.Suppressions.GetWithContext(ctx, idOrEmail)
		return s.Id, err
	})
}

// findExisting looks up a suppression of email as written and, when that
// differs, lower-cased, so an existing suppression is found however Resend
// stores the case of the address.
func (r *suppressionResource) findExisting(ctx context.Context, email string) (resend.Suppression, error) {
	s, err := r.client.SDK.Suppressions.GetWithContext(ctx, email)
	if lower := strings.ToLower(strings.TrimSpace(email)); resendx.IsNotFound(err) && lower != email {
		s, err = r.client.SDK.Suppressions.GetWithContext(ctx, lower)
	}
	return s, err
}
