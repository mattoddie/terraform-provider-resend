# Terraform provider for Resend

![A Terraform resource for a Resend domain flowing through terraform apply into a sent email](.github/assets/banner.svg)

[![Tests](https://github.com/mattoddie/terraform-provider-resend/actions/workflows/test.yml/badge.svg)](https://github.com/mattoddie/terraform-provider-resend/actions/workflows/test.yml)
[![Terraform Registry](https://img.shields.io/badge/registry-mattoddie%2Fresend-844fba)](https://registry.terraform.io/providers/mattoddie/resend/latest)
[![Licence: MPL-2.0](https://img.shields.io/badge/licence-MPL--2.0-blue)](LICENSE)

A Terraform provider that manages a [Resend](https://resend.com) account as code: domains and their DNS records, API keys, webhooks, templates, contacts, broadcasts, automations, inboxes and more. One-off operations such as sending email are Terraform actions, so `terraform apply` never sends mail unless you invoke one. It is a community provider, not affiliated with or endorsed by Resend.

It covers the whole Resend API, with import by ID, natural key and resource identity, `terraform query` list resources, actions, an ephemeral API key, and request pacing with 429 retries. Acceptance tests run in CI against a fake of the Resend API on several Terraform and OpenTofu versions.

## What it manages

Every type has a page in the [Registry documentation](https://registry.terraform.io/providers/mattoddie/resend/latest/docs). Most areas also have data sources and a list resource.

| Area | Resources | Actions |
|---|---|---|
| Domains | `resend_domain`, `resend_domain_verification`, `resend_domain_forge` | verify, claim |
| API keys | `resend_api_key` (also ephemeral) | |
| Webhooks | `resend_webhook` (also ephemeral) | event replay |
| Templates | `resend_template` | publish, duplicate |
| Topics | `resend_topic` | |
| Contacts | `resend_contact`, `resend_contact_property`, `resend_segment`, `resend_contact_segment`, `resend_contact_topic_subscription` | import |
| Broadcasts | `resend_broadcast` (drafts) | send, cancel, duplicate |
| Events and automations | `resend_event`, `resend_automation` | send event, stop, duplicate, cancel run |
| Suppressions | `resend_suppression` | batch add, batch remove |
| Inboxes | `resend_inbox`, `resend_inbox_label`, `resend_inbox_agent` | |
| Email | | send, batch send, reschedule, cancel |
| Account | data sources for usage, metrics, logs and OAuth grants | revoke OAuth grant |

Audiences are not modelled: Resend has replaced them with segments. `resend_contact` is for small, curated sets such as your team; load mailing lists with the contact import action.

## Quick start

Create a full-access API key in the [Resend dashboard](https://resend.com/api-keys) and export it as `RESEND_API_KEY`.

```terraform
terraform {
  required_providers {
    resend = {
      source = "mattoddie/resend"
    }
  }
}

provider "resend" {}

resource "resend_domain" "this" {
  name = "mail.example.com"
}

output "dns_records" {
  value = resend_domain.this.records
}
```

Publish the records with your DNS provider. The [domain onboarding guide](https://registry.terraform.io/providers/mattoddie/resend/latest/docs/guides/domain-onboarding-cloudflare) does it with Cloudflare and waits for verification in the same apply. Other [guides](https://registry.terraform.io/providers/mattoddie/resend/latest/docs) cover webhooks, sending email, adopting an existing account, rate limits and secrets in state; runnable configurations are in [`examples/scenarios`](examples/scenarios).

## Requirements

CI tests Terraform 1.10, 1.14 and latest. Resources and data sources need only plugin protocol 6 (Terraform 1.0+) but are untested below 1.10. Newer features need:

| Feature | Minimum Terraform |
|---|---|
| Ephemeral resources (ephemeral `resend_api_key`, ephemeral `api_key`) | 1.10 |
| Write-only attributes in other providers, fed from this one | 1.11 |
| Import by resource identity | 1.12 |
| Actions and list resources (`terraform query`) | 1.14 |

OpenTofu (latest release, tested in CI) supports everything except actions and list resources, which it lacks.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md) for building, testing (against the fake or the real API) and proposing changes. Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md); report vulnerabilities as described in [SECURITY.md](SECURITY.md).

## Versioning

Releases follow [semantic versioning](https://semver.org); until 1.0 they are `0.x` and attributes may still change. Breaking changes are listed in [CHANGELOG.md](CHANGELOG.md) with upgrade steps, and the provider upgrades state itself or the changelog shows how to move resources, so an upgrade does not recreate objects in Resend.

## Licence

[Mozilla Public License 2.0](LICENSE).
