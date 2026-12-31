# Midaz Go SDK public API map

This map documents the recommended public SDK surface that consumers should use. It is not a replacement for generated Go docs. The root module is `github.com/LerianStudio/midaz-sdk-golang/v6`; the Go package name is `midaz`.

## Root package

### Constructor

- `midaz.New(options ...midaz.Option) (*midaz.Client, error)` - Creates an SDK client and initializes entity services after configuration validates.

### Client options

- `midaz.WithConfig(*config.Config)` - Uses a pre-built SDK configuration.
- `midaz.WithBaseURL(string)` - Sets one shared origin and fans it out to **both** planes, re-shaping the Tracer copy (the Tracer base keeps `/v1`, the Ledger base is bare). This is the only fan-out; the per-plane options below each address one plane.
- `midaz.WithLedgerURL(string)` - Sets the Ledger plane URL. Must carry **no version segment** — the server puts the version in each path, so a `/v1` or `/v2` suffix is rejected at construction rather than producing `/v1/v1/...`. Does **not** derive the Tracer base.
- `midaz.WithTracerURL(string)` - Sets the Tracer plane URL. The Tracer versions itself in its base URL, so this one keeps `/v1`.
- `midaz.WithEnvironment(config.Environment)` - Uses a named environment preset.
- `midaz.WithHTTPClient(*http.Client)` - Supplies a custom HTTP client.
- `midaz.WithHTTPTransport(func(base http.RoundTripper) http.RoundTripper)` - Wraps the transport every SDK request goes through (Access Manager token exchange, Ledger and Tracer planes). The wrapper receives the base transport and must delegate to it; timeout, redirect policy, auth and retries are kept, and auth/retry sit above it. Order-independent with `WithHTTPClient` / `WithTimeout`.
- `midaz.WithActorRelay(func(ctx context.Context) (string, bool))` - Opt-in. Sets `X-Lerian-Actor` on every request sent through the typed Ledger client (`/v1` and `/v2` facades, default URL, raw `Entity.Planes().Ledger`) to the trimmed token the source returns for the call's context; no header when it returns `false` or a blank token. A `WithHTTPTransport` wrapper runs later and a value it sets wins. The source is not bounded by the SDK: it MUST honor its ctx and MUST NOT block. Not relayed: the Tracer plane, the Access Manager token exchange, `Client.ServerVersion` and `CRMReader`. A nil source makes `midaz.New` fail.
- `midaz.WithTimeout(time.Duration)` - Sets request timeout.
- `midaz.WithUserAgent(string)` - Sets the SDK user agent header.
- `midaz.WithRetryOptions(...retry.Option)` - Tune retry behavior. Override-on-conflict semantics: config seeds (`MaxRetries`, `RetryWaitMin`, `RetryWaitMax`) run first; user-supplied options run afterward and the last write wins. Compose with `pkg/retry` options like `retry.WithJitterFactor`, `retry.WithRetryableHTTPCodes`, `retry.WithHighReliability`.
- `midaz.WithCustomRetryPolicy(func(*http.Response, error) bool)` - Replace the policy with an arbitrary predicate. Returning `true` marks a response/error retryable inside the SDK retry guard; unsafe methods require idempotency protection (a caller-provided key via context/input, an opted-in generated key, or a ledger create deduped by body). A write 5xx carrying `X-Idempotency-Fenced` (any value) is never retried, whatever the policy returns.
- `midaz.WithoutRetries()` - Disable client retries (sets `MaxRetries=0`). Soft-disable: a subsequent `WithRetryOptions(retry.WithMaxRetries(N))` re-enables.
- `midaz.WithDebug(bool)` - Enables or disables debug logging.
- `midaz.WithLogger(*slog.Logger)` - Install a structured logger. Default is silent (`slog.DiscardHandler`).
- `midaz.WithSlowCallThreshold(time.Duration)` - Emit a Warn-level log line when a successful API call exceeds the threshold.
- `midaz.WithContext(context.Context)` - Sets the client base context.
- `midaz.WithIdempotency(bool)` - Opt in to automatic `X-Idempotency` header generation for unsafe methods. Default: disabled.
- `midaz.WithErrorBodyExposure(bool)` - Toggle raw upstream 4xx/5xx response body exposure on SDK errors. Default: disabled; when enabled, body is not redacted and is only truncated.
- `midaz.WithObservabilityOptions(...observability.Option)` - Build a fresh observability provider from the supplied option chain. Replacement semantics — replaces any previously installed provider.
- `midaz.WithObservabilityProvider(observability.Provider)` - Install a pre-built observability provider. Replacement semantics.
- `midaz.WithAccessManager(midaz.AccessManager)` - Configure Access Manager OAuth authentication. Mutually exclusive with `WithAnonymous`.
- `midaz.WithAllowInsecureAccessManagerHTTP(bool)` - Explicitly allow non-loopback `http://` Access Manager URLs for trusted in-cluster networks. Default is strict HTTPS-or-loopback only.
- `midaz.WithAllowInsecureHTTP(bool)` - Explicitly allow non-loopback `http://` **Ledger and Tracer** URLs for trusted in-cluster networks (e.g. `*.svc.cluster.local`). Independent of the Access Manager knob above, and refused with `WithEnvironment(config.EnvironmentProduction)`. Apply it BEFORE the URL setters in the chain — each URL is validated as it is set.
- `midaz.WithAnonymous()` - Explicitly opt out of authentication for local development and tests. Mutually exclusive with `WithAccessManager`.

### Client fields and methods

- `Client.Entity` - Entity service access point. Initialized by `midaz.New(...)`; promoted service fields are also available directly on `Client`.
- `Client.GetVersion() string` - Returns the SDK version.
- `Client.Shutdown(context.Context) error` - Releases observability resources.
- `Client.Trace(name string, fn func(context.Context) error) error` - Runs a function inside a span when observability is enabled.
- `Client.Logger() *slog.Logger` - Returns the canonical structured logger. Always non-nil; defaults to a discard handler when no `WithLogger` was passed. The OTel-correlated logger is reachable through `Client.GetObservabilityProvider().Logger()`.
- `Client.GetObservabilityProvider() observability.Provider` - Returns the active observability provider.
- `Client.GetMetricsCollector() *observability.MetricsCollector` - Returns the metrics collector when available.
- `Client.GetContext() context.Context` - Returns the client base context.
- `Client.GetConfiguration() *config.Config` - Returns the current configuration.
- `Client.GetConfig() *config.Config` - Compatibility alias for `GetConfiguration`.

`GetConfiguration` and `GetConfig` return a defensive copy. The copy still contains configured Access Manager credentials; do not log or serialize it without redaction.

### Server version and fee mode

- `Client.ServerVersion(context.Context) (midaz.ServerVersion, error)` - Reads the ledger's public `GET <LedgerURL>/version`. Returns `{Raw, Major, Minor, Patch, Prerelease, Known, LegacyBuildInfo, Source}`; the error is non-nil iff `Source` is `serverversion.SourceUnavailable` (transport failure, non-2xx, or a body that is not a `/version` response). A placeholder version (`0.0.0`, `dev`) is `Known=false` with a nil error.
- `midaz.ResolveFeeMode(midaz.ServerVersion) midaz.FeeMode` - `midaz.FeeModeNative` (post on `/v2`, the ledger applies fees) iff `Known` and the version is 4.1.0 or later; `midaz.FeeModeLegacy` (post on `/v1`, the service owns fees) otherwise.
- `midaz.ReadServerVersion(ctx, midaz.HTTPDoer, baseURL string) (midaz.ServerVersion, error)` - The same read against any Midaz or Tracer base URL; one trailing `/v1` is dropped. Same error contract as `Client.ServerVersion`.
- `midaz.SupportsRulesOnly(midaz.ServerVersion) bool` - true iff `Known` and the Tracer version is `serverversion.TracerRulesOnlyMinVersion` or later by SemVer precedence, prereleases included, except `4.3.0-rc.1` through `4.3.0-rc.5` (cut before the route existed): that Tracer serves `Validations.EvaluateRulesOnly`.

- `serverversion.ResolveCRMAPI(serverversion.ServerVersion) serverversion.CRMAPI` - `serverversion.CRMAPIV2` (CRM embedded in the ledger, `/v2/organizations/{org}/...`) iff the body is buildinfo-v1, `LegacyBuildInfo` (a legacy body with `commit`: a Midaz 4.0.x service, ledger or Tracer) or `Known` and major >= 4, read at the CRM URL; `serverversion.CRMAPIV1` (standalone CRM 3.x, `/v1` plus `X-Organization-Id`) otherwise.
- `midaz.NewCRMReader(midaz.CRMReaderConfig) (*midaz.CRMReader, error)` - Read-only CRM client over the caller's HTTP doer; resolves the API from `GET {URL}/version` at first use and every 5 minutes. `Instruments(ctx, org, midaz.InstrumentQuery) (*models.ListResponse[models.Instrument], error)`, `Holders(ctx, org, midaz.HolderQuery) (*models.ListResponse[models.Holder], error)`, `Holder(ctx, org, holderID) (*models.Holder, error)`.

See [docs/server-version.md](../server-version.md) and [`examples/11-server-version`](../../examples/11-server-version/).

## Validation package

Use `github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation` for optional client-side validation helpers.

- `validation.NewValidator(options ...core.ValidationOption) (*validation.Validator, error)`
- `validation.DefaultValidator() *validation.Validator`
- `validation.ValidateAssetCode(string) error`
- `validation.ValidateAccountAlias(string) error`
- `validation.ValidateAccountType(string) error` - accepts `deposit`, `savings`, `loans`, `marketplace`, `creditCard`, `expense`, `revenue`, `equity`, `liability` and `external` (case-sensitive); any other type is refused.
- `validation.ValidateTransactionCode(string) error`
- `validation.ValidateMetadata(map[string]any) error`
- `validation.ValidateAddress(*validation.Address) error`
- `validation.ValidateCreateTransactionInput(map[string]any) validation.Summary`
- `validation.EnhancedValidateTransactionInput(map[string]any) *validation.FieldErrors`

## Format package

Use `github.com/LerianStudio/midaz-sdk-golang/v6/pkg/format` for display helpers. The transaction label helpers:

- `format.Transaction(*models.Transaction) string` and `format.TransactionWithOptions(*models.Transaction, ...format.TransactionOption) (string, error)` - Label a transaction as Deposit, Withdrawal, Transfer or Transaction from its operations. An operation whose alias starts with `@external/` counts as external.
- `format.WithExternalAliases(aliases ...string) format.TransactionOption` - Names external accounts with their own alias (type `external`, such as `@pi_12345678`), which an operation cannot reveal because it does not carry the account type. Named aliases count as external for the label and are left out of the account list. Aliases match exactly, and a later call replaces the list. Without the option the output is unchanged.

## Configuration package

Use `github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config`.

### Constructors and options

- `config.DefaultConfig() *config.Config`
- `config.NewConfig(options ...config.Option) (*config.Config, error)`
- `config.NewLocalConfig(options ...config.Option) (*config.Config, error)`
- `config.FromEnvironment() config.Option`
- `config.WithEnvironment(config.Environment) config.Option`
- `config.WithBaseURL(string) config.Option`
- `config.WithLedgerURL(string) config.Option`
- `config.WithTracerURL(string) config.Option`
- `config.WithAccessManager(auth.AccessManager) config.Option`
- `config.WithAllowInsecureAccessManagerHTTP(bool) config.Option`
- `config.WithAllowInsecureHTTP(bool) config.Option` - Ledger/Tracer plane equivalent of the option above. Apply before the URL setters; `Validate` refuses it together with `EnvironmentProduction`.
- `config.WithHTTPClient(*http.Client) config.Option`
- `config.WithHTTPTransport(func(base http.RoundTripper) http.RoundTripper) config.Option`
- `config.WithActorRelay(func(ctx context.Context) (string, bool)) config.Option` - Config layer of `midaz.WithActorRelay`; a nil source is an error. Read back with `(*config.Config).GetActorTokenSource()` (nil when off or on a nil config).
- `config.WithTimeout(time.Duration) config.Option`
- `config.WithUserAgent(string) config.Option`
- `config.WithMaxRetries(int) config.Option`
- `config.WithRetryWaitMin(time.Duration) config.Option`
- `config.WithRetryWaitMax(time.Duration) config.Option`
- `config.WithDebug(bool) config.Option`
- `config.WithIdempotency(bool) config.Option`
- `config.WithErrorBodyExposure(bool) config.Option`
- `config.WithObservabilityProvider(observability.Provider) config.Option`
- `config.WithAnonymous() config.Option` - Explicit auth-less mode; required for non-AccessManager construction.

### Environment variables read by `config.FromEnvironment`

- `MIDAZ_ENVIRONMENT`
- `MIDAZ_BASE_URL`
- `MIDAZ_LEDGER_URL` - no version segment; a `/v1` or `/v2` suffix is rejected
- `MIDAZ_TRACER_URL` - keeps `/v1`
- `MIDAZ_TRACER_API_KEY` - optional; authenticates the Tracer plane with an `X-API-Key` instead of the shared Ledger Bearer token
- `MIDAZ_TIMEOUT`
- `MIDAZ_DEBUG`
- `MIDAZ_MAX_RETRIES`
- `MIDAZ_IDEMPOTENCY`
- `MIDAZ_ERROR_EXPOSE_BODY`
- `PLUGIN_AUTH_ENABLED`
- `PLUGIN_AUTH_ADDRESS`
- `MIDAZ_ACCESS_MANAGER_ALLOW_INSECURE_HTTP`
- `MIDAZ_ALLOW_INSECURE_HTTP` - Ledger/Tracer plane; loaded before the URL variables so the ordering is automatic. Refused with `MIDAZ_ENVIRONMENT=production`
- `MIDAZ_CLIENT_ID`
- `MIDAZ_CLIENT_SECRET`

## Access Manager package

Use `github.com/LerianStudio/midaz-sdk-golang/v6/pkg/auth` (no alias needed; package name is `auth`).

- `auth.AccessManager` - Plugin authentication configuration with `Enabled`, `Address`, `ClientID`, `ClientSecret`, and `AllowInsecureHTTP`. Re-exported as `midaz.AccessManager` so a typical setup needs only the root import.
- `config.WithAccessManager(auth.AccessManager)` / `midaz.WithAccessManager(midaz.AccessManager)` - Configure plugin auth. The Enabled field is auto-set to true; callers populate Address/ClientID/ClientSecret only.
- `midaz.WithAnonymous()` / `config.WithAnonymous()` - Explicit auth-less mode for local development and tests.

`midaz.New()` requires exactly one of `WithAccessManager` or `WithAnonymous`. See [docs/auth.md](../auth.md).

## Entity package

Use `github.com/LerianStudio/midaz-sdk-golang/v6/entities`.

### Entity access point

Ledger-plane accessors are grouped by the **server version that serves them**: `Client.V1.<Service>` and `Client.V2.<Service>`, promoted through the embedded `*Entity` (so `Client.Entity.V1.Accounts` is the same accessor). There are no flat ledger accessors.

The grouping is a fact about the server, not a style choice. Midaz carries the version inside each operation path (`/v1/organizations`, `/v2/organizations`), deprecated all of /v1 while keeping it alive, and did not mirror every resource across the two. Grouping turns that asymmetry into a compile error rather than a 404. Base URLs carry no version — a `/v1` or `/v2` suffix on the Ledger base URL is rejected at construction.

`V1Services`, 15 members:

- `Client.V1.Organizations`, `Client.V1.Ledgers`, `Client.V1.Accounts`, `Client.V1.AccountTypes`, `Client.V1.Assets`, `Client.V1.Portfolios`, `Client.V1.Segments`, `Client.V1.OperationRoutes`, `Client.V1.TransactionRoutes`, `Client.V1.MetadataIndexes`, `Client.V1.Balances`, `Client.V1.Operations`, `Client.V1.Transactions`, `Client.V1.Dashboards`
- `Client.V1.AssetRates` - **V1 only.** /v2 dropped the resource.

`V2Services`, 30 members — wider than V1, and the surface to build against:

- Dual-served families: `Client.V2.Organizations`, `Client.V2.Ledgers`, `Client.V2.Accounts`, `Client.V2.AccountTypes`, `Client.V2.Assets`, `Client.V2.Portfolios`, `Client.V2.Segments`, `Client.V2.OperationRoutes`, `Client.V2.TransactionRoutes`, `Client.V2.MetadataIndexes`, `Client.V2.Balances`, `Client.V2.Operations`, `Client.V2.Transactions`, `Client.V2.Dashboards`
- **V2 only** (Midaz removed these from /v1): `Client.V2.Holders`, `Client.V2.Instruments`, `Client.V2.Encryption`, `Client.V2.Composition`, `Client.V2.ProtectionAudit`, `Client.V2.BillingPackages`, `Client.V2.FeePackages`, `Client.V2.FeeEstimates`, `Client.V2.BillingCalculations`
- **V2 only, never served on /v1** (Midaz 4.4.0+): `Client.V2.AccountPlans`
- **V2 only**, CRM custom fields: `Client.V2.CustomFieldDefinitions` (the value reads and histories are methods of `Client.V2.Holders` and `Client.V2.Instruments`)
- **V2 only**, contract adopted at Midaz 4.6.0: `Client.V2.FeeCharges`, `Client.V2.BillingCharges`, `Client.V2.FeeDebts`
- **V2 only**, organization-scoped routes with no ledger in the path (Midaz 4.1.0+): `Client.V2.OrganizationOperationRoutes`, `Client.V2.OrganizationTransactionRoutes`

Two V2 members differ in **shape** from their V1 namesake rather than only in path:

- `V2.Transactions` creates at the top level (`/v2/transactions/direct`) with the organization and ledger travelling per leg in the body, and answers with `models.TransactionV2` (a cross-ledger `direct` or `hold` answers with a group instead; see Transactions below). The four V1 creation styles (json, inflow, outflow, annotation) have no V2 twin.
- `V2.Accounts` does not re-expose the account-scoped balance and operation reads. V1 spells each on two facades; V2 spells each once, on `V2.Balances` and `V2.Operations`.

The billing family (`BillingPackages`, `FeePackages`, `FeeEstimates`, `BillingCalculations`) also **moved scope** between versions, from organization to ledger, so every method takes a ledger ID.

Tracer-plane accessors are **not** version-grouped: the Tracer serves one surface and carries its version in the base URL rather than in each path, so they stay flat on the client.

- `Client.Rules` (`Client.Entity.Rules` compatibility path)
- `Client.Limits` (`Client.Entity.Limits` compatibility path)
- `Client.Bindings` (`Client.Entity.Bindings` compatibility path)
- `Client.Validations` (`Client.Entity.Validations` compatibility path)
- `Client.Reservations` (`Client.Entity.Reservations` compatibility path) - **Deprecated**: the Tracer stopped serving the reservation routes in 4.2.0; kept unchanged for older Tracers, removal planned for the 7.0 major. Read the holds of a validation with `Validations.ListReservations`.
- `Client.AuditEvents` (`Client.Entity.AuditEvents` compatibility path)
- `Client.TracerDashboards` (`Client.Entity.TracerDashboards` compatibility path)
- `Client.Policies` (`Client.Entity.Policies` compatibility path)
- `Client.ApprovalSettings` (`Client.Entity.ApprovalSettings` compatibility path)
- `Client.ChangeRequests` (`Client.Entity.ChangeRequests` compatibility path)
- `Client.ReviewHolds` (`Client.Entity.ReviewHolds` compatibility path)

`Client.Entity.Planes()` returns the raw generated Ledger and Tracer clients as an escape hatch; their methods and types follow the vendored Midaz spec and may change whenever it is re-vendored, so they are outside the SDK's compatibility promise.

### Organizations

- `List(ctx, opts)`
- `All(ctx, opts)`
- `Pages(ctx, opts)`
- `Get(ctx, id)`
- `Create(ctx, input)`
- `Update(ctx, id, input)`
- `Delete(ctx, id)`
- `Count(ctx)`

### Ledgers

- `List(ctx, organizationID, opts)`
- `All(ctx, organizationID, opts)`
- `Pages(ctx, organizationID, opts)`
- `Get(ctx, organizationID, id)`
- `Create(ctx, organizationID, input)`
- `Update(ctx, organizationID, id, input)`
- `GetSettings(ctx, organizationID, id)` - `GET /organizations/{organizationID}/ledgers/{ledgerID}/settings`. `LedgerSettings.CrossLedger` (`*models.CrossLedgerSettings{Enabled}`) is nil when the server does not report the block (Midaz before v4.1.0). `LedgerSettings.Balances` (`*models.BalanceRetentionSettings{DeletedRetentionDays}`) is nil when the server does not report the block (Midaz before v4.5.0), which is distinct from a block with `DeletedRetentionDays` 0.
- `UpdateSettings(ctx, organizationID, id, input)` - `PATCH /organizations/{organizationID}/ledgers/{ledgerID}/settings`; the patch carries only the blocks a setter touched (`accounting`, `overrides`, `tracer`, `crossLedger`, `balances`); `crossLedger` requires Midaz v4.1.0+ and `balances` requires Midaz v4.5.0+.
- `Delete(ctx, organizationID, id)`
- `Count(ctx, organizationID)`

### Accounts

- `List(ctx, organizationID, ledgerID, opts)`
- `All(ctx, organizationID, ledgerID, opts)`
- `Pages(ctx, organizationID, ledgerID, opts)`
- `Get(ctx, organizationID, ledgerID, id)`
- `GetByAlias(ctx, organizationID, ledgerID, alias)`
- `GetByExternalCode(ctx, organizationID, ledgerID, code)` - Reaches the EXTERNAL account of an asset (the counterparty every deposit is drawn from) by asset code rather than by id.
- `Create(ctx, organizationID, ledgerID, input)`
- `Update(ctx, organizationID, ledgerID, id, input)`
- `Delete(ctx, organizationID, ledgerID, id)`
- `Close(ctx, organizationID, ledgerID, id)` - **V2 only**, contract adopted at Midaz 4.6.0; served on /v2 since 4.1.0. Sends `POST /v2/organizations/{organizationID}/ledgers/{ledgerID}/accounts/{accountID}/close` with no body and returns only an error. The server closes an account whose balances are all exactly zero; the account keeps its `Status`, and the closing instant is read back as `ClosedAt` through `Get` (`Close` makes no read of its own). Closing is permanent: a later movement that touches the account is refused with `0519`.
- `CreateBlockExceptions(ctx, organizationID, ledgerID, input)` - **V2 only**, contract adopted at Midaz 4.6.0; served on /v2 since 4.1.0. `input` is `models.CreateAccountBlockExceptionsInput`; sends `POST /v2/organizations/{organizationID}/ledgers/{ledgerID}/accounts/block-exceptions` with `{"exceptions":[{"accountAlias":...,"amount":...,"ttl":...}]}`, where `ttl` is omitted when unset and the server default of 300 seconds applies. Returns `*models.AccountBlockExceptions`: one `models.AccountBlockException` per item, in request order, with `AccountBlockExceptionID`, `AccountAlias`, `Amount` (the string as sent) and `ExpiresAt`. `expiresAt` exists only in the response. Each exception authorizes one debit of the exact amount from a blocked account and expires on first use or when its TTL elapses; a transaction create sends the identifier as `AccountBlockExceptionID`.
- `ListBalances(ctx, organizationID, ledgerID, accountID, opts)`
- `ListBalancesAll(ctx, organizationID, ledgerID, accountID, opts)`
- `ListBalancesPages(ctx, organizationID, ledgerID, accountID, opts)`
- `ListOperations(ctx, organizationID, ledgerID, accountID, opts)`
- `ListOperationsAll(ctx, organizationID, ledgerID, accountID, opts)`
- `ListOperationsPages(ctx, organizationID, ledgerID, accountID, opts)`
- `BalancesAtTimestamp(ctx, organizationID, ledgerID, accountID, timestamp)` - Point-in-time balance snapshot.
- `Count(ctx, organizationID, ledgerID)`

`ListByIDs(ctx, organizationID, ledgerID, ids)` (Midaz 4.7.0+) reads 1 to 100 accounts in one response on both surfaces, sending only one comma-separated `ids` query value and no page or limit, since the server refuses `ids` together with `Page`, `Limit` or a metadata filter. It lists a repeated ID once, answers with a limit equal to the number of IDs and keeps its own list order rather than the order requested. An empty `ids` is refused before sending; the 1 to 100 bound is left to the server.

Account balances are listed via `Accounts.ListBalances` (and its `All` / `Pages` variants); there is no single-balance convenience getter on the `Accounts` facade. For cross-account or external-account balance queries, use the legacy `Balances` accessor (`ListAccountBalances`, `ListBalancesByExternalCode`, etc.).

**`Close` and `CreateBlockExceptions`: local checks and server refusals.** Both refuse an empty or unsafe organization or ledger id before sending, and `Close` also refuses an empty or unsafe account id. `CreateBlockExceptions` also runs `input.Validate()` and sends nothing when it fails: from 1 to 100 exceptions, each with a non-empty `accountAlias` of at most 100 characters, a positive decimal `amount`, and a `ttl` from 1 to 86400 seconds when set; the error names the item, as in `exceptions[1].amount`. Whether the alias exists, and its format, are left to the server. Server refusals keep their status and code (`errors.GetStatusCode`, `(*errors.Error).APICode`) and have no typed helper. On `Close`: `409`/`0521` (already closed), `422`/`0523` (a balance is not zero), `422`/`0074` (external account) and `404`/`0007` (no such account); the contract names more (`0518`, `0520`, `0522`, `0524`, `0526`, `0527`, `0528`), listed in the method documentation. `Close` does not turn `0521` into success. On `CreateBlockExceptions`: `400`/`0504` (more than 100 exceptions), `400`/`0505` (amount), `400`/`0506` (ttl) and `404`/`0507` (alias not in the ledger). A `2xx` to `CreateBlockExceptions` without the result is a response-decode error with a nil result. Against a server without these routes the SDK passes the refusal on (not executed against an older server; the server version is not checked first).

**No automatic retry on `Close` and `CreateBlockExceptions`.** `Close` sends neither `X-Idempotency` nor `X-TTL` — not by default, not with `WithIdempotency(true)` or `MIDAZ_IDEMPOTENCY=true`, and not with `sdkctx.WithIdempotencyKey` — because the server ignores the key on the close: the same key twice closes the account once and then answers `409`/`0521`. `CreateBlockExceptions` sends `X-Idempotency` as the other creates do (the key from `sdkctx.WithIdempotencyKey` with `X-TTL` from `sdkctx.WithIdempotencyTTL`, else a new random key per call with `MIDAZ_IDEMPOTENCY=true`, else none); Midaz 4.6 serves the route without honoring it (the same key twice creates two batches with different identifiers), so the batch is sent once with or without a key, and on Midaz 4.7 a key reused with another body answers `409`/`0084`. The retry layer sends each method once: a timeout or a `5xx` is not retried. The other `Accounts` writes keep their idempotency behaviour. After a timeout on `Close`, repeating it and getting `0521` means the account is closed. Repeating `CreateBlockExceptions` creates new exceptions, and the ones the first call may have created stay valid until their TTL elapses, so prefer a short TTL. The auth layer, below the retry layer, may still resend a request once after a `401` re-authentication when the client authenticates with a Bearer token provider.

### AccountTypes

The server paginates account types by cursor and ignores `page`: set `AccountTypesListOpts.Cursor` to resume, and `Pages` / `All` follow `next_cursor`. `Page` is still sent when set, as before, but has no effect.

- `List(ctx, organizationID, ledgerID, opts)`
- `All(ctx, organizationID, ledgerID, opts)`
- `Pages(ctx, organizationID, ledgerID, opts)`
- `Get(ctx, organizationID, ledgerID, id)`
- `Create(ctx, organizationID, ledgerID, input)`
- `Update(ctx, organizationID, ledgerID, id, input)`
- `Delete(ctx, organizationID, ledgerID, id)`

### Assets

- `List(ctx, organizationID, ledgerID, opts)`
- `All(ctx, organizationID, ledgerID, opts)`
- `Pages(ctx, organizationID, ledgerID, opts)`
- `Get(ctx, organizationID, ledgerID, id)`
- `Create(ctx, organizationID, ledgerID, input)`
- `Update(ctx, organizationID, ledgerID, id, input)`
- `Delete(ctx, organizationID, ledgerID, id)`
- `Count(ctx, organizationID, ledgerID)`

### AssetRates

- `CreateOrUpdateAssetRate(ctx, organizationID, ledgerID, input)`
- `GetAssetRate(ctx, organizationID, ledgerID, externalID)`
- `ListAssetRatesByAssetCode(ctx, organizationID, ledgerID, assetCode, opts)`
- `ListAssetRatesByAssetCodeAll(ctx, organizationID, ledgerID, assetCode, opts)`
- `ListAssetRatesByAssetCodePages(ctx, organizationID, ledgerID, assetCode, opts)`

`models.AssetRatesListOpts` embeds `models.CursorListOpts` for `Limit`, `Cursor`, `SortDirection`, `StartDate`, and `EndDate`, plus `models.AssetRatesFilters{To: []string{...}}`. It serializes to `to`, `limit`, `start_date`, `end_date`, `sort_order`, and `cursor`.

### Balances

Served on both surfaces: `V1.Balances` and `V2.Balances`.

- `ListBalances(ctx, orgID, ledgerID, opts)`
- `ListBalancesAll(ctx, orgID, ledgerID, opts)`
- `ListBalancesPages(ctx, orgID, ledgerID, opts)`
- `ListAccountBalances(ctx, orgID, ledgerID, accountID, opts)`
- `ListAccountBalancesAll(ctx, orgID, ledgerID, accountID, opts)`
- `ListAccountBalancesPages(ctx, orgID, ledgerID, accountID, opts)`
- `GetBalance(ctx, orgID, ledgerID, balanceID)`
- `GetBalanceHistory(ctx, orgID, ledgerID, balanceID, date)`
- `UpdateBalance(ctx, orgID, ledgerID, balanceID, input)`
- `DeleteBalance(ctx, orgID, ledgerID, balanceID)`
- `CreateBalance(ctx, orgID, ledgerID, accountID, input)`
- `ListBalancesByAccountAlias(ctx, orgID, ledgerID, alias)`
- `ListBalancesByExternalCode(ctx, orgID, ledgerID, code)`
- `GetAccountBalancesHistory(ctx, orgID, ledgerID, accountID, date)`
- `GetBalanceTotals(ctx, orgID, ledgerID, balanceKey, assetCode)` - Midaz 4.4.0+. Sends `GET /v1/organizations/{orgID}/ledgers/{ledgerID}/balances/metrics/totals?balance_key={balanceKey}&asset_code={assetCode}` on `V1.Balances`, and the same path under `/v2` on `V2.Balances`, with no body, and returns `*models.BalanceTotals`: the `BalanceKey` and `AssetCode` the server answered, the sums `Available` and `OnHold` (decimals, decoded without floating point) and `Count`, the number of balances summed.

**`GetBalanceTotals`: what the totals cover and what is refused.** The sums and the count cover only non-external balances: the balances of external accounts (such as `@external/BRL`) are left out. The totals are not an atomic snapshot: a transaction committed concurrently may or may not be reflected. Both filters are sent as given, without any normalization: the server matches `balanceKey` ignoring case and answers it in lower case, while `assetCode` is compared exactly, so an asset in a different case answers zero totals. A balance key or a ledger that does not exist answers zero totals and a zero count, not an error. The SDK refuses an empty or unsafe organization or ledger id, and an empty `balanceKey` or `assetCode`, before sending; a filter with whitespace or longer than 100 characters goes to the server, which refuses it with `400`/`0082`. Server refusals keep their status and code (`errors.GetStatusCode`, `(*errors.Error).APICode`), and a `2xx` that does not carry the totals (an empty body, `null`, or an object missing `available`, `onHold` or `count`, or carrying one of them as `null`) is a response-decode error with a nil result; a value of zero is delivered. A `503`/`0542` is retried by the default read retry policy, and the server walks the ledger's balances again on each attempt. Against a server without the route the SDK passes the refusal on (not executed against an older server; the server version is not checked first).

The alias and external-code lookups take **no opts and have no `All`/`Pages` iterators**. Those endpoints accept no query parameters and are not paginated — the server answers with a fixed page — so an iterator over them could not advance, and an opts parameter whose only legal value is the zero value is not a parameter.

On /v1 the account-scoped balance reads are also reachable through `V1.Accounts` (`ListBalances`, `ListBalancesAll`, `ListBalancesPages`, `BalancesAtTimestamp`). /v2 spells each endpoint once, here.

**Overdraft in use and position.** `models.Balance` and `models.BalanceHistory` serve both surfaces, so every operation that returns one of them decodes two read-only fields the Midaz 4.7.0 contract serves: on `V1.Balances` and `V2.Balances`, `ListBalances`, `ListAccountBalances`, `ListBalancesByAccountAlias` and `ListBalancesByExternalCode` (each item, iterators included), `GetBalance`, `UpdateBalance`, `CreateBalance`, `GetBalanceHistory` and `GetAccountBalancesHistory`; on `V1.Accounts`, `ListBalances` (iterators included) and `BalancesAtTimestamp`. `GetBalanceTotals` returns `models.BalanceTotals`, which has neither field, and `DeleteBalance` returns only an error. Neither field is sent to the server.

| Field | JSON | Type | When the response does not carry it |
|---|---|---|---|
| `OverdraftUsed` | `overdraftUsed` | `decimal.Decimal`, by value | zero, the same as a served zero; a 4.7.0 server always sends the key |
| `Position` | `position` | `*models.BalancePosition` | nil |

`models.BalancePosition` is the position the server computes from the balance and its overdraft. Every amount is decoded without floating point.

- `Available` (`available`) is the available amount minus the overdraft in use. It may be negative, and the SDK applies no minimum and no validation to it.
- `OnHold` (`onHold`) is the amount on hold.
- `OverdraftLimitAvailable` (`overdraftLimitAvailable`, `*decimal.Decimal`) is the overdraft headroom the server reports. A non-nil zero means no headroom: the balance permits no overdraft (`Settings` nil or `AllowOverdraft` false) or a finite limit is used up. Nil means an unlimited overdraft (`AllowOverdraft` true, `OverdraftLimitEnabled` false) or a server that does not send the key. The balance `Settings` (`AllowOverdraft`, `OverdraftLimitEnabled`, `OverdraftLimit`) tell the cases apart.

**Point-in-time reads.** `GetBalanceHistory`, `GetAccountBalancesHistory` and `BalancesAtTimestamp` return what the server reports for the requested instant. The Midaz point-in-time reads restore only the available and on-hold amounts and the version: they do not reconstruct the overdraft in use and carry no `Settings`. Such an answer has `OverdraftUsed` zero, a `Position.Available` that is not net of a historical overdraft, and a `Position.OverdraftLimitAvailable` of zero whatever the settings were, so a zero there does not show that no overdraft was in use.

### Portfolios

- `List(ctx, organizationID, ledgerID, opts)`
- `All(ctx, organizationID, ledgerID, opts)`
- `Pages(ctx, organizationID, ledgerID, opts)`
- `Get(ctx, organizationID, ledgerID, id)`
- `Create(ctx, organizationID, ledgerID, input)`
- `Update(ctx, organizationID, ledgerID, id, input)`
- `Delete(ctx, organizationID, ledgerID, id)`
- `Count(ctx, organizationID, ledgerID)`

### Segments

- `List(ctx, organizationID, ledgerID, opts)`
- `All(ctx, organizationID, ledgerID, opts)`
- `Pages(ctx, organizationID, ledgerID, opts)`
- `Get(ctx, organizationID, ledgerID, id)`
- `Create(ctx, organizationID, ledgerID, input)`
- `Update(ctx, organizationID, ledgerID, id, input)`
- `Delete(ctx, organizationID, ledgerID, id)`
- `Count(ctx, organizationID, ledgerID)`

### Operations

Served on both surfaces: `V1.Operations` and `V2.Operations`.

- `ListOperations(ctx, orgID, ledgerID, accountID, opts)`
- `ListOperationsAll(ctx, orgID, ledgerID, accountID, opts)`
- `ListOperationsPages(ctx, orgID, ledgerID, accountID, opts)`
- `GetOperation(ctx, orgID, ledgerID, accountID, operationID)`
- `UpdateTransactionOperation(ctx, orgID, ledgerID, transactionID, operationID, input)`

**Partial pages.** Since Midaz 4.7.0 a transaction list (`V1.Transactions`, `V2.Transactions`) or an account-operation list (`V1.Operations`, `V2.Operations`, `V1.Accounts`) that reaches archived days may answer fewer than `limit` rows, even none, together with `next_cursor`. Only a response without `next_cursor` ends the list: `Pages` and `All` keep going on a short or empty page that carries one. A read of the legs that does not fit the request timeout answers `504`, which the SDK treats like any other error response.

`OperationsFilters` exposes the four predicates the server honors — `Type`, `Direction`, `RouteID`, `RouteCode`. On /v1 the account-scoped list is also reachable through `V1.Accounts.ListOperations`, and the transaction-scoped update through `V1.Transactions.UpdateOperation`; /v2 spells each once, here.

**Sort key.** `OperationsListOpts.SortBy` (a `string` at the top level of the opts, like `RulesListOpts.SortBy`) is sent as `sort_by` by all three list entries (`V1.Operations`, `V2.Operations`, `V1.Accounts`) and their `All` / `Pages` iterators. Accepted keys are `models.OperationsSortByID` (`id`, the server default; ids are UUIDv7, so id order follows creation) and `models.OperationsSortByCreatedAt` (`created_at`: creation date, then id). `Validate` compares case-insensitively and ignores surrounding whitespace, as the server does, and the value goes to the wire as the caller wrote it (`CREATED_AT` is sent as `CREATED_AT`). Any other value is refused before the request with a validation error (`errors.IsValidationError`). An empty `SortBy` sends no `sort_by`, so the request is the same as before the field existed. The server honors `sort_by` from Midaz 4.3.0; an older server ignores it and returns the default order without error, and the SDK does not check the server version. A cursor belongs to the sort key it was issued with: the iterators send the same key on every page, and a cursor passed with a different key is refused by the server with status 400 and code `0082` (`errors.GetStatusCode`, `(*errors.Error).APICode`).

**`V2.Operations` answers with `models.Operation`, not `models.OperationV2`.** The server's v2 operation endpoints return the v1 schema; `OperationV2` appears only nested inside `models.TransactionV2.Operations`. That is a server-side inconsistency the SDK reports rather than papers over.

### OperationRoutes

- `List(ctx, organizationID, ledgerID, opts)`
- `All(ctx, organizationID, ledgerID, opts)`
- `Pages(ctx, organizationID, ledgerID, opts)`
- `Get(ctx, organizationID, ledgerID, operationRouteID)`
- `Create(ctx, organizationID, ledgerID, input)`
- `Update(ctx, organizationID, ledgerID, operationRouteID, input)`
- `Delete(ctx, organizationID, ledgerID, operationRouteID)`

**`DrawOnHold`** (`models.AccountingEntries`, `accountingEntries.drawOnHold`, `*bool`, Midaz 4.10.0+) lets a hold through the route draw the source account's overdraft, up to its limit. A hold draws only when the ledger validates routes; every other hold never draws. The server takes it only on a `source` or `bidirectional` route with both the `Hold` and `Overdraft` entries (`0166`), and returns it only when true. A posting by transaction-route alias uses the operation routes of the route that holds the alias, so a hold sent after a `MoveAlias` follows the `DrawOnHold` of the receiving route.

**Entries on update.** The server merges `accountingEntries` into the stored ones by key, on both surfaces and on `V2.OrganizationOperationRoutes`. An entry that is sent replaces the stored one whole, its rubrics included:

| To | Fill | Sent |
|---|---|---|
| keep `drawOnHold` | `DrawOnHold` nil | no key |
| set it alone | `AccountingEntries: &models.AccountingEntries{DrawOnHold: &on}` | `{"drawOnHold":true}` |
| remove it | a pointer to `false`, or `AccountingEntriesRaw` `{"drawOnHold":null}` | `false` or `null` |
| remove one entry (`revert`, on a `bidirectional` route) | `AccountingEntriesRaw` `{"revert":null}` | `{"revert":null}` |
| clear all entries | `AccountingEntriesRaw` `null` | `"accountingEntries":null` |

The top-level `null` clears from Midaz 4.10.0; an older ledger ignores it and keeps the entries.

On a `source` or `bidirectional` route `hold`, `commit` and `cancel` go together (`0163`). Removing `hold` or `overdraft` from a route with the flag also needs `"drawOnHold"` as `null` or `false` in the same patch, for example `{"overdraft":null,"drawOnHold":null}` (`0166`).

**Rollout of `DrawOnHold`:** set it only after every ledger instance runs Midaz 4.10.0 or later (an older one refuses the key with `0053`). It is one-way: once a route has had it, do not roll Midaz back below that version.

### TransactionRoutes

- `List(ctx, organizationID, ledgerID, opts)`
- `All(ctx, organizationID, ledgerID, opts)`
- `Pages(ctx, organizationID, ledgerID, opts)`
- `Get(ctx, organizationID, ledgerID, transactionRouteID)`
- `Create(ctx, organizationID, ledgerID, input)`
- `Update(ctx, organizationID, ledgerID, transactionRouteID, input)`
- `Delete(ctx, organizationID, ledgerID, transactionRouteID)`

#### Alias and optional operation routes

Two transaction-route fields that only the `/v2` transaction-route facades, `V2.TransactionRoutes` and `V2.OrganizationTransactionRoutes`, send and read. Both are sent only when filled, so a body that leaves them unset is unchanged.

| Field | Where | Minimum Midaz | Wire |
|---|---|---|---|
| `Alias` (`string`) | `TransactionRoute`, `CreateTransactionRouteInput`, `UpdateTransactionRouteInput`; builder `WithAlias` on both inputs | v4.5.0 | `alias`, omitted when empty |
| `OptionalOperationRoutes` | `TransactionRoute` (`[]OperationRoute`), `CreateTransactionRouteInput` (`[]uuid.UUID`), `UpdateTransactionRouteInput` (`*[]uuid.UUID`); builder `WithOptionalOperationRoutes` on both inputs | v4.3.0 | `optionalOperationRoutes` |

- `Alias` is validated locally on create and update: 1 to 100 letters, digits, `_` or `-`, and not a UUID with or without hyphens. The value is sent as typed. An empty alias means "not informed": the SDK cannot ask to remove an alias, and the server refuses to change or remove one already set (`422`, code `0584`).
- `OptionalOperationRoutes` on create: an empty list is omitted and the server assumes none. On update: a nil pointer leaves the list unchanged; a pointer to an empty list is sent as `[]` and clears it. `WithOptionalOperationRoutes` on the update input always sets the pointer, so a nil or empty argument clears.
- On a response, both are empty when the route has none and on every `/v1` response; they are also expected to be empty from a `/v2` server older than the versions above. The `/v1` read and list of a route that has an alias and an optional route were observed serving neither field, and serving the optional route inside `operationRoutes`, beside the required ones.
- `V1.TransactionRoutes.Create` refuses a filled `Alias` or a non-empty `OptionalOperationRoutes`, and `V1.TransactionRoutes.Update` refuses a filled `Alias` or any non-nil `OptionalOperationRoutes` (the empty list included), with a validation error that names the field and points at the `/v2` method. No request is sent: the `/v1` server was observed rejecting both fields with `400`, code `0053`, on create (alias, a non-empty list and the empty list) and on update (alias, a non-empty list and the empty list). The check runs after the path ids and before `Validate`, so a nil input still gets the usual input error.
- Against a `/v2` server older than the versions above, the server's refusal is passed through unchanged and the request is not resent without the fields. This was not observed against an old server; the refusal is expected to look like the `/v1` one for the same fields (`400`, code `0053`).

#### Operation route links

On `/v2`, from Midaz v4.5.0, each item of `operationRoutes` can be a link object, `{"id", "alias", "optional"}`, instead of a plain UUID, and the response serves the alias of each link. The SDK sends links through a field of their own, so a body that uses only `OperationRoutes` is unchanged, byte for byte. The behaviours marked as observed below were observed against a local ledger development build (image of 2026-11-30); the tagged v4.5.0 release was not exercised.

| Field | Where | Minimum Midaz | Wire |
|---|---|---|---|
| `OperationRouteLinks` | `CreateTransactionRouteInput` (`[]TransactionRouteLink`), `UpdateTransactionRouteInput` (`*[]TransactionRouteLink`); builder `WithOperationRouteLinks` on both inputs | v4.5.0 | `operationRoutes`, as an array of objects |
| `TransactionRouteLink{ID, Alias, Optional}` | item of `OperationRouteLinks`; re-exported as `midaz.TransactionRouteLink` | v4.5.0 | `{"id":"<uuid>"}`, with `alias` only when filled and `optional` only when `true` |
| `Alias` (`string`) | `OperationRoute`, read on each item of `TransactionRoute.OperationRoutes` and `TransactionRoute.OptionalOperationRoutes` | v4.5.0 | `alias`, read only |

- `OperationRoutes` and `OperationRouteLinks` are exclusive: fill one of them. `Validate` refuses both on create (both non-empty) and on update (both pointers set, empty lists included), with field `operationRouteLinks`. On create either one is the required list; with neither, the error is still `operationRoutes is required`. When links are set they are the whole list and `OperationRoutes` is not sent, even if `Validate` was not called.
- Each link is always sent as an object, in the order given; there is no conversion to a plain UUID, so a caller that wants plain UUIDs uses `OperationRoutes`. A link with only `ID` was observed to behave like a plain UUID, and `Optional: true` links the operation route as optional.
- On create, an empty list is not sent. On update, a nil pointer leaves the links unchanged and is omitted; a pointer to an empty list is sent as `"operationRoutes":[]`. `WithOperationRouteLinks` copies the list, and on the update input always sets the pointer, so a nil or empty argument sends `[]`.
- Validated locally, for each link with an alias, with field `operationRoutes[i].alias`, the name the server uses in its message: the route-alias rule (1 to 100 letters, digits, `_` or `-`), not a UUID with or without hyphens, and not repeated by another link of the same list. An empty alias means a link without alias. The values are sent as typed.
- Left to the server, and passed through unchanged with its status and code: the same operation route listed twice with a different alias or optionality (`400`, code `0047`), a link that is also in `optionalOperationRoutes` (`400`, code `0541`), an alias another link of the route already has (`409`, code `0583`), a change or removal of a link alias already set (`422`, code `0584`), and an action left without a source operation route (code `0153`, not captured). A zero `ID` in a link is not checked locally either.
- Observed on update: a link sent without alias keeps the alias it already has, and an optional link stays linked when it is missing from `operationRoutes`.
- On a response, `OperationRoute.Alias` is filled only for the links of a transaction route served by `/v2` (create, get, list and update, by ledger and by organization). It was observed empty when the link has no alias, on every `/v1` response and on the operation-route endpoints; it is expected to be empty from a server older than v4.5.0, which was not observed.
- `V1.TransactionRoutes.Create` refuses a non-empty `OperationRouteLinks`, and `V1.TransactionRoutes.Update` any non-nil one (the empty list included), with a validation error that names `OperationRouteLinks` and points at `V2.TransactionRoutes.Create` or `V2.TransactionRoutes.Update`. No request is sent: the `/v1` server was observed rejecting an object in `operationRoutes` with `400`, code `0094`. The check runs after the path ids and before `Validate`, so a malformed link alias gets the `/v2` answer, not the alias rule.
- `X-Idempotency` and resending follow the same rule as the same write with `OperationRoutes`.
- Against a `/v2` server older than v4.5.0, the server's refusal is passed through unchanged and the request is not resent without the links; the same caller can still create the route with `OperationRoutes`. This was not observed against an old server.

### OrganizationOperationRoutes

`Client.V2.OrganizationOperationRoutes`, **V2 only**, Midaz v4.1.0+: the operation-route surface scoped to an organization, `/v2/organizations/{organizationID}/operation-routes`, with no ledger in the path.

- `List(ctx, organizationID, opts)`
- `All(ctx, organizationID, opts)`
- `Pages(ctx, organizationID, opts)`
- `Get(ctx, organizationID, operationRouteID)`
- `Create(ctx, organizationID, input)`
- `Update(ctx, organizationID, operationRouteID, input)`
- `Delete(ctx, organizationID, operationRouteID)`

It takes the inputs, opts and model of `V2.OperationRoutes`: the same create input sends the same body, and the same opts send the same query, on both.

- Validated locally, with no request sent: an empty or path-unsafe `organizationID` or `operationRouteID`, the list opts (`Validate`), a nil input, and an update with no field set.
- A route created here belongs to the organization. The server returns it without `ledgerId`, so its `LedgerID` is the zero UUID.
- The organization scope reaches the routes of every ledger under it: `List` returns them beside the organization's own, each with its `ledgerId`, and `Get`, `Update` and `Delete` act on a ledger route by ID.
- `Get` of a missing route answers `404`, code `0101`.
- Writes follow the `X-Idempotency` rule of `V2.OperationRoutes`: no key by default, a generated key when idempotency is enabled (`MIDAZ_IDEMPOTENCY=true` / `midaz.WithIdempotency(true)`), and the key from `sdkctx.WithIdempotencyKey` whenever one is supplied.
- A server older than v4.1.0 is expected to answer the path with `404`, as the `/v1` surface does for it (code `0484`). This was not observed against an old server. The SDK passes the refusal through unchanged.

### OrganizationTransactionRoutes

`Client.V2.OrganizationTransactionRoutes`, **V2 only**, Midaz v4.1.0+: the transaction-route surface scoped to an organization, `/v2/organizations/{organizationID}/transaction-routes`, with no ledger in the path.

- `List(ctx, organizationID, opts)`
- `All(ctx, organizationID, opts)`
- `Pages(ctx, organizationID, opts)`
- `Get(ctx, organizationID, transactionRouteID)`
- `Create(ctx, organizationID, input)`
- `Update(ctx, organizationID, transactionRouteID, input)`
- `Delete(ctx, organizationID, transactionRouteID)`
- `MoveAlias(ctx, organizationID, transactionRouteID, input)`, Midaz v4.8.0+: `PATCH .../transaction-routes/{id}/alias`

The CRUD methods share the inputs, options and model of `V2.TransactionRoutes`, including `Alias`, `OptionalOperationRoutes`, `OperationRouteLinks` and the `Alias` list filter. `MoveAlias` takes `MoveTransactionRouteAliasInput` and returns `MoveTransactionRouteAliasResult`.

- Validated locally, with no request sent: an empty or path-unsafe `organizationID` or `transactionRouteID`, the list opts (`Validate`), a nil input, an update with no field set, an `Alias` on the create or update input outside the route-alias rule, `OperationRoutes` and `OperationRouteLinks` filled together, and a link alias outside the rules of "Operation route links" above. The list filter `Filters.Alias` is not checked locally; the server decides (an alias that names no route answers an empty page).
- `Filters.Alias` is sent as `alias`, once, on every page, and only when filled; an alias that names no route answers an empty page.
- A route created here belongs to the organization. The server returns it without `ledgerId`, so its `LedgerID` is the zero UUID. The `/v2` list by ledger also returns that route, still without `ledgerId`.
- The organization scope reaches the routes of every ledger under it: `List` returns them beside the organization's own, each with its `ledgerId`, and `Get`, `Update` and `Delete` act on a ledger route by ID.
- `Get` of a missing route answers `404`, code `0105`. Changing or removing an alias already set answers `422`, code `0584`, for the route alias and for a link alias.
- Writes follow the `X-Idempotency` rule of `V2.TransactionRoutes`, the same as `V2.OrganizationOperationRoutes` above.
- `MoveAlias` transfers `Alias` from `FromTransactionRouteID` to the route in the path. Both routes stay active. The SDK rejects an empty or unsafe path ID, nil input, an invalid or missing alias, or a zero source UUID before sending the request.
- After a move, a posting that names legs by `operationRouteId` keeps naming the source route's operation routes, and a validating ledger refuses it (`0116`, `0117`) unless the receiving route links the same operation route; name legs by `operationRouteAlias` instead.
- On a fresh request, if `To` already holds the name, `Moved` is `false` and `From` may hold another alias. While Midaz retains a recorded success, repeating the same request with the same organization, receiving route, body and `X-Idempotency` key returns the original `Moved`, `From` and `To`.
- The SDK reuses the key and body for eligible retries within a call. For retries across calls, supply the original key with `sdkctx.WithIdempotencyKey`. `409` (`0084`) means a request is still running or the key was used with different input.
- A timeout, a `5xx` or `409` (`0605`) can follow a committed move. Read both routes before any resend. Do not switch keys to get past `0605`. The SDK does not expose the replay or fencing headers. If Midaz could not keep the outcome, even the original key can run the move again once the claim expires.
- Missing route: `404` (`0105`). A different alias on the receiver: `422` (`0584`). Wrong source: `422` (`0607`, `IsRouteAliasMoveSourceMismatch`). Incompatible posting rules: `422` (`0608`, `IsRouteAliasMoveRolesMismatch`). The default retry policy does not retry these refusals.
- A server older than v4.1.0 is expected to answer the path with `404`, as the `/v1` surface does for it (code `0484`); one older than v4.3.0 or v4.5.0 is expected to refuse `optionalOperationRoutes`, or `alias` and the link objects. Neither was observed against an old server. The SDK passes the refusal through unchanged.

### Transactions

The one family whose two surfaces differ in **shape**, not only in path.

`V1.Transactions`, returning `models.Transaction`:

- `CreateJSON(ctx, orgID, ledgerID, input)` - **V1 only**, as are the three below
- `CreateInflow(ctx, orgID, ledgerID, input)`
- `CreateOutflow(ctx, orgID, ledgerID, input)`
- `CreateAnnotation(ctx, orgID, ledgerID, input)`
- `CreateBlock(ctx, orgID, ledgerID, input)`
- `CreateUnblock(ctx, orgID, ledgerID, input)`
- `Get` / `List` / `All` / `Pages` / `Count(ctx, orgID, ledgerID, ...)`
- `UpdateTransaction(ctx, orgID, ledgerID, transactionID, input)`
- `UpdateOperation(ctx, orgID, ledgerID, transactionID, operationID, input)`
- `Commit` / `Revert` / `Cancel(ctx, orgID, ledgerID, transactionID)`

`V2.Transactions`, returning `models.TransactionV2` (the two `...CrossLedger` creates return the group instead):

- `CreateDirect(ctx, orgID, ledgerID, input)` - settles immediately
- `CreateHold(ctx, orgID, ledgerID, input)` - reserves value for a later `Commit`
- `CreateBlock` / `CreateUnblock(ctx, orgID, ledgerID, input)`
- `CreateBatch(ctx, orgID, ledgerID, items)` - posts `direct` and `hold` items (`models.TransactionBatchItemV2`) to `POST /v2/transactions/batch` as one atomic batch, all or none, under one idempotency key from `sdkctx` (else auto; an item carrying its own `IdempotencyKey` is refused); returns the transactions in `Order`
- `CreateDirectCrossLedger(ctx, input)` - posts a `direct` whose legs name more than one organization and ledger pair to `POST /v2/transactions/direct`; returns `models.CrossLedgerTransactionGroupV2`
- `CreateHoldCrossLedger(ctx, input)` - the same for `hold` via `POST /v2/transactions/hold`; the group carries only the parts the hold reserved
- `Get` / `List` / `All` / `Pages` / `Count(ctx, orgID, ledgerID, ...)`
- `Get` with a context tagged by `sdkctx.WithoutTransactionFees` reads the transaction without its fee list (see [The fee list of a V2 transaction](#the-fee-list-of-a-v2-transaction))
- `GetFees(ctx, orgID, ledgerID, transactionID)` - reads only the fee list of a transaction from `GET /v2/organizations/{organizationID}/ledgers/{ledgerID}/transactions/{transactionID}/fees`; returns `*models.TransactionFees`
- `GetReversal(ctx, orgID, ledgerID, transactionID)` - Midaz 4.7.0+. Reads `GET /v2/organizations/{organizationID}/ledgers/{ledgerID}/transactions/{transactionID}/reversal`; returns `*models.TransactionReversal` (`Reverted`, and `ReversalTransactionID` whenever `Reverted` is true). It answers as soon as a revert is applied, before the transaction lists show it. A source the ledger cannot read comes back as the API error, never as `Reverted` false; a transaction the ledger does not hold answers `404`. Path ids are checked locally.
- `GetIdempotencyOutcome(ctx, orgID, ledgerID, key)` and `FenceIdempotencyKey(ctx, orgID, ledgerID, key)` - Midaz 4.8.0+. Read and fence the X-Idempotency key of a single-transaction create (`GET` and `POST /v2/organizations/{organizationID}/ledgers/{ledgerID}/transaction-idempotency[/fence]`); both return `*models.TransactionIdempotency` (`Outcome`: `IdempotencyOutcomeRecorded`, `Undetermined`, `Absent` or `Fenced`; `TransactionID` when recorded). `GetIdempotencyOutcome` is a snapshot of the primary, never proof that no create applied. Only the `Fenced` answer of `FenceIdempotencyKey` proves that no single-transaction create under the key moved money, and only when the creates were sent with `X-TTL` 604800 and the fence lands within 7 days of the first send. After `Fenced`, every single-transaction create under the key answers 409 (`0084`) for at least 7 days from when the fence request reached the ledger. Batch (`CreateBatch`) and cross-ledger creates use other key namespaces: the read answers `Absent` for their keys and the fence does not stop them. The fence is as durable as an acknowledged transaction: without a synchronous standby a failover can lose it. Both operations refuse a key containing the byte `0x1F` with 400 and API code `0185`. The fence is idempotent, takes no `X-Idempotency` header and is sent once; a ledger not on the PostgreSQL engine, or switching, answers 503 with API code `0570`. The key is sent as the `key` query parameter, escaped. An empty key is refused locally.
- `Update(ctx, orgID, ledgerID, transactionID, input)`
- `Commit` / `Revert` / `Cancel(ctx, orgID, ledgerID, transactionID)`; V2 also has `RevertWithInput(ctx, orgID, ledgerID, transactionID, input)` (Midaz 4.7.0+), which takes a `*models.RevertTransactionV2Input` and sends only its filled fields, `description` (of the reverse transaction; the original's is kept when empty) and `accountBlockExceptionId` (a single-use account-block exception that lets the reverse debit a blocked account; the server refuses one that does not exist, expired, was used or does not cover the debit with `422` `0508`). An input with no field set sends no body, exactly as `Revert`; a nil input or an exception ID that is not a UUID is refused before the request. `RevertWithDescription(ctx, orgID, ledgerID, transactionID, description)` (Midaz 4.7.0+) is its shortcut with only the description and sends the same body. Like `Revert`, both stamp `X-Idempotency` only from `sdkctx.WithIdempotencyKey`, never an auto key, and without a key the request is sent once: set a key when the revert carries an exception, so a resend after a lost response is deduplicated.

The four V1 creation styles nest a `send` envelope (`send.source.from`, `send.distribute.to`) behind four endpoints. All four V2 creates share **one** request type, `models.CreateTransactionV2Input`, which is flat: an asset, a total, and two leg arrays (`Debits`, `Credits`). Nothing in the payload says which action runs — the endpoint does.

The V2 creates are posted at the **top level** (`POST /v2/transactions/direct`); the URL carries no organization or ledger at all. Instead **every leg** names the pair its account belongs to, and the server refuses a body whose legs disagree, except a cross-ledger `direct` or `hold`, which Midaz v4.1.0+ accepts when `crossLedger.enabled` is on (below). The facade still takes `(orgID, ledgerID)` and stamps them onto any leg that left them empty, into a deep copy — so a caller reusing one input across two ledgers cannot carry the first call's scope into the second. A leg that names a *different* pair is refused rather than posted into the wrong ledger.

Since Midaz v4.1.0 a `direct` or `hold` whose legs name **two or more** pairs is accepted as a cross-ledger transaction when every ledger involved has `crossLedger.enabled`, and the server answers with an atomic group instead of one transaction. `CreateDirectCrossLedger` and `CreateHoldCrossLedger` are the separate methods for it; the single-ledger creates above keep their scope stamping and their refusal of a leg in another pair unchanged.

- They take **no** `(orgID, ledgerID)`: a cross-ledger request has no single addressed pair, so each leg's `OrganizationID` and `LedgerID` are the caller's data. The facade trims surrounding whitespace from them, fills nothing, and leaves the caller's input untouched; a leg without either is refused by validation.
- Legs that all name **one** pair, compared ignoring letter case as the server does, are refused locally with a validation error that points at `CreateDirect` / `CreateHold`, before anything is sent.
- `models.CrossLedgerTransactionGroupV2` carries `GroupID` and `Transactions []models.TransactionV2` in the order the server served them. A `direct` group holds one transaction per ledger. A `hold` group holds **only the parts the hold reserved** (PENDING); the rest are created on `Commit`, which, like `Cancel`, takes a member's ID and moves the whole group.
- A 2xx that is not a group (no `groupId` or no transactions, which is what a single-transaction body looks like) is a response-decode error (`errors.IsResponseDecodeError`), never a zero-valued group with a nil error.
- The SDK checks neither the server version nor the setting. The refusal comes back as the API error with its status and code: `0249` when `crossLedger.enabled` is off, `0499` from a server that takes legs in one pair only.
- Idempotency follows the other V2 creates (input or `sdkctx` key, auto key only with `midaz.WithIdempotency(true)` / `MIDAZ_IDEMPOTENCY=true`). The server documents keeping a key after a failed or timed-out create for single-ledger creates, not for cross-ledger ones.

A V2 leg carries **exactly one** value expression: an explicit `Amount`, or a `Share` of the transaction total. Both, or neither, is refused before the request leaves.

`CreateTransactionV2Input.Skip` (`*models.TransactionV2Skip{Fees, Tracer, DebtSettlement}`) opts one create out of the fee engine, the Tracer, the debt settlement of its credits, or any mix, on all four V2 creates. Nil sends no `skip`; `&models.TransactionV2Skip{}` sends `"skip":{}`, which the server reads as no skip; a set flag sends only that flag. The server honours a flag only when the ledger's override policy allows it (`Ledgers.UpdateSettings` with `models.NewUpdateLedgerSettingsInput().WithAllowFeeSkip(true)` / `WithAllowTracerSkip(true)`) and otherwise refuses the create with `0490` (`errors.IsSkipNotPermitted`). `DebtSettlement` keeps the credits of a `/v2` direct, single or batch item, from repaying overdraft or collecting fee debt; it needs `WithAllowDebtSettlementSkip(true)` on the ledger (otherwise `0490`), and any other action or a cross-ledger body is refused with `0610`. The response's `FeesSkipped` / `TracerSkipped` / `DebtSettlementSkipped` report what actually ran.

#### Optional contract fields on a V2 create

`models.CreateTransactionV2Input` takes these optional fields on all four V2 creates, on each `CreateBatch` item and on the two cross-ledger creates. Each is omitted from the body when empty, so a caller who fills none of them sends the same body as before.

| Field | JSON | Where | What it is |
|---|---|---|---|
| `Scheme` | `scheme` | transaction | payment scheme, for example `PIX`, `WIRE`, `CARD` or `CRYPTO` |
| `SubType` | `subType` | transaction | subType, for example `instant` or `refund` |
| `RouteAlias` | `routeAlias` | transaction | alias of the transaction route, the alternative to `RouteID` |
| `OperationRouteAlias` | `operationRouteAlias` | transaction and each leg | alias of the operation route link, the alternative to `OperationRouteID` |
| `AccountBlockExceptionID` | `accountBlockExceptionId` | transaction | single-use account-block exception (UUID) that authorizes one debit out of a blocked account |
| `Restricted` | `restricted` | transaction | label the ledger only records: returned on reads and inherited by a revert, it changes nothing about posting; accepted wherever `scheme` is: direct, hold, block, unblock, batch items and the cross-ledger direct and hold creates |
| `Counterparty` | `counterparty` | transaction, batch item | optional `models.Counterparty{Kind, Institution, Branch, AccountNumber, AccountType}`, `Kind` one of `CounterpartyKindExternalAccount`, `CounterpartyKindInternalAccount`, `CounterpartyKindBill`. The ledger validates it, does not record or return it, and forwards it to the Tracer; the SDK does not check it. Send it only after every ledger pod of every role runs the release that accepts it (an older pod refuses the key); no rollback rule |
| `ReleaseSettlesDebt` | `releaseSettlesDebt` | transaction, hold only | canceling the hold repays the source's overdraft up to the released amount and collects its fee debt; commit settles nothing; reads do not return it; any other action and any cross-ledger request, the cross-ledger hold included, is refused with `0610`. From Midaz 4.10.0, canceling a hold that was created with route validation always repays used overdraft without it |
| `NoOverdraft` | `noOverdraft` | transaction, batch item | Midaz 4.10.0+: no source account of the transaction draws overdraft, so a short balance is refused with `422` `0018`; destinations follow their usual rules and a deferrable fee can still open a fee debt; accepted on direct, hold, block, unblock, batch items and the cross-ledger direct and hold creates; reads do not return it |
| `ExternalPaysNoFees` | `externalPaysNoFees` | single-ledger direct only: single create or batch item | a source account of type external pays no fee charged on top; the other non-exempt sources pay it in full, and when there is none the item is `exempt` with reason `external_source_pays_no_fees`; reads do not return it; any other action and any cross-ledger request is refused with `0610`. Also on `models.FeeEstimateInput` |
| `Metadata` | `metadata` | each leg (`models.TransactionV2Leg`) | flat attributes stored on the operation the leg produces |

**ID or alias, not both.** Each level takes the route ID or the route alias: `RouteID` or `RouteAlias` on the transaction, `OperationRouteID` or `OperationRouteAlias` on the transaction and on each leg. An operation route alias is resolved inside the transaction route. On a leg it MUST come with `RouteID` or `RouteAlias` on the transaction. On the transaction it MUST come with one of them only when some leg inherits it, that is, names neither `OperationRouteID` nor `OperationRouteAlias` of its own; when every leg names its own, the server discards the transaction-level alias unresolved and accepts the body.

**Values travel as typed.** The SDK checks `Scheme` and `SubType` in the form the server normalizes them to, but sends the caller's value unchanged: `" pix "` leaves as `" pix "`. The server trims and upper-cases the scheme, trims and lower-cases the subType, and the transaction it returns carries that normalized form. A value of only spaces is accepted and treated by the server as absent. The caller's input is not modified, leg metadata included.

Refused locally, before the request leaves, as a validation error naming the field (and, on a leg, `debits[i]` or `credits[i]`):

- `Scheme` that, trimmed and upper-cased, is not 1 to 50 characters of `A-Z`, `0-9`, `_` or `-`.
- `SubType` longer than 50 bytes once trimmed and lower-cased (the byte count is taken after lower-casing, which can change it).
- A route ID and its alias filled together, on the transaction or on a leg.
- `RouteAlias` or `OperationRouteAlias` that is not 1 to 100 letters, digits, `_` or `-`, or that the server reads as a UUID: the SDK runs the same `uuid.Parse` the server does, which reads the hyphenated form, 32 hexadecimal digits, and any 38 characters whose middle 36 are a hyphenated UUID, in any case. A value of only spaces counts as filled and is refused.
- `OperationRouteAlias` on a leg without `RouteID` or `RouteAlias` on the transaction, and `OperationRouteAlias` on the transaction without either of them when a leg inherits it.
- Leg `Metadata` that breaks the rule the transaction `Metadata` follows (nested values, empty or over-long keys, `.` or a leading `$` in a key). A value that is an array passes this local check, as it does on the transaction metadata, and is refused by the server.
- `AccountBlockExceptionID` that is not a UUID.

Left to the server, because they depend on ledger state or on the action; the refusal comes back as the API error with its status and code:

| Code | Status | When |
|---|---|---|
| `0579` | 404 | `RouteAlias` names no transaction route in the organization |
| `0508` | 422 | the account-block exception does not exist, expired, was already used, or does not cover this debit |
| `0509` | 400 | `AccountBlockExceptionID` sent on the hold action |
| `0512` | 400 | leg metadata carries a key the ledger reserves, such as `feeLeg` |
| `0053` | 400 | a ledger that predates a field refuses the body as carrying an unexpected field; `CreateBatch` answers `0517` for the whole batch, with the key named in the error details |

**Rollout of `DebtSettlement`, `ReleaseSettlesDebt` and `Restricted`:** one-way. Send them, and enable the setting, only after every ledger pod of every role runs Midaz 4.8.0 or later and migration `000099` has reached every database. An older pod refuses a record that carries them, or cancels a hold carrying `ReleaseSettlesDebt` without settling the debt, so once a field was sent never roll Midaz back below that release.

`CapToBatchCredit` on a `TransactionBatchItemV2` hold item caps it to the net credited by preceding direct items, less preceding capped holds; deferrable fee credits do not count. An unsupported shape, a direct item or an empty cap returns `0610`. It is not persisted and adds no rollback rule: an older pod refuses it, so send it only after every ledger pod runs the release.

**Rollout of `ExternalPaysNoFees`:** send it only after every ledger pod of every role runs Midaz 4.9.0 or later (an older pod refuses the key with `0053` on a single create, and refuses a whole batch with `0517`, naming the key in the error details). Before rolling Midaz back below that release, stop every producer that sends it: the older pod refuses the key, and a request resent without it debits the fee from the external account.

**Rollout of `NoOverdraft`:** send it only after every ledger instance runs Midaz 4.10.0 or later (an older one refuses the key with `0053` on a single create, and refuses a whole batch with `0517`). Before rolling Midaz back below that version, stop every producer that sends it.

**Rollout of `SubType`:** send it only after Tracer and every ledger pod run a version that accepts it, Tracer first. Until then the ledger refuses the body with `0053`, and a whole batch with `0517`.

A create the Tracer refuses (enforce mode) is refused before any balance moves with `0177` (limit exceeded), `0531` (rule asked for review or could not be evaluated), `0532` (reservation request rejected) or `0535` (rule denied), all matched by `errors.IsTransactionReservationDenied`. midaz emits these only as a 422, which the SDK's retry transport does not retry.

On a transaction that belongs to a cross-ledger group, V2 `Commit`, `Cancel` and `Revert` act on the whole group and the server answers with the group; the SDK returns the member the call addressed (for `Revert`, the reversal whose `ParentTransactionID` is that transaction), and a group without it is a response-decode error naming the group.

`models.TransactionV2` is not `models.Transaction` with fields added: it drops four V1 fields the surface does not serve (`chartOfAccountsGroupName`, `route`, `source`, `destination`), carries two V1 dropped (`FeesSkipped`, `TracerSkipped`), and adds `DebtSettlementSkipped` and `Restricted` (both `bool`, false when absent). It names the participating aliases `Debit`/`Credit` rather than `Source`/`Destination`. It also carries `Fees`, the fee list of the transaction (below).

On every operation that returns a `models.TransactionV2` (the creates, the batch, the cross-ledger groups, `Get`, `List`, the lifecycle actions), it also decodes `Scheme` (upper case), `SubType` (lower case) and `CreatedBy` (the user id or client id that created it) when the server sends them. Each is empty when the transaction declared none, when the ledger does not record creators, or when the server does not serve the field. Each `OperationV2.Metadata` carries the metadata of the leg that produced it.

`models.TransactionV2` also decodes where a transaction sits in a batch or a group:

- `Order` (`order`, `int`) is the one-based logical order the server assigns the transaction in a batch or a cross-ledger group. On `CreateBatch` it is the `Order` the item declared, not its index in the request array: the server answers the transactions sorted by it. On the group `CreateDirectCrossLedger` and `CreateHoldCrossLedger` return, it numbers the per-ledger transactions in decomposition order, and the grouped `Commit`, `Cancel` and `Revert` answers number their members too, so the member those methods return carries it. Zero means the response did not carry it, as with the single-ledger `CreateDirect` and `CreateHold`, `Get` and `List`.
- `GroupID` (`groupId`, `string`) is the cross-ledger group the transaction belongs to, the same id as the group's `GroupID`. The server sends it on every transaction of a cross-ledger group, wherever the transaction is answered: the group answers of the creates, `Commit`, `Cancel` and `Revert`, `Get`, `List` and `Update`. Empty means the transaction is not in a group or the response did not carry the id.

`accountPlanFees` stays without a field (see [The fee list of a V2 transaction](#the-fee-list-of-a-v2-transaction)).

Structured splits (multiple sources or destinations in one transaction) are multiple `Debits` / `Credits` entries on V2, and multiple `Distribute.To` entries on the V1 send payload. There is no dedicated DSL endpoint on either.

#### What a transaction list can narrow by

The date range, the sort direction, and **one metadata predicate** on either surface, plus the parent transaction filter on `/v2` only (below).

Six `TransactionsFilters` fields — `Status`, `AssetCode`, `Reference`, `SourceAccount`, `DestinationAccount`, `Route` — are **refused before the request is built**, naming every one the caller set. The ledger never honored them: both list routes call the same server function, which parses `status` and `asset_code` and then discards them (`ToCursorPagination` returns only limit/cursor/sort_order/start_date/end_date), and never parses the other four at all. Setting one previously returned the whole unfiltered ledger with a nil error, which is why refusal replaced it in v5. `Status` and `Route` remain honored by `Count`.

The metadata pair (`Filters.MetadataKey` + `MetadataValue`, rendered as `metadata.<key>=<value>`) is the only content filter that survives on both surfaces (the `/v2` list also honours the parent transaction filter below), which is why a correlation identifier belongs in transaction metadata at create time — useful for lost-response recovery where the Midaz transaction id was never received. An empty search does not prove that the create failed: with the PostgreSQL engine, Midaz 4.9.0 and later save the metadata of a `/v2` direct create after the answer. Send the same body again with the key you set before the first send (with none if you sent none and automatic keys are off), only within its `X-TTL` (300 seconds by default); a key added or generated later posts again (see [errors.md](../errors.md)). Only one metadata predicate is honored per request (not AND-combinable). Metadata keys are not indexed by default; for a hot correlation key, create the index via `MetadataIndexes.Create(ctx, "transaction", input)` to avoid a backend collection scan at scale.

`Filters.ParentTransactionID` narrows the list to the transactions whose parent is that transaction, such as the reversal `Revert` created. It MUST be a UUID in its 36-character hyphenated form, in either letter case; any other value, the 32-digit form without hyphens included, is refused by `TransactionsListOpts.Validate` on every surface, before anything is sent. Where it is honoured and where it is refused:

| Surface | Behavior |
|---|---|
| `V2.Transactions.List`, `Pages`, `All` | sent as `parent_transaction_id` on every page request |
| `V1.Transactions.List`, `Pages`, `All` | refused locally with a validation error naming `ParentTransactionID` and pointing at `V2.Transactions.List`; nothing is sent |
| `V1.Transactions.Count`, `V2.Transactions.Count` | refused locally with a validation error naming `ParentTransactionID`; nothing is sent. The `/v1` count declares no such parameter and the `/v2` count returns the same total with or without it |

`Filters.Restricted` (`*bool`, nil sends nothing) narrows the `V2.Transactions.List`, `Pages` and `All` to the transactions whose restricted label is true or not true, sent as `restricted=true` or `restricted=false` (Midaz v4.8.0+); the `/v1` list and both counts never send it.

Lists are eventually consistent: right after a `Revert` the reversal may take a moment to appear, so an empty page means retry, not "no reversal". Without the filter, the query of both lists is unchanged.

#### The fee list of a V2 transaction

Under the Midaz **4.6.0** contract a `/v2` transaction carries the list of fees the ledger evaluated for it: what each fee amounted to and what happened to it. `models.TransactionV2.Fees` (`*models.TransactionFees`) decodes it, with `TransactionID`, `Recorded`, `Available` and `Items []models.TransactionFeeItem`, one item per fee in evaluation order.

`Fees` is filled on `CreateDirect` and `CreateHold` (a replayed idempotent `CreateDirect` included, as measured), on each transaction `CreateBatch` returns, on each transaction of the group `CreateDirectCrossLedger` and `CreateHoldCrossLedger` return, and on `Get`. It is nil when the response carried no `fees` key, for one of three causes:

- the operation does not serve it: `List` / `Pages` / `All`, `Update`, `Commit`, `Cancel` and `Revert` answer without it; `Get` or `GetFees` afterwards returns it;
- `Get` ran with a context tagged by `sdkctx.WithoutTransactionFees`;
- the server predates the 4.6.0 contract.

```go
// Only the fee list, from the dedicated route.
fees, err := client.V2.Transactions.GetFees(ctx, orgID, ledgerID, transactionID)
if err != nil {
	return err
}

fmt.Println(fees.Recorded, fees.Available, len(fees.Items))

// The read by id without the list: tx.Fees is nil.
tx, err := client.V2.Transactions.Get(sdkctx.WithoutTransactionFees(ctx), orgID, ledgerID, transactionID)
if err != nil {
	return err
}

fmt.Println(tx.ID, tx.Fees == nil)
```

**Reading without the list.** `sdkctx.WithoutTransactionFees(ctx)` makes `V2.Transactions.Get` send `include_fees=false`, and the server leaves `fees` out. An untagged `Get` sends no query, the same request as before the list existed. Only `Get` reads the tag; the creates, the listings and `GetFees` ignore it. The server removes the list only for `false`, in any letter case, and keeps it for any other value; the SDK only ever sends `false`. A 4.6.0 server answers a read that carries an unknown query as it answers one without it.

**`GetFees`.** Path ids are checked locally (empty, padded or path-like ids are refused before anything is sent) and the server version is not checked. Every error response comes back as the API error with its status and code, the `404`/`0007` for a transaction the ledger does not hold included. When the ledger cannot read the list, the route answers `503`/`0567` instead of a list; `GetFees` gives it no handling of its own, so the SDK retries it as any read answered with `503` (once with `sdkctx.WithoutHTTPRetries`) and then returns the API error.

**States.** The SDK passes `Recorded` and `Available` on exactly as served: it does not read again, does not turn a state into an error and does not fetch the list by another route.

| `Recorded` | `Available` | Meaning |
|---|---|---|
| `true` | `true` | `Items` is the list. |
| `false` | `true` | The transaction has no list: no fee evaluated, created before the ledger recorded lists, fees skipped, or an annotation. A ledger that does not record lists (`TRANSACTION_FEE_ITEMS_ENABLED` off) also answers this for a transaction that paid a fee, so it does not mean "no fee": the fee operations of the transaction show what was charged. |
| `false` | `false` | The ledger could not read the list; `Items` is empty and says nothing about the fees. By the contract, a create always answers with `Available` true and `GetFees` answers `503`/`0567` instead, which leaves `Get` as the read that carries this state, with `200`; the state was not reproduced. Read the transaction again to get the list. |

**Items.** `FeeKey`, `Label`, `Source` (`package` or `account_plan`), `AssetCode`, `Amount` (a decimal string, `"0"` when the outcome is `exempt` or `quota`), `Deductible` and `Outcome` (`charged`, `exempt`, `quota`, `released`, `reversed`) are always served. The rest depend on the fee: `Reason` on an `exempt` fee (`all_accounts_exempt`, `all_source_accounts_exempt`, `all_destination_accounts_exempt`, `cross_ledger_bridge`, `external_source_pays_no_fees`, `zero_fee_amount`); `PackageID` on a `package` fee; `AccountID`, `AccountAlias`, `AccountPlanID`, `AccountPlanVersion`, `Unit` and `FreeQuota` on an `account_plan` fee; `Collected`, `Deferred` and `FeeDebtIDs` on a deferrable fee of a direct transaction. A field the server does not send stays nil or empty; `FeeDebtIDs` decodes as nil when the key is absent and as an empty slice when the server sends `[]` (the payers funded the whole fee), and its ids are not UUIDs (`<transactionId>:from:<n>:debit`). An outcome, reason or source the SDK does not know decodes as its raw string. A canceled hold reads its charged fees as `released`; a `Revert` creates a reversal transaction whose list shows them as `reversed`, while the reverted transaction keeps its own.

**Deprecated on the server.** `accountPlanFees` on the transaction and the metadata keys `feeApplied`, `packageAppliedID` and `feeExemption` are deprecated: the list answers the same per fee. The server still writes and returns them. `accountPlanFees` has no field in the SDK; the three keys stay in `TransactionV2.Metadata` as served.

**Older servers.** How a server earlier than 4.6.0 answers `include_fees` and the dedicated route was not tested. A `TransactionV2` serialized back emits `fees` only when the response carried it.

### Count method behavior

`Count(...)` is exposed on the `Organizations`, `Ledgers`, `Assets`, `Portfolios`, `Segments`, `Accounts` and `Transactions` accessors, on both surfaces. `AccountTypes` has no count endpoint on either version.

These methods call Midaz `metrics/count` endpoints with `HEAD` and read the integer count from the `X-Total-Count` response header. If the header is missing, blank, non-integer, negative, or overflowing, the SDK returns a response-decode error (`errors.IsResponseDecodeError`).

**`Transactions.Count`'s default window is TODAY, not the ledger.** The SDK omits the dates when the opts leave them unset, and the server then fills in the current UTC day. A `Count` with a zero `TransactionsListOpts` therefore answers "how many transactions today" — a number that looks plausible to a caller reading it as the ledger total.

To count any other span set `StartDate` and `EndDate` in the **same formats `List` takes** from the same opts struct: a pure date (`YYYY-MM-DD`) or a date-time in RFC 3339 (with `Z` or an offset), `YYYY-MM-DDTHH:MM:SS` or `YYYY-MM-DD HH:MM:SS`. A value without a zone is read as UTC, and the two bounds may use different formats. A pure date names a whole day and both bounds are inclusive: `2026-01-01` to `2026-01-31` counts from the first instant of January 1st through the last instant of January 31st. A date-time names that exact instant. On Midaz v4.5.0 and later an end at `00:00:00` or `23:59:59` in its own offset is read as the whole day, so `Count` agrees with `List`; a ledger before v4.5.0 reads a date-time end on `Count` as that exact instant (its lists still widen it), so on those ledgers use a pure-date end to count a whole day. At param-mapping time the SDK widens each pure date to the boundary instants (`T00:00:00Z` for the start, `T23:59:59.999999999Z` for the end), sends an RFC 3339 date-time as written and a zoneless date-time as RFC 3339 with `Z` and the same clock, because a Midaz ledger before v4.5.0 accepts only RFC 3339 on this endpoint. An offset is not converted to UTC, so the server reads the end's clock in its own offset. A caller never carries two date formats for one struct.

### MetadataIndexes

- `List(ctx, entityName)`
- `Create(ctx, entityName, input)`
- `Delete(ctx, entityName, metadataKey)`

`List` returns a non-paginated `[]models.MetadataIndex` slice. There are no `All` or `Pages` helpers because the service does not use the SDK `ListResponse` pagination envelope.

### Dashboards

Served on both surfaces: `V1.Dashboards` and `V2.Dashboards`. Midaz 4.6.0+. Read only.

- `GetAssets(ctx, orgID, ledgerID)` - Sends `GET /v1/organizations/{orgID}/ledgers/{ledgerID}/dashboard/assets` on `V1.Dashboards`, and the same path under `/v2` on `V2.Dashboards`, with no body and no query, and returns `*models.LedgerDashboardAssets`: per asset, the `Asset` code, the number of `Accounts` that hold it and the summed `Available` and `OnHold` (decimals, decoded without floating point), plus `UpdatedAt`.
- `GetMetrics(ctx, orgID, ledgerID, window)` - Sends `GET .../dashboard/metrics` with the window as query, and returns `*models.LedgerDashboardMetrics`: the `Total` of transactions in the window, `ByStatus` (a `map[string]int64` keyed by the status the server sends, unknown ones included), `VolumeByAsset` and `ReversalsByAsset` (`Asset`, decimal `Amount`, `Transactions`), and `WindowStart`, `WindowEnd` and `UpdatedAt`.
- `GetVolume(ctx, orgID, ledgerID, window)` - Sends `GET .../dashboard/volume` with the window as query, and returns `*models.LedgerDashboardVolume`: the `Points` of the series (`Date` as `yyyy-mm-dd` text, `Transactions`, `ByAsset`), and `WindowStart`, `WindowEnd` and `UpdatedAt`.

**The window: `models.DashboardWindow`.** Three strings, `Period`, `StartDate` and `EndDate`, sent as `period`, `start_date` and `end_date` exactly as given (no trimming, no reformatting); an empty field is left out of the query. The zero value sends no window, and the server answers for its default, the last 30 days. The server accepts `Period` `7d`, `30d` or `90d`, and a date as RFC3339, `yyyy-mm-dd` or `yyyy-mm-dd hh:mm:ss` (the last two read in UTC); an end at `00:00:00` or `23:59:59` covers that whole day in its own time zone, and the window may not exceed 90 days. `Period` and the dates are mutually exclusive. `GetAssets` takes no window: it is the position now, read from the balances.

**What is refused, and where.** The SDK refuses before sending an empty or unsafe organization or ledger id, and an ambiguous window: a `Period` together with any date, or only one of the two dates (a validation error naming the operation; a blank `Period` is not empty and counts as set). Every other window value goes to the server, which refuses an unknown period, a malformed date or a window longer than 90 days with `400`/`0498`. Server refusals keep their status and code (`errors.GetStatusCode`, `(*errors.Error).APICode`) in both the `/v2` `problem+json` and the `/v1` legacy shape. A `2xx` that lacks a top-level field the contract requires (an empty body, `null`, `{}`, an object missing any of them, or carrying a non-list one as `null`) is a response-decode error with a nil result; a list sent as `null` is accepted and delivered as a nil slice, and zeros are delivered. Only the top level is checked, not the fields of the list items. A `503` is retried by the default read retry policy. Against a server without the routes the SDK passes the `404`/`0484` refusal on (inferred from the answer for a route that does not exist; not executed against an older server; the server version is not checked first).

**Reading the answers.**

- The server sends each answer with `Cache-Control: private, max-age=60`, so it may be up to 60 seconds old; `UpdatedAt` says when it was computed.
- A ledger that does not exist answers `GetAssets` with no positions and `GetMetrics` with zeros and empty lists, not an error.
- Amounts are per asset and are never summed across assets. `VolumeByAsset` is the gross settled volume (transactions in status `APPROVED`), reversal legs included; `ReversalsByAsset` is the part of it made of reversal legs. A net volume cannot be derived from the two alone.
- The volume series has one point per UTC day the window touches, days without transactions included, in the order the server sent them. The window is not aligned to midnight, so a `7d` window may answer eight points.

### CRM services

There is no CRM plane and no CRM base URL. Midaz folded these resources into the ledger surface, so they route over the **Ledger** plane client like every other ledger accessor, and they are **/v2 only** — Midaz removed CRM from /v1. Tenant scope is derived from Access Manager/JWT claims; the SDK does not expose or send `X-Tenant-ID`.

#### Holders

The server paginates holders by page number, with no `next_cursor` and no total: set `HoldersListOpts.Page` to fetch a given page, and `Pages` / `All` advance it. `Cursor` is still sent as before, but the server does not use it to paginate this route.

- `List(ctx, organizationID, opts)` - `opts.Filters` narrows by `Document` and `ExternalID`; `IncludeDeleted` adds soft-deleted holders. A set `Filters.Name` or `Filters.Status` (deprecated; the ledger ignores both) is refused before the request with a validation error (`errors.IsValidationError`); a value that is only whitespace counts as set and is refused too. `All` and `Pages` refuse it as well.
- `All(ctx, organizationID, opts)`
- `Pages(ctx, organizationID, opts)`
- `Create(ctx, organizationID, input)`
- `Get(ctx, organizationID, holderID)` - Use `sdkctx.WithIncludeDeleted(ctx, true)` to include soft-deleted holders.
- `Update(ctx, organizationID, holderID, input)`
- `Delete(ctx, organizationID, holderID)` - Use `sdkctx.WithHardDelete(ctx, true)` for irreversible hard delete.
- `ListByIDs(ctx, organizationID, ids)` (`V2.Holders.ListByIDs`, Midaz 4.7.0+) - reads 1 to 100 holders in one response, sending only one comma-separated `ids` query value, as given, and no page, limit, cursor, sort order or filter, since the server refuses `ids` together with `page`, `limit` or a metadata filter. It answers each ID once and keeps its own list order rather than the order requested; the SDK neither deduplicates nor reorders. An empty list and more than 100 IDs are refused before sending, unlike `Accounts.ListByIDs`, which refuses only an empty list and leaves the upper bound to the server; the format of each ID is left to the server (`400` `0082`). A server older than 4.7.0 may ignore `ids` and answer the unfiltered list. It is a separate method: `HoldersListOpts` has no `ids` filter, and `List`, `Pages` and `All` never send one.
- `GetCustomFieldValue(ctx, organizationID, holderID, key)` - reads one custom field value of a holder by key; returns `*models.CustomFieldValue`. See [CustomFieldDefinitions](#customfielddefinitions).
- `ListCustomFieldValueChanges(ctx, organizationID, holderID, key, opts)` - one cursor page of the change history of that value, oldest first; `opts` is `models.CustomFieldValueChangesListOpts`; returns `*models.ListResponse[models.CustomFieldValueChange]`.
- `CustomFieldValueChangePages(ctx, organizationID, holderID, key, opts)` / `AllCustomFieldValueChanges(ctx, organizationID, holderID, key, opts)`

#### Aliases — removed, renamed to Instruments

There is **no alias accessor**. Midaz renamed the resource to *instruments* and serves it on /v2 only; the server has no alias route at any version. `models.AliasesListOpts` and `models.AliasesFilters` are gone with it. See `V2.Instruments` under the plane-native accessors below.

The shared CRM value types the alias models used to carry — `BankingDetails`, `RegulatoryFields`, `RelatedParty` — survive in `models/crm_shared_types.go`, because instruments and composition use them.

### Plane-native accessors (v4 remodel)

Concrete facades added in the v4 remodel over the typed generated plane clients (`internal/gentracer` for the Tracer plane, `internal/genledger` for the ledger-plane extensions). Their public surface is exactly `models.*` + `*errors.Error`; the generated types never leak. Tracer-plane accessors (`Rules`, `Limits`, `Validations`, `Reservations`, `AuditEvents`, `TracerDashboards`, `Policies`) are flat — they are not scoped by organization/ledger path segments. The ledger-plane accessors carry organization (and where noted, ledger/holder) path scope.

#### Rules

Tracer plane. Rule definitions and their lifecycle.

- `Create(ctx, input)`
- `Get(ctx, id)`
- `Update(ctx, id, input)` - `input.AsDraft()` (`UpdateRuleInput.Draft`, Midaz 4.7.0 and later) sends `?draft=true`, so a change of expression, action or scopes is written as the rule's draft version instead of applying at once; without it the request is unchanged. A Tracer older than 4.7.0 ignores the flag and applies the change at once (a nil `DraftVersion` in the answer means nothing was drafted). The answer is the current content, not the drafted one: the draft shows in `ListVersions`. A content edit while a draft is pending is refused with code `0602`.
- `Delete(ctx, id)`
- `Activate(ctx, id)`
- `Deactivate(ctx, id)`
- `Draft(ctx, id)`
- `Publish(ctx, id, opts)` - `POST /v1/rules/{rule_id}/publish` (Midaz 4.7.0 and later) makes the pending draft current and returns `*models.PublishedVersion` (`ID`, `Version`, and one `PolicyRevisions` entry per published policy that pins the rule). `opts.DraftVersion` is required (the server answers `400` without it), so a nil `opts` or a non-positive `DraftVersion` is refused locally and nothing is sent; the server answers `409` with code `0603` when the pending draft is another one or there is none. `UpdateRuleInput.DraftVersion` optionally sends `draftVersion` on `Update`, naming the version the edit was built on (`409` `0603` when another one is pending). `Publish` sends `X-Idempotency` as `Create` does (the context key, or a random one with `MIDAZ_IDEMPOTENCY=true`); with a key the retry layer may resend it and the Tracer answers the resend with the first outcome instead of adding a revision, and a key reused with another request answers `409`/`0084`. Without a key it is sent once.
- `ListVersions(ctx, id)` - `GET /v1/rules/{rule_id}/versions` (Midaz 4.7.0 and later) returns every `models.RuleVersion`, oldest first (`Version`, `Expression`, `Action`, `Scopes`, `CreatedBy`, `CreatedAt`).
- `List(ctx, opts)` - `models.RulesFilters.Scheme` sends the `scheme` query parameter verbatim when not empty; the server normalizes it and refuses a value out of its format. The server reads `transaction_type` (`models.RulesFilters.TransactionType`) as the former name of `scheme`: when both are sent they must carry the same value.
- `ListPages(ctx, opts)`
- `ListAll(ctx, opts)`

`models.Scope.Scheme` (`*string`, Tracer 4.6.0) reads the scope's payment scheme and, when set, sends it in the create and update bodies; left nil, the scope encodes as before. `Scope` is shared by rules and limits.

`models.Rule.OrganizationID` and `models.Limit.OrganizationID` are read only: the server sets them for good when a policy of one organization takes the item (see `SetRules` and `SetLimits`), and no input carries them.

#### Limits

Tracer plane. Limit definitions, their lifecycle, and point-in-time usage.

- `Create(ctx, input)`
- `Get(ctx, id)`
- `Update(ctx, id, input)` - `input.AsDraft()` (`UpdateLimitInput.Draft`, Midaz 4.7.0 and later) sends `?draft=true`, so a change of amount, scopes, time window or custom period is written as the limit's draft version instead of applying at once; without it the request is unchanged. A Tracer older than 4.7.0 ignores the flag and applies the change at once (a nil `DraftVersion` in the answer means nothing was drafted). The answer is the current content, not the drafted one: the draft shows in `ListVersions`. A content edit while a draft is pending is refused with code `0602`.
- `Delete(ctx, id)`
- `Activate(ctx, id)`
- `Deactivate(ctx, id)`
- `Draft(ctx, id)`
- `Publish(ctx, id, opts)` - `POST /v1/limits/{limit_id}/publish` (Midaz 4.7.0 and later), same contract as `Rules.Publish`.
- `ListVersions(ctx, id)` - `GET /v1/limits/{limit_id}/versions` (Midaz 4.7.0 and later) returns every `models.LimitVersion`, oldest first; `MaxAmount` is exact decimal money.
- `GetUsage(ctx, id)`
- `GetAccountUsage(ctx, id, accountID)` - usage of one account, sent as `?accountId=`; required for a `RECEIVED_FUNDS` limit.
- `List(ctx, opts)` - `models.LimitsFilters.Scheme` sends the `scheme` query parameter verbatim when not empty. The server reads `transaction_type` (`models.LimitsFilters.TransactionType`) as the former name of `scheme`: when both are sent they must carry the same value.
- `ListPages(ctx, opts)`
- `ListAll(ctx, opts)`
- `ListSubjects(ctx, id, opts)`, `ListSubjectsPages`, `ListSubjectsAll` - the ACTIVE per-account lines of a `RECEIVED_FUNDS` limit (Midaz 4.8.0 and later), `models.LimitSubjectsListOpts{AccountID, ReviewDue, Limit, Cursor}`; `ListSubjects` returns `*models.ListResponse[models.LimitSubject]`, `ListSubjectsPages` an `iter.Seq2[*models.ListResponse[models.LimitSubject], error]` and `ListSubjectsAll` an `iter.Seq2[models.LimitSubject, error]`; a negative `Limit` is refused before the wire.
- `PutSubject(ctx, id, accountID, input)` - writes one line (own cap, exemption, registered destination, or the empty body) and ends the one it replaces; returns `*models.LimitSubject`.
- `DeleteSubject(ctx, id, accountID, destinationKey)` - ends the line without a destination, or with a non-empty `destinationKey` only that destination's line; 204 also when there is none.

Account lines: `models.LimitSubject` carries `Uncapped` always, `MaxAmount` only on an own-cap line and `DestinationKey` (a hash; the server never returns a branch or an account number). `models.LimitSubjectInput` sends only the fields set; its `Destination` is `models.LimitSubjectDestination{Institution, Branch, AccountNumber, AccountType}`. An empty limit or account id is refused before the wire; every other rule is the server's (`0615`, `0616`, `0617`). `PutSubject` and `DeleteSubject` send no `X-Idempotency` and go out once: the route does not read the key. A manual resend is last writer wins (it replaces a line another writer put in between, and a destination line sent without `effectiveFrom` restarts its 24 h wait), so after a timeout read the account's lines (`ListSubjects` with `AccountID`) before writing again.

`models.Limit.ResetTime` (`*string`, Tracer 4.6.0) reads the time of day the window resets (e.g. `09:00`); nil when the server does not send it. `CreateLimitInput.ResetTime` / `WithResetTime("HH:MM")` sets it on create (UTC); `UpdateLimitInput` never carries it. `Limit.OvernightWindowWithoutResetTime` (`bool`) is read only: true when a DAILY, WEEKLY or MONTHLY limit has an active window that contains midnight UTC and no `ResetTime`, so up to twice `MaxAmount` can pass in that window; the server refuses a new limit, and any edit that writes such a window, with `0611`.

Count limits (they need a Tracer that supports them; one that does not drops `countPer` and stores a value limit, so `Create` returns that DRAFT limit together with `errors.ErrCountLimitsUnsupported` (`errors.IsCountLimitsUnsupported`), and the limit must not be activated): `CreateLimitInput.WithCountPer(models.LimitCountPerScope|Account|Counterparty)` makes a DAILY, WEEKLY, MONTHLY, CUSTOM or INTERVAL limit count operations, with `MaxAmount` the whole-number maximum of operations; `models.LimitTypeInterval` with `WithIntervalMinutes(n)` (1 to 10080, fixed UTC buckets) needs `WithCountPer`. `COUNTERPARTY` counts only reservations that carry the counterparty account key the rail guard sends; a counterparty the ledger path declares does not count. Both fields are create-only and read back on `Limit.CountPer` and `Limit.IntervalMinutes`; the SDK checks only the `countPer` value, and the server judges the rest (`0618`, `0619`).

RECEIVED_FUNDS limits (Midaz 4.8.0 and later): `models.LimitTypeReceivedFunds` caps what an account may pay out of the funds it received inside an off-hours block. `CreateLimitInput.WithReceivedFunds(timeZone, cfg)` sets the IANA `TimeZone` and the `models.ReceivedFundsConfig` block; `MaxAmount` must stay zero (the caps live in the block) and `Scopes` are optional (0 to 100, only `transactionType`/`scheme` and `subType`). `ReceivedFundsConfig` carries `OffHoursStart` and `OffHoursEnd` (`HH:MM`, local to the time zone, the band must cross midnight: the end is before the start, e.g. 20:00 to 06:00), `IncludeCarnival` and `IncludeCorpusChristi` (both always sent, the server requires them), `ExtraHolidays` (local `YYYY-MM-DD` dates), `Caps` and `MandatoryFrom` (optional instant from which the limit is mandatory). `ExcludedScopes` lists the debits that are not payments (only `Scheme`, or its alias `TransactionType`, and `SubType`, at most 100); a debit that matches an entry is neither checked nor counted, credits always count, and a PATCH that sends the block without it clears it. `ReceivedFundsCaps` holds `NaturalPerson`, `SoleProprietor` and `LegalPerson` as exact decimals; `NoHolder` nil leaves an account without a holder outside the rule, while a zero `NoHolder` is a ceiling of zero. The SDK checks only that `MaxAmount` is zero, that a time zone and a block are present and the scope count; the server judges the block itself (`0612`, `0613`), and a second active `RECEIVED_FUNDS` limit gets `409` (`0614`) on `Activate`. `UpdateLimitInput.WithReceivedFunds(cfg)` replaces the whole block (also with `AsDraft()`) and never carries a time zone, which is immutable. `Limit.TimeZone`, `Limit.ReceivedFunds` and `LimitVersion.ReceivedFunds` (no time zone) read it back; other types leave them empty. `UsageSnapshot.ReceivedFunds` (`*models.ReceivedFundsUsage`: `BlockKey`, `OpeningBalance`, `Credited`, `Paid`, `PaidToRegistered`, `Used`) is sent by the server only when the request names an `accountId`, which `GetAccountUsage(ctx, id, accountID)` sends (the empty id is refused before the wire, the UUID format is the server's, `0082`); `GetUsage` sends none, so a `RECEIVED_FUNDS` limit answers `400` with code `0142`, and every other type ignores the parameter. Inside the block the amounts are filled; outside it `BlockKey` is empty and every amount is zero.

#### Validations

Tracer plane. Evaluate a transaction against the active rules/limits and read stored verdicts.

- `Evaluate(ctx, input)` - Midaz 4.7.0 and later: `models.ValidateTransactionInput.WithChecks(models.ValidationCheckRules, models.ValidationCheckLimits)` picks what is evaluated (empty evaluates both) and `WithLedgerID` names the ledger; both are omitted from the body when unset. A `504` (code `0422`, rule and limit work over 2 seconds) records nothing, and a resend with the same `requestId` is evaluated again. `models.ValidationResponse` adds `Conclusive` (nil when no rule was evaluated or a repeat is answered after 24 hours: nil does not mean conclusive), `InconclusiveRuleIDs`, `MissingFields`, `UnavailableFields`, `InstructionSource`, `LedgerID` and `Policies`. On a Tracer that supports policies of one organization, `WithOrganizationID` names the one organization whose policies, rules and limits apply besides the whole client's; without it only the latter apply. The organization is taken as sent: it is not checked against the credential or the ledger. A blank value is refused locally and the server refuses a malformed or nil UUID (`400`/`0094`). A transaction across two organizations needs one query for each, each with its own `requestId`; adding or changing the organization on a resend answers `409`/`0084`. An older Tracer ignores it. `ValidationResponse.OrganizationID` echoes the organization the verdict was judged for, and is nil when the request named none, on a Tracer that ignores the field and on a repeat answered from the stored record.
- `EvaluateProjection(ctx, input)` - same route with the full projection body (Midaz 4.7.0 and later): `models.ValidateProjectionInput` carries the `Transaction`, one `ValidationQueryOperation` per leg (at most 10000 and the whole body at most 100 KB, `413` beyond; the first source needs its account `ID`) and `UnavailableFields`. It is a separate shape from `ValidateTransactionInput` because the server refuses a body that mixes the draft and the projection (`400`, code `0047`). `WithOrganizationID` works as on `Evaluate`.
- `EvaluateRulesOnly(ctx, input)` - `POST /v1/validations/rules-only`: rules only, no limit checked or counted; gate it with `midaz.SupportsRulesOnly`. **Deprecated** since Midaz 4.7.0 (alias of `Evaluate` with `Checks` `[rules]`, answers `Deprecation: true`); kept working. A Tracer before 4.7 ignores `Checks` and evaluates rules and limits: keep `EvaluateRulesOnly` there.
- `Get(ctx, id)`
- `List(ctx, opts)` - `models.ValidationsFilters.Scheme` sends `scheme` verbatim and `models.ValidationsFilters.TransactionID` sends `transaction_id`, each only when not empty; `ValidationsListOpts.Validate` refuses a `TransactionID` that is not a UUID before the request. `SortBy` `processing_time_ms` is refused by Midaz 4.7.0 and later (`422`, code `0588`) when the dates reach an archived day. The server reads `transaction_type` (`models.ValidationsFilters.TransactionType`) as the former name of `scheme`: when both are sent they must carry the same value.
- `ListPages(ctx, opts)`
- `ListAll(ctx, opts)`
- `ListReservations(ctx, validationID)` - `GET /v1/validations/{validation_id}/reservations` (Tracer 4.6.0+). Returns `[]models.ValidationReservation`: `ReservationID`, `Status` (`RESERVED`, `CONFIRMED`, `RELEASED` or `EXPIRED`), `LimitID`, `TransactionID`, decimal `Amount`, `ScopeKey`, `PeriodKey`, `CreatedAt`, `ReservationExpiresAt`, and the optional `ConfirmedAt` and `ReleasedAt`. A validation with no holds returns an empty, non-nil slice. An unknown validation (`404`, code `0432`) and a Tracer that does not serve the route (`404`) both return `*errors.Error`.

`models.TransactionValidation` (from `Get`) and `models.ValidationSummary` (from `List`) read the Tracer 4.6.0 decision fields: `Outcome`, `InstructionSource`, `Policies` (`[]models.PolicyEvaluation`, each with `[]models.ControlEvaluation`), `Sources` (`[]models.ValidationSource`, decimal `Amount`), `Scheme`, `OrganizationID`, `LedgerID` and `TransactionID`. A Tracer before 4.6.0 leaves them at the zero value.

`models.LimitUsageDetail.ReceivedFunds` (`*models.ReceivedFundsUsageDetail`: `BlockKey` and `Accounts` with `AccountID`, `Used` and `Cap`) comes on the reserve and decide records read with `Get`, with only the accounts whose payment was checked; `Evaluate` never applies a `RECEIVED_FUNDS` limit.

#### Reservations

**Deprecated.** The Tracer stopped serving these routes in 4.2.0, so against a Tracer from 4.2.0 on every method returns the server's `404` as `*errors.Error`. The facade is kept unchanged for older Tracers and is planned for removal in the 7.0 major; read the holds of a validation with `Validations.ListReservations`.

Tracer plane. Two-phase capacity reservations, by reservation id or by transaction.

- `Reserve(ctx, input)`
- `Confirm(ctx, id)`
- `Release(ctx, id)`
- `ConfirmByTransaction(ctx, transactionID)`
- `ReleaseByTransaction(ctx, transactionID)`

#### AuditEvents

Tracer plane. Read-only audit trail with a server-side hash-chain verdict (the SDK performs no crypto).

- `List(ctx, opts)` - `models.AuditEventRecordFilters.Scheme` sends the `scheme` query parameter verbatim when not empty. The server reads `transaction_type` (`models.AuditEventRecordFilters.TransactionType`) as the former name of `scheme`: when both are sent they must carry the same value.
- `ListPages(ctx, opts)`
- `ListAll(ctx, opts)`
- `Get(ctx, id)`
- `Verify(ctx, id)`

#### Policies

Tracer plane. Midaz 4.7.0+. A policy is a named group of rules and limits. It is edited in a working set (the rules in evaluation order and the limits its next revision will hold) and evaluates nothing until `Publish` snapshots the working set into a revision that evaluation reads. Routes are under `/v1/policies` and none is paginated.

- `Create(ctx, input)` - `POST /v1/policies` with `models.CreatePolicyInput` (`Name`, 1 to 255 characters and unique among the policies not deleted; optional `Description` and `OrganizationID`). `OrganizationID` (`*string`) is the one organization the policy holds for, fixed for good; nil is the whole client. A blank value is refused locally, the nil UUID answers `400`/`0599`, and a Tracer without policies of one organization refuses the field (`400`/`0094`). Create the first policy of one organization only after every Tracer pod runs a release that supports it, because an older pod beside newer ones applies the published policy to every organization, and every ledger pod runs v4.5.0 or later, since an older ledger does not name the organization on a reserve. Returns `*models.Policy`: `ID`, `Name`, `Description`, `OrganizationID`, `PublishedRevision` (nil until the first publication), `CreatedAt` and `UpdatedAt`.
- `Get(ctx, id)` - `GET /v1/policies/{policy_id}`. Returns `*models.PolicyDetail`: the `Policy` fields plus `WorkingSet` (`PolicyID`, `RuleIDs` in evaluation order, `LimitIDs`, `WorkingRevision`: from 1, advanced by every edit; pass it to `SetRules`, `SetLimits` and `Publish`).
- `List(ctx)` - `GET /v1/policies`. Returns `[]models.Policy`, by name. An empty, `null` or `{}` 2xx body is a response-decode error.
- `Update(ctx, id, input)` - `PATCH /v1/policies/{policy_id}` with `models.UpdatePolicyInput` (`Name` and `Description`, both `*string`; an empty update is refused locally). It applies at once and publishes nothing.
- `Delete(ctx, id)` - `DELETE /v1/policies/{policy_id}`. A policy that bindings still attach to a ledger is refused with `409` and code `0600`.
- `SetRules(ctx, id, workingRevision, ruleIDs)` - `PUT /v1/policies/{policy_id}/rules?workingRevision=n`. `workingRevision` is the one you read (`Get` or the last edit; below 1 is refused locally); a working set that changed since answers `409`/`0603` with nothing written. Replaces the rules of the next revision, in evaluation order; a matching ALLOW ends that source's walk, so a DENY or REVIEW rule placed after it never applies to the source it allows. An empty non-nil list removes all rules; a nil list is sent as `null` and refused by the server (`400`/`0009`). A policy of one organization takes, at once and for good, a listed `DRAFT` item that no organization owns and no other live policy lists or pins; an item it cannot take answers `422`/`0647`, and so does an item of an organization in a policy of the whole client. Returns `*models.PolicyWorkingSet`.
- `SetLimits(ctx, id, workingRevision, limitIDs)` - `PUT /v1/policies/{policy_id}/limits?workingRevision=n`. Same for the limits, except that a `RECEIVED_FUNDS` limit is accepted and stays the whole client's, and a policy of one organization refuses a limit counted per `COUNTERPARTY`, or one of no organization that has a usage counter.
- `Publish(ctx, id, workingRevision)` - `POST /v1/policies/{policy_id}/publish?workingRevision=n`, no body; a working set that changed since answers `409`/`0603` and nothing is published. Pins each rule (at its position) and limit at its current version into the next revision and makes it the published one. Returns `*models.PolicyRevision` (`Revision`, `PublishedBy`, `PublishedAt`, `RevertedFrom`, `Rules` as `[]models.PinnedRule`, `Limits` as `[]models.PinnedLimit`). Refused with `422` and code `0593` when two bindings of the policy in a ledger cannot be ordered, and with `422` and code `0594` when published policies would hold different versions of one limit.
- `Revert(ctx, id, revision)` - `POST /v1/policies/{policy_id}/revert` with `{"revision": n}`. Publishes a new revision that copies the pins of revision `n`; the published revision only moves forward. It never reactivates an inactive rule or limit, and is refused with `422` and code `0594` as `Publish` is.
- `ListRevisions(ctx, id)` - `GET /v1/policies/{policy_id}/revisions`. Returns `[]models.PolicyRevisionSummary`, oldest first, without pins.
- `GetRevision(ctx, id, revision)` - `GET /v1/policies/{policy_id}/revisions/{revision}`.

**Idempotency.** `Create`, `Update`, `Publish` and `Revert` send `X-Idempotency` as the Rules writes do: the key from `sdkctx.WithIdempotencyKey`, else a new random key per call with `MIDAZ_IDEMPOTENCY=true` / `midaz.WithIdempotency(true)`, else none. With a key the retry layer may resend them and the Tracer (Midaz 4.7) answers the resend with the first outcome, so a retried publish or revert adds no second revision; a key reused with another body answers `409`/`0084`, and a `5xx` carrying `X-Idempotency-Fenced` is not retried. Without a key each is sent once. `Delete`, `SetRules` and `SetLimits` never send a key and are sent once: a resent delete answers `404`/`0604`, and a resent `SetRules` or `SetLimits` that already landed answers `409`/`0603` for a write that happened. After a timeout on a write sent once, read the policy (`Get`, `ListRevisions`) before repeating.

#### Bindings

Tracer plane. Midaz 4.7.0+. A binding attaches a policy to a ledger with one instruction per control (`RulesAction`, `LimitsAction`): `ENFORCE`, `ADVISORY`, `AUDIT`, `OFF` or `INHERIT`. The bindings of one policy in one ledger are ordered by `Position`, 1 first; for each control the first matching binding that does not `INHERIT` decides, and with none the ledger's fallback mode applies. A binding has no draft and no history. The selector is empty (every transaction of the ledger) or names one `Scheme` (`*string`), compared without case. A create must choose: `WithScheme` or `WithSelector(models.BindingSelector{})`; without a selector the SDK sends `null` and the server refuses it, and a blank scheme is sent as given and refused (`0599`) rather than widened to every transaction.

- `Create(ctx, input)` - Sends `POST /v1/bindings` and returns `*models.Binding`. `Position` 0 appends. A position another binding holds answers `409`/`0592`. A policy of one organization needs `WithOrganizationID` with its organization (`422`/`0647`); any other policy ignores it, and no answer returns it. It is taken as sent, not checked against the ledger. An empty one is not sent; one made only of spaces is refused locally. A Tracer without policies of one organization refuses the field (`400`/`0094`), whatever the policy.
- `Get(ctx, id)` - Sends `GET /v1/bindings/{id}`.
- `Update(ctx, id, input)` - Sends `PATCH /v1/bindings/{id}`: only the fields set on `models.UpdateBindingInput` are sent, a set `Selector` replaces the whole selector, and an empty update is refused locally. The ledger and the policy never change.
- `Delete(ctx, id)` - Sends `DELETE /v1/bindings/{id}`; the remaining positions keep their gaps.
- `List(ctx, opts)` - Sends `GET /v1/bindings` with `ledger_id`, `policy_id` or both, and returns `[]models.Binding`. The server requires one of them. Not paginated.
- `Reorder(ctx, input)` - Sends `PUT /v1/bindings/order`: every binding of the policy in the ledger, once each, take the positions 1..n in the order of `BindingIDs`, atomically. Returns the bindings in that order.
- `GetEffective(ctx, query)` - Sends `GET /v1/bindings/effective` and returns `*models.EffectiveBindings`: for each published policy the query selects, the `EffectiveControl` of its rules and of its limits (`Action`, `Source` `BINDING` or `FALLBACK`, and the deciding `BindingID` and `BindingPosition`). `LedgerID` is required; `Scheme` selects the scenario; `FallbackMode` (`ENFORCE` or `ADVISORY`) is the ledger's fallback, which the Tracer does not read from the ledger, and without it a control no binding decides reports `LEDGER_FALLBACK`. `OrganizationID` is sent as `organization_id` only when set (only spaces is refused locally) and leaves out the policies of other organizations; the server refuses a malformed or nil UUID. Each policy carries `OrganizationID`, nil for the whole client. Read only: nothing is evaluated.

`Create`, `Update` and `Reorder` send `X-Idempotency` when supplied through the context or generated by `MIDAZ_IDEMPOTENCY=true`, as the rule writes do. With a key the retry layer may resend them; the Tracer (Midaz 4.7) answers a resent create with the first binding, a key reused with another body answers `409`/`0084`, and a `5xx` carrying `X-Idempotency-Fenced` is not retried. A create without a key is sent once. `Delete` never sends a key and is sent once: a resent delete answers `404`/`0591`. After a timeout on a write sent once, read the bindings (`List`) before repeating. The ledger and policy ids, a non-empty update and the effective view's ledger are checked before the request; the instructions and every other value go to the server, whose refusals keep their status and code.

#### ApprovalSettings and ChangeRequests

Tracer plane, four eyes on configuration. Needs a Tracer that serves approval settings; an older one answers `404`. These two accessors only read: turning a switch off, approving, rejecting and the emergency deactivation are acts of a person and have no facade.

- `ApprovalSettings.Get(ctx)` - `GET /v1/approval-settings`. Returns `*models.ApprovalSettings`: `Rules`, `Limits`, `Policies`, `Bindings` and `ReviewHold`, all off by default.
- `ChangeRequests.List(ctx, opts)` - `GET /v1/change-requests`, newest first, by cursor. `models.ChangeRequestsListOpts` takes `Limit`, `Cursor`, `State` and `Resource`; a date or a sort direction is refused locally.
- `ChangeRequests.Get(ctx, id)` - `GET /v1/change-requests/{change_request_id}`. `ChangeRequest.Input.OrganizationID` is the organization the rule or limit of the write belonged to when it was sent; nil for the whole client and on any other write.

`ReviewHolds` says on which rails (PIX, STR) the Tracer holds an order in `REVIEW` for a person instead of refusing it. Needs a Tracer that serves review holds; an older one answers `404`.

- `ReviewHolds.Get(ctx)` - `GET /v1/review-holds`. Returns `*models.ReviewHoldRails`: `Pix` and `Str`, both off by default.
- `ReviewHolds.Update(ctx, input)` - `PATCH /v1/review-holds`: only the rails set on `models.UpdateReviewHoldsInput` are sent, and an empty change is refused locally. Sent once, without `X-Idempotency`; after a timeout read the setting (`Get`) before repeating. With `key_only` on it is answered `401`, as any write that needs the key touch.

**A write that opens a request.** With a switch on, a `ReviewHolds.Update` under the `ReviewHold` switch, or a `Rules`, `Limits`, `Policies` or `Bindings` write that changes a decision (an account line that sets a cap or an exemption included; one that registers or removes a destination applies at once) does not apply: it returns an error for which `errors.IsTracerChangeRequestOpened` is true (`409`/`0642`, category `conflict`, `Code` `change_request_opened`: `errors.Is(err, errors.ErrAlreadyExists)` is false), and `models.ChangeRequestFrom(err)` returns the request. Sending the same write again returns the same pending request. The request is as the server sent it, unredacted and naming people; `errors.GetErrorDetails(err).Details` never carries it. With `key_only` on in the organization policy, a write that needs the key touch (destination lines included) is answered `401`, not `0642`, because the SDK sends no assertion: the credential is not at fault, and a person has to make the write.

#### TracerDashboards

Tracer plane. Midaz 4.6.0+. Read only. Every method sends a `GET` with no body, with the window as query, under the Tracer base URL (which carries `/v1`).

- `GetMetrics(ctx, window)` - Sends `GET /v1/dashboard/metrics` and returns `*models.TracerDashboardMetrics`: `TransactionsProcessed`, the decision counts `Allowed`, `FraudsBlocked` and `ManualReviews`, the rates `ApprovalRate`, `FraudDetectionRate` and `ManualReviewRate`, the blocked amount per asset `AmountSavedByAsset` (`Asset`, decimal `Amount`), the optional `AmountSaved` and `Asset`, `AvgProcessingTimeMs`, the live counts `ActiveRules` and `ActiveLimits`, and `WindowStart`, `WindowEnd` and `UpdatedAt`.
- `GetVolume(ctx, window)` - Sends `GET /v1/dashboard/volume` and returns `*models.TracerDashboardVolume`: the `Points` of the series (`Date` as `yyyy-mm-dd` text, `Volume`, the number of validations of the day), and `WindowStart`, `WindowEnd` and `UpdatedAt`.
- `GetTopRules(ctx, window)` - Sends `GET /v1/dashboard/top-rules` and returns `*models.TracerDashboardTopRules`: up to ten `Rules`, ordered by how often they matched (`Name`, `Matches`, `Executions`, `DetectionRate`, `AvgProcessingMs`, the optional `ProductType`), and `WindowStart`, `WindowEnd` and `UpdatedAt`.
- `GetFraudTypes(ctx, window)` - Sends `GET /v1/dashboard/fraud-types` and returns `*models.TracerDashboardFraudTypes`: the flagged validations (decided `DENY` or `REVIEW`) per payment scheme in `Types` (`Type`, `Count`, `Percentage`, `Total`), the ten schemes that flag most plus, when there are more, one `OTHER` slice summing the rest; `TotalFlagged`; and `WindowStart`, `WindowEnd` and `UpdatedAt`.

**The window** is the same `models.DashboardWindow` the ledger `Dashboards` take, with the same rules: sent exactly as given, an empty field left out of the query, the zero value answered with the server default of the last 30 days, `Period` (`7d`, `30d` or `90d`) and the dates mutually exclusive.

**What is refused, and where.** The SDK refuses before sending an ambiguous window: a `Period` together with any date, or only one of the two dates (a validation error naming the operation; a blank `Period` is not empty and counts as set). Every other window value goes to the server, which refuses an unknown period with `400`/`0498` (a malformed date or a window longer than 90 days is refused the same way on the ledger; not captured on the Tracer). Server refusals keep their status and code (`errors.GetStatusCode`, `(*errors.Error).APICode`); a `401` is returned with its status; under Bearer auth the auth layer first refreshes the token and replays the request once, and a Tracer API key (`MIDAZ_TRACER_API_KEY`) is not refreshed. A `2xx` that lacks a top-level field the contract requires (an empty body, `null`, `{}`, an object missing any of them, or carrying a non-list one as `null`) is a response-decode error with a nil result; a list sent as `null` is accepted and delivered as a nil slice, and the optional `amountSaved`, `asset` and `productType` may be absent. Only the top level is checked, not the fields of the list items. A `503` is retried by the default read retry policy. Against a server without the routes the SDK passes the `404`/`0484` refusal on (inferred from the answer for a route that does not exist; not executed against an older server; the server version is not checked first).

**Reading the answers.**

- The server sends each answer with `Cache-Control: private, max-age=60`, so it may be up to 60 seconds old; `UpdatedAt` is the instant the server stamped on it.
- The rates (`ApprovalRate`, `FraudDetectionRate`, `ManualReviewRate`, `DetectionRate`) and `Percentage` are proportions between 0 and 1, delivered as the server sent them: `0.4` is 40%, and a `Percentage` of `1` is the whole of the flagged traffic.
- Blocked amounts are per asset and are never summed across assets. `AmountSaved` and `Asset` come only when exactly one asset carried blocked value, and are nil otherwise.
- The volume series carries only the days that had validations; the SDK does not add the missing days, so a window without validations answers no points. This differs from the ledger series, which carries every day.

#### ProtectionAudit

Ledger plane. Protection (envelope-encryption) audit trail. A `404` means the feature is disabled for the deployment (legacy mode), distinct from an empty result set.

- `ListAuditEvents(ctx, organizationID, opts)`
- `ListAuditEventsPages(ctx, organizationID, opts)`
- `ListAuditEventsAll(ctx, organizationID, opts)`

#### Encryption

Ledger plane. Envelope-encryption provisioning. A `404` means the feature is disabled for the deployment (use `errors.IsFeatureNotAvailable`), distinct from a `provisioned:false` 200.

- `Provision(ctx, organizationID, input)`
- `GetProvisioningStatus(ctx, organizationID)`

#### Instruments

Ledger plane. CRM instruments under a holder, plus the holder's accounts.

- `List(ctx, organizationID, holderID, opts)`
- `ListPages(ctx, organizationID, holderID, opts)`
- `ListAll(ctx, organizationID, holderID, opts)`
- `Create(ctx, organizationID, holderID, input)` - `input` is `models.CreateInstrumentInput`, which requires the ledger, the account the instrument belongs to, banking details and metadata. The endpoint rejects any other property.
- `Get(ctx, organizationID, holderID, id)` - Use `sdkctx.WithIncludeDeleted(ctx, true)` to include soft-deleted instruments.
- `Update(ctx, organizationID, holderID, id, input)` - `input` is `models.UpdateInstrumentInput`. The PATCH contract requires none of its properties (`bankingDetails`, `customFields`, `metadata`, `regulatoryFields`, `relatedParties`): a body with one of them changes that one and leaves the others as they are, and an empty body is refused. `WithNullFields` clears only `regulatoryFields` and `relatedParties`. Neither write payload has a `document` or `type` slot.
- `Delete(ctx, organizationID, holderID, id)` - Use `sdkctx.WithHardDelete(ctx, true)` for irreversible hard delete.
- `DeleteRelatedParty(ctx, organizationID, holderID, instrumentID, relatedPartyID)`
- `ListAccountsByHolder(ctx, organizationID, ledgerID, holderID, opts)`
- `ListAccountsByHolderPages(ctx, organizationID, ledgerID, holderID, opts)`
- `ListAccountsByHolderAll(ctx, organizationID, ledgerID, holderID, opts)`
- `GetCustomFieldValue(ctx, organizationID, holderID, instrumentID, key)` - reads one custom field value of an instrument by key; returns `*models.CustomFieldValue`. See [CustomFieldDefinitions](#customfielddefinitions).
- `ListCustomFieldValueChanges(ctx, organizationID, holderID, instrumentID, key, opts)` - one cursor page of the change history of that value, oldest first; returns `*models.ListResponse[models.CustomFieldValueChange]`.
- `ListCustomFieldValueChangesPages(ctx, organizationID, holderID, instrumentID, key, opts)` / `ListCustomFieldValueChangesAll(ctx, organizationID, holderID, instrumentID, key, opts)`

**List filters.** Besides `Document` and `IncludeDeleted`, `models.InstrumentFilters` carries six filters, each sent only when set and as written: `BankingDetailsAccount` (`banking_details_account`), `BankingDetailsBranch` (`banking_details_branch`), `BankingDetailsIBAN` (`banking_details_iban`), `RegulatoryFieldsParticipantDocument` (`regulatory_fields_participant_document`), `RelatedPartyDocument` (`related_party_document`) and `RelatedPartyRole` (`related_party_role`). The server matches each one exactly against the stored value: case-sensitive, with no CPF/CNPJ formatting stripped, so a branch filter of `0002` does not match a stored `2`. Midaz 4.7.0 and later match `BankingDetailsAccount` and `BankingDetailsBranch` with or without surrounding spaces; earlier servers, and `BankingDetailsIBAN` on every version, match the stored value exactly. The first five are free text and the SDK neither validates nor reformats them. `RelatedPartyRole` MUST be exactly one of `models.RelatedPartyRolePrimaryHolder` (`PRIMARY_HOLDER`), `models.RelatedPartyRoleLegalRepresentative` (`LEGAL_REPRESENTATIVE`) or `models.RelatedPartyRoleResponsibleParty` (`RESPONSIBLE_PARTY`): the server answers a lowercase, padded or unknown role with an empty list rather than an error and ignores a whitespace-only one (every instrument comes back), so `InstrumentsListOpts.Validate` refuses all of them before the request with a validation error (`errors.IsValidationError`). All set filters travel in the same request, next to `holder_id`, and `ListAll` / `ListPages` send them on every page. With none of the six set the request is the same as before they existed. `Type` is deprecated and is not a filter: the ledger does not apply it, so it adds no narrowing, and `InstrumentsListOpts.Validate` refuses a set value, a whitespace-only one included, before the request with a validation error; clear only `Type` and keep `Document` or the six filters above, or filter client-side on the returned `Type`.

**Pagination.** Both listings are page-based on the server, with no `next_cursor` and no total: set `InstrumentsListOpts.Page` (or `AccountsListOpts.Page` for the holder's accounts) to fetch a given page, and the `*Pages` / `*All` iterators advance it. `InstrumentsListOpts.Cursor` is still sent as before, but the server does not use it to paginate this route. The holder-accounts methods always send `ledger_id` and, from `AccountsListOpts`, only `Limit`, `Page` and `SortDirection`; they refuse every other field with a validation error before any request.

The three holder-accounts methods take a ledger even though only the holder is a path segment: the endpoint declares `ledger_id` as an optional query parameter that narrows the listing to one ledger, and the SDK fills it through that parameter. The SDK keeps the ledger **required** on its own side — omitting it would silently widen the listing to every account the holder owns across the whole organization, which is never what a ledger-scoped caller meant. Pass the ledger you are addressing.

#### Composition

Ledger plane. Opens a holder-owned account and, when instrument fields are present, its instrument in one call. A populated `InstrumentError` on a 2xx response means the account committed but the instrument write failed (no rollback) — that is a success, not an error. Create the instrument with `V2.Instruments.Create`; do not resend the composition, which opens a second account when it carries no key.

- `CreateHolderAccount(ctx, organizationID, ledgerID, holderID, input)` - Sends the key from `sdkctx.WithIdempotencyKey` as `X-Idempotency` and the TTL from `sdkctx.WithIdempotencyTTL` (seconds) as `X-TTL`; with no key in the context and automatic keys off (the default) it sends neither. The server honours both headers from Midaz 4.3.0; when it answers a repeated key with the original response, the SDK returns that account as a success.

#### FeePackages

Ledger plane, **ledger-scoped**, page-mode paginated (`Pages` advances `Page++` and stops on `!HasMore()`). The read model carries `MetadataSelector` (Midaz v4.2.0+; nil on older ledgers); `CreatePackageInput` does not set it, and the Midaz package update does not accept it. The listings send `limit`, `page`, the `PackagesFilters` (`segmentId`, `transactionRoute`, `enable`) and `SortDirection` as `sort_order` (by creation time; empty omits the key and keeps the server default, `desc`), on every page of `Pages` and `All`; an invalid direction is refused before any request. `StartDate` and `EndDate` are not sent.

- `List(ctx, organizationID, ledgerID, opts)`
- `Pages(ctx, organizationID, ledgerID, opts)`
- `All(ctx, organizationID, ledgerID, opts)`
- `Create(ctx, organizationID, ledgerID, input)`
- `Get(ctx, organizationID, ledgerID, id)`
- `Update(ctx, organizationID, ledgerID, id, input)` - `input` is `models.UpdatePackageInput`; only the fields it sets are sent. `WithoutDescription()` (field `ClearDescription`, Midaz 4.7.0+) sends `"description": null` and clears the stored description; it counts as a change, and `Validate` refuses it together with `WithDescription` (field `description`) before the request. `WithDescription("")` still sends `""`, which the server refuses on its own (`400` `0183`). The PATCH follows the package `X-Idempotency` rule unchanged.
- `Delete(ctx, organizationID, ledgerID, id)`

**Fee entries of an update.** `WithFees` sends one entry per fee key. Under a stored key an entry changes the fields it sets and keeps the others, and the zero `models.Fee{}` removes the fee. `WithoutFeeRouteFrom(feeKey)` and `WithoutFeeRouteTo(feeKey)` (fields `ClearFeeRouteFrom` and `ClearFeeRouteTo`, Midaz 4.9.0+) send `"routeFrom": null` and `"routeTo": null`, alone or inside the entry `WithFees` carries for that key. They clear the stored route and keep the fee, also when that entry is the zero `Fee`. `Validate` refuses a route both set and cleared (`fees[<key>].routeFrom`). The ledger refuses a clear alone under a key that names no stored fee with `400`: `0192`, or `0047` when the key differs from a stored one only in letter case or breaks the key format. A nil or empty route in `WithFees` keeps the stored one, so a fee read and sent back with a nil route still has it.

Send a clear only when every ledger pod runs 4.9.0 or later: an older one refuses the whole update with `400`/`0053` and changes nothing. Never use an empty string for it: a `Fee` that sets only an empty route removes the fee before 4.9.0 and is refused from 4.9.0.

From 4.9.0 the ledger refuses the whole update, with nothing written, for:

| Entry | Status and code |
| --- | --- |
| Sets nothing and clears no route, unless it is the zero `Fee` | `400` `0183` |
| `Calculations` without `ApplicationRule` that do not fit the stored rule: not exactly one under `flatFee` or `percentual` | `422` `0189` |
| The same, fewer than two under `maxBetweenTypes` | `422` `0201` |
| The same, not `percentage` under `percentual`, or not `flat` under `flatFee` | `400` `0190`, `0191` |
| The same, over a stored rule that is none of the three | `400` `0195` |
| First priority with a `ReferenceAmount` other than `originalAmount`; the one not sent is read from the stored fee | `400` `0188` |
| Negative `Priority` | `400` `0047` |
| Added fee with an unknown `ReferenceAmount`, `ApplicationRule` or calculation type | `400` `0194`, `0195`, `0196` (`422` `0205` instead of `0194` when `IsDeductibleFrom` is true; `0196` under `maxBetweenTypes`; `flatFee` and `percentual` answer `0191` and `0190`) |

**Deferrable fees.** `models.Fee.Deferrable` (`*bool`) marks a fee as deferrable: on a `/v2` direct transaction, the share the payer cannot fund opens a fee debt (see `FeeDebts`) instead of refusing the transaction. Nil omits the key, so a caller that never sets it sends the same body as before. On `Update` (fees sent with `WithFees`), nil keeps the stored value, and `true` and `false` turn deferral on and off. The server refuses a fee that is both deductible (`IsDeductibleFrom` true) and deferrable with `422`/`0530`, on create and on update (where it checks the sent fee against the stored one); the SDK does not check it locally and passes the refusal on. The read returns `deferrable` on every fee (`false` when not deferrable), so fees read and sent back on `Update` carry the stored value; nil on read means the server sent no key.

**Package rounding.** `models.FeePackage.Rounding`, `CreatePackageInput.Rounding` and `UpdatePackageInput.Rounding` (`*models.FeeRounding`, the same type as the account plan rounding, set with `WithRounding`) round every fee the package charges to one scale (`Scale`, 0 to 18) with one mode (`FeeRoundingModeFloor` or `FeeRoundingModeHalfUp`). Requires Midaz 4.6.0 or later. Nil omits the key, so a caller that never sets it sends the same body as before; a rounding of scale 0 is sent and is distinct from no rounding. `Validate` refuses, before any request, a scale outside 0 to 18 (`rounding.scale`) or another mode (`rounding.mode`), on create and on update. On `Update`, a rounding alone is a valid change; it replaces the stored rounding whole, and an update cannot remove a stored rounding. The read returns the key only on a package that has a rounding, so nil on read means none (or an earlier server). A server before 4.6.0 refuses a body carrying `rounding` (closed schema); the SDK passes the `400` on as any other package error, without a retry.

#### FeeEstimates

Ledger plane, **ledger-scoped**. Dry-run fee estimation; a 2xx with `feesApplied:null` (no rules matched) is a success, not an error.

- `EstimateFee(ctx, organizationID, ledgerID, input)`

`models.FeeEstimateResponse.Fees` (`*models.FeeEstimateFees`) carries the fees the estimate evaluated, `Items` only, in the shape of `models.TransactionFeeItem`. An estimate records nothing, so there is no `TransactionID`, `Recorded` or `Available`; every item has source `package` and outcome `charged` or `exempt`, and never `Collected`, `Deferred` or `FeeDebtIDs`. `Items` is empty when no fee was evaluated, for example when the package bounds exclude the amount. `Fees` is nil when the response carried no `fees` key, which the 4.6.0 contract always sends; the expected case is an earlier server.

Optional `FeeEstimateInput.ExternalPaysNoFees` (`externalPaysNoFees`, omitted when false) prices an external source as paying no fee on top, as on a `/v2` direct create; an older Midaz refuses the key with 400 `0053`.

Each source and destination leg of the fee-adjusted transaction (`models.FeeAdjustedFromTo`, under `FeesApplied.Transaction.Send`) decodes `AccountAlias`, `Amount`, `Share`, `Remaining`, `Rate`, `Description`, `Metadata`, `RouteID` and `ChartOfAccounts` (`chartOfAccounts`, `string`). The server always sends `chartOfAccounts`, empty when the leg has none, so an empty `ChartOfAccounts` is the served value. The server leg keys `balanceKey`, `isFrom` and `route` are left out on purpose.

#### BillingPackages

Ledger plane, **ledger-scoped**, page-mode paginated (`ListPages` advances `Page++` and stops on `!HasMore()`). The listings send `limit`, `page`, the `type` filter and `SortDirection` as `sort_order` (by creation time; empty omits the key and keeps the server default, `desc`), on every page of `ListPages` and `ListAll`; an invalid direction is refused before any request. `StartDate` and `EndDate` are not sent.

- `List(ctx, organizationID, ledgerID, opts)`
- `ListPages(ctx, organizationID, ledgerID, opts)`
- `ListAll(ctx, organizationID, ledgerID, opts)`
- `Create(ctx, organizationID, ledgerID, input)`
- `Get(ctx, organizationID, ledgerID, id)`
- `Update(ctx, organizationID, ledgerID, id, input)`
- `Delete(ctx, organizationID, ledgerID, id)`

**Editing a maintenance package.** Besides `WithLabel`, `WithDescription` and `WithEnable`, `models.UpdateBillingPackageInput` has `WithFeeAmount`, `WithMaintenanceCreditAccount`, `WithAccountTarget`, `WithDeferrable` and `WithAccounting`. These five need Midaz 4.9.0 or later: an earlier ledger refuses the body (`400`/`0053`) and changes nothing. Only the fields set are sent. The account target replaces the whole target, and accounting replaces the three routes. An account already charged or refused in a period keeps the amount of its first attempt in that period. To change a price, edit the package: a second maintenance package charges the same accounts again. A volume package refuses these fields (`400`/`0053`), and its terms do not change. An update is sent once, with or without an idempotency key: the ledger puts no key guard on this route, so an automatic resend could put an old price or receiving account back over a newer edit. After a timeout or a `5xx`, read the package before sending again.

**Deferrable maintenance packages.** `models.CreateBillingPackageInput.Deferrable` (`*bool`, set with `WithDeferrable`) marks a maintenance package as deferrable: when a billing charge finds an account without enough balance, the unpaid rest opens a fee debt instead of refusing the item. Nil omits the key, so a caller that never sets it sends the same body as before. The field belongs to maintenance packages only: the server refuses a volume package that carries the key, even with `false` (`400`/`0053`); the SDK does not check it locally and passes the refusal on. Midaz 4.9.0 or later can change it on update (see **Editing a maintenance package**). `models.BillingPackage.Deferrable` is returned on every maintenance package (`false` when not deferrable) by `Create`, `Get` and the listings, and is nil on a volume package.

**Timezone and accounting.** Both require Midaz 4.6.0 or later. The timezone is fixed at creation; accounting can be changed on update from Midaz 4.9.0. `models.CreateBillingPackageInput.Timezone` (`*string`, set with `WithTimezone`) is the IANA timezone the billing period is cut in; it drives volume packages, and a maintenance package stores it without using it. Nil omits the key and the server picks the zone: every volume package of a transaction route shares one, so it takes the route's zone, or `UTC` on the route's first package, and refuses a different one. `models.CreateBillingPackageInput.Accounting` (`*models.AccountPlanAccountingInput`, the account plan type, set with `WithAccounting`) carries the transaction route and the two operation routes of the maintenance charge transaction. It belongs to maintenance packages only: the server refuses a volume package that carries it (`400`/`0053`); the SDK does not check it locally and passes the refusal on. Nil omits either key, so a caller that never sets them sends the same body as before. On read, `models.BillingPackage.Timezone` (`string`) is returned on every package (`UTC` by default) and is empty only on a server before 4.6.0 (the field has no `omitempty`, so `json.Marshal` of a `BillingPackage` always emits `"timezone"`, empty in that case); `models.BillingPackage.Accounting` (`*models.AccountPlanAccounting`) is nil when the package has none.

#### BillingCalculations

Ledger plane, **ledger-scoped**. Period billing calculation; a 2xx with empty results (no packages matched) is a success, not an error. The ledger travels in the path only — the request body carries no `ledgerId` and the server rejects one that does.

- `CalculateBilling(ctx, organizationID, ledgerID, input)`

Each `models.BillingCalculationResult` carries `Timezone` (`string`), the IANA timezone of its billing package, where the period starts and ends at midnight. It is empty on a server before 4.6.0; the field has no `omitempty`, so `json.Marshal` of a result always emits `"timezone"`, empty in that case. The request body is unchanged.

#### AccountPlans

Ledger plane, **ledger-scoped**, /v2 only. Per-account fee plans: the plan and its versions, the assignment of a plan to an account, and the free-quota usage of an account. Midaz serves these routes from **4.4.0**; against an older server the SDK passes the `404` on (it does not check the server version first). `rounding` and the `received` fee direction require **4.6.0**.

- `Create(ctx, organizationID, ledgerID, input)` - `input` is `models.CreateAccountPlanInput`; returns `*models.AccountPlanView` (the plan with the version in effect).
- `List(ctx, organizationID, ledgerID, opts)` - `opts` is `models.AccountPlansListOpts` (`Limit`, `Page`, `Filters.Enable`); returns `*models.ListResponse[models.AccountPlan]`.
- `Pages(ctx, organizationID, ledgerID, opts)` / `All(ctx, organizationID, ledgerID, opts)`
- `Get(ctx, organizationID, ledgerID, id)` - returns `*models.AccountPlanView`; `Rounding` is nil when the version in effect does not round, which is distinct from a rounding of scale 0.
- `Update(ctx, organizationID, ledgerID, id, input)` - `input` is `models.UpdateAccountPlanInput`; only the fields it sets are sent. Setting fees or rounding creates a new version. With `ExpectedVersion` set (Midaz 4.7.0+) the update applies only while the plan is at that version, and the server answers 409 `0559` (`errors.IsAccountPlanVersionConflict`) otherwise; `0559` also comes back when another version of the plan was created concurrently, with or without `ExpectedVersion`, and nothing was written. The update is still sent once, without `X-Idempotency`, so after a timeout re-read the plan before trying again (a manual retry can get `0559` although the first attempt applied).
- `Delete(ctx, organizationID, ledgerID, id)` - the server refuses a plan still assigned to an account (`409`/`0546`).
- `ListVersions(ctx, organizationID, ledgerID, id, opts)` - `opts` is `models.AccountPlanVersionsListOpts`; returns `*models.ListResponse[models.AccountPlanVersion]`.
- `VersionPages(ctx, organizationID, ledgerID, id, opts)` / `AllVersions(ctx, organizationID, ledgerID, id, opts)`
- `ListAccounts(ctx, organizationID, ledgerID, id, opts)` - `opts` is `models.AccountPlanAccountsListOpts` (`SortDirection` is sent as `sort_order`, by assignment start); returns `*models.ListResponse[models.AccountPlanAssignment]`. The response carries no total.
- `AccountPages(ctx, organizationID, ledgerID, id, opts)` / `AllAccounts(ctx, organizationID, ledgerID, id, opts)`
- `Assign(ctx, organizationID, ledgerID, accountID, input)` - `input` is `models.AssignAccountPlanInput`; replaces the account's active plan and returns `*models.AccountPlanAssignment`.
- `GetAssignment(ctx, organizationID, ledgerID, accountID)` - returns `*models.AccountPlanAssignments`; `Active` is nil when the account has no plan.
- `Unassign(ctx, organizationID, ledgerID, accountID)` - `404`/`0554` when the account has no active plan.
- `GetUsage(ctx, organizationID, ledgerID, accountID, opts)` - `opts` is `models.AccountPlanUsageOpts{Period}` (`YYYY-MM`, empty for the current period); returns `*models.AccountPlanUsage`.

**`X-Idempotency` on `Create` only, no automatic retry.** `Create` sends `X-Idempotency` as the other creates do (the key from `sdkctx.WithIdempotencyKey` with `X-TTL` from `sdkctx.WithIdempotencyTTL`, else a new random key per call with `WithIdempotency(true)` or `MIDAZ_IDEMPOTENCY=true`, else none) and is still sent once: Midaz 4.6 serves the route without honoring the key (the same key and body answer `409`/`0543` instead of a replay), and on Midaz 4.7 a key reused with another body answers `409`/`0084`. `Update`, `Delete`, `Assign` and `Unassign` never send the key — not by default, not with the option and not with a context key — and are sent once too. A timeout or a `5xx` is not retried on any of the five; the auth layer, below the retry layer, may still resend a request once after a `401` re-authentication when the client authenticates with a Bearer token provider. A retried update that sets fees or rounding would create one more version. `Assign` is idempotent on the server, so a caller may repeat it after an unknown outcome.

**Pagination.** The three listings are page-mode, and their `total` is the number of items on the page, not across pages, so `Pagination.HasMore()` is not reliable on them. The iterators start at page 1 and stop on the first page shorter than the limit the server echoes. Only `limit`, `page`, `enable` (plans) and `sort_order` (plan accounts) are sent; the inherited date-range fields are not.

**Rollout note on `received`.** `models.AccountPlanTriggerDirectionReceived` charges the account that receives, deducted from what it receives. Create a `received` fee only when every server pod runs Midaz 4.6.0 or later: during a rolling upgrade an older pod charges the sender instead.

Server refusals keep their status and code (`errors.GetStatusCode`, `(*errors.Error).APICode`); the account plan codes (`0543` to `0560`) have no typed helper.

#### CustomFieldDefinitions

Ledger plane, **organization-scoped**, /v2 only. The CRM custom field catalog of an organization per entity (`models.CustomFieldEntityHolder`, `models.CustomFieldEntityInstrument`), a preview of a rule, and the revision history of a definition. The value of a field is read through `V2.Holders` and `V2.Instruments` (see above). The server routes are the ten custom field operations of the ledger client; the values themselves travel in the `customFields` member of the holder, instrument and composition inputs.

- `List(ctx, organizationID, opts)` - `opts` is `models.CustomFieldDefinitionsListOpts` (`Entity` is required and refused locally when missing or not holder or instrument; `Limit` 1 to 100; `Cursor`); returns `*models.ListResponse[models.CustomFieldDefinition]`.
- `Pages(ctx, organizationID, opts)` / `All(ctx, organizationID, opts)`
- `Create(ctx, organizationID, input)` - `input` is `models.CreateCustomFieldDefinitionInput` (`models.NewCreateCustomFieldDefinitionInput(entity, key, label, type)`); returns `*models.CustomFieldDefinition`. The owner is the caller's, set by the server.
- `Get(ctx, organizationID, id)`
- `Update(ctx, organizationID, id, input)` - `input` is `models.UpdateCustomFieldDefinitionInput`; `ExpectedVersion` is required and only the members the input sets change. Returns the definition at its new version.
- `Validate(ctx, organizationID, input)` - `input` is `models.ValidateCustomFieldRuleInput`; previews a rule against a sample and stores nothing. A sample that does not match answers `Matches: false`, not an error.
- `ListRevisions(ctx, organizationID, id, opts)` - `opts` is `models.CustomFieldDefinitionRevisionsListOpts`; revisions oldest first; returns `*models.ListResponse[models.CustomFieldDefinitionRevision]`.
- `RevisionPages(ctx, organizationID, id, opts)` / `AllRevisions(ctx, organizationID, id, opts)`

**Reading a value.** `V2.Holders.GetCustomFieldValue` and `V2.Instruments.GetCustomFieldValue` answer `State` `absent` (`models.CustomFieldValueStateAbsent`) when the record has no value for a declared key: that is a successful read, not an error. A key that is not declared answers 404 `0007` to a caller who may also read the catalog (`custom-field-definitions` `get`) and 403 `0043` to any other, and a caller with no read access to the field answers 403 `0043`, the same with and without a value. A number is a `json.Number` holding the server's text, which can be in scientific notation: compare decimal values, not text.

**Histories.** The three histories (definition revisions, holder value changes, instrument value changes) are cursor-paginated, oldest first, with no total: the iterators follow `next_cursor` and stop when it comes back empty or equal to the one sent. `Limit` is 1 to 100. A page whose items are `null` or empty is an empty page.

**`X-Idempotency` and no automatic retry.** The server reads no key on any of the three writes. `Create` follows the create rule (the key from `sdkctx.WithIdempotencyKey`, else a new random key per call with `WithIdempotency(true)` or `MIDAZ_IDEMPOTENCY=true`, else none) and is sent once, with or without a key. `Update` and `Validate` send no key, not even one from the context, and are sent once. The four value reads send none. See [Errors](../errors.md#custom-field-routes).

**No echo.** From Midaz v4.9.0-beta.17 on, no error, log or message of these methods carries a field value, a sample, a pattern, an option or a label; an older ledger returns the submitted map in `Details` (see `docs/errors.md`).

Server refusals keep their status and code (`errors.GetStatusCode`, `(*errors.Error).APICode`); the custom field codes (`0620` to `0638`) each have a constant and a predicate in `pkg/errors` (`IsCustomFieldKeyInvalid` to `IsCustomFieldsUnavailable`), listed in `docs/errors.md`.

#### FeeCharges

Ledger plane, **ledger-scoped**, /v2 only. Service fee charges of an account: charging service codes against the account's plan, and listing, reading and canceling the charges. The SDK follows the Midaz **4.6.0** contract of these routes; against a server without them it passes the `404` on (not executed against an older server; the server version is not checked first).

- `Charge(ctx, organizationID, ledgerID, accountID, input)` - `input` is `models.ChargeServiceFeesInput`; returns `*models.FeeCharge`. Each occurrence of a code in `ServiceCodes` is one unit; items come back `charged`, `quota` or `not_covered`, and the charge `APPROVED` or `DEFERRED`. On an account without a plan, `AccountPlanID` is empty (the server sends `null`).
- `List(ctx, organizationID, ledgerID, accountID, opts)` - `opts` is `models.FeeChargesListOpts` (`Limit`, `Page`, `Period` as `YYYY-MM`); returns `*models.ListResponse[models.FeeCharge]`, newest first. The response carries no total.
- `Pages(ctx, organizationID, ledgerID, accountID, opts)` / `All(ctx, organizationID, ledgerID, accountID, opts)`
- `Get(ctx, organizationID, ledgerID, accountID, id)` - returns `*models.FeeCharge`; `CanceledAt` is nil while the charge is active.
- `Cancel(ctx, organizationID, ledgerID, accountID, id)` - no body; returns the charge with `CanceledAt`. A second cancel answers `200` with the same `canceledAt`.

**`X-Idempotency` is required on `Charge`.** The key comes from `input.IdempotencyKey` (`WithIdempotencyKey`), then `sdkctx.WithIdempotencyKey` on the context, then a generated one when the client enables idempotency (`midaz.WithIdempotency(true)` or `MIDAZ_IDEMPOTENCY=true`). Generation does not apply when the context carries `sdkctx.WithoutAutoIdempotency`, so a charge without an input or context key is then refused locally. When none resolves, or the resolved one is blank, `Charge` returns a validation error naming `IdempotencyKey` and these three ways to supply it, and sends nothing. A generated key is new on every call: it protects a transport retry of that call, not a second call of the application, so set a key of your own to charge at most once. With a key the server answers a repeat with the recorded charge, so a transient failure is retried with the same key and body. A retry under a caller-supplied key that meets the first attempt still in flight gets `409`/`0084`, which is passed on; under a generated key the retry layer retries it. `X-TTL` is not sent.

**`Cancel` never sends `X-Idempotency`**, in any configuration, not even a context key: the server answers a second cancel from the charge's state. The retry layer never resends it (a timeout or a `5xx` is not retried), and the caller may repeat it. The auth layer, below the retry layer, may still resend a request once after a `401` re-authentication when the client authenticates with a Bearer token provider.

**Pagination.** Page-mode with no total, so `Pagination.HasMore()` does not apply. The iterators start at page 1, or at `opts.Page` when set, and stop on the first page shorter than the limit the server echoes; when the number of charges is an exact multiple of the limit, one extra request returns the empty page that ends the iteration. Only `limit`, `page` and `period` are sent.

#### BillingCharges

Ledger plane, **ledger-scoped**, /v2 only. Maintenance billing charges: charging the maintenance fee of a period one batch of accounts at a time, listing the recorded charges and canceling one. The SDK follows the Midaz **4.6.0** contract of these routes; against a server without them it passes the `404` on (not executed against an older server; the server version is not checked first).

- `Charge(ctx, organizationID, ledgerID, input)` - `input` is `models.ChargeBillingInput`; returns `*models.BillingChargeResult` (`Period`, `Items`, `HasMore`, `NextCursor`). Each item is `posted`, `replayed`, `refused` (with `Code`, for example `0018`) or `in_flight`; `TransactionID` is nil on an item without a fee transaction.
- `List(ctx, organizationID, ledgerID, opts)` - `opts` is `models.BillingChargesListOpts` (`Period` required, `BillingPackageID`, `Limit`, `Cursor`); returns `*models.ListResponse[models.BillingCharge]`. A missing or malformed period is refused locally.
- `Pages(ctx, organizationID, ledgerID, opts)` / `All(ctx, organizationID, ledgerID, opts)`
- `Cancel(ctx, organizationID, ledgerID, id)` - no body; returns `*models.BillingCharge` with status `canceled`, `CanceledAt` and, when the charge posted one, its fee transaction. A second cancel answers `200` with the same `canceledAt`.

**One batch per call.** `Charge` sends one request. While `HasMore` is true, resume with `input.WithCursor(result.NextCursor)`; the SDK never fetches the next batch by itself. Starting over without a cursor is safe: an account already charged answers `replayed` and posts nothing, and a refused account is tried again.

**No `X-Idempotency` and no automatic retry.** The server does not read the key on these routes and answers from its own state: each package, account and period is charged at most once, and a second cancel returns the same charge. `Charge` and `Cancel` never send the key — not by default, not with `WithIdempotency(true)` or `MIDAZ_IDEMPOTENCY=true`, and not with `sdkctx.WithIdempotencyKey` — and the retry layer never resends them: a timeout or a `5xx` is not retried. The caller may repeat either. The auth layer, below the retry layer, may still resend a request once after a `401` re-authentication when the client authenticates with a Bearer token provider.

**Pagination.** Cursor-based, in id order. The iterators follow `next_cursor` and stop when it comes back empty or equal to the one sent. Only `period`, `billingPackageId`, `limit` and `cursor` are sent.

#### FeeDebts

Ledger plane, **ledger-scoped**, /v2 only. Fee debts: the share of a deferrable fee a debtor balance could not fund, listed with the account's open total, read one by one, and collected on demand. The SDK follows the Midaz **4.6.0** contract of these routes; against a server without them it passes the `404` on (not executed against an older server; the server version is not checked first).

- `List(ctx, organizationID, ledgerID, opts)` - `opts` is `models.FeeDebtsListOpts` (`AccountAlias`, `BalanceKey` (only with `AccountAlias`), `Status`, `OriginType`, `Limit`, `Cursor`); returns `*models.FeeDebtList`: the page plus `OpenTotal`, what the debtor balance owes over all its open debts. The server sends `openTotal` only when the listing is narrowed to an account (`"0"` when nothing is owed); otherwise `OpenTotal` is nil. `Status` and `OriginType` are passed as given; the server refuses a value it does not know (`400`/`0082`).
- `Pages(ctx, organizationID, ledgerID, opts)` / `All(ctx, organizationID, ledgerID, opts)` - the pages are `*models.ListResponse[models.FeeDebt]`; `OpenTotal` is only on `List`.
- `Get(ctx, organizationID, ledgerID, id)` - returns `*models.FeeDebt`. The id is `<transactionId>:from:0:debit`, not a UUID, and travels in the path as the listing returns it. `Origin` is nil when the server sends none.
- `Collect(ctx, organizationID, ledgerID, input)` - `input` is `models.CollectFeeDebtsInput`; returns `*models.FeeDebtCollection`. `Collected` is `"0"` and `TransactionID` nil when nothing was settled.

**Optional key on `Collect`.** `X-Idempotency` is sent only when a key resolves: `input.IdempotencyKey`, then `sdkctx.WithIdempotencyKey`, then a generated one when the client enables idempotency; `X-TTL` rides along when the context sets it. With a key the server answers a repeat with the first collection, so a transient failure is retried with the same key; a retry under a caller-supplied key that meets the first attempt still in flight gets `409`/`0084`, which is passed on, and under a generated key the retry layer retries it. Without a key no header is sent (not even `X-TTL`), every call is a new collection, and the retry layer never resends it. The auth layer, below the retry layer, may still resend a request once after a `401` re-authentication when the client authenticates with a Bearer token provider.

**Pagination.** Cursor-based, oldest first. The iterators follow `next_cursor` and stop when it comes back empty or equal to the one sent. Only `account_alias`, `balance_key`, `status`, `origin_type`, `limit` and `cursor` are sent.

Server refusals of the three families keep their status and code (`errors.GetStatusCode`, `(*errors.Error).APICode`); their codes (`0549` to `0552`, `0585` to `0587`, `0084`) have no typed helper. A `2xx` that carries no resource (an empty body, `null` or `{}`) is a response-decode error with a nil result, never a zero model or an empty page.

## Transaction helpers package

Use `github.com/LerianStudio/midaz-sdk-golang/v6/pkg/transaction` for post-create settlement waits.

- `transaction.WaitForSettlement(ctx, r, orgID, ledgerID, accountID, settled, opts...)` - Polls an account's balances via `r.ListAccountBalances` (satisfied structurally by `client.Balances`) until the caller-supplied `settled func(models.Balance) bool` predicate matches, then returns that `Balance`. An accepted transaction (HTTP 201) is NOT settled — 201 records the create; this waits on the balance effect. The predicate must pin the asset on a multi-asset account. Options: `transaction.WithPollInterval` (default 500ms), `transaction.WithMaxInterval` (default 5s), `transaction.WithTimeout` (default 30s). Returns `transaction.ErrSettlementTimeout` on deadline, or the caller's `ctx.Err()` on cancellation.

## Models package

Use `github.com/LerianStudio/midaz-sdk-golang/v6/models`.

### List and pagination

The SDK uses typed list-opts per endpoint. Page-based and cursor-based endpoints have separate base structs, so wrong-shape opts do not compile — except holders, instruments and account types, whose opts embed the other shape's base and carry an extra `Page` or `Cursor` field (see below and [docs/pagination.md](../pagination.md#opts-whose-base-does-not-match-the-route)). SDK v2's `models.ListOptions` mega-struct, `NewListOptions`, all `With*` setters, and the `HasNextPage` / `NextPageOptions` / `CurrentPage` / `TotalPages` methods are deleted. See [docs/pagination.md](../pagination.md) for the full contract.

#### Base structs

- `models.PageListOpts{Limit, Page, SortDirection, StartDate, EndDate}` - Shared base for page-based endpoints (Organizations, Ledgers, Assets, Portfolios, Segments, Accounts). Embedded in per-entity opts. Balances are **cursor**-based, not page-based. `AccountTypesListOpts` also embeds it, but the server paginates account types by cursor; see below.
- `models.CursorListOpts{Limit, Cursor, SortDirection, StartDate, EndDate}` - Shared base for cursor-based endpoints (Transactions, Operations, OperationRoutes, TransactionRoutes, AssetRates). Embedded in per-entity opts. `HoldersListOpts` and `InstrumentsListOpts` also embed it, but the server paginates holders and instruments by page number; see below.

On the ledger plane `StartDate` and `EndDate` of both base structs accept a pure date (`YYYY-MM-DD`) or a date-time in RFC 3339 (with `Z` or an offset), `YYYY-MM-DDTHH:MM:SS` or `YYYY-MM-DD HH:MM:SS`, and the two bounds may use different formats. A value without a zone is read as UTC. `Validate()` refuses any other spelling, and refuses a start after the end, comparing instants with a pure-date end counted as the end of that day. A list sends each value as written. Midaz v4.5.0 and later honour an offset and fractional seconds as an exact instant; a ledger before v4.5.0 ignores the offset (reads the clock as written) and drops the fraction, so on those ledgers send UTC (`Z`) or zoneless whole-second values. The server reads a pure-date end as the whole day, inclusive, and also treats a date-time end at `00:00:00` or `23:59:59` as the whole day. The Tracer plane's cursor opts accept RFC 3339 only (`ValidateCursorListOptsRFC3339Dates`), and endpoints with no date slot refuse any date (`ValidateCursorListOptsNoDates`).

#### Per-entity opts

Each list endpoint exposes a typed opts struct embedding the appropriate base and attaching a typed `Filters` sub-struct. Only fields the endpoint actually honors are exposed (replaces v2's mega-struct with its 30+ no-op'ing setters).

- `models.AccountsListOpts` / `AccountsFilters{Type, Status, AssetCode, HolderID, PortfolioID, SegmentID, Alias, ParentAccountID, Name, EntityID, IncludeDeleted, Blocked}`
- `models.AccountTypesListOpts` / `AccountTypesFilters` (page base, plus `Cursor`) - the server paginates account types by cursor and ignores `page`; use `Cursor`. `Page` is still sent when set, with no effect.
- `models.AssetsListOpts` / `AssetsFilters`
- `models.AssetRatesListOpts` / `AssetRatesFilters` (cursor base)
- `models.BalancesListOpts` (cursor base, **no Filters**) - the balance lists
  honor no predicate: the account is a path segment on the account-scoped
  list, and there is no asset-code or status filter to narrow by.
- `models.BillingPackagesListOpts` / `BillingPackagesFilters` - `SortDirection`
  is sent as `sort_order`; the date-range fields are not.
- `models.HoldersListOpts` / `HoldersFilters` (cursor base, plus `Page`) - the server paginates holders by page number; use `Page`. `Cursor` is still sent when set, but the server does not use it to paginate this route. Filters:
  `Document`, `ExternalID`, `IncludeDeleted`. `Name` and `Status` are
  deprecated: the ledger does not apply them, so `Validate` refuses a set value
  before the request.
- `models.InstrumentsListOpts` / `InstrumentFilters` (cursor base, plus `Page`) - the
  server paginates instruments by page number; use `Page`. `Cursor` is still
  sent when set, but the server does not use it to paginate this route. The
  resource /v1 served as "aliases" before Midaz renamed it. V2 only. Filters:
  `Document`, `IncludeDeleted`, `BankingDetailsAccount`,
  `BankingDetailsBranch`, `BankingDetailsIBAN`,
  `RegulatoryFieldsParticipantDocument`, `RelatedPartyDocument`,
  `RelatedPartyRole` (validated against the three `RelatedPartyRole*`
  constants). `Type` is deprecated: the ledger does not apply it, so `Validate`
  refuses a set value before the request; see [Instruments](#instruments).
- `models.LedgersListOpts` / `LedgersFilters`
- `models.OperationsListOpts` / `OperationsFilters` (cursor base) - aliases of
  `AccountOperationsListOpts` / `AccountOperationsFilters`. One server endpoint,
  one type, so the two spellings cannot drift apart. Also carries `SortBy`
  (`models.OperationsSortByID`, `models.OperationsSortByCreatedAt`); see
  [Operations](#operations).
- `models.PackagesListOpts` / `PackagesFilters` - `SortDirection` is sent as
  `sort_order`; the date-range fields are not.
- `models.OperationRoutesListOpts` / `OperationRoutesFilters` (cursor base)
- `models.OrganizationsListOpts` / `OrganizationsFilters`
- `models.PortfoliosListOpts` / `PortfoliosFilters`
- `models.SegmentsListOpts` / `SegmentsFilters`
- `models.TransactionsListOpts` / `TransactionsFilters` (cursor base)
- `models.TransactionRoutesListOpts` / `TransactionRoutesFilters{Name, Status, OperationRouteID, Alias}` (cursor base) -
  `Alias` keeps only the route whose alias is exactly that value, case
  included, and is sent as `alias` only when filled. It is honored by the `/v2`
  list by ledger (`V2.TransactionRoutes.List`, `Pages`, `All`) and by
  organization (`V2.OrganizationTransactionRoutes.List`, `Pages`, `All`), Midaz
  v4.5.0+;
  an alias that names no route yields an empty page. `V1.TransactionRoutes.List`,
  `Pages` and `All` refuse a filled `Alias` with a validation error and send no
  request, because the `/v1` server ignores the parameter and returns every
  route.

Each per-entity opts struct exposes:

- `Validate() error` - Enforces SDK-side preconditions (delegates to `ValidatePageListOpts` or `ValidateCursorListOpts` then layers in filter-specific checks).
- `ToQueryParams() map[string]string` - On most opts structs. Renders the opts into the wire query map. Internal contract; customers should reach the wire path through `List* / List*All / List*Pages` instead of calling `ToQueryParams` directly. `BalancesListOpts`, `OperationsListOpts`, `AccountOperationsListOpts`, and `TransactionsListOpts` do not carry it: their facades map the fields straight onto the generated request params.

#### Pagination metadata

- `models.Pagination` - Embedded in every `*ListResponse[T]`. Fields: `Limit`, `Page`, `Offset`, `Total`, `PrevCursor`, `NextCursor`, and decoded-only `ItemCount`.
- `(*models.Pagination).HasMore() bool` - Canonical "more pages?" signal. Uses `NextCursor` for cursor endpoints, `Total + Limit + Page` arithmetic when total is reported, and a `Limit == ItemCount` heuristic otherwise. Nil-receiver-safe.
- `(*models.Pagination).HasPrev() bool` - True when a prior page exists. Nil-receiver-safe.
- `(*models.Pagination).TotalKnown() bool` - Reports whether the server populated `Total`. Replaces the v2 `TotalPages()` method, which silently returned `1` when total was unknown.

#### Constants

- `models.DefaultLimit` (`10`)
- `models.MaxLimit` (`100`) - `Limit > MaxLimit` causes entity-level `Validate` to return a typed validation error.
- `models.SortAscending`, `models.SortDescending` - Values for `SortDirection`.

### Common input builders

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
- `models.NewCreateAssetInputWithType(name, code, assetType)` - Preferred asset builder because Midaz requires `type`.
- `models.NewCreateAssetInput(name, code)` - Deprecated compatibility builder; callers must still set type with `WithType` before sending.
- `models.NewUpdateAssetInput()`
- `models.NewCreatePortfolioInput(entityID, name)` - `entityID` is optional by contract and may be empty; use `WithEntityID` when needed.
- `models.NewUpdatePortfolioInput()`
- `models.NewCreateSegmentInput(name)`
- `models.NewUpdateSegmentInput()`
- `models.NewCreateTransactionInput(assetCode, amount)` - Must include `send.source` and `send.distribute` before sending, through `WithSend(...)` — the legacy operation-adaptation path was removed in v4.2. Set `IdempotencyKey` or use `sdkctx.WithIdempotencyKey` for retry-safe unsafe requests.
- `models.NewCreateInflowInput(assetCode, value, distribute)` - Requires a non-empty `distribute.to` payload.
- `models.NewCreateOutflowInput(assetCode, value, source)` - Requires a non-empty `source.from` payload.
- `models.NewCreateAnnotationInput(description, send...)` - `send` is optional. Omit it for metadata-only annotation transactions, or pass it for backend deployments that still require a send payload.
- `models.NewCreateOperationRouteInput(title, description, operationType)`
- `models.NewUpdateOperationRouteInput()`
- `models.NewCreateTransactionRouteInput(title, description, operationRouteIDs)`
- `models.NewUpdateTransactionRouteInput()`
- `models.NewCreateMetadataIndexInput(metadataKey)` with `WithUnique` and `WithSparse`. Midaz 4.9.0 and later refuse `WithUnique(true)` on `transaction` and `operation` (`0639`).
- `models.NewCreateAssetRateInput(from, to, rate)` with `WithScale`, `WithSource`, `WithTTL`, `WithExternalID`, and `WithMetadata`.
- `models.AssetRatesListOpts` with embedded `CursorListOpts{Limit, Cursor, SortDirection, StartDate, EndDate}`, `Filters.To`, and `ToQueryParams`.
- `models.NewCreateHolderInput(holderType, name, document)` with `WithExternalID`, `WithAddresses`, `WithContact`, `WithNaturalPerson`, `WithLegalPerson`, and `WithMetadata`.
- `models.NewUpdateHolderInput()` with field setters and `WithNullFields` / `WithNullField` for explicit JSON null removals. Empty holder updates are rejected by the SDK.
- `models.MonetaryAmount{Value, Currency, ReferenceDate}` - a holder financial figure: `NaturalPerson.MonthlyGrossIncome`, `LegalPerson.AnnualGrossRevenue`, `LegalPerson.TotalAssets`. The holder inputs' `Validate()` applies Midaz's rules: all three members present; a non-negative value with at most 20 integer and 10 fraction digits; an ISO 4217 currency; a `YYYY-MM-DD` date. `WithNullField("legalPerson.totalAssets")` and the other two dotted paths remove one figure. The value is sent with the scale its decimal carries, trailing zeros included: as many fraction digits as the negative exponent says, none when the exponent is zero or positive, so a value built from `"1500.10"`, or read from Midaz as `"1500.10"`, is sent as `"1500.10"`. Visible change: a decimal that carries zeros by construction, such as an integer rounded to 2 places, is sent as `"1500.00"` where it was `"1500"`; the number is the same. `Value.String()` in memory still omits trailing zeros (`1500.1`), and leading zeros (`"0015.10"`) are not preserved. The value follows `decimal.MarshalJSONWithoutQuotes` as before.
- `LegalPerson.SoleProprietor` (`*bool`) marks a legal-person holder as a sole proprietor. Nil is absent from the wire (an update keeps the stored value); `false` and `true` overwrite it; `WithNullField("legalPerson.soleProprietor")` removes it.
- `models.NewCreatePackageInput(feeGroupLabel, minAmount, maxAmount, fees)` with `WithDescription`, `WithSegmentID`, `WithTransactionRoute`, `WithWaivedAccounts`, and `WithEnable`. Each `models.Fee` is filled as a literal (no builder); its optional `Deferrable` is sent only when set. Feeds `FeePackages.Create`.
- `models.NewFeeEstimateInput(packageID, send)` with `WithChartOfAccountsGroupName`, `WithDescription`, `WithCode`, `WithPending`, and `WithMetadata`. Feeds `FeeEstimates.EstimateFee`.
- `models.NewCreateVolumeBillingPackageInput(label, assetCode, debitAlias, creditAlias)` and `models.NewCreateMaintenanceBillingPackageInput(label, assetCode, feeAmount, maintenanceCreditAccount)` with `WithDescription`, `WithEnable`, `WithEventFilter`, `WithPricingModel`, `WithPricingTiers`, `WithFreeQuota`, `WithDiscountTiers`, `WithCountMode`, `WithAccountTarget`, and `WithDeferrable` (maintenance packages only; the server refuses the key on a volume package, even with `false`). Feed `BillingPackages.Create`.
- `models.NewBillingCalculateInput(period)` with `WithType` (empty calculates all billing types). Feeds `BillingCalculations.CalculateBilling`.
- `models.NewCreateAccountPlanInput(label, enable, fees)` with `WithDescription`, `WithTimezone` and `WithRounding(models.FeeRounding{Scale, Mode})`. `fees` maps a fee key (`^[a-z][a-zA-Z0-9]*$`) to `models.AccountPlanFeeInput` (label, `AccountPlanTriggerInput`, `FeeCalculationModel`, credit account, and optional free quota, deferrable and accounting routes). `enable` is always sent, `false` included; unset optional fields are omitted. Feeds `AccountPlans.Create`.
- `models.NewUpdateAccountPlanInput()` with `WithLabel`, `WithDescription`, `WithEnable`, `WithTimezone`, `WithRounding` (always the whole object; a stored rounding cannot be removed), `WithEffectiveFrom`, `WithFeePatch(key, models.AccountPlanFeePatch)` (only the fields the patch sets; a new key adds a fee and must carry every required field) and `WithoutFee(key)` (sent as `null`). The last fee call on a key wins. `WithExpectedVersion(version)` (Midaz 4.7.0+) sets `ExpectedVersion`, sent as the number `expectedVersion`; a value lower than 1 is refused locally, and it is not a change on its own. An empty update (including one that only sets `ExpectedVersion`), and a fee patch that sets nothing, are refused locally. Feeds `AccountPlans.Update`.
- `models.NewAssignAccountPlanInput(accountPlanID)` - the plan id must be a UUID. Feeds `AccountPlans.Assign`.
- `models.NewChargeServiceFeesInput(serviceCodes...)` with `WithDescription`, `WithMetadata` and `WithIdempotencyKey` (sent as `X-Idempotency`, never in the body). From 1 to 100 service codes and a description of at most 256 characters; unset optional fields are omitted. Feeds `FeeCharges.Charge`.
- `models.NewChargeBillingInput(period)` with `WithBillingPackageID`, `WithLimit` (1 to 500; zero is omitted) and `WithCursor`. The period is required as `YYYY-MM`; a future period and the package id format are left to the server. Carries no idempotency key. Feeds `BillingCharges.Charge`.
- `models.NewCollectFeeDebtsInput(accountAlias)` with `WithBalanceKey`, `WithMaxAmount` and `WithIdempotencyKey` (sent as `X-Idempotency`, never in the body). The alias is required and, like the balance key, at most 100 characters; the `maxAmount` format is left to the server. Feeds `FeeDebts.Collect`.
- `models.NewCreateAccountBlockExceptionsInput()` with `WithException(accountAlias, amount)` and `WithExceptionTTL(accountAlias, amount, ttlSeconds)`, one exception per call. From 1 to 100 exceptions; the alias is required and at most 100 characters (an empty or longer alias is refused locally; whether it exists is left to the server), the amount is a positive decimal string sent as given, and the TTL is 1 to 86400 seconds (zero is omitted and the server default of 300 applies). Feeds `V2.Accounts.CreateBlockExceptions`, which sends `X-Idempotency` by the create rule and is sent once (see [Accounts](#accounts)).
- `models.NewCreateHolderAccountInput(assetCode, accountType)` with account setters (`WithName`, `WithParentAccountID`, `WithEntityID`, `WithPortfolioID`, `WithSegmentID`, `WithStatus`, `WithAlias`, `WithMetadata`) and instrument setters (`WithBankingDetails`, `WithRegulatoryFields`, `WithRelatedParties`). An instrument is written if and only if any instrument setter is used. Feeds `Composition.CreateHolderAccount`.

None of the fee/billing inputs carries a ledger: the ledger is a path segment on every fee/billing route and the server rejects a body that also names one.

### Response fields worth knowing

- `models.Account.HolderID` (`*string`) and `models.Account.HolderCheckSkipped` (`bool`) - decode-only, populated **only** by `/v2` endpoints. `/v1` withholds both keys by server contract, so on a `/v1` response `HolderID` is always nil and `HolderCheckSkipped` always false — neither says anything about the account. Account create and update carry no counterpart.
- `models.Account.ClosedAt` (`*time.Time`) - decode-only, on both `/v1` and `/v2`: the instant the account was closed, nil while it is open. A movement touching a closed account is refused by the ledger with 0519, so a caller can check this field first.
- `models.TransactionV2Leg.Description` (`string`) - optional per-leg note, distinct from the transaction-level description, refused above 256 characters before the request leaves.
- `models.TransactionV2Leg.Metadata` (`map[string]any`) and `models.TransactionV2Leg.OperationRouteAlias` (`string`) - optional per-leg metadata and operation route alias; see "Optional contract fields on a V2 create" under Transactions.
- `models.CreateTransactionV2Input.Scheme`, `SubType`, `RouteAlias`, `OperationRouteAlias` and `AccountBlockExceptionID` (`string`) - optional create fields, sent as typed; see the same section.
- `models.TransactionV2.Scheme`, `SubType` and `CreatedBy` (`string`) - decode-only: the classification as the server normalized it and the creator, empty when absent or null.
- `models.Balance.OverdraftUsed` and `Position`, and the same pair on `models.BalanceHistory` - decode-only, on both `/v1` and `/v2`: the overdraft in use, zero when absent, and the computed position, nil when absent. On a point-in-time read the server leaves the overdraft in use at zero; see "Overdraft in use and position" under Balances.
- `models.TransactionV2.Order` (`int`) and `GroupID` (`string`) - decode-only: the logical order in a batch or a cross-ledger group and the group id, zero and empty when absent; see Transactions.
- `models.FeeAdjustedFromTo.ChartOfAccounts` (`string`) - decode-only: the chart of accounts of an estimate leg, always sent and possibly empty; see FeeEstimates.

**Compatibility of the read fields.** These fields change nothing sent to the server. Two effects remain for a consumer:

- A balance, transaction or estimate read and serialized back now emits the new keys: `overdraftUsed` and `chartOfAccounts` always, `position`, `order` and `groupId` only when the response carried them.
- A struct literal without field names (`models.Balance{"id", ...}`) of `models.Balance`, `models.BalanceHistory`, `models.TransactionV2` or `models.FeeAdjustedFromTo` no longer compiles. This is the standard exception of Go compatibility, and `go vet` already reports such literals of another package's types.

## Correlation contract package

Use `github.com/LerianStudio/midaz-sdk-golang/v6/models/correlation` — the versioned, closed contract for the ledger metadata a transactional plugin (Bank Transfer, Pix) attaches to the transactions it creates.

- `correlation.Correlation` - identifiers and classification only: `Plugin`, `Rail`, `Flow`, `AggregateID` (required), plus optional `EndToEndID`, `ProviderMessageID`, `ProviderMessageCode`, `OriginalAggregateID`, `Direction`, `CrossCoreKey` (the cross-core reconciliation key of a transaction on the inter-core clearing account, emitted as `crossCoreKey`), `FeeContext` (a label the client chose, emitted as `feeContext`, that a fee package's `metadataSelector` selects on; shape `^[a-z][a-z0-9_]{0,49}$`, checked by `correlation.ValidateFeeContext`). Never amounts, names, or documents.
- Typed enums: `RailTED` / `RailPix` / `RailInternal` (book transfer inside the same institution, no external rail); `FlowCashOut`, `FlowCashIn`, `FlowP2P`, `FlowRefund`, `FlowMED`, `FlowAutomaticDebit`; `DirectionIn` / `DirectionOut`.
- `(Correlation).Validate()` - required fields present, enums known, `FlowRefund` requires `OriginalAggregateID`, and a non-empty `FeeContext` matches `correlation.ValidateFeeContext`.
- `(Correlation).ToMetadata()` - the ledger payload: `contractVersion` (`correlation.ContractVersion`, currently `"2"`) plus every non-blank field, trimmed, under camelCase keys. Assign it to `CreateTransactionInput.Metadata`.
- `correlation.FromMetadata(metadata)` - reads a payload back into a `Correlation`; `correlation.Keys()` - the whitelist, derived from the emitter so no consumer keeps a second copy.
- Extending the whitelist is a versioned change to this package, never a free-form map: that closure is what keeps counterparty PII out of the ledger.
- `models/correlation/correlationtest.AssertCanonical(tb, input)` - the shared conformance gate for plugin producer tests: metadata declares the current contract version and rebuilds into a valid `Correlation`, every metadata key (transaction and legs) is inside `correlation.Keys()`, and no level sets both `route` and `routeId`.

## Errors package

Use `github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors`.

- Core type: `*errors.Error`.
- `TokenRefreshCause(err error) (error, bool)` retrieves the final Bearer refresh failure from a Ledger V1/V2 or Tracer facade error, directly or through `%w`. It applies to a refresh refused for good, where the facade keeps the `401`; a transient failure (`429`, `503`, no answer) returns the token error itself and the accessor returns `nil, false`. Read the operation status with `ActualHTTPStatus(err)`. On the returned cause, `errors.As(cause, &tokenErr)` with `var tokenErr *auth.AccessManagerTokenRequestError` retrieves the token endpoint status. Zero indicates the token request failed local validation before any HTTP request was sent (a failure with no HTTP response surfaces as the token error, not as a cause), and 200 can indicate an invalid token document. A local credential-source error can be matched with `errors.Is`. In the absence of a refresh failure the accessor returns `nil, false`. [Payments migration example](../../README.md#errors)
- Sentinel errors: `ErrValidation`, `ErrAuthentication`, `ErrPermission`, `ErrAuth`, `ErrNotFound`, `ErrAlreadyExists`, `ErrIdempotency`, `ErrRateLimit`, `ErrTimeout`, `ErrCancellation`, `ErrInternal`, `ErrUnprocessable`, `ErrConfiguration`, `ErrInsufficientBalance`, `ErrAccountEligibility`, `ErrAssetMismatch`.
- Checkers: `IsValidationError`, `IsNotFoundError`, `IsAuthenticationError`, `IsAuthorizationError`, `IsAuthError`, `IsConfigurationError`, `IsBootstrapError`, `IsConflictError`, `IsRateLimitError`, `IsTimeoutError`, `IsNetworkError`, `IsCancellationError`, `IsInternalError`, `IsInsufficientBalanceError`, `IsAccountEligibilityError`, `IsAssetMismatchError`, `IsIdempotencyError`, `IsUnprocessableError`. (v3 — `IsPermissionError` and `IsAlreadyExistsError` were retired; use `IsAuthorizationError` and `IsConflictError` respectively.)
- Accessors: `GetErrorCategory`, `GetStatusCode`, `GetErrorCode`, `GetErrorDetails`, `GetTransactionErrorContext`, `(*Error).GetUpstreamBody`, `(*Error).IsUpstreamBodyTruncated`, `(*Error).GetUpstreamBodyOriginalBytes`.
- Code helper: `APICodeSuffix` returns the four-digit suffix of a raw API code (`"CRM-0006"` gives `"0006"`, `"0084"` gives `"0084"`); `""` when the part after the last `-` is not exactly four digits; spaces are not trimmed.
- v4 plane predicates (added with the plane-native accessors): `IsSkipNotPermitted`, `IsTransactionReservationDenied` (`0177`, `0531`, `0532`, `0535`: the Tracer refused the reservation), `IsHolderRequired`, `IsHolderNotFound`, `IsFeeError`, and `IsFeatureNotAvailable` (a `404` from `Encryption` / `ProtectionAudit` meaning the feature is disabled for the deployment, distinct from a generic not-found).
- Ledger code predicates (Midaz 4.2 to 4.7, one predicate per code, exact match on the outermost SDK error): `IsBalanceStateUnavailable` (`APICodeBalanceStateUnavailable`, `0542`, 503), `IsDependencyUnavailable` (`APICodeDependencyUnavailable`, `0567`, 503), `IsTransactionOutcomeUncertain` (`APICodeTransactionOutcomeUncertain`, `0570`, 503: may have been applied; a resend with the same idempotency key and body within the key's `X-TTL` retention, 300 s by default and at most 604800 s, returns the recorded result, or `0084` while the original is still in flight), `IsTransactionBatchInputLegsLimitExceeded` (`APICodeTransactionBatchInputLegsLimitExceeded`, `0515`, 400), `IsAccountAdministrativeOperationInProgress` (`APICodeAccountAdministrativeOperationInProgress`, `0526`, 409), `IsFeeDebtRecordPending` (`APICodeFeeDebtRecordPending`, `0529`, 409), `IsAccountPlanFeeMatchAmbiguous` (`APICodeAccountPlanFeeMatchAmbiguous`, `0548`, 422), `IsOverdraftLimitBelowUsage` (`APICodeOverdraftLimitBelowUsage`, `0173`, 422) and, from Midaz 4.7.0, `IsAccountPlanVersionConflict` (`APICodeAccountPlanVersionConflict`, `0559`, 409: a stale `expectedVersion`, or another version of the plan created concurrently; nothing was written). Classification comes from the HTTP status, and retry follows the existing rules (`X-Idempotency`, or a keyless create the ledger dedupes by body), unchanged. The SDK returns only the last attempt's answer, so on a write it retried a final `0542` or `0567` can hide an earlier `0570`: treat it as possibly applied.
- Ledger refusal predicates (exact match on the code of the first SDK error found in the error chain, status not considered): `IsAccountBlocked` (`APICodeAccountBlocked`, `0502`, 422; does not say which leg), `IsAccountTransactionRestricted` (`APICodeAccountStatusTransactionRestriction`, `0024`, 422: the balance send or receive permission, not an account block), `IsAccountClosed` (`APICodeAccountClosed`, `0519`, 422) and `IsAccountingRouteRefusal`, a closed list of 15 codes: `APICodeOperationRouteNotFound` (`0101`, 404), `APICodeNoOperationRoutesFound` (`0102`, 404), `APICodeInvalidOperationRouteType` (`0103`, 400), `APICodeMissingOperationRoutes` (`0104`, 400), `APICodeTransactionRouteNotFound` (`0105`, 404), `APICodeNoTransactionRoutesFound` (`0106`, 404), `APICodeTransactionRouteNotInformed` (`0114`, 422), `APICodeInvalidTransactionRouteID` (`0115`, 400), `APICodeAccountingRouteCountMismatch` (`0116`, 422), `APICodeAccountingRouteNotFound` (`0117`, 422), `APICodeDirectionRouteMismatch` (`0152`, 422), `APICodeInvalidRouteAction` (`0155`, 400), `APICodeNoRoutesForAction` (`0157`, 422), `APICodeTooManyOperationRoutes` (`0158`, 400) and `APICodeOverdraftRouteNotConfigured` (`0492`, 422). Other route codes (`0150`, `0255`) do not match; `0101` and `0105` are also answered by a read, update or delete of a route that does not exist (`0105` also by a fee configuration that names one), where `IsNotFoundError` stays true. Classification comes from the HTTP status, unchanged, and none is retryable.
- Transaction transition predicates (exact match on the code of the first SDK error found in the error chain, status not considered): `IsPendingTransactionLocked` (`APICodePendingTransactionLocked`, `0486`, 409: the pending transaction is locked by a transition, either the same transition still in progress or the opposite transition, which won, or still runs and may fail; the predicate reports both alike, and `(*errors.Error).IdempotencyHeld` hints at which one (`true` for the same transition, Midaz 4.7.0 and later; under concurrent calls also possible after the opposite one won; `false` does not prove the final status); once the opposite transition wins, the lock lasts 300 s, then the call answers `0099`; `IsStatusPreconditionError` does not match it; do not resend, read the transaction) and `IsTransactionAlreadyTransitioned` (`APICodeTransactionAlreadyTransitioned`, `0511`, 409: the opposite transition was already applied; the current ledger does not emit it, no production emitter since Midaz v4.1.0). Classification comes from the HTTP status, unchanged, and neither is retryable, although the server's `0486` message says to retry shortly.
- Tracer policy and validation predicates (Midaz 4.7.0 and later, exact match on the code of the first SDK error found in the error chain, status not considered, constants `APICode...` of the same name): `IsValidationSortArchivedDays` (`0588`), `IsPolicyNameAlreadyExists` (`0589`), `IsPolicyRevisionNotFound` (`0590`), `IsBindingNotFound` (`0591`), `IsBindingPositionTaken` (`0592`), `IsBindingsAmbiguous` (`0593`), `IsPolicyLimitVersionConflict` (`0594`), `IsRuleReferencedByPolicy` (`0595`), `IsLimitReferencedByPolicy` (`0596`), `IsInvalidPolicyOrder` (`0598`), `IsInvalidPolicy` (`0599`), `IsPolicyHasBindings` (`0600`), `IsPolicyWriteConflict` (`0601`), `IsDraftVersionPending` (`0602`), `IsDraftVersionMismatch` (`0603`), `IsPolicyNotFound` (`0604`), `IsWriteOutcomeUnknown` (`0605`, 409, also answered by keyed ledger creates: an earlier request under the same idempotency key may have been applied; check the resource, never resend under a new key), `IsExpressionLiteral` (`0606`, 400, rule writes: the expression compares with a literal the Tracer never hands a rule, or reads a timestamp without a zone; nothing was written), `IsLimitResetTimeRequired` (`0611`, 400, limit writes: the active window crosses midnight UTC and no reset time was given; nothing was written), `IsLimitTimeZoneInvalid` (`0612`, 400), `IsReceivedFundsConfigInvalid` (`0613`, 400), `IsReceivedFundsLimitAlreadyActive` (`0614`, 409, a second ACTIVE `RECEIVED_FUNDS` limit), `IsLimitSubjectNotAllowed` (`0615`, 400), `IsLimitSubjectInvalid` (`0616`, 400), `IsLimitSubjectEffectiveTooSoon` (`0617`, 400), `IsLimitCountPerInvalid` (`0618`, 400), `IsLimitIntervalInvalid` (`0619`, 400), `IsPolicyOrganizationConflict` (`0647`, 422: a policy cannot take a rule or limit because of its organization, or a binding does not name the policy's organization; nothing was written). The configuration approval codes are `APICodeApprovalCheckUnavailable` (`0640`, 503), `APICodeActionNumberPrecision` (`0641`, 422), `APICodeChangeRequestOpened` (`0642`, 409, predicate `IsTracerChangeRequestOpened`), `APICodeChangeDecisionRefused` (`0643`, 403), `APICodeChangeRequestTargetChanged` (`0644`, 409) and `APICodeChangeRequestNotPending` (`0645`, 409). HTTP statuses: 400 (`0598`, `0599`, `0606`, `0611` to `0613`, `0615` to `0619`), 404 (`0590`, `0591`, `0604`), 409 (`0589`, `0592`, `0595`, `0596`, `0600` to `0603`, `0605`, `0614`) and 422 (`0588`, `0593`, `0594`, `0647`). Classification comes from the HTTP status, unchanged, except the `Code` of `0642` (`change_request_opened`), and only `0640` (503, nothing changed) is retryable: `0601` means nothing was written and the same call can be sent again, but the SDK does not resend it.
- Partner refusal (lib-auth `auth/middleware/actor.go` codes): `IsPartnerRefusal` and `GetPartnerRefusalReason` (type `PartnerRefusalReason`: `PartnerRefusalOtherTenant`, `PartnerRefusalSuspended`, `PartnerRefusalNoLongerValid`, `PartnerRefusalNotAllowed`) over `APICodePartnerOtherTenant` (`AUT-1016`), `APICodePartnerSuspended` (`AUT-1017`), `APICodePartnerNoLongerValid` (`AUT-1018`) and `APICodePartnerNotAllowed` (`AUT-1019`): the server refused the relayed partner. Whole-code, case-sensitive match after trimming spaces, on every SDK error in the chain (outermost first; in an `errors.Join` tree only the branch of the first SDK error found), status not considered; `AUT-1020` (the caller's own credential) does not match. The error's existing classification (`permission_error`, `authorization`) is unchanged.
- Constructors: `NewValidationError`, `NewInvalidInputError`, `NewMissingParameterError`, `NewNotFoundError`, `NewAuthenticationError`, `NewAuthorizationError`, `NewConflictError`, `NewRateLimitError`, `NewTimeoutError`, `NewCancellationError`, `NewNetworkError`, `NewUpstreamHTTPError`, `NewInternalError`, `NewConfigurationError`, `NewUnprocessableError`, `NewInsufficientBalanceError`, `NewAssetMismatchError`, `NewAccountEligibilityError`.
- Midaz wire errors may include `code`, `title`, `message`, `entityType`, and `fields`; CRM errors may include `err`. The SDK preserves expanded envelope data on `Error.APICode`, `Error.Title`, `Error.EntityType`, `Error.Fields`, and `Error.Details` when available. Received upstream 4xx/5xx responses attach raw, unredacted, truncated body text on `Error.UpstreamBody` only when error body exposure is explicitly enabled.

## Observability package

Use `github.com/LerianStudio/midaz-sdk-golang/v6/pkg/observability`.

- `observability.New(ctx, opts...)`
- `observability.WithServiceName(string)`
- `observability.WithServiceVersion(string)`
- `observability.WithEnvironment(string)`
- `observability.WithCollectorEndpoint(string)` - OTLP gRPC endpoint. Prefix with `https://` for TLS; both plaintext forms — explicit `http://` and bare `host:port` — are refused in a `production` environment (override only via `ALLOW_INSECURE_OTEL`).
- `observability.WithSDKVersion(string)`
- `observability.WithLogLevel(observability.LogLevel)`
- `observability.WithTraceSampleRate(float64)` - deprecated source-compatible option; sampling is currently owned by lib-observability.
- `observability.WithComponentEnabled(tracing, metrics, logging bool)`
- `observability.WithAttributes(...attribute.KeyValue)` - deprecated for exported telemetry resources; currently applies to the SDK logger resource.
- `observability.WithPropagationHeaders(...string)`
- `observability.WithRegisterGlobally(bool)`
- `observability.WithProvider(context.Context, observability.Provider)`
- `observability.WithDevelopmentDefaults()`
- `observability.WithProductionDefaults()`
- `observability.ExtractContext(ctx, headers)`
- `observability.InjectContext(ctx, headers)`
- `observability.TraceID(ctx)`
- `observability.SpanID(ctx)`
- `observability.RecordMetric(ctx, provider, name, value, attrs...)`
- `observability.RecordDuration(ctx, provider, name, start, attrs...)`

## Retry package

Use `github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry`.

- `retry.Do(ctx, fn, opts...)`
- `retry.DoWithContext(ctx, fn)`
- `retry.IsRetryableError(err, options)`
- `retry.WithMaxRetries(int)`
- `retry.WithInitialDelay(time.Duration)`
- `retry.WithMaxDelay(time.Duration)`
- `retry.WithBackoffFactor(float64)`
- `retry.WithJitterFactor(float64)`
- `retry.WithRetryableHTTPCodes([]int)`
- `retry.WithHighReliability()`
- `retry.WithNoRetry()`

## Generator package

Use `github.com/LerianStudio/midaz-sdk-golang/v6/pkg/generator` for demo-data workflows and example tooling.

- `generator.DefaultConfig() generator.GeneratorConfig`
- `(*generator.GeneratorConfig).WithOverrides(generator.GeneratorConfig)` - Additive merge helper. Numeric zero values and empty slices do not override; boolean fields are additive and cannot disable an already-enabled value.
- `generator.WithWorkers(context.Context, int) context.Context`
- `generator.WithCircuitBreaker(context.Context, *concurrent.CircuitBreaker) context.Context`
- `generator.WithOrgLocale(context.Context, string) context.Context`
- `generator.WithOrgID(context.Context, string) context.Context` - Required by compatibility asset generator methods that do not take organization ID explicitly.
- `generator.WithLedgerID(context.Context, string) context.Context` - Required by transaction lifecycle methods.
- `generator.NewOrganizationGenerator(entity, provider)`
- `generator.NewLedgerGenerator(entity, provider, defaultOrg)`
- `generator.NewAssetGenerator(entity, provider)`
- `generator.NewAccountTypeGenerator(entity, provider)`
- `generator.NewAccountGenerator(entity, provider)`
- `generator.NewOperationRouteGenerator(entity, provider)`
- `generator.NewTransactionRouteGenerator(entity, provider)`
- `generator.NewPortfolioGenerator(entity, provider)`
- `generator.NewSegmentGenerator(entity, provider)`
- `generator.NewTransactionGenerator(entity, provider)`
- `generator.NewTransactionLifecycle(entity, provider)`
- `generator.NewAccountHierarchyGenerator(accountGenerator)`
- `generator.GenerateTaxDocument(locale string, formatted bool) string` - Company tax document for the locale: a Brazilian CNPJ with valid check digits for `br` (case-insensitive), a US EIN otherwise. `formatted` adds the CNPJ punctuation and is ignored for the EIN. Non-cryptographic, for demo and fixture data only.

The mass demo generator is example tooling, not an idempotent migration system. It creates remote resources and writes local report artifacts containing operational identifiers.
