# A key that can use every endpoint. The token is stored in state (sensitive).
resource "resend_api_key" "admin" {
  name = "terraform-admin"
}

# A key that can only send email, and only from one domain.
data "resend_domain" "example" {
  name = "mail.example.com"
}

resource "resend_api_key" "app" {
  name       = "my-app"
  permission = "sending_access"
  domain_id  = data.resend_domain.example.id
}

output "app_api_key" {
  value     = resend_api_key.app.token
  sensitive = true
}
