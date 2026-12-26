package errors

import "errors"

// Transaction lifecycle / revert business-error API codes.
//
// These are the raw Midaz API error codes (the *Error.APICode field) emitted by
// the server for transaction commit / cancel / revert preconditions, pending
// transaction transition locks and revert idempotency. Values mirror
// github.com/LerianStudio/midaz/v4/pkg/constant (server source of truth).
// Prefer the predicates below over hardcoding these strings at call sites.
const (
	// APICodeParentTransactionIDNotFound (0021): the revert target's parent
	// transaction could not be found.
	APICodeParentTransactionIDNotFound = "0021"

	// APICodeRevertAlreadyExists (0087): the target transaction already has a
	// child reversal transaction. This is the canonical "already reverted"
	// idempotency signal — re-attempting a revert returns this rather than
	// mutating the original (which stays APPROVED).
	APICodeRevertAlreadyExists = "0087"

	// APICodeAlreadyARevert (0088): the target transaction is itself a reversal
	// transaction and therefore cannot be reverted again.
	APICodeAlreadyARevert = "0088"

	// APICodeCannotRevert (0089): the reversal would be empty (nothing to
	// reverse), so the server refuses to create it.
	APICodeCannotRevert = "0089"

	// APICodeAmbiguousRevert (0090): the revert target is ambiguous.
	APICodeAmbiguousRevert = "0090"

	// APICodeParentIDSameID (0091): the supplied parent transaction ID equals
	// the transaction's own ID.
	APICodeParentIDSameID = "0091"

	// APICodeStatusPreconditionFailed (0099): a commit / cancel / revert was
	// attempted against a transaction whose status does not satisfy the
	// precondition (commit/cancel require PENDING; revert requires APPROVED).
	APICodeStatusPreconditionFailed = "0099"

	// APICodeRevertOnlyBidirectional (0165): revert is restricted to
	// bidirectional routes for this transaction.
	APICodeRevertOnlyBidirectional = "0165"

	// APICodePendingTransactionLocked (0486, HTTP 409): a commit or cancel of a
	// pending transaction found it locked by a transition. The code has two
	// meanings: the same transition is still in progress (Error.IdempotencyHeld
	// is true, from Midaz 4.7.0), or the opposite transition holds the lock: it
	// won, or it still runs and may fail (false). Neither value proves the final
	// status. After a transition wins, the second meaning lasts 300 seconds; past
	// that window the same call answers 0099 (IsStatusPreconditionError). Not
	// retryable: Retryable() is false even though the server message says to retry
	// shortly, and the SDK does not resend it with its default retry policy. Do
	// not resend the call because of this code; read the transaction to learn its
	// status. The ledger's PostgreSQL engine takes no such lock on a single-ledger
	// transaction: there the call that lost answers 0099.
	APICodePendingTransactionLocked = "0486"

	// APICodeTransactionAlreadyTransitioned (0511, HTTP 409): the opposite
	// transition was already applied to the pending transaction. The current
	// ledger does not emit this code: it has had no production emitter since
	// Midaz v4.1.0, although the server constant and its 409 mapping still
	// exist. Not retryable; read the transaction to learn its status.
	APICodeTransactionAlreadyTransitioned = "0511"
)

// apiCodeOf returns the raw API error code carried by err, or "" if err is nil
// or carries no *Error. It mirrors the extraction pattern used by the Is*Error
// predicate family.
func apiCodeOf(err error) string {
	if isNilError(err) {
		return ""
	}

	var sdkErr *Error
	if errors.As(err, &sdkErr) && sdkErr != nil {
		return sdkErr.APICode
	}

	return ""
}

// IsRevertAlreadyExistsError reports whether err signals that the target
// transaction has already been reverted (API code 0087) or is itself a reversal
// transaction that cannot be reverted again (0088). This is the idempotency
// signal a revert caller needs: a re-attempt on an already-reverted transaction
// returns one of these codes, and it is the canonical "already done" proof —
// the original transaction's status never changes.
func IsRevertAlreadyExistsError(err error) bool {
	switch apiCodeOf(err) {
	case APICodeRevertAlreadyExists, APICodeAlreadyARevert:
		return true
	default:
		return false
	}
}

// IsStatusPreconditionError reports whether err signals a transaction-status
// precondition failure (API code 0099): a commit or cancel attempted on a
// non-PENDING transaction, or a revert attempted on a non-APPROVED transaction.
func IsStatusPreconditionError(err error) bool {
	return apiCodeOf(err) == APICodeStatusPreconditionFailed
}

// IsCannotRevertError reports whether err signals that a transaction cannot be
// reverted because the reversal would be empty (API code 0089).
func IsCannotRevertError(err error) bool {
	return apiCodeOf(err) == APICodeCannotRevert
}

// IsPendingTransactionLocked reports whether err carries the server's 0486
// code (HTTP 409, the pending transaction is locked by a transition). It
// reports true for both meanings of the code: the same transition still in
// progress, or the opposite transition holding the lock: it won (for 300
// seconds; past that window the call answers 0099), or it still runs and may
// fail. Error.IdempotencyHeld hints at which one.
//
// Not retryable: Retryable() is false even though the server message says to
// retry shortly, and the SDK does not resend it with its default retry policy.
// Do not resend the call because of it; read the transaction to learn its
// status. A 0486 after a resend by the SDK itself may be the caller's own first
// attempt still in flight, so it does not prove the transition did not happen.
//
// IsStatusPreconditionError does not match 0486; combine the two with || to
// cover the opposite transition both inside and past the 300-second window.
// The predicate decides by the code alone, with no check of the HTTP status.
func IsPendingTransactionLocked(err error) bool {
	return apiCodeOf(err) == APICodePendingTransactionLocked
}

// IsTransactionAlreadyTransitioned reports whether err carries the server's
// 0511 code (HTTP 409, the opposite transition was already applied to the
// pending transaction). The current ledger does not emit this code: it has had
// no production emitter since Midaz v4.1.0, so no response of the current
// ledger makes the predicate report true. Not retryable; read the transaction
// to learn its status. The predicate decides by the code alone, with no check
// of the HTTP status.
func IsTransactionAlreadyTransitioned(err error) bool {
	return apiCodeOf(err) == APICodeTransactionAlreadyTransitioned
}
