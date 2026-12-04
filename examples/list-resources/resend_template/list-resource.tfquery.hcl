# terraform query -generate-config-out=templates.tf writes import and resource blocks.
list "resend_template" "all" {
  provider = resend
}
