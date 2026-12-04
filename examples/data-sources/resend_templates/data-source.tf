data "resend_templates" "all" {}

output "draft_templates" {
  value = [for t in data.resend_templates.all.templates : t.name if t.status == "draft"]
}
