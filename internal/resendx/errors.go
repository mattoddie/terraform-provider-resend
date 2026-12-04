package resendx

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/transport"
)

// SendingAccessMessage is shown when the configured API key can only send
// emails and so cannot manage Resend resources.
const SendingAccessMessage = "this API key has sending access only; managing Resend resources needs a full access key"

// IsNotFound reports whether err is a Resend API 404.
func IsNotFound(err error) bool { return hasStatus(err, http.StatusNotFound) }

// IsConflict reports whether err is a Resend API 409.
func IsConflict(err error) bool { return hasStatus(err, http.StatusConflict) }

func hasStatus(err error, status int) bool {
	var re *resend.ResendError
	return errors.As(err, &re) && re.StatusCode == status
}

// Describe maps an SDK (or Client.Do) error to a diagnostic summary and
// detail. Quota 429s normally arrive as *transport.QuotaError; one that
// reaches the SDK becomes a *resend.RateLimitError without the body's "name",
// so the quota is recognised from the message text.
func Describe(err error) (summary, detail string) {
	if err == nil {
		return "Resend request failed", "unknown error"
	}

	// Wrapped in *url.Error by net/http; the SDK's Perform returns it as is.
	var qe *transport.QuotaError
	if errors.As(err, &qe) {
		return fmt.Sprintf("Resend %s sending quota exceeded", qe.Kind),
			"Waiting will not help; the quota resets on its own schedule, or upgrade your Resend plan."
	}

	var rl *resend.RateLimitError
	if errors.As(err, &rl) {
		switch quotaKind(rl.Message) {
		case "daily":
			return "Resend daily sending quota exceeded", rl.Message
		case "monthly":
			return "Resend monthly sending quota exceeded", rl.Message
		}
		return "Resend rate limit still exceeded after retries",
			fmt.Sprintf("%s. Lower requests_per_second in the provider configuration, or reduce Terraform's -parallelism.", rl.Message)
	}

	var re *resend.ResendError
	if errors.As(err, &re) {
		switch {
		case re.StatusCode == http.StatusUnauthorized:
			return "Resend API key missing or invalid", re.Message
		case re.StatusCode == http.StatusForbidden && restrictedKey(re):
			return "Resend API key has sending access only", SendingAccessMessage
		}
		return fmt.Sprintf("Resend API error (%d %s)", re.StatusCode, errName(re)), re.Message
	}

	return "Resend request failed", err.Error()
}

func errName(re *resend.ResendError) string {
	if re.Name != "" {
		return re.Name
	}
	return http.StatusText(re.StatusCode)
}

func quotaKind(msg string) string {
	m := strings.ToLower(msg)
	switch {
	case strings.Contains(m, "daily_quota_exceeded"):
		return "daily"
	case strings.Contains(m, "monthly_quota_exceeded"):
		return "monthly"
	case strings.Contains(m, "quota"):
		switch {
		case strings.Contains(m, "daily"):
			return "daily"
		case strings.Contains(m, "monthly"):
			return "monthly"
		}
	}
	return ""
}

func restrictedKey(re *resend.ResendError) bool {
	m := strings.ToLower(re.Message)
	return re.Name == "restricted_api_key" ||
		strings.Contains(m, "restricted to only send") ||
		strings.Contains(m, "sending access")
}
