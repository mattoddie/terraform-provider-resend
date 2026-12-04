data "resend_logs" "recent" {
  limit = 50
}

output "failed_requests" {
  value = [for l in data.resend_logs.recent.logs : "${l.method} ${l.endpoint}" if l.response_status >= 400]
}
