# Claim a domain another Resend team has verified, then publish the TXT
# ownership record from the progress output before the claim expires:
#   terraform apply -invoke=action.resend_domain_claim.example
action "resend_domain_claim" "example" {
  config {
    name   = "example.com"
    region = "eu-west-1"
  }
}

# Then follow the claim's status.
data "resend_domain_claim" "example" {
  name = "example.com"
}
