---
page_title: "resend_domain List Resource - resend"
subcategory: "Domains"
description: |-
  Lists every domain so terraform query can generate import blocks. Takes no arguments. include_resource = true reads each domain in full, one request each; tls, custom_return_path and dns_provider are null, as after an import.
---

# resend_domain (List Resource)

Lists every domain so `terraform query` can generate `import` blocks. Takes no arguments. `include_resource = true` reads each domain in full, one request each; `tls`, `custom_return_path` and `dns_provider` are null, as after an import.

## Example Usage

```terraform
# terraform query -generate-config-out=domains.tf writes import and resource blocks.
list "resend_domain" "all" {
  provider = resend
}
```

Run it with `terraform query`; `-generate-config-out=<file>` writes an `import` block and a resource block for each result ([adopting an existing account](../guides/adopting-an-existing-account)). `include_resource` and `limit` go on the `list` block, not in `config`.

## Schema

This list resource takes no arguments: leave out the `config` block.
