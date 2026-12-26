# Midaz Go SDK architecture

This document explains how the current Midaz Go SDK is organized, how requests move through the SDK, and which extension points are available. It focuses on the implemented codebase, not planned architecture.

The SDK is an idiomatic Go client for Midaz Ledger and CRM APIs. The root module is `github.com/LerianStudio/midaz-sdk-golang/v6`, and the root package name is `midaz` in `midaz.go`.

## Architecture at a glance

The SDK uses a layered request path:

```text
Application code
  -> midaz.Client
  -> config.Config
  -> entities.Entity
  -> concrete accessor facades (c.V1.*, c.V2.*, c.Rules, ...)
  -> generated plane clients (internal/genledger, internal/gentracer)
  -> Midaz Ledger plane / Midaz Tracer plane
```

```mermaid
flowchart LR
    App[Application code] --> Client[midaz.Client]
    Client --> Config[config.Config]
    Client --> Entity[entities.Entity]

    Config --> Entity
    Entity --> Groups[Version groups: V1, V2, flat Tracer]
    Groups --> Facades[Concrete accessor facades]
    Facades --> GenLedger[internal/genledger]
    Facades --> GenTracer[internal/gentracer]

    GenLedger --> Ledger[Midaz Ledger plane]
    GenTracer --> Tracer[Midaz Tracer plane]
    Entity --> Access[Access Manager token endpoint]

    Client --> Obs[observability.Provider]
    Facades --> Obs
```

There is no CRM plane in this picture, and no leg through `entities.HTTPClient`.
Midaz folded the CRM resources into the Ledger and serves them on /v2 only, and
every accessor now reaches its plane through a generated client — see
[Two-plane architecture](#two-plane-architecture).

The major layers are:

- **Root client layer**: Owns top-level configuration, context, observability, retry settings, and service initialization.
- **Config layer**: Resolves URLs, HTTP client settings, retry settings, Access Manager settings, idempotency, and environment-based options.
- **Entity layer**: Exposes the Ledger accessors through the version group that serves them (`c.V1`, `c.V2`) and the Tracer accessors flat on the client.
- **Accessor facades**: Concrete unexported `*xFacade` structs. They validate inputs, call one generated plane operation, and map the raw response into SDK models.
- **HTTP layer**: Handles JSON encoding, request construction, headers, authorization, retries, idempotency, response decoding, error mapping, and trace propagation.
- **Model layer**: Provides public request and response types, fluent builders, list options, list responses, aliases, and validation helpers.
- **Utility packages**: Provide configuration, structured errors, observability, retry, pagination, validation, security, formatting, concurrency, generation, and transaction helpers.

## Project structure

```text
.
├── midaz.go
├── entities/
├── models/
├── pkg/
├── examples/
├── docs/
├── scripts/
├── Makefile
├── go.mod
└── .env.example
```

| Path | Purpose |
| --- | --- |
| `midaz.go` | Root SDK entry point. Defines package `midaz`, `Client`, `New`, client options, service initialization, observability access, shutdown, and small model constructors. |
| `entities/` | Entity service interfaces, private HTTP-backed implementations, entity factory, request context helpers, URL builders, and transport helpers. |
| `models/` | Public SDK types, request inputs, fluent builders, list responses, pagination options, CRM models, transaction models, and Midaz model aliases. |
| `pkg/config/` | SDK configuration, service URL resolution, environment reading, HTTP client setup, Access Manager config, retry defaults, and idempotency flags. |
| `pkg/auth/` | Access Manager client-credentials token request support. |
| `pkg/errors/` | Structured SDK error type, categories, codes, constructors, and helper checkers. |
| `pkg/observability/` | OpenTelemetry provider abstraction, tracing, metrics, logging, context propagation, and HTTP helpers. |
| `pkg/retry/` | Retry options, retry engine, HTTP retry helpers, exponential backoff, jitter, and retryable status/error matching. |
| `pkg/security/` | Outbound request validation and related safety checks. |
| `pkg/validation/` | Validation helpers and field-level validation structures. |
| `pkg/concurrent/` | Worker pool, batching, and rate-limit utilities. |
| `pkg/transaction/` | Transaction batching and transaction helper workflows. |
| `pkg/generator/`, `pkg/data/`, `pkg/integrity/`, `pkg/stats/` | Demo data, transaction generation, integrity checks, and statistics helpers used by examples and tooling. |
| `examples/` | Runnable examples for configuration, Access Manager, tracing, retries, validation, concurrency, and end-to-end workflows. |
| `docs/` | Hand-written guides and generated Go documentation. |

The module currently declares Go `1.26.0` in `go.mod`.

## Client lifecycle

You create a client with `midaz.New(...)`. The constructor starts with default settings, applies options in order, validates configuration, and initializes services.

```go
cfg, err := config.NewConfig(config.FromEnvironment())
if err != nil {
    return err
}

c, err := midaz.New(
    midaz.WithConfig(cfg),
    midaz.WithAnonymous(),
)
if err != nil {
    return err
}
defer c.Shutdown(context.Background())
```

`midaz.New(...)` initializes entity services when configuration validates. Pass `midaz.WithAccessManager(...)` for production-shaped OAuth or `midaz.WithAnonymous()` for auth-less local stacks.

The initialization path is:

1. `midaz.New` creates a `Client` with default background context, disabled default observability provider, and `config.DefaultConfig()`.
2. Client options update the `Client` and its config.
3. `setupEntity()` reads service URLs, attaches observability, creates the entity layer, and configures debug, user-agent, retry, idempotency, error-body exposure, logging, and slow-call behavior on the shared entity HTTP client.
4. `entities.NewEntityWithConfig(...)` delegates to `entities.NewEntityWithConfigContext(context.Background(), config)`. `NewEntityWithConfigContext(...)` uses the supplied context for construction-time I/O, including the initial Access Manager token exchange.
5. `entities.Entity.initServices()` creates all private service implementations with one shared `*entities.HTTPClient`. Every service sees the same auth-token cache, token-refresh singleflight group, retry policy, observability provider, logger, debug flag, user agent, and idempotency settings.

## Configuration

The SDK has two configuration entry points:

- `config.DefaultConfig()` for internal defaults before client options are applied.
- `config.NewConfig(...)` for validated application configuration.

Default config values include:

| Setting | Default |
| --- | --- |
| Environment | `local` |
| Timeout | `60s` |
| User agent | from `pkg/version.UserAgent()` |
| Max retries | `3` |
| Retry wait minimum | `1s` at the config layer |
| Retry wait maximum | `30s` at the config layer |
| Retries enabled | `true` |
| Idempotency enabled | `false` |
| Local Ledger base URL | `http://localhost:3002` |
| Local Tracer base URL | `http://localhost:4020/v1` (the SDK stamps `/v1` onto a bare base) |

The HTTP retry engine has its own default options in `pkg/retry`:

| Retry option | Default |
| --- | --- |
| Max retries | `3` |
| Initial delay | `100ms` |
| Max delay | `10s` |
| Backoff factor | `2.0` |
| Jitter factor | `0.25` |

When you configure the root client with `midaz.WithRetryOptions(retry.Option...)`, `setupEntity()` applies the resolved options to the entity HTTP client. Config-derived seeds (`MaxRetries`, `RetryWaitMin`, `RetryWaitMax`) run first; user-supplied options run afterward and the last write wins.

## Environment variables

The SDK does not load `.env` files by itself.

`config.FromEnvironment()` reads values from the current process environment only. If you want to use a `.env` file, load it before creating the SDK config, or use shell exports, Docker environment variables, or your process manager.

```go
cfg, err := config.NewConfig(config.FromEnvironment())
if err != nil {
    return err
}
```

Supported environment variables read by `config.FromEnvironment()` are:

| Variable | Behavior |
| --- | --- |
| `MIDAZ_ENVIRONMENT` | Sets `local`, `development`, or `production`. |
| `PLUGIN_AUTH_ENABLED` | Enables Access Manager token fetching when set to `true`. |
| `PLUGIN_AUTH_ADDRESS` | Sets the Access Manager base address. |
| `MIDAZ_CLIENT_ID` | Sets the Access Manager client ID. |
| `MIDAZ_CLIENT_SECRET` | Sets the Access Manager client secret. |
| `MIDAZ_BASE_URL` | Sets a shared base URL. The SDK derives the Ledger and Tracer plane URLs from it. |
| `MIDAZ_LEDGER_URL` | Overrides the Ledger plane URL. Must be bare — a `/v1` or `/v2` suffix is rejected at construction. |
| `MIDAZ_TRACER_URL` | Overrides the Tracer plane URL. Carries `/v1`; the SDK stamps it when absent. |
| `MIDAZ_TRACER_API_KEY` | Sets an `X-API-Key` for the Tracer plane. When unset, the Tracer shares the Ledger Bearer token. |
| `MIDAZ_TIMEOUT` | Sets HTTP timeout in seconds. |
| `MIDAZ_DEBUG` | Enables debug mode when set to `true`. |
| `MIDAZ_MAX_RETRIES` | Sets maximum retry attempts. |
| `MIDAZ_IDEMPOTENCY` | Enables or disables automatic idempotency behavior when set. |
| `MIDAZ_ERROR_EXPOSE_BODY` | Enables raw upstream error-body attachment when set to `true`. |
| `MIDAZ_ACCESS_MANAGER_ALLOW_INSECURE_HTTP` | Allows plain `http://` Access Manager URLs for non-loopback hosts outside production when explicitly set to `true`. |

The current config reader does not read `MIDAZ_RETRY_WAIT_MIN`, `MIDAZ_RETRY_WAIT_MAX`, `MIDAZ_OTEL_ENDPOINT`, or `MIDAZ_LOG_LEVEL`. Configure retry timing and observability programmatically when you need those settings.

## Service URL resolution

The config package uses three service names internally:

| Service name | Purpose |
| --- | --- |
| `onboarding` | The **whole Ledger plane**, on both server versions — every ledger resource routes over it. Resolved from `Config.LedgerURL`. The name is the last survivor of the pre-two-plane service naming and is a rename candidate; it now labels a plane, not a service. |
| `tracer` | The **Tracer plane** — rules, limits, validations, reservations, audit events. Resolved from `Config.TracerURL`. |

There are exactly two keys. The `transaction` and `crm` keys are gone:
`transaction` was a phantom that config validation required and nothing read,
and `crm` went with the alias service when Midaz folded those resources into the
ledger surface. Neither ever existed as an environment variable.

For local defaults:

- Ledger API uses `http://localhost:3002` — **no version segment.** The server
  carries the version in each operation path (`/v1/organizations`,
  `/v2/organizations`), so one bare base reaches both surfaces. A `/v1` or `/v2`
  suffix here is rejected at construction rather than silently producing
  `/v1/v1/...`.
- Tracer API uses `http://localhost:4020/v1` — the Tracer mounts its
  (unversioned) paths under `/v1`, so its base keeps the segment.

That asymmetry is why the two planes' base URLs look different, and why
`midaz.WithBaseURL(...)` re-shapes the Tracer copy when it fans one origin out
to both.

`midaz.WithBaseURL(...)` derives service URLs from a shared base:

- Ledger services use port `3002` for localhost without an explicit port.
- Tracer uses port `4020` for localhost without an explicit port.
- The two planes version themselves differently, and the SDK follows each plane's contract. Ledger paths carry the version (`/v1/organizations`, `/v2/organizations`), so the Ledger base URL stays bare and a `/v1` or `/v2` suffix on it is rejected at construction. Tracer paths are unversioned, so the SDK stamps `/v1` onto the Tracer base URL when it is absent.

## Entity services

The root client exposes entity services after `midaz.New(...)` validates configuration and initializes the entity layer.

```go
c, err := midaz.New(
    midaz.WithBaseURL("http://localhost"),
    midaz.WithAnonymous(),
)
if err != nil {
    return err
}

orgs, err := c.V2.Organizations.List(ctx, models.OrganizationsListOpts{
    PageListOpts: models.PageListOpts{Limit: 20},
})
```

Ledger accessors are grouped by the **server version that serves them**, because
Midaz serves both surfaces and did not mirror every resource across them. All of
them are backed by the single `onboarding` URL key — the version rides in each
operation path, not in the base URL.

| Service | V1 | V2 | Purpose |
| --- | --- | --- | --- |
| `Organizations` | yes | yes | Manage organizations. |
| `Ledgers` | yes | yes | Manage ledgers inside organizations, plus ledger settings. |
| `Accounts` | yes | yes | Manage accounts. On V1 only, also the account-scoped balance and operation reads. |
| `AccountTypes` | yes | yes | Manage account types. No count endpoint on either version. |
| `Assets` | yes | yes | Manage assets. |
| `AssetRates` | yes | — | Manage asset rate resources. **/v2 dropped the resource.** |
| `Balances` | yes | yes | Read and manage balance resources, including the point-in-time reads. |
| `Operations` | yes | yes | Read account-scoped operations; update transaction-scoped ones. |
| `OperationRoutes` | yes | yes | Manage operation routes. |
| `TransactionRoutes` | yes | yes | Manage transaction routes. On V2 only, links to operation routes as objects with an alias (`OperationRouteLinks`, read back in `OperationRoute.Alias`); V1 refuses them before sending. |
| `Transactions` | yes | yes | Create, list, update, commit, cancel, revert. **The two surfaces differ in shape** — see below. |
| `MetadataIndexes` | yes | yes | Manage metadata indexes. |
| `Portfolios` | yes | yes | Manage portfolios. |
| `Segments` | yes | yes | Manage segments. |
| `Holders` | — | yes | Manage holders. **Removed from /v1.** Also reads one custom field value by key and its change history. |
| `Instruments` | — | yes | The resource /v1 served as "aliases", renamed. **V2 only.** Also reads one custom field value by key and its change history. |
| `CustomFieldDefinitions` | — | yes | The CRM custom field catalog per organization and entity, a rule preview and the revision history of a definition. **V2 only.** |
| `Encryption` | — | yes | Field-encryption provisioning and status. **V2 only.** |
| `Composition` | — | yes | Create a holder and its account atomically. **V2 only.** |
| `ProtectionAudit` | — | yes | Read the protection audit trail. **V2 only.** |
| `BillingPackages` | — | yes | **V2 only, and ledger-scoped** — the billing family moved from organization to ledger scope. |
| `FeePackages` | — | yes | Same move as BillingPackages. |
| `FeeEstimates` | — | yes | Same move. |
| `BillingCalculations` | — | yes | Same move. Money-adjacent: the ledger travels only in the path — the request body carries no `ledgerId`. |

`V1` has 15 members and `V2` 30; the table does not list them all. Tracer accessors (`Rules`, `Limits`,
`Bindings`, `Validations`, `Reservations`, `AuditEvents`, `TracerDashboards`, `Policies`) are **not**
version-grouped: the Tracer serves one surface and carries its version in its
base URL, so they stay flat on the client, backed by the `tracer` URL key.

`Transactions` is the family whose surfaces differ in contract, not just path:
the four /v1 creation styles (json, inflow, outflow, annotation) nest a `send`
envelope and have no /v2 twin, while /v2 creates at the top level
(`POST /v2/transactions/direct`) with a flat body whose scope travels per leg.
`V2.Transactions` answers with `models.TransactionV2`, which drops four /v1
fields and carries two /v1 dropped. A `direct` or `hold` whose legs span more
than one ledger goes through `CreateDirectCrossLedger` /
`CreateHoldCrossLedger`, which answer with
`models.CrossLedgerTransactionGroupV2`. A /v2 revert can carry a body (Midaz
4.7.0+): `RevertWithInput` sends the filled fields of
`models.RevertTransactionV2Input` (the description of the reverse and a
single-use account-block exception), and `RevertWithDescription` is its
description-only shortcut. Like `Revert`, it stamps `X-Idempotency` only from
`sdkctx.WithIdempotencyKey` and is not retried without a key.

**Every** service field is a concrete unexported `*xFacade` struct over a
generated plane client. There are no interface-backed services left:
`balancesEntity` and `operationsEntity` were migrated onto the generated client,
and `aliasesEntity` was deleted outright — the server serves no alias route at
any version. `entities.HTTPClient` no longer carries request traffic; it
survives only because `(*Entity).GetEntityHTTPClient` hands it to callers for
debug / user-agent / retry tuning.

## Two-plane architecture

The v4 remodel routes most traffic through two generated, typed plane clients instead of the single legacy transport. This is the current backbone of the SDK.

- `internal/genledger` — the Ledger plane client (oapi-codegen `ClientWithResponses`). Serves **every** ledger resource on **both** server versions: the operation ids carry the version (`listOrganizations` for /v1, `listOrganizationsV2` for /v2), which is what lets one client and one bare base URL reach both surfaces. Backed by the `onboarding` service URL.
- `internal/gentracer` — the Tracer plane client (oapi-codegen `ClientWithResponses`). Serves rules, limits, validations (including the reservations of a validation), the legacy reservation routes, and audit-event resources. Backed by the `tracer` service URL, which falls back to `onboarding` when unset.

`entities.PlaneClients` (`entities/plane_clients.go`) holds both clients, assembled once during entity construction by `buildPlaneClients(...)`:

```go
type PlaneClients struct {
    Ledger *genledger.ClientWithResponses
    Tracer *gentracer.ClientWithResponses
}
```

Each plane client wraps the shared pooled transport in an auth round tripper, then a retry round tripper. With Access Manager enabled, Ledger and Tracer use Bearer authentication unless a Tracer API key selects `X-API-Key` on that plane. On a Bearer 401 the auth transport refreshes the credential and replays a rewindable request once if the refresh succeeds.

If the refresh fails transiently (Access Manager `408`, `425`, `429`, `500`, `502`, `503`, `504` or no answer), the auth transport returns the token error instead of the 401 and no cause is attached. If it is refused for good, its cause travels with that attempt's 401 through retry evaluation. Only the final response reaches the facade decoder. The decoder classifies the resource error and makes its associated cause available through `sdkerrors.TokenRefreshCause`. A successful later attempt discards the earlier diagnostic. If the facade returns a body-read error, that error takes precedence.

The public SDK surface stays hand-written. The `entities/*_facade.go` files (for example `holders_facade.go`, `accountsFacade`, `rulesFacade`) wrap the generated `ClientWithResponses`, layering `models.*` inputs/outputs, `*errors.Error` normalization from RFC 9457 problem-json envelopes, and pagination helpers on top. The facades never expose generated types; the only way to reach them is `Entity.Planes()`, an escape hatch outside the compatibility promise.

Two categories of facade sit on the plane clients:

1. **Every** ledger-plane resource in the table above routes over a `genledger` facade, on both surfaces. Nothing is left on `entities.HTTPClient`: balances and operations were migrated onto the generated client, and the alias service was deleted (no server route at any version). No facade reads through a generated `*WithResponse` parser either — every call goes through the raw response plus a shared decode helper, which is what keeps a gateway's 403 or 404 from being destroyed by a failed unmarshal of an empty body. A structural test enforces both properties.
2. Nineteen additional plane-native accessors are additive — new public surface with no legacy counterpart:

**Tracer plane (flat — not organization/ledger-scoped):**

- `Rules` — rule definitions and lifecycle (create/get/update/delete, activate/deactivate/draft, publish and version history, list trio).
- `Limits` — limit definitions, lifecycle, publish and version history, and point-in-time usage (`GetUsage`).
- `Bindings` — attach a policy to a ledger with one instruction per control (Midaz 4.7.0+): create/get/update/delete, list, reorder, and the effective view per ledger scenario.
- `Validations` — evaluate a transaction against active rules/limits, read stored verdicts (with the Tracer 4.6.0 decision fields), and read the holds of a validation (`ListReservations`, Tracer 4.6.0+). Midaz 4.7.0 and later adds `Checks`/`LedgerID` on `Evaluate` (and `OrganizationID` on a Tracer that supports policies of one organization), the full-projection `EvaluateProjection` and the inconclusive-rule and policy fields of the verdict; `EvaluateRulesOnly` is deprecated.
- `Reservations` — two-phase capacity reservations, by reservation id or by transaction. **Deprecated**: the Tracer stopped serving these routes in 4.2.0; kept unchanged for older Tracers, removal planned for the 7.0 major. Use `Validations.ListReservations` to read holds.
- `AuditEvents` — read-only audit trail with a server-side hash-chain verdict (`Verify`); the SDK performs no crypto.
- `Policies` — policies (Midaz 4.7.0+): named groups of rules and limits, edited in a working set and published as revisions (create/get/list/update/delete, `SetRules`, `SetLimits`, `Publish`, `Revert`, `ListRevisions`, `GetRevision`).
- `TracerDashboards` — read-only dashboards: validation metrics, daily validation volume, top rules and flagged traffic per payment scheme of a window.
- `ApprovalSettings` — which Tracer changes need a second person (`Get`, `Update`).
- `ChangeRequests` — read the changes that wait for a second person (`Get`, `List`); deciding one has no facade.
- `ReviewHolds` — which rails hold an order a rule sends to review (`Get`, `Update`).

**Ledger-plane extensions (organization-scoped; some also ledger/holder-scoped):**

- `ProtectionAudit` — protection (envelope-encryption) audit trail; a `404` means the feature is disabled for the deployment.
- `Encryption` — envelope-encryption provisioning (`Provision`, `GetProvisioningStatus`).
- `Instruments` — CRM instruments under a holder, plus the holder's accounts.
- `CustomFieldDefinitions` — the CRM custom field catalog of an organization per entity (holder, instrument): list, create, get, update, rule preview and revision history. The value of a field is read through `Holders` and `Instruments` (`GetCustomFieldValue`, `ListCustomFieldValueChanges` and its iterators). Create follows the create rule for `X-Idempotency`, Update and Validate send none, and the three are sent once; the histories are cursor-paginated, oldest first.
- `Composition` — opens a holder-owned account and, when instrument fields are present, its instrument in one call.
- `FeePackages` — ledger-scoped, page-mode fee package CRUD; packages carry an optional `Rounding` (Midaz 4.6.0+) and the listings send `SortDirection` as `sort_order`. An update clears the description with `UpdatePackageInput.WithoutDescription` (`ClearDescription`, sent as `"description": null`, Midaz 4.7.0+), refused locally together with `WithDescription`.
- `FeeEstimates` — dry-run fee estimation (`EstimateFee`).
- `BillingPackages` — ledger-scoped, page-mode billing package CRUD; packages carry `Timezone` and, on maintenance packages, `Accounting` (Midaz 4.6.0+; the timezone is fixed at creation, accounting can be changed from 4.9.0), and the listings send `SortDirection` as `sort_order`.
- `BillingCalculations` — period billing calculation (`CalculateBilling`); each result carries its package's `Timezone` (Midaz 4.6.0+).

These accessors are nil when the entity was constructed without plane clients. See [docs/mapping/external_apis.md](./mapping/external_apis.md) for the full method signatures.

## Conceptual resource hierarchy

The SDK does not define a database schema. The following hierarchy is conceptual and describes how SDK methods scope requests.

```mermaid
flowchart TD
    Org[Organization] --> Ledger[Ledger]
    Ledger --> Account[Account]
    Ledger --> Asset[Asset]
    Ledger --> Portfolio[Portfolio]
    Ledger --> Segment[Segment]
    Ledger --> Transaction[Transaction]
    Transaction --> Operation[Operation]
    Ledger --> Balance[Balance]
    Ledger --> TransactionRoute[Transaction route]
    Ledger --> OperationRoute[Operation route]
    Org --> Holder[CRM holder]
    Holder --> Alias[CRM alias]
```

Use the model types in `models/` as the source of truth for SDK request and response fields. Avoid treating conceptual diagrams as field-level ER diagrams.

## Request lifecycle

A normal SDK request follows this path:

```mermaid
sequenceDiagram
    participant App as Application
    participant Client as midaz.Client
    participant Entity as entities.Entity
    participant Facade as accessor facade
    participant Gen as generated plane client
    participant API as Midaz plane

    App->>Client: midaz.New(options...)
    Client->>Entity: setupEntity()
    Entity->>Facade: initServices()

    App->>Facade: c.V2.Accounts.Get(ctx, orgID, ledgerID, accountID)
    Facade->>Facade: requirePathIDs on every path value
    Facade->>Facade: opts.Validate / input.Validate via validationErr
    Facade->>Gen: GetAccountByIDV2(ctx, orgID, ledgerID, accountID)
    Gen->>Gen: format the versioned operation path
    Gen->>Gen: apply request editors (auth, idempotency, query params)
    Gen->>API: HTTP request via the auth + retry round trippers
    API-->>Gen: HTTP response
    Gen-->>Facade: raw *http.Response + body
    Facade->>Facade: decode the success body, or map RFC 9457 problem JSON
    Facade-->>App: SDK model or *errors.Error
```

The facades read the RAW response rather than a generated `*WithResponse`
parser, which is what keeps a gateway's 403 or 404 with an empty body from being
destroyed by a failed unmarshal. A structural test enforces it.

The HTTP layer adds these standard headers:

| Header | Behavior |
| --- | --- |
| `Accept: application/json` | Added to requests. |
| `Content-Type: application/json` | Added when the request has a body and no custom content type is set. |
| `User-Agent` | Uses config user agent or version default. |
| `Authorization: Bearer <token>` | Added only when an Access Manager token is available or an entity has an auth token. |
| `X-Idempotency` | Added for unsafe methods from an explicit input/header value, from context, or from automatic UUID generation when enabled. |
| `X-Organization-Id` | Never sent. It belonged to the deleted CRM alias service; every surviving CRM accessor (Holders, Instruments, Composition) carries the organization as a path segment on the Ledger plane. |

Tenant scope is derived from Access Manager/JWT claims. The SDK does not expose tenant configuration and does not send `X-Tenant-ID`.

## Access Manager authentication

Access Manager support lives in `pkg/auth`.

The SDK supports client-credentials token fetching through `midaz.WithAccessManager`:

```go
import (
    "github.com/LerianStudio/midaz-sdk-golang/v6"
)

c, err := midaz.New(
    midaz.WithEnvironment(midaz.EnvironmentProduction),
    midaz.WithAccessManager(midaz.AccessManager{
        Address:      "https://access-manager.example.com",
        ClientID:     "midaz-client",
        ClientSecret: "secret",
    }),
)
if err != nil {
    return err
}
```

`Enabled` is auto-set by `WithAccessManager`; calling the option is the opt-in. See [`docs/auth.md`](./auth.md) for the full auth surface, including environment-driven configuration via `config.FromEnvironment()`.

When Access Manager is enabled, entity construction fetches the initial token through:

```go
auth.GetTokenFromAccessManager(ctx, pluginAuth, config.GetHTTPClient())
```

`entities.NewEntityWithConfig(...)` supplies `context.Background()` to that path. `entities.NewEntityWithConfigContext(ctx, ...)` uses the caller-supplied context, and the root client setup path calls the context-aware constructor with the client context.

The token request is a `POST` to:

```text
{PLUGIN_AUTH_ADDRESS}/v1/login/oauth/access_token
```

The request payload is:

```json
{
  "grantType": "client_credentials",
  "clientId": "...",
  "clientSecret": "..."
}
```

The SDK uses the returned `accessToken` as a bearer token on entity HTTP requests.

Important boundaries:

- The SDK fetches the token during entity setup.
- The SDK caches the `accessToken`.
- The SDK does not proactively refresh tokens in the background.
- After a 401 response, the SDK reactively refetches a client-credentials token from Access Manager once before retrying the failed request.
- The SDK does not use the `refreshToken` field from the Access Manager response; refresh/refetch is based on the client-credentials token endpoint.
- The SDK does not sign individual requests.
- Tenant routing is server-side through Access Manager/JWT bearer-token claims. The SDK does not expose tenant configuration and does not send `X-Tenant-ID`.

## Errors

Most SDK operational errors use `*errors.Error` from `github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors`.

The actual error shape is:

```go
type Error struct {
    Category   ErrorCategory
    Code       ErrorCode
    APICode    string
    Title      string
    Message    string
    Operation  string
    Resource   string
    ResourceID string
    EntityType string
    Fields     []string
    Details    map[string]any
    UpstreamBody              string
    UpstreamBodyTruncated     bool
    UpstreamBodyOriginalBytes int
    StatusCode int
    Source     ErrorSource
    HTTPRequestSent      bool
    HTTPResponseReceived bool
    IdempotencyHeld      bool
    StatusCodeSource     ErrorStatusCodeSource
    RequestID  string
    Method     string
    URLHost    string
    URLPath    string
    Err        error
}
```

`*errors.Error` implements:

- `Error() string`
- `Unwrap() error`
- `Is(target error) bool`

Use the helper checkers for common branches:

```go
import sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"

account, err := c.V2.Accounts.Get(ctx, orgID, ledgerID, accountID)
if err != nil {
    switch {
    case sdkerrors.IsNotFoundError(err):
        return fmt.Errorf("account not found: %w", err)
    case sdkerrors.IsAuthenticationError(err):
        return fmt.Errorf("authentication failed: %w", err)
    case sdkerrors.IsRateLimitError(err):
        return fmt.Errorf("rate limited: %w", err)
    default:
        return fmt.Errorf("get account: %w", err)
    }
}
```

Use `errors.As` from the standard library when you need fields such as operation, resource, API code, status code, request ID, diagnostics, URL host/path, raw upstream body, or structured API details:

```go
var sdkErr *sdkerrors.Error
if stderrors.As(err, &sdkErr) {
    log.Printf(
        "category=%s code=%s operation=%s status=%d request_id=%s",
        sdkErr.Category,
        sdkErr.Code,
        sdkErr.Operation,
        sdkErr.StatusCode,
        sdkErr.RequestID,
    )
}
```

Remote API field details are preserved on `pkg/errors.Error.Fields` and `pkg/errors.Error.Details` when the API returns them. Local client-side validation helpers can also return `pkg/validation.FieldErrors`.

## Retry behavior

Retry support lives in `pkg/retry` and is applied by `entities.HTTPClient`.

The default retryable HTTP status codes are:

| Status | Meaning |
| --- | --- |
| `408` | Request timeout |
| `425` | Too early |
| `429` | Too many requests |
| `500` | Internal server error |
| `502` | Bad gateway |
| `503` | Service unavailable |
| `504` | Gateway timeout |

Default retryable network error text includes:

- `connection reset by peer`
- `connection refused`
- `timeout`
- `deadline exceeded`
- `too many requests`
- `rate limit`
- `service unavailable`

Configure retries at the client level via `pkg/retry` options:

```go
import "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry"

c, err := midaz.New(
    midaz.WithAnonymous(),
    midaz.WithRetryOptions(
        retry.WithMaxRetries(3),
        retry.WithInitialDelay(100*time.Millisecond),
        retry.WithMaxDelay(10*time.Second),
    ),
)
```

Disable retries:

```go
c, err := midaz.New(
    midaz.WithoutRetries(),
    midaz.WithAnonymous(),
)
```

You can also provide a custom retry predicate:

```go
c, err := midaz.New(
    midaz.WithCustomRetryPolicy(func(resp *http.Response, err error) bool {
        if resp != nil && resp.StatusCode == http.StatusConflict {
            return false
        }

        return err != nil
    }),
    midaz.WithAnonymous(),
)
```

The custom predicate decides whether retry processing continues for a response or error. It does not replace request construction, response decoding, or SDK error mapping.

## Idempotency behavior

The SDK is conservative about retries for unsafe HTTP methods.

Unsafe methods are:

- `POST`
- `PUT`
- `PATCH`
- `DELETE`

If an unsafe request has no `X-Idempotency` header and is not a ledger create deduped by body (transactions, holders, instruments), the HTTP layer sets the effective retry count to `0` for that request. This prevents automatic retries from duplicating state-changing operations.

You can attach an idempotency key to any request context:

```go
ctx := sdkctx.WithIdempotencyKey(context.Background(), "payment-2026-04-27-0001")

tx, err := c.V1.Transactions.CreateJSON(ctx, orgID, ledgerID, input)
```

For transaction creation, `models.CreateTransactionInput` also has an idempotency field used by the transaction service:

```go
input := models.NewCreateTransactionInput("USD", "100.00").
    WithDescription("Customer payment").
    WithSend(&models.SendInput{
        Asset: "USD",
        Value: "100.00",
        Source: &models.SourceInput{
            From: []models.FromToInput{
                {AccountAlias: customerAlias, Amount: models.AmountInput{Asset: "USD", Value: "100.00"}},
            },
        },
        Distribute: &models.DistributeInput{
            To: []models.FromToInput{
                {AccountAlias: merchantAlias, Amount: models.AmountInput{Asset: "USD", Value: "100.00"}},
            },
        },
    })

input.IdempotencyKey = "payment-2026-04-27-0001"

tx, err := c.V1.Transactions.CreateJSON(ctx, orgID, ledgerID, input)
```

Idempotency key precedence is first non-empty source wins:

1. explicit input/header value, such as `CreateTransactionInput.IdempotencyKey`,
2. context value from `sdkctx.WithIdempotencyKey(ctx, ...)`,
3. automatic UUID generation by the HTTP layer, only when opted in (`MIDAZ_IDEMPOTENCY=true`).

Automatic idempotency applies to unsafe entity HTTP requests. When opted in, the HTTP layer auto-generates a UUIDv4 `X-Idempotency` value when:

1. idempotency is enabled (default: off),
2. the method is unsafe,
3. no idempotency key is already present,
4. the request context has not opted out with `sdkctx.WithoutAutoIdempotency(ctx)`.

The HTTP layer sends only the public `X-Idempotency` header. Unsafe retries require `X-Idempotency`; caller-supplied and SDK-generated keys both satisfy this retry gate. A keyless `/v1` annotation, block or unblock create carries a key the SDK derives from the request (SHA-256 of method, path and body), because the ledger's `/v1` keyless slot ignores the action; it counts as SDK-generated. The other exception is a keyless `/v1` json, inflow or outflow create or a keyless `/v2` transaction, holder or instrument create, which the ledger dedupes by body and the SDK therefore retries.

A few writes carry a key and are still sent once: `V2.AccountPlans.Create` and `V2.Accounts.CreateBlockExceptions`, because Midaz 4.6 serves those routes without honoring the key, and `BillingPackages.Update`, because the ledger ignores the key on that route. `V2.CustomFieldDefinitions.Create` follows the create rule and is sent once too, because the server reads no key on its routes; `V2.CustomFieldDefinitions.Update` and `V2.CustomFieldDefinitions.Validate` send no key and are sent once, and the custom field value reads send none. `V2.AccountPlans.Update` is sent once without a key, also when it carries `ExpectedVersion` (Midaz 4.7.0+); a stale version, or another version of the plan created concurrently, answers 409 `0559` (`errors.IsAccountPlanVersionConflict`) with nothing written, and a manual retry after a timeout can get it although the first attempt applied, so re-read the plan first. On the generated planes, the retry layer never resends a write whose `5xx` carries `X-Idempotency-Fenced` (any value), even under `WithCustomRetryPolicy`: the server says the write may have landed.

## Observability

Observability lives in `pkg/observability`.

The public provider interface is:

```go
type Provider interface {
    Tracer() trace.Tracer
    Meter() metric.Meter
    Logger() Logger
    Shutdown(ctx context.Context) error
    IsEnabled() bool
}
```

The root client creates a disabled provider by default. You can enable or inject observability with:

```go
provider, err := observability.New(context.Background(),
    observability.WithServiceName("payments-api"),
    observability.WithServiceVersion("1.0.0"),
    observability.WithEnvironment("development"),
    observability.WithComponentEnabled(true, true, true),
    observability.WithCollectorEndpoint("localhost:4317"),
    observability.WithCollectorInsecure(true), // plaintext local collector only
)
if err != nil {
    return err
}
defer provider.Shutdown(context.Background())

c, err := midaz.New(
    midaz.WithObservabilityProvider(provider),
    midaz.WithAnonymous(),
)
```

`observability.WithCollectorEndpoint(...)` configures OTLP gRPC exporters. The scheme you pass decides the transport:

```text
https://otel-collector:4317   TLS
http://otel-collector:4317    plaintext, explicitly
otel-collector:4317           plaintext (a bare host:port is treated as plaintext)
```

**Prefix the endpoint with `https://` whenever telemetry leaves the host.** The `production` security policy refuses EVERY plaintext exporter — an explicit `http://` endpoint and a bare `host:port` alike — and provider construction returns an error. Only two things satisfy that policy: an `https://` endpoint, or a non-production environment such as `observability.WithEnvironment("development")` for a local collector.

`observability.WithCollectorInsecure(true)` remains available for local and trusted in-cluster deployments, but it cannot request TLS: a scheme-less endpoint is plaintext regardless of that flag. Use the `https://` prefix to get TLS. As a last resort the refusal can be overridden with `ALLOW_INSECURE_OTEL="<reason>"` in the environment, which should be reserved for a plaintext collector reached over an already-trusted network path.

Facade calls to Midaz (`client.V1.*`, `client.V2.*`) carry the caller's trace context from `ctx` through the global propagator; SDK HTTP spans come only from `observability.NewHTTPMiddleware` (see [configuration §2.2](./configuration.md#22-the-one-exception-withobservabilityoptions-and-withobservabilityprovider)).

Business logs are allowlisted. Safe identifiers such as `organizationId`, `ledgerId`, `assetId`, `accountId`, `transactionId`, `operationId`, `portfolioId`, `segmentId`, `balanceId`, `holderId`, `aliasId`, `routeId`, `status`, `operation`, and `event` may appear in logs and span events. Payloads, metadata, documents, names, addresses, auth headers, idempotency keys, secrets, and raw request/response bodies are not logged.

The SDK does not read `MIDAZ_OTEL_ENDPOINT` or `MIDAZ_LOG_LEVEL` in `config.FromEnvironment()`. Configure observability in code.

## Models and validation

The `models` package contains public SDK types. These types are the boundary between application code and entity services.

Common model responsibilities include:

- request input types such as `CreateOrganizationInput`, `CreateAccountInput`, and `CreateTransactionInput`
- fluent builders such as `models.NewCreateOrganizationInput(...)`
- response types such as `Organization`, `Ledger`, `Account`, `Transaction`, `Holder`, and `Alias`
- per-endpoint typed list-opts (`AccountsListOpts`, `TransactionsListOpts`, ...) and `models.ListResponse[T]`
- pagination metadata helpers (`HasMore`, `HasPrev`, `TotalKnown`)
- CRM holder and alias models
- transaction DSL and send-based transaction inputs
- validation methods on selected input types

In v3, every public model type is SDK-native (Track 7E retired the v2 `mmodel` embedding). JSON tags align with the Midaz wire format byte-for-byte, but the type identity is owned by `models/`.

Validation happens primarily in model `Validate()` methods and service-level required parameter checks. The SDK does not provide a runtime system for custom validation rule registration.

## Pagination

v3 uses typed list-opts per endpoint. Page-based and cursor-based endpoints have separate opts types, so wrong-shape opts do not compile. Every paginated entity list method ships in a trio: `List` (one page), `ListXxxAll` (every item across pages, as `iter.Seq2`), and `ListXxxPages` (every page envelope, as `iter.Seq2`). `MetadataIndexes.ListMetadataIndexes` is intentionally non-paginated and returns `[]models.MetadataIndex`.

```go
opts := models.AccountsListOpts{
    PageListOpts: models.PageListOpts{Limit: 50, Page: 1},
    Filters:      models.AccountsFilters{Status: "ACTIVE"},
}

// Single page:
page, err := c.V2.Accounts.List(ctx, orgID, ledgerID, opts)
if err != nil {
    return err
}

for _, account := range page.Items {
    fmt.Println(account.ID)
}

if page.Pagination.HasMore() {
    // For page-based: increment opts.Page; for cursor-based: copy
    // page.Pagination.NextCursor into opts.Cursor.
}

// All items across every page (iter.Seq2):
for account, err := range c.V2.Accounts.All(ctx, orgID, ledgerID, opts) {
    if err != nil {
        return err
    }
    fmt.Println(account.ID)
}
```

Cursor-based endpoints (Transactions, Operations, OperationRoutes, TransactionRoutes, AssetRates) use `models.CursorListOpts` instead of `PageListOpts`. The type system prevents mixing them. See [docs/pagination.md](./pagination.md) for the full contract.

The account operations list also takes a sort key, `SortBy` on `models.OperationsListOpts` (alias of `AccountOperationsListOpts`), mapped onto the generated `sort_by` slot on /v1 and copied by the /v1→/v2 bridge, so `V1.Operations`, `V1.Accounts` and `V2.Operations` all send it. `Validate` accepts `models.OperationsSortByID` (`id`, the server default) and `models.OperationsSortByCreatedAt` (`created_at`) case-insensitively and ignoring surrounding whitespace, like the server, and refuses any other value before the request; the value goes to the wire as written, and an empty key sends no `sort_by`. The server honors it from Midaz 4.3.0; an older server ignores it without error, and the SDK does not check the version. A cursor belongs to the sort key it was issued with: the iterators keep the key on every page, and a cursor reused with another key is refused by the server with 400, code `0082`.

```go
opts := models.OperationsListOpts{
    CursorListOpts: models.CursorListOpts{Limit: 50},
    SortBy:         models.OperationsSortByCreatedAt,
}

page, err := c.V2.Operations.ListOperations(ctx, orgID, ledgerID, accountID, opts)
if err != nil {
    return err
}

for _, op := range page.Items {
    fmt.Println(op.ID, op.CreatedAt)
}
```

Sharp edge: the server paginates `Holders`, `Instruments` and the holder-accounts listing by page number, with no `next_cursor` and no total, although `HoldersListOpts` and `InstrumentsListOpts` embed `CursorListOpts`. Set `Page` to fetch a given page; `Pages`/`All` start at `Page` when it is set (page 1 otherwise), send the following page numbers, and stop when a page comes back with fewer items than the limit the server echoes (the full-page rule of `Pagination.HasMore()`, since there is no total). `Cursor` is still sent as before, but the server does not use it to paginate these routes. Account types go the other way: `AccountTypesListOpts` embeds `PageListOpts`, but the server paginates by cursor and ignores `page`, so set `Cursor` and let `Pages`/`All` follow `next_cursor`; `Page` is still sent, with no effect. Dates are rejected on holders and instruments (`ValidateCursorListOptsNoDates`) — these endpoints declare no `start_date`/`end_date`. See [docs/pagination.md](pagination.md#opts-whose-base-does-not-match-the-route).

## CRM support

There is no CRM plane and no CRM URL. Midaz folded these resources into the
ledger surface, so they route over the **Ledger** plane client like every other
ledger accessor — and Midaz **removed CRM from /v1**, so they are reachable
only through `c.V2`.

### Holders

`Holders` is a hand-written facade (`entities/holders_facade.go`) over the generated `genledger` client. It targets `/v2/organizations/{org}/holders`: the organization is a positional path segment, not the `X-Organization-Id` header, and the backing URL key is `onboarding`. Holder listing is page-based on the server (no `next_cursor`, no total): `HoldersListOpts.Page` selects the page and `Pages`/`All` advance it, stopping when a page comes back with fewer items than the limit the server echoes (the full-page rule of `Pagination.HasMore()`, since there is no total). `HoldersListOpts` embeds `CursorListOpts`; its `Cursor` is still sent as before, but the server does not use it to paginate this route. Dates are rejected (`ValidateCursorListOptsNoDates`).

The public method is `List` (not `ListHolders`, which exists only on the low-level generated client):

```go
holders, err := c.V2.Holders.List(
    ctx,
    orgID,
    models.HoldersListOpts{
        CursorListOpts: models.CursorListOpts{Limit: 20},
    },
)
if err != nil {
    return err
}
```

`Holders.ListByIDs(ctx, orgID, ids)` (Midaz 4.7.0+) reads 1 to 100 holders in one response, next to `Accounts.ListByIDs`: it sends only the comma-separated `ids` query, refuses an empty list and more than 100 IDs before sending, and returns the server's order. It is a separate method, not a filter of `HoldersListOpts`; a server older than 4.7.0 may ignore `ids` and answer the unfiltered list.

### Instruments (formerly Aliases)

The alias accessor is **gone**. Midaz renamed the resource to *instruments* and serves it on /v2 only; the server has no alias route at any version, so the old accessor could only ever 404. `aliasesEntity`, `crmHeaders`, the `crm` URL key, `models.AliasesListOpts` and the alias builders went with it.

Instruments are reached through `c.V2.Instruments`, over the Ledger plane, with the organization as a path segment rather than an `X-Organization-Id` header. The holder is a path segment on create, get, update, delete and on the holder-accounts route; the list is organization-scoped and carries the holder as the `holder_id` query param. Listing is page-based on the server (no `next_cursor`, no total): `InstrumentsListOpts.Page` selects the page and `ListPages`/`ListAll` advance it; `Cursor` is still sent as before, but the server does not use it to paginate this route. The holder-accounts listing (`ListAccountsByHolder{,All,Pages}`) is page-based too. Listing rejects dates. Tenant scope comes from Access Manager/JWT claims, as before.

Besides `Document` and `IncludeDeleted`, `models.InstrumentFilters` carries six list filters mapped onto the generated `ListInstrumentsV2Params` slots: `BankingDetailsAccount`, `BankingDetailsBranch`, `BankingDetailsIBAN`, `RegulatoryFieldsParticipantDocument`, `RelatedPartyDocument` and `RelatedPartyRole`. Each is sent only when set and as written, and the server matches it exactly against the stored value (case-sensitive, no CPF/CNPJ formatting stripped). Midaz 4.7.0 and later match `BankingDetailsAccount` and `BankingDetailsBranch` with or without surrounding spaces; earlier servers, and `BankingDetailsIBAN` on every version, match the stored value exactly. `RelatedPartyRole` MUST be exactly `PRIMARY_HOLDER`, `LEGAL_REPRESENTATIVE` or `RESPONSIBLE_PARTY` (`models.RelatedPartyRole*`): the server answers a lowercase, padded or unknown role with an empty list and ignores a whitespace-only one (every instrument comes back), so `InstrumentsListOpts.Validate` refuses all of them before the request. The other five are free text and are not validated. `Type` is deprecated and is not a filter: the ledger does not apply it, so `InstrumentsListOpts.Validate` refuses a set value before the request.

```go
page, err := c.V2.Instruments.List(ctx, orgID, holderID, models.InstrumentsListOpts{
    Filters: models.InstrumentFilters{
        RelatedPartyDocument: "91315026015",
        RelatedPartyRole:     models.RelatedPartyRolePrimaryHolder,
    },
})
if err != nil {
    return err
}

for _, instrument := range page.Items {
    fmt.Println(instrument.ID)
}
```

An instrument belongs to an account, so the create payload names the ledger and the account alongside the holder in the path. Banking details and metadata are required too — the endpoint rejects a body missing either, and rejects any property it does not declare.

```go
instrument, err := c.V2.Instruments.Create(
    ctx,
    orgID,
    holderID,
    models.NewCreateInstrumentInput(ledgerID, accountID).
        WithBankingDetails(&models.BankingDetails{IBAN: &iban}).
        WithMetadata(map[string]any{"label": "primary settlement instrument"}),
)
```

The shared CRM value types the alias models carried — `BankingDetails`, `RegulatoryFields`, `RelatedParty` — survive in `models/crm_shared_types.go`, because instruments and composition use them.

The `crm` service URL is not separately configurable: the entity layer resolves it to the Ledger base URL — which is also where holders live. Point `MIDAZ_LEDGER_URL` (or `MIDAZ_BASE_URL`) at the Ledger and the alias path follows.

## Security boundaries

The SDK includes outbound request validation in `pkg/security`. The HTTP layer validates parsed request URLs before executing requests.

The SDK also redacts sensitive values in debug logging, including:

- `Authorization`
- cookies
- `X-Idempotency`

Debug mode logs request and response metadata. Request and response bodies are redacted by length rather than printed directly.

## What the SDK does not provide

The current codebase does not implement these features:

- automatic `.env` loading inside the SDK
- proactive or background token refresh; the SDK does perform one reactive Access Manager client-credentials refetch after a 401 response
- request signing
- custom validation rule registration
- response streaming APIs
- SDK-level caching
- non-existent client middleware constructors
- field-level ER diagrams as a source of truth
- automatic observability configuration from environment variables

Use application code or infrastructure around the SDK when you need those capabilities.

## Local development

Create a local `.env` from the example when you want shell-based configuration:

```bash
make set-env
```

The SDK still reads only the process environment. If your application uses `.env`, load it before calling `config.NewConfig(config.FromEnvironment())`.

Run the main verification commands:

```bash
go build ./...
go test ./...
make verify-sdk
```

Use `make ci` for the full local pipeline when you need linting, security scanning, tests, coverage, and SDK compatibility checks.

## Docker guidance for examples and applications

This repository is a Go library, not a single long-running service. A Dockerfile for the repository should either:

1. build all packages to validate the library, or
2. build a specific runnable example application.

For library validation, use:

```dockerfile
FROM golang:1.26 AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build ./...
```

For a runnable example, target an example with a `main` package:

```dockerfile
FROM golang:1.26 AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build -o /out/mass-demo-generator ./examples/mass-demo-generator

FROM gcr.io/distroless/base-debian12:nonroot
WORKDIR /app
COPY --from=build /out/mass-demo-generator /usr/local/bin/mass-demo-generator
COPY --from=build /src/examples/mass-demo-generator/default.yaml /app/default.yaml
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/mass-demo-generator"]
```

Pass SDK configuration through environment variables at runtime:

```bash
docker run --rm \
  -e MIDAZ_BASE_URL=https://midaz.example.com \
  -e MIDAZ_TRACER_URL=https://tracer.midaz.example.com/v1 \
  -e PLUGIN_AUTH_ENABLED=false \
  midaz-mass-demo-generator
```

Do not create Docker guidance that assumes the library itself starts a server.

## Extension points

Use these supported extension points:

| Need | Extension point |
| --- | --- |
| Custom service URLs | `midaz.WithBaseURL`, `midaz.WithLedgerURL`, `midaz.WithTracerURL`, or config equivalents. |
| Custom HTTP behavior | `midaz.WithHTTPClient(...)` or `config.WithHTTPClient(...)`. |
| Retry tuning | `midaz.WithRetryOptions(retry.Option...)`, `midaz.WithoutRetries()`, or `midaz.WithCustomRetryPolicy(...)`. |
| Access Manager authentication | `midaz.WithAccessManager(...)`, `config.WithAccessManager(...)`, or `config.FromEnvironment()`. |
| Observability | `midaz.WithObservabilityProvider(...)` or `midaz.WithObservabilityOptions(...)`. |
| Per-request idempotency | `sdkctx.WithIdempotencyKey(ctx, ...)`, `sdkctx.WithoutAutoIdempotency(ctx)`, or transaction input idempotency. |
| Pagination | Per-endpoint typed list-opts (`AccountsListOpts`, `TransactionsListOpts`, ...) embedding `PageListOpts` or `CursorListOpts`. |
| Error branching | `pkg/errors` helper checkers (`IsNotFoundError`, `IsValidationError`, `IsAuthError`, ...) and `errors.As`. |

## Next steps

- Use `README.md` for quick-start usage.
- Use `docs/environment.md` for environment variable details.
- Use `docs/errors.md` for error handling patterns.
- Use `docs/pagination.md` for list and cursor behavior.
- Use `docs/logging.md` and the observability examples for OpenTelemetry integration patterns.
- Use `docs/mapping/external_apis.md` for the public SDK surface.
- Use generated Go docs from `make docs` or `make godoc` when you need package-level API details.
