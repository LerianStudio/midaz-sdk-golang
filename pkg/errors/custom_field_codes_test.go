package errors_test

import (
	stderrors "errors"
	"fmt"
	"net/http"
	"testing"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func customFieldErr(status int, code string) error {
	return sdkerrors.ErrorFromHTTPResponse(status, "req-1", "custom field error", code, "customFieldValue", "cf-1")
}

func TestCustomFieldPredicates(t *testing.T) {
	tests := []struct {
		name      string
		code      string
		status    int
		neighbour string
		pred      func(error) bool
	}{
		{name: "0620 key-invalid", code: sdkerrors.APICodeCustomFieldKeyInvalid, status: 422, neighbour: sdkerrors.APICodeCustomFieldKeyReserved, pred: sdkerrors.IsCustomFieldKeyInvalid},
		{name: "0621 key-reserved", code: sdkerrors.APICodeCustomFieldKeyReserved, status: 422, neighbour: sdkerrors.APICodeCustomFieldKeyAlreadyRegistered, pred: sdkerrors.IsCustomFieldKeyReserved},
		{name: "0622 key-already-registered", code: sdkerrors.APICodeCustomFieldKeyAlreadyRegistered, status: 409, neighbour: sdkerrors.APICodeCustomFieldIdentityImmutable, pred: sdkerrors.IsCustomFieldKeyAlreadyRegistered},
		{name: "0623 identity-immutable", code: sdkerrors.APICodeCustomFieldIdentityImmutable, status: 422, neighbour: sdkerrors.APICodeCustomFieldOwnerNotAssignable, pred: sdkerrors.IsCustomFieldIdentityImmutable},
		{name: "0624 owner-not-assignable", code: sdkerrors.APICodeCustomFieldOwnerNotAssignable, status: 422, neighbour: sdkerrors.APICodeCustomFieldDefinitionVersionObsolete, pred: sdkerrors.IsCustomFieldOwnerNotAssignable},
		{name: "0625 definition-version-obsolete", code: sdkerrors.APICodeCustomFieldDefinitionVersionObsolete, status: 409, neighbour: sdkerrors.APICodeCustomFieldCatalogRevisionObsolete, pred: sdkerrors.IsCustomFieldDefinitionVersionObsolete},
		{name: "0626 catalog-revision-obsolete", code: sdkerrors.APICodeCustomFieldCatalogRevisionObsolete, status: 409, neighbour: sdkerrors.APICodeCustomFieldSensitivityLocked, pred: sdkerrors.IsCustomFieldCatalogRevisionObsolete},
		{name: "0627 sensitivity-locked", code: sdkerrors.APICodeCustomFieldSensitivityLocked, status: 409, neighbour: sdkerrors.APICodeCustomFieldRuleIncompatible, pred: sdkerrors.IsCustomFieldSensitivityLocked},
		{name: "0628 rule-incompatible", code: sdkerrors.APICodeCustomFieldRuleIncompatible, status: 409, neighbour: sdkerrors.APICodeCustomFieldRuleVerificationFailed, pred: sdkerrors.IsCustomFieldRuleIncompatible},
		{name: "0629 rule-verification-failed", code: sdkerrors.APICodeCustomFieldRuleVerificationFailed, status: 500, neighbour: sdkerrors.APICodeCustomFieldTypeInvalid, pred: sdkerrors.IsCustomFieldRuleVerificationFailed},
		{name: "0630 type-invalid", code: sdkerrors.APICodeCustomFieldTypeInvalid, status: 422, neighbour: sdkerrors.APICodeCustomFieldPatternInvalid, pred: sdkerrors.IsCustomFieldTypeInvalid},
		{name: "0631 pattern-invalid", code: sdkerrors.APICodeCustomFieldPatternInvalid, status: 422, neighbour: sdkerrors.APICodeCustomFieldOptionsInvalid, pred: sdkerrors.IsCustomFieldPatternInvalid},
		{name: "0632 options-invalid", code: sdkerrors.APICodeCustomFieldOptionsInvalid, status: 422, neighbour: sdkerrors.APICodeCustomFieldWriteStateInvalid, pred: sdkerrors.IsCustomFieldOptionsInvalid},
		{name: "0633 write-state-invalid", code: sdkerrors.APICodeCustomFieldWriteStateInvalid, status: 422, neighbour: sdkerrors.APICodeCustomFieldRequiredLimitExceeded, pred: sdkerrors.IsCustomFieldWriteStateInvalid},
		{name: "0634 required-limit-exceeded", code: sdkerrors.APICodeCustomFieldRequiredLimitExceeded, status: 422, neighbour: sdkerrors.APICodeCustomFieldValueRejected, pred: sdkerrors.IsCustomFieldRequiredLimitExceeded},
		{name: "0635 value-rejected", code: sdkerrors.APICodeCustomFieldValueRejected, status: 422, neighbour: sdkerrors.APICodeCustomFieldMapInvalid, pred: sdkerrors.IsCustomFieldValueRejected},
		{name: "0636 map-invalid", code: sdkerrors.APICodeCustomFieldMapInvalid, status: 422, neighbour: sdkerrors.APICodeCustomFieldWriteConflict, pred: sdkerrors.IsCustomFieldMapInvalid},
		{name: "0637 write-conflict", code: sdkerrors.APICodeCustomFieldWriteConflict, status: 409, neighbour: sdkerrors.APICodeCustomFieldsUnavailable, pred: sdkerrors.IsCustomFieldWriteConflict},
		{name: "0638 unavailable", code: sdkerrors.APICodeCustomFieldsUnavailable, status: 500, neighbour: sdkerrors.APICodeCustomFieldKeyInvalid, pred: sdkerrors.IsCustomFieldsUnavailable},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.True(t, tt.pred(customFieldErr(tt.status, tt.code)), "own code")
			assert.False(t, tt.pred(customFieldErr(tt.status, tt.neighbour)), "neighbouring code")
			assert.False(t, tt.pred(customFieldErr(tt.status, "")), "no code")
			assert.True(t, tt.pred(customFieldErr(http.StatusBadRequest, tt.code)), "reads the code, not the status")
			assert.False(t, tt.pred(nil), "nil")
			assert.False(t, tt.pred(stderrors.New("boom")), "plain error")
		})
	}
}

func TestCustomFieldCodeValues(t *testing.T) {
	want := map[string]string{
		sdkerrors.APICodeCustomFieldKeyInvalid:                "0620",
		sdkerrors.APICodeCustomFieldKeyReserved:               "0621",
		sdkerrors.APICodeCustomFieldKeyAlreadyRegistered:      "0622",
		sdkerrors.APICodeCustomFieldIdentityImmutable:         "0623",
		sdkerrors.APICodeCustomFieldOwnerNotAssignable:        "0624",
		sdkerrors.APICodeCustomFieldDefinitionVersionObsolete: "0625",
		sdkerrors.APICodeCustomFieldCatalogRevisionObsolete:   "0626",
		sdkerrors.APICodeCustomFieldSensitivityLocked:         "0627",
		sdkerrors.APICodeCustomFieldRuleIncompatible:          "0628",
		sdkerrors.APICodeCustomFieldRuleVerificationFailed:    "0629",
		sdkerrors.APICodeCustomFieldTypeInvalid:               "0630",
		sdkerrors.APICodeCustomFieldPatternInvalid:            "0631",
		sdkerrors.APICodeCustomFieldOptionsInvalid:            "0632",
		sdkerrors.APICodeCustomFieldWriteStateInvalid:         "0633",
		sdkerrors.APICodeCustomFieldRequiredLimitExceeded:     "0634",
		sdkerrors.APICodeCustomFieldValueRejected:             "0635",
		sdkerrors.APICodeCustomFieldMapInvalid:                "0636",
		sdkerrors.APICodeCustomFieldWriteConflict:             "0637",
		sdkerrors.APICodeCustomFieldsUnavailable:              "0638",
	}
	for got, code := range want {
		assert.Equal(t, code, got)
	}
}

// TestCustomFieldCodesKeepStatusClassification guards that naming these codes
// changes no classification: the category and Retryable() come from the HTTP
// status alone. The two HTTP 500 codes are internal and retryable.
func TestCustomFieldCodesKeepStatusClassification(t *testing.T) {
	cases := []struct {
		code      string
		status    int
		category  sdkerrors.ErrorCategory
		retryable bool
	}{
		{sdkerrors.APICodeCustomFieldKeyInvalid, 422, sdkerrors.CategoryUnprocessable, false},
		{sdkerrors.APICodeCustomFieldKeyReserved, 422, sdkerrors.CategoryUnprocessable, false},
		{sdkerrors.APICodeCustomFieldKeyAlreadyRegistered, 409, sdkerrors.CategoryConflict, false},
		{sdkerrors.APICodeCustomFieldIdentityImmutable, 422, sdkerrors.CategoryUnprocessable, false},
		{sdkerrors.APICodeCustomFieldOwnerNotAssignable, 422, sdkerrors.CategoryUnprocessable, false},
		{sdkerrors.APICodeCustomFieldDefinitionVersionObsolete, 409, sdkerrors.CategoryConflict, false},
		{sdkerrors.APICodeCustomFieldCatalogRevisionObsolete, 409, sdkerrors.CategoryConflict, false},
		{sdkerrors.APICodeCustomFieldSensitivityLocked, 409, sdkerrors.CategoryConflict, false},
		{sdkerrors.APICodeCustomFieldRuleIncompatible, 409, sdkerrors.CategoryConflict, false},
		{sdkerrors.APICodeCustomFieldRuleVerificationFailed, 500, sdkerrors.CategoryInternal, true},
		{sdkerrors.APICodeCustomFieldTypeInvalid, 422, sdkerrors.CategoryUnprocessable, false},
		{sdkerrors.APICodeCustomFieldPatternInvalid, 422, sdkerrors.CategoryUnprocessable, false},
		{sdkerrors.APICodeCustomFieldOptionsInvalid, 422, sdkerrors.CategoryUnprocessable, false},
		{sdkerrors.APICodeCustomFieldWriteStateInvalid, 422, sdkerrors.CategoryUnprocessable, false},
		{sdkerrors.APICodeCustomFieldRequiredLimitExceeded, 422, sdkerrors.CategoryUnprocessable, false},
		{sdkerrors.APICodeCustomFieldValueRejected, 422, sdkerrors.CategoryUnprocessable, false},
		{sdkerrors.APICodeCustomFieldMapInvalid, 422, sdkerrors.CategoryUnprocessable, false},
		{sdkerrors.APICodeCustomFieldWriteConflict, 409, sdkerrors.CategoryConflict, false},
		{sdkerrors.APICodeCustomFieldsUnavailable, 500, sdkerrors.CategoryInternal, true},
	}

	for _, c := range cases {
		t.Run(c.code, func(t *testing.T) {
			var sdkErr *sdkerrors.Error

			require.ErrorAs(t, customFieldErr(c.status, c.code), &sdkErr)
			assert.Equal(t, c.category, sdkErr.Category)
			assert.Equal(t, c.retryable, sdkErr.Retryable())
			assert.Equal(t, c.code, sdkErr.APICode)
			assert.Equal(t, c.status, sdkErr.StatusCode)
		})
	}
}

// TestCustomFieldPredicateWrapped checks that a predicate reaches the *Error
// through a %w chain, as the other code predicates do.
func TestCustomFieldPredicateWrapped(t *testing.T) {
	err := customFieldErr(http.StatusConflict, sdkerrors.APICodeCustomFieldWriteConflict)

	assert.True(t, sdkerrors.IsCustomFieldWriteConflict(fmt.Errorf("facade: %w", err)), "single %%w wrap")
	assert.True(t, sdkerrors.IsCustomFieldWriteConflict(fmt.Errorf("outer: %w", fmt.Errorf("facade: %w", err))), "double %%w wrap")
}
