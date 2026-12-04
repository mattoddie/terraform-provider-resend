resource "resend_domain" "example" {
  name = "mail.example.com"
}

resource "resend_domain_verification" "example" {
  domain_id = resend_domain.example.id
}

# Enable Forge once the domain is verified.
resource "resend_domain_forge" "example" {
  domain_id          = resend_domain_verification.example.domain_id
  custom_return_path = "forge"
}

# Publish the Forge return-path record, then verify only the Forge records:
# sending carries on over the current records meanwhile.
output "forge_record" {
  value = resend_domain_forge.example.records["spf_cname"]
}

resource "resend_domain_verification" "forge" {
  domain_id = resend_domain_forge.example.domain_id
  scope     = ["forge"]
}
