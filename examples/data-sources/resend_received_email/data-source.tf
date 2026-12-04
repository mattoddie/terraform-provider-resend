data "resend_received_email" "support" {
  id = "4ef9a417-02e9-4d39-ad75-9611e0fcc33c"
}

output "support_subject" {
  value = data.resend_received_email.support.subject
}
