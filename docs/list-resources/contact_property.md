---
page_title: "resend_contact_property List Resource - resend"
subcategory: "Contacts"
description: |-
  Lists every contact property so terraform query can generate import blocks. Takes no arguments. include_resource = true takes each property from the list response (whose fallback_value uses the Resend SDK's list type, not otherwise checked against the API), with no extra requests.
---

# resend_contact_property (List Resource)

Lists every contact property so `terraform query` can generate `import` blocks. Takes no arguments. `include_resource = true` takes each property from the list response (whose `fallback_value` uses the Resend SDK's list type, not otherwise checked against the API), with no extra requests.

## Example Usage

```terraform
# terraform query -generate-config-out=properties.tf writes import and resource blocks.
list "resend_contact_property" "all" {
  provider = resend
}
```

Run it with `terraform query`; `-generate-config-out=<file>` writes an `import` block and a resource block for each result ([adopting an existing account](../guides/adopting-an-existing-account)). `include_resource` and `limit` go on the `list` block, not in `config`.

## Schema

This list resource takes no arguments: leave out the `config` block.
