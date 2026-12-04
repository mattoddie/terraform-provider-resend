# Every suppression in the account...
data "resend_suppressions" "all" {}

# ...or only the addresses that bounced.
data "resend_suppressions" "bounces" {
  origin = "bounce"
}

output "bounced_addresses" {
  value = [for s in data.resend_suppressions.bounces.suppressions : s.email]
}
