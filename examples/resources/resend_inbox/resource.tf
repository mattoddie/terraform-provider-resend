# An inbox on a domain of yours. Creating it fails if the address already has an
# inbox; import that inbox instead.
resource "resend_inbox" "support" {
  email_address = "support@example.com"
  name          = "Support"
  from_name     = "Example Support"
}

# With forwarding, Resend provisions an address to forward mail to, so the inbox
# can receive mail without an MX record. It can only be chosen on creation.
resource "resend_inbox" "alerts" {
  email_address = "alerts@example.com"
  forwarding    = true
}

output "alerts_forward_to" {
  value = resend_inbox.alerts.receiving_address
}
