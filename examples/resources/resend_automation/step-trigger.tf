# trigger: starts the automation when config.event_name is sent for a contact.
# A trigger alone is valid but does nothing.
resource "resend_automation" "trigger_only" {
  name = "Trigger only"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "user.created" } },
  ])

  connections = jsonencode([])
}
