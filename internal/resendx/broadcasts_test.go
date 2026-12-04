package resendx_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
)

func TestGetBroadcast_ReadsNullsAndReplyToForms(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"object":"broadcast","id":"b1","name":null,"segment_id":"s1","from":"a@example.com","subject":"S",
		"reply_to":"r@example.com","preview_text":null,"status":"draft","created_at":"c","html":"<p>x</p>","text":null,"topic_id":null}`,
		&method, &path, &sent)
	got, err := c.GetBroadcast(context.Background(), "b1")
	if err != nil {
		t.Fatal(err)
	}
	if method != "GET" || path != "/broadcasts/b1" || got.ID != "b1" || got.Name != nil || got.SegmentID != "s1" ||
		len(got.ReplyTo) != 1 || got.ReplyTo[0] != "r@example.com" || got.HTML == nil || got.Text != nil || got.TopicID != nil {
		t.Errorf("%s %s, broadcast = %+v", method, path, got)
	}
	c = topicClient(t, `{"id":"b1","reply_to":["a@example.com","b@example.com"]}`, &method, &path, &sent)
	if got, err = c.GetBroadcast(context.Background(), "b1"); err != nil || len(got.ReplyTo) != 2 {
		t.Errorf("reply_to list: %+v, %v", got, err)
	}
}

func TestUpdateBroadcast_SendsNullForCleared(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"id":"b1"}`, &method, &path, &sent)
	name := "N"
	err := c.UpdateBroadcast(context.Background(), "b1", resendx.UpdateBroadcastRequest{SegmentID: "s", From: "f", Subject: "S", Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"from":"f","html":null,"name":"N","preview_text":null,"reply_to":null,"segment_id":"s","subject":"S","topic_id":null}`
	if method != "PATCH" || path != "/broadcasts/b1" || sent != want {
		t.Errorf("%s %s %s, want %s", method, path, sent, want)
	}
}

func TestUpdateBroadcast_TextSentOnlyWhenSet(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"id":"b1"}`, &method, &path, &sent)
	req := resendx.UpdateBroadcastRequest{SegmentID: "s", From: "f", Subject: "S", TextSet: true}
	if err := c.UpdateBroadcast(context.Background(), "b1", req); err != nil {
		t.Fatal(err)
	}
	if want := `{"from":"f","html":null,"name":null,"preview_text":null,"reply_to":null,"segment_id":"s","subject":"S","text":null,"topic_id":null}`; sent != want {
		t.Errorf("TextSet with nil text: %s, want %s", sent, want)
	}
	text := "T"
	req.Text = &text
	if err := c.UpdateBroadcast(context.Background(), "b1", req); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sent, `"text":"T"`) {
		t.Errorf("body = %s, want text T", sent)
	}
}

func TestSendBroadcast_OmitsEmptySchedule(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"id":"b1"}`, &method, &path, &sent)
	if err := c.SendBroadcast(context.Background(), "b1", ""); err != nil {
		t.Fatal(err)
	}
	if method != "POST" || path != "/broadcasts/b1/send" || sent != `{}` {
		t.Errorf("%s %s %s", method, path, sent)
	}
	if err := c.SendBroadcast(context.Background(), "b1", "in 1 hour"); err != nil {
		t.Fatal(err)
	}
	if sent != `{"scheduled_at":"in 1 hour"}` {
		t.Errorf("body = %s", sent)
	}
}
