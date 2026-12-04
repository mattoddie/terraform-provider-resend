data "resend_domain" "by_name" {
  name = "mail.example.com"
}

data "resend_domain" "by_id" {
  id = "4dd369bc-aa82-4ff3-97de-514ae3000ee0"
}

output "dkim_record" {
  value = data.resend_domain.by_name.records["dkim"]
}
