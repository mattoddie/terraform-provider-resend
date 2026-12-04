# Import by suppression ID or email address. Destroying an imported suppression
# lets Resend send to that address again, even after a bounce or complaint.
terraform import resend_suppression.former_customer 4dd369bc-aa82-4ff3-97de-514ae3000ee0
terraform import resend_suppression.former_customer former.customer@example.com
