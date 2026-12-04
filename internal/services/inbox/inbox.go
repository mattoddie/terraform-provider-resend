// Package inbox implements the resend_inbox, resend_inbox_label and
// resend_inbox_agent resources, the resend_inbox and resend_inboxes data
// sources and list resources of all three resources.
package inbox

import (
	"context"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// Limits of the API.
const (
	maxName         = 64
	maxFromName     = 78
	maxInstructions = 4000
)

// notBlank rejects whitespace-only values, which the API trims to empty.
var notBlank = regexp.MustCompile(`\S`)

var (
	// tones are the values of an agent's tone.
	tones = []string{
		resend.InboxAgentToneConciseProfessional,
		resend.InboxAgentToneConciseCasual,
		resend.InboxAgentToneExpandedProfessional,
		resend.InboxAgentToneExpandedCasual,
	}
	// agentActions are the actions an agent can be allowed to take.
	agentActions = []string{
		resend.InboxAgentActionDraftReply,
		resend.InboxAgentActionForwardThread,
		resend.InboxAgentActionAddLabels,
		resend.InboxAgentActionAssignThread,
		resend.InboxAgentActionMarkAsSpam,
		resend.InboxAgentActionArchive,
		resend.InboxAgentActionMoveToTrash,
	}
)

// textValidators check a trimmed name: 1 to maxLen characters, not blank.
func textValidators(maxLen int) []validator.String {
	return []validator.String{
		stringvalidator.LengthBetween(1, maxLen),
		stringvalidator.RegexMatches(notBlank, "must not be blank"),
	}
}

// keepTrimmed keeps prior when it differs from api only by surrounding
// whitespace (the API trims), so a heredoc's trailing newline causes no diff.
func keepTrimmed(prior types.String, api string) types.String {
	if !prior.IsNull() && !prior.IsUnknown() && strings.TrimSpace(prior.ValueString()) == api {
		return prior
	}
	return types.StringValue(api)
}

// optionalText maps nil or "" (unset) to null, otherwise as keepTrimmed.
func optionalText(prior types.String, api *string) types.String {
	if api == nil || *api == "" {
		return types.StringNull()
	}
	return keepTrimmed(prior, *api)
}

// sameText reports whether a and b match once trimmed; unknown matches
// anything, so a planned unknown is no change.
func sameText(a, b types.String) bool {
	if a.IsUnknown() || b.IsUnknown() {
		return true
	}
	return a.IsNull() == b.IsNull() && strings.TrimSpace(a.ValueString()) == strings.TrimSpace(b.ValueString())
}

// caseKept keeps prior when it equals api ignoring case: Resend lower-cases
// addresses and upper-cases label colors.
func caseKept(prior tfx.LowercaseEqualValue, api string) tfx.LowercaseEqualValue {
	if prior.IsNull() || prior.IsUnknown() || !strings.EqualFold(prior.ValueString(), api) {
		return tfx.NewLowercaseEqualValue(api)
	}
	return prior
}

// listInboxes returns up to maxItems inboxes, newest first; <= 0 means all.
func listInboxes(ctx context.Context, sdk *resend.Client, maxItems int) ([]resend.InboxListItem, error) {
	return tfx.ListUpTo(ctx, maxItems, func(ctx context.Context, opts *resend.ListOptions) ([]resend.InboxListItem, bool, error) {
		resp, err := sdk.Inboxes.ListWithContext(ctx, opts)
		return resp.Data, resp.HasMore, err
	}, func(i resend.InboxListItem) string { return i.Id })
}

// replaceUnlessCaseOnly replaces on an address change other than case, since
// Resend lower-cases addresses.
func replaceUnlessCaseOnly(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
	resp.RequiresReplace = !strings.EqualFold(req.StateValue.ValueString(), req.PlanValue.ValueString())
}

// addressPattern is a loose email check; Resend does the real validation.
const addressPattern = `^[^@\s]+@[^@\s]+$`

func emailValidator() validator.String {
	return stringvalidator.RegexMatches(regexp.MustCompile(addressPattern), "must be an email address")
}

// noAngleBrackets rejects "Name <address>" where a plain name is wanted.
func noAngleBrackets() validator.String {
	return stringvalidator.RegexMatches(regexp.MustCompile(`^[^<>]*$`), "must be a plain name, not a `Name <address>` value")
}

var (
	pathID      = path.Root("id")
	pathInboxID = path.Root("inbox_id")
)
