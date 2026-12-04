# terraform query -generate-config-out=segments.tf writes import and resource blocks.
list "resend_segment" "all" {
  provider = resend
}
