package resendx_test

import (
	"context"
	"testing"

	"github.com/resend/resend-go/v4"
)

func TestListContactImports_StatusAndCompletedAt(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"object":"list","has_more":true,"data":[
		{"object":"contact_import","id":"i2","status":"in_progress","created_at":"t2","completed_at":null},
		{"object":"contact_import","id":"i1","status":"completed","created_at":"t1","completed_at":"t3",
		 "counts":{"total":3,"created":1,"updated":1,"skipped":1,"failed":0}}]}`, &method, &path, &sent)
	limit, after := 100, "i9"
	imports, more, err := c.ListContactImports(context.Background(), "in_progress", &resend.ListOptions{Limit: &limit, After: &after})
	if err != nil || !more || len(imports) != 2 {
		t.Fatalf("imports = %v, more = %v, err = %v", imports, more, err)
	}
	if method != "GET" || path != "/contacts/imports?after=i9&limit=100&status=in_progress" {
		t.Errorf("request = %s %s", method, path)
	}
	if imports[0].CompletedAt != nil || imports[0].Counts != nil {
		t.Errorf("in progress = %+v", imports[0])
	}
	if imports[1].CompletedAt == nil || *imports[1].CompletedAt != "t3" || imports[1].Counts == nil || imports[1].Counts.Skipped != 1 {
		t.Errorf("completed = %+v", imports[1])
	}

	if _, _, err := c.ListContactImports(context.Background(), "", nil); err != nil || path != "/contacts/imports" {
		t.Errorf("no options: path %s, err %v", path, err)
	}
}
