# A text property. Contacts without a value get the fallback.
resource "resend_contact_property" "city" {
  key            = "city"
  type           = "string"
  fallback_value = "your city"
}

# A number property without a fallback.
resource "resend_contact_property" "seats" {
  key  = "seats"
  type = "number"
}

# fallback_value must match type: a number for a number property.
resource "resend_contact_property" "loyalty_points" {
  key            = "loyalty_points"
  type           = "number"
  fallback_value = 0
}
