resource "resend_topic" "product_news" {
  name                 = "Product news"
  default_subscription = "opt_in"
}

resource "resend_contact" "qa" {
  email = "qa@example.com"
}

# The QA address does not get product news. Destroying this resource sets the
# subscription back to the topic's default, opt_in.
resource "resend_contact_topic_subscription" "qa_product_news" {
  contact_id   = resend_contact.qa.id
  topic_id     = resend_topic.product_news.id
  subscription = "opt_out"
}
