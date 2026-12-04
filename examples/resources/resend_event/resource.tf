# An event your application sends when someone signs up, with the types of
# the payload properties that automations can use.
resource "resend_event" "user_created" {
  name = "user.created"

  schema = {
    plan      = "string"
    seats     = "number"
    trial     = "boolean"
    joined_at = "date"
  }
}

# An event without a schema.
resource "resend_event" "order_shipped" {
  name = "order.shipped"
}
