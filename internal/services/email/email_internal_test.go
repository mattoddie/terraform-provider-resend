package email

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// TestSendSchemas checks both send schemas, which share their attributes,
// for implementation errors (for example a dynamic value inside a list).
func TestSendSchemas(t *testing.T) {
	for _, a := range []action.Action{NewEmailSendAction(), NewEmailBatchSendAction()} {
		var resp action.SchemaResponse
		a.Schema(context.Background(), action.SchemaRequest{}, &resp)
		if d := resp.Schema.ValidateImplementation(context.Background()); d.HasError() {
			t.Errorf("schema: %v", d)
		}
	}
}

func TestIdempotencyKey(t *testing.T) {
	body := []byte(`{"from":"a","to":["b"]}`)
	sum := sha256.Sum256(body)
	if got, want := idempotencyKey(types.StringNull(), body), hex.EncodeToString(sum[:]); got != want {
		t.Errorf("default key = %s, want %s", got, want)
	}
	if got := idempotencyKey(types.StringValue("mine"), body); got != "mine" {
		t.Errorf("explicit key = %s", got)
	}
}

// TestCanonicalJSON checks that equal requests encode the same whatever the
// order their maps were built in.
func TestCanonicalJSON(t *testing.T) {
	a, err := canonicalJSON(map[string]any{"to": []any{"x"}, "from": "y", "headers": map[string]any{"b": "1", "a": "2"}})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"from":"y","headers":{"a":"2","b":"1"},"to":["x"]}`; string(a) != want {
		t.Errorf("canonical = %s, want %s", a, want)
	}
}
