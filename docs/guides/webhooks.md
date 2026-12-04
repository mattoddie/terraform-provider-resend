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

A configuration that does not manage the webhook, or must not store the secret, can read it with the ephemeral `resend_webhook` resource instead, which keeps it out of that configuration's state and plan files ([Keeping a webhook signing secret out of state](secrets-and-state#keeping-a-webhook-signing-secret-out-of-state)).

Resend signs each request in the `svix-id`, `svix-timestamp` and `svix-signature` headers; Resend's SDKs check them (for example `Webhooks.Verify` in the Go SDK). Reject requests that fail.

## Rotating the secret

Change `rotate_signing_secret_trigger` and apply. The webhook is updated in place with a new secret, and in the scenario the same apply writes it to Secrets Manager:

```shell
terraform apply -var endpoint=https://app.example.com/webhooks/resend -var signing_secret_version=2
```

~> **The old secret stops working as soon as Resend rotates it.** Requests sent before your application picks up the new secret fail verification. Have the application reload the secret when it changes (or on a verification failure), and replay events that failed in that window.

**After import**, `signing_secret` holds the current secret but `rotate_signing_secret_trigger` is null, so a configuration that sets the trigger, as the scenario does, **rotates the secret in the first apply after the import**, and your application's secret stops working then. To choose the moment, import without `rotate_signing_secret_trigger` (and without the Secrets Manager version), apply, and add both when ready. See the [`resend_webhook` page](../resources/webhook#import) for import syntax.

## Replaying missed events

Resend records every delivery. The `resend_webhook_events` data source lists the webhook's newest events, each with an `id`, a `type` and a `status` (`pending`, `attempting`, `success` or `failed`); in the scenario it keeps the failed ones, and the `failed_event_ids` output shows their IDs as of the last apply (`terraform apply -refresh-only` updates it):

```shell
terraform output -json failed_event_ids
```

It reads the 100 newest events by default; set `limit` (up to 1000) to look further back. To see why one failed, read it with the `resend_webhook_event` data source: its `attempts` list the status code and response body of each delivery attempt, and `payload` holds the JSON sent (sensitive, as it carries recipients' addresses).

Replay one event with the `resend_webhook_event_replay` action:

```shell
terraform apply -invoke=action.resend_webhook_event_replay.missed \
  -var endpoint=https://app.example.com/webhooks/resend \
  -var replay_event_id=msg_1srOrx2ZWZBpBUvZwXKQmoEYga2
```

Resend queues the event again and the action does not wait for the result; check its status afterwards. Every invocation delivers once more, so replay only events that were really missed, and have your handler ignore duplicates by remembering processed `svix-id`s.

For several events, invoke once per event:

```shell
for id in $(terraform output -json failed_event_ids | jq -r '.[]'); do
  terraform apply -auto-approve -invoke=action.resend_webhook_event_replay.missed \
    -var endpoint=https://app.example.com/webhooks/resend -var replay_event_id="$id"
done
```
