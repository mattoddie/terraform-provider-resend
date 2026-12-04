resource "resend_inbox" "support" {
  email_address = "support@example.com"
}

# Manages only the settings you set. Removing a setting, or destroying the
# resource, clears it.
resource "resend_inbox_agent" "support" {
  inbox_id = resend_inbox.support.id

  instructions = <<-EOT
    Answer billing questions politely and briefly.
    Never promise a refund; hand those to a person.
  EOT

  tone    = "concise_professional"
  actions = ["draft_reply", "add_labels", "archive"]
}
