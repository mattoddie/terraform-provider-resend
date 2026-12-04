terraform {
  # 1.14 for the action that sends a test event.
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
  description = "The sender, on a domain Resend has verified, for example \"Acme <hello@mail.example.com>\"."
}

variable "enabled" {
  type        = bool
  default     = false
  description = "Whether the automation runs. Leave it false until the templates and steps are right: an enabled automation emails every contact the event is sent for."
}

variable "test_email" {
  type        = string
  default     = null
  description = "An address you own, to send a test event for with action.resend_event_send.test_signup."
}

# The event your application sends when someone signs up, with the payload
# properties the automation can use.
resource "resend_event" "user_created" {
  name = "user.created"

  schema = {
    plan = "string"
  }
}

resource "resend_template" "welcome" {
  name    = "Onboarding: welcome"
  from    = var.from
  subject = "Welcome to Acme"
  html    = "<p>Welcome to Acme, {{{FIRST_NAME}}}.</p>"

  variables = [
    { key = "FIRST_NAME", type = "string", fallback_value = "there" },
  ]
}

resource "resend_template" "tips" {
  name    = "Onboarding: tips for the pro plan"
  from    = var.from
  subject = "Three things to try on Pro"
  html    = "<p>Now that you have had a few days with Acme, here are three things to try.</p>"
}

# Welcome at once; two days later, tips for anyone who signed up on the pro
# plan. Steps and connections are JSON; the resend_automation page documents
# each step type.
resource "resend_automation" "onboarding" {
  name    = "Onboarding"
  enabled = var.enabled

  steps = jsonencode([
    {
      key    = "signed_up"
      type   = "trigger"
      config = { event_name = resend_event.user_created.name }
    },
    {
      key    = "welcome"
      type   = "send_email"
      config = { template = { id = resend_template.welcome.id } }
    },
    {
      key    = "two_days"
      type   = "delay"
      config = { duration = "2 days" }
    },
    {
      key  = "pro_plan"
      type = "condition"
      config = {
        type     = "rule"
        field    = "event.plan"
        operator = "eq"
        value    = "pro"
      }
    },
    {
      key    = "tips"
      type   = "send_email"
      config = { template = { id = resend_template.tips.id } }
    },
  ])

  connections = jsonencode([
    { from = "signed_up", to = "welcome" },
    { from = "welcome", to = "two_days" },
    { from = "two_days", to = "pro_plan" },
    { from = "pro_plan", to = "tips", type = "condition_met" },
  ])
}

# Sends one user.created event for test_email, which starts a run of the
# automation if it is enabled:
#   terraform apply -invoke=action.resend_event_send.test_signup -var test_email=you@example.com
action "resend_event_send" "test_signup" {
  config {
    event   = resend_event.user_created.name
    email   = var.test_email
    payload = { plan = "pro" }
  }
}

# Runs of the automation, newest first, to see how the test went.
data "resend_automation_runs" "onboarding" {
  automation_id = resend_automation.onboarding.id
}

output "recent_runs" {
  value = data.resend_automation_runs.onboarding.runs
}
