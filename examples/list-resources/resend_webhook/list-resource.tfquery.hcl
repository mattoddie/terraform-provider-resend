# terraform query -generate-config-out=webhooks.tf writes import and resource blocks.
list "resend_webhook" "all" {
  provider = resend
}
