terraform {
  # 1.14 for terraform query and list blocks.
  required_version = ">= 1.14"

  required_providers {
    resend = {
      source = "mattoddie/resend"
    }
  }
}

# Credentials come from the environment: RESEND_API_KEY, a full-access key
# for the account you are adopting.
provider "resend" {}

# terraform query -generate-config-out=generated.tf writes import and resource
# blocks for what adopt.tfquery.hcl finds. Review it, then plan and apply.
