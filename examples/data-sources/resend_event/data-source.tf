# Look an event up by name...
data "resend_event" "user_created" {
  name = "user.created"
}

# ...or by ID.
data "resend_event" "by_id" {
  id = "7ac5d36c-2a3c-4b8e-9f73-56c4f0d1e2a8"
}

output "user_created_schema" {
  value = data.resend_event.user_created.schema
}
