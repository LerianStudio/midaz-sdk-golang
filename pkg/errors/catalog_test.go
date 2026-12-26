package errors

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCatalogCodePredicates(t *testing.T) {
	cases := []struct {
		name    string
		apiCode string
		pred    func(error) bool
		want    bool
	}{
		{"transaction-control match", "0610", IsTransactionControlNotSupported, true},
		{"transaction-control miss", "0490", IsTransactionControlNotSupported, false},
		{"metadata-index-unique match", "0639", IsMetadataIndexUniqueNotSupported, true},
		{"metadata-index-unique miss", "0610", IsMetadataIndexUniqueNotSupported, false},
		{"alias-move-source match", "0607", IsRouteAliasMoveSourceMismatch, true},
		{"alias-move-source miss", "0608", IsRouteAliasMoveSourceMismatch, false},
		{"alias-move-roles match", "0608", IsRouteAliasMoveRolesMismatch, true},
		{"alias-move-roles miss", "0607", IsRouteAliasMoveRolesMismatch, false},
		{"skip-not-permitted match", "0490", IsSkipNotPermitted, true},
		{"skip-not-permitted miss", "0491", IsSkipNotPermitted, false},
		{"reservation-denied usage limit 0177", "0177", IsTransactionReservationDenied, true},
		{"reservation-denied review 0531", "0531", IsTransactionReservationDenied, true},
		{"reservation-denied rejected 0532", "0532", IsTransactionReservationDenied, true},
		{"reservation-denied rule denied 0535", "0535", IsTransactionReservationDenied, true},
		{"reservation-denied miss (unavailable 0178)", "0178", IsTransactionReservationDenied, false},
		{"reservation-denied miss (unavailable 0536)", "0536", IsTransactionReservationDenied, false},
		{"reservation-denied miss (fee 0200)", "0200", IsTransactionReservationDenied, false},
		{"holder-required match", "0491", IsHolderRequired, true},
		{"holder-required miss", "0490", IsHolderRequired, false},
		{"holder-not-found match", "CRM-0006", IsHolderNotFound, true},
		{"holder-not-found miss (unmodifiable 0006)", "0006", IsHolderNotFound, false},
		{"fee low bound 0179", "0179", IsFeeError, true},
		{"fee high bound 0233", "0233", IsFeeError, true},
		{"fee mid 0186", "0186", IsFeeError, true},
		{"fee below range 0178", "0178", IsFeeError, false},
		{"fee above range 0234", "0234", IsFeeError, false},
		{"fee prefixed wire form", "LEDGER-0200", IsFeeError, true},
		{"fee non-numeric code", "CRM-0006", IsFeeError, false},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, c.pred(&Error{APICode: c.apiCode}))
		})
	}
}

func TestCatalogPredicatesNilSafe(t *testing.T) {
	for _, pred := range []func(error) bool{
		IsSkipNotPermitted, IsRouteAliasMoveSourceMismatch, IsRouteAliasMoveRolesMismatch, IsTransactionControlNotSupported, IsMetadataIndexUniqueNotSupported, IsTransactionReservationDenied, IsHolderRequired, IsHolderNotFound, IsFeeError,
		IsFeatureNotAvailable,
		IsCustomFieldKeyInvalid,
		IsCustomFieldKeyReserved,
		IsCustomFieldKeyAlreadyRegistered,
		IsCustomFieldIdentityImmutable,
		IsCustomFieldOwnerNotAssignable,
		IsCustomFieldDefinitionVersionObsolete,
		IsCustomFieldCatalogRevisionObsolete,
		IsCustomFieldSensitivityLocked,
		IsCustomFieldRuleIncompatible,
		IsCustomFieldRuleVerificationFailed,
		IsCustomFieldTypeInvalid,
		IsCustomFieldPatternInvalid,
		IsCustomFieldOptionsInvalid,
		IsCustomFieldWriteStateInvalid,
		IsCustomFieldRequiredLimitExceeded,
		IsCustomFieldValueRejected,
		IsCustomFieldMapInvalid,
		IsCustomFieldWriteConflict,
		IsCustomFieldsUnavailable,
	} {
		assert.False(t, pred(nil))
	}
}

// TestFeatureNotAvailableDistinctFromNotFound is the money-path-adjacent
// guard: the encryption legacy-mode 404 must be recognizable via
// IsFeatureNotAvailable WITHOUT a generic NotFound satisfying it.
func TestFeatureNotAvailableDistinctFromNotFound(t *testing.T) {
	generic := &Error{Category: CategoryNotFound, StatusCode: 404}
	require.True(t, IsNotFoundError(generic))
	assert.False(t, IsFeatureNotAvailable(generic),
		"a generic NotFound must NOT be classified FeatureNotAvailable")

	tagged := MarkFeatureNotAvailable(generic)
	assert.True(t, IsFeatureNotAvailable(tagged),
		"a tagged legacy-mode 404 must be FeatureNotAvailable")
	assert.True(t, IsNotFoundError(tagged),
		"the tagged 404 must still be NotFound (underlying *Error preserved via errors.As)")

	// MarkFeatureNotAvailable is a no-op on non-NotFound and on nil.
	nonNF := &Error{Category: CategoryValidation, StatusCode: 422}
	assert.False(t, IsFeatureNotAvailable(MarkFeatureNotAvailable(nonNF)))
	assert.NoError(t, MarkFeatureNotAvailable(nil))
}
