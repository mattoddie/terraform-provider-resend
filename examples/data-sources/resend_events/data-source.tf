data "resend_events" "all" {}

output "event_names" {
  value = [for e in data.resend_events.all.events : e.name]
}
