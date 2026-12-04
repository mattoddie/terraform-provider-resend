# terraform query -generate-config-out=subscriptions.tf writes import and resource blocks.
# One contact's topic subscriptions, given by ID or email address.
list "resend_contact_topic_subscription" "qa" {
  provider         = resend
  include_resource = true

  config {
    contact_id = "qa@example.com"
  }
}
