resource "resend_domain" "example" {
  name = "mail.example.com"
}

action "resend_domain_verify" "example" {
  config {
    domain_id = resend_domain.example.id
  }
}

# Ask Resend to check the records again whenever the DNS records change.
resource "terraform_data" "dns" {
  input = resend_domain.example.records

  lifecycle {
    action_trigger {
      events  = [after_create, after_update]
      actions = [action.resend_domain_verify.example]
    }
  }
}

# Or invoke it on demand:
#   terraform apply -invoke=action.resend_domain_verify.example

# After enabling Forge, check only the Forge records:
#   terraform apply -invoke=action.resend_domain_verify.forge
action "resend_domain_verify" "forge" {
  config {
    domain_id = resend_domain.example.id
    scope     = ["forge"]
  }
}
