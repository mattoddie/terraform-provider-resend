# Let Resend send again to addresses that bounced while their mailbox was
# full, by hand:
#   terraform apply -invoke=action.resend_suppression_batch_remove.fixed
data "resend_suppressions" "bounces" {
  origin = "bounce"
}

action "resend_suppression_batch_remove" "fixed" {
  config {
    ids = [for s in data.resend_suppressions.bounces.suppressions : s.id if endswith(s.email, "@example.com")]
  }
}
