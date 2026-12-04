---
page_title: "resend_webhook List Resource - resend"
subcategory: "Webhooks"
description: |-
  Lists every webhook for terraform query to generate import blocks. include_resource = true needs no extra requests; signing_secret is null (list items do not carry it; the refresh after an import reads it) and rotate_signing_secret_trigger is null, as after an import.
---

# resend_webhook (List Resource)

Lists every webhook for `terraform query` to generate `import` blocks. `include_resource = true` needs no extra requests; `signing_secret` is null (list items do not carry it; the refresh after an import reads it) and `rotate_signing_secret_trigger` is null, as after an import.

## Example Usage

```terraform
# terraform query -generate-config-out=webhooks.tf writes import and resource blocks.
list "resend_webhook" "all" {
  provider = resend
}
```

Run it with `terraform query`; `-generate-config-out=<file>` writes an `import` block and a resource block for each result ([adopting an existing account](../guides/adopting-an-existing-account)). `include_resource` and `limit` go on the `list` block, not in `config`.

## Schema

This list resource takes no arguments: leave out the `config` block.
