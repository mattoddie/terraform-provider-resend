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
