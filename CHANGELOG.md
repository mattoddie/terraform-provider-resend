# Changelog

All notable changes to this provider are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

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
