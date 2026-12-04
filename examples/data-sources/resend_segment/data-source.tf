# Look a segment up by ID...
data "resend_segment" "by_id" {
  id = "78261eea-8f8b-4381-83c6-79fa7120f1cf"
}

# ...or by name, which must match exactly one segment.
data "resend_segment" "beta_testers" {
  name = "Beta testers"
}

output "beta_testers_filter" {
  value = data.resend_segment.beta_testers.filter
}
