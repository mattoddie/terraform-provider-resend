resource "resend_template" "newsletter" {
  name    = "Newsletter"
  html    = "<p>Hello</p>"
  publish = false
}

action "resend_template_publish" "newsletter" {
  config {
    template_id = resend_template.newsletter.id
  }
}

# Publish on demand:
#   terraform apply -invoke=action.resend_template_publish.newsletter
