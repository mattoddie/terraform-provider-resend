data "resend_logs" "latest" {
  limit = 1
}

# The bodies are sensitive.
data "resend_log" "latest" {
  id = data.resend_logs.latest.logs[0].id
}
