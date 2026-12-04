# terraform query -generate-config-out=properties.tf writes import and resource blocks.
list "resend_contact_property" "all" {
  provider = resend
}
