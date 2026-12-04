---
page_title: "Webhooks"
description: |-
  Create a Resend webhook, hand its signing secret to your application's secret store, rotate the secret, and replay events your endpoint missed.
---

# Webhooks

A Resend webhook sends a signed HTTPS request to your endpoint for each subscribed event, such as a delivered or bounced email; your application needs the signing secret to check the signature. This guide follows the scenario in [`examples/scenarios/webhooks-to-endpoint`](https://github.com/mattoddie/terraform-provider-resend/tree/main/examples/scenarios/webhooks-to-endpoint), which keeps the secret in AWS Secrets Manager; any secret store with a Terraform provider works the same way. It needs Terraform 1.14 (1.11 for the write-only attribute, 1.14 for the replay action).

## The scenario

```terraform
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

# Delivers one event to the endpoint again, for example after the
# application was down:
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

output "signing_secret_arn" {
  value = aws_secretsmanager_secret.resend_webhook.arn
}
```

```shell
terraform apply -var endpoint=https://app.example.com/webhooks/resend
```

`events` lists the event types, such as `email.delivered`, `email.bounced`, `contact.updated` or `domain.updated`. A name this provider version does not know gets a warning and is sent as it is, so new Resend events work at once; Resend rejects names it does not accept. `enabled = false` pauses the webhook and keeps its endpoint, events and secret.

## Handing the secret to your application

The signing secret (`whsec_...`) is stored in `signing_secret`, in plain text in state ([Secrets and state](secrets-and-state)). Pass it straight to your secret store. In the scenario, `aws_secretsmanager_secret_version` takes it in the write-only `secret_string_wo`, so it is in state once, not twice. A write-only attribute is written again only when its version changes, so `secret_string_wo_version` follows the same variable as the rotation trigger.

For a store Terraform does not manage, read it by hand with a sensitive output:

```terraform
output "webhook_signing_secret" {
  value     = resend_webhook.app.signing_secret
  sensitive = true
}
```

```shell
terraform output -raw webhook_signing_secret
```

Resend signs each request in the `svix-id`, `svix-timestamp` and `svix-signature` headers; Resend's SDKs check them (for example `Webhooks.Verify` in the Go SDK). Reject requests that fail.

## Rotating the secret

Change `rotate_signing_secret_trigger` and apply. The webhook is updated in place with a new secret, and in the scenario the same apply writes it to Secrets Manager:

```shell
terraform apply -var endpoint=https://app.example.com/webhooks/resend -var signing_secret_version=2
```

~> **The old secret stops working as soon as Resend rotates it.** Requests sent before your application picks up the new secret fail verification. Have the application reload the secret when it changes (or on a verification failure), and replay events that failed in that window.

**After import**, `signing_secret` and `rotate_signing_secret_trigger` are null, so a configuration that sets the trigger, as the scenario does, **rotates the secret in the first apply after the import**, and your application's secret stops working then. To choose the moment, import without `rotate_signing_secret_trigger` (and without the Secrets Manager version, which has nothing to write yet), apply, and add both when ready. See the [`resend_webhook` page](../resources/webhook#import) for import syntax.

## Replaying missed events

Resend records failed deliveries. Find them in the dashboard or with the API; each event has an `id`, a `type` and a `status` (`pending`, `attempting`, `success` or `failed`):

```shell
curl -s -H "Authorization: Bearer $RESEND_API_KEY" \
  "https://api.resend.com/webhooks/$(terraform output -raw webhook_id)/events" |
  jq -r '.data[] | select(.status == "failed") | .id'
```

The list is paged: when `has_more` is `true`, fetch the next page with `?after=<last id>`.

Replay one event with the `resend_webhook_event_replay` action:

```shell
terraform apply -invoke=action.resend_webhook_event_replay.missed \
  -var endpoint=https://app.example.com/webhooks/resend \
  -var replay_event_id=5d3b7a1e-9c2f-4b7e-8a41-0e6f3c1d2b90
```

Resend queues the event again and the action does not wait for the result; check its status afterwards. Every invocation delivers once more, so replay only events that were really missed, and have your handler ignore duplicates by remembering processed `svix-id`s.

For several events, invoke once per event:

```shell
for id in $(curl -s -H "Authorization: Bearer $RESEND_API_KEY" \
  "https://api.resend.com/webhooks/$(terraform output -raw webhook_id)/events" |
  jq -r '.data[] | select(.status == "failed") | .id'); do
  terraform apply -auto-approve -invoke=action.resend_webhook_event_replay.missed \
    -var endpoint=https://app.example.com/webhooks/resend -var replay_event_id="$id"
done
```
