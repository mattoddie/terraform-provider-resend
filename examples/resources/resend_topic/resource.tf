# Contacts start subscribed and can opt out. Only you see the topic.
resource "resend_topic" "product_news" {
  name                 = "Product news"
  description          = "Releases and announcements"
  default_subscription = "opt_in"
}

# A public topic, which contacts see and manage on the unsubscribe page, and
# which they have to opt in to.
resource "resend_topic" "beta_program" {
  name                 = "Beta program"
  default_subscription = "opt_out"
  visibility           = "public"
}
