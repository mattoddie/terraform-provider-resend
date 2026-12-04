---
page_title: "Rate limits and retries"
description: |-
  How the Resend provider stays within Resend's API limits, retries failed requests, and reports quota errors.
---

# Rate limits and retries

Resend's default limit is 10 requests per second per team ([Resend docs](https://resend.com/docs/api-reference/rate-limit)); your team's limit is in the Resend dashboard. Terraform works in parallel, so the provider paces requests and retries rate-limited or transiently failed ones. Usually you need change nothing.

## What the provider does

**Pacing.** One token bucket per provider configuration, shared by all resources, data sources and actions, spaces requests evenly at `requests_per_second` (default `10`), so no second sees more than that, including the first second of a run. Waiting requests stop if Terraform is cancelled.

**429 Too Many Requests.** The request was not processed, so it is retried for any HTTP method, up to `max_retries` times (default `5`). The wait comes from `Retry-After`, else `RateLimit-Reset`, else exponential backoff with jitter (from about 500 ms, doubling, capped at 30 seconds). If the server asks for more than 60 seconds, the provider reports the 429 at once instead of waiting.

**Server errors and network failures.** `500`, `502`, `503`, `504` and connection failures are retried with the same rules only when repeating cannot create a duplicate: `GET`, `PUT`, `PATCH`, `DELETE` and similar, and `POST` only with an `Idempotency-Key` header. Other `5xx` responses, such as `501`, are never retried, nor are connection errors that cannot change on a retry: a host name that does not exist or a TLS certificate that fails verification. A server that sends no response within 60 seconds counts as a connection failure, so a stalled proxy cannot hang a run. Retries stop if the run is cancelled.

**Quota errors.** Resend also answers 429 when the daily or monthly sending quota is used up (sent and received emails both count). These are never retried; the provider stops with `Resend daily sending quota exceeded` (or `monthly`). Wait for the quota to reset or upgrade your plan.

**Logging.** Each retry is logged at debug level (`TF_LOG=DEBUG`) with method, path, attempt, wait and reason. Headers, bodies and API keys are never logged.

## Tuning

```terraform
provider "resend" {
  requests_per_second = 5
  max_retries         = 8
}
```

- `requests_per_second` (or `RESEND_REQUESTS_PER_SECOND`, default `10`) must be greater than 0 and can be fractional. Set it to your team's limit, and lower it if other tools share the same team limit: the provider cannot see their requests.
- `max_retries` (or `RESEND_MAX_RETRIES`, default `5`; `0` disables retries): raise it for large applies on a busy team, lower it to fail fast.
- Terraform's `-parallelism` (default 10) rarely needs changing; lowering it only reduces how many requests wait.

## "Resend rate limit still exceeded after retries"

The retries ran out, or Resend asked for a wait over 60 seconds. This usually comes from creating many objects, such as contacts. Lower `requests_per_second` (especially if other tools share the team), raise `max_retries`, lower `-parallelism`, or just run `terraform apply` again: completed changes are already in state.
