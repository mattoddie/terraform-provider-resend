resource "resend_event" "user_created" {
  name = "user.created"
}

resource "resend_template" "welcome" {
  name    = "Welcome"
  from    = "Acme <hello@example.com>"
  subject = "Welcome to Acme"
  html    = "<h1>Welcome!</h1>"
}

# When a user.created event is sent for a contact, send them the welcome
# template. The automation stays disabled until you set enabled = true: an
# enabled automation sends real email whenever the event is sent.
resource "resend_automation" "welcome" {
  name    = "Welcome"
  enabled = false

  steps = jsonencode([
    {
      key    = "start"
      type   = "trigger"
      config = { event_name = resend_event.user_created.name }
    },
    {
      key    = "welcome"
      type   = "send_email"
      config = { template = { id = resend_template.welcome.id } }
    },
  ])

  connections = jsonencode([
    { from = "start", to = "welcome" },
  ])
}
