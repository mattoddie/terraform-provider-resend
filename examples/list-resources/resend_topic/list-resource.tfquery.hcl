# terraform query -generate-config-out=topics.tf writes import and resource blocks.
list "resend_topic" "all" {
  provider = resend
}
