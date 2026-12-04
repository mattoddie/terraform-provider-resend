# Credentials come from the environment: RESEND_API_KEY (a full-access key)
# and the usual AWS variables (AWS_PROFILE or AWS_ACCESS_KEY_ID, AWS_REGION).
provider "resend" {}

provider "aws" {}

variable "endpoint" {
  type        = string
  description = "The HTTPS URL of your application's webhook handler."
}

variable "signing_secret_version" {
  type        = number
  default     = 1
  description = "Increase by one to rotate the webhook's signing secret. The same apply writes the new secret to Secrets Manager."
}

variable "replay_event_id" {
  type        = string
  default     = null
  description = "The ID of a webhook event to deliver again. Only needed when invoking action.resend_webhook_event_replay.missed."
}

resource "resend_webhook" "app" {
  endpoint = var.endpoint
  events = [
    "email.delivered",
    "email.bounced",
    "email.complained",
    "contact.updated",
  ]

  # Changing this value rotates the secret in place. Setting it when the
  # webhook is created rotates nothing.
  rotate_signing_secret_trigger = tostring(var.signing_secret_version)
}

# Where the application reads the signing secret from.
resource "aws_secretsmanager_secret" "resend_webhook" {
  name        = "resend/webhook-signing-secret"
  description = "Signing secret of the Resend webhook for ${var.endpoint}"
}

# Write-only, so the secret is in state once (in resend_webhook), not twice.
# It is rewritten only when secret_string_wo_version changes, so both follow
# signing_secret_version.
resource "aws_secretsmanager_secret_version" "resend_webhook" {
  secret_id                = aws_secretsmanager_secret.resend_webhook.id
  secret_string_wo         = resend_webhook.app.signing_secret
  secret_string_wo_version = var.signing_secret_version
}

# The failed deliveries among the webhook's 100 newest events.
data "resend_webhook_events" "failed" {
  webhook_id = resend_webhook.app.id
  status     = ["failed"]
}

# Delivers one event to the endpoint again, for example after the
# application was down (event IDs from the failed_event_ids output):
#   terraform apply -invoke=action.resend_webhook_event_replay.missed -var replay_event_id=<event ID>
action "resend_webhook_event_replay" "missed" {
  config {
    webhook_id = resend_webhook.app.id
    event_id   = var.replay_event_id
  }
}

output "webhook_id" {
  value = resend_webhook.app.id
}

output "failed_event_ids" {
  value = data.resend_webhook_events.failed.events[*].id
}

output "signing_secret_arn" {
  value = aws_secretsmanager_secret.resend_webhook.arn
}
