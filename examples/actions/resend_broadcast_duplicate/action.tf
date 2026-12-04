action "resend_broadcast_duplicate" "december" {
  config {
    broadcast_id = "49a3999c-0ce1-4ea6-ab68-afcd6dc2e794" # a broadcast in any status
  }
}

# Copy the broadcast into a new draft (to send the same content again); the new
# broadcast's ID is in the progress message:
#   terraform apply -invoke=action.resend_broadcast_duplicate.december
