---
page_title: "resend_broadcast List Resource - resend"
subcategory: "Broadcasts"
description: |-
  Lists the account's broadcasts, in any status, so terraform query can generate import blocks. Takes no arguments. Sent broadcasts are listed too; an imported one cannot be changed. include_resource = true reads each broadcast in full, one request each. With limit, reading stops once that many are found.
---

# resend_broadcast (List Resource)

Lists the account's broadcasts, in any status, so `terraform query` can generate `import` blocks. Takes no arguments. Sent broadcasts are listed too; an imported one cannot be changed. `include_resource = true` reads each broadcast in full, one request each. With `limit`, reading stops once that many are found.

## Example Usage

```terraform
# terraform query -generate-config-out=broadcasts.tf writes import and resource
# blocks for every broadcast, whatever its status.
list "resend_broadcast" "all" {
  provider = resend
}
```

Run it with `terraform query`; `-generate-config-out=<file>` writes an `import` block and a resource block for each result ([adopting an existing account](../guides/adopting-an-existing-account)). `include_resource` and `limit` go on the `list` block, not in `config`.

## Schema

This list resource takes no arguments: leave out the `config` block.
