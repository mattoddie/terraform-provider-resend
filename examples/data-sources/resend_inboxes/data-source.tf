# Every inbox in the account.
data "resend_inboxes" "all" {}

output "inbox_addresses" {
  value = [for i in data.resend_inboxes.all.inboxes : i.email_address]
}
