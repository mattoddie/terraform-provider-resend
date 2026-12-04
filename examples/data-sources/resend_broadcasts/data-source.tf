data "resend_broadcasts" "all" {}

# The IDs of the broadcasts that were sent:
output "sent_broadcasts" {
  value = [for b in data.resend_broadcasts.all.broadcasts : b.id if b.status == "sent"]
}
