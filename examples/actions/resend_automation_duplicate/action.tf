action "resend_automation_duplicate" "welcome" {
  config {
    automation_id = "c9b5d1f4-0a5e-4d4f-8a52-1b3e2f6a7c90"
  }
}

# Copy the automation; the new automation's ID is in the progress message:
#   terraform apply -invoke=action.resend_automation_duplicate.welcome
