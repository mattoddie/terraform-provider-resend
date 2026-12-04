# terraform query -generate-config-out=broadcasts.tf writes import and resource
# blocks for every broadcast, whatever its status.
list "resend_broadcast" "all" {
  provider = resend
}
