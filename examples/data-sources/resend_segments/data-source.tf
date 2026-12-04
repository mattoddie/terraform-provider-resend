data "resend_segments" "all" {}

output "segment_names" {
  value = [for s in data.resend_segments.all.segments : s.name]
}
