# One list block per type to adopt; remove the ones you do not want to manage.
# include_resource = true reads each object in full, so the generated blocks
# carry its current settings.

list "resend_domain" "all" {
  provider         = resend
  include_resource = true
}

list "resend_api_key" "all" {
  provider         = resend
  include_resource = true
}

list "resend_webhook" "all" {
  provider         = resend
  include_resource = true
}

list "resend_template" "all" {
  provider         = resend
  include_resource = true
}

list "resend_topic" "all" {
  provider         = resend
  include_resource = true
}

list "resend_contact_property" "all" {
  provider         = resend
  include_resource = true
}

list "resend_segment" "all" {
  provider         = resend
  include_resource = true
}

# Contacts are meant for small, curated sets. A limit, or a segment_id in
# config, keeps a large account from generating thousands of resources.
list "resend_contact" "all" {
  provider         = resend
  include_resource = true
  limit            = 100
}

list "resend_broadcast" "all" {
  provider         = resend
  include_resource = true
}

list "resend_event" "all" {
  provider         = resend
  include_resource = true
}

list "resend_automation" "all" {
  provider         = resend
  include_resource = true
}

# Only the suppressions you added yourself. Bounces and complaints are added
# by Resend, and destroying an imported one lets mail go to that address again.
list "resend_suppression" "manual" {
  provider         = resend
  include_resource = true

  config {
    origin = "manual"
  }
}

list "resend_inbox" "all" {
  provider         = resend
  include_resource = true
}

# Labels and agent settings belong to an inbox, so these list blocks take one
# instance per inbox that list.resend_inbox.all finds.
list "resend_inbox_label" "all" {
  provider         = resend
  include_resource = true
  for_each         = toset([for r in list.resend_inbox.all.data : r.identity.id])

  config {
    inbox_id = each.value
  }
}

list "resend_inbox_agent" "all" {
  provider         = resend
  include_resource = true
}

# Segment memberships and topic subscriptions belong to a contact: one
# instance, and one request, per contact that list.resend_contact.all finds.
list "resend_contact_segment" "all" {
  provider         = resend
  include_resource = true
  for_each         = toset([for r in list.resend_contact.all.data : r.identity.id])

  config {
    contact_id = each.value
  }
}

list "resend_contact_topic_subscription" "all" {
  provider         = resend
  include_resource = true
  for_each         = toset([for r in list.resend_contact.all.data : r.identity.id])

  config {
    contact_id = each.value
  }
}
