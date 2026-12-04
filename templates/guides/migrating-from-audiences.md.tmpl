---
page_title: "Migrating from audiences"
description: |-
  Resend renamed audiences to segments. How audience concepts map to this provider's resources, and how to adopt or recreate an audience as a segment.
---

# Migrating from audiences

Resend has replaced audiences with segments. Each contact exists once in the account, and segments group them, so a contact can be in several. The audiences API remains only for backward compatibility (Resend's Go SDK, used by this provider, implements it with the segments API). This provider has no audience resource or `audience_id`:

| With audiences | With this provider |
|---|---|
| An audience | [`resend_segment`](../resources/segment) |
| A contact created in an audience | [`resend_contact`](../resources/contact), plus [`resend_contact_segment`](../resources/contact_segment) per segment |
| A broadcast's `audience_id` | [`resend_broadcast`](../resources/broadcast)'s `segment_id` |
| Loading contacts into an audience | The [`resend_contact_import`](../actions/contact_import) action with `segment_ids` |
| A contact unsubscribed from the audience | `unsubscribed` on `resend_contact` (all broadcasts), or [`resend_contact_topic_subscription`](../resources/contact_topic_subscription) for finer choices |

Existing audiences are already listed as segments, under the audience's ID:

```terraform
data "resend_segments" "all" {}

output "segments" {
  value = { for s in data.resend_segments.all.segments : s.name => s.id }
}
```

## Adopting an existing audience

Import the segment, then its contacts and their membership. [Adopting an existing account](adopting-an-existing-account) covers the general method.

1. Import the segment by the audience's ID:

   ```terraform
   import {
     to = resend_segment.newsletter
     id = "78261eea-8f8b-4381-83c6-79fa7120f1cf"
   }

   resource "resend_segment" "newsletter" {
     name = "Newsletter"
   }
   ```

2. Generate the contacts with a list block in a `.tfquery.hcl` file and `terraform query -generate-config-out=contacts.tf`. If the audience is a mailing list, skip this and leave its contacts to Resend.

   ```terraform
   list "resend_contact" "newsletter" {
     provider = resend
     limit    = 100

     config {
       segment_id = "78261eea-8f8b-4381-83c6-79fa7120f1cf"
     }
   }
   ```

3. Import each membership. The import ID is `<contact>/<segment_id>`, the contact by ID or email. This assumes you renamed the generated contacts to one `resend_contact.newsletter` with the same `for_each` keys:

   ```terraform
   locals {
     # Keys are resource names; values are contact emails.
     newsletter_members = {
       ann = "ann@example.com"
       bob = "bob@example.com"
     }
   }

   import {
     for_each = local.newsletter_members
     to       = resend_contact_segment.newsletter[each.key]
     id       = "${each.value}/78261eea-8f8b-4381-83c6-79fa7120f1cf"
   }

   resource "resend_contact_segment" "newsletter" {
     for_each   = local.newsletter_members
     contact_id = resend_contact.newsletter[each.key].id
     segment_id = resend_segment.newsletter.id
   }
   ```

4. Check that `terraform plan` only imports, and apply.

## Recreating an audience as a segment

```terraform
locals {
  team = {
    ann = { email = "ann@example.com", first_name = "Ann" }
    bob = { email = "bob@example.com", first_name = "Bob" }
  }
}

resource "resend_segment" "team" {
  name = "Team"
}

resource "resend_contact" "team" {
  for_each   = local.team
  email      = each.value.email
  first_name = each.value.first_name
}

resource "resend_contact_segment" "team" {
  for_each   = local.team
  contact_id = resend_contact.team[each.key].id
  segment_id = resend_segment.team.id
}
```

Resend rejects a new contact whose email it already has (for example from the old audience): import it instead. Destroying a `resend_contact_segment` only takes the contact out of the segment; destroying the `resend_contact` deletes it from the account and every segment.

For a mailing list, create only the segment and load the contacts with the action:

```terraform
action "resend_contact_import" "team" {
  config {
    csv_file    = "${path.module}/team.csv"
    segment_ids = [resend_segment.team.id]
  }
}
```

## Configuration that managed audiences elsewhere

To move audiences from another provider or module without deleting them, apply a `removed` block there (Terraform 1.7+) so the audience stays in Resend, then follow [Adopting an existing audience](#adopting-an-existing-audience):

```terraform
removed {
  from = <the old audience resource address>

  lifecycle {
    destroy = false
  }
}
```
