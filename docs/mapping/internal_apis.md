# Midaz Go SDK internal API map

This map is for SDK maintainers. It describes the implementation structure behind the public API. SDK consumers should prefer [external_apis.md](./external_apis.md).

## Runtime architecture

The current SDK is organized around a root client and an entity layer:

1. `midaz.Client` owns configuration, observability, lifecycle, and service initialization.
2. `pkg/config.Config` resolves service URLs, Access Manager settings, retry/debug options, HTTP client, and observability provider.
3. `entities.Entity` exposes the accessors used by consumers, with the ledger-plane ones grouped by server version (`Entity.V1`, `Entity.V2`).
4. **Every** resource is a concrete `*xFacade` struct over a generated plane client. There are no interface-backed private entities and no hand-rolled HTTP left: `balancesEntity`, `operationsEntity` and `aliasesEntity` are gone, along with `BalancesService`, `OperationsService` and `AliasesService`.
5. `entities.HTTPClient` no longer serves any resource. It survives only because `(*Entity).GetEntityHTTPClient` hands it to callers for debug / user-agent / retry tuning; no request traffic routes through it.
6. `models` contains public request/response structures, Midaz model aliases, list options, pagination metadata, and builder helpers.

The SDK does not currently use the older `apiClient`, `httpClient`, or per-resource `organizationClient` style architecture.

### Facade layer

Ledger-plane accessors are grouped by the server version that serves them: `V1Services` (15 members) and `V2Services` (30). Both groups are held on `Entity` **by value**, not by pointer — a hand-rolled zero-value `&Entity{}` is legal, and with a value group its members are simply nil there, so the idiomatic `e != nil && e.V1.Accounts != nil` guard holds. A pointer group would panic one level below what that check can see.

Every accessor is a concrete facade struct (`*accountsFacade`, `*accountsV2Facade`, ...) over the generated ledger plane client (`internal/genledger.ClientWithResponses`). Tracer-plane accessors (`Rules`, `Limits`, `Bindings`, `Validations`, `Reservations`, `AuditEvents`, `TracerDashboards`, `Policies`) stay flat on `Entity` over `internal/gentracer` — the Tracer serves one surface and versions itself in its base URL.

Facades are **unexported concrete types**, and the generated mocks are gone (`entities/mocks/` no longer exists). A consumer that needs to substitute an accessor declares a narrow consumer-side interface naming only the methods it calls — the pattern `pkg/integrity` uses for its `balancesGetter` / `accountsGetter`.

#### No facade reads through a generated `*WithResponse` parser

Every read, write and delete goes through the raw generated call plus a shared decode helper (`readOne` / `readList` / `readSlice` / `deleteResource` / `readRawResponse`). This is load-bearing rather than stylistic: the generated `Parse*Resp` functions unmarshal the body themselves whenever the content type says json, which fails *before* any facade logic runs. Three consequences the raw path avoids:

- A gateway **403 or 404 carrying an empty body** kept its real status instead of failing inside the parser's unmarshal and arriving as an SDK-internal 500. A caller can again tell "you are not allowed" from "it is not there".
- A 2xx the SDK reads in full and cannot decode is a **response-decode** error ("the server answered and the answer is unreadable", so on a write the operation may already have taken effect), not an SDK-internal fault.
- A non-UUID id in a single-object response no longer reports as an SDK bug.

A 2xx carrying **no resource** (`null`, `{}`, empty, whitespace) is refused rather than decoded into a zero-valued object with a nil error — on lists too, where it previously produced an empty page with no next cursor, so a caller walking a ledger concluded it was empty. Bare-array reads are deliberately exempt from the object guard: Go marshals a nil slice as the literal `null`, so there `null` is what a handler with no results legitimately emits.

Response bodies are capped at 10 MiB (`maxHTTPResponseBodyBytes`).

The invariant is enforced structurally rather than by review: `TestNoFacadeCallsAGeneratedParser` parses every non-test file in `entities/`, matches each selector against the operations read out of both generated clients, and refuses any facade naming a `*WithResponse` spelling. Sibling scans enforce the delete seam, the idempotency stamp, the path-id guard, and one-spelling-per-endpoint on V2.

## Root client internals

`midaz.Client` includes:

- `Entity *entities.Entity` - Initialized by `midaz.New(...)` when configuration validates; promoted service fields are also available directly on the client.
- `config *config.Config` - Resolved SDK configuration.
- `observability observability.Provider` - Optional tracing, metrics, and logging provider.
- `customRetryPolicy func(*http.Response, error) bool` - Optional retry predicate propagated to the entity HTTP client.
- `ctx context.Context` - Client base context used by client-level helpers and observability setup.

HTTP client ownership lives in `pkg/config.Config` and `entities.HTTPClient`, not directly on `midaz.Client`.

Entity initialization happens inside `midaz.New(...)` with an explicit auth posture such as `midaz.WithAccessManager(...)` or `midaz.WithAnonymous()`.

## Configuration flow

Configuration is explicit:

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

`config.FromEnvironment()` reads:

- `MIDAZ_ENVIRONMENT`
- `MIDAZ_BASE_URL`
- `MIDAZ_LEDGER_URL`
- `MIDAZ_TRACER_URL`
- `MIDAZ_TRACER_API_KEY`
- `MIDAZ_TIMEOUT`
- `MIDAZ_DEBUG`
- `MIDAZ_MAX_RETRIES`
- `MIDAZ_IDEMPOTENCY`
- `MIDAZ_ERROR_EXPOSE_BODY`
- `MIDAZ_ALLOW_INSECURE_HTTP` — Ledger/Tracer planes; loaded BEFORE the three URL variables, which is what makes a cluster-internal `http://…svc.cluster.local` URL parse. Set through `config.WithAllowInsecureHTTP` / `midaz.WithAllowInsecureHTTP` when the URLs come from code instead, where the ordering is the caller's to get right. `Validate` refuses it together with `EnvironmentProduction`.
- `MIDAZ_ACCESS_MANAGER_ALLOW_INSECURE_HTTP` — the auth plane's own knob, independent of the one above.
- `PLUGIN_AUTH_ENABLED`
- `PLUGIN_AUTH_ADDRESS`
- `MIDAZ_CLIENT_ID`
- `MIDAZ_CLIENT_SECRET`

Access Manager configuration uses `auth.AccessManager` and `config.WithAccessManager`. `MIDAZ_AUTH_TOKEN` is not part of `config.FromEnvironment()`.

`MIDAZ_ENVIRONMENT` recomputes default service URLs unless `MIDAZ_BASE_URL` or a service-specific URL has already been set. Explicit service URLs take precedence. The entity layer normalizes them per plane: the Ledger URL stays bare (its version rides inside each operation path, and a `/v1` or `/v2` suffix is rejected), while the Tracer URL is normalized to include `/v1`.

## Service URL model

The entity layer receives a service URL map with exactly **two** keys, one per plane:

- `onboarding` (`config.ServiceOnboarding`) — the Ledger plane, resolved from `Config.LedgerURL` (`WithLedgerURL` / `MIDAZ_LEDGER_URL`).
- `tracer` (`config.ServiceTracer`) — the Tracer plane, resolved from `Config.TracerURL` (`WithTracerURL` / `MIDAZ_TRACER_URL`).

The `transaction` and `crm` keys are **gone**. `transaction` was a phantom: after the facade migration nothing read it to build a request, yet config validation still required it — a mandatory key with no effect. `crm` went with the alias service, since Midaz folded those resources into the ledger surface. Neither ever existed as an environment variable; both were internal labels only.

`onboarding` is a rename candidate — it is the last place the pre-two-plane service naming survives, and it now labels a whole plane rather than one service.

## Entity service implementations

Every ledger resource is served by a facade accessor described in
[external_apis.md](./external_apis.md) — a concrete unexported `*xFacade` struct
over the generated plane client, with no public interface and no private
implementation type. The interface-backed trio is gone: `balancesEntity`,
`operationsEntity` and `aliasesEntity`, and with them `BalancesService`,
`OperationsService` and `AliasesService`.

Balances and operations were migrated onto the generated client; aliases was
deleted outright, because the server serves no alias route at any version — the
resource was renamed to instruments and is /v2 only.

## Transport pattern

Transport cross-cutting concerns live on the generated plane clients' request
editors and the shared `*http.Client` built for each plane, **not** on
`entities.HTTPClient`, which no longer carries request traffic:

- Adds authorization after Access Manager resolves a token. The Tracer plane can authenticate with an `X-API-Key` (`MIDAZ_TRACER_API_KEY`) instead of the shared Bearer token.
- Adds idempotency keys — generated only when opted in (`MIDAZ_IDEMPOTENCY=true`), or caller-supplied via `sdkctx.WithIdempotencyKey(ctx, key)` / an input's `IdempotencyKey` field.
- Injects OpenTelemetry trace context and baggage into outbound HTTP headers when observability is enabled.
- Applies retry behavior for retryable responses and transient network failures.
- Avoids retrying unsafe methods unless `X-Idempotency` is present or the ledger dedupes the create by body.
- Converts HTTP failures into `pkg/errors` structured errors, decoding both RFC 9457 problem documents and the /v1 legacy error shape (`message` / `fields` / `entityType`).
- If a Bearer refresh fails transiently after a wire 401, the auth transport drains the 401 and returns the token error, with no cause. If it is refused for good (or fails locally), the auth transport carries the cause on a private copy of that response's request. The retry policy still sees the resource response. When the facade decodes the final response, it associates that attempt's cause with the new SDK error for `TokenRefreshCause`. A body-read failure takes precedence on paths that return it.
- Attaches raw, unredacted, truncated upstream 4xx/5xx response bodies to structured errors when error body exposure is enabled.
- Emits debug logs when `MIDAZ_DEBUG=true` or debug options are enabled.
- Refuses any cross-origin redirect (`ValidatePlaneRedirect`) and caps a response body at 10 MiB.

## Request path construction

Paths are **generated**, not hand-built: `scripts/generate-clients.sh` renders `api/ledger.openapi.yaml` and `api/tracer.openapi.yaml` (copies of `components/{ledger,tracer}/api/openapi.huma.yaml`: both from Midaz v4.9.0-beta.55, commit 5428998e3e9771d7a645595ee2de1a12db6bcf62) into `internal/genledger` and `internal/gentracer`, and each facade calls the generated request builder for its operation. `make check-codegen-drift` fails if the committed clients stop reproducing from the specs. No facade concatenates a path.

`specdowngrade` also empties an inline `oneOf` on a `application/problem+json` response schema (the Tracer `409` of a write that can open a change request): oapi-codegen names that union differently where it declares and where it uses it.

The Tracer approval reads (`ApprovalSettings`, `ChangeRequests`) call `getApprovalSettings`, `listChangeRequests` and `getChangeRequest`. The covered writes pass `nil` for the generated `X-Action-Assertion` parameter: the key touch is a person's. A `409`/`0642` carries the request in the problem's `details` member, which `DecodeProblemJSON` keeps only as sent, for `TracerChangeRequestJSON`; it names people, so none of it reaches `Error.Details`. `models.Rule.Stop` reads the rule's `stop` member.

The Tracer review holds (`ReviewHolds`) call `getReviewHolds` and `updateReviewHolds` at `/review-holds`. The Tracer puts no idempotency guard on the `PATCH`, so it passes no request editor, is listed in `unstampedWrites` and is sent once.

The Tracer client also carries the five HTTP reservation operations (`createReservation`, `confirmReservation`, `releaseReservation`, `confirmReservationByTransaction`, `releaseReservationByTransaction`) and their three response schemas, which the v4.6.0 spec no longer declares: Tracer serves those routes up to 4.1.x and answers `404` since it stopped mounting them on HTTP in Midaz commit `ab714fd04`, first released in v4.2.0 (its betas included), while the `Reservations` facade is part of the SDK 6.x contract. They live in the local fragment `api/tracer.legacy-reservations.openapi.yaml`, copied verbatim from the midaz v4.1.3 spec, which `scripts/generate-clients.sh` merges into the Tracer spec with `internal/cmd/specoverlay` before generating. The merge only appends: a path or schema the server spec already declares stops the generation before any client is rewritten. The fragment goes away when the SDK retires the `Reservations` facade. The facade is deprecated and planned for removal in the 7.0 major; `Validations.ListReservations` reads the holds of a validation through `listValidationReservations` (`GET /validations/{validation_id}/reservations`, v4.6.0).

The Tracer list facades send `scheme` (rules, limits, validations and audit events) and `transaction_id` (validations) only when the filter is not empty, so a list without them sends the same query as before.

Rule and limit versions (Midaz 4.7.0 and later) call `publishRuleVersion`, `listRuleVersions`, `publishLimitVersion` and `listLimitVersions` at `POST /v1/{rules|limits}/{id}/publish` and `GET /v1/{rules|limits}/{id}/versions`; `Update` sends the `draft` query only when `UpdateRuleInput.Draft` or `UpdateLimitInput.Draft` is set, and `Publish` always sends `draftVersion` (required since the 2026-12 spec; a missing or non-positive `PublishVersionOpts.DraftVersion` is refused locally) and `Update` sends it only when `DraftVersion` is set on the input; `Publish` sends `X-Idempotency` through `idempotencyEditorsTracer`, as `Create` does, so it is retried when it carries a key.

The Tracer dashboards (`TracerDashboards`, Midaz v4.6.0+, read only) call `getDashboardMetrics`, `getDashboardVolume`, `getDashboardTopRules` and `getDashboardFraudTypes` at `/dashboard/metrics`, `/dashboard/volume`, `/dashboard/top-rules` and `/dashboard/fraud-types` under the Tracer base URL (so `/v1/dashboard/...` on the wire), each with the optional `period`, `start_date` and `end_date` query, sent only when the `models.DashboardWindow` field is not empty.

Limit account lines (`ListSubjects`, `PutSubject`, `DeleteSubject`, Midaz v4.8.0-beta.62) call `listLimitSubjects`, `putLimitSubject` (through `PutLimitSubjectWithBody`) and `deleteLimitSubject` at `/v1/limits/{limit_id}/subjects[/ACCOUNT/{account_id}]`. The Tracer does not put its idempotency guard on these routes, so the two writes pass no request editor, are listed in `unstampedWrites` and are sent once; after a timeout read the account's lines (`ListSubjects` by account) before writing again, since a resend is last writer wins and the DELETE answers 204 also with no line left. Only the path ids are checked locally.

Limit usage (`GetUsage`, `GetAccountUsage`) calls `getLimitUsage` at `GET /v1/limits/{limit_id}/usage`: `GetUsage` passes nil parameters, `GetAccountUsage` passes `GetLimitUsageParams{AccountId}`, which the generated client sends as `?accountId=` (Midaz v4.8.0-beta.62); both refuse an empty id before the wire and leave the UUID format to the server.

The Tracer policies (`Policies`, Midaz v4.7.0+) call `listPolicies`, `createPolicy`, `getPolicy`, `updatePolicy`, `deletePolicy`, `setPolicyRules`, `setPolicyLimits`, `publishPolicy`, `revertPolicy`, `listPolicyRevisions` and `getPolicyRevision` under `/policies` of the Tracer base URL (so `/v1/policies` on the wire). Create, publish and revert pass `idempotencyEditorsTracer` and are retried when they carry a key; update passes `idempotencyEditorsTracer` too (it names no working revision); `SetRules` and `SetLimits` name a working revision and send no key; `DeletePolicy` passes no request editor, is listed in `unstampedWrites`, and is sent once.
The Tracer bindings (`Bindings`, Midaz v4.7.0+) call `listBindings`, `createBinding`, `getEffectiveBindings`, `reorderBindings`, `getBinding`, `updateBinding` and `deleteBinding` at `/bindings`, `/bindings/effective`, `/bindings/order` and `/bindings/{binding_id}` under the Tracer base URL. Create, Update and Reorder go through the raw `...WithBody` calls with `idempotencyEditorsTracer`, so they are retried when they carry a key; Delete sends no key and is sent once; `GetEffective` sends `organization_id` only when the field is not empty; the list and the reorder decode the `{items}` envelope into a slice.

The Ledger client also carries the ten CRM custom field operations (`createCustomFieldDefinitionV2`, `listCustomFieldDefinitionsV2`, `validateCustomFieldRuleV2`, `getCustomFieldDefinitionV2`, `updateCustomFieldDefinitionV2`, `listCustomFieldDefinitionHistoryV2`, `getHolderCustomFieldValueV2`, `listHolderCustomFieldValueHistoryV2`, `getInstrumentCustomFieldValueV2` and `listInstrumentCustomFieldValueHistoryV2`) and their thirteen schemas. Midaz v4.9.0-beta.17 and later serve them.

Re-vendoring the specs onto a new Midaz tag:

1. Copy `components/ledger/api/openapi.huma.yaml` and `components/tracer/api/openapi.huma.yaml` from the target tag, unedited, over `api/ledger.openapi.yaml` and `api/tracer.openapi.yaml` (for example `git -C <midaz> show <tag>:components/<plane>/api/openapi.huma.yaml > api/<plane>.openapi.yaml`), and confirm each with `cmp`.
2. Run `make generate`, which also runs `go mod tidy`. If it stops on a fragment key the new server spec declares, delete that entry from the fragment and run it again.
3. Where a generated signature changed, adapt the facade call without changing the request it sends (for example, pass `nil` for a new optional params argument). The raw clients behind `Entity.Planes()` change with the spec; they are outside the compatibility promise.
4. Move both pins in `midaz-baseline.json` to the tag's commit and run `scripts/check-midaz-drift.sh <branch>`, which fetches `origin/<branch>` in the Midaz checkout `MIDAZ_REPO` points at. Review the diff of the tracked vocabulary files and the `contract/` module version (see Server pins below).
5. Refresh the Midaz version in this section and the list of operations without a facade, commit, and run `scripts/check-codegen-drift.sh` (`make check-codegen-drift`) to confirm the committed clients reproduce from the specs.

Every generated operation has a facade, the transaction-route alias move included (`V2.OrganizationTransactionRoutes.MoveAlias`, `moveOrganizationTransactionRouteAliasV2`, Midaz v4.8.0-beta.37+) and the ten CRM custom field operations above too (`V2.CustomFieldDefinitions` carries six of them, `V2.Holders` and `V2.Instruments` the four value reads), except the Tracer operations only a person can call, whose permission a machine credential never holds: `updateApprovalSettings`, `approveChangeRequest`, `rejectChangeRequest`, `emergencyDeactivateRule` and `computeActionHash`.

Server pins: the nested `contract/` module (`make test-contract`) compiles against Midaz commit 5428998e3e9771d7a645595ee2de1a12db6bcf62 and pins the status vocabulary and the error codes the SDK branches on, `0490` / `0491`, the Tracer refusals `0177` / `0531` / `0532` / `0535` and the Tracer policy codes between `0588` and `0604`, the write-outcome code `0605`, the expression-literal code `0606`, the alias-move codes `0607` / `0608`, the transaction-control refusal `0610`, the limit reset-time code `0611` and the received funds and account line codes `0612` to `0617`, the count limit codes `0618` / `0619`, the custom field codes `0620` to `0638`, the unique metadata index refusal `0639`, the configuration approval codes `0640` to `0645` and the policy organization code `0647` included. `scripts/check-midaz-drift.sh` diffs the `tracked_paths` in `midaz-baseline.json` (both specs plus the status and error vocabulary files) from the per-branch pin to midaz HEAD, and exits 2 naming any tracked path missing at either end. The `develop` pin is the midaz commit both spec copies come from. It is not the contract module's version.

The groups below are written **without their version prefix**. On the wire every ledger path carries one: `/v1/organizations` for a `V1.*` accessor, `/v2/organizations` for a `V2.*` one. That prefix is the whole versioning mechanism — the Ledger base URL carries none, which is why a `/v1` suffix on it is rejected at construction. Where a family is served by only one version, it is marked below.

Important path groups:

- Organizations: `/organizations`, `/organizations/{id}`
- Ledgers: `/organizations/{organizationID}/ledgers`, `/organizations/{organizationID}/ledgers/{ledgerID}`
- Ledger settings: `/organizations/{organizationID}/ledgers/{ledgerID}/settings` with `GET` and `PATCH` for the `accounting`, `overrides`, `tracer`, `crossLedger` (Midaz v4.1.0+), and `balances` (Midaz v4.5.0+) blocks.
- Accounts: `/organizations/{organizationID}/ledgers/{ledgerID}/accounts`, `/organizations/{organizationID}/ledgers/{ledgerID}/accounts/{accountID}`, `/organizations/{organizationID}/ledgers/{ledgerID}/accounts/alias/{alias}`, `/organizations/{organizationID}/ledgers/{ledgerID}/accounts/external/{assetCode}`
  - **/v2 only**, contract adopted at v4.6.0, served since v4.1.0: `POST /v2/organizations/{organizationID}/ledgers/{ledgerID}/accounts/{accountID}/close` (`closeAccountV2`), which `V2.Accounts.Close` calls with no body and decides on the status alone through `deleteResource`, and `POST /v2/organizations/{organizationID}/ledgers/{ledgerID}/accounts/block-exceptions` (`createAccountBlockExceptionsV2`), which `V2.Accounts.CreateBlockExceptions` calls through `CreateAccountBlockExceptionsV2WithBody` with the marshalled `models.CreateAccountBlockExceptionsInput`. `CloseAccountV2` passes no request editor, carries no `X-Idempotency` and is listed in `unstampedWrites` of the idempotency stamp scan. `CreateAccountBlockExceptionsV2` (like `CreateAccountPlanV2`) passes `idempotencyEditorsOnce`, which stamps the key by the create rule and marks the request with `sdkctx.WithoutHTTPRetries`. The retry layer sends both once.
- Balances: `/organizations/{organizationID}/ledgers/{ledgerID}/balances`, `/organizations/{organizationID}/ledgers/{ledgerID}/balances/{balanceID}`, `/organizations/{organizationID}/ledgers/{ledgerID}/balances/{balanceID}/history?date={date}`, `/organizations/{organizationID}/ledgers/{ledgerID}/balances/metrics/totals?balance_key={key}&asset_code={code}` (Midaz v4.4.0+, `getBalanceTotals` and `getBalanceTotalsV2`)
- Dashboards (Midaz v4.6.0+, read only): `/organizations/{organizationID}/ledgers/{ledgerID}/dashboard/assets` (`getLedgerDashboardAssets`, `getLedgerDashboardAssetsV2`, no query), `/organizations/{organizationID}/ledgers/{ledgerID}/dashboard/metrics` and `/organizations/{organizationID}/ledgers/{ledgerID}/dashboard/volume` (`getLedgerDashboardMetrics`, `getLedgerDashboardVolume` and their `V2` twins), both with the optional `period`, `start_date` and `end_date` query, each sent only when the `models.DashboardWindow` field is not empty.
- Account balances: `/organizations/{organizationID}/ledgers/{ledgerID}/accounts/{accountID}/balances`, `/organizations/{organizationID}/ledgers/{ledgerID}/accounts/{accountID}/balances/history?date={date}`, `/organizations/{organizationID}/ledgers/{ledgerID}/accounts/alias/{alias}/balances`, `/organizations/{organizationID}/ledgers/{ledgerID}/accounts/external/{assetCode}/balances`
- Assets: `/organizations/{organizationID}/ledgers/{ledgerID}/assets`
- Asset rates: `/organizations/{organizationID}/ledgers/{ledgerID}/asset-rates`, `/organizations/{organizationID}/ledgers/{ledgerID}/asset-rates/{externalID}`, and `/organizations/{organizationID}/ledgers/{ledgerID}/asset-rates/from/{assetCode}` using cursor filters (`to`, `limit`, `start_date`, `end_date`, `sort_order`, `cursor`).
- Transactions — the one family whose two surfaces differ in path SHAPE, so both are spelled out with their prefixes:
  - Reads and transitions, identical shape on both: `/v{1,2}/organizations/{organizationID}/ledgers/{ledgerID}/transactions`, `.../transactions/{transactionID}`, `.../transactions/{transactionID}/commit`, `.../cancel`, `.../revert`, `.../transactions/metrics/count`, and the transaction-scoped operation update `.../transactions/{transactionID}/operations/{operationID}`.
  - **V1 creates** are ledger-scoped, one endpoint per style: `/v1/organizations/{organizationID}/ledgers/{ledgerID}/transactions/json`, `.../inflow`, `.../outflow`, `.../annotation`, plus `.../block` and `.../unblock`.
  - **V2 creates are TOP-LEVEL** and carry no organization or ledger in the URL at all: `/v2/transactions/direct`, `/v2/transactions/hold`, `/v2/transactions/block`, `/v2/transactions/unblock`. The scope travels per leg in the body instead, and the server refuses a body whose legs name different pairs (on `block`, `unblock` and each `batch` item, and on `direct` and `hold` before v4.1 or with `crossLedger.enabled` off; the next bullet covers the cross-ledger case). The facades marshal `models.CreateTransactionV2Input` as the body, so its optional `skip` object rides on all four.
  - Since v4.1 `direct` and `hold` also accept legs in two or more pairs when every ledger involved has `crossLedger.enabled`, and answer `201` with a `CrossLedgerTransactionGroupV2` instead of one transaction. `CreateDirectCrossLedger` and `CreateHoldCrossLedger` call the same generated `CreateTransactionDirectV2WithBody` / `CreateTransactionHoldV2WithBody` builders with the same body, but stamp no scope and decode the group; the single-ledger facades keep refusing a leg in another pair. `block`, `unblock` and `batch` stay single-pair (`0499`).
  - Since v4.1 the /v2 `commit` and `revert` accept an optional body (an account-block exception grant). The facades call the generated `*WithBody` builders: `Revert` sends no body (the `Content-Type: application/json` header still goes out, and the ledger accepts it), and `RevertWithDescription` sends `{"description": ...}` as JSON only when the description is not empty. Since v4.7.0 `RevertWithInput` fills the generated `RevertV2Request` with only the set fields of `models.RevertTransactionV2Input` (`Description`, and `AccountBlockExceptionID` parsed into `openapi_types.UUID`) and sends no body when none is set; `Revert` and `RevertWithDescription` go through the same internal path with an empty input and a description-only input.
  - Since v4.6.0 the /v2 surface serves the fee list of a transaction at `/v2/organizations/{organizationID}/ledgers/{ledgerID}/transactions/{transactionID}/fees` (`getTransactionFeesV2`), which `V2.Transactions.GetFees` calls with no params, and the /v2 read by id takes an optional `include_fees` query. `V2.Transactions.Get` passes `GetTransactionV2Params{IncludeFees: "false"}` only when the context carries `sdkctx.WithoutTransactionFees`, and `nil` otherwise, which is the request it sent before.
  - Since v4.7.0 the /v2 surface serves `.../transactions/{transactionID}/reversal` (`getTransactionReversalV2`), which `V2.Transactions.GetReversal` calls with no params and no body.
  - Since v4.8.0 the /v2 surface serves `GET .../transaction-idempotency?key=K` (`getTransactionIdempotencyV2`) and `POST .../transaction-idempotency/fence?key=K` (`fenceTransactionIdempotencyV2`), which `V2.Transactions.GetIdempotencyOutcome` and `V2.Transactions.FenceIdempotencyKey` call with only the `key` slot of the generated params and no body. A request editor writes a space in the key as `%20` (a plus is `%2B`). Both cover the single-transaction create namespace only: batch and cross-ledger keys read `absent` and are not fenced. Both answer `{outcome, transactionId?}`, outcome one of `recorded`, `undetermined`, `absent`, `fenced`. The GET is a snapshot: `absent` and `fenced` prove nothing, and only the `fenced` answer of the fence itself proves that no single-transaction create under the key moved money, provided the creates were sent with `X-TTL` 604800 and the fence lands within 7 days of the first send. After `fenced`, every single-transaction create under the key answers 409 (`0084`) for at least 7 days from when the fence request reached the ledger; the fence is as durable as an acknowledged transaction (without a synchronous standby a failover can lose it). Both operations refuse a key containing the byte `0x1F` with 400 and code `0185`. The fence is idempotent, passes no request editor for `X-Idempotency`, is listed in `unstampedWrites` and is sent once. A ledger not on the PostgreSQL engine, or switching, answers 503 with code `0570`, readable as `APICode` of the SDK error; the SDK does not branch on it.
- Fee package update: since v4.7.0 the package PATCH (`updatePackageV2`) accepts `"description": null` to clear the description. `models.UpdatePackageInput.MarshalJSON` writes it only when `ClearDescription` is set (`WithoutDescription`); the facade and the bodies of every other update are unchanged. Since v4.9.0 a fee entry accepts `"routeFrom": null` and `"routeTo": null`; `MarshalJSON` writes them only for the keys in `ClearFeeRouteFrom` and `ClearFeeRouteTo`. The ledger removes a fee when its entry is exactly the zero `models.Fee`, so a new key that `Fee` always sends would turn every removal into an edit.
- Operation route update: since v4.10.0 the PATCH (`updateOperationRoute`, `updateOrganizationOperationRouteV2`) types `accountingEntries`, each of its entries and `drawOnHold` as nullable (`AccountingEntriesRequestPatch`). `models.UpdateOperationRouteInput.MarshalJSON` sends `AccountingEntriesRaw` when set, else `AccountingEntries`, whose `DrawOnHold` is a `*bool` (false removes the flag, as null does). The facades are unchanged. The `/v2` creates take `noOverdraft` since the same version, from `models.CreateTransactionV2Input.NoOverdraft`.
- Accounts by ID: since v4.7.0 `Accounts.ListByIDs` calls `listAccounts` / `listAccountsV2` with only the generated `ids` slot (form, no explode, so one comma-separated value).
- Holders by ID: since v4.7.0 `V2.Holders.ListByIDs` calls `listHoldersV2` with only the generated `ids` slot, a `*string` the SDK fills with the IDs joined by commas. It does not go through `listHoldersParams` or `listHoldersReqEditors`, so it sends no page, limit, cursor or filter.
- Operations: account-scoped reads use `/organizations/{organizationID}/ledgers/{ledgerID}/accounts/{accountID}/operations` and `/organizations/{organizationID}/ledgers/{ledgerID}/accounts/{accountID}/operations/{operationID}`. Updates are transaction-scoped through `PATCH /organizations/{organizationID}/ledgers/{ledgerID}/transactions/{transactionID}/operations/{operationID}`.
- Routes: operation route endpoints use `/organizations/{organizationID}/ledgers/{ledgerID}/operation-routes`; transaction route endpoints use `/organizations/{organizationID}/ledgers/{ledgerID}/transaction-routes`.
  - **/v2 only**, since v4.1.0, the same CRUD scoped to the organization, with no ledger in the path: `/v2/organizations/{organizationID}/operation-routes` and `/v2/organizations/{organizationID}/transaction-routes`, each with `.../{id}` for read, update and delete. `V2.OrganizationOperationRoutes` calls `listOrganizationOperationRoutesV2` (`List`, `Pages`, `All`), `createOrganizationOperationRouteV2` (`Create`), `getOrganizationOperationRouteByIDV2` (`Get`), `updateOrganizationOperationRouteV2` (`Update`) and `deleteOrganizationOperationRouteV2` (`Delete`); `V2.OrganizationTransactionRoutes` calls `listOrganizationTransactionRoutesV2`, `createOrganizationTransactionRouteV2`, `getOrganizationTransactionRouteByIDV2`, `updateOrganizationTransactionRouteV2` and `deleteOrganizationTransactionRouteV2` the same way; `MoveAlias` calls `moveOrganizationTransactionRouteAliasV2` (`PATCH .../transaction-routes/{id}/alias`) through `writeJSON` and `idempotencyEditors`. Each facade builds its list query like its by-ledger twin: `listOrganization{Operation,Transaction}RoutesV2Params` copies the `/v1` params mapping (`list{Operation,Transaction}RoutesParams`), and the same request editors (`list{Operation,Transaction}RoutesReqEditors`) ride beside it, so the same opts send the same query in both scopes; the transaction-route `alias` filter rides in its generated slot, never in an editor, so it is sent once. The writes go through `writeJSON` / `deleteResource` with `idempotencyEditors`, like the by-ledger route facades.
- Metadata indexes: list uses `/settings/metadata-indexes` with optional `entity_name`; create uses `/settings/metadata-indexes/entities/{entityName}`; delete uses `/settings/metadata-indexes/entities/{entityName}/key/{metadataKey}`. The list endpoint returns a raw `[]MetadataIndex` slice, not a paginated `ListResponse`.
- Instruments (**/v2 only** — the resource /v1 served as "aliases", renamed): `/organizations/{organizationID}/instruments`, `/organizations/{organizationID}/holders/{holderID}/instruments`, `/organizations/{organizationID}/holders/{holderID}/instruments/{instrumentID}`, `/organizations/{organizationID}/holders/{holderID}/instruments/{instrumentID}/related-parties/{relatedPartyID}`. The old `/aliases` paths exist at no version.

Supported count paths use `HEAD` and read `X-Total-Count`:

| Resource | Method | Path |
| --- | --- | --- |
| Organizations | `GetOrganizationsMetricsCount` | `/organizations/metrics/count` |
| Ledgers | `GetLedgersMetricsCount` | `/organizations/{organizationID}/ledgers/metrics/count` |
| Assets | `GetAssetsMetricsCount` | `/organizations/{organizationID}/ledgers/{ledgerID}/assets/metrics/count` |
| Portfolios | `GetPortfoliosMetricsCount` | `/organizations/{organizationID}/ledgers/{ledgerID}/portfolios/metrics/count` |
| Segments | `GetSegmentsMetricsCount` | `/organizations/{organizationID}/ledgers/{ledgerID}/segments/metrics/count` |
| Accounts | `GetAccountsMetricsCount` | `/organizations/{organizationID}/ledgers/{ledgerID}/accounts/metrics/count` |
| Transactions | `GetTransactionsMetricsCount` | `/organizations/{organizationID}/ledgers/{ledgerID}/transactions/metrics/count` |

`doCountRequest` returns an internal SDK error when `X-Total-Count` is missing, blank, non-integer, negative, or overflowing. Account types do not expose a metrics-count method because the Midaz Ledger API does not provide that endpoint for account types.

## Model compatibility layer

Several SDK inputs wrap Midaz `mmodel` types to preserve the public SDK package path while using Midaz model contracts internally. Prefer fluent constructors in examples because wrapper fields can differ from direct composite literal expectations.

Common builders:

- `models.NewCreateOrganizationInput(legalName, legalDocument)`
- `models.NewUpdateOrganizationInput()`
- `models.NewCreateLedgerInput(name)`
- `models.NewUpdateLedgerInput()`
- `models.NewUpdateLedgerSettingsInput()` with `WithRequireHolder`, `WithValidateAccountType`, `WithValidateRoutes`, `WithAllowFeeSkip`, `WithAllowHolderSkip`, `WithAllowTracerSkip`, `WithAllowDebtSettlementSkip` (Midaz 4.8.0+; an older server refuses the field), `WithTracerFailPosture`, `WithTracerMode`, `WithTracerTimeoutMs`, `WithTracerFlow` (`reserve` or `decide`, Midaz v4.7.0+; an older server refuses the field), `WithCrossLedgerEnabled` (Midaz v4.1.0+; an older server refuses the field), and `WithBalancesDeletedRetentionDays(days int64)` (Midaz v4.5.0+; an older server refuses the field). The server accepts 0 to 3650 whole days for the retention, and 0 keeps deleted balances forever and is sent explicitly; the SDK does not check the range, and the server refuses a value outside it with `400` and code `0176`.
- `models.NewCreateAccountInput(name, assetCode, accountType)`. `accountType` accepts `"external"` (Midaz v3.8.0-beta.31 and later; an older server refuses the type). For that type the server requires an alias: the SDK does not repeat that rule, so a create without an alias reaches the server and comes back as `400` with code `0009`. An alias containing `/`, such as `@external/BRL`, is refused locally by the alias format check, as for any account type.
- `models.NewUpdateAccountInput()`
- `models.NewCreateAccountTypeInput(name, keyValue)` with `WithDescription`, `WithDefaultDirection` ("credit" or "debit", Midaz v4.0.0+), and `WithMetadata`.
- `models.NewUpdateAccountTypeInput()`
- `models.NewCreateBalanceInput(key)` with `WithAllowSending`, `WithAllowReceiving`, `WithDirection`, and `WithSettings`.
- `models.NewCreateAssetInputWithType(name, code, assetType)`
- `models.NewCreateAssetInput(name, code)` - Deprecated compatibility builder; callers must set type with `WithType` before sending.
- `models.NewUpdateAssetInput()`
- `models.NewCreatePortfolioInput(entityID, name)`
- `models.NewUpdatePortfolioInput()`
- `models.NewCreateSegmentInput(name)`
- `models.NewUpdateSegmentInput()`
- `models.NewCreateTransactionInput(assetCode, amount)` - Must include `send.source` and `send.distribute` before sending, through `WithSend(...)` — the legacy operation-adaptation path was removed in v4.2. Without a key a `/v1` json, inflow or outflow create sends none and the ledger dedupes it by body; annotation, block and unblock send an `X-Idempotency` derived from the request (SHA-256 of method, path and body, so block and unblock never share a ledger slot); set `IdempotencyKey` or use `sdkctx.WithIdempotencyKey` when the caller needs a distinct or stable key.
- `models.NewCreateInflowInput(assetCode, value, distribute)` - Requires a non-empty `distribute.to` payload.
- `models.NewCreateOutflowInput(assetCode, value, source)` - Requires a non-empty `source.from` payload.
- `models.NewCreateAnnotationInput(description, send...)` - `send` is optional. Omit it for metadata-only annotation transactions, or pass it for backend deployments that still require a send payload.
- `models.NewCreateOperationRouteInput(title, description, operationType)`
- `models.NewUpdateOperationRouteInput()`
- `models.NewCreateTransactionRouteInput(title, description, operationRouteIDs)`
- `models.NewUpdateTransactionRouteInput()`
- `models.NewCreateMetadataIndexInput(metadataKey)` with `WithUnique` and `WithSparse`.
- `models.NewCreateAssetRateInput(from, to, rate)` with `WithScale`, `WithSource`, `WithTTL`, `WithExternalID`, and `WithMetadata`.
- `models.AssetRatesListOpts` with embedded `CursorListOpts{Limit, Cursor, SortDirection, StartDate, EndDate}`, `Filters.To`, and `ToQueryParams`.
- `models.NewCreateHolderInput(holderType, name, document)` with `WithExternalID`, `WithAddresses`, `WithContact`, `WithNaturalPerson`, `WithLegalPerson`, and `WithMetadata`.
- `models.NewUpdateHolderInput()` with field setters and `WithNullFields` / `WithNullField` for explicit JSON null removals. Empty holder updates are rejected by the SDK.
- `models.MonetaryAmount{Value, Currency, ReferenceDate}` - a holder financial figure: `NaturalPerson.MonthlyGrossIncome`, `LegalPerson.AnnualGrossRevenue`, `LegalPerson.TotalAssets`. The holder inputs' `Validate()` applies Midaz's rules: all three members present; a non-negative value with at most 20 integer and 10 fraction digits; an ISO 4217 currency; a `YYYY-MM-DD` date. `WithNullField("legalPerson.totalAssets")` and the other two dotted paths remove one figure. The value is sent with the scale its decimal carries, trailing zeros included: as many fraction digits as the negative exponent says, none when the exponent is zero or positive, so a value built from `"1500.10"`, or read from Midaz as `"1500.10"`, is sent as `"1500.10"`. Visible change: a decimal that carries zeros by construction, such as an integer rounded to 2 places, is sent as `"1500.00"` where it was `"1500"`; the number is the same. `Value.String()` in memory still omits trailing zeros (`1500.1`), and leading zeros (`"0015.10"`) are not preserved. The value follows `decimal.MarshalJSONWithoutQuotes` as before.
- `models.NewCreateInstrumentInput(ledgerID, accountID)` with `WithBankingDetails`, `WithMetadata`, `WithRegulatoryFields`, and `WithRelatedParties`. The create endpoint declares `additionalProperties: false` and requires all four of ledger, account, banking details and metadata, so the input mirrors it exactly — banking details and metadata are set through builders but are not optional, and `Validate` refuses a payload missing either. There is no `type` or `document` on the create payload: the endpoint has no slot for them, and a body carrying one is rejected outright.
- `models.NewUpdateInstrumentInput()` with the same four setters plus `WithNullFields` / `WithNullField`. The PATCH contract requires none of its properties, so `Validate` accepts a payload with one of them alone; a property that is not set is left out of the body, never sent as null. Only `regulatoryFields` and `relatedParties` are clearable with an explicit null through `WithNullFields`: `Validate` names `bankingDetails` and `metadata` as not clearable rather than reporting a generic unsupported field. `document` is gone here too. Empty instrument updates are rejected.
- The alias builders (`NewCreateAliasInput`, `NewUpdateAliasInput`) are gone with the resource. The shared CRM value types they carried (`BankingDetails`, `RegulatoryFields`, `RelatedParty`) live in `models/crm_shared_types.go`.

## List options and pagination internals

v4 deleted the old `models.ListOptions` mega-struct. List methods now accept endpoint-specific option structs embedding either `models.PageListOpts` or `models.CursorListOpts`; wrong-shape pagination does not compile.

Query serialization rules:

- `Limit` serializes as `limit` and entity list requests are capped by `models.MaxLimit` (`100`).
- Page-based opts serialize `Page` as `page`.
- Cursor-based opts serialize `Cursor` as `cursor` and never emit `page`.
- Entity-specific filter structs serialize only fields valid for that endpoint.
- `SortDirection` serializes as `sort_order`.
- Date ranges serialize as `start_date` and `end_date` where supported. On the ledger plane lists send each value as written (Midaz v4.5.0 and later honour an offset and fractional seconds as an exact instant; a ledger before v4.5.0 ignores the offset, reading the clock as written, and drops the fraction, so there send UTC `Z` or zoneless whole-second values); `models.ParseDateRangeBound` (an internal contract, exported for `entities`) is the one place that recognizes the accepted formats: a pure date (`YYYY-MM-DD`) or a date-time in RFC 3339 (with `Z` or an offset), `YYYY-MM-DDTHH:MM:SS` or `YYYY-MM-DD HH:MM:SS`, with a zoneless value read as UTC. The shared validators use it for the format and order checks (a pure-date end counts as the end of that day), and the transactions `Count` uses it to widen a pure date to `T00:00:00Z` / `T23:59:59.999999999Z` while an RFC 3339 date-time goes as written and a zoneless one gets `Z` with the same clock, since a Midaz ledger before v4.5.0 requires RFC 3339 there. An offset is not converted to UTC, so the server reads the end's clock in its own offset. Lists read a pure-date end as the whole day and also treat a date-time end at `00:00:00` or `23:59:59` as the whole day; `Count` does the same on Midaz v4.5.0 and later, while a ledger before v4.5.0 reads a date-time end on `Count` as that exact instant, so there a pure-date end is the way to count a whole day.

`models.ListResponse[T]` contains `Items []T` and `Pagination models.Pagination`. JSON unmarshalling supports both current top-level pagination fields and legacy nested `pagination` payloads. After unmarshalling, `Pagination.ItemCount` is set from the decoded item count so traversal heuristics can detect full pages even when the server omits `total`.

`models.Pagination` exposes `HasMore()`, `HasPrev()`, and `TotalKnown()` as the canonical traversal helpers. `HasMore()` prefers `NextCursor` for cursor endpoints, falls back to `Total` arithmetic when a total is present, and finally uses a full-page heuristic (`ItemCount >= Limit`) for page endpoints that omit totals. Callers that need a page count must compute it only when `TotalKnown()` is true and `Limit > 0`.

Internal iterator methods advance by copying typed opts and setting either `Page++` for page-based endpoints or `Cursor = page.Pagination.NextCursor` for cursor-based endpoints.

Pagination behavior differs by API family:

| API family | Internal behavior |
| --- | --- |
| Ledger page-based resources | Common serialization sends `page`, `limit`, filters, and `sort_order`. |
| Ledger cursor-based resources | Transactions, operations, operation routes, transaction routes, and asset rates advance with `Pagination.NextCursor`; typed opts never emit page-style parameters. |
| Balances | Cursor-based, and this is load-bearing: the server drops `page` on the floor for the balance lists, so a page-style iterator re-requested page 1 forever and yielded the same balances indefinitely. `BalancesListOpts` embeds `CursorListOpts` so that shape cannot be expressed. The alias and external-code balance lookups are not paginated at all and have no iterators. |
| Instruments (ex-aliases) | Ledger plane, /v2 only. Page-based on the server (no `next_cursor`, no total): `ListPages`/`ListAll` delegate to the shared page iterator and stop when a page comes back with fewer items than the limit the server echoes (the full-page rule of `Pagination.HasMore()`, since there is no total). `InstrumentsListOpts.Page` reaches the generated `page` slot; `Cursor` is still injected as a `cursor` query param, as before, but the server does not use it to paginate this route. The list is organization-scoped: the organization is a path segment and the holder travels as the `holder_id` query param. The holder is a path segment on create, get, update, delete and on the holder-accounts route, which is page-based the same way and emits only `ledger_id`, `limit`, `page` and `sort_order`. None of these use headers for the organization or the holder. |
| Account plans | Ledger plane, /v2 only. Page-based, but `total` is the item count of the page, so `Pages`, `VersionPages` and `AccountPages` stop on the first page shorter than the echoed limit instead of on `HasMore()`. Only `limit`, `page`, `enable` and `sort_order` are emitted. Since v4.7.0 the update body (`FeePatchAccountPlanInput`) takes `expectedVersion`, which `models.UpdateAccountPlanInput.MarshalJSON` emits only when `ExpectedVersion` is set; the facade is unchanged. |
| Fee charges | Ledger plane, /v2 only. Page-based with no `total`, so `Pages` stops on the first page shorter than the echoed limit instead of on `HasMore()`; an exact multiple of the limit costs one extra request for the empty last page. Only `limit`, `page` and `period` are emitted; the server refuses `cursor`. |
| Billing charges | Ledger plane, /v2 only. Cursor-based; `Pages` follows `next_cursor` and stops on an empty or repeated cursor. `BillingChargesListOpts` is its own struct (no sort or date range, which the route refuses) and requires `period`. Only `period`, `billingPackageId`, `limit` and `cursor` are emitted. The billing charge POST is not iterated: one call charges one batch. |
| Fee debts | Ledger plane, /v2 only. Cursor-based like billing charges, with its own `FeeDebtsListOpts`. `List` decodes into `models.FeeDebtList`, which adds `openTotal` to the page; `Pages` yields the embedded `ListResponse`, so `OpenTotal` is only on `List`. Only `account_alias`, `balance_key`, `status`, `origin_type`, `limit` and `cursor` are emitted. |
| Holders | Ledger plane, /v2 only. Page-based on the server (no `next_cursor`, no total), although `HoldersListOpts` embeds `CursorListOpts`: `Pages`/`All` delegate to the shared page iterator and stop when a page comes back with fewer items than the limit the server echoes (the full-page rule of `Pagination.HasMore()`, since there is no total). `HoldersListOpts.Page` reaches the generated `page` slot and is emitted only when set; `Cursor` is still injected as a `cursor` query param, as before, but the server does not use it to paginate this route. Dates are rejected (`ValidateCursorListOptsNoDates`). Organization is a path segment, not a header. |
| Account types | Ledger plane, /v1 and /v2. Cursor-based on the server, which ignores `page`, although `AccountTypesListOpts` embeds `PageListOpts`: `Pages`/`All` follow `next_cursor` through the shared cursor iterator and stop on an empty or repeated cursor. `AccountTypesListOpts.Cursor` reaches the generated `cursor` slot (the /v2 bridge copies it); `page` is emitted only when the caller sets `Page`, as before, and has no effect. |

## Error model internals

The core SDK error type is `*errors.Error` in `pkg/errors`:

```go
type Error struct {
    Category                  ErrorCategory
    Code                      ErrorCode
    APICode                   string
    Title                     string
    Message                   string
    Operation                 string
    Resource                  string
    ResourceID                string
    EntityType                string
    Fields                    []string
    Details                   map[string]any
    UpstreamBody              string
    UpstreamBodyTruncated     bool
    UpstreamBodyOriginalBytes int
    StatusCode                int
    Source                    ErrorSource
    HTTPRequestSent           bool
    HTTPResponseReceived      bool
    IdempotencyHeld           bool
    StatusCodeSource          ErrorStatusCodeSource
    RequestID                 string
    Method                    string
    URLHost                   string
    URLPath                   string
    Err                       error
}
```

It implements `error`, `Unwrap`, and `Is`, so callers can use `errors.Is`, `errors.As`, and SDK helper functions.

Standard sentinel errors include:

- `ErrValidation`
- `ErrAuthentication`
- `ErrPermission`
- `ErrAuth`
- `ErrNotFound`
- `ErrAlreadyExists`
- `ErrIdempotency`
- `ErrRateLimit`
- `ErrTimeout`
- `ErrCancellation`
- `ErrInternal`
- `ErrUnprocessable`
- `ErrConfiguration`
- `ErrInsufficientBalance`
- `ErrAccountEligibility`
- `ErrAssetMismatch`

Midaz wire error envelopes may contain `code`, `title`, `message`, `entityType`, and `fields`. CRM error responses may contain `err`. Preserve the wire `code` separately from the SDK-normalized `Code`, and keep expanded envelope data in `APICode`, `Title`, `EntityType`, `Fields`, and `Details` when available.

## Observability internals

The SDK observability package wraps OpenTelemetry and exposes a `Provider` interface with:

- `Tracer()`
- `Meter()`
- `Logger()`
- `Shutdown(ctx)`
- `IsEnabled()`

Entity HTTP requests inject propagation headers through `observability.InjectContext`. Server-side code can extract incoming context with `observability.ExtractContext` or use the HTTP middleware helpers.

Collector endpoints are passed to the OTLP gRPC exporter, and the scheme selects the transport: `https://otel-collector:4317` exports over TLS, while a bare `host:port` such as `localhost:4317` is treated as plaintext. A plaintext endpoint is refused in a `production` environment, so production deployments need the `https://` prefix; local plaintext collectors belong in a development or local environment. `pkg/observability` rewrites that refusal to name both remedies, but the decision itself stays in lib-observability, including its `ALLOW_INSECURE_OTEL` override.

## Retry internals

Retry behavior is implemented in `pkg/retry` and integrated into `entities.HTTPClient`.

Root-client retry defaults come from `pkg/config` and are applied to entity HTTP clients during setup:

- Maximum retries: 3
- Initial delay: 1s
- Maximum delay: 30s
- Backoff factor: 2.0
- Jitter factor: 0.25
- Retryable status codes: 408, 425, 429, 500, 502, 503, 504

Unsafe requests are retried only when an idempotency key is present, or when the ledger dedupes the create by body. A request marked with `sdkctx.WithoutHTTPRetries` (as `idempotencyEditorsOnce` does) is sent once, and a write whose `5xx` carries `X-Idempotency-Fenced` (any value) is never resent, whatever the custom retry policy says.

## Maintainer checklist

When changing public API shape:

- Update service interfaces and private implementations together.
- Update `README.md`, `docs/README.md`, `docs/examples.md`, and `docs/mapping/external_apis.md`.
- Update this internal map when transport, config, retry, observability, or service URL behavior changes.
- Run targeted tests for changed packages and prefer `make ci` before PRs.
