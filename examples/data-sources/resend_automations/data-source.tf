data "resend_automations" "enabled" {
  status = "enabled"
}

output "enabled_automations" {
  value = [for a in data.resend_automations.enabled.automations : a.name]
}
