# terraform query -generate-config-out=memberships.tf writes import and resource blocks.
# The segments one contact is in, given by ID or email address.
list "resend_contact_segment" "qa" {
  provider = resend

  config {
    contact_id = "qa@example.com"
  }
}

# The memberships of every contact another list block finds, one request each.
list "resend_contact" "first_100" {
  provider = resend
  limit    = 100
}

list "resend_contact_segment" "first_100" {
  provider = resend
  for_each = toset([for r in list.resend_contact.first_100.data : r.identity.id])

  config {
    contact_id = each.value
  }
}
