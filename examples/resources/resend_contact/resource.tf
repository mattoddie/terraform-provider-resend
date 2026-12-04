resource "resend_contact_property" "city" {
  key  = "city"
  type = "string"
}

resource "resend_contact_property" "seats" {
  key  = "seats"
  type = "number"
}

# A test address for previewing broadcasts. For mailing lists, use the
# resend_contact_import action instead.
resource "resend_contact" "qa" {
  email      = "qa@example.com"
  first_name = "Quality"
  last_name  = "Assurance"

  # Keys must be contact properties; values are strings or numbers.
  properties = {
    (resend_contact_property.city.key)  = "London"
    (resend_contact_property.seats.key) = 5
  }
}
