# A segment that contacts are added to one by one (see resend_contact_segment)
# or by an import (see the resend_contact_import action).
resource "resend_segment" "beta_testers" {
  name = "Beta testers"
}
