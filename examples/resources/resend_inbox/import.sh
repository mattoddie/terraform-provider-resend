# Import by inbox ID, or by the inbox's email address. Destroying an imported
# inbox deletes it, with its labels, threads and drafts.
terraform import resend_inbox.support 5c9d3a2e-7f4b-4c1d-9e0a-2b8f6d1a3c47
terraform import resend_inbox.support support@example.com
