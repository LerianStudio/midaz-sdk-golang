package errors

import (
	"encoding/json"
	"errors"
	"slices"
)

// Tracer API error codes of Midaz 4.7.0 and later (the *Error.APICode field),
// mirroring github.com/LerianStudio/midaz/v4/pkg/constant. The SDK classifies
// them by HTTP status (only 0640, a 503, is retryable; 0601 is not), except 0642,
// whose Code is CodeChangeRequestOpened, and 0644 and 0645, whose Code is
// CodeStaleChange.
const (
	// APICodeValidationSortArchivedDays (0588, HTTP 422): a validation list sorted
	// by processing_time_ms reaches a day the history archive holds. Sort by
	// created_at or narrow the window.
	APICodeValidationSortArchivedDays = "0588"

	// APICodePolicyNameAlreadyExists (0589, HTTP 409): another policy that is not
	// deleted already holds the policy name. Choose another name.
	APICodePolicyNameAlreadyExists = "0589"

	// APICodePolicyRevisionNotFound (0590, HTTP 404): the policy has no revision
	// with the requested number.
	APICodePolicyRevisionNotFound = "0590"

	// APICodeBindingNotFound (0591, HTTP 404): no binding exists with the given
	// id.
	APICodeBindingNotFound = "0591"

	// APICodeBindingPositionTaken (0592, HTTP 409): another binding of the same
	// policy in the same ledger holds the position. Reorder the bindings first.
	APICodeBindingPositionTaken = "0592"

	// APICodeBindingsAmbiguous (0593, HTTP 422): two bindings of the policy in one
	// ledger have no relative order and can match the same transaction.
	APICodeBindingsAmbiguous = "0593"

	// APICodePolicyLimitVersionConflict (0594, HTTP 422): the publication or
	// revert would leave two published policies on different versions of the same
	// limit.
	APICodePolicyLimitVersionConflict = "0594"

	// APICodeRuleReferencedByPolicy (0595, HTTP 409): a policy pins or lists the
	// rule, so it cannot be deleted. Remove it from that policy's draft; if a
	// published revision pins it, delete that policy first.
	APICodeRuleReferencedByPolicy = "0595"

	// APICodeLimitReferencedByPolicy (0596, HTTP 409): a policy pins or lists the
	// limit, so it cannot be deleted. Remove it from that policy's draft; if a
	// published revision pins it, delete that policy first.
	APICodeLimitReferencedByPolicy = "0596"

	// APICodeInvalidPolicyOrder (0598, HTTP 400): a rule list, limit list or
	// binding order does not name each item exactly once.
	APICodeInvalidPolicyOrder = "0598"

	// APICodeInvalidPolicy (0599, HTTP 400): the policy, revision or binding
	// breaks an invariant of the policy model.
	APICodeInvalidPolicy = "0599"

	// APICodePolicyHasBindings (0600, HTTP 409): bindings still attach the policy
	// to a ledger, so it cannot be deleted. Delete the bindings first.
	APICodePolicyHasBindings = "0600"

	// APICodePolicyWriteConflict (0601, HTTP 409): a concurrent write won and
	// nothing was written, so the same call can be sent again. The SDK does not
	// resend it: the caller decides when.
	APICodePolicyWriteConflict = "0601"

	// APICodeDraftVersionPending (0602, HTTP 409): a draft version is pending, so
	// a content change cannot apply at once. Publish the draft or edit it as a
	// draft.
	APICodeDraftVersionPending = "0602"

	// APICodeDraftVersionMismatch (0603, HTTP 409): the pending draft is not the
	// version the caller reviewed and nothing was published. Review the current
	// draft and send again.
	APICodeDraftVersionMismatch = "0603"

	// APICodePolicyNotFound (0604, HTTP 404): no policy exists with the given id,
	// or it was deleted.
	APICodePolicyNotFound = "0604"

	// APICodeWriteOutcomeUnknown (0605, HTTP 409, ledger and Tracer creates): an
	// earlier request under the same idempotency key may have been applied. Check the resource before
	// sending again, and never under a new key.
	APICodeWriteOutcomeUnknown = "0605"

	// APICodeExpressionLiteral (0606, HTTP 400, rule writes): the rule
	// expression compares scheme, subType or an id with a literal the Tracer
	// never hands a rule, or reads a timestamp without a zone, so nothing was
	// written. A stored rule still loads. A Tracer before Midaz 4.7.0-beta.126
	// does not refuse these expressions and never answers this code.
	APICodeExpressionLiteral = "0606"

	// APICodeLimitResetTimeRequired (0611, HTTP 400): a limit create or edit whose
	// active window crosses midnight UTC was written without a reset time. Midaz
	// 4.8.0 and later.
	APICodeLimitResetTimeRequired = "0611"

	// APICodeLimitTimeZoneInvalid (0612, HTTP 400): a RECEIVED_FUNDS limit without
	// a valid IANA time zone ("Local" is refused), or another type that sends one.
	// Midaz 4.8.0 and later.
	APICodeLimitTimeZoneInvalid = "0612"

	// APICodeReceivedFundsConfigInvalid (0613, HTTP 400): a RECEIVED_FUNDS limit
	// whose receivedFunds block breaks its contract, or another type that sends
	// one. Midaz 4.8.0 and later.
	APICodeReceivedFundsConfigInvalid = "0613"

	// APICodeReceivedFundsLimitAlreadyActive (0614, HTTP 409): activating a
	// RECEIVED_FUNDS limit while the tenant holds another ACTIVE one. Midaz 4.8.0
	// and later.
	APICodeReceivedFundsLimitAlreadyActive = "0614"

	// APICodeLimitSubjectNotAllowed (0615, HTTP 400): account lines sent to a limit
	// that is not RECEIVED_FUNDS. Midaz 4.8.0 and later.
	APICodeLimitSubjectNotAllowed = "0615"

	// APICodeLimitSubjectInvalid (0616, HTTP 400): an account line body that breaks
	// the documented contract. Midaz 4.8.0 and later.
	APICodeLimitSubjectInvalid = "0616"

	// APICodeLimitSubjectEffectiveTooSoon (0617, HTTP 400): a registered
	// destination whose effectiveFrom is less than 24 hours after the write.
	// Midaz 4.8.0 and later.
	APICodeLimitSubjectEffectiveTooSoon = "0617"

	// APICodeLimitCountPerInvalid (0618, HTTP 400): a countPer outside SCOPE,
	// ACCOUNT and COUNTERPARTY, on a limit type that cannot count operations, or
	// with a ceiling that is not a whole number. Needs a Tracer that supports count limits.
	APICodeLimitCountPerInvalid = "0618"

	// APICodeLimitIntervalInvalid (0619, HTTP 400): an INTERVAL limit without
	// countPer or without intervalMinutes from 1 to 10080, or another limit type
	// that sends intervalMinutes. Needs a Tracer that supports count limits.
	APICodeLimitIntervalInvalid = "0619"

	// APICodeApprovalCheckUnavailable (0640, HTTP 503): a configuration write
	// could not be checked against the organization policy and nothing changed.
	APICodeApprovalCheckUnavailable = "0640"

	// APICodeActionNumberPrecision (0641, HTTP 422): a number in a configuration
	// write cannot be hashed for the key touch. Send it with fewer digits.
	APICodeActionNumberPrecision = "0641"

	// APICodeChangeRequestOpened (0642, HTTP 409): the write is under four eyes
	// and did not apply; it is now a change request another person decides. See
	// IsTracerChangeRequestOpened.
	APICodeChangeRequestOpened = "0642"

	// APICodeChangeDecisionRefused (0643, HTTP 403): the caller may not make the
	// change or decide the request.
	APICodeChangeDecisionRefused = "0643"

	// APICodeChangeRequestTargetChanged (0644, HTTP 409): nothing was applied
	// because the target moved: the version, working set, pins or last change of a change
	// request's target, a rule or limit that left DRAFT during a direct edit, or a rule
	// that stopped being ACTIVE during a direct activation.
	APICodeChangeRequestTargetChanged = "0644"

	// APICodeChangeRequestNotPending (0645, HTTP 409): the change request was
	// already decided.
	APICodeChangeRequestNotPending = "0645"

	// APICodePolicyOrganizationConflict (0647, HTTP 422): the policy cannot take the rule
	// or limit because of its organization, or the binding does not name the policy's
	// organization. Nothing was written.
	APICodePolicyOrganizationConflict = "0647"
)

// IsTracerChangeRequestOpened reports whether err carries the server's 0642 code
// (HTTP 409): the configuration write did not apply and waits for approval. Its
// Code is CodeChangeRequestOpened, so errors.Is(err, ErrAlreadyExists) is false.
// models.ChangeRequestFrom reads the request.
func IsTracerChangeRequestOpened(err error) bool {
	return apiCodeOf(err) == APICodeChangeRequestOpened
}

// TracerChangeRequestJSON returns the change request a 0642 refusal carried, as
// the server sent it. It is NOT redacted and names people, so treat it as the
// response of a read; Details never carries it. models.ChangeRequestFrom decodes it.
func TracerChangeRequestJSON(err error) (json.RawMessage, bool) {
	var sdkErr *Error
	if !IsTracerChangeRequestOpened(err) || !errors.As(err, &sdkErr) || len(sdkErr.changeRequest) == 0 {
		return nil, false
	}

	return slices.Clone(sdkErr.changeRequest), true
}

// IsValidationSortArchivedDays reports whether err carries the server's 0588
// code (HTTP 422).
func IsValidationSortArchivedDays(err error) bool {
	return apiCodeOf(err) == APICodeValidationSortArchivedDays
}

// IsPolicyNameAlreadyExists reports whether err carries the server's 0589 code
// (HTTP 409).
func IsPolicyNameAlreadyExists(err error) bool {
	return apiCodeOf(err) == APICodePolicyNameAlreadyExists
}

// IsPolicyRevisionNotFound reports whether err carries the server's 0590 code
// (HTTP 404).
func IsPolicyRevisionNotFound(err error) bool {
	return apiCodeOf(err) == APICodePolicyRevisionNotFound
}

// IsBindingNotFound reports whether err carries the server's 0591 code (HTTP
// 404).
func IsBindingNotFound(err error) bool {
	return apiCodeOf(err) == APICodeBindingNotFound
}

// IsBindingPositionTaken reports whether err carries the server's 0592 code
// (HTTP 409).
func IsBindingPositionTaken(err error) bool {
	return apiCodeOf(err) == APICodeBindingPositionTaken
}

// IsBindingsAmbiguous reports whether err carries the server's 0593 code (HTTP
// 422).
func IsBindingsAmbiguous(err error) bool {
	return apiCodeOf(err) == APICodeBindingsAmbiguous
}

// IsPolicyLimitVersionConflict reports whether err carries the server's 0594
// code (HTTP 422).
func IsPolicyLimitVersionConflict(err error) bool {
	return apiCodeOf(err) == APICodePolicyLimitVersionConflict
}

// IsRuleReferencedByPolicy reports whether err carries the server's 0595 code
// (HTTP 409).
func IsRuleReferencedByPolicy(err error) bool {
	return apiCodeOf(err) == APICodeRuleReferencedByPolicy
}

// IsLimitReferencedByPolicy reports whether err carries the server's 0596 code
// (HTTP 409).
func IsLimitReferencedByPolicy(err error) bool {
	return apiCodeOf(err) == APICodeLimitReferencedByPolicy
}

// IsInvalidPolicyOrder reports whether err carries the server's 0598 code (HTTP
// 400).
func IsInvalidPolicyOrder(err error) bool {
	return apiCodeOf(err) == APICodeInvalidPolicyOrder
}

// IsInvalidPolicy reports whether err carries the server's 0599 code (HTTP
// 400).
func IsInvalidPolicy(err error) bool {
	return apiCodeOf(err) == APICodeInvalidPolicy
}

// IsPolicyHasBindings reports whether err carries the server's 0600 code (HTTP
// 409).
func IsPolicyHasBindings(err error) bool {
	return apiCodeOf(err) == APICodePolicyHasBindings
}

// IsPolicyWriteConflict reports whether err carries the server's 0601 code
// (HTTP 409).
func IsPolicyWriteConflict(err error) bool {
	return apiCodeOf(err) == APICodePolicyWriteConflict
}

// IsDraftVersionPending reports whether err carries the server's 0602 code
// (HTTP 409).
func IsDraftVersionPending(err error) bool {
	return apiCodeOf(err) == APICodeDraftVersionPending
}

// IsDraftVersionMismatch reports whether err carries the server's 0603 code
// (HTTP 409).
func IsDraftVersionMismatch(err error) bool {
	return apiCodeOf(err) == APICodeDraftVersionMismatch
}

// IsWriteOutcomeUnknown reports whether err carries the server's 0605 code
// (HTTP 409). The default retry policy never resends it: check the resource first.
func IsWriteOutcomeUnknown(err error) bool {
	return apiCodeOf(err) == APICodeWriteOutcomeUnknown
}

// IsExpressionLiteral reports whether err carries the server's 0606 code (HTTP
// 400).
func IsExpressionLiteral(err error) bool {
	return apiCodeOf(err) == APICodeExpressionLiteral
}

// IsLimitResetTimeRequired reports whether err carries the server's 0611 code
// (HTTP 400).
func IsLimitResetTimeRequired(err error) bool {
	return apiCodeOf(err) == APICodeLimitResetTimeRequired
}

// IsLimitTimeZoneInvalid reports whether err carries the server's 0612 code
// (HTTP 400).
func IsLimitTimeZoneInvalid(err error) bool {
	return apiCodeOf(err) == APICodeLimitTimeZoneInvalid
}

// IsReceivedFundsConfigInvalid reports whether err carries the server's 0613
// code (HTTP 400).
func IsReceivedFundsConfigInvalid(err error) bool {
	return apiCodeOf(err) == APICodeReceivedFundsConfigInvalid
}

// IsReceivedFundsLimitAlreadyActive reports whether err carries the server's
// 0614 code (HTTP 409).
func IsReceivedFundsLimitAlreadyActive(err error) bool {
	return apiCodeOf(err) == APICodeReceivedFundsLimitAlreadyActive
}

// IsLimitSubjectNotAllowed reports whether err carries the server's 0615 code
// (HTTP 400).
func IsLimitSubjectNotAllowed(err error) bool {
	return apiCodeOf(err) == APICodeLimitSubjectNotAllowed
}

// IsLimitSubjectInvalid reports whether err carries the server's 0616 code
// (HTTP 400).
func IsLimitSubjectInvalid(err error) bool {
	return apiCodeOf(err) == APICodeLimitSubjectInvalid
}

// IsLimitSubjectEffectiveTooSoon reports whether err carries the server's 0617
// code (HTTP 400).
func IsLimitSubjectEffectiveTooSoon(err error) bool {
	return apiCodeOf(err) == APICodeLimitSubjectEffectiveTooSoon
}

// IsLimitCountPerInvalid reports whether err carries the server's 0618 code
// (HTTP 400).
func IsLimitCountPerInvalid(err error) bool {
	return apiCodeOf(err) == APICodeLimitCountPerInvalid
}

// IsLimitIntervalInvalid reports whether err carries the server's 0619 code
// (HTTP 400).
func IsLimitIntervalInvalid(err error) bool {
	return apiCodeOf(err) == APICodeLimitIntervalInvalid
}

// IsPolicyOrganizationConflict reports whether err carries the server's 0647 code
// (HTTP 422).
func IsPolicyOrganizationConflict(err error) bool {
	return apiCodeOf(err) == APICodePolicyOrganizationConflict
}

// IsPolicyNotFound reports whether err carries the server's 0604 code (HTTP
// 404).
func IsPolicyNotFound(err error) bool {
	return apiCodeOf(err) == APICodePolicyNotFound
}
