# Send a personalised email to each on-call engineer in one request:
#   terraform apply -invoke=action.resend_email_batch_send.rota
variable "on_call" {
  type = map(string) # name => email address
}

action "resend_email_batch_send" "rota" {
  config {
    emails = [
      for name, address in var.on_call : {
        from     = "Rota <rota@mail.example.com>"
        to       = [address]
        template = { id = "on-call-rota", variables = jsonencode({ name = name }) }
      }
    ]
  }
}
