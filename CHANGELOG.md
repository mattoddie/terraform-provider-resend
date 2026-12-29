# Changelog

All notable changes to this provider are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## 1.0.2 (2026-12-29)

### Dependencies

- Updated `resend-go` to 4.20.1, and the libraries the provider uses to talk to Terraform, including gRPC 1.86.0 and `go-plugin` 1.8.0. The provider works as before.

## 1.0.1 (2026-12-28)

### Dependencies

- Updated `resend-go` to 4.20.0. The provider works as before: it doesn't use the new SDK features (security checks, new automation step types and domain subdomain settings) yet.

## 1.0.0 (2026-12-21)

The first stable release. From 1.0 the provider follows semantic versioning strictly. Breaking changes, such as a removed or renamed attribute, a changed type, or a validator that rejects configuration that used to be accepted, come only in a new major version, with upgrade steps here.

### Breaking changes

- `resend_contact_segment` and `resend_contact_topic_subscription`: `contact_id` must be the contact's ID, such as `resend_contact.example.id`, not its email address. An email address worked on create, but importing the resource resolved it to the ID, which then differed from the configuration and planned a replacement. Replace the email with the contact's ID. Changing `contact_id` forces a replacement, so to keep the existing association instead, run `terraform state rm`, then `terraform import` it with `<contact_id>/<segment_id>` (or `<contact_id>/<topic_id>`).
- `resend_broadcast`: destroying a broadcast that is scheduled or queued now fails, and the broadcast stays in state. Before, it was removed from state with a warning while it would still be sent. Cancel it with `resend_broadcast_cancel` first, which returns it to a draft, then destroy it. Or use `terraform state rm` to let it go out without Terraform managing it. Destroying a broadcast that has already been sent, or that has a status the provider does not know, still only removes it from state, with a warning.
- `resend_broadcast` and `resend_template`: `reply_to` rejects `null` elements at `terraform validate`. Before, they failed at apply with a conversion error.
- `resend_email_batch_send`: `emails[].scheduled_at` is removed. Resend's batch endpoint does not document scheduling, so it is left out of 1.0 and may come back once supported. To schedule an email, use `resend_email_send` with `scheduled_at`.
- The `resend_usage` data source is removed. It read `GET /usage`, which Resend has announced but not documented in its API reference, so its response could change without notice. It may come back once the endpoint is documented. Remove `data "resend_usage"` blocks and any references to them.
- These filters are now sets, because their order never mattered:
  - `resend_email_metrics`: `metrics`, `dimensions`, `domain_id`, `email_id` and `broadcast_id`;
  - `resend_automation_runs.status` and `resend_webhook_events.status`;
  - `resend_contact_import.segment_ids`.

  Lists written in configuration still work. Indexing one (`data.resend_email_metrics.x.metrics[0]`) no longer does; use `tolist()` or a `for` expression.

### Provider

- The provider no longer follows HTTP redirects. The Resend API never redirects. Go's default policy would have resent the API key to the same host over plain `http`, or to another port or a subdomain.
- A `base_url` that uses `http` for a host other than this machine now gives a warning, because the API key would be sent unencrypted.

### API keys

- If an interrupted run stops the ephemeral `resend_api_key` from handing over the key it created, that key is still deleted. Before, the cancelled run could leave a full-access key active.

### Contacts

- `resend_contact_import`: a `csv_file` that is larger than 50 MB, or that is not a regular file, fails before it is read. Before, it was read into memory and Resend rejected the upload.

### Events and automations

- `resend_automation`: a status other than `enabled` or `disabled` now gives a warning and reads as `enabled = false`, as `resend_webhook` already did. Before, it silently read as `false`.

### Suppressions

- `resend_suppression` also looks up an existing suppression by the lower-cased address, so `Foo@Example.com` finds an existing `foo@example.com` and asks you to import it instead of taking it over.

### Dependencies

- Built with Go 1.27.5 and `golang.org/x/net` 0.64.0, which fix standard library and HTTP/2 vulnerabilities (GO-2026-7037, GO-2026-7038, GO-2026-7049, GO-2026-7051 and GO-2026-7052).
- Updated `resend-go` to 4.16.0. It now escapes contact IDs and emails in request paths itself, so the provider no longer escapes them first. Without that change, contacts whose email contains `%`, `?`, `#` or `/` were escaped twice and not found.

## 0.3.0 (2026-12-04)

### Domains

- `resend_domain_verify` and `resend_domain_verification` take an optional `scope`. `scope = ["forge"]` checks only the Forge records, as Resend recommends when verifying a Forge record. With it, `resend_domain_verification` waits for the Forge records `wait_for` covers, not for the domain's `status`, which enabling Forge makes `partially_verified`.
- New `resend_domain_claim` data source reads a domain claim's status and ownership record, to follow a claim started with the `resend_domain_claim` action.
- `resend_domain`: removing the `capabilities` block no longer plans an update on every run. It now keeps the current capabilities, as removing `open_tracking` or `tracking_subdomain` does.

### Webhooks

- New `resend_webhook_events` data source lists a webhook's recent events and their delivery status, to find the `event_id` for `resend_webhook_event_replay`.
- New `resend_webhook_event` data source reads one event with its delivery attempts. `payload` (the event re-encoded as JSON, not the exact body delivered) and `response` are sensitive.
- New ephemeral `resend_webhook` resource reads a webhook's `signing_secret` without storing it in state or plan files.

### Contacts

- New list resources `resend_contact_segment` and `resend_contact_topic_subscription` list one contact's memberships or subscriptions for `terraform query`.
- New `resend_contact_imports` data source lists the newest contact imports, optionally by `status`: 100 by default, up to 1,000 with `limit`.

### Events and automations

- `resend_event_send` takes an optional `idempotency_key` to send an event at most once: a repeat with the same key within 24 hours starts no new runs and is reported with a warning. Without a key every invocation still sends the event, and the provider now retries a send after server or network errors without sending it twice.
- New `resend_automation_run_cancel` action cancels one automation run.

### Suppressions

- New `resend_suppression_batch_add` and `resend_suppression_batch_remove` actions suppress or unsuppress any number of addresses, 100 per request.

### Inboxes

- New list resources `resend_inbox_label` and `resend_inbox_agent` for `terraform query`.

### Email

- `resend_received_email` has `authentication`: the SPF, DKIM and DMARC results.

## 0.2.0 (2026-12-04)

### Provider

- Requests are spaced evenly at `requests_per_second`, so the start of a run, or the first second after an idle spell, no longer sends up to twice the limit and draws 429s.
- A server that accepts a connection but never responds no longer hangs `terraform apply`: the attempt fails after 60 seconds without a response (retried only when safe), and TLS handshakes time out after 10 seconds.
- Errors a retry cannot fix (an unknown host, such as a typo in `base_url`, or a failed TLS certificate check) are reported at once instead of after about 15 seconds of retries.
- New `RESEND_MAX_RETRIES` environment variable, used when `max_retries` is unset. `max_retries` is now at most 100.
- Listing stops with an error instead of looping if the API returns the same page again.

### Domains

- Leaving `tracking_subdomain` out of a `resend_domain`'s configuration keeps the current value, instead of trying to clear it, which Resend does not allow. An imported domain with a tracking subdomain no longer plans a change. To drop it, recreate the domain.
- The `resend_domain` and `resend_template` list resources stop reading pages once `limit` is reached.

### API keys

- The ephemeral `resend_api_key` escapes the key ID when deleting the key.

### Webhooks

- `resend_webhook.signing_secret` is read from Resend on every refresh, so it is set after an import and a secret rotated outside Terraform is picked up.

### Contacts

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
