package apikey

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

func newFake(t *testing.T) (*fakeresend.Server, *resend.Client) {
	t.Helper()
	s := fakeresend.New()
	t.Cleanup(s.Close)
	c, err := clients.New(clients.Config{
		APIKey: fakeresend.APIKey, BaseURL: s.URL(), RequestsPerSecond: 1000, MaxRetries: 0, UserAgent: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, c.SDK
}

func errorText(d diag.Diagnostics) string {
	var b strings.Builder
	for _, e := range d.Errors() {
		b.WriteString(e.Summary() + ": " + e.Detail() + "\n")
	}
	return b.String()
}

func TestDeleteFromPrivate_KeyAlreadyDeleted(t *testing.T) {
	s, sdk := newFake(t)
	created, err := sdk.ApiKeys.Create(&resend.CreateApiKeyRequest{Name: "x"})
	if err != nil {
		t.Fatal(err)
	}
	s.Delete(fakeresend.APIKeysCollection, created.Id) // Deleted between Open and Close.
	if d := deleteFromPrivate(context.Background(), sdk, []byte(`"`+created.Id+`"`)); d.HasError() {
		t.Errorf("a 404 on Close should be ignored: %s", errorText(d))
	}
}

func TestDeleteFromPrivate_DeletesTheKey(t *testing.T) {
	s, sdk := newFake(t)
	created, _ := sdk.ApiKeys.Create(&resend.CreateApiKeyRequest{Name: "x"})
	if d := deleteFromPrivate(context.Background(), sdk, []byte(`"`+created.Id+`"`)); d.HasError() {
		t.Fatal(errorText(d))
	}
	if n := len(s.Collection(fakeresend.APIKeysCollection).List()); n != 0 {
		t.Errorf("%d keys left, want 0", n)
	}
}

func TestDeleteFromPrivate_BadPrivateData(t *testing.T) {
	_, sdk := newFake(t)
	for name, tc := range map[string]struct{ raw, want string }{
		"missing": {"", "missing"},
		"corrupt": {"{not json", "not valid"},
		"wrong":   {"42", "not valid"},
		"empty":   {`""`, "empty"},
	} {
		d := deleteFromPrivate(context.Background(), sdk, []byte(tc.raw))
		if !d.HasError() || !strings.Contains(errorText(d), tc.want) {
			t.Errorf("%s: diagnostics %q, want an error containing %q", name, errorText(d), tc.want)
		}
	}
}

func TestDeleteFromPrivate_APIError(t *testing.T) {
	s, sdk := newFake(t)
	created, _ := sdk.ApiKeys.Create(&resend.CreateApiKeyRequest{Name: "x"})
	s.FailNext(http.MethodDelete, "/api-keys/", http.StatusInternalServerError, nil, `{"statusCode":500,"name":"application_error","message":"boom"}`)
	if d := deleteFromPrivate(context.Background(), sdk, []byte(`"`+created.Id+`"`)); !d.HasError() {
		t.Error("a 500 on Close should be an error")
	}
}

func TestCreateWithHandover_DeletesKeyWhenHandoverFails(t *testing.T) {
	s, sdk := newFake(t)
	_, d := createWithHandover(context.Background(), sdk, &resend.CreateApiKeyRequest{Name: "x"},
		func(resend.CreateApiKeyResponse) diag.Diagnostics {
			var d diag.Diagnostics
			d.AddError("handover failed", "")
			return d
		})
	if !d.HasError() {
		t.Fatal("want the handover error")
	}
	if n := len(s.Collection(fakeresend.APIKeysCollection).List()); n != 0 {
		t.Errorf("%d keys left after a failed handover, want 0", n)
	}
}

func TestCreateWithHandover_KeepsKeyOnSuccess(t *testing.T) {
	s, sdk := newFake(t)
	created, d := createWithHandover(context.Background(), sdk, &resend.CreateApiKeyRequest{Name: "x"},
		func(resend.CreateApiKeyResponse) diag.Diagnostics { return nil })
	if d.HasError() || created.Token == "" {
		t.Fatalf("diagnostics %s, token %q", errorText(d), created.Token)
	}
	if n := len(s.Collection(fakeresend.APIKeysCollection).List()); n != 1 {
		t.Errorf("%d keys, want 1", n)
	}
}

func TestCreateWithHandover_ReportsFailedCleanup(t *testing.T) {
	s, sdk := newFake(t)
	s.FailNext(http.MethodDelete, "/api-keys/", http.StatusInternalServerError, nil, `{"statusCode":500,"name":"application_error","message":"boom"}`)
	_, d := createWithHandover(context.Background(), sdk, &resend.CreateApiKeyRequest{Name: "x"},
		func(resend.CreateApiKeyResponse) diag.Diagnostics {
			var d diag.Diagnostics
			d.AddError("handover failed", "")
			return d
		})
	if !strings.Contains(errorText(d), "could not be opened") {
		t.Errorf("diagnostics %q should report the failed cleanup", errorText(d))
	}
}
