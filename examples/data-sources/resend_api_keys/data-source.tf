data "resend_api_keys" "all" {}

output "api_key_names" {
  value = data.resend_api_keys.all.api_keys[*].name
}
