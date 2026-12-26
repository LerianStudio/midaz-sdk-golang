package errors

// CRM custom field business-error API codes.
//
// These are the raw Midaz API error codes (the *Error.APICode field) emitted by
// the CRM custom field routes: the definition routes of
// V2.CustomFieldDefinitions, and the holder and instrument routes that read or
// write custom field values (0620, 0621, 0625, 0635 to 0638 and, on a create,
// 0626 also come from the holder and instrument writes that carry customFields;
// a write without them can answer 0637, and a create also 0626 or 0635). Midaz
// v4.9.0-beta.17 and later serve them. Values mirror
// github.com/LerianStudio/midaz/v4/pkg/constant (server source of truth).
// Prefer the predicates below over hardcoding these strings at call sites.
//
// Retryability note: the SDK classifies these codes by HTTP status only, and
// this file changes none of that. The 409 and 422 codes are not retryable and
// the SDK does not resend them with its default retry policy. 0629 and 0638 are
// HTTP 500, so the SDK classifies them as CategoryInternal and Retryable() is
// true; the retry round tripper resends a read that answers them, and a write
// only when it carries X-Idempotency or is a holder or instrument create the
// ledger dedupes by a hash of the body. The definition writes (Create, Update
// and Validate of V2.CustomFieldDefinitions) are sent once. The server keeps
// answering 0638 until the installation changes, so check
// IsCustomFieldsUnavailable before retrying in application code.
const (
	// APICodeCustomFieldKeyInvalid (0620, HTTP 422): the key breaks the key
	// syntax.
	APICodeCustomFieldKeyInvalid = "0620"

	// APICodeCustomFieldKeyReserved (0621, HTTP 422): the key is on the reserved-
	// name list.
	APICodeCustomFieldKeyReserved = "0621"

	// APICodeCustomFieldKeyAlreadyRegistered (0622, HTTP 409): a definition with
	// this key already exists in the organization and entity, whoever owns it.
	APICodeCustomFieldKeyAlreadyRegistered = "0622"

	// APICodeCustomFieldIdentityImmutable (0623, HTTP 422): an update touched the
	// key, the type or another member that cannot change.
	APICodeCustomFieldIdentityImmutable = "0623"

	// APICodeCustomFieldOwnerNotAssignable (0624, HTTP 422): the request body
	// names the owner. The owner is the authenticated identity.
	APICodeCustomFieldOwnerNotAssignable = "0624"

	// APICodeCustomFieldDefinitionVersionObsolete (0625, HTTP 409): an edit was
	// made against a stale expectedVersion, or the definition changed during a
	// holder or instrument write.
	APICodeCustomFieldDefinitionVersionObsolete = "0625"

	// APICodeCustomFieldCatalogRevisionObsolete (0626, HTTP 409): a publication,
	// or a holder or instrument write, was made against a catalog revision that is
	// no longer the current one.
	APICodeCustomFieldCatalogRevisionObsolete = "0626"

	// APICodeCustomFieldSensitivityLocked (0627, HTTP 409): the sensitivity cannot
	// change because a value was already stored under the definition.
	APICodeCustomFieldSensitivityLocked = "0627"

	// APICodeCustomFieldRuleIncompatible (0628, HTTP 409): the rule would break a
	// current value of an active record. The error names the definition key.
	APICodeCustomFieldRuleIncompatible = "0628"

	// APICodeCustomFieldRuleVerificationFailed (0629, HTTP 500): the server could
	// not read or decrypt the current values to check a rule. Nothing was
	// published and nothing is exposed.
	APICodeCustomFieldRuleVerificationFailed = "0629"

	// APICodeCustomFieldTypeInvalid (0630, HTTP 422): the type is not one of the
	// five supported types.
	APICodeCustomFieldTypeInvalid = "0630"

	// APICodeCustomFieldPatternInvalid (0631, HTTP 422): the server cannot accept
	// the pattern. The error carries the reason, never the pattern or a sample.
	APICodeCustomFieldPatternInvalid = "0631"

	// APICodeCustomFieldOptionsInvalid (0632, HTTP 422): the server cannot accept
	// the enum options. The error carries the reason.
	APICodeCustomFieldOptionsInvalid = "0632"

	// APICodeCustomFieldWriteStateInvalid (0633, HTTP 422): the write state is
	// neither writable nor read-only.
	APICodeCustomFieldWriteStateInvalid = "0633"

	// APICodeCustomFieldRequiredLimitExceeded (0634, HTTP 422): the catalog has
	// more writable required definitions than one create request can carry (more
	// than 100).
	APICodeCustomFieldRequiredLimitExceeded = "0634"

	// APICodeCustomFieldValueRejected (0635, HTTP 422): the whole write is refused
	// because of one key. The error names the key and a reason, never the
	// submitted value. V2.Composition.CreateHolderAccount returns 0625, 0626,
	// 0635 or 0637 in InstrumentError.Reason of a success: the account is open, so
	// create the instrument with V2.Instruments.Create and never resend the
	// composition. The same X-Idempotency key repeats that partial answer only
	// within its X-TTL.
	APICodeCustomFieldValueRejected = "0635"

	// APICodeCustomFieldMapInvalid (0636, HTTP 422): the customFields map is null,
	// malformed or too large. The error carries the reason.
	APICodeCustomFieldMapInvalid = "0636"

	// APICodeCustomFieldWriteConflict (0637, HTTP 409): the write lost a race with
	// a concurrent change to the record, its values or the definition state.
	// Nothing was written, and the same request can be sent again, except on the
	// composition create (see APICodeCustomFieldValueRejected).
	APICodeCustomFieldWriteConflict = "0637"

	// APICodeCustomFieldsUnavailable (0638, HTTP 500): the request needs dynamic
	// custom fields on an installation that cannot run them (for example, a
	// MongoDB without transactions). The server keeps answering it until the
	// installation changes.
	APICodeCustomFieldsUnavailable = "0638"
)

// IsCustomFieldKeyInvalid reports whether err carries the server's 0620 code
// (HTTP 422).
func IsCustomFieldKeyInvalid(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldKeyInvalid
}

// IsCustomFieldKeyReserved reports whether err carries the server's 0621 code
// (HTTP 422).
func IsCustomFieldKeyReserved(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldKeyReserved
}

// IsCustomFieldKeyAlreadyRegistered reports whether err carries the server's
// 0622 code (HTTP 409).
func IsCustomFieldKeyAlreadyRegistered(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldKeyAlreadyRegistered
}

// IsCustomFieldIdentityImmutable reports whether err carries the server's 0623
// code (HTTP 422).
func IsCustomFieldIdentityImmutable(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldIdentityImmutable
}

// IsCustomFieldOwnerNotAssignable reports whether err carries the server's 0624
// code (HTTP 422).
func IsCustomFieldOwnerNotAssignable(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldOwnerNotAssignable
}

// IsCustomFieldDefinitionVersionObsolete reports whether err carries the
// server's 0625 code (HTTP 409).
func IsCustomFieldDefinitionVersionObsolete(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldDefinitionVersionObsolete
}

// IsCustomFieldCatalogRevisionObsolete reports whether err carries the server's
// 0626 code (HTTP 409).
func IsCustomFieldCatalogRevisionObsolete(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldCatalogRevisionObsolete
}

// IsCustomFieldSensitivityLocked reports whether err carries the server's 0627
// code (HTTP 409).
func IsCustomFieldSensitivityLocked(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldSensitivityLocked
}

// IsCustomFieldRuleIncompatible reports whether err carries the server's 0628
// code (HTTP 409).
func IsCustomFieldRuleIncompatible(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldRuleIncompatible
}

// IsCustomFieldRuleVerificationFailed reports whether err carries the server's
// 0629 code (HTTP 500).
func IsCustomFieldRuleVerificationFailed(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldRuleVerificationFailed
}

// IsCustomFieldTypeInvalid reports whether err carries the server's 0630 code
// (HTTP 422).
func IsCustomFieldTypeInvalid(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldTypeInvalid
}

// IsCustomFieldPatternInvalid reports whether err carries the server's 0631
// code (HTTP 422).
func IsCustomFieldPatternInvalid(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldPatternInvalid
}

// IsCustomFieldOptionsInvalid reports whether err carries the server's 0632
// code (HTTP 422).
func IsCustomFieldOptionsInvalid(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldOptionsInvalid
}

// IsCustomFieldWriteStateInvalid reports whether err carries the server's 0633
// code (HTTP 422).
func IsCustomFieldWriteStateInvalid(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldWriteStateInvalid
}

// IsCustomFieldRequiredLimitExceeded reports whether err carries the server's
// 0634 code (HTTP 422).
func IsCustomFieldRequiredLimitExceeded(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldRequiredLimitExceeded
}

// IsCustomFieldValueRejected reports whether err carries the server's 0635 code
// (HTTP 422).
func IsCustomFieldValueRejected(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldValueRejected
}

// IsCustomFieldMapInvalid reports whether err carries the server's 0636 code
// (HTTP 422).
func IsCustomFieldMapInvalid(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldMapInvalid
}

// IsCustomFieldWriteConflict reports whether err carries the server's 0637 code
// (HTTP 409).
func IsCustomFieldWriteConflict(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldWriteConflict
}

// IsCustomFieldsUnavailable reports whether err carries the server's 0638 code
// (HTTP 500).
func IsCustomFieldsUnavailable(err error) bool {
	return apiCodeOf(err) == APICodeCustomFieldsUnavailable
}
