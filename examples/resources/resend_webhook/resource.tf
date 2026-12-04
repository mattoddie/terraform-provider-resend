# Receive delivery events, including bounces and complaints, at an HTTPS
# endpoint. The signing secret is stored in state (sensitive).
resource "resend_webhook" "events" {
  endpoint = "https://example.com/resend/webhooks"
  events   = ["email.delivered", "email.bounced", "email.complained"]
}

# A paused webhook, with its secret rotated whenever the version changes.
resource "resend_webhook" "audit" {
  endpoint = "https://example.com/resend/audit"
  events   = ["domain.created", "domain.updated", "domain.deleted"]
  enabled  = false

  rotate_signing_secret_trigger = "2026-12"
}

output "webhook_signing_secret" {
  value     = resend_webhook.events.signing_secret
  sensitive = true
}
