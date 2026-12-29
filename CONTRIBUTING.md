# Contributing

Bugs and feature requests go in [GitHub issues](https://github.com/mattoddie/terraform-provider-resend/issues); security problems go through [SECURITY.md](SECURITY.md). Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md).

## Proposing a change

- **New resources and large changes:** open a feature request and agree the design before writing code.
- **Small fixes** (a bug with a test that shows it, a wrong description, a typo) can go straight to a pull request.
- **Bugs:** use the bug report form, with a minimal configuration and [debug output](#debugging).

There is one maintainer, so reviews happen as time allows; focused changes with tests and docs are quickest.

## Architecture

```
main.go                     serves the provider (plugin protocol 6)
internal/provider/          provider schema and configuration; registers every area's types
internal/clients/           builds the API clients each resource receives
internal/transport/         http.RoundTripper: rate limiting and retries
internal/resendx/           requests the SDK lacks, and API errors as diagnostics
internal/tfx/               Plugin Framework helpers shared by every area
internal/services/<area>/   one package per API area: resources, data sources, list resources, actions
internal/fakeresend/        in-process fake of the Resend API, for acceptance tests
internal/acctest/           acceptance-test harness: fake or real API, sweepers
templates/, examples/       inputs to the generated documentation in docs/
```

- **transport** paces requests and retries as the [rate limits guide](templates/guides/rate-limits-and-retries.md.tmpl) describes; keep the two in step. A 5xx or network error is retried only when repeating cannot create a duplicate: never for a `POST` without an `Idempotency-Key`.
- **clients:** `clients.New` builds the SDK client (`SDK`) and a `resendx` client (`X`) on the same transport; every type gets them in `Configure` with `clients.FromResource`.
- **resendx:** `Do(ctx, method, path, body, out)` covers endpoints the SDK lacks; prefer the SDK otherwise. Report errors with `tfx.AddError(&resp.Diagnostics, "Creating domain", err)`. Wrap every path value in `url.PathEscape`, except contact IDs and emails passed to the SDK's contact methods (including contact segments and topics) and arguments to its inbox and suppression methods, which the SDK escapes itself.
- **tfx** has helpers for pagination, list results, the deferred state save in `Create` (`SaveCreated`), import by ID or identity, plan modifiers and the `LowercaseEqualType` email type. Look there before writing one.
- **services:** each area exports its types from `exports.go`, registered in `internal/provider/provider.go`. `internal/services/domain` is the reference implementation.

## Rules every resource follows

- **Names:** `resend_<noun>` for resources and data sources, `resend_<noun>_<verb>` for actions. Attributes use the API's JSON names, except `enabled` on `resend_webhook` and `resend_automation`: a boolean for the API's two-value `status` (`enabled` or `disabled`). An unknown status reads as `false`, with a warning.
- **Import:** by ID, by natural key where there is one (a domain's name, a contact's email), and by resource identity. A 404 on read removes the resource from state.
- **No adoption:** Create never takes over an existing object; it refuses and tells the user to import it, so `terraform destroy` cannot delete something Terraform did not create.
- **Read back:** Create and Update build state from a GET after writing, because write responses are often partial. Once the object exists, state is saved even if a later step fails.
- **Tolerant reads:** Read warns rather than fails on a response shape the API could change. Attributes never returned on GET are kept from state, null after import, and their description says so.
- **Plan-time keys:** maps that drive `for_each` downstream, such as `resend_domain.records`, have keys known at plan time.
- **Secrets:** `Sensitive`; write-only where the secret flows into Resend.
- **Validation:** cross-attribute rules are config validators, so they fail at `terraform validate`. `ModifyPlan` treats unknown values as no change.
- **Descriptions:** every attribute's `MarkdownDescription` gives what it is, allowed values, the API default and whether it forces replacement. Resource descriptions are plain prose without links (the Registry shows them as plain text); put links in the page template.
- **Schema version** is `0`.

## Adding a resource

Follow `internal/services/domain`. A resource is done when it has tests against the fake, examples and generated docs.

1. **Fake first:** add the endpoints to `internal/fakeresend/<area>.go`, register them in `fakeresend.New`, copy field names from the SDK structs, and unit-test non-obvious rules.
2. **Failing acceptance tests** in `internal/services/<area>/`, package `<area>_test`, with `func TestMain(m *testing.M) { acctest.Main(m) }` (or `acctest.MainWithFakeSetup(m, setup)` for fake-only settings such as a poll interval). A managed resource needs at least:
   - `TestAcc<Type>_basic`: create, check attributes with `statecheck` and the identity, expect an empty plan;
   - `TestAcc<Type>_update`: each in-place attribute (update) and each force-new one (replace);
   - `TestAcc<Type>_import`: `ImportCommandWithID`, `ImportBlockWithID`, `ImportBlockWithResourceIdentity`, and the natural key if any;
   - `TestAcc<Type>_generateConfig`;
   - `TestAcc<Type>_disappears`: delete in the fake (`acctest.Fake().Delete`), expect a create;
   - read-back failures for Create and Update with `acctest.Fake().FailNext` or `FailAfter`.

   Test data sources by ID and natural key, list resources with `querycheck`, and actions via `action_trigger` and the fake's recorded requests. Gate with `tfversion.SkipBelow` (identity 1.12, ephemeral 1.10) or `acctest.ActionsAndListsChecks()` (1.14, not OpenTofu). Fake-only tests call `acctest.SkipIfReal` with the reason.
3. **Implement** it and wire it into `exports.go`.
4. **Examples:** `resources/resend_<type>/` (`resource.tf`, `import.sh`, `import-by-string-id.tf`, `import-by-identity.tf`), `data-sources/resend_<type>/data-source.tf`, `list-resources/resend_<type>/list-resource.tfquery.hcl`, `actions/resend_<type>/action.tf`, all under `examples/`.
5. **Sweeper:** if real-API tests create the object, register one with `acctest.AddSweeper` in `main_test.go`, deleting only names starting with `acctest.NamePrefix` (`tfacc-`). Name test objects with `acctest.RandomName`.
6. **Registry subcategory:** the fallback templates in `templates/` (`resources.md.tmpl` and friends) map the type name's first word to a subcategory. A new area needs a line there or `make docs` fails; a page with its own template sets `subcategory` itself.
7. **Docs:** run `make docs`, read the page, and add a template under `templates/` if it needs more than the schema.

## Fake server fidelity

CI tests against the fake; the real API runs only when the maintainer starts `acceptance-real.yml`. So the fake must behave like Resend:

- real response shapes and field names (per the SDK structs and API reference), including fields present but null;
- Resend's normalisation, such as lower-casing emails and addresses;
- create-only fields never returned on GET or list (an API key's `token`), and fields only GET returns (a webhook's `signing_secret`);
- error codes and bodies (`{"statusCode", "name", "message"}`): 404 missing, 409 duplicate, 422 invalid;
- cursor pagination with `limit`, `after` and `before`, including the 422 for invalid combinations;
- rate limiting with `retry-after`, and quota errors;
- update and delete rules, such as broadcasts changeable only as drafts.

Where the docs leave a behaviour open, model the likeliest reading, and note the assumption in the handler's comment so it can be checked against the real API. Never make the fake more lenient than Resend to pass a test.

## Running tests

You need Go (per `go.mod`; dev tools run with `go tool`) and Terraform 1.14+ on `PATH` (older versions skip tests for features they lack).

`make build`, `test`, `lint`, `fmt`, `docs` and `testacc` (against the fake) do what they say. `make validate-examples` runs `terraform fmt -check` and `terraform validate` on every scenario against a local build; `make testacc-real` and `make sweep` use the real API (below). For one test: `TF_ACC=1 go test ./internal/services/topic/ -run 'TestAccTopic_' -count=1`.

Acceptance tests use the in-process fake unless `RESEND_ACC_REAL=1` is set, even when `RESEND_API_KEY` is exported; against the fake the harness ignores your key, base URL, `RESEND_REQUESTS_PER_SECOND` and `RESEND_MAX_RETRIES`.

With OpenTofu: `TF_ACC_TERRAFORM_PATH=$(command -v tofu) TF_ACC_PROVIDER_HOST=registry.opentofu.org make testacc` (without the host, OpenTofu rejects the provider address).

**Real API.** Set `RESEND_API_KEY` (a full-access key for a test team) and `RESEND_TEST_DOMAIN` (a subdomain you control), then `make testacc-real`, which sets `RESEND_ACC_REAL=1` (as does `make sweep`; set it yourself to run one test against the real API). Tests that need a domain skip without `RESEND_TEST_DOMAIN`, and verification tests need its records published. Tests that inject failures, edit objects behind Terraform's back or send email run only against the fake and say so when skipped. Test objects are named `tfacc-…`; `make sweep` deletes only those, never `RESEND_TEST_DOMAIN`.

**Fuzzing.** The base URL, rate-limit responses and automation steps have fuzz tests, in `fuzz_test.go` beside the code. Run one for longer after changing that code:

```shell
go test -run '^$' -fuzz '^FuzzCanonicalSteps$' -fuzztime 1m ./internal/services/automation
```

If it finds a failure, Go saves the input under the package's `testdata/fuzz/`. Commit that file with the fix, so it becomes a regression test. A new fuzz test also needs a line in `fuzz.yml`, which runs each one for a minute on pull requests and weekly.

**CI** (`test.yml`, on pushes and pull requests) runs the lint and vet checks, govulncheck, unit tests, a `docs/` freshness check, `make validate-examples`, and `make testacc` on Terraform 1.10, 1.14 and latest and the latest OpenTofu. Dependency review fails a pull request that adds a dependency with a known high or critical vulnerability.

Secret scanning with push protection blocks pushes containing recognised secrets, including Resend API keys; use placeholders like `re_xxxxxxxx`.

## Trying your change in Terraform

Run `make install` (it writes to `$(go env GOBIN)`, or `$(go env GOPATH)/bin`), then add a `dev_overrides` block to `~/.terraformrc` (`%APPDATA%\terraform.rc` on Windows):

```hcl
provider_installation {
  dev_overrides {
    "registry.terraform.io/mattoddie/resend" = "/home/you/go/bin"
  }
  direct {}
}
```

Terraform now uses your build (and warns so) without `terraform init` for this provider; re-run `make install` after each change and remove the block when done.

OpenTofu reads the same block from `~/.tofurc` (`%APPDATA%\tofu.rc`), with the address `registry.opentofu.org/mattoddie/resend`.

## Debugging

```shell
TF_LOG_PROVIDER=DEBUG TF_LOG_PATH=terraform.log terraform apply
```

At `DEBUG` the provider logs each retried request: method, path, attempt, wait and reason. It never logs headers or bodies, but paths can contain IDs and contact or inbox email addresses. `TRACE` adds the Plugin Framework's RPC logs, which include configuration values. Check a log before sharing it.

To use a debugger, build without optimisations and run under [Delve](https://github.com/go-delve/delve) with `-debug`:

```shell
go build -gcflags="all=-N -l" -o terraform-provider-resend .
dlv exec --headless --listen=:2345 --accept-multiclient --continue ./terraform-provider-resend -- -debug
```

Attach your editor to port 2345. The provider prints a `TF_REATTACH_PROVIDERS=...` line; export it where you run Terraform so Terraform uses the running process. Acceptance tests run in-process, so `TF_ACC=1 dlv test ./internal/services/<area>/ -- -test.run TestAcc...` also works.

## Documentation

`docs/` is generated by [tfplugindocs](https://github.com/hashicorp/terraform-plugin-docs) from the schema, `templates/` and `examples/`. **Never edit `docs/` by hand**: change the description, template or example, run `make docs` and commit the result. CI fails if `docs/` differs from the generator's output.

- Guides are in `templates/guides/`, the overview in `templates/index.md.tmpl`.
- Embed examples with `{{ tffile "examples/..." }}` rather than copying code.
- Complete configurations go in `examples/scenarios/<name>/`, checked by `make validate-examples`.
- Write for users: what happens, with the values and errors they will see.

## Commits and pull requests

Commit messages and PR titles follow [Conventional Commits](https://www.conventionalcommits.org/): `type(scope): description`, imperative, at most 72 characters, for example `fix(webhook): keep the secret after a failed rotation`. Types: `feat`, `fix`, `docs`, `test`, `refactor`, `build`, `ci`; the scope is the area package. The body says why. Pull requests are squash-merged, so the title becomes the commit on `main`.

User-visible changes add a line under `## Unreleased` in [CHANGELOG.md](CHANGELOG.md), in their area's section (`### Provider` for configuration and transport), saying what changed for the user. Tests, CI and refactoring need none.

Before opening a PR, run `make build test lint docs testacc validate-examples` and check `git diff docs/` is clean.

New dependencies need discussion first: the provider uses only HashiCorp's plugin modules, the Resend SDK and the standard library.

Contributions are licensed under the [Mozilla Public License 2.0](LICENSE).

## Releasing

For maintainers. In `CHANGELOG.md`, rename `## Unreleased` to `## X.Y.Z (YYYY-MM-DD)` and merge that to `main`, then push a `vX.Y.Z` tag. `release.yml` checks the tagged commit is on `main`, then runs a checksum-pinned GoReleaser, which builds, signs (with the `GPG_PRIVATE_KEY` and, if the key has one, `PASSPHRASE` secrets of the `release` environment, which only `v*` tags can use) and publishes the GitHub release, and the Registry picks it up from there. It then attests the build provenance and attaches it to the release as `*_provenance.intoto.jsonl`. To upgrade GoReleaser, change its version and SHA-256 together in `release.yml`. Paste the version's changelog section into the release notes.
