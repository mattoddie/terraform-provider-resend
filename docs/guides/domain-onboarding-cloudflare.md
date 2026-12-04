---
page_title: "Domain onboarding with Cloudflare DNS"
description: |-
  Create a Resend domain, publish its DNS records in Cloudflare and wait for verification, in a single apply.
---

# Domain onboarding with Cloudflare DNS

Create a Resend domain, publish its DNS records in a Cloudflare zone and wait for verification, in one `terraform apply`, using the scenario in [`examples/scenarios/domain-onboarding-cloudflare`](https://github.com/mattoddie/terraform-provider-resend/tree/main/examples/scenarios/domain-onboarding-cloudflare). Any DNS provider with a Terraform provider works the same way: swap `cloudflare_dns_record` for its record resource.

You need:

- a full-access Resend API key in `RESEND_API_KEY`;
- a Cloudflare API token that can edit DNS in the zone, in `CLOUDFLARE_API_TOKEN`;
- the zone ID; the domain can be the zone itself (`example.com`) or a subdomain (`mail.example.com`);
- Terraform 1.14 or later for the notification email (remove the `lifecycle` and `action` blocks on older versions or if you do not want it), and an address of yours to send it to.

## The configuration

`versions.tf`:

```terraform
terraform {
  # 1.14 for the action that emails once the domain is verified.
  required_version = ">= 1.14"

  required_providers {
    resend = {
      source = "mattoddie/resend"
    }
    cloudflare = {
      source  = "cloudflare/cloudflare"
      version = "~> 5.0"
    }
  }
}
```

`main.tf`:

```terraform
# Credentials come from the environment: RESEND_API_KEY (a full-access key)
# and CLOUDFLARE_API_TOKEN (a token that can edit DNS in the zone).
provider "resend" {}

provider "cloudflare" {}

variable "domain_name" {
  type        = string
  description = "The domain to send from, for example mail.example.com. It must be in the Cloudflare zone."
}

variable "cloudflare_zone_id" {
  type        = string
  description = "The ID of the Cloudflare zone that holds domain_name, for example the zone of example.com."
}

variable "notify_email" {
  type        = string
  description = "Who to email once the domain is verified."
}

resource "resend_domain" "this" {
  name = var.domain_name
}

# One DNS record per entry in records. Its keys (spf_mx, spf_txt, dkim) are
# known at plan time, so this works in the same apply that creates the domain.
resource "cloudflare_dns_record" "resend" {
  for_each = resend_domain.this.records

  zone_id = var.cloudflare_zone_id
  # Cloudflare takes full names. Relative names (send, resend._domainkey) get
  # the domain appended; an empty name is the domain itself.
  name = (
    each.value.name == "" ? var.domain_name :
    each.value.name == var.domain_name || endswith(each.value.name, ".${var.domain_name}") ? each.value.name :
    "${each.value.name}.${var.domain_name}"
  )
  type    = each.value.type
  content = each.value.value
  # Resend suggests "Auto"; 1 is Cloudflare's automatic TTL.
  ttl = 1
  # Only MX records have a priority.
  priority = each.value.type == "MX" ? each.value.priority : null
  # Resend must see these records as they are, not behind Cloudflare's proxy.
  proxied = false
}

# Starts once the records exist, and waits until Resend has verified them.
resource "resend_domain_verification" "this" {
  domain_id = resend_domain.this.id

  timeouts = {
    create = "30m"
  }

  depends_on = [cloudflare_dns_record.resend]

  # Email someone once, when the domain is first verified. after_create runs
  # the action only when this resource is created, not on later applies.
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.resend_email_send.domain_verified]
    }
  }
}

# Sends real email: set notify_email to an address you own.
action "resend_email_send" "domain_verified" {
  config {
    from    = "Terraform <terraform@${var.domain_name}>"
    to      = [var.notify_email]
    subject = "${var.domain_name} is verified"
    text    = "Resend has verified ${var.domain_name}; it can send email now."
  }
}

output "domain_status" {
  value = resend_domain_verification.this.status
}
```

## How it fits together

**`resend_domain`** registers the domain. The keys of its `records` map are known at plan time, before the domain exists, which is what `for_each` needs; see [DNS records](../resources/domain#dns-records) for the keys.

**`cloudflare_dns_record`** creates one record per entry:

| Resend record | `cloudflare_dns_record` | Notes |
|---|---|---|
| `name` | `name` | Cloudflare takes the full name. Relative names (`send`, `resend._domainkey`) get the domain appended, so `send` on `mail.example.com` becomes `send.mail.example.com`; fully qualified names are used as they are; an empty name is the domain itself. |
| `type` | `type` | `MX`, `TXT` or `CNAME`. |
| `value` | `content` | As it is. |
| `ttl` | `ttl` | Resend suggests `Auto`; `1` is Cloudflare's automatic TTL. |
| `priority` | `priority` | `MX` only; `null` otherwise. |

`proxied = false` keeps the records DNS-only, as Resend and receiving mail servers must see them unchanged. For a DNS provider that wants names relative to the zone, use `trimsuffix(<full name>, ".<zone>")`.

**`resend_domain_verification`** depends on the DNS records, so it starts once they exist, and waits until Resend has verified the sending records (up to 30 minutes by default). Set `wait_for = ["sending", "tracking"]` to also wait for the tracking `CNAME`. See [how verification works](../resources/domain_verification#how-verification-works).

**The `action_trigger`** runs `resend_email_send` after the verification is created, so `notify_email` gets one email, from the newly verified domain, and later applies send nothing. See [Sending email with actions](sending-email-with-actions).

## Apply

```shell
export RESEND_API_KEY=re_xxxxxxxx
export CLOUDFLARE_API_TOKEN=xxxxxxxx
terraform init
terraform apply \
  -var domain_name=mail.example.com \
  -var cloudflare_zone_id=023e105f4ecef8ad9ca31a8372d0c353 \
  -var notify_email=ops@example.com
```

If the timeout runs out, the apply fails and lists each unverified record as `key: name type value (status)`. The domain and DNS records stay; check the records in Cloudflare match, and apply again, with a longer `timeouts.create` if DNS is slow. A brand-new domain may need longer: a resolver that looked a record up before it existed can keep reporting it missing for the zone's negative-caching time ([1800 seconds by default on Cloudflare](https://developers.cloudflare.com/dns/manage-dns-records/reference/dns-record-types/#soa)).

## Optional: the tracking CAA record

With a `tracking_subdomain`, Resend may return an advisory `CAA` record that lets Amazon issue the certificate for your tracking links. It goes in `extra_records` as `tracking_caa`, and verification never waits for it. Publish it if your zone's existing `CAA` records would otherwise block that certificate.

`extra_records` keys are only known after apply, so `for_each` over them fails when the domain is created. Use a switch you turn on in a later apply:

```terraform
variable "publish_tracking_caa" {
  type    = bool
  default = false
}

locals {
  tracking_caa = var.publish_tracking_caa ? resend_domain.this.extra_records["tracking_caa"] : null
  # Resend returns one string, such as 0 issue "amazon.com"; Cloudflare takes
  # flags, tag and value separately.
  tracking_caa_parts = var.publish_tracking_caa ? regex("^(\\d+)\\s+(\\S+)\\s+\"?([^\"]*)\"?$", local.tracking_caa.value) : null
}

resource "cloudflare_dns_record" "tracking_caa" {
  count = var.publish_tracking_caa ? 1 : 0

  zone_id = var.cloudflare_zone_id
  # Same name rule as for records.
  name = (
    local.tracking_caa.name == "" ? var.domain_name :
    local.tracking_caa.name == var.domain_name || endswith(local.tracking_caa.name, ".${var.domain_name}") ? local.tracking_caa.name :
    "${local.tracking_caa.name}.${var.domain_name}"
  )
  type = "CAA"
  ttl  = 1
  data = {
    flags = tonumber(local.tracking_caa_parts[0])
    tag   = local.tracking_caa_parts[1]
    value = local.tracking_caa_parts[2]
  }
}
```

## Next steps

- Enable receiving (`capabilities = { receiving = "enabled" }`) or a `tracking_subdomain`: the new records appear in `records`, and `for_each` publishes them in the same apply.
- [`resend_domain_forge`](../resources/domain_forge) moves the domain onto Resend Forge; publish the records it returns and verify again.
