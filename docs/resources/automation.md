---
page_title: "resend_automation Resource - resend"
subcategory: "Events & Automations"
description: |-
  Manages a Resend automation: a workflow that an event (resend_event) starts for a contact, made of steps (send an email, wait, branch on a condition, update the contact, ...) joined by connections. Steps and connections are JSON in the shape of Resend's API, written with jsonencode. An automation is created disabled unless enabled = true; an enabled one sends real email whenever its trigger event is sent.
---

# resend_automation (Resource)

Manages a Resend automation: a workflow that an event (`resend_event`) starts for a contact, made of steps (send an email, wait, branch on a condition, update the contact, ...) joined by connections. Steps and connections are JSON in the shape of Resend's API, written with `jsonencode`. An automation is created disabled unless `enabled = true`; an enabled one sends real email whenever its trigger event is sent.

## Example Usage

```terraform
resource "resend_event" "user_created" {
  name = "user.created"
}

resource "resend_template" "welcome" {
  name    = "Welcome"
  from    = "Acme <hello@example.com>"
  subject = "Welcome to Acme"
  html    = "<h1>Welcome!</h1>"
}

# When a user.created event is sent for a contact, send them the welcome
# template. The automation stays disabled until you set enabled = true: an
# enabled automation sends real email whenever the event is sent.
resource "resend_automation" "welcome" {
  name    = "Welcome"
  enabled = false

  steps = jsonencode([
    {
      key    = "start"
      type   = "trigger"
      config = { event_name = resend_event.user_created.name }
    },
    {
      key    = "welcome"
      type   = "send_email"
      config = { template = { id = resend_template.welcome.id } }
    },
  ])

  connections = jsonencode([
    { from = "start", to = "welcome" },
  ])
}
```

## Steps and connections

Write both with `jsonencode`; they are always sent together.

- `steps`: a JSON array, each step with a `key` (unique in the automation), a `type` and a `config` object.
- `connections`: a JSON array of edges, each with `from` and `to` (step keys) and an optional `type`.

When the values are known at plan time, the provider checks for 1 to 150 steps, a key and a known type on each step, and `from` and `to` on each connection. It rejects any other key on a step or connection, which Resend would silently drop (a typo such as `confg`). Resend checks the rest, including `config` contents such as whether a template exists, on create or update.

Step order matters. These make no difference: connection order, key order and spacing, a connection `type` of `default` written or omitted, a step `config` omitted or empty, a top-level `config` key set to `null`, and anything else Resend returns on a step.

If Resend reads an automation back differently in another way (for example a default filled into a `config`), the apply succeeds with a warning and keeps the configured value; the next plan shows an update. Add the value to the configuration to settle it.

The `config` of each step type follows. The provider passes it through as it is; Resend documents it in its dashboard guide to automation steps.

### trigger

```terraform
# trigger: starts the automation when config.event_name is sent for a contact.
# A trigger alone is valid but does nothing.
resource "resend_automation" "trigger_only" {
  name = "Trigger only"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "user.created" } },
  ])

  connections = jsonencode([])
}
```

### send_email

```terraform
# send_email: sends a published template (ID or alias) to the contact.
# Optional: template.variables (static, or { var = "event.<property>" } from
# the event payload), and from, subject, reply_to and topic_id overrides.
resource "resend_automation" "send_email" {
  name = "Order confirmation"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "order.created" } },
    {
      key  = "confirm"
      type = "send_email"
      config = {
        template = {
          id        = "order-confirmation"
          variables = { ORDER_ID = { var = "event.order_id" } }
        }
        subject = "Your order is confirmed"
      }
    },
  ])

  connections = jsonencode([
    { from = "start", to = "confirm" },
  ])
}
```

### delay

```terraform
# delay: waits for config.duration, in natural language (at most 30 days),
# before the next step.
resource "resend_automation" "delay" {
  name = "Follow-up after two days"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "user.created" } },
    { key = "wait", type = "delay", config = { duration = "2 days" } },
    { key = "follow_up", type = "send_email", config = { template = { id = "follow-up" } } },
  ])

  connections = jsonencode([
    { from = "start", to = "wait" },
    { from = "wait", to = "follow_up" },
  ])
}
```

### wait_for_event

```terraform
# wait_for_event: waits for config.event_name, or until the optional
# config.timeout (at most 30 days). Connection types: event_received, timeout.
resource "resend_automation" "wait_for_event" {
  name = "Nudge until verified"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "user.created" } },
    { key = "verified", type = "wait_for_event", config = { event_name = "user.verified", timeout = "3 days" } },
    { key = "thanks", type = "send_email", config = { template = { id = "thanks-for-verifying" } } },
    { key = "nudge", type = "send_email", config = { template = { id = "please-verify" } } },
  ])

  connections = jsonencode([
    { from = "start", to = "verified" },
    { from = "verified", to = "thanks", type = "event_received" },
    { from = "verified", to = "nudge", type = "timeout" },
  ])
}
```

### condition

```terraform
# condition: branches on a rule (type = "rule": field, operator and usually
# value) or on rules combined with type = "and" or "or". Fields start with
# event. (trigger payload), contact. or wait_events. (events received by
# earlier wait_for_event steps). Connection types: condition_met,
# condition_not_met.
resource "resend_automation" "condition" {
  name = "Big orders get a thank-you"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "order.created" } },
    {
      key  = "big_order"
      type = "condition"
      config = {
        type = "and"
        rules = [
          { type = "rule", field = "event.total", operator = "gte", value = 100 },
          { type = "rule", field = "event.country", operator = "eq", value = "GB" },
        ]
      }
    },
    { key = "thanks", type = "send_email", config = { template = { id = "big-thanks" } } },
    { key = "receipt", type = "send_email", config = { template = { id = "receipt" } } },
  ])

  connections = jsonencode([
    { from = "start", to = "big_order" },
    { from = "big_order", to = "thanks", type = "condition_met" },
    { from = "big_order", to = "receipt", type = "condition_not_met" },
  ])
}
```

### contact_update

```terraform
# contact_update: changes the contact: first_name, last_name, unsubscribed
# and custom properties, each a fixed value or { var = "event.<property>" }.
resource "resend_automation" "contact_update" {
  name = "Record the plan"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "plan.changed" } },
    {
      key  = "update"
      type = "contact_update"
      config = {
        first_name = { var = "event.first_name" }
        properties = { plan = { var = "event.plan" } }
      }
    },
  ])

  connections = jsonencode([
    { from = "start", to = "update" },
  ])
}
```

### contact_delete

```terraform
# contact_delete: deletes the contact. config is an empty object.
resource "resend_automation" "contact_delete" {
  name = "Forget closed accounts"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "account.closed" } },
    { key = "forget", type = "contact_delete", config = {} },
  ])

  connections = jsonencode([
    { from = "start", to = "forget" },
  ])
}
```

### add_to_segment

```terraform
resource "resend_segment" "customers" {
  name = "Customers"
}

# add_to_segment: adds the contact to the segment config.segment_id.
resource "resend_automation" "add_to_segment" {
  name = "Tag new customers"

  steps = jsonencode([
    { key = "start", type = "trigger", config = { event_name = "order.created" } },
    { key = "tag", type = "add_to_segment", config = { segment_id = resend_segment.customers.id } },
  ])

  connections = jsonencode([
    { from = "start", to = "tag" },
  ])
}
```

## Enabling and stopping

`enabled` maps to Resend's status: `true` is `enabled`, `false` (default) `disabled`; changing only `enabled` updates only the status. The [`resend_automation_stop` action](../actions/automation_stop) stops an automation at once (Resend may also cancel runs in progress), but the next apply restores the configured `enabled`, so set `enabled = false` to keep it stopped. Watch runs with the [`resend_automation_runs` data source](../data-sources/automation_runs).

<!-- schema generated by tfplugindocs -->
## Schema

### Required

- `connections` (String) How the steps follow each other, as a JSON array (use `jsonencode`) of objects with `from` and `to` (step keys) and optional `type`: `default` (the default), `condition_met` or `condition_not_met` (branches of a `condition` step), or `event_received` or `timeout` (outcomes of a `wait_for_event` step). Other keys are rejected. Order, and writing out `type = "default"`, make no difference. Use `jsonencode([])` for a one-step automation. Updated in place, together with `steps`.
- `name` (String) The name of the automation. Updated in place. Resend does not document names as unique.
- `steps` (String) The steps, as a JSON array (use `jsonencode`) of 1 to 150 objects with `key` (a name, unique in the automation, that connections refer to), `type` (`trigger`, `send_email`, `delay`, `wait_for_event`, `condition`, `contact_update`, `contact_delete` or `add_to_segment`) and `config` (the step's settings; see the examples). Other keys are rejected, as Resend would drop them. The first step is usually the `trigger`, whose `config.event_name` names the starting event. Step order is kept; key order, spacing and a `config` key set to `null` rather than omitted make no difference. Updated in place, together with `connections`.

### Optional

- `enabled` (Boolean) Whether the automation runs when its trigger event is sent (Resend's status `enabled`) or not (`disabled`). Defaults to `false`. Updated in place, without resending the steps. If `resend_automation_stop` changes the status, the next plan changes it back.

### Read-Only

- `created_at` (String) When the automation was created, as the API returns it.
- `id` (String) The ID of the automation, assigned by Resend.

## Import

Import is supported using the following syntax:

In Terraform v1.12.0 and later, the [`import` block](https://developer.hashicorp.com/terraform/language/import) can be used with the `identity` attribute, for example:

```terraform
import {
  to = resend_automation.welcome
  identity = {
    id = "c9b5d1f4-0a5e-4d4f-8a52-1b3e2f6a7c90"
  }
}
```

<!-- schema generated by tfplugindocs -->
### Identity Schema

#### Required

- `id` (String) The ID of the automation, assigned by Resend.

In Terraform v1.5.0 and later, the [`import` block](https://developer.hashicorp.com/terraform/language/import) can be used with the `id` attribute, for example:

```terraform
import {
  to = resend_automation.welcome
  id = "c9b5d1f4-0a5e-4d4f-8a52-1b3e2f6a7c90"
}
```

The [`terraform import` command](https://developer.hashicorp.com/terraform/cli/commands/import) can be used, for example:

```shell
# Import by automation ID (automation names are not unique, so there is no other key):
terraform import resend_automation.welcome c9b5d1f4-0a5e-4d4f-8a52-1b3e2f6a7c90
```

Automations are imported by ID (names are not unique). Imported `steps` and `connections` are compact JSON with sorted keys, as `jsonencode` writes them, so a configuration using `jsonencode` plans no change.
