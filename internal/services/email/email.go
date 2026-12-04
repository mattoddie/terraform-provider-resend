// Package email implements the resend_email_send, _batch_send, _cancel and
// _reschedule actions and the resend_email and resend_received_email data
// sources.
//
// Sends are actions, not resources: sent email cannot be updated or deleted,
// and a resource would resend mail whenever it was replaced.
package email

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// emailFields are shared by resend_email_send and batch items.
type emailFields struct {
	From        types.String            `tfsdk:"from"`
	To          []types.String          `tfsdk:"to"`
	Subject     types.String            `tfsdk:"subject"`
	Cc          []types.String          `tfsdk:"cc"`
	Bcc         []types.String          `tfsdk:"bcc"`
	ReplyTo     []types.String          `tfsdk:"reply_to"`
	HTML        types.String            `tfsdk:"html"`
	Text        types.String            `tfsdk:"text"`
	Headers     map[string]types.String `tfsdk:"headers"`
	Tags        []tagModel              `tfsdk:"tags"`
	TopicID     types.String            `tfsdk:"topic_id"`
	ScheduledAt types.String            `tfsdk:"scheduled_at"`
}

type tagModel struct {
	Name  types.String `tfsdk:"name"`
	Value types.String `tfsdk:"value"`
}

// sendTemplateModel is resend_email_send's template; variables are dynamic.
type sendTemplateModel struct {
	ID        types.String  `tfsdk:"id"`
	Variables types.Dynamic `tfsdk:"variables"`
}

// batchTemplateModel is a batch item's template. A dynamic value cannot sit
// inside a list, so variables are a JSON string.
type batchTemplateModel struct {
	ID        types.String         `tfsdk:"id"`
	Variables jsontypes.Normalized `tfsdk:"variables"`
}

type attachmentModel struct {
	Filename    types.String `tfsdk:"filename"`
	Content     types.String `tfsdk:"content"`
	Path        types.String `tfsdk:"path"`
	ContentType types.String `tfsdk:"content_type"`
	ContentID   types.String `tfsdk:"content_id"`
}

// requestBody returns the POST /emails body, omitting unset fields.
func (f emailFields) requestBody() map[string]any {
	body := map[string]any{"to": stringValues(f.To)}
	setString(body, "from", f.From)
	setString(body, "subject", f.Subject)
	setList(body, "cc", f.Cc)
	setList(body, "bcc", f.Bcc)
	setList(body, "reply_to", f.ReplyTo)
	setString(body, "html", f.HTML)
	setString(body, "text", f.Text)
	setString(body, "topic_id", f.TopicID)
	setString(body, "scheduled_at", f.ScheduledAt)
	if len(f.Headers) > 0 {
		h := make(map[string]any, len(f.Headers))
		for k, v := range f.Headers {
			h[k] = v.ValueString()
		}
		body["headers"] = h
	}
	if len(f.Tags) > 0 {
		tags := make([]any, len(f.Tags))
		for i, t := range f.Tags {
			tags[i] = map[string]any{"name": t.Name.ValueString(), "value": t.Value.ValueString()}
		}
		body["tags"] = tags
	}
	return body
}

// sendRequest returns the body of POST /emails for resend_email_send.
func sendRequest(ctx context.Context, m sendModel) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics
	body := m.requestBody()
	if m.Template != nil {
		t := map[string]any{"id": m.Template.ID.ValueString()}
		vars, err := tfx.DynamicObject(ctx, m.Template.Variables, "the template variables")
		if err != nil {
			diags.AddAttributeError(path.Root("template").AtName("variables"), "Invalid template variables", err.Error())
			return nil, diags
		}
		if vars != nil {
			t["variables"] = vars
		}
		body["template"] = t
	}
	if len(m.Attachments) > 0 {
		atts := make([]any, len(m.Attachments))
		for i, a := range m.Attachments {
			att := map[string]any{}
			setString(att, "filename", a.Filename)
			setString(att, "content", a.Content)
			setString(att, "path", a.Path)
			setString(att, "content_type", a.ContentType)
			setString(att, "content_id", a.ContentID)
			atts[i] = att
		}
		body["attachments"] = atts
	}
	return body, diags
}

// batchRequest returns the body of POST /emails/batch.
func batchRequest(m batchModel) ([]any, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := make([]any, len(m.Emails))
	for i, e := range m.Emails {
		body := e.requestBody()
		if e.Template != nil {
			t := map[string]any{"id": e.Template.ID.ValueString()}
			if !e.Template.Variables.IsNull() {
				var vars map[string]any
				dec := json.NewDecoder(strings.NewReader(e.Template.Variables.ValueString()))
				dec.UseNumber()
				if err := dec.Decode(&vars); err != nil {
					diags.AddAttributeError(path.Root("emails").AtListIndex(i).AtName("template").AtName("variables"),
						"Invalid template variables", "The variables must be a JSON object: "+err.Error())
					return nil, diags
				}
				if vars != nil {
					t["variables"] = vars
				}
			}
			body["template"] = t
		}
		out[i] = body
	}
	return out, diags
}

// canonicalJSON encodes v with sorted keys and no whitespace, so equal
// requests give equal bytes.
func canonicalJSON(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encoding the request: %w", err)
	}
	return b, nil
}

// idempotencyKey returns the explicit key, or by default the hex SHA-256 of
// the canonical JSON request body.
func idempotencyKey(explicit types.String, body []byte) string {
	if k := explicit.ValueString(); k != "" {
		return k
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func stringValues(l []types.String) []any {
	out := make([]any, len(l))
	for i, s := range l {
		out[i] = s.ValueString()
	}
	return out
}

func setString(m map[string]any, key string, v types.String) {
	if !v.IsNull() && !v.IsUnknown() {
		m[key] = v.ValueString()
	}
}

func setList(m map[string]any, key string, l []types.String) {
	if len(l) > 0 {
		m[key] = stringValues(l)
	}
}
