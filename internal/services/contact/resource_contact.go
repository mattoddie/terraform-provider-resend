package contact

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
	_ resource.Resource                = (*contactResource)(nil)
	_ resource.ResourceWithConfigure   = (*contactResource)(nil)
	_ resource.ResourceWithImportState = (*contactResource)(nil)
	_ resource.ResourceWithIdentity    = (*contactResource)(nil)
)

// NewContactResource returns the resend_contact resource.
func NewContactResource() resource.Resource { return &contactResource{} }

type contactResource struct {
	client *clients.Clients
}

type contactModel struct {
	ID           types.String            `tfsdk:"id"`
	Email        tfx.LowercaseEqualValue `tfsdk:"email"`
	FirstName    types.String            `tfsdk:"first_name"`
	LastName     types.String            `tfsdk:"last_name"`
	Unsubscribed types.Bool              `tfsdk:"unsubscribed"`
	Properties   types.Dynamic           `tfsdk:"properties"`
	CreatedAt    types.String            `tfsdk:"created_at"`
}

// setFromAPI copies what the API returns for a contact, keeping m's email and
// properties as written when they mean the same (Resend lower-cases emails).
// Only m's property keys are read unless allProperties is true.
func (m *contactModel) setFromAPI(c resend.Contact, allProperties bool) {
	m.ID = types.StringValue(c.Id)
	if m.Email.IsNull() || m.Email.IsUnknown() || !strings.EqualFold(m.Email.ValueString(), c.Email) {
		m.Email = tfx.NewLowercaseEqualValue(c.Email)
	}
	m.FirstName = nameValue(c.FirstName)
	m.LastName = nameValue(c.LastName)
	m.Unsubscribed = types.BoolValue(c.Unsubscribed)
	m.Properties = propertiesValue(c.Properties, m.Properties, allProperties)
	m.CreatedAt = types.StringValue(c.CreatedAt)
}

// nameValue maps a first or last name to a value: Resend returns null or an
// empty string for none.
func nameValue(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return tfx.StringOrNull(*s)
}

func (r *contactResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_contact"
}

func (r *contactResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Manages one Resend contact: someone broadcasts can be sent to. Use it for " +
			"small, curated sets such as your team or test addresses; to load many, use the " +
			"`resend_contact_import` action, which keeps them out of state. Add the contact to segments with " +
			"`resend_contact_segment` and set topic subscriptions with `resend_contact_topic_subscription`. " +
			"Creating a contact for an email that already has one is an error, so Terraform never takes over " +
			"(and later deletes) a contact it did not create: import it instead.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the contact, assigned by Resend.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"email": schema.StringAttribute{
				MarkdownDescription: "The contact's email address, unique in the account. Resend stores it " +
					"lower-cased; a value differing only in case is the same address. **Changing it, other " +
					"than its case, forces a new contact**, as Resend's update API does not take an email: the " +
					"new contact has a new `id`, so `resend_contact_segment` and " +
					"`resend_contact_topic_subscription` resources that reference it are replaced too, and " +
					"segment memberships and topic subscriptions made outside Terraform are lost. It can also " +
					"be used to import the contact.",
				Required:   true,
				CustomType: tfx.LowercaseEqualType{},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIf(requiresReplaceUnlessCaseOnly, emailReplaceDescription, emailReplaceDescription),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(emailPattern), "must be an email address"),
				},
			},
			"first_name": schema.StringAttribute{
				MarkdownDescription: "The contact's first name. Updated in place; removing it clears it.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"last_name": schema.StringAttribute{
				MarkdownDescription: "The contact's last name. Updated in place; removing it clears it.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"unsubscribed": schema.BoolAttribute{
				MarkdownDescription: "Whether the contact is unsubscribed from all broadcasts. Resend's " +
					"default is `false`. Updated in place. Removing it keeps the current value; if the " +
					"contact unsubscribes themselves, that shows as a change to revert.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"properties": schema.DynamicAttribute{
				MarkdownDescription: "The contact's custom properties: an object (or map) from property key " +
					"to a string or number, such as `{ city = \"London\", age = 36 }`. Each key must be a " +
					"contact property defined in the account (see `resend_contact_property`), and each value " +
					"must suit its type: give a `number` property `36`, not `\"36\"`. The attribute is " +
					"dynamically typed so values can mix strings and numbers. **Only the keys you configure " +
					"are managed:** other properties on the contact (set elsewhere, or fallback values " +
					"Resend reports) are ignored. A configured property changed outside Terraform shows as a " +
					"change to revert. Updated in place; a key removed from `properties` is removed from the " +
					"contact. Omitting `properties` altogether, or removing it, manages none and leaves every " +
					"property on the contact as it is. After an import every property is read; if the " +
					"configuration omits `properties`, the first plan shows it changing to null, which " +
					"changes nothing in Resend.",
				Optional:   true,
				Validators: []validator.Dynamic{propertiesValidator{}},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the contact was created, as the API returns it.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
		},
	}
}

const emailReplaceDescription = "Changing the email, other than its case, forces a new contact."

func requiresReplaceUnlessCaseOnly(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = !strings.EqualFold(req.StateValue.ValueString(), req.PlanValue.ValueString())
}

func (r *contactResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = tfx.IDIdentitySchema("The ID of the contact, assigned by Resend.")
}

func (r *contactResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (r *contactResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan contactModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	props := propertiesRequest(plan.Properties, types.DynamicNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// Never take over an existing contact: only an import does. Resend
	// stores emails lower-cased, so look the email up the same way.
	email := plan.Email.ValueString()
	normalized := strings.ToLower(strings.TrimSpace(email))
	switch existing, err := r.client.SDK.Contacts.GetWithContext(ctx, &resend.GetContactOptions{Id: url.PathEscape(normalized)}); {
	case err == nil:
		addContactExists(&resp.Diagnostics, email, existing.Id)
		return
	case !resendx.IsNotFound(err):
		tfx.AddError(&resp.Diagnostics, "Checking whether the contact exists", err)
		return
	}
	created, err := r.client.SDK.Contacts.CreateWithContext(ctx, &resend.CreateContactRequest{
		Email:        email,
		FirstName:    plan.FirstName.ValueString(),
		LastName:     plan.LastName.ValueString(),
		Unsubscribed: plan.Unsubscribed.ValueBool(),
		Properties:   props,
	})
	if err != nil {
		// Someone may have created the contact between the check and now.
		if resendx.IsConflict(err) {
			addContactExists(&resp.Diagnostics, email, "")
			return
		}
		tfx.AddError(&resp.Diagnostics, "Creating contact", err)
		return
	}

	// The contact exists from here on, so state is always saved; if the
	// read-back fails, Terraform taints it.
	state := plan
	state.ID = types.StringValue(created.Id)
	state.CreatedAt = types.StringNull()
	if state.Unsubscribed.IsUnknown() {
		state.Unsubscribed = types.BoolValue(false)
	}
	defer tfx.SaveCreated(ctx, resp, &state, created.Id)

	// The create response has only the id; read the contact back.
	c, err := r.client.SDK.Contacts.GetWithContext(ctx, &resend.GetContactOptions{Id: url.PathEscape(created.Id)})
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading the new contact", err)
		return
	}
	state.setFromAPI(c, false)
}

// addContactExists reports that the email has a contact, which only an
// import may take over. id is empty when it is not known.
func addContactExists(diags *diag.Diagnostics, email, id string) {
	target := email
	detail := fmt.Sprintf("%s already has a contact.", email)
	if id != "" {
		target = id
		detail = fmt.Sprintf("%s already has a contact (id %s).", email, id)
	}
	diags.AddAttributeError(path.Root("email"), "Contact already exists",
		detail+" To manage it with Terraform, import it: terraform import resend_contact.<name> "+target)
}

func (r *contactResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state contactModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := r.client.SDK.Contacts.GetWithContext(ctx, &resend.GetContactOptions{Id: url.PathEscape(state.ID.ValueString())})
	if err != nil {
		if resendx.IsNotFound(err) {
			tfx.RemoveResource(ctx, resp, state.ID.ValueString())
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading contact", err)
		return
	}
	// The first read after an import takes every property: there is no
	// configuration yet to say which are managed.
	imported, diags := req.Private.GetKey(ctx, importedKey)
	resp.Diagnostics.Append(diags...)
	state.setFromAPI(c, len(imported) > 0)
	if len(imported) > 0 {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, importedKey, nil)...)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	tfx.SetIdentityID(ctx, resp.Identity, c.Id, &resp.Diagnostics)
}

func (r *contactResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state contactModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	props := propertiesRequest(plan.Properties, state.Properties, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	// Null names and removed properties are sent as null, clearing them.
	if err := r.client.X.UpdateContact(ctx, id, resendx.UpdateContactRequest{
		FirstName:    plan.FirstName.ValueStringPointer(),
		LastName:     plan.LastName.ValueStringPointer(),
		Unsubscribed: tfx.KnownBoolPointer(plan.Unsubscribed),
		Properties:   props,
	}); err != nil {
		tfx.AddError(&resp.Diagnostics, "Updating contact", err)
		return
	}

	// If the read-back fails, state keeps what was written.
	newState := plan
	newState.ID = state.ID
	newState.CreatedAt = state.CreatedAt
	if newState.Unsubscribed.IsUnknown() {
		newState.Unsubscribed = state.Unsubscribed
	}
	c, err := r.client.SDK.Contacts.GetWithContext(ctx, &resend.GetContactOptions{Id: url.PathEscape(id)})
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading contact after update", err)
	} else {
		newState.setFromAPI(c, false)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	tfx.SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
}

func (r *contactResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state contactModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.SDK.Contacts.RemoveWithContext(ctx, &resend.RemoveContactOptions{Id: url.PathEscape(state.ID.ValueString())})
	if err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Deleting contact", err)
	}
}

// importedKey is the private state key that marks a contact as just
// imported, so that the next Read takes all its properties.
const importedKey = "imported"

// ImportState imports by contact ID or email, or by identity.
func (r *contactResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	tfx.ImportIDOrIdentity(ctx, req, resp, func(ctx context.Context, idOrEmail string) (string, error) {
		c, err := r.client.SDK.Contacts.GetWithContext(ctx, &resend.GetContactOptions{Id: url.PathEscape(idOrEmail)})
		return c.Id, err
	})
	if !resp.Diagnostics.HasError() && resp.Private != nil {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, importedKey, []byte("true"))...)
	}
}
