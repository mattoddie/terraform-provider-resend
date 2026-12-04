---
page_title: "resend_automation List Resource - resend"
subcategory: "Events & Automations"
description: |-
  Lists every automation, enabled or not, so terraform query can generate import blocks. Takes no arguments. include_resource = true reads each automation in full, one request each. With limit, reading stops once that many are found.
---

# resend_automation (List Resource)

Lists every automation, enabled or not, so `terraform query` can generate `import` blocks. Takes no arguments. `include_resource = true` reads each automation in full, one request each. With `limit`, reading stops once that many are found.

## Example Usage

```terraform
# terraform query -generate-config-out=automations.tf writes import and resource
# blocks, steps and connections included.
list "resend_automation" "all" {
  provider         = resend
  include_resource = true
}
```

Run it with `terraform query`; `-generate-config-out=<file>` writes an `import` block and a resource block for each result ([adopting an existing account](../guides/adopting-an-existing-account)). `include_resource` and `limit` go on the `list` block, not in `config`.

## Schema

This list resource takes no arguments: leave out the `config` block.
