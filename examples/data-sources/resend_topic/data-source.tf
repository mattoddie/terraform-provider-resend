# Look a topic up by ID...
data "resend_topic" "by_id" {
  id = "4dd369bc-aa82-4ff3-97de-514ae3000ee0"
}

# ...or by name, which must match exactly one topic.
data "resend_topic" "product_news" {
  name = "Product news"
}

output "product_news_default" {
  value = data.resend_topic.product_news.default_subscription
}
