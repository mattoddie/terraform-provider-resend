# Look an automation up by name, which must match exactly one automation...
data "resend_automation" "welcome" {
  name = "Welcome"
}

# ...or by ID.
data "resend_automation" "by_id" {
  id = "c9b5d1f4-0a5e-4d4f-8a52-1b3e2f6a7c90"
}

output "welcome_step_types" {
  value = [for s in jsondecode(data.resend_automation.welcome.steps) : s.type]
}
