---
page_title: "resend_domain_verification Resource - resend"
subcategory: "Domains"
description: |-
  Asks Resend to verify a domain's DNS records and waits until it has: it reads the domain every 10 seconds until status is verified and every record wait_for covers is verified, or until the create timeout. Resend may check records only when asked, so it requests verification again every minute; a failed status before the timeout does not stop it. On timeout the apply fails, listing the unverified records, and nothing is saved to state: fix the DNS records and apply again. Destroying it only removes it from state; the domain stays verified.
---

# resend_domain_verification (Resource)

Asks Resend to verify a domain's DNS records and waits until it has: it reads the domain every 10 seconds until `status` is `verified` and every record `wait_for` covers is verified, or until the `create` timeout. Resend may check records only when asked, so it requests verification again every minute; a `failed` status before the timeout does not stop it. On timeout the apply fails, listing the unverified records, and nothing is saved to state: fix the DNS records and apply again. Destroying it only removes it from state; the domain stays verified.

## Example Usage

```terraform
resource "resend_domain" "example" {
  name               = "mail.example.com"
  tracking_subdomain = "links"
}

# Publish resend_domain.example.records with your DNS provider, and add the DNS
# record resources to depends_on, so verification starts once they exist.
resource "resend_domain_verification" "example" {
  domain_id = resend_domain.example.id
  wait_for  = ["sending", "tracking"]

  timeouts = {
    create = "45m"
  }
}
```

## How verification works

Creating the resource asks Resend to verify the domain, reads it every 10 seconds, and asks again every minute. It succeeds when the domain's `status` and every record of the capabilities in `wait_for` are `verified` (with `scope`, see [Verifying Forge records](#verifying-forge-records)). `wait_for` defaults to `["sending"]`; add `tracking` for the tracking `CNAME` or `receiving` for the receiving `MX`. It never waits for the advisory `tracking_caa` record in `resend_domain`'s `extra_records`.

- It first checks the domain has records for everything in `wait_for` (`receiving` needs receiving enabled, `tracking` a `tracking_subdomain`), and fails without requesting verification if not.
- Resend may check records only when asked, so the repeated requests find a record published late. A `failed` status along the way does not end the wait: an early check can fail and a later one succeed.
- A resolver that looked a record up before it existed can report it missing for the zone's negative-caching time (the SOA minimum TTL; [1800 seconds by default on Cloudflare](https://developers.cloudflare.com/dns/manage-dns-records/reference/dns-record-types/#soa)).
- Ctrl-C while it waits reports the verification as cancelled and, like a timeout, saves nothing.

Add your DNS record resources to `depends_on` so verification starts once they exist. The [domain onboarding guide](../guides/domain-onboarding-cloudflare) shows the whole flow.

## Verifying Forge records

[Enabling Forge](https://resend.com/docs/api-reference/domains/enable-forge) with `resend_domain_forge` adds the Forge return-path `CNAME` (`spf_cname`) and, on a receiving domain, gives `receiving_mx` a new value. Both start `pending`, and a verified domain's `status` becomes `partially_verified`. Verify them with `scope = ["forge"]`, as [Resend recommends](https://resend.com/docs/api-reference/domains/verify-domain): each request then checks only the Forge records, and every other record keeps its status, so sending is never interrupted. The wait ends when every Forge record `wait_for` covers is `verified` (the `CNAME` for `sending`, the `MX` for `receiving`), whatever the domain's `status`: Resend does not say whether the domain returns to `verified` afterwards, so `status` may be saved as `partially_verified`. For a receive-only domain, set `wait_for = ["receiving"]`.

Because the other records are not checked, the domain should already be verified. Creating the resource fails before requesting verification if `wait_for` covers no Forge record (for example `wait_for = ["tracking"]`), or if a record `wait_for` covers is neither verified nor pending, listing those records; remove `scope` to verify every record instead.

```terraform
resource "resend_domain" "example" {
  name = "mail.example.com"
}

resource "resend_domain_verification" "example" {
  domain_id = resend_domain.example.id
}

# Enable Forge once the domain is verified.
resource "resend_domain_forge" "example" {
  domain_id          = resend_domain_verification.example.domain_id
  custom_return_path = "forge"
}

# Publish the Forge return-path record, then verify only the Forge records:
# sending carries on over the current records meanwhile.
output "forge_record" {
  value = resend_domain_forge.example.records["spf_cname"]
}

resource "resend_domain_verification" "forge" {
  domain_id = resend_domain_forge.example.domain_id
  scope     = ["forge"]
}
```

## Failures and retries

Verification fails when the `create` timeout (30 minutes by default) runs out, or on an API error from the first verify request or from reading the domain. An error on a later verify request only logs a warning. On a timeout, the error lists each unverified record as `key: name type value (status)`:

```text
Domain status: pending. These records are not verified:

  spf_mx: send MX feedback-smtp.us-east-1.amazonses.com (pending)
```

A failed verification saves nothing to state. Fix the records, or set a longer `timeouts.create`, and apply again; verification starts over.

Once created, the resource does not verify again; `status` is the domain's status at the last refresh. To verify again, replace it (`terraform apply -replace=resend_domain_verification.example`) or use the `resend_domain_verify` action, which asks Resend to check without waiting. Destroying it only removes it from state.

<!-- schema generated by tfplugindocs -->
## Schema

### Required

- `domain_id` (String) The ID of the domain to verify, usually `resend_domain.<name>.id`. Changing it forces a new verification.

### Optional

- `scope` (Set of String) Limits the check to some of the domain's records. The only value is `forge`: Resend then checks only the Forge records (the Forge return-path `CNAME`, `spf_cname`, and a receiving domain's `receiving_mx`), and the other records keep their status, so sending is never interrupted. Resend recommends it whenever you verify a Forge record. Forge must be enabled on the domain (with `resend_domain_forge`), or Resend answers `forge_not_enabled`. When omitted, every record is checked. With `forge`, the wait ends once every Forge record `wait_for` covers is `verified`, whatever the domain's `status` (enabling Forge makes a verified domain `partially_verified`); the other records `wait_for` covers must already be verified (or pending), since the check leaves them as they are. Changing it forces a new verification.
- `timeouts` (Attributes) How long to wait for verification. (see [below for nested schema](#nestedatt--timeouts))
- `wait_for` (Set of String) Which records must be verified, besides the domain itself: `sending` (the `spf_*` and `dkim*` records, including any Forge return-path record), `receiving` (`receiving_mx`) and `tracking` (the `tracking` CNAME). The advisory `tracking_caa` record is never waited for. Each value needs records on the domain, checked before verification is requested: `receiving` needs receiving enabled and `tracking` a `tracking_subdomain`. At least one value; the default is `["sending"]`. Changing it forces a new verification.

### Read-Only

- `id` (String) The ID of the domain; the same as `domain_id`.
- `status` (String) The domain's verification status as of the last refresh: `verified` once created (with `scope = ["forge"]`, possibly `partially_verified`), later possibly `not_started`, `pending`, `partially_verified`, `partially_failed` or `failed` if Resend's view of the records changes. A change does not verify again; use `terraform apply -replace` for that.
- `verified_at` (String) When the provider saw the verification complete, in RFC 3339 format (UTC).

<a id="nestedatt--timeouts"></a>
### Nested Schema for `timeouts`

Optional:

- `create` (String) How long to wait for Resend to verify the domain, as a [duration](https://pkg.go.dev/time#ParseDuration) such as `30m` or `1h`. The default is `30m`. Changing it is an in-place change that does not verify again.

This resource cannot be imported: create it to verify the domain.
