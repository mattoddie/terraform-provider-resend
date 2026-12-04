terraform {
  # 1.11 for the write-only secret_string_wo, 1.14 for the replay action.
  required_version = ">= 1.14"

  required_providers {
    resend = {
      source = "mattoddie/resend"
    }
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}
