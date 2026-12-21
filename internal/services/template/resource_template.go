package template

import (
	"context"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ resource.Resource                = (*templateResource)(nil)
	_ resource.ResourceWithConfigure   = (*templateResource)(nil)
	_ resource.ResourceWithImportState = (*templateResource)(nil)
	_ resource.ResourceWithIdentity    = (*templateResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*templateResource)(nil)
)

// NewTemplateResource returns the resend_template resource.
func NewTemplateResource() resource.Resource { return &templateResource{} }

type templateResource struct {
	client *clients.Clients
}

type templateModel struct {
	templateFields
	Publish types.Bool `tfsdk:"publish"`
}

// templateFields are shared with the data source: everything but publish.
type templateFields struct {
	ID                     types.String  `tfsdk:"id"`
	Name                   types.String  `tfsdk:"name"`
	Alias                  types.String  `tfsdk:"alias"`
	From                   types.String  `tfsdk:"from"`
	Subject                types.String  `tfsdk:"subject"`
	ReplyTo                types.List    `tfsdk:"reply_to"`
	HTML                   types.String  `tfsdk:"html"`
	Text                   types.String  `tfsdk:"text"`
	Variables              types.Dynamic `tfsdk:"variables"`
	Status                 types.String  `tfsdk:"status"`
	CurrentVersionID       types.String  `tfsdk:"current_version_id"`
	PublishedAt            types.String  `tfsdk:"published_at"`
	HasUnpublishedVersions types.Bool    `tfsdk:"has_unpublished_versions"`
	CreatedAt              types.String  `tfsdk:"created_at"`
	UpdatedAt              types.String  `tfsdk:"updated_at"`
}

// templateFieldsFromAPI maps a template with no prior values (import, data
// source).
func templateFieldsFromAPI(t resendx.Template) templateFields {
	f := templateFields{
		Alias:     types.StringNull(),
		From:      types.StringNull(),
		Subject:   types.StringNull(),
		Text:      types.StringNull(),
		ReplyTo:   types.ListNull(types.StringType),
		Variables: types.DynamicNull(),
	}
	f.setFromAPI(t)
	return f
}

// setFromAPI copies the API's template into m (publish is not returned). The
// API's nulls and fallback values are matched to m's values, so the read-back
// does not differ from the configuration.
func (m *templateFields) setFromAPI(t resendx.Template) {
	m.ID = types.StringValue(t.ID)
	m.Name = types.StringValue(t.Name)
	m.Alias = optString(t.Alias, m.Alias)
	m.From = optString(t.From, m.From)
	m.Subject = optString(t.Subject, m.Subject)
	m.ReplyTo = replyToValue(t.ReplyTo, m.ReplyTo)
	m.HTML = types.StringValue(t.HTML)
	m.Text = optString(t.Text, m.Text)
	m.Variables = variablesValue(t.Variables, m.Variables)
	m.Status = types.StringValue(t.Status)
	m.CurrentVersionID = tfx.StringOrNull(t.CurrentVersionID)
	m.PublishedAt = types.StringPointerValue(t.PublishedAt)
	m.HasUnpublishedVersions = types.BoolValue(t.HasUnpublishedVersions)
	m.CreatedAt = types.StringValue(t.CreatedAt)
	m.UpdatedAt = types.StringValue(t.UpdatedAt)
}

// nullUnknowns nulls still-unknown computed values so partial state can be saved.
func (m *templateModel) nullUnknowns() {
	for _, s := range []*types.String{&m.Text, &m.Status, &m.CurrentVersionID, &m.PublishedAt, &m.CreatedAt, &m.UpdatedAt} {
		if s.IsUnknown() {
			*s = types.StringNull()
		}
	}
	if m.HasUnpublishedVersions.IsUnknown() {
		m.HasUnpublishedVersions = types.BoolNull()
	}
}

// contentChanged reports whether any attribute sent to the API differs.
func (m templateModel) contentChanged(o templateModel) bool {
	repliesEqual := func(a, b types.List) bool {
		return a.Equal(b) || (len(a.Elements()) == 0 && len(b.Elements()) == 0)
	}
	return !m.Name.Equal(o.Name) || !m.Alias.Equal(o.Alias) || !m.From.Equal(o.From) || !m.Subject.Equal(o.Subject) ||
		!m.HTML.Equal(o.HTML) || !m.Text.Equal(o.Text) ||
		!repliesEqual(m.ReplyTo, o.ReplyTo) || !variablesEqual(m.Variables, o.Variables)
}

// needsPublish reports whether the template has unpublished changes.
func (m templateModel) needsPublish() bool {
	return m.HasUnpublishedVersions.ValueBool() || m.Status.ValueString() != statusPublished
}

func (r *templateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_template"
}

func (r *templateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	const clearing = " Removing it clears it."
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Manages a template: reusable email content with variables, referenced by ID or alias " +
			"from emails and broadcasts. Only the published version is sent. By default (`publish = true`) the " +
			"provider publishes after every create and change; with `false` it saves drafts only. Changes made " +
			"outside Terraform are unpublished versions, and the next apply republishes the configured template.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the template, assigned by Resend.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the template. Updated in place.",
				Required:            true,
				Validators:          nonEmpty,
			},
			"alias": schema.StringAttribute{
				MarkdownDescription: "A unique alias usable instead of the ID when sending or importing. Updated in " +
					"place." + clearing,
				Optional:   true,
				Validators: nonEmpty,
			},
			"from": schema.StringAttribute{
				MarkdownDescription: "The default sender, for example `Acme <hello@example.com>`, which a send may " +
					"override. Updated in place." + clearing,
				Optional:   true,
				Validators: nonEmpty,
			},
			"subject": schema.StringAttribute{
				MarkdownDescription: "The default subject, which a send may override. Updated in place." + clearing,
				Optional:            true,
				Validators:          nonEmpty,
			},
			"reply_to": schema.ListAttribute{
				MarkdownDescription: "The default reply-to addresses. Updated in place." + clearing,
				ElementType:         types.StringType,
				Optional:            true,
				Validators:          []validator.List{listvalidator.NoNullValues(), listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"html": schema.StringAttribute{
				MarkdownDescription: "The HTML body. Every variable used in it (`{{{NAME}}}`) must be declared in " +
					"`variables`, or Resend rejects it. Updated in place.",
				Required:   true,
				Validators: nonEmpty,
			},
			"text": schema.StringAttribute{
				MarkdownDescription: "The plain-text body. When unset, Resend generates it from `html` (regenerated when " +
					"`html` changes) and it is stored here. Set it to manage it yourself (`\"\"` turns plain text off); " +
					"removing it later keeps the current text. Updated in place.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.String{textFollowsHTML{}},
			},
			"variables": schema.DynamicAttribute{
				MarkdownDescription: "The declared variables: a list of objects with `key` (the name in the HTML, such " +
					"as `NAME`), `type` (`string`, `number`, `boolean`, `object` or `list`) and optional " +
					"`fallback_value`, used when a send omits the variable and matching `type`. For example " +
					"`[{ key = \"NAME\", type = \"string\", fallback_value = \"friend\" }]`. Dynamically typed so each " +
					"fallback can have its own type; the shape is still validated. Updated in place." + clearing,
				Optional:   true,
				Validators: []validator.Dynamic{variablesValidator{}},
			},
			"publish": schema.BoolAttribute{
				MarkdownDescription: "Whether to publish after every create and change. Defaults to `true`, and then any " +
					"unpublished changes (for example from the dashboard) are published on the next apply. With " +
					"`false`, changes stay drafts until published (here, with `resend_template_publish` or in the " +
					"dashboard). Not returned by the API: `true` after import.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "`draft` until first published, then `published`.",
				Computed:            true,
			},
			"current_version_id": schema.StringAttribute{
				MarkdownDescription: "The current version's ID; changes on publish.",
				Computed:            true,
			},
			"published_at": schema.StringAttribute{
				MarkdownDescription: "When last published, as the API returns it; null until first published.",
				Computed:            true,
			},
			"has_unpublished_versions": schema.BoolAttribute{
				MarkdownDescription: "Whether there are unpublished changes; with `publish = true`, the next apply " +
					"publishes them.",
				Computed: true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the template was created, as the API returns it (for example " +
					"`2023-04-06T23:09:49.093947+00:00`).",
				Computed:      true,
				PlanModifiers: []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "When the template was last changed, as the API returns it.",
				Computed:            true,
			},
		},
	}
}

// textFollowsHTML keeps unconfigured text from state unless html changes, when
// Resend regenerates it and it is unknown until apply.
type textFollowsHTML struct{}

func (textFollowsHTML) Description(context.Context) string {
	return "Keeps the generated text unless html changes."
}

func (m textFollowsHTML) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (textFollowsHTML) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var planHTML, stateHTML types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("html"), &planHTML)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("html"), &stateHTML)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !planHTML.IsUnknown() && planHTML.Equal(stateHTML) {
		resp.PlanValue = req.StateValue
	}
}

func (r *templateResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = tfx.IDIdentitySchema("The ID of the template, assigned by Resend.")
}

func (r *templateResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

// ModifyPlan plans a publish-only update when publish is true and the
// refreshed template has unpublished versions (or was never published),
// though the configuration is unchanged.
func (r *templateResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}
	var plan, state templateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Computed values are known only when nothing else is planned to change.
	if plan.Publish.IsUnknown() || !plan.Publish.ValueBool() || plan.HasUnpublishedVersions.IsUnknown() ||
		!state.needsPublish() {
		return
	}
	// Unknown publish results make the plan an update.
	plan.HasUnpublishedVersions = types.BoolUnknown()
	plan.Status = types.StringUnknown()
	plan.CurrentVersionID = types.StringUnknown()
	plan.PublishedAt = types.StringUnknown()
	plan.UpdatedAt = types.StringUnknown()
	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}

func (r *templateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config templateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := &resend.CreateTemplateRequest{
		Name:    plan.Name.ValueString(),
		Alias:   plan.Alias.ValueString(),
		From:    plan.From.ValueString(),
		Subject: plan.Subject.ValueString(),
		ReplyTo: replyToRequest(ctx, plan.ReplyTo, &resp.Diagnostics),
		Html:    plan.HTML.ValueString(),
	}
	if !config.Text.IsNull() {
		body.SetText(config.Text.ValueString())
	}
	var diags diag.Diagnostics
	body.Variables, diags = variableRequests(plan.Variables)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.SDK.Templates.CreateWithContext(ctx, body)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Creating template", err)
		return
	}
	id := created.Id

	// The template exists, so state is always saved (as a draft until the
	// read-back); a later failure taints it.
	state := plan
	state.ID = types.StringValue(id)
	state.Status = types.StringValue("draft")
	state.HasUnpublishedVersions = types.BoolValue(true)
	state.nullUnknowns()
	defer tfx.SaveCreated(ctx, resp, &state, id)

	if plan.Publish.ValueBool() {
		if _, err := r.client.SDK.Templates.PublishWithContext(ctx, url.PathEscape(id)); err != nil {
			tfx.AddError(&resp.Diagnostics, "Publishing the new template", err)
		} else {
			state.Status = types.StringValue(statusPublished)
			state.HasUnpublishedVersions = types.BoolValue(false)
		}
	}

	// The create response has only the id; read back even if publishing failed.
	t, err := r.client.X.GetTemplate(ctx, id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading the new template", err)
		return
	}
	state.setFromAPI(t)
}

func (r *templateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state templateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	t, err := r.client.X.GetTemplate(ctx, state.ID.ValueString())
	if err != nil {
		if resendx.IsNotFound(err) {
			tfx.RemoveResource(ctx, resp, state.ID.ValueString())
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading template", err)
		return
	}
	state.setFromAPI(t)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	tfx.SetIdentityID(ctx, resp.Identity, t.ID, &resp.Diagnostics)
}

func (r *templateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, config templateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()

	// For a publish-only update the template is not written.
	changed := plan.contentChanged(state)
	if changed {
		body := resendx.UpdateTemplateRequest{
			Name:    plan.Name.ValueString(),
			HTML:    plan.HTML.ValueString(),
			Alias:   plan.Alias.ValueStringPointer(),
			From:    plan.From.ValueStringPointer(),
			Subject: plan.Subject.ValueStringPointer(),
			ReplyTo: replyToList(ctx, plan.ReplyTo, &resp.Diagnostics),
		}
		if !config.Text.IsNull() {
			body.Text, body.TextSet = config.Text.ValueStringPointer(), true
		}
		var diags diag.Diagnostics
		body.Variables, diags = variableRequests(plan.Variables)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		if err := r.client.X.UpdateTemplate(ctx, id, body); err != nil {
			tfx.AddError(&resp.Diagnostics, "Updating template", err)
			return
		}
	}

	// State if the read-back fails: the plan plus what the writes left.
	newState := plan
	newState.ID = state.ID
	newState.CreatedAt = state.CreatedAt
	newState.Status, newState.CurrentVersionID, newState.PublishedAt = state.Status, state.CurrentVersionID, state.PublishedAt
	newState.HasUnpublishedVersions = state.HasUnpublishedVersions
	if changed {
		newState.HasUnpublishedVersions = types.BoolValue(true)
	}
	if newState.Text.IsUnknown() {
		newState.Text = state.Text
	}

	if plan.Publish.ValueBool() && (changed || state.needsPublish()) {
		if _, err := r.client.SDK.Templates.PublishWithContext(ctx, url.PathEscape(id)); err != nil {
			tfx.AddError(&resp.Diagnostics, "Publishing template", err)
		} else {
			newState.Status = types.StringValue(statusPublished)
			newState.HasUnpublishedVersions = types.BoolValue(false)
		}
	}

	newState.UpdatedAt = state.UpdatedAt
	t, err := r.client.X.GetTemplate(ctx, id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading template after update", err)
	} else {
		newState.setFromAPI(t)
	}
	newState.nullUnknowns()
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	tfx.SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
}

func (r *templateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state templateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.SDK.Templates.RemoveWithContext(ctx, url.PathEscape(state.ID.ValueString())); err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Deleting template", err)
	}
}

// ImportState imports by template ID, alias or identity.
func (r *templateResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	tfx.ImportIDOrIdentity(ctx, req, resp, func(ctx context.Context, idOrAlias string) (string, error) {
		t, err := r.client.X.GetTemplate(ctx, idOrAlias)
		return t.ID, err
	})
	if resp.Diagnostics.HasError() {
		return
	}
	// publish is not returned; import uses the default.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("publish"), true)...)
}
