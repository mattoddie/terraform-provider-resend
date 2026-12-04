# terraform query -generate-config-out=labels.tf writes import and resource blocks.
# One inbox's labels, given by inbox ID or address.
list "resend_inbox_label" "support" {
  provider         = resend
  include_resource = true

  config {
    inbox_id = "support@example.com"
  }
}
