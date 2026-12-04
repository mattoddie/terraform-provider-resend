data "resend_domains" "all" {}

data "resend_domains" "verified" {
  status = "verified"
}

output "verified_domain_names" {
  value = data.resend_domains.verified.domains[*].name
}
