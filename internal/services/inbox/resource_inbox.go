package inbox

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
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
	_ resource.Resource                = (*inboxResource)(nil)
	_ resource.ResourceWithConfigure   = (*inboxResource)(nil)
	_ resource.ResourceWithImportState = (*inboxResource)(nil)
	_ resource.ResourceWithIdentity    = (*inboxResource)(nil)
)

// NewInboxResource returns the resend_inbox resource.
func NewInboxResource() resource.Resource { return &inboxResource{} }

type inboxResource struct {
	client *clients.Clients
}

type inboxModel struct {
	ID               types.String            `tfsdk:"id"`
	EmailAddress     tfx.LowercaseEqualValue `tfsdk:"email_address"`
	Name             types.String            `tfsdk:"name"`
	FromName         types.String            `tfsdk:"from_name"`
	Forwarding       types.Bool              `tfsdk:"forwarding"`
	ReceivingAddress types.String            `tfsdk:"receiving_address"`
	DomainID         types.String            `tfsdk:"domain_id"`
	CreatedAt        types.String            `tfsdk:"created_at"`
}

// setFromGet copies the API's inbox into m, keeping values in m that differ
// only by case or trimming. The API omits forwarding, so it is derived from
// the receiving address.
func (m *inboxModel) setFromGet(in resend.Inbox) {
	m.ID = types.StringValue(in.Id)
	m.EmailAddress = caseKept(m.EmailAddress, in.EmailAddress)
	m.Name = keepTrimmed(m.Name, in.Name)
	m.FromName = optionalText(m.FromName, in.FromName)
	m.ReceivingAddress = types.StringPointerValue(in.ReceivingAddress)
	m.Forwarding = types.BoolValue(in.ReceivingAddress != nil)
	m.DomainID = types.StringValue(in.DomainId)
	m.CreatedAt = types.StringValue(in.CreatedAt)
}

func newInboxModel() inboxModel { return inboxModel{EmailAddress: tfx.NewLowercaseEqualNull()} }

func (r *inboxResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_inbox"
}

func (r *inboxResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Manages an inbox: an address on one of your domains that Resend receives mail for " +
			"and can send from. Creating one for an address that already has an inbox fails; import it instead. " +
			"**Destroying it deletes the inbox with its labels, threads and drafts.** Import by ID, email address or " +
			"identity. Labels and agent settings are managed with `resend_inbox_label` and `resend_inbox_agent`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the inbox, assigned by Resend.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"email_address": schema.StringAttribute{
				MarkdownDescription: "The inbox's address, on one of your domains. Resend trims and lower-cases it, so " +
					"case-only changes are ignored. **Changing it, other than its case, forces a new inbox.**",
				Required:   true,
				CustomType: tfx.LowercaseEqualType{},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIf(replaceUnlessCaseOnly, addressReplaceDescription, addressReplaceDescription),
				},
				Validators: []validator.String{emailValidator()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The internal name, not shown to recipients; 1 to 64 characters. Defaults to the " +
					"email address; removing it from the configuration keeps the current name. Updated in place.",
				Optional:      true,
				Computed:      true,
				Validators:    textValidators(maxName),
				PlanModifiers: []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"from_name": schema.StringAttribute{
				MarkdownDescription: "The sender name recipients see: a plain name (not `Name <address>`), up to 78 " +
					"characters. Null when unset; removing it, or leaving it unset, clears any dashboard value. " +
					"Updated in place.",
				Optional:   true,
				Validators: append(textValidators(maxFromName), noAngleBrackets()),
			},
			"forwarding": schema.BoolAttribute{
				MarkdownDescription: "Whether Resend provisions a `receiving_address` to forward mail to, so the inbox " +
					"receives mail without an MX record. Defaults to `false`. **Changing it forces a new inbox.** " +
					"Read back as whether the inbox has a receiving address.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
					boolplanmodifier.RequiresReplaceIfConfigured(),
				},
			},
			"receiving_address": schema.StringAttribute{
				MarkdownDescription: "The address to forward mail to when `forwarding` is enabled; null otherwise.",
				Computed:            true,
				// Kept even when null: it changes only with forwarding or the
				// address, which both force a new inbox.
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"domain_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the domain the inbox's address is on.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the inbox was created, as the API returns it.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
		},
	}
}

const addressReplaceDescription = "Changing the email address, other than its case, forces a new inbox."

func (r *inboxResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = tfx.IDIdentitySchema("The ID of the inbox, assigned by Resend.")
}

func (r *inboxResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (r *inboxResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan inboxModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Never take over an existing inbox (only import does). The API looks
	// addresses up lower-cased.
	address := plan.EmailAddress.ValueString()
	normalized := strings.ToLower(strings.TrimSpace(address))
	switch existing, err := r.client.SDK.Inboxes.GetWithContext(ctx, normalized); {
	case err == nil:
		addAlreadyExists(&resp.Diagnostics, address, existing.Id)
		return
	case !resendx.IsNotFound(err):
		tfx.AddError(&resp.Diagnostics, "Checking whether the inbox exists", err)
		return
	}
	created, err := r.client.SDK.Inboxes.CreateWithContext(ctx, &resend.CreateInboxRequest{
		EmailAddress: address,
		Name:         plan.Name.ValueString(),
		FromName:     plan.FromName.ValueString(),
		Forwarding:   plan.Forwarding.ValueBool(),
	})
	if err != nil {
		// Created by someone else since the check.
		if resendx.IsConflict(err) {
			addAlreadyExists(&resp.Diagnostics, address, "")
			return
		}
		tfx.AddError(&resp.Diagnostics, "Creating inbox", err)
		return
	}

	// The inbox exists, so state is always saved; a failed read-back taints it.
	state := plan
	state.ID = types.StringValue(created.Id)
	state.Name = types.StringNull()
	state.Forwarding = types.BoolNull()
	state.ReceivingAddress = types.StringNull()
	state.DomainID = types.StringNull()
	state.CreatedAt = types.StringNull()
	defer tfx.SaveCreated(ctx, resp, &state, created.Id)
	in, err := r.client.SDK.Inboxes.GetWithContext(ctx, created.Id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading the new inbox", err)
		return
	}
	state.Name = plan.Name
	state.setFromGet(in)
}

// addAlreadyExists reports that the address has an inbox; id may be empty.
func addAlreadyExists(diags *diag.Diagnostics, address, id string) {
	target := address
	detail := fmt.Sprintf("%s already has an inbox.", address)
	if id != "" {
		target = id
		detail = fmt.Sprintf("%s already has an inbox (id %s).", address, id)
	}
	diags.AddAttributeError(path.Root("email_address"), "Inbox already exists",
		detail+" To manage it with Terraform, import it: terraform import resend_inbox.<name> "+target)
}

func (r *inboxResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state inboxModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in, err := r.client.SDK.Inboxes.GetWithContext(ctx, state.ID.ValueString())
	if err != nil {
		if resendx.IsNotFound(err) {
			tfx.RemoveResource(ctx, resp, state.ID.ValueString())
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading inbox", err)
		return
	}
	state.setFromGet(in)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	tfx.SetIdentityID(ctx, resp.Identity, in.Id, &resp.Diagnostics)
}

// Update changes name and from_name; a case-only address change sends nothing.
func (r *inboxResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state inboxModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	var body resend.UpdateInboxRequest
	if !sameText(plan.Name, state.Name) {
		body.Name = plan.Name.ValueString()
	}
	if !sameText(plan.FromName, state.FromName) {
		// A pointer to an empty string removes the from_name.
		fromName := plan.FromName.ValueString()
		body.FromName = &fromName
	}
	if body.Name != "" || body.FromName != nil {
		if _, err := r.client.SDK.Inboxes.UpdateWithContext(ctx, id, &body); err != nil {
			tfx.AddError(&resp.Diagnostics, "Updating inbox", err)
			return
		}
	}

	// If the read-back fails, state keeps what was written.
	newState := plan
	newState.ID = state.ID
	newState.DomainID = state.DomainID
	newState.CreatedAt = state.CreatedAt
	newState.ReceivingAddress = state.ReceivingAddress
	newState.Forwarding = state.Forwarding
	in, err := r.client.SDK.Inboxes.GetWithContext(ctx, id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading inbox after update", err)
	} else {
		newState.setFromGet(in)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	tfx.SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
}

func (r *inboxResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state inboxModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.SDK.Inboxes.RemoveWithContext(ctx, state.ID.ValueString()); err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Deleting inbox", err)
	}
}

// ImportState imports by inbox ID, email address or identity.
func (r *inboxResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	tfx.ImportIDOrIdentity(ctx, req, resp, func(ctx context.Context, idOrAddress string) (string, error) {
		in, err := r.client.SDK.Inboxes.GetWithContext(ctx, idOrAddress)
		return in.Id, err
	})
}
