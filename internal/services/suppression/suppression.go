// Package suppression implements the resend_suppression resource, data source
// and list resource, the resend_suppressions data source, and the
// resend_suppression_batch_add and resend_suppression_batch_remove actions.
package suppression

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// emailPattern is a loose email check; Resend does the real validation.
const emailPattern = `^[^@\s]+@[^@\s]+$`

// origins are the values of a suppression's origin.
var origins = []string{
	resend.SuppressionOriginBounce,
	resend.SuppressionOriginComplaint,
	resend.SuppressionOriginManual,
}

// suppressionModel is shared by the resource, data source and list items.
type suppressionModel struct {
	ID        types.String            `tfsdk:"id"`
	Email     tfx.LowercaseEqualValue `tfsdk:"email"`
	Origin    types.String            `tfsdk:"origin"`
	SourceID  types.String            `tfsdk:"source_id"`
	CreatedAt types.String            `tfsdk:"created_at"`
}

// setFromAPI copies the API's suppression into m, keeping an email in m that
// differs only by case.
func (m *suppressionModel) setFromAPI(id, email, origin string, sourceID *string, createdAt string) {
	m.ID = types.StringValue(id)
	if m.Email.IsNull() || m.Email.IsUnknown() || !strings.EqualFold(m.Email.ValueString(), email) {
		m.Email = tfx.NewLowercaseEqualValue(email)
	}
	m.Origin = types.StringValue(origin)
	m.SourceID = types.StringPointerValue(sourceID)
	m.CreatedAt = types.StringValue(createdAt)
}

func (m *suppressionModel) setFromGet(s resend.Suppression) {
	m.setFromAPI(s.Id, s.Email, s.Origin, s.SourceId, s.CreatedAt)
}

func (m *suppressionModel) setFromList(s resend.SuppressionListEntry) {
	m.setFromAPI(s.Id, s.Email, s.Origin, s.SourceId, s.CreatedAt)
}

// newModel returns a model with a typed null email.
func newModel() suppressionModel { return suppressionModel{Email: tfx.NewLowercaseEqualNull()} }

// listSuppressions returns up to maxItems suppressions (<= 0 for all), newest
// first, optionally of one origin.
func listSuppressions(ctx context.Context, sdk *resend.Client, origin string, maxItems int) ([]resend.SuppressionListEntry, error) {
	return tfx.ListUpTo(ctx, maxItems, func(ctx context.Context, opts *resend.ListOptions) ([]resend.SuppressionListEntry, bool, error) {
		resp, err := sdk.Suppressions.ListWithContext(ctx, &resend.ListSuppressionsOptions{
			Origin: origin, Limit: opts.Limit, After: opts.After,
		})
		return resp.Data, resp.HasMore, err
	}, func(s resend.SuppressionListEntry) string { return s.Id })
}
