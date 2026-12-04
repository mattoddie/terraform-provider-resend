# terraform query -generate-config-out=automations.tf writes import and resource
# blocks, steps and connections included.
list "resend_automation" "all" {
  provider         = resend
  include_resource = true
}
