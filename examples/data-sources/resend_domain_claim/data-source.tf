# Follow a claim started with the resend_domain_claim action.
data "resend_domain_claim" "by_name" {
  name = "example.com"
}

data "resend_domain_claim" "by_domain_id" {
  domain_id = "d91cd9bd-1176-453e-8fc1-35364d380206"
}

output "claim_status" {
  value = data.resend_domain_claim.by_name.status
}

# The TXT record to publish to prove ownership.
output "claim_record" {
  value = data.resend_domain_claim.by_name.record
}
