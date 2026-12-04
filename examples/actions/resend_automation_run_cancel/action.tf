variable "run_id" {
  type        = string
  default     = null
  description = "The ID of the automation run to cancel."
}

# The welcome automation's runs in progress, to find the one to cancel.
data "resend_automation_runs" "running" {
  automation_id = "c9b5d1f4-0a5e-4d4f-8a52-1b3e2f6a7c90"
  status        = ["running"]
}

output "running_run_ids" {
  value = data.resend_automation_runs.running.runs[*].id
}

action "resend_automation_run_cancel" "welcome" {
  config {
    automation_id = "c9b5d1f4-0a5e-4d4f-8a52-1b3e2f6a7c90"
    run_id        = var.run_id
  }
}

# Cancel one contact's run; the automation keeps running for everyone else:
#   terraform apply -invoke=action.resend_automation_run_cancel.welcome -var run_id=<run ID>
