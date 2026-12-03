package errors

// Ledger API error codes introduced in Midaz v4.2 to v4.6 (the *Error.APICode
// field). Values mirror github.com/LerianStudio/midaz/v4/pkg/constant (server
// source of truth, pinned in contract/drift_test.go). Prefer the predicates
// below over hardcoding these strings at call sites.
//
// Retryability note: the SDK classifies these codes by HTTP status only, and
// this file changes none of that. The 503 codes (0542, 0567, 0570) are
// CategoryNetwork and Retryable() is true; the retry round tripper still resends
// a POST, PUT, PATCH or DELETE that carries X-Idempotency, and a keyless POST
// only to a create the ledger dedupes by a hash of the body (the transaction,
// holder and instrument creates; see bodyDedupedCreate in entities). Every
// other keyless write is sent once. The 400, 409 and 422 codes are not
// retryable and the SDK does not resend them with its default retry policy.
const (
	// APICodeBalanceStateUnavailable (0542, HTTP 503): the current state of the
	// balance is temporarily unavailable (balance cache or operation trail could
	// not be read, or Valkey is unreachable or full on a transaction write).
	// Retry shortly.
	APICodeBalanceStateUnavailable = "0542"

	// APICodeDependencyUnavailable (0567, HTTP 503): a required store refused the
	// connection. Nothing reached it, so the request may be retried.
	APICodeDependencyUnavailable = "0567"

	// APICodeTransactionOutcomeUncertain (0570, HTTP 503): the transaction was
	// received, but its outcome could not be confirmed and it MAY HAVE BEEN
	// APPLIED. A resend with the same idempotency key returns the recorded
	// result. Without a key, the SDK may already have resent it on a create the
	// ledger dedupes by body: check the transaction state before the application
	// sends it again.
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

	// APICodeOverdraftLimitBelowUsage (0173, HTTP 422): the new overdraft limit
	// is below the amount currently used. Raise the limit above the current
	// usage or repay the outstanding amount before reducing it.
	APICodeOverdraftLimitBelowUsage = "0173"
)

// IsBalanceStateUnavailable reports whether err carries the server's 0542 code
// (HTTP 503, balance state temporarily unavailable). The caller may retry
// shortly; the SDK resends a write that carries X-Idempotency, or a keyless
// create the ledger dedupes by body.
func IsBalanceStateUnavailable(err error) bool {
	return apiCodeOf(err) == APICodeBalanceStateUnavailable
}

// IsDependencyUnavailable reports whether err carries the server's 0567 code
// (HTTP 503, a required store refused the connection). Nothing was applied, so
// the caller may retry; the SDK resends a write that carries X-Idempotency, or
// a keyless create the ledger dedupes by body.
func IsDependencyUnavailable(err error) bool {
	return apiCodeOf(err) == APICodeDependencyUnavailable
}

// IsTransactionOutcomeUncertain reports whether err carries the server's 0570
// code (HTTP 503, transaction outcome uncertain). The transaction may have been
// applied: a resend with the same idempotency key returns the recorded result.
// Without a key, the SDK may already have resent it on a create the ledger
// dedupes by body, so check the transaction state before the application sends
// it again.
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

// IsOverdraftLimitBelowUsage reports whether err carries the server's 0173 code
// (HTTP 422, the new overdraft limit is below current usage). Not retryable:
// raise the limit above the current usage or repay before reducing it.
func IsOverdraftLimitBelowUsage(err error) bool {
	return apiCodeOf(err) == APICodeOverdraftLimitBelowUsage
}
