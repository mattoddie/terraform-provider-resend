data "resend_oauth_grants" "all" {}

locals {
  # Active grants of an application that should no longer have access.
  old_app_grants = [
    for g in data.resend_oauth_grants.all.grants : g.id
    if g.client.name == "Old Integration" && g.revoked_at == null
  ]
}

# Revoke it, by hand:
#   terraform apply -invoke=action.resend_oauth_grant_revoke.old_app
action "resend_oauth_grant_revoke" "old_app" {
  config {
    # one() fails with a clear error unless exactly one active grant
    # matches, rather than revoking the wrong one or indexing an empty list.
    grant_id = one(local.old_app_grants)
  }
}
