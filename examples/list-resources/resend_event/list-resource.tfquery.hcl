# terraform query -generate-config-out=events.tf writes import and resource blocks.
list "resend_event" "all" {
  provider = resend
}
