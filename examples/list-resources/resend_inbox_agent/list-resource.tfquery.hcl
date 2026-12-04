# terraform query -generate-config-out=agents.tf writes import and resource blocks.
# Every inbox's agent settings, with their current values.
list "resend_inbox_agent" "all" {
  provider         = resend
  include_resource = true
}

# One inbox's, given by inbox ID or address.
list "resend_inbox_agent" "support" {
  provider = resend

  config {
    inbox_id = "support@example.com"
  }
}
