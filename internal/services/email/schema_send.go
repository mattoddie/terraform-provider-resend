package email

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// maxRecipients is the most addresses Resend takes in to.
const maxRecipients = 50

// tagPattern is what Resend allows in a tag's name and value.
var tagPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

// idempotencyKeyDescription documents idempotency_key on both send actions.
const idempotencyKeyDescription = "The `Idempotency-Key`, 1 to 256 characters. Defaults to the hex `sha256` of " +
	"the canonical JSON request, so an identical send within Resend's 24-hour window is delivered once, and the " +
	"provider can safely retry after network or server errors. Set your own key, for example with a timestamp " +
	"(`\"welcome-${formatdate(\"YYYYMMDDhhmm\", plantimestamp())}\"`), to send the same email again within the " +
	"window. Resend rejects a key reused with a different request."

// sibling matches a sibling attribute, at the root of resend_email_send or
// inside an email of resend_email_batch_send.
func sibling(name string) path.Expression { return path.MatchRelative().AtParent().AtName(name) }

// sendEmailAttributes returns one email's attributes: resend_email_send's
// schema, or a resend_email_batch_send item when batch is true. Batch items
// lack attachments and idempotency_key (Resend doesn't take them per email),
// and their template variables are a JSON string because a
// dynamic value cannot sit inside a list.
func sendEmailAttributes(batch bool) map[string]schema.Attribute {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	addresses := func(what string) schema.ListAttribute {
		return schema.ListAttribute{
			MarkdownDescription: what,
			ElementType:         types.StringType,
			Optional:            true,
			Validators: []validator.List{
				listvalidator.NoNullValues(),
				listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
			},
		}
	}
	variables := schema.Attribute(schema.DynamicAttribute{
		MarkdownDescription: "Template variable values, as an object such as `{ name = \"Ann\", seats = 3 }`; values keep " +
			"their JSON types. Variables left out take the template's fallback values.",
		Optional:   true,
		Validators: []validator.Dynamic{objectDynamic{}},
	})
	if batch {
		variables = schema.StringAttribute{
			MarkdownDescription: "Template variable values, as a JSON object string such as " +
				"`jsonencode({ name = \"Ann\", seats = 3 })`. Prefer `jsonencode()` to hand-written JSON: the " +
				"default idempotency key hashes the JSON as written, so `3` and `3.0` give different keys. " +
				"Variables left out take the template's fallback values.",
			CustomType: jsontypes.NormalizedType{},
			Optional:   true,
			Validators: []validator.String{jsonObject{}},
		}
	}
	attrs := map[string]schema.Attribute{
		"from": schema.StringAttribute{
			MarkdownDescription: "The sender, as an address (`hello@example.com`) or with a name " +
				"(`Acme <hello@example.com>`). Its domain must be verified in Resend. Required unless `template` " +
				"is set, in which case it overrides the template's sender; without it, the template's `from` is " +
				"used, and Resend rejects the email if the template has none.",
			Optional:   true,
			Validators: []validator.String{stringvalidator.LengthAtLeast(1), stringvalidator.AtLeastOneOf(sibling("template"))},
		},
		"to": schema.ListAttribute{
			MarkdownDescription: fmt.Sprintf("The recipients' addresses, 1 to %d.", maxRecipients),
			ElementType:         types.StringType,
			Required:            true,
			Validators: []validator.List{
				listvalidator.SizeBetween(1, maxRecipients),
				listvalidator.NoNullValues(),
				listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
			},
		},
		"subject": schema.StringAttribute{
			MarkdownDescription: "The subject. Required unless `template` is set, in which case it overrides the " +
				"template's subject.",
			Optional:   true,
			Validators: []validator.String{stringvalidator.LengthAtLeast(1), stringvalidator.AtLeastOneOf(sibling("template"))},
		},
		"cc":       addresses("Addresses to copy the email to."),
		"bcc":      addresses("Addresses to blind-copy the email to."),
		"reply_to": addresses("Addresses replies should go to."),
		"html": schema.StringAttribute{
			MarkdownDescription: "The HTML body. Conflicts with `template`. If `text` is unset, Resend generates it " +
				"from this.",
			Optional:   true,
			Validators: []validator.String{stringvalidator.LengthAtLeast(1), stringvalidator.ConflictsWith(sibling("template"))},
		},
		"text": schema.StringAttribute{
			MarkdownDescription: "The plain-text body. Conflicts with `template`.",
			Optional:            true,
			Validators:          []validator.String{stringvalidator.LengthAtLeast(1), stringvalidator.ConflictsWith(sibling("template"))},
		},
		"template": schema.SingleNestedAttribute{
			MarkdownDescription: "A published template to send instead of `html` and `text`. One of `html`, `text` " +
				"and `template` must be set.",
			Optional: true,
			Attributes: map[string]schema.Attribute{
				"id": schema.StringAttribute{
					MarkdownDescription: "The ID or alias of the template (see `resend_template`). Only published " +
						"templates can be sent.",
					Required:   true,
					Validators: nonEmpty,
				},
				"variables": variables,
			},
			Validators: []validator.Object{objectvalidator.AtLeastOneOf(sibling("html"), sibling("text"))},
		},
		"headers": schema.MapAttribute{
			MarkdownDescription: "Custom headers by name, for example `{ \"X-Entity-Ref-ID\" = \"123\" }`.",
			ElementType:         types.StringType,
			Optional:            true,
			Validators:          []validator.Map{mapvalidator.NoNullValues()},
		},
		"tags": schema.ListNestedAttribute{
			MarkdownDescription: "Tags, passed on in webhook events.",
			Optional:            true,
			NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{
					MarkdownDescription: "The tag's name: 1 to 256 ASCII letters, digits, underscores or dashes.",
					Required:            true,
					Validators:          []validator.String{tagValue()},
				},
				"value": schema.StringAttribute{
					MarkdownDescription: "The tag's value: 1 to 256 ASCII letters, digits, underscores or dashes.",
					Required:            true,
					Validators:          []validator.String{tagValue()},
				},
			}},
		},
		"topic_id": schema.StringAttribute{
			MarkdownDescription: "A topic ID (see `resend_topic`) to send under. Resend honours recipients' " +
				"subscriptions to it and adds an unsubscribe link.",
			Optional:   true,
			Validators: nonEmpty,
		},
		"scheduled_at": schema.StringAttribute{
			MarkdownDescription: "When to send, up to 30 days ahead: an RFC 3339 timestamp (`2026-12-25T09:00:00Z`) " +
				"or natural language (`in 1 hour`), passed to Resend as is. Omit to send at once. Change or cancel " +
				"with `resend_email_reschedule` or `resend_email_cancel` until sent.",
			Optional:   true,
			Validators: nonEmpty,
		},
	}
	if batch {
		return attrs
	}
	attrs["attachments"] = schema.ListNestedAttribute{
		MarkdownDescription: "Files to attach, up to 40 MB in all after Base64 encoding.",
		Optional:            true,
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"filename": schema.StringAttribute{
				MarkdownDescription: "The file name shown in the email; its extension sets the content type when " +
					"`content_type` is unset.",
				Optional:   true,
				Validators: nonEmpty,
			},
			"content": schema.StringAttribute{
				MarkdownDescription: "The Base64-encoded content, for example `filebase64(\"invoice.pdf\")`. Exactly one " +
					"of `content` and `path` must be set. **The content is part of the plan:** `sensitive()` hides " +
					"it from output, but a plan saved with `-out` contains it, and action arguments cannot be " +
					"write-only. Prefer `path` for anything confidential.",
				Optional:   true,
				Validators: []validator.String{base64Content{}},
			},
			"path": schema.StringAttribute{
				MarkdownDescription: "A URL Resend downloads the file from. Exactly one of `content` and `path` must " +
					"be set.",
				Optional:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1), stringvalidator.ExactlyOneOf(sibling("content"))},
			},
			"content_type": schema.StringAttribute{
				MarkdownDescription: "The MIME type, for example `application/pdf`. Derived from `filename` when unset.",
				Optional:            true,
				Validators:          nonEmpty,
			},
			"content_id": schema.StringAttribute{
				MarkdownDescription: "Makes the attachment inline; reference it in `html` as " +
					"`<img src=\"cid:<content_id>\">`.",
				Optional:   true,
				Validators: nonEmpty,
			},
		}},
	}
	attrs["idempotency_key"] = schema.StringAttribute{
		MarkdownDescription: idempotencyKeyDescription,
		Optional:            true,
		Validators:          []validator.String{stringvalidator.LengthBetween(1, 256)},
	}
	return attrs
}

func tagValue() validator.String {
	return stringvalidator.RegexMatches(tagPattern, "must be 1 to 256 ASCII letters, digits, underscores or dashes")
}

// base64Content requires a known string to be standard Base64.
type base64Content struct{}

func (base64Content) Description(context.Context) string { return "must be Base64-encoded" }

func (v base64Content) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (base64Content) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	s := req.ConfigValue.ValueString()
	if s == "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid attachment content", "The content must not be empty.")
		return
	}
	if _, err := base64.StdEncoding.DecodeString(s); err != nil {
		// The value may be sensitive, so the message does not repeat it.
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid attachment content",
			"The content must be Base64-encoded, for example with filebase64() or base64encode().")
	}
}

// objectDynamic requires a known dynamic value to be an object or a map.
type objectDynamic struct{}

func (objectDynamic) Description(context.Context) string { return "must be an object" }

func (v objectDynamic) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (objectDynamic) ValidateDynamic(ctx context.Context, req validator.DynamicRequest, resp *validator.DynamicResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || req.ConfigValue.IsUnderlyingValueNull() ||
		req.ConfigValue.IsUnderlyingValueUnknown() {
		return
	}
	if !tfx.IsObjectType(req.ConfigValue.UnderlyingValue().Type(ctx).TerraformType(ctx)) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid template variables",
			fmt.Sprintf("Attribute %s must be an object, such as { name = \"Ann\" }.", req.Path))
	}
}

// jsonObject requires a known JSON string to hold an object.
type jsonObject struct{}

func (jsonObject) Description(context.Context) string { return "must be a JSON object" }

func (v jsonObject) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (jsonObject) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &obj); err != nil || obj == nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid template variables",
			fmt.Sprintf("Attribute %s must be a JSON object, such as jsonencode({ name = \"Ann\" }).", req.Path))
	}
}
