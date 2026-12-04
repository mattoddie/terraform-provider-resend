resource "resend_domain" "example" {
  name = "mail.example.com"
}

resource "resend_domain_forge" "example" {
  domain_id          = resend_domain.example.id
  custom_return_path = "forge"
}

# Publish the Forge return-path record, then verify it.
output "forge_record" {
  value = resend_domain_forge.example.records["spf_cname"]
}
