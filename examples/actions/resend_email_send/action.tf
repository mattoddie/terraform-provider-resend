# Email the team once, when the domain is first verified (after_create, not
# every apply).
resource "resend_domain_verification" "mail" {
  domain_id = resend_domain.mail.id

  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.resend_email_send.domain_verified]
    }
  }
}

action "resend_email_send" "domain_verified" {
  config {
    from    = "Terraform <terraform@mail.example.com>"
    to      = ["ops@example.com"]
    subject = "mail.example.com is verified"
    text    = "Resend has verified mail.example.com; it can send email now."
    tags    = [{ name = "source", value = "terraform" }]
  }
}

# A templated email with an attachment, sent only when invoked by hand:
#   terraform apply -invoke=action.resend_email_send.report
action "resend_email_send" "report" {
  config {
    from = "Reports <reports@mail.example.com>"
    to   = ["finance@example.com"]
    template = {
      id        = "monthly-report"
      variables = { month = "November", total = 1234.5 }
    }
    attachments = [{
      filename = "report.pdf"
      # sensitive() hides the content in plan output; a plan saved with -out
      # still contains it.
      content = sensitive(filebase64("${path.module}/report.pdf"))
    }]
  }
}
