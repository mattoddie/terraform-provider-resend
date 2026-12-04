# A key for this run only, deleted at the end. The token never reaches state
# or plan files.
ephemeral "resend_api_key" "smoke_test" {
  name       = "terraform-smoke-test"
  permission = "sending_access"
  domain_id  = resend_domain.example.id
}

# Hand the token to something else that accepts ephemeral values, such as
# another provider's configuration.
provider "example" {
  resend_api_key = ephemeral.resend_api_key.smoke_test.token
}
