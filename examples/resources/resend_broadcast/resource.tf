resource "resend_segment" "subscribers" {
  name = "Newsletter subscribers"
}

# A draft broadcast. Applying this creates the draft only; it is sent with the
# resend_broadcast_send action (see its example), never by Terraform itself.
resource "resend_broadcast" "december" {
  segment_id   = resend_segment.subscribers.id
  from         = "Acme <news@example.com>"
  name         = "December newsletter"
  subject      = "What's new at Acme"
  preview_text = "Three things we shipped this month"
  reply_to     = ["support@example.com"]

  html = <<-HTML
    <h1>What's new</h1>
    <p>Hello {{{FIRST_NAME|there}}}, here is the December update.</p>
    <p><a href="{{{RESEND_UNSUBSCRIBE_URL}}}">Unsubscribe</a></p>
  HTML
  text = "What's new. Hello {{{FIRST_NAME|there}}}, here is the December update."
}
