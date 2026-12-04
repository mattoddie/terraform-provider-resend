# terraform query -generate-config-out=inboxes.tf writes import and resource blocks.
list "resend_inbox" "all" {
  provider = resend
}
