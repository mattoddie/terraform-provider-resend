# Look a contact up by email (in any case)...
data "resend_contact" "qa" {
  email = "qa@example.com"
}

# ...or by ID.
data "resend_contact" "by_id" {
  id = "e169aa45-1ecf-4183-9955-b1499d5701d3"
}

output "qa_city" {
  value = try(data.resend_contact.qa.properties.city, null)
}
