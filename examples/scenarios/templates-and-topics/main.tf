terraform {
  # 1.14 for the actions that send the test email and the broadcast.
  required_version = ">= 1.14"

  required_providers {
    resend = {
      source = "mattoddie/resend"
    }
  }
}

# Credentials come from the environment: RESEND_API_KEY, a full-access key.
provider "resend" {}

variable "from" {
  type        = string
  description = "The sender, on a domain Resend has verified, for example \"Acme <news@mail.example.com>\"."
}

variable "qa_email" {
  type        = string
  description = "An address you own, which receives the test email and is the broadcast's only recipient."
}

# Topics are the subscription lists contacts manage on the unsubscribe page.
# default_subscription cannot change after creation.
resource "resend_topic" "product_news" {
  name                 = "Product news"
  description          = "Releases and announcements"
  default_subscription = "opt_in"
  visibility           = "public"
}

resource "resend_topic" "beta_program" {
  name                 = "Beta program"
  description          = "Early access to features in development"
  default_subscription = "opt_out"
  visibility           = "public"
}

# A transactional template. The provider publishes it after every change, so
# sends always use what the configuration says.
resource "resend_template" "welcome" {
  name    = "Welcome"
  alias   = "welcome"
  from    = var.from
  subject = "Welcome to Acme, {{{FIRST_NAME}}}"

  html = <<-HTML
    <h1>Welcome, {{{FIRST_NAME}}}!</h1>
    <p>Your plan: {{{PLAN}}}.</p>
  HTML

  variables = [
    { key = "FIRST_NAME", type = "string", fallback_value = "there" },
    { key = "PLAN", type = "string", fallback_value = "Free" },
  ]
}

# Sends the published template to the QA address, on demand:
#   terraform apply -invoke=action.resend_email_send.welcome_test
action "resend_email_send" "welcome_test" {
  config {
    from = var.from
    to   = [var.qa_email]
    template = {
      id        = resend_template.welcome.alias
      variables = { FIRST_NAME = "QA", PLAN = "Pro" }
    }
  }
}

# A segment of one contact, to try broadcasts on before sending them to a
# real audience. Load real mailing lists with the resend_contact_import action.
resource "resend_segment" "qa" {
  name = "QA"
}

resource "resend_contact" "qa" {
  email      = var.qa_email
  first_name = "QA"
}

resource "resend_contact_segment" "qa" {
  contact_id = resend_contact.qa.id
  segment_id = resend_segment.qa.id
}

# Product news starts subscribed (opt_in), so only the beta program needs a
# subscription of its own.
resource "resend_contact_topic_subscription" "qa_beta" {
  contact_id   = resend_contact.qa.id
  topic_id     = resend_topic.beta_program.id
  subscription = "opt_in"
}

# A draft broadcast to the QA segment, received only by contacts subscribed
# to product news. Applying creates or updates the draft; it never sends.
resource "resend_broadcast" "december" {
  name       = "December product news"
  segment_id = resend_segment.qa.id
  topic_id   = resend_topic.product_news.id
  from       = var.from
  subject    = "What's new in December"

  html = <<-HTML
    <p>Hello {{{FIRST_NAME|there}}},</p>
    <p>Here is what we shipped this month.</p>
    <p><a href="{{{RESEND_UNSUBSCRIBE_URL}}}">Manage your subscriptions</a></p>
  HTML

  depends_on = [resend_contact_segment.qa]
}

# Sends the broadcast. A sent broadcast cannot be changed or recalled:
#   terraform apply -invoke=action.resend_broadcast_send.december
action "resend_broadcast_send" "december" {
  config {
    broadcast_id = resend_broadcast.december.id
  }
}
