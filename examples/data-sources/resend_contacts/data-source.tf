data "resend_segment" "beta_testers" {
  name = "Beta testers"
}

# The contacts in one segment; omit segment_id to list every contact.
data "resend_contacts" "beta_testers" {
  segment_id = data.resend_segment.beta_testers.id
}

output "beta_tester_emails" {
  value = [for c in data.resend_contacts.beta_testers.contacts : c.email if !c.unsubscribed]
}
