resource "resend_domain" "example" {
  name   = "mail.example.com"
  region = "eu-west-1"

  tls                = "enforced"
  open_tracking      = true
  click_tracking     = true
  tracking_subdomain = "links"

  capabilities = {
    sending   = "enabled"
    receiving = "enabled"
  }
}

# The keys of records (spf_mx, spf_txt, dkim, receiving_mx and tracking here)
# are known at plan time, so for_each over records works in the same apply.
output "dns_records" {
  value = {
    for key, record in resend_domain.example.records :
    key => "${record.name} ${record.type} ${record.value}"
  }
}
