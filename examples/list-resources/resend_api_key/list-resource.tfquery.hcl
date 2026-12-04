# terraform query -generate-config-out=api_keys.tf writes import and resource blocks.
list "resend_api_key" "all" {
  provider = resend
}
