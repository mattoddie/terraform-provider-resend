# terraform query -generate-config-out=suppressions.tf writes import and resource blocks.
list "resend_suppression" "all" {
  provider = resend
}

# Only the addresses you suppressed by hand.
list "resend_suppression" "manual" {
  provider = resend
  config {
    origin = "manual"
  }
}
