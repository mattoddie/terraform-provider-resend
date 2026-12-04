resource "resend_inbox" "support" {
  email_address = "support@example.com"
}

# Labels belong to one inbox; their names are unique within it, without regard
# to case. Without a color, Resend picks one from the dashboard palette.
resource "resend_inbox_label" "billing" {
  inbox_id = resend_inbox.support.id
  name     = "Billing"
  color    = "#30A46C"
}

resource "resend_inbox_label" "urgent" {
  inbox_id = resend_inbox.support.id
  name     = "Urgent"
}
