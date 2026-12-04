# Stop Resend sending to an address. Creating it fails if the address is
# already suppressed (by a bounce, say); import that suppression instead.
resource "resend_suppression" "former_customer" {
  email = "former.customer@example.com"
}
