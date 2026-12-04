package topic

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
)

func TestSetFromAPI_MissingVisibility(t *testing.T) {
	api := resendx.Topic{ID: "t", Name: "N", DefaultSubscription: "opt_in"}

	var fresh topicModel
	fresh.setFromAPI(api)
	if !fresh.Visibility.IsNull() {
		t.Errorf("fresh model visibility = %v, want null", fresh.Visibility)
	}

	kept := topicModel{Visibility: types.StringValue("public")}
	kept.setFromAPI(api)
	if kept.Visibility.ValueString() != "public" {
		t.Errorf("model with a configured visibility = %v, want it kept", kept.Visibility)
	}

	api.Visibility = "private"
	kept.setFromAPI(api)
	if kept.Visibility.ValueString() != "private" {
		t.Errorf("visibility = %v, want what the API returns", kept.Visibility)
	}
}
