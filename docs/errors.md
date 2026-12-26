# Error handling in the Midaz Go SDK

The SDK uses structured errors from `github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors`. Most SDK failures are represented as `*errors.Error`, which preserves SDK category/code, raw Midaz envelope fields, operation/resource context, HTTP status, request ID, and the wrapped underlying error.

## Core error type

```go
type Error struct {
    Category   errors.ErrorCategory
    Code       errors.ErrorCode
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
    Source     errors.ErrorSource
    HTTPRequestSent      bool
    HTTPResponseReceived bool
    IdempotencyHeld      bool
    StatusCodeSource     errors.ErrorStatusCodeSource
    RequestID  string
    Method     string
    URLHost    string
    URLPath    string
    Err        error
}
```

`*errors.Error` implements `error`, `Unwrap`, and `Is`, so it works with the standard library `errors.Is` and `errors.As` helpers.

The diagnostic fields identify where the error came from and how much HTTP state is known. `Source` is one of `sdk`, `configuration`, `transport`, or `http_response`. `StatusCodeSource` is `none`, `synthetic`, or `upstream`. `HTTPRequestSent` and `HTTPResponseReceived` distinguish local validation failures, pre-response transport failures, and upstream HTTP responses without parsing the error string. `HTTPRequestSent` `true` means the request may have reached the server. `false` means no attempt of the call left the client, or the server refused it with `401`. On transaction create, batch, revert, commit, cancel, fee charge and fee debt collect, `IdempotencyHeld` `true` on a `409` `0084` or `0486` means an earlier attempt of the same request holds the idempotency key: it still runs, or its outcome is unknown. On `0486` it is only a hint, so read the transaction. `false` means the key belongs to another request or was fenced (`0084`), or the opposite transition holds the lock (`0486`: it won, or it still runs and may fail), but proves nothing on a ledger older than Midaz 4.7.0. On the other keyed writes it is also `true` when the key was used with another body. On a revert against Midaz 4.7.x a `0084` with either value can come from the revert of another transaction with the same content (`true` while that revert runs, `false` after it finishes): read `V2.Transactions.GetReversal` and, if the original is not reverted, send the revert again 300 seconds after the other one took the key.

## Midaz wire error envelope

Midaz APIs return structured error bodies. Ledger responses commonly use these fields:

| Wire field | Meaning | SDK handling |
| --- | --- | --- |
| `code` | Raw Midaz API error code | Stored as `Error.APICode` when available and mapped to SDK `Error.Code` for known cases. |
| `title` | Short error title | Stored as `Error.Title`. |
| `message` | Human-readable error message | Used as the SDK error message. |
| `entityType` | Resource type related to the error | Stored as `Error.EntityType` and mapped to SDK resource context when available. |
| `fields` | Field-level validation details from the API | Stored as `Error.Fields`. |

CRM responses may also return an `err` field. Treat `err` as the CRM-specific error string when `message` is absent.

The SDK preserves expanded envelope fields on `*errors.Error` through `APICode`, `Title`, `EntityType`, `Fields`, and `Details`. Prefer these structured fields over parsing the rendered error string.

## Upstream response body exposure

For received upstream HTTP errors (`4xx` and `5xx`), the SDK does not attach the raw Midaz response body by default. Enable this only for controlled diagnostics. When enabled, the raw body is available through `Error.UpstreamBody`, `Error.GetUpstreamBody()`, and `GetErrorDetails(err).UpstreamBody`.

Control this behavior with `midaz.WithErrorBodyExposure(true)`, `config.WithErrorBodyExposure(true)`, or `MIDAZ_ERROR_EXPOSE_BODY=true` when using `config.FromEnvironment()`.

Direct upstream body access is intentionally raw and unredacted. Treat it as diagnostic material that may contain server stack traces, echoed input, or credentials. `Error.Error()` renders a redacted projection of the attached body for the canonical logging path. `json.Marshal(*errors.Error)` remains a safe projection and does not include `UpstreamBody`.

The SDK truncates the attached body and reports truncation through `Error.UpstreamBodyTruncated` / `Error.IsUpstreamBodyTruncated()` and `Error.UpstreamBodyOriginalBytes` / `Error.GetUpstreamBodyOriginalBytes()`.

## Error categories

| Category | Common meaning |
| --- | --- |
| `validation` | Invalid input or malformed request data |
| `authentication` | Missing, invalid, or expired credentials |
| `authorization` | Authenticated caller lacks permission |
| `not_found` | Requested resource does not exist |
| `conflict` | Duplicate resource, idempotency conflict, or state conflict |
| `limit_exceeded` | Rate limit or quota exceeded |
| `timeout` | Operation timed out |
| `cancellation` | Context or caller cancelled the operation |
| `configuration` | SDK setup or client-construction failure |
| `network` | Transport failure such as DNS, TLS, or connection errors, or a `2xx` body cut before it was read |
| `internal` | SDK or backend internal failure |
| `unprocessable` | Domain-specific failure such as insufficient balance |

## Sentinel errors

The package exposes sentinel values for stable matching:

- `errors.ErrValidation`
- `errors.ErrAuthentication`
- `errors.ErrAuth` — matches both authentication and authorization failures
- `errors.ErrPermission`
- `errors.ErrConfiguration`
- `errors.ErrNotFound`
- `errors.ErrAlreadyExists`
- `errors.ErrIdempotency`
- `errors.ErrRateLimit`
- `errors.ErrTimeout`
- `errors.ErrCancellation`
- `errors.ErrInternal`
- `errors.ErrUnprocessable`
- `errors.ErrInsufficientBalance`
- `errors.ErrAccountEligibility`
- `errors.ErrAssetMismatch`

Common constructors include `NewValidationError`, `NewInvalidInputError`, `NewNotFoundError`, `NewAuthenticationError`, `NewAuthorizationError`, `NewConfigurationError`, `NewConflictError`, `NewRateLimitError`, `NewTimeoutError`, `NewInternalError`, and `NewUnprocessableError`.

## Checking errors

Prefer SDK helper functions when branching on operational behavior:

```go
import sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"

account, err := c.V2.Accounts.Get(ctx, orgID, ledgerID, accountID)
if err != nil {
    switch {
    case sdkerrors.IsNotFoundError(err):
        return nil, fmt.Errorf("account %s was not found: %w", accountID, err)
    case sdkerrors.IsAuthenticationError(err):
        return nil, fmt.Errorf("authentication failed: %w", err)
    case sdkerrors.IsRateLimitError(err):
        return nil, fmt.Errorf("rate limited while fetching account: %w", err)
    default:
        return nil, fmt.Errorf("failed to fetch account: %w", err)
    }
}
```

Common checkers include:

- `IsValidationError(err)`
- `IsNotFoundError(err)`
- `IsAuthenticationError(err)`
- `IsAuthorizationError(err)`
- `IsAuthError(err)` — matches both authentication (401) and authorization (403)
- `IsConfigurationError(err)` — SDK setup or client-construction errors
- `IsBootstrapError(err)` — any supported `midaz.New(...)` bootstrap failure category
- `IsConflictError(err)` — covers 409 conflicts including "already exists" responses
- `IsIdempotencyError(err)`
- `IsRateLimitError(err)`
- `IsTimeoutError(err)`
- `IsNetworkError(err)`
- `IsCancellationError(err)`
- `IsInternalError(err)`
- `IsInsufficientBalanceError(err)`: Midaz 0018, and 0167 (overdraft limit exceeded)
- `IsAccountEligibilityError(err)`: Midaz 0019
- `IsAssetMismatchError(err)`
- `IsUnprocessableError(err)`

## Transport failures on the facade

When a facade call (`c.V1.*`, `c.V2.*` and the Tracer services such as `c.Rules`) fails before any HTTP response arrives, the SDK reports the transport failure instead of an internal error:

| Failure | Predicate | Synthetic status |
| --- | --- | --- |
| Connection refused or reset, DNS lookup failure | `IsNetworkError(err)` | `503` |
| Client timeout (`midaz.WithTimeout`), a context deadline, or the response-header timeout of the HTTP transport | `IsTimeoutError(err)` | `504` |

A client timeout or context deadline that expires while the SDK is still fetching the Access Manager token is also reported as `IsTimeoutError`, with `HTTPRequestSent` `true` even though the facade request had not been sent yet.

Both errors carry `Source` `transport`, `HTTPRequestSent` `true` (`false` only when a `CredentialSource` fails with a network error; an Access Manager failure is an internal error, see below), `HTTPResponseReceived` `false` and the facade operation name in `Operation`. The original cause stays reachable through the standard library `errors.Is` and `errors.As`:

```go
import (
    stderrors "errors"
    "syscall"

    sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

_, err := c.V2.Ledgers.Get(ctx, orgID, ledgerID)
switch {
case sdkerrors.IsNetworkError(err):
    if stderrors.Is(err, syscall.ECONNREFUSED) {
        log.Printf("ledger refused the connection: %v", err)
    }
case sdkerrors.IsTimeoutError(err):
    log.Printf("ledger did not answer in time: %v", err)
}
```

These pre-response failures still come back as an internal error (`IsInternalError`, status `500`, `Source` `sdk`).

`HTTPRequestSent` is `true`, because the request may have left:

- The caller cancels the context after an attempt got past its token. The facade does not report it as `IsCancellationError`, and `Retryable()` is `false`, except for a cancel with its own cause (see the `Retryable()` paragraph below).
- The server closes the connection cleanly without a response (`EOF`), or the connection is otherwise lost without an answer.
- A custom transport installed with `midaz.WithHTTPTransport` returns an error that is already an SDK `*errors.Error`.

`HTTPRequestSent` is `false`:

- The call ended while obtaining its token (Access Manager failure, `CredentialSource` error, or a cancel while waiting), and no earlier attempt left. An expired deadline during the token request is the exception: it is reported as `IsTimeoutError`, as described above.

A transient failure of the token refresh that follows a `401` from the ledger or Tracer is surfaced as the token error instead of the `401`. It counts as transient when the Access Manager answers the refresh with `408`, `425`, `429`, `500`, `502`, `503` or `504`, or when there is no answer (a network failure, or the 30 second ceiling of the token request). The caller sees one of these variants:

- Internal (`IsInternalError`, `Source` `sdk`, `HTTPRequestSent` `false`), with `errors.As` reaching the `*auth.AccessManagerTokenRequestError`. `HTTPRequestSent` is `false` even though the request reached the ledger and got the `401`, unless an earlier attempt of the same call may have written, and the `401` request id and code do not appear.
- Timeout (`IsTimeoutError`) when the token error carries `context.DeadlineExceeded`, such as the 30 second ceiling. It follows the timeout rule above (`Source` `transport`, `HTTPRequestSent` `true`).
- When the deadline or cancellation of the request's own context ends while it waits for the refresh, the caller receives that context error, without the token type: `IsTimeoutError` for a deadline (`HTTPRequestSent` `true`), `IsInternalError` for a cancellation (`HTTPRequestSent` `false` unless an earlier attempt left).

Retries follow the usual rules of the retry layer. With the default policy, an Access Manager status in the configured `RetryableHTTPCodes` is retried (the default set includes all the statuses above), and an error with no status is retried when its message matches a retryable network error such as "connection refused", "connection reset by peer" or "timeout". A `retry.WithErrorPredicate` predicate is asked first and can retry an error those checks would not. A `WithCustomRetryPolicy` policy replaces those checks and decides alone. In every case an error with `context.Canceled` or `context.DeadlineExceeded` in its chain, including the 30 second ceiling, is not retried. Which writes are resent does not change: reads, writes that carry an idempotency key (including the key the SDK derives for a keyless `/v1` annotation, block or unblock create) and the creates the ledger dedupes by body are resent, every other write is sent once, and `V2.AccountPlans.Create`, `V2.Accounts.CreateBlockExceptions`, `BillingPackages.Update` and `V2.CustomFieldDefinitions.Create` are sent once even with a key; `V2.CustomFieldDefinitions.Update` and `V2.CustomFieldDefinitions.Validate` send no key and are sent once. See [Retry behavior](#retry-behavior).

To tell a token failure from a failure of the ledger or Tracer, use `auth.IsAccessManagerTokenFetchError(err)`. It is `true` when the request failed because the token request to the Access Manager failed, either before the request was sent or in the transient refresh after a `401`. It is `false` for:

- a `CredentialSource` error;
- a local validation failure, such as an empty client id, which never reached the Access Manager;
- a token request aborted by the caller's own context, whether canceled or past its deadline (the `WithTimeout` deadline counts as the caller's own deadline);
- a refresh that is refused for good (the caller gets the `401`).

A real Access Manager answer such as `503` keeps the sentinel even when it arrives close to the deadline. Use `errors.As` to read the Access Manager status; `StatusCode()` is `0` when the Access Manager did not answer, for example when the connection is refused:

```go
var tokenErr *auth.AccessManagerTokenRequestError

if auth.IsAccessManagerTokenFetchError(err) && errors.As(err, &tokenErr) {
    log.Printf("access manager answered %d", tokenErr.StatusCode())
}
```

When the refresh is refused for good (any other Access Manager status, a local validation failure or a `CredentialSource` error), the caller still receives the server's `401` (`IsAuthenticationError`), as before, and the refusal is carried in `errors.TokenRefreshCause(err)`. Use `errors.As` on that cause to read the `*auth.AccessManagerTokenRequestError` status, or `errors.Is` to match a `CredentialSource` error. A transient failure has no `TokenRefreshCause`: the returned error is the token error.

Known limit: a TLS handshake timeout is not reported as `IsTimeoutError`; it comes back as `IsInternalError`.

`Retryable()` returns `true` for network, timeout and internal errors, except a canceled request and a 5xx that carries `X-Idempotency-Fenced`, which answer `false`. A cancel that carries its own cause (`context.WithCancelCause`, `errgroup`) is not recognized as a cancel and can answer `true`. Once the server answered `2xx`, a body the SDK cannot read (cut, reset, timed out, canceled or over the size limit) reports `HTTPRequestSent` and `HTTPResponseReceived` `true` and `Retryable()` `false`, on reads and writes alike: a timeout is `IsTimeoutError` and any other failed read, a body that does not decompress included, is `IsNetworkError`, on HTTP/1.1 and HTTP/2; a body over the size limit and a canceled request are `IsResponseDecodeError`. On HTTP/1.1 a cancel whose own cause is a raw network error or a timeout takes the class of that cause. A body that arrives whole and does not parse is `IsResponseDecodeError` too. A non-2xx whose body cannot be read keeps the class of the failure, with `HTTPRequestSent` `true` and `HTTPResponseReceived` `false`, unless it carries `X-Idempotency-Fenced`. Without a response, `HTTPRequestSent` is `true` (the token failures above excepted), also on a refused connection where nothing reached the server: a write that fails after the request was sent may already have taken effect, so replay it only with a stable idempotency key (`sdkctx.WithIdempotencyKey`).

If your code retries a facade call only when `IsInternalError(err)` is true, note that network and timeout failures on the facade no longer match it. Use `Retryable()` on the `*errors.Error` instead of those predicates: `IsNetworkError(err)` and `IsTimeoutError(err)` also match a write the server already answered `2xx`. `Retryable()` is enough on its own for a read; resend a write only under the conditions in [Retry behavior](#retry-behavior).

## Domain-specific error predicates

Beyond the category checkers above, `pkg/errors` exposes predicates that branch on specific server business conditions. They mirror the server error codes in `github.com/LerianStudio/midaz/v4/pkg/constant` and let callers react to a named condition instead of hardcoding raw `APICode` strings at call sites.

| Predicate | Server code | HTTP status | Condition |
| --- | --- | --- | --- |
| `IsSkipNotPermitted(err)` | `0490` | 422 | A per-call skip was requested without the enabling ledger override. |
| `IsRouteAliasMoveSourceMismatch(err)` | `0607` | 422 | `OrganizationTransactionRoutes.MoveAlias`: the source route does not hold the alias and the receiving route does not either. Midaz 4.8.0+. |
| `IsRouteAliasMoveRolesMismatch(err)` | `0608` | 422 | `OrganizationTransactionRoutes.MoveAlias`: the two routes would not post identically. Midaz 4.8.0+. |
| `IsTransactionControlNotSupported(err)` | `0610` | 422 | A transaction control (`skip.debtSettlement`, `releaseSettlesDebt`, `capToBatchCredit`, `externalPaysNoFees`) was sent on an action or shape that does not accept it, or `capToBatchCredit` found no net left to hold. Midaz 4.8.0 and later; `externalPaysNoFees` needs 4.9.0, and an earlier one answers `0053` on a single create and `0517` on a batch, with the key named in the error details. |
| `IsMetadataIndexUniqueNotSupported(err)` | `0639` | 422 | `MetadataIndexes.Create` asked for a unique index on `transaction` or `operation`: the ledger saves their metadata after it records them, so the index blocks no repeat and the repeated record loses its metadata. Midaz 4.9.0 and later. Create the index without `WithUnique(true)`. |
| `IsTransactionReservationDenied(err)` | `0177`, `0531`, `0532`, `0535` | 422 | The Tracer refused the transaction's reservation: a usage limit (`0177`), a rule asking for review or failing to evaluate (`0531`), a rejected reservation request (`0532`) or a rule denial (`0535`). The 503 codes `0178` and `0536` (Tracer unavailable or credential rejected) do not match. |
| `IsHolderRequired(err)` | `0491` | 422 | Account creation requires a holder (KYC). |
| `IsHolderNotFound(err)` | `CRM-0006` | 404 | The referenced CRM holder does not exist. |
| `IsFeeError(err)` | `0179`–`0233` | mixed | The fee/billing engine rejected the operation. Family predicate over the whole fee-code block. |
| `IsPartnerRefusal(err)` | `AUT-1016`, `AUT-1017`, `AUT-1018`, `AUT-1019` | 403 (what lib-auth answers; not checked) | The server refused the partner the request was made on behalf of (the relayed partner), not the caller's own credential. `GetPartnerRefusalReason(err)` returns the reason. |
| `IsBalanceStateUnavailable(err)` | `0542` | 503 | The current state of the balance is temporarily unavailable. Retry shortly. |
| `IsDependencyUnavailable(err)` | `0567` | 503 | A required dependency refused the connection; nothing reached it. Retry shortly. |
| `IsTransactionOutcomeUncertain(err)` | `0570` | 503 | The transaction was received, but its outcome could not be confirmed and it may have been applied. |
| `IsTransactionBatchInputLegsLimitExceeded(err)` | `0515` | 400 | The transaction batch has more input debit and credit legs than the request-wide maximum. |
| `IsAccountAdministrativeOperationInProgress(err)` | `0526` | 409 | Another operation on the account is in progress (not a closing). |
| `IsFeeDebtRecordPending(err)` | `0529` | 409 | The pending fee debts the transaction touches have not finished being recorded. Nothing moved and nothing is reapplied. |
| `IsAccountPlanFeeMatchAmbiguous(err)` | `0548` | 422 | More than one fee of the account plan matches the transaction. |
| `IsAccountPlanVersionConflict(err)` | `0559` | 409 | Midaz 4.7.0 and later: a stale `expectedVersion`, or another version of the account plan created concurrently. Nothing was written. |
| `IsOverdraftLimitBelowUsage(err)` | `0173` | 422 | The new overdraft limit is below the amount currently used. |
| `IsAccountBlocked(err)` | `0502` | 422 | A source or destination account of the transaction is blocked. The code does not say which leg. |
| `IsPolicyNotFound(err)` and the other Tracer policy predicates | `0588` to `0604` and `0647`, as listed below | 400, 404, 409, 422 | Midaz 4.7.0 and later: Tracer policy, binding and version refusals; `0647` needs a Tracer that supports policies of one organization. See the Tracer policy and validation codes subsection below. |
| `IsAccountTransactionRestricted(err)` | `0024` | 422 | The send or receive permission of a balance of the transaction refuses the movement. Not an account block. |
| `IsAccountClosed(err)` | `0519` | 422 | An account of the operation is closed. Unblocking it does not reopen it. |
| `IsAccountingRouteRefusal(err)` | `0101`–`0106`, `0114`–`0117`, `0152`, `0155`, `0157`, `0158`, `0492` | 400, 404 or 422 | An accounting route refused the transaction. Family predicate over a closed list of 15 codes. |
| `IsPendingTransactionLocked(err)` | `0486` | 409 | The ledger answers a commit or cancel of a pending transaction with this code when a transition holds the transaction: the same transition still in progress, or the opposite transition, which won, or still runs and may fail. The predicate decides by the code alone; `IdempotencyHeld` hints at which one, and neither value proves the final status, so read the transaction. |
| `IsTransactionAlreadyTransitioned(err)` | `0511` | 409 | Declared by the server for a commit or cancel that finds the opposite transition already applied. The current ledger does not emit this code. |

`IsHolderNotFound` is distinct from the generic `IsNotFoundError`: it pins the CRM holder resource specifically, so a caller can tell "the holder you referenced is missing" apart from any other 404.

`IsFeeError` is a family predicate — it returns `true` when the server code suffix falls in the fee/billing block `0179`–`0233`. Callers branch on "fee/billing problem" rather than each of the ~55 internal fee codes.

`IsPartnerRefusal` covers a plugin that calls the Ledger on behalf of a partner and relays that partner's token. The four codes come from lib-auth (`auth/middleware/actor.go`), not from the Midaz constants, and mean the server refused the relayed partner. They are different from `AUT-1020`, which refuses the caller's own credential, and from `AUT-1009` / `AUT-1010`, which refuse a partner credential presented directly (401); none of those match. `GetPartnerRefusalReason(err)` returns a `PartnerRefusalReason` and `true`: `other_tenant` (`AUT-1016`), `suspended` (`AUT-1017`), `no_longer_valid` (`AUT-1018`) or `not_allowed` (`AUT-1019`, which lib-auth also answers for a refusal reason it does not recognize). For any other error it returns `""` and `false`. The codes are exported as `APICodePartnerOtherTenant`, `APICodePartnerSuspended`, `APICodePartnerNoLongerValid` and `APICodePartnerNotAllowed`. The match is on the whole code after trimming spaces and is case-sensitive, so `CRM-1016`, `1016` or `aut-1016` MUST NOT match, and the HTTP status does not take part. Unlike the other code predicates, which read only the outermost SDK error, these two visit every SDK error in the chain, outermost first, and use the first partner refusal code found: an SDK error with no code, or with another code, that wraps an SDK error carrying `AUT-1019` is still a partner refusal. In an `errors.Join` tree only the branch holding the first SDK error found is followed, so a refusal in a later branch is not seen. The error keeps its existing classification (`permission_error`, category `authorization`, `IsAuthorizationError` true), so code that already handles authorization errors is unaffected. A new refusal code in lib-auth would need a new SDK version.

```go
if reason, ok := sdkerrors.GetPartnerRefusalReason(err); ok {
    // The Ledger refused the relayed partner, not this plugin's credential.
    return fmt.Errorf("partner refused (%s): %w", reason, err)
}
```

`APICodeSuffix(code)` returns the four-digit suffix of a raw API code, the same suffix the SDK reads for `IsFeeError`. It accepts `<SERVICE>-NNNN` (`"CRM-0006"` gives `"0006"`) and a bare `NNNN` (`"0084"` gives `"0084"`). It cuts at the last `-` and returns `""` when the rest is not exactly four digits. It does not trim spaces. Use it to compare a code regardless of its service prefix instead of keeping your own parser:

```go
var sdkErr *sdkerrors.Error
if stderrors.As(err, &sdkErr) && sdkerrors.APICodeSuffix(sdkErr.APICode) == "0084" {
    // Idempotency conflict, regardless of prefix.
}
```

Retryability note: midaz emits `0177`, `0531`, `0532` and `0535` only as a 422 (`UnprocessableOperationError`), which the SDK's retry transport does not retry. The others need no retryability override either: `0490`/`0491` (422) and `CRM-0006` (404) are already classified non-retryable by the SDK's HTTP-status→category mapping. The predicates are ergonomic — they let callers branch on the specific business condition — not a money-path concern.

The ledger codes from Midaz 4.2 to 4.7 have no override either: the SDK classifies them by HTTP status alone, and their predicates do not change any classification or retry. The SDK's retry transport resends a `POST`, `PUT`, `PATCH` or `DELETE` when the request carries `X-Idempotency`, except `V2.AccountPlans.Create`, `V2.Accounts.CreateBlockExceptions`, `BillingPackages.Update` and `V2.CustomFieldDefinitions.Create`, which are sent once with or without it. Without the header it resends only a `POST` to a create the ledger dedupes by a hash of the body: the `/v1` transaction creates (`json`, `inflow`, `outflow`, `annotation`, `block`, `unblock`), the `/v2` transaction creates (`direct`, `hold`, `block`, `unblock`, `batch`), and the holder and instrument creates (`bodyDedupedCreate` in `entities/idempotency.go`, pinned by `TestKeylessRetryOnlyWhereLedgerDedupesByBody`). Every other keyless write is sent once. With its default retry policy the SDK does not resend these 400, 409 and 422 codes.

| Code | Predicate | HTTP status | Category | `Retryable()` | Resent by the SDK | What the caller does |
| --- | --- | --- | --- | --- | --- | --- |
| `0542` | `IsBalanceStateUnavailable` | 503 | `network` | `true` | Yes; a write with `X-Idempotency` (but the four named above), or a keyless create the ledger dedupes by body | Retry shortly. On a write the SDK retried, treat it as possibly applied (see below). |
| `0567` | `IsDependencyUnavailable` | 503 | `network` | `true` | Yes; a write with `X-Idempotency` (but the four named above), or a keyless create the ledger dedupes by body | Retry shortly. On a write the SDK retried, treat it as possibly applied (see below). |
| `0570` | `IsTransactionOutcomeUncertain` | 503 | `network` | `true` | Yes; a write with `X-Idempotency` (but the four named above), or a keyless create the ledger dedupes by body | The transaction may have been applied. Resend it with the same idempotency key and the same body to receive the recorded result while the ledger holds the key, `X-TTL` (300 seconds by default, at most 604800); past that window the ledger decides the resend as a new transaction. While the original request is still being decided, the resend answers `0084` (409, `IsIdempotencyError`): that is not a second post, so wait and check the transaction state. Past the window, or without a key, check the transaction state before your application sends it again; on a create the ledger dedupes by body the SDK may already have resent it. |
| `0515` | `IsTransactionBatchInputLegsLimitExceeded` | 400 | `validation` | `false` | No | Reduce the number of legs in the batch. |
| `0526` | `IsAccountAdministrativeOperationInProgress` | 409 | `conflict` | `false` | No | The server says a retry is valid once the operation in progress concludes; the SDK does not resend it with its default retry policy. |
| `0529` | `IsFeeDebtRecordPending` | 409 | `conflict` | `false` | No | The server says a retry is valid once the fee debt record catches up; the SDK does not resend it with its default retry policy. |
| `0548` | `IsAccountPlanFeeMatchAmbiguous` | 422 | `unprocessable` | `false` | No | Review the routes and schemes of the account plan fees. |
| `0559` | `IsAccountPlanVersionConflict` | 409 | `conflict` | `false` | No | Midaz 4.7.0 and later. Nothing was written: re-read the plan before retrying; after a timeout the first attempt may already have applied. |
| `0173` | `IsOverdraftLimitBelowUsage` | 422 | `unprocessable` | `false` | No | Raise the limit above the current usage, or repay the outstanding amount before reducing it. |

`0570` is the one to handle with care: `Retryable()` being `true` does not mean the write did not happen. A final `0542` or `0567` on a write does not prove it either. The SDK returns only the last attempt's answer, so when it retried a write (one with `X-Idempotency`, or a keyless create the ledger dedupes by body) and an earlier attempt of the same call answered `0570` or lost its response, the final error can be `0542` or `0567` although the write happened. Treat any final 503 on a write the SDK retried as possibly applied. For a read, or a write sent once, the server's meaning stands: `0542` means the balance state is temporarily unavailable, and `0567` means a store refused the connection and nothing reached it.

To resend a write that may have been applied, reuse the same idempotency key (`sdkctx.WithIdempotencyKey`) and the same body within the key's retention: the ledger holds the key for `X-TTL` seconds (`sdkctx.WithIdempotencyTTL`), 300 seconds by default and at most 604800 seconds (7 days; a larger `X-TTL` is capped without an error), and answers a resend in that window with the recorded result. While the original request is still in flight, the resend answers `0084` (409, `IsIdempotencyError`) instead: nothing was posted twice, so wait and check the transaction state. Past that window the ledger decides the resend of an approved request as a new transaction, so check the transaction state instead, as you would for a write sent without a key. From Midaz 4.7.0 the ledger may keep the key up to 24 hours after a single-ledger create (not `/v2` batch) it could not resolve itself; that does not cover a create it completed whose answer you never received, nor the PostgreSQL engine, so rely on `X-TTL` and, past it, check the transaction state before sending again. A key the SDK generates (`midaz.WithIdempotency(true)` or `MIDAZ_IDEMPOTENCY=true`) stays inside the SDK, and a new call mints a new one: supply your own stable key with `sdkctx.WithIdempotencyKey` (or the input's `IdempotencyKey` field) when you may need to resend.

The refusal codes, with which the ledger refuses a posting because of the account, the balance or the accounting route, have no override either: the SDK classifies them by HTTP status alone, and their predicates do not change any classification or retry. None of them is retryable, and the SDK does not resend them with its default retry policy. Sending the same request again gets the same refusal until the account, the balance or the route configuration changes. The four refusal predicates read only the code of the first SDK error found in the error chain, with an exact match (no trimming, no service prefix), and do not check the HTTP status; a caller that wants to set aside other statuses checks them on top.

| Code | Constant | Predicate | HTTP status | Category | `Retryable()` | What the caller does |
| --- | --- | --- | --- | --- | --- | --- |
| `0502` | `APICodeAccountBlocked` | `IsAccountBlocked` | 422 | `unprocessable` | `false` | Unblock the account, then send the transaction again. |
| `0024` | `APICodeAccountStatusTransactionRestriction` | `IsAccountTransactionRestricted` | 422 | `unprocessable` | `false` | Enable the balance's `allowSending` or `allowReceiving` permission. Unblocking the account does not resolve it. |
| `0519` | `APICodeAccountClosed` | `IsAccountClosed` | 422 | `unprocessable` | `false` | Do not send it again: a closed account accepts no further movements, and unblocking it does not reopen it. |
| `0492` | `APICodeOverdraftRouteNotConfigured` | `IsAccountingRouteRefusal` | 422 | `unprocessable` | `false` | Configure an overdraft accounting entry on the operation route. |
| `0101` | `APICodeOperationRouteNotFound` | `IsAccountingRouteRefusal` | 404 | `not_found` | `false` | Use an operation route that exists. Also answered by a read, update or delete of an operation route that does not exist. |
| `0102` | `APICodeNoOperationRoutesFound` | `IsAccountingRouteRefusal` | 404 | `not_found` | `false` | Review the search criteria or create the operation routes. |
| `0103` | `APICodeInvalidOperationRouteType` | `IsAccountingRouteRefusal` | 400 | `validation` | `false` | Use `source`, `destination` or `bidirectional` as the operation route type. |
| `0104` | `APICodeMissingOperationRoutes` | `IsAccountingRouteRefusal` | 400 | `validation` | `false` | Include at least one operation route of each type (debit and credit). |
| `0105` | `APICodeTransactionRouteNotFound` | `IsAccountingRouteRefusal` | 404 | `not_found` | `false` | Use a transaction route that exists. Also answered by a read, update or delete of a transaction route that does not exist, and by a fee configuration that names one. |
| `0106` | `APICodeNoTransactionRoutesFound` | `IsAccountingRouteRefusal` | 404 | `not_found` | `false` | Review the search criteria or create the transaction routes. |
| `0114` | `APICodeTransactionRouteNotInformed` | `IsAccountingRouteRefusal` | 422 | `unprocessable` | `false` | Inform the transaction route: route validation is enabled on the ledger. |
| `0115` | `APICodeInvalidTransactionRouteID` | `IsAccountingRouteRefusal` | 400 | `validation` | `false` | Send the transaction route ID as a valid UUID. |
| `0116` | `APICodeAccountingRouteCountMismatch` | `IsAccountingRouteRefusal` | 422 | `unprocessable` | `false` | Match the transaction's operations to the source and destination operation routes of the transaction route. |
| `0117` | `APICodeAccountingRouteNotFound` | `IsAccountingRouteRefusal` | 422 | `unprocessable` | `false` | Use operation routes that belong to the transaction route. |
| `0152` | `APICodeDirectionRouteMismatch` | `IsAccountingRouteRefusal` | 422 | `unprocessable` | `false` | Match each operation's direction to the operation type of its route. |
| `0155` | `APICodeInvalidRouteAction` | `IsAccountingRouteRefusal` | 400 | `validation` | `false` | Send a valid route action. |
| `0157` | `APICodeNoRoutesForAction` | `IsAccountingRouteRefusal` | 422 | `unprocessable` | `false` | Configure operation routes for the action on the transaction route. |
| `0158` | `APICodeTooManyOperationRoutes` | `IsAccountingRouteRefusal` | 400 | `validation` | `false` | Reduce the number of operation routes. |

`IsAccountBlocked` matches only `0502` and does not say which leg was refused: a blocked source and a blocked destination answer the same status and code. `0024` is not an account block. The server's message speaks of account status, but the server raises it only from the balance send and receive permission check, so unblocking the account does not resolve it, and `IsAccountBlocked` does not match it. A consumer that wants to treat both as a blocked movement combines the two predicates:

```go
if sdkerrors.IsAccountBlocked(err) || sdkerrors.IsAccountTransactionRestricted(err) {
    // The account is blocked, or a balance does not permit the movement.
}
```

`IsAccountingRouteRefusal` is a family predicate over a closed list of 15 codes: `0101`, `0102`, `0103`, `0104`, `0105`, `0106`, `0114`, `0115`, `0116`, `0117`, `0152`, `0155`, `0157`, `0158` and `0492`. Other route codes, such as `0150` and `0255`, do not match, and a route code the server adds later matches only once a new SDK version adds it to the list. The predicate decides by the code alone, and `0101` and `0105` are also answered by a read, update or delete of an operation or transaction route that does not exist (`0105` also by a fee configuration that names one), so it reports `true` on those calls too. The call made tells them apart, and `IsNotFoundError` stays `true` for both.

The transition codes, with which the ledger answers a commit or cancel of a pending transaction, have no override either: the SDK classifies them by HTTP status alone, and their predicates do not change any classification or retry. Both are 409, so `IsConflictError` is `true`, `Retryable()` is `false`, and the SDK does not resend them with its default retry policy. The two predicates read only the code of the first SDK error found in the error chain, with an exact match (no trimming, no service prefix), and do not check the HTTP status.

| Code | Constant | Predicate | HTTP status | Category | `Retryable()` | What the caller does |
| --- | --- | --- | --- | --- | --- | --- |
| `0486` | `APICodePendingTransactionLocked` | `IsPendingTransactionLocked` | 409 | `conflict` | `false` | Do not resend the call because of it. Read the transaction to learn its status. |
| `0511` | `APICodeTransactionAlreadyTransitioned` | `IsTransactionAlreadyTransitioned` | 409 | `conflict` | `false` | Read the transaction to learn its status. The current ledger does not emit this code. |

`0486` has two meanings. Either the same transition is still in progress, for example two commits of the same pending transaction sent at once, and the ledger answers the one that lost with the `X-Idempotency-Held: true` response header (`IdempotencyHeld` `true`); or the opposite transition holds the lock, a cancel against a commit or a commit against a cancel: it won, or it still runs and may fail, and the answer carries no such header (`IdempotencyHeld` `false`). `IsPendingTransactionLocked` reports `true` for both; read the field to tell them apart, remembering that a ledger older than Midaz 4.7.0 never sends the header, and that under concurrent calls `true` can also appear after the opposite transition won. `false` does not prove the final status either, so read the transaction. After a transition wins, the second meaning lasts 300 seconds; past that window the same call answers `0099` (`IsStatusPreconditionError`). Repeating the transition that won is answered as a success (a replay of the recorded result), not with `0486`. The predicate decides by the code alone, so it also reports `true` if the ledger sends `0486` on a call other than commit or cancel. All this describes the ledger's default engine: on its PostgreSQL engine, a commit or cancel of a single-ledger transaction takes no such lock, and the call that lost answers `0099`.

The server's message for `0486` says to retry shortly, but `Retryable()` is `false` and the SDK does not resend it with its default retry policy. Do not resend the call because of it: read the transaction instead. A `0486` that comes back after the SDK itself resent the call may answer the caller's own first attempt, still in flight, so it does not prove that the transition did not happen.

`IsStatusPreconditionError` matches only `0099` and does not match `0486`. A caller that wants to cover the opposite transition both inside and past the 300-second window combines the two predicates, then reads the transaction. `0099` is not specific to the opposite transition: it is the status refusal for any commit or cancel of a transaction that is not `PENDING` (and for a revert of one that is not `APPROVED`), so the combined check also matches those:

```go
if sdkerrors.IsPendingTransactionLocked(err) || sdkerrors.IsStatusPreconditionError(err) {
    // This answer does not confirm the transition: read the transaction to learn its status.
}
```

`0511` is declared by the server for a commit or cancel that finds the opposite transition already applied. The current ledger does not emit it: it has had no production emitter since Midaz v4.1.0, although the server still declares the constant and maps it to 409. The constant and the predicate exist so that a caller does not compare the string by hand if a server version emits it again; against the current ledger, `IsTransactionAlreadyTransitioned` does not report `true`.

### Tracer policy and validation codes (Midaz 4.7.0 and later)

Midaz 4.7.0 adds the Tracer policy, binding and version codes between `0589` and `0604` (listed below), the validation list code `0588`, the create-idempotency code `0605` that the ledger and the Tracer both answer, and `0606`, the refusal of a rule write whose expression can never behave as written. Each has a constant (`APICode...`) and a predicate, and each predicate reads only the code of the first SDK error found in the error chain, with an exact match (no trimming, no service prefix), and does not check the HTTP status. The SDK classifies them by HTTP status alone (`0642` is the exception, see its row), so none of these is retryable (of the codes in the table below, only `0640`, a 503, is) and the SDK does not resend them with its default retry policy. That includes `0601` (`IsPolicyWriteConflict`): the Tracer wrote nothing, so the same call can be sent again; the SDK never resends it, so the caller decides when.

| Code | Predicate | HTTP status | Category | What the caller does |
| --- | --- | --- | --- | --- |
| `0588` | `IsValidationSortArchivedDays` | 422 | `unprocessable` | Sort the validation list by `created_at`, or narrow the window to days the history archive does not hold. The refusal applies to a list sorted by `processing_time_ms`. |
| `0589` | `IsPolicyNameAlreadyExists` | 409 | `conflict` | Choose a policy name that no other policy holds. |
| `0590` | `IsPolicyRevisionNotFound` | 404 | `not_found` | List the policy revisions. |
| `0591` | `IsBindingNotFound` | 404 | `not_found` | The binding id names no binding. |
| `0592` | `IsBindingPositionTaken` | 409 | `conflict` | Another binding of the policy in the ledger holds the position. Reorder the bindings first. |
| `0593` | `IsBindingsAmbiguous` | 422 | `unprocessable` | Two bindings of the policy in the ledger have no relative order and can match the same transaction. The message names both. |
| `0594` | `IsPolicyLimitVersionConflict` | 422 | `unprocessable` | The publication or revert would leave two published policies on different versions of the same limit. The message names the policies and the versions. |
| `0595` | `IsRuleReferencedByPolicy` | 409 | `conflict` | A policy pins or lists the rule, so it cannot be deleted. Remove it from that policy's draft; if a published revision pins it, delete that policy first. |
| `0596` | `IsLimitReferencedByPolicy` | 409 | `conflict` | A policy pins or lists the limit, so it cannot be deleted. Remove it from that policy's draft; if a published revision pins it, delete that policy first. |
| `0598` | `IsInvalidPolicyOrder` | 400 | `validation` | The rule list, limit list or binding order does not name each item exactly once. |
| `0599` | `IsInvalidPolicy` | 400 | `validation` | The policy, revision or binding breaks an invariant of the policy model. |
| `0600` | `IsPolicyHasBindings` | 409 | `conflict` | Bindings still attach the policy to a ledger. Delete the bindings first. |
| `0601` | `IsPolicyWriteConflict` | 409 | `conflict` | A concurrent write won and nothing was written, so the same call can be sent again. The SDK does not resend it; the caller decides when. |
| `0602` | `IsDraftVersionPending` | 409 | `conflict` | A draft version is pending, so a content change cannot apply at once. Publish the draft or edit it as a draft. |
| `0603` | `IsDraftVersionMismatch` | 409 | `conflict` | The pending draft is not the version the caller reviewed and nothing was published. Review the current draft and send again. |
| `0604` | `IsPolicyNotFound` | 404 | `not_found` | The policy id names no policy, or the policy was deleted. |
| `0605` | `IsWriteOutcomeUnknown` | 409 | `conflict` | An earlier request under the same idempotency key may have been applied. Check the resource before sending again, and never under a new key. |
| `0606` | `IsExpressionLiteral` | 400 | `validation` | A rule create, update, draft edit or version edit compares `scheme`, `subType` or an id with a literal the Tracer never hands a rule, or reads a timestamp without a zone, and nothing was written. The message names the literal or the getter. Fix the expression and send again. A stored rule still loads. |
| `0611` | `IsLimitResetTimeRequired` | 400 | `validation` | A limit create, or an edit that writes such a window, has an active window containing midnight UTC and no `resetTime` (DAILY, WEEKLY, MONTHLY). Midaz 4.8.0 and later. Send `resetTime` on create; it cannot change afterwards. |
| `0612` | `IsLimitTimeZoneInvalid` | 400 | `validation` | A `RECEIVED_FUNDS` limit has no `timeZone` that is a valid IANA zone name (`Local` is refused), or another limit type sends one. Midaz 4.8.0 and later. Send a zone such as `America/Sao_Paulo`; it cannot change afterwards. |
| `0613` | `IsReceivedFundsConfigInvalid` | 400 | `validation` | The `receivedFunds` block of a `RECEIVED_FUNDS` limit breaks its contract (unknown fields, `maxAmount` not zero, an active time window, a scope beyond `transactionType` and `subType`), or another limit type sends one. Midaz 4.8.0 and later. |
| `0614` | `IsReceivedFundsLimitAlreadyActive` | 409 | `conflict` | The tenant already has an ACTIVE `RECEIVED_FUNDS` limit. Midaz 4.8.0 and later. Deactivate it before activating another. |
| `0615` | `IsLimitSubjectNotAllowed` | 400 | `validation` | Account lines were sent to a limit that is not `RECEIVED_FUNDS`. Midaz 4.8.0 and later. |
| `0616` | `IsLimitSubjectInvalid` | 400 | `validation` | An account line body breaks the documented contract. Midaz 4.8.0 and later. |
| `0617` | `IsLimitSubjectEffectiveTooSoon` | 400 | `validation` | A registered destination takes effect less than 24 hours after the write. Midaz 4.8.0 and later. Send `effectiveFrom` at that instant or later, or omit it. |
| `0618` | `IsLimitCountPerInvalid` | 400 | `validation` | A limit's `countPer` is not `SCOPE`, `ACCOUNT` or `COUNTERPARTY`, sits on a type that cannot count operations, or the ceiling is not a whole number. Needs a Tracer that supports count limits. |
| `0619` | `IsLimitIntervalInvalid` | 400 | `validation` | An `INTERVAL` limit has no `countPer` or no `intervalMinutes` from 1 to 10080, or another type sends `intervalMinutes`. Needs a Tracer that supports count limits. |
| `0640` | none (`APICodeApprovalCheckUnavailable`) | 503 | `network` | A configuration write could not be checked against the organization policy. Nothing changed. |
| `0641` | none (`APICodeActionNumberPrecision`) | 422 | `unprocessable` | A number in a configuration write cannot be hashed for the key touch. Send it with fewer digits. |
| `0642` | `IsTracerChangeRequestOpened` | 409 | `conflict` | The write is under four eyes and did not apply: it is now a change request, read with `models.ChangeRequestFrom(err)`. Its `Code` is `change_request_opened`, not `already_exists`, so `errors.Is(err, ErrAlreadyExists)` is false. |
| `0643` | none (`APICodeChangeDecisionRefused`) | 403 | `authorization` | The caller may not make the change or decide the request. |
| `0644` | none (`APICodeChangeRequestTargetChanged`) | 409 | `conflict` | The target moved (version, working set, pins or last change, a rule or limit that left `DRAFT` during a direct edit, or a rule that stopped being `ACTIVE` during a direct activation); nothing was applied. Its `Code` is `stale_change`, not `already_exists`. |
| `0645` | none (`APICodeChangeRequestNotPending`) | 409 | `conflict` | The change request was already decided; nothing was applied. Its `Code` is `stale_change`, not `already_exists`. |
| `0647` | `IsPolicyOrganizationConflict` | 422 | `unprocessable` | Needs a Tracer that supports policies of one organization. Nothing was written. On a list (`SetRules`, `SetLimits`): a policy of one organization takes that organization's items, or a `DRAFT` one that no organization owns and no other live policy lists or pins, so give an item in use, or a limit that has a usage counter, a `DRAFT` copy; take a limit counted per `COUNTERPARTY` off the list; a policy of the whole client takes only items that no organization owns. On a binding: send the policy's `OrganizationID`. |

`0422` (504) is answered by `POST /v1/validations` and `POST /v1/validations/rules-only` (`Validations.Evaluate`, `Validations.EvaluateRulesOnly`) since Midaz 4.7.0 when the rule and limit work outlasts 2 seconds: no verdict was given, nothing was recorded, and a resend with the same `requestId` is evaluated again. `0564` (504) is unchanged: it is the request budget on both planes, a write cut by it may or may not have been applied, and a resend may replay a recorded verdict.

### Feature-availability sentinel

Envelope encryption in legacy mode (no KMS vendor configured) surfaces as a 404 because its routes are never registered. Three symbols model that condition:

- `ErrFeatureNotAvailable` — the sentinel value.
- `MarkFeatureNotAvailable(err) error` — joins the sentinel onto a not-found error, preserving the underlying `*errors.Error` (404). A nil or non-not-found error is returned unchanged; the encryption facade uses it to tag its legacy-mode 404s.
- `IsFeatureNotAvailable(err) bool` — reports whether the error carries the sentinel marker.

`IsFeatureNotAvailable` keys on the marker, not the 404 status: a generic not-found does not match. The underlying `*errors.Error{StatusCode: 404}` remains reachable via `errors.As` and `IsNotFoundError`.

## Custom field routes

The CRM custom field operations (`V2.CustomFieldDefinitions`, the value reads and histories of `V2.Holders` and `V2.Instruments`, and the holder and instrument create and update writes that carry `customFields`, which also answer `0620`, `0621`, `0625`, `0635` to `0638` and, on a create, `0626`) keep the status and code of a server refusal on `(*errors.Error).APICode`. Each of the codes `0620` to `0638` has a constant (`APICodeCustomField...`) and a predicate (`IsCustomField...`) in `pkg/errors`; Midaz v4.9.0-beta.17 and later serve them. Where custom fields are enabled, a holder or instrument write without `customFields` can be refused too (`0637`; a create also `0635` for a missing required field, or `0626`). Each predicate reads only the code of the first SDK error found in the error chain, with an exact match (no trimming, no service prefix), and does not check the HTTP status.

Retryability note: the codes do not change the classification or the retry rule; the SDK classifies them by HTTP status alone. The `409` and `422` codes are not retryable. `0629` and `0638` are `500`, so the SDK classifies them as `internal` and `Retryable()` is `true`. The retry layer resends a read that answers them, and a write only when it carries `X-Idempotency` or is a holder or instrument create that the ledger dedupes by body; `V2.CustomFieldDefinitions.Create`, `Update` and `Validate` are sent once. The server keeps answering `0638` until the installation changes, so check `IsCustomFieldsUnavailable` before retrying in application code.

| Code | Predicate | HTTP status | Meaning |
| --- | --- | --- | --- |
| `0620` | `IsCustomFieldKeyInvalid` | 422 | The key is outside the key syntax. |
| `0621` | `IsCustomFieldKeyReserved` | 422 | The key is reserved. |
| `0622` | `IsCustomFieldKeyAlreadyRegistered` | 409 | The key already exists in the organization and entity. |
| `0623` | `IsCustomFieldIdentityImmutable` | 422 | An update touched the key, the type or another immutable member. |
| `0624` | `IsCustomFieldOwnerNotAssignable` | 422 | The body names the owner, which the server sets. |
| `0625` | `IsCustomFieldDefinitionVersionObsolete` | 409 | `expectedVersion` is stale, or the definition changed during a holder or instrument write. |
| `0626` | `IsCustomFieldCatalogRevisionObsolete` | 409 | The catalog revision is stale. |
| `0627` | `IsCustomFieldSensitivityLocked` | 409 | The sensitivity cannot change after the first value. |
| `0628` | `IsCustomFieldRuleIncompatible` | 409 | The rule would break the current value of an active record; the error names the key. |
| `0629` | `IsCustomFieldRuleVerificationFailed` | 500 | The server could not read or decrypt the values to check the rule; nothing was published. |
| `0630` | `IsCustomFieldTypeInvalid` | 422 | The type is not one of the five. |
| `0631` | `IsCustomFieldPatternInvalid` | 422 | The regular expression is invalid (the reason, not the pattern). |
| `0632` | `IsCustomFieldOptionsInvalid` | 422 | The options are invalid. |
| `0633` | `IsCustomFieldWriteStateInvalid` | 422 | The write state is not `writable` or `read_only`. |
| `0634` | `IsCustomFieldRequiredLimitExceeded` | 422 | More than 100 required writable fields. |
| `0635` | `IsCustomFieldValueRejected` | 422 | A write is refused whole because of one key; the error names the key and a reason. |
| `0636` | `IsCustomFieldMapInvalid` | 422 | The `customFields` map is `null`, malformed or too large. |
| `0637` | `IsCustomFieldWriteConflict` | 409 | The write lost a race; nothing was written, repeat it, except on the composition create (below). |
| `0638` | `IsCustomFieldsUnavailable` | 500 | Custom fields are not available in this installation (for example, a MongoDB without transactions). The server keeps answering it until the installation changes. |

The routes also reuse general codes: `0007` (404) for a definition or a key that is not declared (for a key, only to a caller who may also read the catalog, `custom-field-definitions` `get`; any other gets `0043`), `0043` (403) for a field the caller cannot read, the same with and without a value, `0082`, `0080`, `0009`, `0053` and `0094` (400) for a malformed request and `0046` (500) for an internal failure. The route guard refuses first, with its own codes: `401` `AUT-0006` (no token) or `AUT-0007` (invalid token), `403` `AUT-1020` (role denied), `503` `AUT-0033` when the Access Manager does not decide, and `504` `AUT-1021` when it does not answer in time; match a bad token with `errors.IsAuthenticationError`. `0042` (401) and `0567` (503) come from the later custom field permission checks, and `0567` also from a dependency that refused the connection.

**No error carries a value** from Midaz v4.9.0-beta.17 on. The server names only the key and a safe reason, and the SDK adds nothing: no error, log or message of these methods carries a field value, a sample, a pattern, an option or a label. An older ledger (v4.8.0, for one) refuses a holder, instrument or composition write that carries `customFields` with `400` `0053` and sends the whole map back, which the SDK keeps in `Details` (`GetErrorDetails` returns it). Send `customFields` only once every ledger pod runs v4.9.0-beta.17 or later, a rollback included.

**Resending the three writes.** None of `V2.CustomFieldDefinitions.Create`, `Update` or `Validate` is resent by the retry layer, with or without a key. A `Create` repeated after the first one landed answers 409 `0622`, and an `Update` repeated with the same `ExpectedVersion` after the first one landed answers 409 `0625`, because the first one raised the version. After a timeout or a `5xx`, check before sending again: for `Create`, list the entity (`List` or `All`) and look for the key; for `Update`, read the definition with `Get`. `Validate` stores nothing, so repeating it is safe. A `0637` means nothing was written and the same request can be sent again.

**The composition create.** `V2.Composition.CreateHolderAccount` opens the account first. When the instrument then fails on its custom fields, the call succeeds and `InstrumentError.Reason` holds `0625`, `0626`, `0635` or `0637`; no predicate sees it, because there is no error. After a partial answer, do not resend the composition: without a key it opens a second account, and with the same key the server returns the same partial answer only while it holds the key (`X-TTL`). Create the instrument for the account that was opened, with `V2.Instruments.Create`.

An empty value is not an error: reading a declared key that has no value answers `State` `absent` with status 200.

## Reading error details

Use accessors instead of type-specific concrete error names:

```go
if err != nil {
    category := sdkerrors.GetErrorCategory(err)
    statusCode := sdkerrors.GetStatusCode(err)
    details := sdkerrors.GetErrorDetails(err)

    log.Printf(
        "category=%s status=%d code=%s message=%s original=%v",
        category,
        statusCode,
        details.Code,
        details.Message,
        details.OriginalError,
    )
}
```

`GetErrorDetails` also includes structured API details when the original error is an SDK `*errors.Error`: `APICode`, `Title`, `EntityType`, `Fields`, `Details`, `UpstreamBody`, `UpstreamBodyTruncated`, `UpstreamBodyOriginalBytes`, and `RequestID`. `Fields`, `Details`, and `Title` are redacted in this projection. `UpstreamBody` remains raw.

For HTTP errors produced from a Midaz response, inspect the concrete SDK error when you need the raw API code:

```go
import (
    stderrors "errors"
    "log"

    sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

var sdkErr *sdkerrors.Error
if stderrors.As(err, &sdkErr) {
    log.Printf(
        "api_code=%s sdk_code=%s status=%d resource=%s request_id=%s",
        sdkErr.APICode,
        sdkErr.Code,
        sdkErr.StatusCode,
        sdkErr.Resource,
        sdkErr.RequestID,
    )
}
```

If you need fields only available on `*errors.Error`, use `errors.As` from the standard library:

```go
import (
    stderrors "errors"
    "log"

    sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

var sdkErr *sdkerrors.Error
if stderrors.As(err, &sdkErr) {
    log.Printf(
        "operation=%s resource=%s resource_id=%s request_id=%s",
        sdkErr.GetOperation(),
        sdkErr.GetResource(),
        sdkErr.GetResourceID(),
        sdkErr.GetRequestID(),
    )
}
```

## Validation field errors

Model validation can return regular errors or `pkg/validation.FieldErrors` depending on the validator used. Field-level errors live in the validation package, not `pkg/errors`:

```go
import "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"

if fieldErrors, ok := err.(*validation.FieldErrors); ok {
    for _, fieldErr := range fieldErrors.GetFieldErrors() {
        log.Printf("field=%s message=%s", fieldErr.Field, fieldErr.Message)
    }
}
```

## Retry behavior

Retry policies live in `github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry`, not `pkg/errors`.

The SDK HTTP layer retries transient failures by default. Retryable HTTP status codes are:

- `408 Request Timeout`
- `425 Too Early`
- `429 Too Many Requests`
- `500 Internal Server Error`
- `502 Bad Gateway`
- `503 Service Unavailable`
- `504 Gateway Timeout`

Root-client retry defaults are:

- Max retries: `3`
- Initial delay: `1s`
- Max delay: `30s`
- Backoff factor: `2.0`
- Jitter factor: `0.25`

Unsafe HTTP methods are retried only when an idempotency key is present, or when the ledger dedupes the create by body (transaction, holder and instrument creates). Attach a key with:

```go
ctx = sdkctx.WithIdempotencyKey(ctx, "request-unique-key")
```

Configure client retries with `pkg/retry` options:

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

Or disable them:

```go
c, err := midaz.New(
    midaz.WithoutRetries(),
    midaz.WithAnonymous(),
)
```

Use `Error.Retryable()` as the canonical retry-policy source on `*errors.Error`:

```go
var sdkErr *sdkerrors.Error
if errors.As(err, &sdkErr) && sdkErr.Retryable() {
    // The SDK already classifies the error as retryable; apply your
    // application-level retry strategy here.
}
```

On a write, `true` does not prove that nothing was written. Resend it only with the same idempotency key and the same body, within `X-TTL` (300 seconds by default), on a route that honors the key; in every other case, and after an answer with `X-Idempotency-Fenced`, check the state first.

`config.FromEnvironment()` currently reads `MIDAZ_MAX_RETRIES`. It does not read `MIDAZ_RETRY_WAIT_MIN` or `MIDAZ_RETRY_WAIT_MAX`.

## Best practices

- Always wrap SDK errors with operation context when returning them from your application.
- Use SDK checker functions for business branching.
- Use `GetStatusCode` for HTTP status-specific behavior.
- Use `errors.As` when you need request ID, resource, operation, or raw API envelope fields.
- Use idempotency keys for unsafe calls that may be retried.
- Treat validation field errors as validation package errors, not transport errors.
