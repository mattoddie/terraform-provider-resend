data "resend_received_email" "support" {
  id = "4ef9a417-02e9-4d39-ad75-9611e0fcc33c"
}

output "support_subject" {
  value = data.resend_received_email.support.subject
}

# Whether the sender passed DMARC; null for emails received before Resend
# reported it.
output "support_dmarc" {
  value = try(data.resend_received_email.support.authentication.dmarc, null)
}
