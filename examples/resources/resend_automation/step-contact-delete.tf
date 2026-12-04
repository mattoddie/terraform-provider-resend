# contact_delete: deletes the contact. config is an empty object.
resource "resend_automation" "contact_delete" {
  name = "Forget closed accounts"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "account.closed" } },
    { key = "forget", type = "contact_delete", config = {} },
  ])

  connections = jsonencode([
    { from = "start", to = "forget" },
  ])
}
