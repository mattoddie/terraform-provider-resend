// Package topic implements the resend_topic resource, data source and list
// resource, and the resend_topics data source.
package topic

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

const (
	defaultVisibility = "private"
	nameMax           = 50
	descriptionMax    = 200
)

// descriptionValue maps null or "" (Resend's "none") to null.
func descriptionValue(d *string) types.String {
	if d == nil {
		return types.StringNull()
	}
	return tfx.StringOrNull(*d)
}

// visibilityValue maps a missing visibility to null rather than a guess.
func visibilityValue(v string) types.String { return tfx.StringOrNull(v) }

// listTopics returns every topic in the account, newest first.
func listTopics(ctx context.Context, x *resendx.Client) ([]resendx.Topic, error) {
	return tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resendx.Topic, bool, error) {
		return x.ListTopics(ctx, opts)
	}, func(t resendx.Topic) string { return t.ID })
}
