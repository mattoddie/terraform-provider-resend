terraform {
  # 1.14 for the action that emails once the domain is verified.
  required_version = ">= 1.14"

  required_providers {
    resend = {
      source = "mattoddie/resend"
    }
    cloudflare = {
      source  = "cloudflare/cloudflare"
      version = "~> 5.0"
    }
  }
}
