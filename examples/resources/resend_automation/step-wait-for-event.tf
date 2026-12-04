# wait_for_event: waits for config.event_name, or until the optional
# config.timeout (at most 30 days). Connection types: event_received, timeout.
resource "resend_automation" "wait_for_event" {
  name = "Nudge until verified"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "user.created" } },
    { key = "verified", type = "wait_for_event", config = { event_name = "user.verified", timeout = "3 days" } },
    { key = "thanks", type = "send_email", config = { template = { id = "thanks-for-verifying" } } },
    { key = "nudge", type = "send_email", config = { template = { id = "please-verify" } } },
  ])

  connections = jsonencode([
    { from = "start", to = "verified" },
    { from = "verified", to = "thanks", type = "event_received" },
    { from = "verified", to = "nudge", type = "timeout" },
  ])
}
