---
page_title: "Adopting an existing account"
description: |-
  Bring the domains, templates, contacts and other objects a Resend account already has under Terraform, with terraform query and generated import blocks.
---

# Adopting an existing account

`terraform query` lists what your Resend account has, and with `-generate-config-out` writes a resource block and an `import` block for each object. Review the file, keep what Terraform should manage, and apply. Importing changes nothing in Resend.

This needs Terraform 1.14 or later. The scenario in [`examples/scenarios/adopt-existing-account`](https://github.com/mattoddie/terraform-provider-resend/tree/main/examples/scenarios/adopt-existing-account) has every file used here.

Importing is the only way Terraform takes over an existing object. Where Resend would hand back an existing object on create (a suppression, an inbox), the provider refuses and tells you to import it, so `terraform destroy` never deletes something Terraform neither created nor imported.

## What can be listed

| List resource | Arguments in `config` |
|---|---|
| `resend_domain`, `resend_api_key`, `resend_webhook`, `resend_template`, `resend_topic`, `resend_contact_property`, `resend_segment`, `resend_broadcast`, `resend_event`, `resend_automation`, `resend_inbox` | none |
| `resend_contact` | `segment_id`, to list one segment's contacts |
| `resend_suppression` | `origin`: `manual`, `bounce` or `complaint` |
| `resend_contact_segment`, `resend_contact_topic_subscription` | `contact_id` (required): the contact's ID or email address |
| `resend_inbox_label` | `inbox_id` (required): the inbox's ID or address |
| `resend_inbox_agent` | `inbox_id`, to list one inbox's agent settings instead of every inbox's |

Every `list` block also takes Terraform's `limit` (stop after that many objects) and `include_resource` (return each object in full, which for some types costs one extra request per object, as each list resource's page says).

Memberships, subscriptions and labels are listed per contact or per inbox. Give their `list` blocks a `for_each` over another list block's results, as the scenario does, to list them for every contact or inbox found.

`resend_domain_verification` and `resend_domain_forge` have no list resource; see [Objects that cannot be listed](#objects-that-cannot-be-listed).

## 1. Write the query file

`terraform query` reads `list` blocks from `.tfquery.hcl` files next to a configuration with the provider. The scenario lists every type:

```terraform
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
```

and its `main.tf` has only the provider:

```terraform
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
```

Leave out the types you do not want to manage. Two need thought:

- **Contacts** suit small, curated sets such as your team or test addresses; mailing lists belong in Resend, loaded with the `resend_contact_import` action. Use `limit` and `segment_id` on a large account.
- **Suppressions** are added by Resend on a bounce or complaint. Destroying an imported one lets Resend send to that address again, so the scenario lists only `manual` ones.

## 2. Preview the results

With `RESEND_API_KEY` set to a full-access key:

```shell
terraform init
terraform query
```

```text
list.resend_domain.all     id=4ef7a0b4-25d2-4e0f-9f2b-8f8d1c7a6b3e   mail.example.com
list.resend_template.all   id=48c7600a-24fb-49df-8de3-8a9b82006a7e   Welcome
list.resend_contact.all    id=e169aa45-1ecf-4183-9955-b1499d5701d3   qa@example.com
```

Adjust the query file until the list is what you want to adopt.

## 3. Generate the configuration

```shell
terraform query -generate-config-out=generated.tf
```

The file must not exist yet. Each result gets a resource block with the object's current settings and an `import` block by identity:

```terraform
# __generated__ by Terraform
resource "resend_template" "all_0" {
  provider = resend
  alias    = "welcome"
  from     = null
  html     = "<p>Hi {{{NAME}}}</p>"
  name     = "Welcome"
  publish  = true
  reply_to = null
  subject  = null
  text     = "Hi {{{NAME}}}"
  variables = [{
    fallback_value = "friend"
    key            = "NAME"
    type           = "string"
  }]
}

import {
  to       = resend_template.all_0
  provider = resend
  identity = {
    id = "48c7600a-24fb-49df-8de3-8a9b82006a7e"
  }
}
```

## 4. Review it

- **Name the resources.** Rename `all_0`, `all_1` and so on in both the resource block and the `import` block's `to`. Renaming now is free; after import it needs a `moved` block.
- **Delete what you do not want to manage**, resource and `import` block both.
- **Replace IDs with references**, such as a broadcast's `segment_id` or an automation step's template ID (`segment_id = resend_segment.customers.id`), so Terraform knows the creation order.
- Optionally remove the `null` and `provider = resend` lines, and move the blocks into your own files.

Some values cannot be read back from Resend:

| Resource | After import |
|---|---|
| `resend_api_key` | `token` is null for good; `permission` and `domain_id` are null. Setting `permission` only records it; setting `domain_id` replaces the key. |
| `resend_webhook` | `rotate_signing_secret_trigger` is null, so setting it rotates the secret in the next apply. `signing_secret` holds the current secret. |
| `resend_domain` | `tls`, `custom_return_path` and `dns_provider` are null. |
| `resend_template` | `publish` is `true`. |
| `resend_contact` | `properties` has every property the contact has. Leaving `properties` out leaves them all alone; a property you delete from a `properties` block you keep is cleared at Resend by the apply. |

See [Secrets and state](secrets-and-state) for what a null `token` means.

## 5. Plan and apply

```shell
terraform plan
```

A clean adoption plans only imports:

```text
Plan: 13 to import, 0 to add, 0 to change, 0 to destroy.
```

A change as well as an import means the configuration differs from Resend; edit it until the plan shows only what you intend, then `terraform apply`. Afterwards you can delete the `import` blocks. `plan` and `apply` ignore `.tfquery.hcl` files, so the query file can stay.

## Objects that cannot be listed

`resend_domain_verification` and `resend_domain_forge` stand for requests, not objects, and cannot be imported. Adding a `resend_domain_verification` for a verified domain asks Resend to verify it again and waits; adding a `resend_domain_forge` sends the request to enable Forge.

## Large accounts

Listing is paged at 100 objects per request, plus one request per object for types that need it with `include_resource = true`. A `for_each` list block makes at least one request per instance, so memberships and subscriptions cost one request per contact each: keep the contact list's `limit`. The provider keeps to 10 requests a second by default; see [Rate limits and retries](rate-limits-and-retries).
