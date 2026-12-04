---
page_title: "Secrets and state"
description: |-
  Which Resend values are stored in Terraform state, how they behave on import, and how to keep them out of state or protect them.
---

# Secrets and state

## What is stored in state

| Value | Where | Notes |
|---|---|---|
| `token` | `resend_api_key` resource | The API key itself, returned only when the key is created. |
| `signing_secret` | `resend_webhook` resource | Verifies webhook payloads. Read from Resend on every refresh. Changing `rotate_signing_secret_trigger` rotates it. |
| `html`, `text` | `resend_email` and `resend_received_email` data sources | Email bodies, which often hold magic links, one-time codes or password-reset URLs. |
| `request_body`, `response_body` | `resend_log` data source | Requests can hold email content and personal data; responses can hold a new API key's token or a webhook's signing secret. |
| `payload`, `attempts[*].response` | `resend_webhook_event` data source | The payload sent to your endpoint holds recipients' addresses and subjects; your endpoint's responses can echo it. |
| `token` | `resend_api_key` ephemeral resource | Not stored. |
| Provider `api_key` | not stored | Visible to anyone who can read your configuration or variables. |
| Action arguments | not stored | Saved plan files contain them; see [Action arguments and saved plans](#action-arguments-and-saved-plans). |

The stored attributes are sensitive, which hides them in plan and apply output, but **they are stored in plain text in the state file** and in saved plan files.

## Secrets after import

- **API keys** (imported by ID; names are not unique): `token`, `permission` and `domain_id` are null, as the API never returns them. Replace the key (`terraform apply -replace=...`) if Terraform must hold a token. Check the key's real permission in the dashboard before setting `permission`: Terraform cannot detect a mismatch.
- **Webhooks**: `signing_secret` is read from Resend, so it holds the current secret after import. `rotate_signing_secret_trigger` is null, so setting it rotates the secret in the next apply.

Make sure nothing in your configuration needs these values for imported objects.

## Keeping an API key out of state

The ephemeral `resend_api_key` resource (Terraform 1.10+) creates a key when Terraform opens it and deletes it when Terraform closes it, so the token never reaches state or plan files. Plan and apply each open it, so each creates its own key. Use it to hand a scoped `sending_access` key to something for one run, such as a smoke test or another provider's configuration; like any ephemeral value it can only go to provider configuration, write-only attributes, other ephemeral resources, ephemeral variables and outputs. Creating it needs a full-access provider key.

If Terraform is killed before closing it, the key is not deleted, so give ephemeral keys recognisable names to find strays in the dashboard.

The provider's own `api_key` can also come from an ephemeral value, such as one read from a secrets manager.

A long-lived key, such as one your application uses, needs the managed resource, and its token is in state. Write-only attributes cannot help: Resend generates the token.

## Action arguments and saved plans

Actions keep nothing in state, but their arguments are in the plan. `sensitive()` hides a value in output, yet a plan saved with `terraform plan -out` contains every action argument in plain text, attachment `content` included; the provider cannot mark action arguments sensitive or write-only. Protect saved plans that invoke actions as you protect state, and for confidential data prefer values Resend fetches or fills in itself, such as an attachment `path` URL or template variables.

## Protecting state

- Use a remote backend with encryption at rest and access control (an encrypted, restricted S3 bucket, HCP Terraform), never state in git.
- Restrict who can read state and saved plans, and run `terraform output` and `terraform show`.
- OpenTofu can also encrypt state and plan files client-side with its `encryption` block; Terraform has no equivalent.
- Pass `token` or `signing_secret` on only through outputs with `sensitive = true`.
- If state may have been exposed, replace the `resend_api_key` or change the webhook's `rotate_signing_secret_trigger`.
