package errors

// Ledger API error codes with which the ledger refuses a posting: a blocked,
// restricted or closed account, or an accounting route refusal (the
// *Error.APICode field). Values mirror
// github.com/LerianStudio/midaz/v4/pkg/constant (server source of truth, pinned
// in contract/drift_test.go). Prefer the predicates below over hardcoding these
// strings at call sites.
//
// Retryability note: the SDK classifies these codes by HTTP status only, and
// this file changes none of that. A 400 is CategoryValidation, a 404 is
// CategoryNotFound and a 422 is CategoryUnprocessable; none of them is
// retryable and the SDK does not resend them with its default retry policy.
// Sending the same request again gets the same refusal until the account, the
// balance or the route configuration changes.
//
// The predicates decide by the code alone, with no check of the HTTP status.
const (
	// APICodeAccountStatusTransactionRestriction (0024, HTTP 422): the balance
	// of the source or destination account does not permit the movement (its
	// allowSending or allowReceiving permission is off). The server's message
	// speaks of account status, but the server raises the code only from the
	// balance send and receive permission check. Unblocking the account does
	// not resolve it; change the balance permission. Not retryable.
	APICodeAccountStatusTransactionRestriction = "0024"

	// APICodeAccountBlocked (0502, HTTP 422): a source or destination account of
	// the transaction is blocked and cannot transact. The response does not say
	// which leg was refused. Unblock the account; not retryable.
	APICodeAccountBlocked = "0502"

	// APICodeAccountClosed (0519, HTTP 422): an account of the operation is
	// closed. A closed account accepts no further movements, and unblocking it
	// does not reopen it. Not retryable.
	APICodeAccountClosed = "0519"

	// APICodeOverdraftRouteNotConfigured (0492, HTTP 422): route validation is
	// enabled but the accounting route of the overdraft operation defines no
	// overdraft entry for the required direction. Configure it on the operation
	// route; not retryable.
	APICodeOverdraftRouteNotConfigured = "0492"

	// APICodeOperationRouteNotFound (0101, HTTP 404): the operation route does
	// not exist. Also answered by a read, update or delete of an operation route
	// that does not exist. Not retryable.
	APICodeOperationRouteNotFound = "0101"

	// APICodeNoOperationRoutesFound (0102, HTTP 404): no operation routes were
	// found for the search. Not retryable.
	APICodeNoOperationRoutesFound = "0102"

	// APICodeInvalidOperationRouteType (0103, HTTP 400): the operation route
	// type is not source, destination or bidirectional. Not retryable.
	APICodeInvalidOperationRouteType = "0103"

	// APICodeMissingOperationRoutes (0104, HTTP 400): the request does not carry
	// at least one operation route of each type (debit and credit). Not
	// retryable.
	APICodeMissingOperationRoutes = "0104"

	// APICodeTransactionRouteNotFound (0105, HTTP 404): the transaction route
	// does not exist. Answered by a transaction that names it, by a read, update
	// or delete of a transaction route that does not exist, and by a fee
	// configuration that names one. Not retryable.
	APICodeTransactionRouteNotFound = "0105"

	// APICodeNoTransactionRoutesFound (0106, HTTP 404): no transaction routes
	// were found for the search. Not retryable.
	APICodeNoTransactionRoutesFound = "0106"

	// APICodeTransactionRouteNotInformed (0114, HTTP 422): route validation is
	// enabled and the transaction carries no transaction route. Not retryable.
	APICodeTransactionRouteNotInformed = "0114"

	// APICodeInvalidTransactionRouteID (0115, HTTP 400): the transaction route
	// ID is not a valid UUID. Not retryable.
	APICodeInvalidTransactionRouteID = "0115"

	// APICodeAccountingRouteCountMismatch (0116, HTTP 422): the operation count
	// of the transaction does not match the source and destination operation
	// routes of the transaction route. Not retryable.
	APICodeAccountingRouteCountMismatch = "0116"

	// APICodeAccountingRouteNotFound (0117, HTTP 422): an operation route of the
	// transaction was not found in the transaction route. Not retryable.
	APICodeAccountingRouteNotFound = "0117"

	// APICodeDirectionRouteMismatch (0152, HTTP 422): the operation direction is
	// not compatible with the operation type of its route. Not retryable.
	APICodeDirectionRouteMismatch = "0152"

	// APICodeInvalidRouteAction (0155, HTTP 400): the route action is not a
	// valid value. Not retryable.
	APICodeInvalidRouteAction = "0155"

	// APICodeNoRoutesForAction (0157, HTTP 422): the transaction route has no
	// operation routes for the action. Not retryable.
	APICodeNoRoutesForAction = "0157"

	// APICodeTooManyOperationRoutes (0158, HTTP 400): the number of operation
	// routes exceeds the maximum allowed. Not retryable.
	APICodeTooManyOperationRoutes = "0158"
)

// IsAccountBlocked reports whether err carries the server's 0502 code (HTTP
// 422, a source or destination account of the transaction is blocked). The
// code does not say which leg was refused. Not retryable: unblock the account.
// It does not match 0024 (IsAccountTransactionRestricted); combine the two with
// || to treat both as a blocked movement.
func IsAccountBlocked(err error) bool {
	return apiCodeOf(err) == APICodeAccountBlocked
}

// IsAccountTransactionRestricted reports whether err carries the server's 0024
// code (HTTP 422, the balance's send or receive permission refuses the
// movement). Not retryable: unblocking the account does not resolve it; change
// the balance permission.
func IsAccountTransactionRestricted(err error) bool {
	return apiCodeOf(err) == APICodeAccountStatusTransactionRestriction
}

// IsAccountClosed reports whether err carries the server's 0519 code (HTTP 422,
// an account of the operation is closed). Not retryable: a closed account
// accepts no further movements, and unblocking it does not reopen it.
func IsAccountClosed(err error) bool {
	return apiCodeOf(err) == APICodeAccountClosed
}

// IsAccountingRouteRefusal reports whether err carries one of the server's
// accounting route codes in this closed list: 0101, 0102, 0103, 0104, 0105,
// 0106, 0114, 0115, 0116, 0117, 0152, 0155, 0157, 0158 and 0492 (HTTP 400, 404
// or 422). None is retryable. The list is closed: another route code (0150,
// 0255 and the like) does not match, and a route code the server adds later
// matches only once this list includes it.
//
// The predicate decides by the code alone. 0101 and 0105 are also answered by a
// read, update or delete of an operation or transaction route that does not
// exist (and 0105 by a fee configuration that names one), so on such a call it
// reports true as well; the call made tells them apart, and IsNotFoundError
// still reports true for both.
func IsAccountingRouteRefusal(err error) bool {
	switch apiCodeOf(err) {
	case APICodeOperationRouteNotFound, APICodeNoOperationRoutesFound,
		APICodeInvalidOperationRouteType, APICodeMissingOperationRoutes,
		APICodeTransactionRouteNotFound, APICodeNoTransactionRoutesFound,
		APICodeTransactionRouteNotInformed, APICodeInvalidTransactionRouteID,
		APICodeAccountingRouteCountMismatch, APICodeAccountingRouteNotFound,
		APICodeDirectionRouteMismatch, APICodeInvalidRouteAction,
		APICodeNoRoutesForAction, APICodeTooManyOperationRoutes,
		APICodeOverdraftRouteNotConfigured:
		return true
	default:
		return false
	}
}
