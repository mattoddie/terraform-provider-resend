---
page_title: "resend_api_key List Resource - resend"
subcategory: "API Keys"
description: |-
  Lists every API key so terraform query can generate import blocks. Takes no arguments. include_resource = true needs no extra requests; token, permission and domain_id are null, as after an import.
---

# resend_api_key (List Resource)

Lists every API key so `terraform query` can generate `import` blocks. Takes no arguments. `include_resource = true` needs no extra requests; `token`, `permission` and `domain_id` are null, as after an import.

## Example Usage

```terraform
# terraform query -generate-config-out=api_keys.tf writes import and resource blocks.
list "resend_api_key" "all" {
  provider = resend
}
```

Run it with `terraform query`; `-generate-config-out=<file>` writes an `import` block and a resource block for each result ([adopting an existing account](../guides/adopting-an-existing-account)). `include_resource` and `limit` go on the `list` block, not in `config`.

## Schema

This list resource takes no arguments: leave out the `config` block.
