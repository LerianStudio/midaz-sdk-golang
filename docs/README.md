# Midaz Go SDK documentation

This directory contains hand-written guides and generated package documentation for the Midaz Go SDK.

## Start here

- [Authentication](./auth.md) - Access Manager OAuth, anonymous mode, and relaying a partner's token to the Ledger (`midaz.WithActorRelay`).
- [Configuration](./configuration.md) - Four configuration surfaces, precedence rules, every option.
- [Environment variables](./environment.md) - Runtime configuration and `.env` usage.
- [Error handling](./errors.md) - SDK error categories, helpers (including partner refusals: `IsPartnerRefusal`, `GetPartnerRefusalReason`), upstream bodies, and retry boundaries.
- [Architecture](./comprehensive-architecture.md) - SDK structure and implementation overview. (Older [architecture.md](./architecture.md) is retained as historical v2 context only.)
- [Examples](./examples.md) - Runnable examples and common workflows.
- [Pagination](./pagination.md) - List options, page metadata, and cursor behavior.
- [Multi-tenancy](./multi-tenancy.md) - Tenant resolution, header vs claims, propagation patterns.
- [Server version and fee mode](./server-version.md) - Which Midaz the client talks to (`Client.ServerVersion`), and who owns fees against it (`midaz.ResolveFeeMode`: `FeeModeNative` or `FeeModeLegacy`), and which CRM API a CRM URL serves (`midaz.NewCRMReader`). On a Tracer URL, `midaz.ReadServerVersion` and `midaz.SupportsRulesOnly` gate `Validations.EvaluateRulesOnly` ([mapping](./mapping/external_apis.md)). Runnable: [`examples/11-server-version`](../examples/11-server-version/).
- [Logging](./logging.md) - `*slog.Logger` integration recipes for stdlib slog, zap, zerolog, charmbracelet/log.

## API mapping

For a Bearer refresh that was refused (the facade keeps the 401),
`pkg/errors.TokenRefreshCause(err)` retrieves the credential or token-exchange
error associated with the final facade response. A transient Access Manager
failure returns the token error instead, with no cause. The example shows how to
read the operation status and the token status. [Handling SDK errors](../README.md#errors)

- [External API mapping](./mapping/external_apis.md) - Public SDK constructors, options, services, and model helpers.
- [Internal API mapping](./mapping/internal_apis.md) - Maintainer-facing map of internal transport and service implementation patterns.

## Generated package documentation

Generate or refresh static package docs with:

```bash
make docs
```

The generated `docs/godoc/` index is versioned, and `make verify-sdk` fails when it no longer matches the code. To fix it, run `make docs` and commit the result.

Run an interactive Go documentation server with:

```bash
make godoc
```

Then open http://localhost:6060/pkg/github.com/LerianStudio/midaz-sdk-golang/v6/.

Generated docs currently include:

- [Root package](./godoc/index.txt)
- [Entities package](./godoc/entities/index.txt)
- [Models package](./godoc/models/index.txt)
- [Correlation package](./godoc/models/correlation/index.txt)
- [Correlation test package](./godoc/models/correlation/correlationtest/index.txt)
- [Auth package](./godoc/pkg/auth/index.txt)
- [Config package](./godoc/pkg/config/index.txt)
- [Errors package](./godoc/pkg/errors/index.txt)
- [Observability package](./godoc/pkg/observability/index.txt)
- [SDK context package](./godoc/pkg/sdkctx/index.txt)
- [Validation package](./godoc/pkg/validation/index.txt)
- [Validation core package](./godoc/pkg/validation/core/index.txt)
- [Concurrent package](./godoc/pkg/concurrent/index.txt)
- [Retry package](./godoc/pkg/retry/index.txt)
- [Performance package](./godoc/pkg/performance/index.txt)
- [Generator package](./godoc/pkg/generator/index.txt)
- [Format package](./godoc/pkg/format/index.txt)
- [Transaction package](./godoc/pkg/transaction/index.txt)
- [Accounts package](./godoc/pkg/accounts/index.txt)
- [Conversion package](./godoc/pkg/conversion/index.txt)
- [Data package](./godoc/pkg/data/index.txt)
- [Integrity package](./godoc/pkg/integrity/index.txt)
- [Security package](./godoc/pkg/security/index.txt)
- [Server version package](./godoc/pkg/serverversion/index.txt)
- [Stats package](./godoc/pkg/stats/index.txt)
- [Utils package](./godoc/pkg/utils/index.txt)

## Package structure

- `github.com/LerianStudio/midaz-sdk-golang/v6` - Root package. Exposes `Client`, `New`, and client functional options.
- `entities` - The accessor layer: concrete facades over the two generated plane clients (Ledger and Tracer), grouped by server version for the Ledger plane.
- `models` - Public SDK request/response types, fluent builders, aliases, pagination helpers, and common constants.
- `pkg/auth` - Plugin-based authentication using Access Manager credentials.
- `pkg/config` - Environment-aware configuration and service URL resolution.
- `pkg/errors` - Structured SDK error type, categories, codes, constructors, and checking helpers.
- `pkg/observability` - OpenTelemetry tracing, metrics, logging, propagation, and middleware helpers.
- `pkg/retry` - Retry policies, backoff, jitter, and HTTP retry helpers.
- `pkg/concurrent` - Worker pool, batch, and rate-limit helpers.
- `pkg/performance` - Batch sizing, HTTP pooling, JSON reuse, and client optimization helpers.
- `pkg/generator` - Demo-data generation primitives used by `examples/mass-demo-generator`.
- `pkg/security`, `pkg/validation`, `pkg/format`, `pkg/transaction`, `pkg/version` - Supporting utility packages.

## Entity services

The root client initializes entity services when `midaz.New(...)` succeeds.

Midaz serves **two** ledger surfaces — `/v1`, deprecated but alive, and `/v2`,
the current one — and does not mirror every resource across them. Ledger
accessors are therefore grouped by the version that serves them, reached as
`c.V1.<Service>` / `c.V2.<Service>` (or through the embedded `c.Entity` field).
The version travels in the request path, not in the base URL.

**Build against `c.V2`.** It is the wider surface: 30 services against V1's 15.

Served by both (14 families):

- `Organizations`, `Ledgers`, `Accounts`, `AccountTypes`, `Assets`
- `Balances`, `Operations`, `Transactions`, `MetadataIndexes`
- `Portfolios`, `Segments`, `OperationRoutes`, `TransactionRoutes`
- `Dashboards` (the current position per asset, the transaction metrics of a
  window and the daily volume series of a ledger; Midaz 4.6.0+)

`Balances.GetBalanceTotals` is served by both as well (the sums of available
and on-hold amounts and the count of a ledger's non-external balances for one
balance key and asset; Midaz 4.4.0+).

`Accounts.ListByIDs` (a list of accounts by ID) and the ledger setting
`Tracer.Flow` are served by both as well (Midaz 4.7.0+). `V2.Holders.ListByIDs`
(1 to 100 holders by ID in one response, Midaz 4.7.0+) is `/v2` only, like
`Holders`, and is a separate method rather than a filter of `HoldersListOpts`.

The operation-route flag `AccountingEntries.DrawOnHold` is served by both, and
`NoOverdraft` on a transaction create is `/v2` only (Midaz 4.10.0+; see
[the public API map](./mapping/external_apis.md#operationroutes)).

`c.V2` only, because Midaz removed them from, or never served them on, `/v1`:

- `Holders`, `Instruments`, `Encryption`, `Composition`, `ProtectionAudit`
- `BillingPackages`, `FeePackages`, `FeeEstimates`, `BillingCalculations`
  (ledger-scoped on `/v2` — the family moved from organization scope; package
  `rounding`, billing-package `timezone` and `accounting`, the calculation
  result `timezone` and `sort_order` on the package listings follow the Midaz
  4.6.0 contract; a fee package update clears the description with
  `UpdatePackageInput.WithoutDescription`, sent as `null`, Midaz 4.7.0+; and the
  route of one fee with `WithoutFeeRouteFrom` or `WithoutFeeRouteTo`,
  Midaz 4.9.0+; and a maintenance billing package's terms are edited with
  `BillingPackages.Update`, Midaz 4.9.0+)
- `AccountPlans` (per-account fee plans; never served on `/v1`, Midaz 4.4.0+).
  On Midaz 4.7.0+ an update can carry `ExpectedVersion` (`WithExpectedVersion`),
  refused by the server with 409 `0559` (`errors.IsAccountPlanVersionConflict`)
  for a stale version or another version created concurrently; nothing is
  written, so re-read the plan before retrying
- `CustomFieldDefinitions` (the catalog of CRM custom fields per organization and
  entity, with a rule preview and a revision history), and on `Holders` and
  `Instruments` the read of one custom field value by key and its change history
  (`GetCustomFieldValue`, `ListCustomFieldValueChanges` and its iterators). The
  histories are cursor-paginated and run oldest first; `Create` of a definition
  follows the create rule for `X-Idempotency` and `Update` and `Validate` send
  none, all three sent once; see
  [the public API map](./mapping/external_apis.md#customfielddefinitions)
- `FeeCharges`, `BillingCharges`, `FeeDebts` (service fee charges, maintenance
  billing charges and fee debts; the SDK follows the Midaz 4.6.0 contract)
- `OrganizationOperationRoutes`, `OrganizationTransactionRoutes` (route CRUD
  scoped to an organization, with no ledger in the path; Midaz 4.1.0+);
  `OrganizationTransactionRoutes.MoveAlias` moves a route alias from a source
  route to the route in the path (Midaz v4.8.0+)
- `OperationRouteLinks` on the transaction-route inputs, sent by
  `TransactionRoutes` and `OrganizationTransactionRoutes` (the links of a
  transaction route as objects with an alias and an optional flag, read back in
  `OperationRoute.Alias`; Midaz 4.5.0+). `V1.TransactionRoutes` refuses them
  before sending.
- `Transactions.GetFees` and the fee list of a `/v2` transaction
  (`models.TransactionV2.Fees`; the SDK follows the Midaz 4.6.0 contract)
- `V2.Transactions.GetReversal`, `V2.Transactions.RevertWithInput`
  (`models.RevertTransactionV2Input`: the description of the reverse and an
  account-block exception) and its shortcut `V2.Transactions.RevertWithDescription`
  (the SDK follows the Midaz 4.7.0 contract)
- `V2.Transactions.GetIdempotencyOutcome` (a snapshot) and `V2.Transactions.FenceIdempotencyKey` (only its `fenced` answer proves that no single-transaction create under the key moved money; batch and cross-ledger keys are not covered; the SDK follows the Midaz 4.8.0 contract)
- `Accounts.Close` and `Accounts.CreateBlockExceptions`, methods of the
  dual-served `Accounts` that exist on `c.V2` only (closing an account and
  creating single-use block exceptions; the SDK follows the Midaz 4.6.0
  contract)

The account operations list takes a sort key on all three entries that serve
it (`V1.Operations`, `V2.Operations` and `V1.Accounts`, through
`ListOperations` and its iterators): `SortBy` on `models.OperationsListOpts`,
sent as `sort_by`, accepts
`models.OperationsSortByID` (`id`, the default) and
`models.OperationsSortByCreatedAt` (`created_at`), compared case-insensitively
and sent as written; any other value is refused before the request. It requires
Midaz 4.3.0+ (an older server ignores it), and a cursor belongs to the sort key
it was issued with (another key is refused with `0082`); see
[the public API map](./mapping/external_apis.md#operations).

`V2.Instruments.List` (and its iterators) narrows by six more filters on
`models.InstrumentFilters`: `BankingDetailsAccount`, `BankingDetailsBranch`,
`BankingDetailsIBAN`, `RegulatoryFieldsParticipantDocument`,
`RelatedPartyDocument` and `RelatedPartyRole`. The server matches each one
exactly against the stored value; the SDK sends them as written. Midaz 4.7.0
and later match `BankingDetailsAccount` and `BankingDetailsBranch` with or
without surrounding spaces; earlier servers, and `BankingDetailsIBAN` on every
version, match the stored value exactly.
`RelatedPartyRole` MUST be exactly `PRIMARY_HOLDER`, `LEGAL_REPRESENTATIVE` or
`RESPONSIBLE_PARTY` (`models.RelatedPartyRole*`); any other value, a lowercase
one included, is refused before the request. `Filters.Type` is not a filter:
the ledger does not apply it, so a set value is refused before the request too;
see [the public API map](./mapping/external_apis.md#instruments).

`V2.Holders.List` (and its iterators) narrows by `Filters.Document` and
`Filters.ExternalID`. It does not narrow by name or status: the ledger ignores
both, so a set `Filters.Name` or `Filters.Status` is refused before the
request; see [the public API map](./mapping/external_apis.md#holders).

`c.V1` only, because `/v2` dropped them:

- `AssetRates`
- the four `Transactions` creation styles (`CreateJSON`, `CreateInflow`,
  `CreateOutflow`, `CreateAnnotation`) — `/v2` replaced them with the top-level
  `CreateDirect` / `CreateHold`

Tracer-plane accessors are **not** version-grouped — the Tracer serves one
surface and versions itself in its base URL — so they stay flat on the client:
`c.Rules`, `c.Limits`, `c.Bindings`, `c.Validations`, `c.Reservations`, `c.AuditEvents`,
`c.TracerDashboards`, `c.Policies`, `c.ApprovalSettings`, `c.ChangeRequests`, `c.ReviewHolds`.
Rule and limit versions (Midaz 4.7.0 and later): `Update` with `AsDraft()`,
`Publish` and `ListVersions` on `c.Rules` and `c.Limits`; see the [mapping](./mapping/external_apis.md).
Limits of type `RECEIVED_FUNDS` (Midaz 4.8.0 and later) and their per-account lines are in the same [mapping](./mapping/external_apis.md).
Count limits (`WithCountPer`, `INTERVAL`; they need a Tracer that supports them, otherwise `Create` returns `ErrCountLimitsUnsupported` and the limit stays a DRAFT) are in the same mapping.

`c.Reservations` is deprecated (the Tracer stopped serving its routes in
4.2.0; removal planned for the 7.0 major); read the holds of a validation with
`c.Validations.ListReservations` (Tracer 4.6.0+). The Tracer 4.6.0 read fields
(`TransactionValidation` and `ValidationSummary` decision fields,
`Scope.Scheme`, `Limit.ResetTime`) and the `scheme` and `transaction_id` list
filters are listed in the [mapping](./mapping/external_apis.md). With Midaz
4.7.0 and later, `c.Validations.Evaluate` takes `Checks` and `LedgerID`
(and `OrganizationID` on a Tracer that supports policies of one organization),
`c.Validations.EvaluateProjection` sends the full projection body, and
`Validations.EvaluateRulesOnly` is deprecated in favor of `Checks` `[rules]`.

## Configuration baseline

Environment variables are not loaded implicitly. Use:

```go
cfg, err := config.NewConfig(config.FromEnvironment())
if err != nil {
    return err
}

c, err := midaz.New(
    midaz.WithConfig(cfg),
    midaz.WithAnonymous(),
)
```

See [Environment variables](./environment.md) for the full list of supported variables.

Unsafe SDK requests (`POST`, `PUT`, `PATCH`, `DELETE`) send no random `X-Idempotency` header by default: a keyless `/v1` annotation, block or unblock create sends a key derived from the request (they share one body shape and the ledger's `/v1` keyless slot ignores the action, so block and unblock with one body would otherwise collide), and the ledger dedupes other transaction, holder and instrument creates by body; other keyless creates (organizations, accounts and the rest) are not deduped. Use `sdkctx.WithIdempotencyKey` or input-level idempotency keys when a caller-chosen stable key is required; `WithIdempotency(true)` / `MIDAZ_IDEMPOTENCY=true` opts in to a random key per request. `V2.Accounts.Close` sends no key in any configuration, not even a context key; `V2.Accounts.CreateBlockExceptions` and `V2.AccountPlans.Create` send one by the create rule; the other `V2.AccountPlans` writes send none. The retry layer sends these three once, because Midaz 4.6 serves those routes without honoring the key; see [the public API map](./mapping/external_apis.md#accounts). `BillingPackages.Update` sends a key by the update rule and is sent once too: the ledger ignores the key on that route. `V2.CustomFieldDefinitions.Create` sends one by the create rule and is sent once, because the server reads no key there; its `Update` and `Validate` send none and are sent once. The Tracer policy create, publish and revert, the binding create and the rule and limit publish follow the create rule and are retried when they carry a key. A write whose `5xx` carries `X-Idempotency-Fenced` (any value) is never retried.
