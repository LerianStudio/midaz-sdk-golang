package errors

// Ledger API error codes introduced in Midaz v4.2 to v4.7 (the *Error.APICode
// field). Values mirror github.com/LerianStudio/midaz/v4/pkg/constant (server
// source of truth, pinned in contract/drift_test.go). Prefer the predicates
// below over hardcoding these strings at call sites.
//
// Retryability note: the SDK classifies these codes by HTTP status only, and
// this file changes none of that. The 503 codes (0542, 0567, 0570) are
// CategoryNetwork and Retryable() is true; the retry round tripper still resends
// a POST, PUT, PATCH or DELETE that carries X-Idempotency (but account plan
// create, block exceptions and billing package update), and a keyless POST only
// to a create the ledger dedupes by a hash of the body (the transaction, holder
// and instrument creates; see bodyDedupedCreate in entities). Every other
// keyless write is sent once. The 400, 409 and 422 codes are not retryable and
// the SDK does not resend them with its default retry policy.
//
// The SDK returns only the last attempt's answer. On a write it retried, a
// final 0542 or 0567 can hide an earlier attempt that answered 0570 or lost its
// response, so treat any final 503 on such a write as possibly applied. A
// same-key resend returns the recorded result only while the ledger holds the
// key: X-TTL seconds, 300 by default and at most 604800 (a larger X-TTL is
// capped without an error); past that window it is a new write. While the
// original is still in flight the resend answers 0084 (IsIdempotencyError), which is not a second post.
const (
	// APICodeBalanceStateUnavailable (0542, HTTP 503): the current state of the
	// balance is temporarily unavailable (balance cache or operation trail could
	// not be read, or Valkey is unreachable or full on a transaction write).
	// Retry shortly. On a write the SDK retried, a final 0542 does not prove the
	// write did not happen (see the retryability note above).
	APICodeBalanceStateUnavailable = "0542"

	// APICodeDependencyUnavailable (0567, HTTP 503): a required store refused the
	// connection, and nothing of that attempt reached it, so the request may be
	// retried. On a write the SDK retried, a final 0567 does not prove the write
	// did not happen (see the retryability note above).
	APICodeDependencyUnavailable = "0567"

	// APICodeTransactionOutcomeUncertain (0570, HTTP 503): the transaction was
	// received, but its outcome could not be confirmed and it MAY HAVE BEEN
	// APPLIED. A resend with the same idempotency key and body returns the
	// recorded result while the ledger holds the key (X-TTL seconds, 300 by
	// default, at most 604800); past that window the ledger decides it as a new
	// transaction. While the original is still in flight the resend answers
	// 0084 (IsIdempotencyError), not a second post: wait and check the state.
	// Past the window, or without a key, check the transaction state before the
	// application sends it again; on a create the ledger dedupes by body the SDK
	// may already have resent it.
	APICodeTransactionOutcomeUncertain = "0570"

	// APICodeTransactionBatchInputLegsLimitExceeded (0515, HTTP 400): the
	// aggregate input debit and credit leg count of the transaction batch exceeds
	// the request-wide maximum. Reduce the number of legs.
	APICodeTransactionBatchInputLegsLimitExceeded = "0515"

	// APICodeAccountAdministrativeOperationInProgress (0526, HTTP 409): the
	// account is held by another operation that is not a closing (a balance
	// load, creation or deletion). Nothing was decided about the account; the
	// server considers a retry valid once that operation concludes.
	APICodeAccountAdministrativeOperationInProgress = "0526"

	// APICodeFeeDebtRecordPending (0529, HTTP 409): the pending fee debts the
	// transaction touches have not finished being recorded. Nothing moved and
	// nothing is reapplied; the server considers a retry valid once the record
	// catches up.
	APICodeFeeDebtRecordPending = "0529"

	// APICodeAccountPlanFeeMatchAmbiguous (0548, HTTP 422): more than one fee of
	// the account plan matches the transaction. Review the routes and schemes of
	// the account plan fees.
	APICodeAccountPlanFeeMatchAmbiguous = "0548"

	// APICodeAccountPlanVersionConflict (0559, HTTP 409; Midaz 4.7.0 and
	// later): an account plan update carried a stale expectedVersion, or
	// another version of the plan was created concurrently. Nothing was
	// written. Re-read the plan before retrying: a manual retry after a timeout
	// can get 0559 even though the first attempt applied.
	APICodeAccountPlanVersionConflict = "0559"

	// APICodeOverdraftLimitBelowUsage (0173, HTTP 422): the new overdraft limit
	// is below the amount currently used. Raise the limit above the current
	// usage or repay the outstanding amount before reducing it.
	APICodeOverdraftLimitBelowUsage = "0173"
)

// IsBalanceStateUnavailable reports whether err carries the server's 0542 code
// (HTTP 503, balance state temporarily unavailable). The caller may retry
// shortly; the SDK resends the writes named in the note on
// APICodeBalanceStateUnavailable. On a write the SDK retried, treat a final 0542
// as possibly applied: an earlier attempt may have answered 0570.
func IsBalanceStateUnavailable(err error) bool {
	return apiCodeOf(err) == APICodeBalanceStateUnavailable
}

// IsDependencyUnavailable reports whether err carries the server's 0567 code
// (HTTP 503, a required store refused the connection; nothing of that attempt
// reached it). The caller may retry; the SDK resends the writes named in the
// note on APICodeBalanceStateUnavailable. On a write the SDK retried, treat a
// final 0567 as possibly applied: an earlier attempt may have answered 0570.
func IsDependencyUnavailable(err error) bool {
	return apiCodeOf(err) == APICodeDependencyUnavailable
}

// IsTransactionOutcomeUncertain reports whether err carries the server's 0570
// code (HTTP 503, transaction outcome uncertain). The transaction may have been
// applied: a resend with the same idempotency key and body returns the recorded
// result while the ledger holds the key (X-TTL seconds, 300 by default, at most
// 604800); while
// the original is still in flight it answers 0084 (IsIdempotencyError), which
// is not a second post. Past that window, or without a key, check the
// transaction state before the application sends it again; on a create the
// ledger dedupes by body the SDK may already have resent it.
func IsTransactionOutcomeUncertain(err error) bool {
	return apiCodeOf(err) == APICodeTransactionOutcomeUncertain
}

// IsTransactionBatchInputLegsLimitExceeded reports whether err carries the
// server's 0515 code (HTTP 400, the batch exceeds the input leg limit). Not
// retryable: reduce the number of legs in the batch.
func IsTransactionBatchInputLegsLimitExceeded(err error) bool {
	return apiCodeOf(err) == APICodeTransactionBatchInputLegsLimitExceeded
}

// IsAccountAdministrativeOperationInProgress reports whether err carries the
// server's 0526 code (HTTP 409, another operation holds the account). The
// server considers a retry valid once that operation concludes, but the SDK
// does not resend it with its default retry policy: the caller decides when to
// try again.
func IsAccountAdministrativeOperationInProgress(err error) bool {
	return apiCodeOf(err) == APICodeAccountAdministrativeOperationInProgress
}

// IsFeeDebtRecordPending reports whether err carries the server's 0529 code
// (HTTP 409, the fee debts the transaction touches are not recorded yet). The
// server considers a retry valid once the record catches up, but the SDK does
// not resend it with its default retry policy: the caller decides when to try
// again.
func IsFeeDebtRecordPending(err error) bool {
	return apiCodeOf(err) == APICodeFeeDebtRecordPending
}

// IsAccountPlanFeeMatchAmbiguous reports whether err carries the server's 0548
// code (HTTP 422, more than one account plan fee matches the transaction). Not
// retryable: review the routes and schemes of the account plan fees.
func IsAccountPlanFeeMatchAmbiguous(err error) bool {
	return apiCodeOf(err) == APICodeAccountPlanFeeMatchAmbiguous
}

// IsAccountPlanVersionConflict reports whether err carries the server's 0559
// code (HTTP 409, Midaz 4.7.0 and later: a stale expectedVersion, or another
// version of the plan created concurrently; nothing was written). The category
// stays the one of the 409 (CategoryConflict). Not retried by the SDK: re-read
// the plan, which may already carry this caller's own earlier write, before
// retrying.
func IsAccountPlanVersionConflict(err error) bool {
	return apiCodeOf(err) == APICodeAccountPlanVersionConflict
}

// IsOverdraftLimitBelowUsage reports whether err carries the server's 0173 code
// (HTTP 422, the new overdraft limit is below current usage). Not retryable:
// raise the limit above the current usage or repay before reducing it.
func IsOverdraftLimitBelowUsage(err error) bool {
	return apiCodeOf(err) == APICodeOverdraftLimitBelowUsage
}
