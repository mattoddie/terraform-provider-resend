action "resend_template_duplicate" "welcome" {
  config {
    template_id = "welcome" # a template ID or alias
  }
}

# Copy the template into a new draft; the new template's ID is in the progress
# message:
#   terraform apply -invoke=action.resend_template_duplicate.welcome
