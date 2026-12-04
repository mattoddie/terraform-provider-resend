# Suppress every address in a file, one per line, 100 per request:
#   terraform apply -invoke=action.resend_suppression_batch_add.unsubscribed
action "resend_suppression_batch_add" "unsubscribed" {
  config {
    emails = compact(split("\n", file("${path.module}/unsubscribed.txt")))
  }
}
