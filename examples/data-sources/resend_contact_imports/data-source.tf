# The 20 newest imports that failed, such as those started by the
# resend_contact_import action.
data "resend_contact_imports" "failed" {
  status = "failed"
  limit  = 20
}

output "failed_imports" {
  value = [for i in data.resend_contact_imports.failed.imports : "${i.id}: ${try(i.counts.failed, 0)} rows failed"]
}
