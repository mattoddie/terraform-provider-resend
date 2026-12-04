# Changelog

All notable changes to this provider are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## Unreleased

### Provider

- Requests are spaced evenly at `requests_per_second`, so the start of a run, or the first second after an idle spell, no longer sends up to twice the limit and draws 429s.
- A server that accepts a connection but never responds no longer hangs `terraform apply`: the attempt fails after 60 seconds without a response (retried only when safe), and TLS handshakes time out after 10 seconds.
- Errors a retry cannot fix (an unknown host, such as a typo in `base_url`, or a failed TLS certificate check) are reported at once instead of after about 15 seconds of retries.
- New `RESEND_MAX_RETRIES` environment variable, used when `max_retries` is unset.
- Listing stops with an error instead of looping if the API returns the same page again.

### Domains

- Removing `tracking_subdomain` from a `resend_domain` is now a plan-time error, because Resend does not allow removing it once set. Change it to another subdomain, or destroy and recreate the domain.
- The `resend_domain` and `resend_template` list resources stop reading pages once `limit` is reached.

### API keys

- The ephemeral `resend_api_key` escapes the key ID when deleting the key.

### Webhooks

- `resend_webhook.signing_secret` is read from Resend on every refresh, so it is set after an import and a secret rotated outside Terraform is picked up.
- The `resend_webhook` data source has a sensitive `signing_secret` attribute.

### Contacts

- Changing a contact's `email`, other than its case, replaces the contact, because Resend's update API does not take an email. Its `resend_contact_segment` and `resend_contact_topic_subscription` resources are replaced too.
- A contact whose configuration omits `properties` keeps its properties, including on the first apply after an import. Removing `properties` altogether now leaves the values on the contact.
- `resend_contact_segment` refuses to take over a membership that already exists and gives the `terraform import` command instead.
- Contact emails containing characters such as `#`, `?` or `%` are escaped in association import IDs, and segment IDs are escaped when listing contacts.

### Broadcasts

- `reply_to = []` no longer fails with "Provider produced inconsistent result after apply".

### Events and automations

- Creating a `resend_event` whose name already exists fails with the `terraform import` command to use, instead of a bare 409.

### Suppressions

- Update plans no longer show `source_id` as known after apply.

### Inboxes

- `resend_inbox.receiving_address` no longer shows `(known after apply)` when an inbox without forwarding is updated in place.

### Email

- `resend_email_send` and `resend_email_batch_send`: `from` is optional when `template` is set; the template's sender is used.
- `resend_email_batch_send`: each email accepts `scheduled_at`.

### Account

- The `resend_log` data source's descriptions say request and response bodies are stored in state in plain text.

## 0.1.0 (2026-12-04)

First release.

### Provider

- Configuration: `api_key` (sensitive, ephemeral-capable, or `RESEND_API_KEY`), `base_url` (`RESEND_BASE_URL`), `requests_per_second` (`RESEND_REQUESTS_PER_SECOND`, default 10) and `max_retries` (default 5).
- Client-side rate limiting, and retries of 429s and of 500/502/503/504 and network errors where a retry cannot create a duplicate.
- Clear errors for sending-only API keys and for quota limits.

### Domains

- `resend_domain` resource, with DNS `records` keyed at plan time for `for_each`.
- `resend_domain_verification` resource, which waits until a domain is verified.
- `resend_domain_forge` resource.
- `resend_domain` and `resend_domains` data sources; `resend_domain` list resource.
- `resend_domain_verify` and `resend_domain_claim` actions.

### API keys

- `resend_api_key` resource and ephemeral resource.
- `resend_api_key` and `resend_api_keys` data sources; `resend_api_key` list resource.

### Webhooks

- `resend_webhook` resource, with in-place signing secret rotation.
- `resend_webhook` and `resend_webhooks` data sources; `resend_webhook` list resource.
- `resend_webhook_event_replay` action.

### Templates

- `resend_template` resource, with typed variables and publishing.
- `resend_template` and `resend_templates` data sources; `resend_template` list resource.
- `resend_template_publish` and `resend_template_duplicate` actions.

### Topics

- `resend_topic` resource, `resend_topic` and `resend_topics` data sources, and list resource.

### Contacts

- `resend_contact`, `resend_contact_property`, `resend_segment`, `resend_contact_segment` and `resend_contact_topic_subscription` resources.
- `resend_contact`, `resend_contacts`, `resend_contact_property`, `resend_contact_properties`, `resend_segment` and `resend_segments` data sources.
- `resend_contact`, `resend_contact_property` and `resend_segment` list resources.
- `resend_contact_import` action, which imports contacts from CSV.

### Broadcasts

- `resend_broadcast` resource for drafts; applying never sends.
- `resend_broadcast` and `resend_broadcasts` data sources; `resend_broadcast` list resource.
- `resend_broadcast_send`, `resend_broadcast_cancel` and `resend_broadcast_duplicate` actions.

### Events and automations

- `resend_event` and `resend_automation` resources.
- `resend_event`, `resend_events`, `resend_automation`, `resend_automations` and `resend_automation_runs` data sources; `resend_event` and `resend_automation` list resources.
- `resend_event_send`, `resend_automation_stop` and `resend_automation_duplicate` actions.

### Suppressions

- `resend_suppression` resource, `resend_suppression` and `resend_suppressions` data sources, and list resource.

### Inboxes

- `resend_inbox`, `resend_inbox_label` and `resend_inbox_agent` resources.
- `resend_inbox` and `resend_inboxes` data sources; `resend_inbox` list resource.

### Email

- `resend_email_send`, `resend_email_batch_send`, `resend_email_reschedule` and `resend_email_cancel` actions. A repeated send within 24 hours is delivered once.
- `resend_email` and `resend_received_email` data sources.

### Account

- `resend_usage`, `resend_email_metrics`, `resend_log`, `resend_logs` and `resend_oauth_grants` data sources.
- `resend_oauth_grant_revoke` action.

### Documentation

- Registry pages for every type, guides and runnable scenarios in `examples/scenarios`.
