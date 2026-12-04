data "resend_automation_runs" "failed" {
  automation_id = "c9b5d1f4-0a5e-4d4f-8a52-1b3e2f6a7c90"
  status        = ["failed"]
}

# Warn on every plan while the automation has failed runs.
check "welcome_automation_healthy" {
  assert {
    condition     = length(data.resend_automation_runs.failed.runs) == 0
    error_message = "The welcome automation has ${length(data.resend_automation_runs.failed.runs)} failed runs."
  }
}
