# Security policy

## Reporting a vulnerability

Report privately through [GitHub's advisory form](https://github.com/mattoddie/terraform-provider-resend/security/advisories/new) (Security tab, **Report a vulnerability**), not in a public issue or pull request.

Include what you found, the provider and Terraform versions, and steps or configuration that show it. Leave out real API keys, signing secrets and state files; if one was exposed, revoke or rotate it in Resend first.

The provider has one maintainer, so there is no fixed response time, but reports are a priority. Confirmed problems are fixed in the private advisory, released, and the advisory published crediting you unless you prefer otherwise.

## Supported versions

Security fixes go into a new release of the current major version. Upgrading to it needs no configuration changes, because of the compatibility promise in the README.

## Scope

In scope: the provider's own code, such as a secret written to logs, to state where the docs say it is not stored, or anywhere other than Resend.

Out of scope (documented behaviour): sensitive values such as `resend_api_key.token` and `resend_webhook.signing_secret` are stored in state in plain text, and action arguments are saved in plan files; see the [secrets and state guide](https://registry.terraform.io/providers/mattoddie/resend/latest/docs/guides/secrets-and-state). Report vulnerabilities in Resend to Resend, and in Terraform or its plugin libraries to HashiCorp.
