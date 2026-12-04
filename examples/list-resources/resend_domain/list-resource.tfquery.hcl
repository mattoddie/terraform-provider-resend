# terraform query -generate-config-out=domains.tf writes import and resource blocks.
list "resend_domain" "all" {
  provider = resend
}
