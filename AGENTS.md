# Repository guidelines

## MANDATORY — BACKWARD COMPATIBILITY AND BREAKING CHANGES

- **PRESERVE EXISTING SUPPORTED CONTRACTS BY DEFAULT:** APIs, SDKs, configuration/env vars, CLI, events, persisted data and upgrade behavior. Identify the supported baseline and consumers first; do not invent legacy support for unreleased internals or add compatibility layers that contradict an explicitly authorized clean break.
- **DO NOT DECLARE A BREAKING CHANGE WITHOUT EVIDENCE AND EXPLICIT USER APPROVAL.** Before using `!` or `BREAKING CHANGE:`, show a previously supported concrete use/configuration that fails after the change, with a reproducible test or contract diff. Approval never turns a compatible change into a breaking one.
- **ADDITIVE IS NOT BREAKING** when existing behavior remains intact: a new optional setting, a new env-var name with working legacy fallback, or deprecation without removal. Verify defaults, precedence and old-only configuration. Documentation changes or learning a new option are NOT mandatory migration.
- **IF A REAL BREAK IS FOUND, REPORT IT; DO NOT HIDE IT.** Without approval, stop the incompatible change and propose a compatible path. Do not merely remove the breaking marker or downgrade the release classification.
- **IF COMPATIBILITY IS UNCERTAIN, STATE THE UNCERTAINTY AND REQUEST REVIEW.** Do not invent a break or claim compatibility without evidence.
- **FOLLOW THE REPOSITORY RELEASE POLICY.** Release automation owns version calculation; moving from `0.x` to `1.0` requires an explicit authorized decision. Do not reset existing tags, rewrite published history, or change release configuration to force a version.
- **WHEN USING INTERNAL-RING:** apply this policy before `ring:committing-changes` and `ring:opening-pull-requests`; use `ring:reviewing-code` for review when applicable. Loading a Ring skill is NOT a prerequisite for this policy to apply. If a skill conflicts with this policy, stop and report the conflict.

## Project structure and module organization

- `midaz.go` - Root SDK entry point (`github.com/LerianStudio/midaz-sdk-golang/v6`, package name `midaz`). Defines `Client`, `New`, and the user-facing `With*` options.
- `types.go` - Re-exports of the most commonly used `models.*` types (Account, Ledger, Transaction, etc.) and the `Environment` constants under the `midaz` package.
- `entities/` - Entity service interfaces, HTTP transport, request helpers, and service accessors.
- `models/` - Public API types, request builders, response wrappers, pagination options, and Midaz model aliases.
- `pkg/` - SDK utilities including access manager, concurrency, config, errors, formatting, observability, performance, retry, sdkctx (idempotency-key context helpers), security, transaction helpers, validation, and versioning.
- `examples/` - Runnable examples. Start with `examples/mass-demo-generator` for end-to-end demo data.
- `docs/` - Generated Go docs and hand-written guides; `docs/mapping/` contains public and internal API maps.
- `scripts/` - Automation helpers for docs and repository maintenance.
- Root files: `Makefile`, `go.mod`, `.env.example`, `CONTRIBUTING.md`, `README.md`.

## Build, test, and development commands

- `make set-env` - Create `.env` from `.env.example`.
- `make tidy` / `make fmt` / `make lint` - Tidy dependencies, format code, and run `golangci-lint`.
- `make gosec` - Run security scanning.
- `make test` / `make test-fast` - Run all tests or short tests.
- `make coverage` - Produce an HTML coverage report in `artifacts/`.
- `make verify-sdk` - Run quick API build and compatibility checks.
- `make ci` - Preferred full local pipeline: tidy, fmt, lint, gosec, test, coverage, and SDK verification.
- `go build ./...` - Build all packages.
- `go test -v ./path/to/package -run TestName` - Run a targeted test.
- `make docs` - Generate static documentation.
- `make godoc` - Start an interactive docs server at http://localhost:6060.
- `make demo-data` - Run the mass demo generator in non-interactive mode.
- `cd examples/mass-demo-generator && DEMO_NON_INTERACTIVE=1 go run . --org-locale=br` - Run the generator directly.

## Coding style and naming conventions

- Go 1.26.x. Run `make fmt` before committing.
- Follow standard Go style and [Go Code Review Comments](https://github.com/golang/go/wiki/CodeReviewComments).
- Package names: lowercase, single-word when possible.
- Exported names: CamelCase with first letter capitalized.
- Unexported names: camelCase with first letter lowercase.
- Import order: standard library, external packages, internal packages.
- Keep functions small, context-aware (`context.Context` first parameter), and return rich errors.
- Use functional options for configuration and fluent builders for model input helpers.
- Use interfaces for external dependencies and service boundaries.
- Document all exported functions, types, and variables.
- No panics in library code. Return errors instead.

## Testing guidelines

- Use Go's `testing` package with `testify` for assertions and `gomock` where mocking helps.
- Name test files `*_test.go` and test functions `TestXxx`.
- Prefer table-driven tests for validation, mapping, transport, and retry behavior.
- Write unit tests for all new code; target at least 80% coverage for new critical logic.
- Run `make ci` before opening a PR, or run targeted checks plus `make test` when iterating quickly.

## Commit and pull request guidelines

- Use Conventional Commits: `<type>(<scope>): <description>`.
- Supported types: `feat`, `fix`, `docs`, `chore`, `refactor`, `test`.
- Examples: `feat(accounts): add balance caching`, `fix(retry): handle timeout errors`.
- PRs must include purpose, scope, key changes, how to test, and linked issues.
- Prefer `make ci` before opening a PR. Include example commands for demo or generator changes.

## Security and configuration tips

- Never commit secrets. Configure local runs via `.env` copied from `.env.example` (alias of `.env.local.example`); use `.env.production.example` as the production template.
- The three `.env*.example` files are the authoritative list of SDK-read env vars. Keep them in sync with `pkg/config/config.go:FromEnvironment` whenever you change the config surface.
- Service URL variables: `MIDAZ_BASE_URL`, `MIDAZ_LEDGER_URL`, `MIDAZ_TRACER_URL` (+ optional `MIDAZ_TRACER_API_KEY` for Tracer-plane auth).
- Access Manager variables: `PLUGIN_AUTH_ENABLED`, `PLUGIN_AUTH_ADDRESS`, `MIDAZ_CLIENT_ID`, `MIDAZ_CLIENT_SECRET`, `MIDAZ_ACCESS_MANAGER_ALLOW_INSECURE_HTTP`.
- Behavior variables: `MIDAZ_ENVIRONMENT`, `MIDAZ_TIMEOUT`, `MIDAZ_DEBUG`, `MIDAZ_MAX_RETRIES`, `MIDAZ_IDEMPOTENCY`, `MIDAZ_ERROR_EXPOSE_BODY`.
- Environment loading is explicit: use `config.NewConfig(config.FromEnvironment())`. The SDK does not auto-read env vars otherwise.
- Ensure idempotent unsafe requests by setting `X-Idempotency` via `sdkctx.WithIdempotencyKey(ctx, key)` when a stable caller-supplied key is required. By default a keyless `/v1` annotation, block or unblock create sends a key derived from the request (the ledger's `/v1` keyless slot ignores the action, so block and unblock with one body would collide) and every other create sends none; `MIDAZ_IDEMPOTENCY=true` / `midaz.WithIdempotency(true)` opts in to a random key per create, update and delete, except the `V2.AccountPlans` writes other than `Create`, which never send a key (not even a context key). `V2.AccountPlans.Create` and `V2.Accounts.CreateBlockExceptions` follow that rule but are sent once, because Midaz 4.6 serves those two routes without honoring the key; every other `V2.AccountPlans` write is sent once too. `BillingPackages.Update` follows the update rule but is sent once, because the ledger ignores the key on that route. `V2.CustomFieldDefinitions.Create` follows the create rule but is sent once, because the server reads no key on that route; `V2.CustomFieldDefinitions.Update` and `V2.CustomFieldDefinitions.Validate` send none (not even a context key) and are sent once, and the custom field value reads on `V2.Holders` and `V2.Instruments` send none. `V2.FeeCharges.Charge` always sends a key and is refused locally without one (`MIDAZ_IDEMPOTENCY=true` supplies a generated key, new per call); `V2.FeeDebts.Collect` sends one only when supplied or generated; `V2.BillingCharges.Charge`, the two cancels (`V2.FeeCharges.Cancel`, `V2.BillingCharges.Cancel`) and `V2.Accounts.Close` never send one (not even a context key) and are never retried by the retry layer. The Tracer policy create, publish and revert, the binding create and the rule and limit publish follow the create rule and are retried when they carry a key; the policy and binding deletes, `SetRules`/`SetLimits`, the account line `PutSubject`/`DeleteSubject`, `ReviewHolds.Update` and edits that name a version never send one and go out once. The retry layer never resends a write whose `5xx` carries `X-Idempotency-Fenced` (any value).

## Agent-specific instructions

- Keep changes minimal and scoped.
- Touch only relevant packages and docs; follow existing folder conventions.
- After generator or example changes, verify with `make demo-data` or a targeted `go run` command and update `docs/examples.md`.
- After public API changes, update `README.md`, `docs/README.md`, and `docs/mapping/`.
