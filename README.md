![banner](image/midaz-banner.png)

<div align="center">

[![Latest Release](https://img.shields.io/github/v/release/LerianStudio/midaz-sdk-golang?include_prereleases)](https://github.com/LerianStudio/midaz-sdk-golang/releases)
[![Go Report](https://goreportcard.com/badge/github.com/lerianstudio/midaz-sdk-golang)](https://goreportcard.com/report/github.com/lerianstudio/midaz-sdk-golang)
[![Discord](https://img.shields.io/badge/Discord-Lerian%20Studio-%237289da.svg?logo=discord)](https://discord.gg/DnhqKwkGv3)
[![Go Version](https://img.shields.io/github/go-mod/go-version/LerianStudio/midaz-sdk-golang)](https://golang.org/)
[![License](https://img.shields.io/badge/license-Elastic%202.0-blue.svg)](LICENSE.md)

</div>

# Midaz Go SDK

The Midaz Go SDK is the idiomatic v5 client for the Midaz financial-ledger
APIs: typed list-opts, `iter.Seq2`-based pagination, structured errors with
retry classification, `*slog.Logger` canonical logging, OpenTelemetry
observability, and a single canonical auth surface (Access Manager OAuth or
anonymous local-stack mode).

## What's new in v5

v5 serves **both** Midaz ledger surfaces — `/v1`, deprecated but alive, and
`/v2`, the current one — with the version in the request path rather than
pinned into a base URL. Reach them through `c.V1.<Service>` and
`c.V2.<Service>`; **build against `c.V2`**.

Breaking changes, each one closing a way the SDK could return a wrong answer
with a nil error:

- **The six dead transaction list filters are refused**, on both surfaces:
  `Status`, `AssetCode`, `Reference`, `SourceAccount`, `DestinationAccount`,
  `Route`. The ledger never honored them — it parses two and discards them, and
  never parses the other four — so setting one returned the whole unfiltered
  ledger. They are now a local refusal naming every filter you set. `Status` and
  `Route` still narrow on `Count`.
- **`Count` takes `YYYY-MM-DD` dates**, the same format `List` takes from the
  same opts struct; the SDK widens each day to its inclusive instant bounds.
  Note the **default window is TODAY**, not the ledger. Later releases also
  accept a date-time on both `List` and `Count`: `List` sends it as written,
  and `Count` sends an RFC 3339 value as written and a zoneless one as RFC 3339
  with `Z`. On Midaz v4.5.0 and later `Count` reads an end at `00:00:00` or
  `23:59:59` as the whole day and so agrees with `List`; a ledger before v4.5.0
  reads a date-time end on `Count` as that exact instant (its lists still widen
  it), so there use a pure-date end to count a whole day.
- **An empty 2xx list or object body is refused** rather than decoded into a
  zero value with a nil error. A dropped body used to read as an empty page with
  no next cursor, so a caller walking a ledger concluded it was empty.
- **`%` and path-hostile ids are refused locally.** A `..` in an id popped a
  path segment, so deleting a ledger could issue `DELETE /v1/organizations/{org}`.
- The dead transaction list query renderer (`TransactionsListOpts.ToQueryParams`)
  is deleted, as is the alias service — the server serves no alias route at any
  version (renamed to instruments, `/v2` only).

All reads go through the raw response path rather than a generated parser, so a
gateway 403 stays a 403 and a 404 stays a 404 even with an empty body, instead
of failing inside an unmarshal and arriving as an SDK-internal 500.

Carried over and still current:

- **One auth source, enforced**: `WithAccessManager` for production OAuth,
  `WithAnonymous` for local stacks. Calling `New()` with neither returns a
  typed configuration error at construction time.
- **Typed pagination opts at the type system**: page-based and cursor-based
  endpoints have separate opts types. Wrong-shape opts don't compile.
- **`iter.Seq2[T, error]`**: every list method ships in a trio —
  `List` (one page) / `All` (every item) / `Pages` (every page envelope).
- **Structured errors**: every error is a `*pkg/errors.Error` with
  `Category`, `Code`, `Operation`, `Resource`, and a canonical
  `Retryable()` method. Real network/timeout/auth/validation classification.
- **Canonical logging**: `*slog.Logger` is the canonical client/application
  logger surface. The SDK is silent by default (`slog.DiscardHandler`); opt
  in with `WithLogger`. A separate `Provider.Logger` (OTel-correlated) is
  also exposed by `pkg/observability` for span-aware logging from inside
  SDK callbacks.
- **OpenTelemetry first-class**: spans + metrics + logs through one
  `observability.Provider` wired by `WithObservabilityProvider`.
- **Idempotency you control**: the SDK sends no random `X-Idempotency`; a
  keyless `/v1` annotation, block or unblock create sends a key derived from
  the request, and the ledger dedupes other transaction, holder and instrument
  creates by body; other keyless creates are not deduped. Pass `sdkctx.WithIdempotencyKey`
  for a stable key per intentional request.
- **Consumer-declared test doubles**: every accessor is a concrete facade, so
  there are no pre-generated mocks to import. Declare the narrow interface your
  code actually calls — the accessor satisfies it structurally. See
  [Testing with mocks](#testing-with-mocks).

## Installation

```bash
go get github.com/LerianStudio/midaz-sdk-golang/v6
```

Requires Go 1.26+ — the toolchain pinned in `go.mod`. The SDK uses
`iter.Seq2` (Go 1.23+) and `log/slog` (Go 1.21+) in its public API; the
1.26 floor matches the rest of the Lerian Go stack.

## Quick start

The minimum-viable shape — local stack, anonymous auth, list 5 organizations:

```go
package main

import (
    "context"
    "fmt"
    "log"

    midaz "github.com/LerianStudio/midaz-sdk-golang/v6"
    "github.com/LerianStudio/midaz-sdk-golang/v6/models"
)

func main() {
    c, err := midaz.New(
        midaz.WithEnvironment(midaz.EnvironmentLocal),
        midaz.WithAnonymous(),
    )
    if err != nil {
        log.Fatalf("midaz.New: %v", err)
    }
    defer c.Shutdown(context.Background())

    page, err := c.V2.Organizations.List(context.Background(),
        models.OrganizationsListOpts{
            PageListOpts: models.PageListOpts{Limit: 5},
        })
    if err != nil {
        log.Fatalf("ListOrganizations: %v", err)
    }
    for _, org := range page.Items {
        fmt.Printf("- %s (%s)\n", org.LegalName, org.ID)
    }
}
```

For Access Manager auth (production) and the full client-construction
matrix see [`docs/auth.md`](docs/auth.md) and [`docs/configuration.md`](docs/configuration.md).

## Core surfaces

### Service access

Midaz serves two ledger surfaces at once — `/v1`, deprecated but alive, and
`/v2`, the current one — and does not mirror every resource across them. The SDK
groups the ledger services by the version that actually serves them, so reaching
for a resource the other version does not have is a compile error instead of a
404:

**Build against `c.V2`.** Midaz deprecated all of `/v1`, and `c.V2` is the
wider surface — 30 services against V1's 15, not a small add-on.

```go
orgs, err := c.V2.Organizations.List(ctx, opts)
ledger, err := c.V2.Ledgers.Create(ctx, orgID, input)
account, err := c.V2.Accounts.Get(ctx, orgID, ledgerID, accountID)
balance, err := c.V2.Balances.GetBalance(ctx, orgID, ledgerID, balanceID)
tx, err := c.V2.Transactions.CreateDirect(ctx, orgID, ledgerID, input)
fees, err := c.V2.Transactions.GetFees(ctx, orgID, ledgerID, tx.ID)
holder, err := c.V2.Holders.Get(ctx, orgID, holderID)

// /v1 for the two things it alone still serves:
rate, err := c.V1.AssetRates.GetAssetRate(ctx, orgID, ledgerID, externalID)
legacy, err := c.V1.Transactions.CreateJSON(ctx, orgID, ledgerID, sendInput)
```

**Served by both** (14 families, same method names on each):
`Organizations`, `Ledgers`, `Accounts`, `AccountTypes`, `Assets`, `Balances`,
`Operations`, `Portfolios`, `Segments`, `OperationRoutes`, `TransactionRoutes`,
`Transactions`, `MetadataIndexes`, `Dashboards`.
`Balances.GetBalanceTotals` (Midaz 4.4.0+) is served by both: it reads the sums
of available and on-hold amounts and the count of a ledger's non-external
balances for one balance key and asset; see
[docs/mapping/external_apis.md](docs/mapping/external_apis.md#balances).
`Dashboards` (Midaz 4.6.0+) reads a ledger's current position per asset, the
transaction metrics of a window and the daily volume series; see
[docs/mapping/external_apis.md](docs/mapping/external_apis.md#dashboards).

**`c.V2` only** — Midaz *removed* these from `/v1`: `Holders`, `Instruments`,
`Encryption`, `Composition`, `ProtectionAudit`, `BillingPackages`,
`FeePackages`, `FeeEstimates`, `BillingCalculations`. The billing family is also
**ledger-scoped** on `/v2` (it moved from organization scope), so its methods
take a ledger ID. `AccountPlans` (per-account fee plans, Midaz 4.4.0+) is
`c.V2` only as well: it was never served on `/v1`. Its `Create` sends
`X-Idempotency` by the create rule, the other writes send none, and none is
retried automatically — see
[docs/mapping/external_apis.md](docs/mapping/external_apis.md#accountplans).
On Midaz 4.7.0 and later, `models.UpdateAccountPlanInput.ExpectedVersion`
(`WithExpectedVersion`) applies an update only while the plan is still at that
version. A stale version, or another version of the plan created concurrently,
answers 409 `0559` (`errors.IsAccountPlanVersionConflict`) and writes nothing:
re-read the plan before retrying.
CRM custom fields are `c.V2` only: `CustomFieldDefinitions` (the catalog of an
organization per entity, holder or instrument: `List`, `Pages`, `All`, `Create`,
`Get`, `Update`, `Validate` for a rule preview, and the revision history through
`ListRevisions`, `RevisionPages`, `AllRevisions`), plus the read of one value by
key and its change history on `Holders` and `Instruments`
(`GetCustomFieldValue`, `ListCustomFieldValueChanges` and its iterators). The
three definition writes are sent once and the four value reads send no
`X-Idempotency`; a number comes back as a `json.Number` with the server's exact
text; see
[docs/mapping/external_apis.md](docs/mapping/external_apis.md#customfielddefinitions).
`FeeCharges`, `BillingCharges` and `FeeDebts` (service fee charges of an
account, maintenance billing charges, fee debts; the SDK follows the Midaz
4.6.0 contract) are `c.V2` only too. `FeeCharges.Charge` always sends
`X-Idempotency` and is refused locally without a key; the billing charge and
the two cancels never send one and are not retried by the retry layer — see
[docs/mapping/external_apis.md](docs/mapping/external_apis.md#feecharges).
On the dual-served `c.V2.Accounts`, `Close` (closing an account; the closing
instant is read back as `ClosedAt` through `Get`) and `CreateBlockExceptions`
(single-use exceptions that authorize one debit from a blocked account) are
`c.V2` only, following the Midaz 4.6.0 contract. `Close` sends no
`X-Idempotency`, `CreateBlockExceptions` sends one by the create rule, and
neither is retried by the retry layer — see
[docs/mapping/external_apis.md](docs/mapping/external_apis.md#accounts).
Midaz 4.7.0 and later add `Accounts.ListByIDs` (1 to 100 accounts by id, on
both surfaces), the ledger setting `Tracer.Flow` and the `c.V2`-only
`Holders.ListByIDs` (1 to 100 holders by id in one response; a separate method,
not a filter of `HoldersListOpts`),
`Transactions.GetReversal` (whether a transaction has been reverted),
`Transactions.RevertWithInput` (a revert that sets the description of the
reverse transaction and an account-block exception, `models.RevertTransactionV2Input`)
and its shortcut `Transactions.RevertWithDescription` (description only). A
revert sends `X-Idempotency` only from `sdkctx.WithIdempotencyKey` and is not
retried without it, so set a key when the revert carries an exception.
Midaz 4.8.0 adds `Transactions.GetIdempotencyOutcome` (what the ledger holds
under the key of a single-transaction create) and `Transactions.FenceIdempotencyKey`
(stops later creates under it; batch and cross-ledger keys are not covered).
`OrganizationOperationRoutes` and `OrganizationTransactionRoutes` (Midaz 4.1.0+)
are `c.V2` only: the route CRUD scoped to an organization, with no ledger in the
path. A route created there comes back with a zero `LedgerID`, and both also
reach the routes of every ledger under the organization — see
[docs/mapping/external_apis.md](docs/mapping/external_apis.md#organizationoperationroutes).
[`c.V2.OrganizationTransactionRoutes.MoveAlias`](docs/mapping/external_apis.md#organizationtransactionroutes)
(Midaz v4.8.0+) moves a flow name to another route without deleting the
source. A retry of the same request with the same key replays a recorded
success. After a timeout, `5xx` or `0605`, check both routes before any resend.
On `c.V2.TransactionRoutes` and `c.V2.OrganizationTransactionRoutes` (Midaz
4.5.0+), a transaction route can link its operation routes as objects, each
with an alias and an optional flag, through `OperationRouteLinks`; the
response returns the alias of each link in `OperationRoute.Alias`. Fill
`OperationRoutes` or `OperationRouteLinks`, not both. `c.V1.TransactionRoutes`
refuses the links before sending — see
[docs/mapping/external_apis.md](docs/mapping/external_apis.md#operation-route-links).

```go
input := models.NewCreateTransactionRouteInput("Pix out", "Pix out route", nil).
    WithOperationRouteLinks([]models.TransactionRouteLink{
        {ID: sourceRouteID, Alias: "src"},
        {ID: destinationRouteID},
        {ID: feeRouteID, Alias: "fees", Optional: true},
    })
route, err := c.V2.TransactionRoutes.Create(ctx, orgID, ledgerID, input)
// route.OperationRoutes[i].Alias and route.OptionalOperationRoutes[i].Alias
// carry the alias of each link; empty for a link without alias.
```

Midaz 4.10.0 adds two overdraft controls: `models.AccountingEntries.DrawOnHold`
on an operation route lets a hold through it draw the source account's overdraft
(in a ledger that validates routes), and `NoOverdraft` on a `/v2` create keeps
the sources of that transaction from drawing it. Use them only after every ledger
instance runs 4.10.0; an older one refuses the key with `0053` (`0517` on a
batch). See
[docs/mapping/external_apis.md](docs/mapping/external_apis.md#operationroutes).

**`c.V1` only** — `/v2` dropped these: `AssetRates`, and the four transaction
creation styles `CreateJSON` / `CreateInflow` / `CreateOutflow` /
`CreateAnnotation`.

`Transactions` is the one family whose two surfaces differ in **contract**, not
just path. `/v1` nests a `send` envelope behind four creation endpoints. `/v2`
creates at the **top level** (`POST /v2/transactions/direct`) with a flat body —
an asset, a total, and two leg arrays — and the organization and ledger
travelling per leg rather than in the URL. `c.V2.Transactions` answers with
`models.TransactionV2`, which drops four `/v1` fields and carries two `/v1`
dropped. A `direct` or `hold` whose legs span more than one ledger (Midaz
v4.1.0+, `crossLedger.enabled` on every ledger) goes through
`CreateDirectCrossLedger` / `CreateHoldCrossLedger`, which answer with the
atomic group, `models.CrossLedgerTransactionGroupV2`. Under the Midaz 4.6.0
contract a `/v2` transaction also carries the fees the ledger evaluated for it,
in `Fees`; `c.V2.Transactions.GetFees` reads only that list, and
`sdkctx.WithoutTransactionFees(ctx)` reads a transaction without it — see
[docs/mapping/external_apis.md](docs/mapping/external_apis.md#the-fee-list-of-a-v2-transaction).
The optional `/v2` transaction controls and their rollout are in the [optional contract fields](docs/mapping/external_apis.md#optional-contract-fields-on-a-v2-create).
The transactions of a batch or cross-ledger group answer also carry their
logical `Order` (on a batch, the order each item declared, not its array
index), and every member of a cross-ledger group carries its `GroupID`.
`c.V2.Accounts` also does not re-expose the account-scoped balance and
operation reads: `/v1` spells each on two accessors, `/v2` spells each once, on
`c.V2.Balances` and `c.V2.Operations`.

The version lives in the request **path**, never in the base URL. The Ledger
base URL is bare, and a `/v1` or `/v2` suffix on it is rejected at construction.

Tracer-plane services are **not** version-grouped — the Tracer serves one
surface and carries its version in the base URL — so they stay flat on the
client: `c.Rules`, `c.Limits`, `c.Bindings`, `c.Validations`, `c.Reservations`,
`c.AuditEvents`, `c.TracerDashboards`, `c.Policies`,
`c.ApprovalSettings`, `c.ChangeRequests`, `c.ReviewHolds`.
Rule and limit versions (Midaz 4.7.0 and later): `Update` with `AsDraft()`,
`Publish` and `ListVersions` on `c.Rules` and `c.Limits`.
Limits of type `RECEIVED_FUNDS` (Midaz 4.8.0 and later), with their per-account
lines (`ListSubjects`, `PutSubject`, `DeleteSubject` on `c.Limits`), are listed in the
[mapping](./docs/mapping/external_apis.md).
Count limits (`CreateLimitInput.WithCountPer`, the `INTERVAL` type with
`WithIntervalMinutes`; they need a Tracer that supports them, otherwise `Create`
returns `ErrCountLimitsUnsupported` and the limit stays a DRAFT) are in the same mapping.

`c.Reservations` is **deprecated**: the Tracer stopped serving its routes in
4.2.0, so against a Tracer from 4.2.0 on every call returns the server's 404.
It is kept unchanged for older Tracers and is planned for removal in the 7.0
major. To read the holds a validation placed, use
`c.Validations.ListReservations(ctx, validationID)` (Tracer 4.6.0+). See the
[mapping](docs/mapping/external_apis.md) for the Tracer 4.6.0 read fields and
the `scheme` and `transaction_id` list filters. With Midaz 4.7.0 and later,
`c.Validations.Evaluate` takes `Checks` and `LedgerID`
(and `OrganizationID` on a Tracer that supports policies of one organization),
`c.Validations.EvaluateProjection` sends the full projection body, and
`Validations.EvaluateRulesOnly` is deprecated in favor of `Checks` `[rules]`.

### Settlement waits

An accepted transaction (HTTP 201) is not settled. Wait on the balance effect
with `transaction.WaitForSettlement(ctx, c.V2.Balances, orgID, ledgerID,
accountID, settled)`, passing a `func(models.Balance) bool` predicate (pin the
asset on a multi-asset account). See
[`pkg/transaction`](pkg/transaction/settlement.go).

### Fee, billing, and composition builders

`models.NewFeeEstimateInput(packageID, send)`,
`models.NewBillingCalculateInput(period)`, and
`models.NewCreateHolderAccountInput(assetCode, accountType)` (each with `With*`
optionals) build the inputs for `FeeEstimates`, `BillingCalculations`, and
`Composition` respectively.

No fee or billing input carries a ledger. Every fee/billing route is
ledger-scoped in its path, and the server rejects a request body that also
names a ledger.

A Midaz v4.2+ fee package can require metadata pairs on the transaction:
`models.FeePackage.MetadataSelector` exposes them. A posting built from
`correlation.Correlation` carries a client-chosen label in `FeeContext`,
emitted as `feeContext` and checked by `correlation.ValidateFeeContext`
(`^[a-z][a-z0-9_]{0,49}$`); a package whose selector is
`{"feeContext": "<label>"}` prices that posting. See
[`docs/mapping/external_apis.md`](docs/mapping/external_apis.md).

Midaz 4.6.0 adds optional fields to the fee and billing packages. A fee package
carries `Rounding` (`models.FeeRounding`, set with `WithRounding` on create and
update). A billing package carries `Timezone` and, on a maintenance package,
`Accounting` (set with `WithTimezone` and `WithAccounting` on create), and each
`models.BillingCalculationResult` returns its package's `Timezone`. The `FeePackages` and `BillingPackages` listings send
`SortDirection` as `sort_order`. A caller that sets none of these sends the same
bodies and queries as before.

On Midaz 4.9.0 and later, `UpdateBillingPackageInput` also edits a maintenance
package's fee amount, receiving account, account target, deferrable flag and
accounting. The timezone and a volume package's terms stay fixed.

On Midaz 4.7.0 and later, `UpdatePackageInput.WithoutDescription()` (field
`ClearDescription`) clears a fee package description by sending
`"description": null`. It cannot be combined with `WithDescription`, and
`WithDescription("")` still sends the empty string, as before.

On Midaz 4.9.0 and later, `UpdatePackageInput.WithoutFeeRouteFrom(key)` and
`WithoutFeeRouteTo(key)` clear the stored debit or credit route of one fee and
keep the fee. A nil or empty route in `WithFees` keeps the stored one. An older
ledger refuses an update that clears a route with `400` `0053` and changes
nothing.

### Server version and fee mode

Midaz v4 applies fees inside the ledger; v3 does not. Ask the ledger which
line it runs before picking who charges the fee:

```go
v, err := c.ServerVersion(ctx)  // GET <LedgerURL>/version; err non-nil iff no usable answer
mode := midaz.ResolveFeeMode(v) // FeeModeNative (/v2, ledger fees) iff Known && version >= 4.1.0, else FeeModeLegacy (/v1)
```

Resolve once at boot, refresh on a ticker, and keep the last mode when a
refresh fails. See [`docs/server-version.md`](docs/server-version.md) and
[`examples/11-server-version/`](examples/11-server-version/).

`midaz.NewCRMReader` reads CRM holders and instruments from either the
standalone CRM 3.x (`/v1`) or the CRM embedded in the ledger 4.x (`/v2`),
picked from the `/version` served at the CRM URL; see
[`docs/server-version.md`](docs/server-version.md#crm-api).

`midaz.ReadServerVersion(ctx, doer, tracerURL)` reads the same route on a
Tracer URL (not the ledger URL); `midaz.SupportsRulesOnly(v)` says whether that
Tracer serves `Validations.EvaluateRulesOnly`. See
[`docs/mapping/external_apis.md`](docs/mapping/external_apis.md).

### Pagination

Every list method ships in three flavors:

```go
// One page, you decide when to advance.
page, err := c.V2.Accounts.List(ctx, orgID, ledgerID, opts)

// iter.Seq2 over every item across every page (SDK handles paging).
for acc, err := range c.V2.Accounts.All(ctx, orgID, ledgerID, opts) {
    if err != nil { return err }
    process(acc)
}

// iter.Seq2 over page envelopes (with metadata for checkpointing).
for batch, err := range c.V2.Accounts.Pages(ctx, orgID, ledgerID, opts) {
    if err != nil { return err }
    log.Printf("page %d: %d items", batch.Pagination.Page, len(batch.Items))
}
```

Page-based and cursor-based endpoints use separate opts types. See
[`examples/05-listing-pages/`](examples/05-listing-pages/) and
[`examples/04-listing-cursor/`](examples/04-listing-cursor/).

The operations list of an account takes a sort key, `SortBy` on
`models.OperationsListOpts` (alias of `models.AccountOperationsListOpts`), sent
as `sort_by` by `c.V1.Operations`, `c.V1.Accounts` and `c.V2.Operations`:

```go
opts := models.OperationsListOpts{
    CursorListOpts: models.CursorListOpts{Limit: 50},
    SortBy:         models.OperationsSortByCreatedAt,
}

for op, err := range c.V2.Operations.ListOperationsAll(ctx, orgID, ledgerID, accountID, opts) {
    if err != nil { return err }
    process(op)
}
```

- Accepted keys: `models.OperationsSortByID` (`id`, the server default) and
  `models.OperationsSortByCreatedAt` (`created_at`: creation date, then id).
  Like the server, the SDK compares them case-insensitively and ignores
  surrounding whitespace; the value is sent as written. Any other value is
  refused before the request with a validation error
  (`errors.IsValidationError`). An empty `SortBy` sends no `sort_by`.
- Requires Midaz 4.3.0 or newer. An older server ignores the parameter and
  returns the default (id) order without error; the SDK does not check the
  server version first.
- A cursor belongs to the sort key it was issued with. `All` and `Pages` send
  the same key on every page; passing a cursor with a different key is refused
  by the server with status 400 and code `0082` (`errors.GetStatusCode`,
  `(*errors.Error).APICode`).

The instruments list of a holder (`c.V2.Instruments`) narrows by banking
details, regulatory participant document and related party, through six fields
on `models.InstrumentFilters`:

```go
opts := models.InstrumentsListOpts{
    Filters: models.InstrumentFilters{
        BankingDetailsAccount: "111111",
        RelatedPartyRole:      models.RelatedPartyRoleLegalRepresentative,
    },
}

for instrument, err := range c.V2.Instruments.ListAll(ctx, orgID, holderID, opts) {
    if err != nil { return err }
    process(instrument)
}
```

- `BankingDetailsAccount`, `BankingDetailsBranch`, `BankingDetailsIBAN`,
  `RegulatoryFieldsParticipantDocument` and `RelatedPartyDocument` are sent as
  `banking_details_account`, `banking_details_branch`, `banking_details_iban`,
  `regulatory_fields_participant_document` and `related_party_document`, as
  written. The server matches each one exactly against the stored value
  (case-sensitive, no CPF/CNPJ formatting stripped), so the SDK does not
  validate or reformat them. Midaz 4.7.0 and later match
  `BankingDetailsAccount` and `BankingDetailsBranch` with or without
  surrounding spaces; earlier servers, and `BankingDetailsIBAN` on every
  version, match the stored value exactly.
- `RelatedPartyRole` is sent as `related_party_role` and MUST be exactly one of
  `models.RelatedPartyRolePrimaryHolder` (`PRIMARY_HOLDER`),
  `models.RelatedPartyRoleLegalRepresentative` (`LEGAL_REPRESENTATIVE`) or
  `models.RelatedPartyRoleResponsibleParty` (`RESPONSIBLE_PARTY`). The server
  answers a lowercase, padded or unknown role with an empty list and ignores a
  whitespace-only one (every instrument comes back), so the SDK refuses all of
  them before the request with a validation error (`errors.IsValidationError`).
- An unset filter is not sent; all set filters travel together and on every
  page of `ListAll` / `ListPages`.
- `Type` is not a filter: the ledger does not apply it, so it adds no
  narrowing, and the SDK refuses a set `Filters.Type` before the request with a
  validation error (`errors.IsValidationError`). Clear it and keep `Document` or
  the six filters above, or filter client-side on the returned `Type`.

The holders list of an organization (`c.V2.Holders`) narrows by two fields on
`models.HoldersFilters`:

- `Document` and `ExternalID` are sent as `document` and `external_id`;
  `IncludeDeleted` adds soft-deleted holders.
- Name and status are not filters: the ledger ignores both, so they add no
  narrowing, and the SDK refuses a set `Filters.Name` or `Filters.Status`
  before the request with a validation error (`errors.IsValidationError`), on
  `All` and `Pages` too. Clear only those two and keep `Document` and
  `ExternalID`.

### Idempotency

Random keys are off by default. Without an integrator key, a `/v1` annotation,
block or unblock create sends an `X-Idempotency` derived from the request
(SHA-256 of method, path and body): the three share one body shape and the
ledger's `/v1` keyless slot ignores the action, so a body-only slot would
refuse an unblock after a block with the same input (`0084`). The same request
sent again, even from a new SDK call after a timeout, is answered with the
first outcome, or processed once if the first attempt never completed. A
`/v1` json, inflow or outflow create, a `/v2` transaction create, a holder
create and an instrument create send no key: the ledger dedupes them by body. Two intentional
transactions with byte-identical bodies inside the ledger's idempotency
window are therefore answered with the first one, so pass a distinct key for
each intentional duplicate:

```go
import "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"

// Stable key for at-least-once producers (saga steps, outbox rows, UI submissions):
ctx := sdkctx.WithIdempotencyKey(ctx, "tx-2026-05-06-001")

// Opt in to a random SDK-generated key per request (the previous default):
//   midaz.WithIdempotency(true)  or  MIDAZ_IDEMPOTENCY=true
// and suppress that random key for one call (a /v1 annotation, block or unblock derived key still goes out) with:
ctx := sdkctx.WithoutAutoIdempotency(ctx)
```

See
[`examples/06-idempotency/`](examples/06-idempotency/).

A holder-account create (`c.V2.Composition.CreateHolderAccount`) sends the
context key as `X-Idempotency` and the context TTL, in seconds, as `X-TTL`;
by default, without a key, it sends neither. The server honours both from
Midaz 4.3.0:

```go
ctx = sdkctx.WithIdempotencyTTL(sdkctx.WithIdempotencyKey(ctx, "holder-acct-001"), 120)
resp, err := c.V2.Composition.CreateHolderAccount(ctx, orgID, ledgerID, holderID, input)
```

### Errors

Every error is a `*pkg/errors.Error`. Use the typed predicates or
`errors.As` for structured field access:

```go
import sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"

acc, err := c.V2.Accounts.Get(ctx, orgID, ledgerID, accountID)
if err != nil {
    switch {
    case sdkerrors.IsNotFoundError(err):
        return fmt.Errorf("account not found: %w", err)
    case sdkerrors.IsAuthError(err):
        return fmt.Errorf("re-authenticate: %w", err)
    case sdkerrors.IsValidationError(err):
        return fmt.Errorf("input invalid: %w", err)
    case sdkerrors.IsNetworkError(err):
        return fmt.Errorf("transient transport: %w", err) // transient; retry writes only with an idempotency key
    }
}
```

Or walk fields:

```go
var sdkErr *sdkerrors.Error
if errors.As(err, &sdkErr) {
    log.Printf("op=%s resource=%s code=%s retryable=%v",
        sdkErr.Operation, sdkErr.Resource, sdkErr.Code, sdkErr.Retryable())
}
```

`Retryable()` is the canonical retry-policy source: it follows `Category`,
except a canceled request, a fenced answer and a 2xx whose body could not be
read, which answer `false`. Use it instead of re-implementing a category switch
in consumer code. On a write, neither answer says whether something was
written: resend only with the same idempotency key and body within `X-TTL`
([full conditions](docs/errors.md#retry-behavior)), otherwise check the state.

When a Ledger or Tracer facade returns the 401 after a Bearer refresh was
refused, inspect the operation and the exchange separately. For example,
Payments can distinguish a missing account from a 404 on the token endpoint:

```go
// err is the error returned by the facade. errors is the standard library package.
if status, ok := sdkerrors.ActualHTTPStatus(err); ok {
    log.Printf("account request: HTTP %d", status)
}
if cause, ok := sdkerrors.TokenRefreshCause(err); ok {
    var tokenErr *auth.AccessManagerTokenRequestError // pkg/auth
    if errors.As(cause, &tokenErr) {
        if status := tokenErr.StatusCode(); status != 0 {
            log.Printf("Access Manager token response: HTTP %d", status)
        } else {
            log.Print("Access Manager token request failed before any HTTP response")
        }
    }
} else if sdkerrors.IsNotFoundError(err) {
    log.Print("account not found")
}
```

A 401 from the resource can accompany a 401, 403, or 404 from Access Manager, a definitive refusal. A 200 from Access Manager
can also carry an invalid token document. A local credential-source failure is
recognizable with `errors.Is(cause, sourceErr)`. A 429, a 503 or a token request
with no HTTP response surfaces as the token error itself
(`auth.IsAccessManagerTokenFetchError(err)` is true and `TokenRefreshCause` is
false); see [`docs/errors.md`](docs/errors.md).

`sdkerrors.IsPartnerRefusal(err)` and `sdkerrors.GetPartnerRefusalReason(err)`
tell you the Ledger refused the partner a call was relayed for (`AUT-1016` to
`AUT-1019`), and why. See [`docs/errors.md`](docs/errors.md#domain-specific-error-predicates).

### Logging

Inject a `*slog.Logger`:

```go
import "log/slog"

logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
c, err := midaz.New(
    midaz.WithEnvironment(midaz.EnvironmentLocal),
    midaz.WithAnonymous(),
    midaz.WithLogger(logger),
)
```

Adapters for zap, zerolog, logrus all go through `slog.Handler`. See
[`docs/logging.md`](docs/logging.md) and [`examples/08-logging-slog/`](examples/08-logging-slog/).

### Retries

Default policy: 3 retries, exponential backoff with 25% jitter, retryable
on transport errors + 5xx + 408 + 425 + 429. Customize:

Unsafe methods (`POST`, `PUT`, `PATCH`, `DELETE`) retry only when
`X-Idempotency` is present, or when the request is a transaction, holder or
instrument create (the SDK derives a key for `/v1` annotation, block and unblock, and the ledger
dedupes the rest by body when no key is sent). Any
other keyless unsafe request is sent once. `BillingPackages.Update` and
`V2.CustomFieldDefinitions.Create` are sent once even with a key. The SDK generates a key only with
`WithIdempotency(true)` / `MIDAZ_IDEMPOTENCY=true`.

A write whose 5xx carries `X-Idempotency-Fenced` (any value, including
`false`) is not retried further: the server says the write may have landed, so
the caller gets that 5xx, even with `WithCustomRetryPolicy`.
Reads ignore the header.

```go
import "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry"

c, err := midaz.New(
    midaz.WithEnvironment(midaz.EnvironmentLocal),
    midaz.WithAnonymous(),
    midaz.WithRetryOptions(
        retry.WithMaxRetries(5),
        retry.WithInitialDelay(200*time.Millisecond),
    ),
)
```

Or `WithCustomRetryPolicy(func(*Response, error) bool)` for arbitrary
predicates. Disable with `WithoutRetries()`. See [`examples/07-retries/`](examples/07-retries/).

### Observability (OpenTelemetry)

```go
import "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/observability"

provider, err := observability.New(ctx,
    observability.WithServiceName("payments-api"),
    observability.WithEnvironment("production"),
    observability.WithComponentEnabled(true, true, true), // tracing, metrics, logs
)
if err != nil { return err }
defer provider.Shutdown(ctx)

c, err := midaz.New(
    midaz.WithEnvironment(midaz.EnvironmentProduction),
    midaz.WithAccessManager(am),
    midaz.WithObservabilityProvider(provider),
)
```

Facade calls to Midaz (`client.V1.*`, `client.V2.*`) propagate the trace context
in `ctx` through your global OTel propagator (nothing is added without one).
SDK HTTP spans come only from `observability.NewHTTPMiddleware` on a transport
you wrap. Without a collector endpoint the SDK's tracer, meter and propagator
are your process's OTel globals
([configuration §2.2](docs/configuration.md#22-the-one-exception-withobservabilityoptions-and-withobservabilityprovider)).
Business logs carry safe IDs only — never payloads, names, addresses, or auth
headers. See [`examples/10-observability-otel/`](examples/10-observability-otel/).

### Multi-tenancy

```go
c, err := midaz.New(
    midaz.WithEnvironment(midaz.EnvironmentProduction),
    midaz.WithAccessManager(am),
)
```

Tenant scope is derived from the Access Manager/JWT claims used to obtain the
token. The SDK does not expose tenant configuration and does not send
`X-Tenant-ID`; use separate Access Manager credentials/token context when tenant
scope differs.

See [`docs/multi-tenancy.md`](docs/multi-tenancy.md).

A plugin that calls the Ledger on behalf of a partner can relay the partner's
token in `X-Lerian-Actor` with `midaz.WithActorRelay` (off by default; Ledger
plane only). See [`docs/auth.md`](docs/auth.md#relaying-the-partner-actor-to-the-ledger).

### Testing with mocks

Depend on a narrow interface you declare yourself — only the methods you call.
`c.V2.Accounts` (and the other accessors) satisfy it structurally in production, and
a tiny local mock satisfies it in tests ("accept interfaces, return structs"):

```go
// The narrow slice of the Accounts accessor your code needs.
type accountSource interface {
    GetByAlias(ctx context.Context, orgID, ledgerID, alias string) (*models.Account, error)
}

type mockAccounts struct {
    getByAlias func(ctx context.Context, orgID, ledgerID, alias string) (*models.Account, error)
}

func (m *mockAccounts) GetByAlias(ctx context.Context, orgID, ledgerID, alias string) (*models.Account, error) {
    return m.getByAlias(ctx, orgID, ledgerID, alias)
}

func TestMyHandler(t *testing.T) {
    svc := &mockAccounts{
        getByAlias: func(_ context.Context, _, _, _ string) (*models.Account, error) {
            return &models.Account{ID: "acc-1"}, nil
        },
    }
    // ... inject svc into your code under test; in production pass c.V2.Accounts.
}
```

See [`examples/09-testing-with-mocks/`](examples/09-testing-with-mocks/) for a full worked example.

## Environment variables

The SDK reads env vars only when `config.FromEnvironment()` is in the
option chain — there is no implicit env-var loading. The authoritative
templates are [`.env.example`](.env.example) (alias of
[`.env.local.example`](.env.local.example)) and
[`.env.production.example`](.env.production.example). Copy one with
`make set-env` and edit in place.

| Variable | Type | Effect |
|---|---|---|
| `MIDAZ_ENVIRONMENT` | `local\|development\|production` | Selects per-environment URL defaults |
| `MIDAZ_BASE_URL` | URL | Host base. The Ledger plane uses it as-is (the SDK versions each Ledger path itself, so a `/v1` or `/v2` suffix is rejected); the Tracer plane gets `/v1` appended |
| `MIDAZ_LEDGER_URL` | URL | Specific override for the Ledger plane (onboarding + transactions). Wins over `MIDAZ_BASE_URL` |
| `MIDAZ_TRACER_URL` | URL | Specific override for the Tracer plane. Derived from `MIDAZ_BASE_URL` when unset |
| `MIDAZ_TRACER_API_KEY` | string | **Optional** `X-API-Key` for the Tracer plane. When unset, the Tracer plane shares the Ledger Bearer token |
| `MIDAZ_TIMEOUT` | int (seconds) | HTTP client timeout |
| `MIDAZ_MAX_RETRIES` | int | Maximum retry attempts |
| `MIDAZ_DEBUG` | bool | Verbose SDK logging |
| `MIDAZ_IDEMPOTENCY` | bool | Opt in (`true`) to a random SDK-generated `X-Idempotency`; default `false` |
| `MIDAZ_ERROR_EXPOSE_BODY` | bool | Include the raw response body inside `*pkg/errors.Error` |
| `PLUGIN_AUTH_ENABLED` | bool | **Sentinel** — must be set for the four Access Manager vars below to take effect |
| `PLUGIN_AUTH_ADDRESS` | URL | Access Manager endpoint |
| `MIDAZ_CLIENT_ID` | string | OAuth client ID |
| `MIDAZ_CLIENT_SECRET` | string | OAuth client secret |
| `MIDAZ_ACCESS_MANAGER_ALLOW_INSECURE_HTTP` | bool | Permit plain HTTP to the Access Manager. Local development only |
| `MIDAZ_ALLOW_INSECURE_HTTP` | bool | Permit plain HTTP to the Ledger / Tracer service URLs for non-loopback hosts. Intended for Kubernetes cluster-internal services (`*.svc.cluster.local`) reached over the cluster mesh and dev/test deployments behind a controlled network boundary. Leave false for public-internet deployments; rejected at validation time when `MIDAZ_ENVIRONMENT=production` |

The `User-Agent` header is fixed by the SDK to `midaz-go-sdk/<version>`;
override programmatically with `midaz.WithUserAgent` if needed. See
[`docs/configuration.md`](docs/configuration.md) for the full matrix and
precedence rules.

## Documentation

- [`docs/auth.md`](docs/auth.md) — authentication setup and migration
- [`docs/configuration.md`](docs/configuration.md) — every available SDK option, both layers
- [`docs/multi-tenancy.md`](docs/multi-tenancy.md) — tenant routing
- [`docs/server-version.md`](docs/server-version.md) — Midaz version detection and fee mode
- [`docs/logging.md`](docs/logging.md) — `*slog.Logger` contract + adapter recipes
- [`docs/pagination.md`](docs/pagination.md) — pagination contract
- [`docs/errors.md`](docs/errors.md) — error categories, codes, retry boundaries
- [`docs/examples.md`](docs/examples.md) — runnable example index
- [`pkg.go.dev/github.com/LerianStudio/midaz-sdk-golang/v6`](https://pkg.go.dev/github.com/LerianStudio/midaz-sdk-golang/v6) — generated API reference

Generate docs locally:

```bash
make docs       # plain-text package indexes to docs/godoc/
make godoc      # interactive server at http://localhost:6060
```

## Examples

See [`examples/README.md`](examples/README.md) for the full numbered list
with a Start-Here / Common workflows / Behavior & resilience / Testing &
observability / Reference structure. Highlights:

- [`examples/01-hello-world/`](examples/01-hello-world/) — minimum-viable shape (~17 body lines)
- [`examples/02-auth/`](examples/02-auth/) — Access Manager authentication
- [`examples/03-end-to-end/`](examples/03-end-to-end/) — org → ledger → account → transaction
- [`examples/06-idempotency/`](examples/06-idempotency/) — idempotency mode reference
- [`examples/07-retries/`](examples/07-retries/) — retry policies
- [`examples/08-logging-slog/`](examples/08-logging-slog/) — `*slog.Logger` integration
- [`examples/09-testing-with-mocks/`](examples/09-testing-with-mocks/) — unit-testing pattern
- [`examples/10-observability-otel/`](examples/10-observability-otel/) — OpenTelemetry
- [`examples/mass-demo-generator/`](examples/mass-demo-generator/) — production-shaped data generator at scale
- [`examples/workflow-with-entities/`](examples/workflow-with-entities/) — every public service through full CRUD

Run the demo data generator:

```bash
make demo-data
# or
DEMO_NON_INTERACTIVE=1 go run ./examples/mass-demo-generator --org-locale=br
```

Build all examples:

```bash
make examples-test
```

## Testing

```bash
make test                    # unit tests
make coverage                # HTML coverage report under artifacts/
make verify-sdk              # reference and API compatibility checks, config parity, codegen and godoc drift, examples
make examples-test           # build every example, run example tests
make ci                      # full local pipeline: tidy + fmt + lint + gosec + test + verify-sdk
```

## Contributing

Contributions are welcome. See [`CONTRIBUTING.md`](CONTRIBUTING.md) for guidelines.

## License

This project is licensed under the Elastic License 2.0. See [`LICENSE.md`](LICENSE.md) for details.

Copyright 2025 Lerian Studio
