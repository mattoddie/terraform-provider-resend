action "resend_automation_stop" "welcome" {
  config {
    automation_id = "c9b5d1f4-0a5e-4d4f-8a52-1b3e2f6a7c90"
  }
}

# Stop the automation at once (Resend may also cancel its runs in progress):
#   terraform apply -invoke=action.resend_automation_stop.welcome
# If a resend_automation manages it with enabled = true, set enabled = false
# there too, or the next apply enables it again.
