# A published template with a variable. The provider publishes it after
# creating it and after every change.
resource "resend_template" "welcome" {
  name     = "Welcome"
  alias    = "welcome"
  from     = "Acme <hello@example.com>"
  subject  = "Welcome to Acme"
  reply_to = ["support@example.com"]

  html = "<h1>Welcome, {{{NAME}}}!</h1><p>You joined from {{{CITY}}}.</p>"

  variables = [
    { key = "NAME", type = "string", fallback_value = "friend" },
    { key = "CITY", type = "string" },
  ]
}

# A draft that is published later, for example by the resend_template_publish
# action.
resource "resend_template" "draft" {
  name    = "Newsletter"
  html    = "<p>{{{GREETING}}}</p>"
  publish = false

  variables = [
    { key = "GREETING", type = "string", fallback_value = "Hello" },
  ]
}

# fallback_value takes any value that matches the variable's type.
resource "resend_template" "typed" {
  name = "Typed fallbacks"
  html = "<p>{{{COUNT}}} {{{VIP}}} {{{PREFS}}} {{{TAGS}}}</p>"

  variables = [
    { key = "COUNT", type = "number", fallback_value = 3 },
    { key = "VIP", type = "boolean", fallback_value = false },
    { key = "PREFS", type = "object", fallback_value = { theme = "dark", digest = true } },
    { key = "TAGS", type = "list", fallback_value = ["new", "customer"] },
  ]
}
