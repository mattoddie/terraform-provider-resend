data "resend_usage" "this" {}

# Warn when 80% of the monthly email quota is used.
check "monthly_quota" {
  assert {
    condition = (
      data.resend_usage.this.emails.monthly.limit == null ||
      data.resend_usage.this.emails.monthly.used < 0.8 * data.resend_usage.this.emails.monthly.limit
    )
    error_message = "More than 80% of the monthly Resend email quota is used."
  }
}
