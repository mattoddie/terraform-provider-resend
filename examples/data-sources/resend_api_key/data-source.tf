data "resend_api_key" "by_id" {
  id = "4dd369bc-aa82-4ff3-97de-514ae3000ee0"
}

# Names are not unique: this fails if more than one key has the name.
data "resend_api_key" "by_name" {
  name = "my-app"
}

output "my_app_last_used_at" {
  value = data.resend_api_key.by_name.last_used_at
}
