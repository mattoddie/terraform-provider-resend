resource "resend_segment" "beta_testers" {
  name = "Beta testers"
}

resource "resend_contact" "qa" {
  email = "qa@example.com"
}

resource "resend_contact_segment" "qa_beta" {
  contact_id = resend_contact.qa.id
  segment_id = resend_segment.beta_testers.id
}
