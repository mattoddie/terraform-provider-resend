# Look a contact property up by ID...
data "resend_contact_property" "by_id" {
  id = "4dd369bc-aa82-4ff3-97de-514ae3000ee0"
}

# ...or by key.
data "resend_contact_property" "city" {
  key = "city"
}

output "city_fallback" {
  value = data.resend_contact_property.city.fallback_value
}
