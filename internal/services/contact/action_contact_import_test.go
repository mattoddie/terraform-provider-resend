package contact_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/services/contact"
)

// TestAccContactImportAction_basic imports two contacts from inline CSV into
// a segment, with a topic subscription, and checks the result through the
// data sources (and, against the fake, the upload and the polling).
func TestAccContactImportAction_basic(t *testing.T) {
	a, b := testEmail(t), testEmail(t)
	segName, topic := acctest.RandomName(t), acctest.RandomName(t)
	csv := "Email,Given\n" + a + ",Ada\n" + strings.ToUpper(b) + ",Grace\n"
	base := segmentConfig("s", segName) + topicConfig("t", topic, "opt_in")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{Config: base},
			{
				PreConfig: resetRequests,
				Config: base + triggerConfig("action.resend_contact_import.test") + fmt.Sprintf(`
action "resend_contact_import" "test" {
  config {
    csv         = %q
    column_map  = { email = "Email", first_name = "Given" }
    on_conflict = "upsert"
    segment_ids = [resend_segment.s.id]
    topics      = [{ id = resend_topic.t.id, subscription = "opt_out" }]
  }
}
`, csv),
				ConfigStateChecks: []statecheck.StateCheck{
					expectRequests(http.MethodPost, "/contacts/imports", 1),
					// Queued, then in progress, then completed.
					expectRequests(http.MethodGet, "/contacts/imports/[^/]+", 3),
					acctest.CheckFunc(func() error { return checkImportUpload(csv) }),
				},
			},
			{
				Config: base + `
data "resend_contacts" "imported" {
  segment_id = resend_segment.s.id
}

data "resend_contact" "a" {
  email = "` + a + `"
}

data "resend_contact_imports" "all" {}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.resend_contacts.imported", tfjsonpath.New("contacts"), knownvalue.ListSizeExact(2)),
					// The newest import is the action's.
					statecheck.ExpectKnownValue("data.resend_contact_imports.all", tfjsonpath.New("imports").AtSliceIndex(0), knownvalue.ObjectExact(map[string]knownvalue.Check{
						"id":           knownvalue.NotNull(),
						"status":       str("completed"),
						"created_at":   knownvalue.NotNull(),
						"completed_at": knownvalue.NotNull(),
						"counts": knownvalue.ObjectExact(map[string]knownvalue.Check{
							"total": knownvalue.Int64Exact(2), "created": knownvalue.Int64Exact(2), "updated": knownvalue.Int64Exact(0),
							"skipped": knownvalue.Int64Exact(0), "failed": knownvalue.Int64Exact(0),
						}),
					})),
					statecheck.ExpectKnownValue("data.resend_contact.a", tfjsonpath.New("first_name"), str("Ada")),
					expectContactSubscription(a, "opt_out"),
				},
			},
		},
		CheckDestroy: func(*terraform.State) error { return deleteContacts(a, b) },
	})
}

// TestAccContactImportAction_file imports from a CSV file with the default
// column names.
func TestAccContactImportAction_file(t *testing.T) {
	email := testEmail(t)
	path := filepath.Join(t.TempDir(), "contacts.csv")
	if err := os.WriteFile(path, []byte("email,first_name\n"+email+",Ada\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				PreConfig: resetRequests,
				Config: triggerConfig("action.resend_contact_import.test") + fmt.Sprintf(`
action "resend_contact_import" "test" {
  config {
    csv_file = %q
  }
}
`, path),
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(checkDefaultOnConflict),
				},
			},
			{
				Config: `
data "resend_contact" "imported" {
  email = "` + email + `"
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.resend_contact.imported", tfjsonpath.New("first_name"), str("Ada")),
				},
			},
		},
		CheckDestroy: func(*terraform.State) error { return deleteContacts(email) },
	})
}

func TestAccContactImportAction_validation(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.csv")
	action := func(body string) string {
		return triggerConfig("action.resend_contact_import.test") + `
action "resend_contact_import" "test" {
  config {
` + body + `
  }
}
`
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config:      action(`    csv = "email\na@b.co"` + "\n" + `    csv_file = "x.csv"`),
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config:      action(`    on_conflict = "skip"`),
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config:      action(`    csv = "email"` + "\n" + `    on_conflict = "replace"`),
				ExpectError: regexp.MustCompile(`on_conflict value must be one of`),
			},
			{
				Config:      action(`    csv_file = "` + missing + `"`),
				ExpectError: regexp.MustCompile(`Reading the CSV file`),
			},
		},
	})
	// A directory is refused before it is read. This is a separate case, as
	// the trigger above already exists and would not run the action again.
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config:      action(`    csv_file = "` + dir + `"`),
				ExpectError: regexp.MustCompile(`must\s+be\s+a\s+regular\s+file\s+of\s+at\s+most\s+50\s+MB`),
			},
		},
	})
}

// TestAccContactImportAction_failed checks that an import Resend reports as
// failed is an error.
func TestAccContactImportAction_failed(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failed import through the fake")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					acctest.Fake().FailNext(http.MethodGet, "/contacts/imports/", http.StatusOK, nil,
						`{"object":"contact_import","id":"x","status":"failed","created_at":"now","counts":{"total":1,"created":0,"updated":0,"skipped":0,"failed":1}}`)
				},
				Config: triggerConfig("action.resend_contact_import.test") + `
action "resend_contact_import" "test" {
  config {
    csv = "email\ntfacc-failed@example.com\n"
  }
}
`,
				ExpectError: regexp.MustCompile(`Contact import failed`),
			},
		},
		CheckDestroy: func(*terraform.State) error { return deleteContacts("tfacc-failed@example.com") },
	})
}

// importUpload returns the file and the single-valued fields of the
// multipart import request the fake recorded.
func importUpload() (string, map[string]string, error) {
	for _, r := range acctest.Fake().Requests() {
		if r.Method != http.MethodPost || r.Path != "/contacts/imports" {
			continue
		}
		_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil {
			return "", nil, err
		}
		form, err := multipart.NewReader(bytes.NewReader(r.Body), params["boundary"]).ReadForm(1 << 20)
		if err != nil {
			return "", nil, err
		}
		if len(form.File["file"]) != 1 {
			return "", nil, fmt.Errorf("%d files uploaded, want 1", len(form.File["file"]))
		}
		f, err := form.File["file"][0].Open()
		if err != nil {
			return "", nil, err
		}
		got, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil {
			return "", nil, err
		}
		fields := map[string]string{}
		for k, v := range form.Value {
			if len(v) != 1 {
				return "", nil, fmt.Errorf("field %s has %d values, want 1", k, len(v))
			}
			fields[k] = v[0]
		}
		return string(got), fields, nil
	}
	return "", nil, fmt.Errorf("no import request recorded")
}

// TestAccContactImportAction_timeout checks that an import still running when
// the wait ends is an error that says the import goes on.
func TestAccContactImportAction_timeout(t *testing.T) {
	acctest.SkipIfReal(t, "keeps the import running through the fake")
	acctest.Fake().StallContactImports(true)
	old := contact.SetImportTimeout(50 * time.Millisecond)
	t.Cleanup(func() {
		acctest.Fake().StallContactImports(false)
		contact.SetImportTimeout(old)
	})
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config: triggerConfig("action.resend_contact_import.test") + `
action "resend_contact_import" "test" {
  config {
    csv = "email\ntfacc-stalled@example.com\n"
  }
}
`,
				ExpectError: regexp.MustCompile(`(?s)still\s+in_progress\s+after\s+50ms.*goes\s+on\s+in\s+Resend`),
			},
		},
		CheckDestroy: func(*terraform.State) error { return deleteContacts("tfacc-stalled@example.com") },
	})
}

// checkImportUpload checks the multipart upload the fake recorded: the file
// and the JSON-encoded options. A field that is missing reads as "".
func checkImportUpload(csv string) error {
	if !acctest.UsingFake() {
		return nil
	}
	got, fields, err := importUpload()
	switch {
	case err != nil:
		return err
	case got != csv:
		return fmt.Errorf("file = %q, want %q", got, csv)
	case fields["on_conflict"] != "upsert":
		return fmt.Errorf("on_conflict = %q", fields["on_conflict"])
	case fields["column_map"] != `{"email":"Email","first_name":"Given"}`:
		return fmt.Errorf("column_map = %q", fields["column_map"])
	case !strings.Contains(fields["topics"], `"subscription":"opt_out"`):
		return fmt.Errorf("topics = %q", fields["topics"])
	case !strings.HasPrefix(fields["segments"], `[{"id":"`):
		return fmt.Errorf("segments = %q", fields["segments"])
	}
	return nil
}

// checkDefaultOnConflict checks that the upload the fake recorded sent
// on_conflict = skip and no other option.
func checkDefaultOnConflict() error {
	if !acctest.UsingFake() {
		return nil
	}
	_, fields, err := importUpload()
	if err != nil {
		return err
	}
	if len(fields) != 1 || fields["on_conflict"] != "skip" {
		return fmt.Errorf("fields = %v, want only on_conflict = skip", fields)
	}
	return nil
}

// deleteContacts deletes contacts an import created, which Terraform does
// not manage.
func deleteContacts(emails ...string) error {
	c, err := acctest.Clients()
	if err != nil {
		return err
	}
	for _, e := range emails {
		if _, err := c.SDK.Contacts.RemoveWithContext(context.Background(), &resend.RemoveContactOptions{Id: e}); err != nil && !resendx.IsNotFound(err) {
			return fmt.Errorf("deleting imported contact %s: %w", e, err)
		}
	}
	return nil
}

// TestAccContactImportAction_validationFromVariables checks that csv and
// csv_file are checked again when the action runs, as Terraform validates the
// configuration while variable values are unknown. Otherwise two nulls upload
// an empty CSV and two values silently read csv_file.
func TestAccContactImportAction_validationFromVariables(t *testing.T) {
	file := filepath.Join(t.TempDir(), "contacts.csv")
	if err := os.WriteFile(file, []byte("email\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := func(csv, csvFile string) string {
		return fmt.Sprintf(`
variable "csv" {
  type    = string
  default = %s
}

variable "csv_file" {
  type    = string
  default = %s
}
`, csv, csvFile) + triggerConfig("action.resend_contact_import.test") + `
action "resend_contact_import" "test" {
  config {
    csv      = var.csv
    csv_file = var.csv_file
  }
}
`
	}
	// Each case is its own test: a failed action leaves the trigger created,
	// so a later step would not invoke the action again.
	cases := map[string]struct{ config, want string }{
		"neither": {config("null", "null"), `(?s)Missing Attribute Configuration.*\[csv,csv_file\]`},
		"both":    {config(`"email\na@b.co"`, fmt.Sprintf("%q", file)), `(?s)Invalid Attribute Combination.*\[csv,csv_file\]`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { acctest.PreCheck(t) },
				ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
				TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
				Steps:                    []resource.TestStep{{Config: tc.config, ExpectError: regexp.MustCompile(tc.want)}},
			})
		})
	}
}
