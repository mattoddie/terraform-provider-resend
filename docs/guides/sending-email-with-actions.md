---
page_title: "Sending email with actions"
description: |-
  Send, schedule, reschedule and cancel email from Terraform with actions, safely.
---

# Sending email with actions

The provider sends email with [Terraform actions](https://developer.hashicorp.com/terraform/language/block/action) (Terraform 1.14+), never resources:

| Action | What it does |
|---|---|
| [`resend_email_send`](../actions/email_send) | Sends one email, or schedules it with `scheduled_at`. |
| [`resend_email_batch_send`](../actions/email_batch_send) | Sends up to 100 emails in one request, all or nothing. |
| [`resend_email_reschedule`](../actions/email_reschedule) | Moves a scheduled email to a new time. |
| [`resend_email_cancel`](../actions/email_cancel) | Cancels a scheduled email. |

A sent email cannot be updated or deleted, and a resource would send again whenever it was replaced (a changed argument, `-replace`, lost state). An action runs only when invoked and leaves nothing in state, so `plan` and `apply` never send by accident.

The [`resend_email`](../data-sources/email) data source reads a sent email back, including its `last_event` (`sent`, `delivered`, `scheduled`, `canceled` and so on). Read it in a later run than the send: in the same apply it can be read before the action runs, even when it depends on the triggering resource.

~> **Actions send real email to real recipients.** Test with addresses you own, or Resend's test addresses such as `delivered@resend.dev`.

## Invoking by hand

```terraform
action "resend_email_send" "announcement" {
  config {
    from    = "Acme <news@mail.example.com>"
    to      = ["team@example.com"]
    subject = "We moved our email to Resend"
    text    = "From today, our email goes out through Resend."
  }
}
```

```shell
terraform apply -invoke=action.resend_email_send.announcement
```

`-invoke` plans and runs only that action, showing its arguments for you to confirm.

## Invoking from a resource event

An `action_trigger` in a resource's `lifecycle` block runs actions when the resource is created or updated:

```terraform
resource "resend_domain_verification" "mail" {
  domain_id = resend_domain.mail.id

  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.resend_email_send.domain_verified]
    }
  }
}
```

- `after_create` on a resource created once (a domain verification, a new webhook, a release marker) sends once.
- `after_update` sends whenever the resource changes in place, which may be often.
- Never trigger from a resource that changes on every apply, such as a `terraform_data` with `timestamp()` input.

If the action fails, the resource is still created and the next apply does not run the action again; invoke it by hand if the email must still go.

## Idempotency: repeats are sent once

Every send carries an `Idempotency-Key` header. Resend remembers it for 24 hours: the same key with the same body returns the first response without delivering again; the same key with a different body is rejected.

By default the key is the hex SHA-256 of the request's canonical JSON (keys sorted, no extra whitespace), so:

- invoking the same email twice within 24 hours delivers it once;
- the provider can retry after a network error, timeout or server error without a duplicate (requests without a key are never retried);
- a send that differs in any argument, even one recipient, is a new email.

To send the same email again on purpose, set an `idempotency_key` that changes:

```terraform
action "resend_email_send" "daily_digest" {
  config {
    from            = "Digest <digest@mail.example.com>"
    to              = ["team@example.com"]
    subject         = "Daily digest"
    text            = "..."
    idempotency_key = "daily-digest-${formatdate("YYYY-MM-DD", plantimestamp())}"
  }
}
```

`resend_email_batch_send` has one key for the whole batch.

## Scheduling

`scheduled_at` sends later, up to 30 days ahead, as a timestamp (`2026-12-25T09:00:00Z`) or natural language (`in 1 hour`). The action reports `Scheduled <id> for <time>`; pass that ID (also in the dashboard) to `resend_email_reschedule` or `resend_email_cancel` before it is sent. Batches cannot be scheduled: Resend's batch endpoint does not document it, so use `resend_email_send` for each email you want to send later.

## Templates and attachments

`template` sends a published [`resend_template`](../resources/template) instead of `html` and `text`; `variables` fills it and keeps JSON types. `from` and `subject` can be left out when the template has defaults for them; when set, they override the template's. In a batch, write `variables` with `jsonencode()` (providers cannot take values of any type inside a list), not hand-written JSON: the default key hashes the JSON as written, so `3` and `3.0` give different keys.

`attachments` take Base64 `content` (such as `sensitive(filebase64("report.pdf"))`) or a `path` URL that Resend downloads. Batches take no attachments.

~> **Action arguments, attachment `content` included, are part of the plan.** `sensitive()` hides them in output, but a plan saved with `terraform plan -out` contains them, and the provider cannot mark action arguments sensitive or write-only. Prefer `path` for anything confidential. See [Secrets and state](secrets-and-state#action-arguments-and-saved-plans).
