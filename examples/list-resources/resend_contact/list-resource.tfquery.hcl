# terraform query -generate-config-out=contacts.tf writes import and resource blocks.
# One segment's contacts; omit config to list every contact.
list "resend_contact" "beta_testers" {
  provider = resend

  config {
    segment_id = "78261eea-8f8b-4381-83c6-79fa7120f1cf"
  }
}
