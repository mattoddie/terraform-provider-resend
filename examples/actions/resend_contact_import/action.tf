resource "resend_segment" "newsletter" {
  name = "Newsletter"
}

resource "resend_topic" "product_news" {
  name                 = "Product news"
  default_subscription = "opt_in"
}

# subscribers.csv has the columns "Email address" and "Name".
action "resend_contact_import" "subscribers" {
  config {
    csv_file    = "${path.module}/subscribers.csv"
    column_map  = { email = "Email address", first_name = "Name" }
    on_conflict = "upsert"
    segment_ids = [resend_segment.newsletter.id]
    topics      = [{ id = resend_topic.product_news.id, subscription = "opt_in" }]
  }
}

# Import on demand:
#   terraform apply -invoke=action.resend_contact_import.subscribers
