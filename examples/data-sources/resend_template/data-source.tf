# Look a template up by ID...
data "resend_template" "by_id" {
  id = "4dd369bc-aa82-4ff3-97de-514ae3000ee0"
}

# ...or by alias.
data "resend_template" "welcome" {
  alias = "welcome"
}

output "welcome_is_published" {
  value = !data.resend_template.welcome.has_unpublished_versions
}
