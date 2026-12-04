# Read the signing secret of a webhook, for example one managed in another
# configuration, without storing it in this configuration's state or plan.
ephemeral "resend_webhook" "app" {
  id = "4dd369bc-aa82-4ff3-97de-514ae3000ee0"
}

variable "signing_secret_version" {
  type        = number
  default     = 1
  description = "Increase by one after rotating the webhook's secret, to write the new one."
}

# Hand it to a secret store's write-only attribute, which keeps it out of
# state too. Write-only values are written again only when the version
# changes.
resource "aws_secretsmanager_secret" "resend_webhook" {
  name = "resend-webhook-signing-secret"
}

resource "aws_secretsmanager_secret_version" "resend_webhook" {
  secret_id                = aws_secretsmanager_secret.resend_webhook.id
  secret_string_wo         = ephemeral.resend_webhook.app.signing_secret
  secret_string_wo_version = var.signing_secret_version
}
