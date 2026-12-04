# contact_update: changes the contact: first_name, last_name, unsubscribed
# and custom properties, each a fixed value or { var = "event.<property>" }.
resource "resend_automation" "contact_update" {
  name = "Record the plan"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "plan.changed" } },
    {
      key  = "update"
      type = "contact_update"
      config = {
        first_name = { var = "event.first_name" }
        properties = { plan = { var = "event.plan" } }
      }
    },
  ])

  connections = jsonencode([
    { from = "start", to = "update" },
  ])
}
