package event

import (
	"context"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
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
	_ resource.Resource                = (*eventResource)(nil)
	_ resource.ResourceWithConfigure   = (*eventResource)(nil)
	_ resource.ResourceWithImportState = (*eventResource)(nil)
	_ resource.ResourceWithIdentity    = (*eventResource)(nil)
)

// NewEventResource returns the resend_event resource.
func NewEventResource() resource.Resource { return &eventResource{} }

type eventResource struct {
	client *clients.Clients
}

func (r *eventResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_event"
}

func (r *eventResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Manages an event definition: a named event, such as `user.created`, that your " +
			"application sends (via `resend_event_send` or the API) to start or resume a `resend_automation`. An " +
			"optional schema declares the payload property types.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the event, assigned by Resend.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The event name, for example `user.created`; unique in the account, so creating " +
					"one whose name is taken fails: import it instead. The `resend:` prefix is reserved. **Changing it " +
					"forces a new event.**",
				Required: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					notReserved{},
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"schema": schema.MapAttribute{
				MarkdownDescription: "Payload property names mapped to types: `string`, `number`, `boolean` or `date`. " +
					"Updated in place. Omit for no schema (an empty map is rejected); removing it clears the schema.",
				ElementType: types.StringType,
				Optional:    true,
				Validators: []validator.Map{
					mapvalidator.SizeAtLeast(1),
					mapvalidator.ValueStringsAre(stringvalidator.OneOf(schemaTypes...)),
				},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the event was created, as the API returns it.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
		},
	}
}

func (r *eventResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = tfx.IDIdentitySchema("The ID of the event, assigned by Resend.")
}

func (r *eventResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (r *eventResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan eventModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := &resend.CreateEventRequest{
		Name:   plan.Name.ValueString(),
		Schema: schemaMap(ctx, plan.Schema, &resp.Diagnostics),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.SDK.Events.CreateWithContext(ctx, body)
	if err != nil {
		// Never adopt an existing event: Terraform would delete it on destroy.
		if resendx.IsConflict(err) {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Event already exists",
				fmt.Sprintf("An event named %q already exists. To manage it with Terraform, import it: "+
					"terraform import resend_event.<name> %s", body.Name, body.Name))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Creating event", err)
		return
	}
	id := created.Id

	// The event exists, so state is always saved; a failed read-back taints it.
	state := plan
	state.ID = types.StringValue(id)
	state.CreatedAt = types.StringNull()
	defer tfx.SaveCreated(ctx, resp, &state, id)

	// The create response has only the id.
	e, err := r.client.X.GetEvent(ctx, id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading the new event", err)
		return
	}
	state.setFromAPI(e)
}

func (r *eventResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state eventModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	e, err := r.client.X.GetEvent(ctx, state.ID.ValueString())
	if err != nil {
		if resendx.IsNotFound(err) {
			tfx.RemoveResource(ctx, resp, state.ID.ValueString())
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading event", err)
		return
	}
	state.setFromAPI(e)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	tfx.SetIdentityID(ctx, resp.Identity, e.Id, &resp.Diagnostics)
}

// Update replaces the event's schema; a new name forces a new event.
func (r *eventResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state eventModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	body := resendx.UpdateEventRequest{Schema: schemaMap(ctx, plan.Schema, &resp.Diagnostics)}
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.X.UpdateEvent(ctx, id, body); err != nil {
		tfx.AddError(&resp.Diagnostics, "Updating event", err)
		return
	}

	// If the read-back fails, state keeps what was written.
	newState := plan
	newState.ID, newState.CreatedAt = state.ID, state.CreatedAt
	e, err := r.client.X.GetEvent(ctx, id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading event after update", err)
	} else {
		newState.setFromAPI(e)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	tfx.SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
}

func (r *eventResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state eventModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.SDK.Events.RemoveWithContext(ctx, url.PathEscape(state.ID.ValueString())); err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Deleting event", err)
	}
}

// ImportState imports by event ID, name or identity.
func (r *eventResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	tfx.ImportIDOrIdentity(ctx, req, resp, func(ctx context.Context, idOrName string) (string, error) {
		e, err := r.client.X.GetEvent(ctx, idOrName)
		return e.Id, err
	})
}
