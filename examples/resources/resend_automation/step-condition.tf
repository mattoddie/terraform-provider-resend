# condition: branches on a rule (type = "rule": field, operator and usually
# value) or on rules combined with type = "and" or "or". Fields start with
# event. (trigger payload), contact. or wait_events. (events received by
# earlier wait_for_event steps). Connection types: condition_met,
# condition_not_met.
resource "resend_automation" "condition" {
  name = "Big orders get a thank-you"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "order.created" } },
    {
      key  = "big_order"
      type = "condition"
      config = {
        type = "and"
        rules = [
          { type = "rule", field = "event.total", operator = "gte", value = 100 },
          { type = "rule", field = "event.country", operator = "eq", value = "GB" },
        ]
      }
    },
    { key = "thanks", type = "send_email", config = { template = { id = "big-thanks" } } },
    { key = "receipt", type = "send_email", config = { template = { id = "receipt" } } },
  ])

  connections = jsonencode([
    { from = "start", to = "big_order" },
    { from = "big_order", to = "thanks", type = "condition_met" },
    { from = "big_order", to = "receipt", type = "condition_not_met" },
  ])
}
