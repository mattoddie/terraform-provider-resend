variable "api_key" {
  type      = string
  sensitive = true
}

provider "resend" {
  api_key = var.api_key
  # Alternatively, omit api_key and set the RESEND_API_KEY environment variable.
}
