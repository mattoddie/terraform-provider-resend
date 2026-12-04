# send_email: sends a published template (ID or alias) to the contact.
# Optional: template.variables (static, or { var = "event.<property>" } from
# the event payload), and from, subject, reply_to and topic_id overrides.
resource "resend_automation" "send_email" {
  name = "Order confirmation"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "order.created" } },
    {
      key  = "confirm"
      type = "send_email"
      config = {
        template = {
          id        = "order-confirmation"
          variables = { ORDER_ID = { var = "event.order_id" } }
        }
        subject = "Your order is confirmed"
      }
    },
  ])

  connections = jsonencode([
    { from = "start", to = "confirm" },
  ])
}
