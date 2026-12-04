data "resend_contact_properties" "all" {}

output "number_properties" {
  value = [for p in data.resend_contact_properties.all.contact_properties : p.key if p.type == "number"]
}
