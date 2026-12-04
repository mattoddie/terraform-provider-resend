resource "resend_domain" "example" {
  name               = "mail.example.com"
  tracking_subdomain = "links"
}

# Publish resend_domain.example.records with your DNS provider, and add the DNS
# record resources to depends_on, so verification starts once they exist.
resource "resend_domain_verification" "example" {
  domain_id = resend_domain.example.id
  wait_for  = ["sending", "tracking"]

  timeouts = {
    create = "45m"
  }
}
