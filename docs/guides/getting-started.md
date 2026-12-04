---
page_title: "Getting started"
description: |-
  Install the Resend provider, create a domain and a webhook, and verify the domain.
---

# Getting started

From nothing to a verified Resend domain and a webhook, using the scenario in [`examples/scenarios/getting-started`](https://github.com/mattoddie/terraform-provider-resend/tree/main/examples/scenarios/getting-started). You need a Resend account, a domain or subdomain you can add DNS records to, and a public HTTPS URL for webhook events.

## 1. Create an API key

Create a **full-access** key in the [Resend dashboard](https://resend.com/api-keys) (a sending-only key cannot manage domains or webhooks) and export it:

```shell
export RESEND_API_KEY=re_xxxxxxxx
```

The scenario declares a sensitive `api_key` variable: pass it with `TF_VAR_api_key`, or drop the `api_key` line and rely on `RESEND_API_KEY`.

## 2. The scenario

Save this as `main.tf` and run `terraform init`.

```terraform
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
```

- `resend_domain` registers the domain. Its `records` map, keyed by purpose (`dkim`, `spf_mx`, `spf_txt` and so on), holds the DNS records to publish; the keys are known at plan time, so DNS resources can use it with `for_each` in the same apply.
- `resend_domain_verification` waits until Resend has verified the domain. It is off on the first apply because the DNS records do not exist yet.
- `resend_webhook` subscribes an endpoint to the listed events. Its signing secret is a sensitive attribute.

## 3. Apply, publish DNS, apply again

```shell
terraform apply \
  -var domain_name=mail.example.com \
  -var webhook_endpoint=https://example.com/resend/webhooks
```

Publish the records in the `dns_records` output with your DNS provider, by hand or with DNS resources that use `resend_domain.mail.records`. Then verify:

```shell
terraform apply \
  -var domain_name=mail.example.com \
  -var webhook_endpoint=https://example.com/resend/webhooks \
  -var verify_domain=true
```

Verification waits up to the `create` timeout (30 minutes by default). If it fails, nothing is saved to state: fix the records and run the same command again. See [`resend_domain_verification`](../resources/domain_verification) for details.

If your DNS is in the same configuration, make `resend_domain_verification` depend on the DNS record resources and drop `verify_domain`, so one apply does everything. The [domain onboarding guide](domain-onboarding-cloudflare) shows this with Cloudflare.

## 4. Read the webhook signing secret

```shell
terraform output -raw webhook_signing_secret
```

The secret is stored in state; see [Secrets and state](secrets-and-state).

## Next steps

- [Webhooks](webhooks): hand the signing secret to your application and rotate it.
- [Adopting an existing account](adopting-an-existing-account): bring existing domains, templates or contacts under Terraform.
- [Rate limits and retries](rate-limits-and-retries): if you manage many objects.
- [Secrets and state](secrets-and-state): before you choose a state backend.
