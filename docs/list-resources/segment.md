---
page_title: "resend_segment List Resource - resend"
subcategory: "Contacts"
description: |-
  Lists every segment for terraform query to generate import blocks. include_resource = true reads each in full (one request per segment).
---

# resend_segment (List Resource)

Lists every segment for `terraform query` to generate `import` blocks. `include_resource = true` reads each in full (one request per segment).

## Example Usage

```terraform
# terraform query -generate-config-out=segments.tf writes import and resource blocks.
list "resend_segment" "all" {
  provider = resend
}
```

Run it with `terraform query`; `-generate-config-out=<file>` writes an `import` block and a resource block for each result ([adopting an existing account](../guides/adopting-an-existing-account)). `include_resource` and `limit` go on the `list` block, not in `config`.

## Schema

This list resource takes no arguments: leave out the `config` block.
