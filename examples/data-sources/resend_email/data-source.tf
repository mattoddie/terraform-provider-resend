data "resend_email" "welcome" {
  id = "49a3999c-0ce1-4ea6-ab68-afcd6dc2e794"
}

output "welcome_status" {
  value = data.resend_email.welcome.last_event
}
