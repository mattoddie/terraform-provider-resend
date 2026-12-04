# Look a suppression up by email address (case does not matter)...
data "resend_suppression" "by_email" {
  email = "former.customer@example.com"
}

# ...or by ID.
data "resend_suppression" "by_id" {
  id = "4dd369bc-aa82-4ff3-97de-514ae3000ee0"
}

output "why_suppressed" {
  value = data.resend_suppression.by_email.origin
}
