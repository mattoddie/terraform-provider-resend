package email_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

func str(s string) knownvalue.Check { return knownvalue.StringExact(s) }

func strs(s ...string) knownvalue.Check {
	checks := make([]knownvalue.Check, len(s))
	for i, v := range s {
		checks[i] = str(v)
	}
	return knownvalue.ListExact(checks)
}

func TestAccEmailDataSource_basic(t *testing.T) {
	acctest.SkipIfReal(t, "reads an email seeded in the fake")
	id := acctest.Fake().Seed(fakeresend.EmailsCollection, map[string]any{
		"from": "Acme <hello@example.com>", "to": []any{"someone@example.com"}, "cc": []any{"cc@example.com"},
		"bcc": nil, "reply_to": []any{nil}, "subject": "Welcome", "html": "<p>Hi</p>", "text": nil,
		"last_event": "delivered", "scheduled_at": nil, "message_id": "<m1@example.com>",
		"created_at": "2026-12-04 10:00:00.000000+00",
		"tags":       []any{map[string]any{"name": "category", "value": "welcome"}},
		"attachments": []any{map[string]any{
			"id": "att-1", "filename": "invoice.pdf", "content_type": "application/pdf",
			"content_disposition": "attachment", "content_id": nil,
			"download_url": "https://cdn.example.com/signed?token=secret", "expires_at": "2026-12-04 11:00:00+00",
		}},
	})
	const ds = "data.resend_email.test"
	dataCase(t, resource.TestStep{
		Config: fmt.Sprintf(`data "resend_email" "test" { id = %q }`, id),
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("from"), str("Acme <hello@example.com>")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("to"), strs("someone@example.com")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("cc"), strs("cc@example.com")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("bcc"), knownvalue.Null()),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("reply_to"), knownvalue.ListExact(nil)),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("subject"), str("Welcome")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("html"), str("<p>Hi</p>")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("text"), knownvalue.Null()),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("last_event"), str("delivered")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("scheduled_at"), knownvalue.Null()),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("message_id"), str("<m1@example.com>")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("created_at"), str("2026-12-04 10:00:00.000000+00")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("tags"), knownvalue.ListExact([]knownvalue.Check{
				knownvalue.ObjectExact(map[string]knownvalue.Check{"name": str("category"), "value": str("welcome")}),
			})),
			// Metadata only: no download URL, which is a signed link to the content.
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("attachments"), knownvalue.ListExact([]knownvalue.Check{
				knownvalue.ObjectExact(map[string]knownvalue.Check{
					"id": str("att-1"), "filename": str("invoice.pdf"), "content_type": str("application/pdf"),
					"content_disposition": str("attachment"), "content_id": knownvalue.Null(),
				}),
			})),
		},
	})
}

func TestAccEmailDataSource_notFound(t *testing.T) {
	dataCase(t, resource.TestStep{
		Config:      `data "resend_email" "test" { id = "d91cd9bd-1176-453e-8fc1-35364d380206" }`,
		ExpectError: regexp.MustCompile(`No email sent through Resend has the ID`),
	})
}

func TestAccReceivedEmailDataSource_basic(t *testing.T) {
	acctest.SkipIfReal(t, "reads an email seeded in the fake")
	id := acctest.Fake().Seed(fakeresend.ReceivedEmailsCollection, map[string]any{
		"from": "Someone <someone@example.org>", "to": []any{"support@example.com"}, "cc": []any{},
		"bcc": nil, "reply_to": nil, "received_for": []any{"support@example.com"}, "subject": "Help",
		"html": nil, "text": "Please help", "message_id": "<r1@example.org>",
		"created_at":     "2026-12-04 10:00:00.000000+00",
		"headers":        map[string]any{"mime-version": "1.0", "x-list": []any{"a", "b"}},
		"raw":            map[string]any{"download_url": "https://cdn.example.com/raw?token=secret", "expires_at": "x"},
		"authentication": map[string]any{"spf": "pass", "dkim": "gray", "dmarc": "processing_failed"},
		"attachments": []any{map[string]any{
			"id": "att-2", "filename": "logo.png", "content_type": "image/png",
			"content_disposition": "inline", "content_id": "logo",
		}},
	})
	const ds = "data.resend_received_email.test"
	dataCase(t, resource.TestStep{
		Config: fmt.Sprintf(`data "resend_received_email" "test" { id = %q }`, id),
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("from"), str("Someone <someone@example.org>")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("to"), strs("support@example.com")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("cc"), knownvalue.ListExact(nil)),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("reply_to"), knownvalue.Null()),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("received_for"), strs("support@example.com")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("subject"), str("Help")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("html"), knownvalue.Null()),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("text"), str("Please help")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("message_id"), str("<r1@example.org>")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("headers"), knownvalue.MapExact(map[string]knownvalue.Check{
				"mime-version": str("1.0"), "x-list": str(`["a","b"]`),
			})),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("attachments"), knownvalue.ListExact([]knownvalue.Check{
				knownvalue.ObjectExact(map[string]knownvalue.Check{
					"id": str("att-2"), "filename": str("logo.png"), "content_type": str("image/png"),
					"content_disposition": str("inline"), "content_id": str("logo"),
				}),
			})),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("authentication"), knownvalue.ObjectExact(map[string]knownvalue.Check{
				"spf": str("pass"), "dkim": str("gray"), "dmarc": str("processing_failed"),
			})),
		},
	})
}

// TestAccReceivedEmailDataSource_noAuthentication reads an email received
// before Resend reported authentication results.
func TestAccReceivedEmailDataSource_noAuthentication(t *testing.T) {
	acctest.SkipIfReal(t, "reads an email seeded in the fake")
	id := acctest.Fake().Seed(fakeresend.ReceivedEmailsCollection, map[string]any{
		"from": "someone@example.org", "to": []any{"support@example.com"}, "received_for": []any{"support@example.com"},
		"subject": "Old", "html": nil, "text": nil, "message_id": nil, "created_at": "2025-01-01 10:00:00.000000+00",
		"headers": map[string]any{}, "attachments": []any{},
	})
	dataCase(t, resource.TestStep{
		Config: fmt.Sprintf(`data "resend_received_email" "test" { id = %q }`, id),
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue("data.resend_received_email.test", tfjsonpath.New("authentication"), knownvalue.Null()),
			statecheck.ExpectKnownValue("data.resend_received_email.test", tfjsonpath.New("subject"), str("Old")),
		},
	})
}

func TestAccReceivedEmailDataSource_notFound(t *testing.T) {
	dataCase(t, resource.TestStep{
		Config:      `data "resend_received_email" "test" { id = "d91cd9bd-1176-453e-8fc1-35364d380206" }`,
		ExpectError: regexp.MustCompile(`No email received by Resend has the ID`),
	})
}

// TestAccEmailDataSource_attachments404 reads an email whose attachment
// listing answers 404, which means it has none.
func TestAccEmailDataSource_attachments404(t *testing.T) {
	acctest.SkipIfReal(t, "injects a fault into the fake")
	id := acctest.Fake().Seed(fakeresend.EmailsCollection, map[string]any{
		"from": "hello@example.com", "to": []any{"someone@example.com"}, "subject": "Hi", "text": "Hi",
		"last_event": "sent", "created_at": "2026-12-04 10:00:00.000000+00",
	})
	dataCase(t, resource.TestStep{
		PreConfig: func() {
			resetRequests()
			acctest.Fake().FailNext("GET", "/emails/"+id+"/attachments", 404, nil,
				`{"statusCode":404,"name":"not_found","message":"Email not found"}`)
		},
		Config: fmt.Sprintf(`data "resend_email" "test" { id = %q }`, id),
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue("data.resend_email.test", tfjsonpath.New("attachments"), knownvalue.ListExact(nil)),
			acctest.CheckFunc(func() error {
				for _, r := range acctest.Fake().Requests() {
					if r.Path == "/emails/"+id+"/attachments" && r.Status == 404 {
						return nil
					}
				}
				return fmt.Errorf("the attachment listing was not answered with a 404")
			}),
		},
	})
}
