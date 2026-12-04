---
page_title: "resend_template List Resource - resend"
subcategory: "Templates"
description: |-
  Lists every template for terraform query to generate import blocks. include_resource = true reads each in full (one request per template); publish is true, as after an import.
---

# resend_template (List Resource)

Lists every template for `terraform query` to generate `import` blocks. `include_resource = true` reads each in full (one request per template); `publish` is `true`, as after an import.

## Example Usage

```terraform
# terraform query -generate-config-out=templates.tf writes import and resource blocks.
list "resend_template" "all" {
  provider = resend
}
```

Run it with `terraform query`; `-generate-config-out=<file>` writes an `import` block and a resource block for each result ([adopting an existing account](../guides/adopting-an-existing-account)). `include_resource` and `limit` go on the `list` block, not in `config`.

## Schema

This list resource takes no arguments: leave out the `config` block.
