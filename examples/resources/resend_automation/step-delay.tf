# delay: waits for config.duration, in natural language (at most 30 days),
# before the next step.
resource "resend_automation" "delay" {
  name = "Follow-up after two days"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "user.created" } },
    { key = "wait", type = "delay", config = { duration = "2 days" } },
    { key = "follow_up", type = "send_email", config = { template = { id = "follow-up" } } },
  ])

  connections = jsonencode([
    { from = "start", to = "wait" },
    { from = "wait", to = "follow_up" },
  ])
}
