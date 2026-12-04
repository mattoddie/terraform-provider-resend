# Releasing

## One-off setup

- [ ] Repository security settings: enable private vulnerability reporting (`SECURITY.md` and the issue forms link to it), secret scanning with push protection (`CONTRIBUTING.md` says they are on), and Dependabot alerts and security updates.
- [ ] Create the GPG key that signs releases. Add its public key to the Terraform Registry (namespace `mattoddie`), and the private key and passphrase to the repository secrets `GPG_PRIVATE_KEY` and `PASSPHRASE`.
- [ ] For real-API runs, add the repository secrets `RESEND_API_KEY` (a full-access key for a test team) and `RESEND_TEST_DOMAIN` (a subdomain you control).
- [ ] Publish the provider on the Terraform Registry and the OpenTofu Registry.
- [ ] Work through the [real-API checks](#real-api-checks-before-the-first-release) below.

## Cutting a release

1. `make build test lint docs`, `git diff --exit-code docs/`, `make testacc` and `make validate-examples` pass.
2. If the release changes how an area talks to the API, run the **Acceptance (real API)** workflow (`acceptance-real.yml`, manual) and repeat that area's checks below.
3. In `CHANGELOG.md`, rename `## Unreleased` to `## X.Y.Z (YYYY-MM-DD)` and merge that to `main`.
4. Tag and push: `git tag vX.Y.Z && git push origin vX.Y.Z`.
5. `release.yml` runs GoReleaser on the tag: it builds the binaries, zips them with `SHA256SUMS` and the Registry manifest, signs the checksums with the GPG key, publishes the GitHub release and attests build provenance. GoReleaser writes no changelog, so paste the version's `CHANGELOG.md` section into the release notes.
6. The Registry picks up the new release from GitHub; check it appears.

## Real-API checks before the first release

CI uses the fake API, which encodes what the Resend docs and SDK say. Before the first release, confirm each item against a real Resend team. With `RESEND_API_KEY` and `RESEND_TEST_DOMAIN` set, run named tests with `TF_ACC=1 go test ./internal/services/<area>/ -run '<tests>' -count=1`; check unnamed items by hand with the provider or `curl`. If the API differs, fix the provider and the fake together.

**Domains** (`domain`)

- [ ] `TestAccDomain_basic`, `TestAccDomain_update`, `TestAccDomain_forEachRecordsSameApply`: a new domain returns exactly the planned `records` keys (`spf_mx`, `spf_txt`, `dkim`, plus `receiving_mx` with receiving, `tracking` with a tracking subdomain), nothing unplanned in `extra_records`.
- [ ] Record names for a subdomain domain (relative to the domain, to the registered domain, or fully qualified): the Cloudflare guide's name expression produces the right host each time.
- [ ] `TestAccDomainVerification_basic` (records published): does the domain reach `verified` while the receiving `MX` is pending; does `wait_for = ["sending"]` succeed then.
- [ ] Does Resend re-check a pending or failed domain's DNS by itself, or only on `POST /domains/{id}/verify`? (If by itself, the minutely verify calls could be dropped.)
- [ ] Does `GET /domains/{id}` or `GET /domains` ever omit `open_tracking` or `click_tracking`? (If never, the `*_trackingOmitted` fallback never runs.)
- [ ] `TestAccDomainClaimAction_basic`, plus a manual claim of a domain verified in another team: the claim lifecycle and its statuses.
- [ ] GET straight after create returns the records (the fallback to the create response is untested).

**API keys** (`apikey`)

- [ ] `TestAccAPIKey_basic`, `TestAccAPIKey_update`, `TestAccAPIKey_import`, `TestAccAPIKeyEphemeral_basic`.

**Webhooks** (`webhook`)

- [ ] `TestAccWebhook_basic`, `TestAccWebhook_update`, `TestAccWebhook_disable`, `TestAccWebhook_rotateSecret`: the secret is returned only on create and rotation.
- [ ] Replay a real failed event with `resend_webhook_event_replay`.

**Templates** (`template`)

- [ ] `TestAccTemplate_basic`, `TestAccTemplate_update`, `TestAccTemplate_variableFallbackTypes`.
- [ ] `TestAccTemplate_clearing`: `PATCH` with `null` clears `alias`, `from`, `subject`, `reply_to` and `variables`.
- [ ] `has_unpublished_versions` is `false` right after publishing and `true` after a dashboard edit.
- [ ] Variable order and `fallback_value` JSON (numbers, booleans, objects, lists) round-trip unchanged.

**Topics and contact properties** (`topic`, `contactproperty`)

- [ ] `TestAccTopic_basic`, `TestAccTopic_update`: `PATCH /topics/{id}` with `description: null` clears it.
- [ ] Topic GET and list items return `visibility` (list items also `description`).
- [ ] `TestAccContactProperty_minimal`: create with `fallback_value: null` is accepted.
- [ ] Property list items carry `fallback_value`; property keys are unique in a team.

**Contacts and segments** (`contact`, `segment`)

- [ ] `TestAccSegment_basic`, `TestAccSegment_update`; segment filter syntax (undocumented; filter tests skip on the real API); does `PATCH` ignore `filter`.
- [ ] Audience IDs work as segment IDs (`GET /segments/{audience id}`), as the migrating-from-audiences guide says.
- [ ] `TestAccContact_basic`, `TestAccContact_update`, `TestAccContact_properties`: does GET return fallbacks for unset properties; `PATCH` with `null` clears names and properties; changing the email by ID works.
- [ ] `TestAccContact_refusesExisting` (fake only): `GET /contacts/{email}` (lower-cased) finds an existing contact, and a duplicate `POST /contacts` returns 409.
- [ ] `TestAccContactTopicSubscription_basic`, `TestAccContactTopicSubscription_destroyRestoresDefault`: body shape of `PATCH /contacts/{id}/topics` (bare array or `{topics: [...]}`); does `GET /contacts/{id}/topics` list every topic or only subscribed ones.
- [ ] `TestAccContactImportAction_basic`: the import status values.

**Broadcasts** (`broadcast`)

- [ ] `TestAccBroadcast_basic`, `TestAccBroadcast_update`, `TestAccBroadcast_content`.
- [ ] Does Resend generate `text` from `html` (the provider treats unset `text` as generated)?
- [ ] By hand, to a segment you own: `resend_broadcast_send` scheduled and immediate; a scheduled broadcast's status name; `resend_broadcast_cancel` returns it to `draft`; a sent broadcast's GET returns `html` unchanged; `POST /broadcasts/{id}/send` is not retried after a lost response.

**Events and automations** (`event`, `automation`)

- [ ] `TestAccEvent_basic`, `TestAccEvent_update`; creating an event with an existing name returns 409.
- [ ] `TestAccAutomation_basic`, `TestAccAutomation_update`, `TestAccAutomation_stopAction`: `/stop` leaves the automation `disabled`.
- [ ] Does GET add defaults to step `config`; `config` shapes of `condition`, `contact_update`, `contact_delete`, `add_to_segment`; naming of a duplicated automation.

**Suppressions** (`suppression`)

- [ ] `TestAccSuppression_basic`, `TestAccSuppression_replace`, `TestAccSuppression_import`.

**Inboxes** (`inbox`)

- [ ] `TestAccInbox_basic`, `TestAccInbox_update`, `TestAccInbox_forwarding`, `TestAccInboxLabel_basic`, `TestAccInboxAgent_basic`.
- [ ] A second `POST /inboxes` for the same address; does an inbox need receiving enabled on its domain; forwarding behaviour.

**Email and account** (`email`, `account`)

- [ ] By hand, to addresses you own: `resend_email_send` (with a template and an attachment), `resend_email_batch_send`; schedule, reschedule and cancel one; the same send twice within 24 hours is delivered once.
- [ ] `resend_email` reads back the mapped fields, including an email without attachments; `resend_received_email` headers have the expected shape.
- [ ] Which fields `POST /emails/batch` accepts.
- [ ] `TestAccEmailMetricsDataSource_basic`, `TestAccUsageDataSource_basic`: metrics response shape; which usage fields can be null.
