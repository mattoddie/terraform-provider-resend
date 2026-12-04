terraform {
  required_providers {
    resend = {
      source = "mattoddie/resend"
    }
  }
}

variable "api_key" {
  type        = string
  sensitive   = true
  description = "A Resend API key with full access."
}

variable "domain_name" {
  type        = string
  description = "A domain or subdomain you control, for example mail.example.com."
}

variable "webhook_endpoint" {
  type        = string
  description = "HTTPS URL that receives Resend webhook events."
}

# Set to true on the second apply, once the DNS records from the
# dns_records output are published with your DNS provider.
variable "verify_domain" {
  type    = bool
  default = false
}

provider "resend" {
  api_key = var.api_key
}

resource "resend_domain" "mail" {
  name   = var.domain_name
  region = "us-east-1"
}

# Waits until Resend reports the domain as verified. Skipped on the first
# apply, because Resend cannot verify records that are not published yet.
resource "resend_domain_verification" "mail" {
  count     = var.verify_domain ? 1 : 0
  domain_id = resend_domain.mail.id

  timeouts = {
    create = "30m"
  }
}

resource "resend_webhook" "events" {
  endpoint = var.webhook_endpoint
  events   = ["email.delivered", "email.bounced", "email.complained"]
}

# Publish these with your DNS provider.
output "dns_records" {
  value = resend_domain.mail.records
}

output "webhook_signing_secret" {
  value     = resend_webhook.events.signing_secret
  sensitive = true
}
