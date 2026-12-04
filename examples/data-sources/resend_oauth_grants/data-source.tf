data "resend_oauth_grants" "all" {}

output "active_applications" {
  value = [for g in data.resend_oauth_grants.all.grants : g.client.name if g.revoked_at == null]
}
