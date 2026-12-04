# Look a broadcast up by ID...
data "resend_broadcast" "by_id" {
  id = "49a3999c-0ce1-4ea6-ab68-afcd6dc2e794"
}

# ...or by name, which must match exactly one broadcast.
data "resend_broadcast" "december" {
  name = "December newsletter"
}

output "december_status" {
  value = data.resend_broadcast.december.status
}
