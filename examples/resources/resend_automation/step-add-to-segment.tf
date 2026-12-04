resource "resend_segment" "customers" {
  name = "Customers"
}

# add_to_segment: adds the contact to the segment config.segment_id.
resource "resend_automation" "add_to_segment" {
  name = "Tag new customers"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "order.created" } },
    { key = "tag", type = "add_to_segment", config = { segment_id = resend_segment.customers.id } },
  ])

  connections = jsonencode([
    { from = "start", to = "tag" },
  ])
}
