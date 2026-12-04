data "resend_topics" "all" {}

output "public_topics" {
  value = [for t in data.resend_topics.all.topics : t.name if t.visibility == "public"]
}
