data "resend_webhooks" "all" {}

output "paused_webhooks" {
  value = [for w in data.resend_webhooks.all.webhooks : w.endpoint if !w.enabled]
}
