# Look an inbox up by email address (case does not matter)...
data "resend_inbox" "by_address" {
  email_address = "support@example.com"
}

# ...or by ID.
data "resend_inbox" "by_id" {
  id = "5c9d3a2e-7f4b-4c1d-9e0a-2b8f6d1a3c47"
}

output "support_unread" {
  value = data.resend_inbox.by_address.unread
}
