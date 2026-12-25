package errors_test

import (
	"fmt"
	"net/http"
	"testing"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type tracerCodeCase struct {
	code     string
	status   int
	category sdkerrors.ErrorCategory
	pred     func(error) bool
}

func tracerCodeCases() []tracerCodeCase {
	return []tracerCodeCase{
		{sdkerrors.APICodeValidationSortArchivedDays, http.StatusUnprocessableEntity, sdkerrors.CategoryUnprocessable, sdkerrors.IsValidationSortArchivedDays},
		{sdkerrors.APICodePolicyNameAlreadyExists, http.StatusConflict, sdkerrors.CategoryConflict, sdkerrors.IsPolicyNameAlreadyExists},
		{sdkerrors.APICodePolicyRevisionNotFound, http.StatusNotFound, sdkerrors.CategoryNotFound, sdkerrors.IsPolicyRevisionNotFound},
		{sdkerrors.APICodeBindingNotFound, http.StatusNotFound, sdkerrors.CategoryNotFound, sdkerrors.IsBindingNotFound},
		{sdkerrors.APICodeBindingPositionTaken, http.StatusConflict, sdkerrors.CategoryConflict, sdkerrors.IsBindingPositionTaken},
		{sdkerrors.APICodeBindingsAmbiguous, http.StatusUnprocessableEntity, sdkerrors.CategoryUnprocessable, sdkerrors.IsBindingsAmbiguous},
		{sdkerrors.APICodePolicyLimitVersionConflict, http.StatusUnprocessableEntity, sdkerrors.CategoryUnprocessable, sdkerrors.IsPolicyLimitVersionConflict},
		{sdkerrors.APICodeRuleReferencedByPolicy, http.StatusConflict, sdkerrors.CategoryConflict, sdkerrors.IsRuleReferencedByPolicy},
		{sdkerrors.APICodeLimitReferencedByPolicy, http.StatusConflict, sdkerrors.CategoryConflict, sdkerrors.IsLimitReferencedByPolicy},
		{sdkerrors.APICodeInvalidPolicyOrder, http.StatusBadRequest, sdkerrors.CategoryValidation, sdkerrors.IsInvalidPolicyOrder},
		{sdkerrors.APICodeInvalidPolicy, http.StatusBadRequest, sdkerrors.CategoryValidation, sdkerrors.IsInvalidPolicy},
		{sdkerrors.APICodePolicyHasBindings, http.StatusConflict, sdkerrors.CategoryConflict, sdkerrors.IsPolicyHasBindings},
		{sdkerrors.APICodePolicyWriteConflict, http.StatusConflict, sdkerrors.CategoryConflict, sdkerrors.IsPolicyWriteConflict},
		{sdkerrors.APICodeDraftVersionPending, http.StatusConflict, sdkerrors.CategoryConflict, sdkerrors.IsDraftVersionPending},
		{sdkerrors.APICodeDraftVersionMismatch, http.StatusConflict, sdkerrors.CategoryConflict, sdkerrors.IsDraftVersionMismatch},
		{sdkerrors.APICodePolicyNotFound, http.StatusNotFound, sdkerrors.CategoryNotFound, sdkerrors.IsPolicyNotFound},
		{sdkerrors.APICodeWriteOutcomeUnknown, http.StatusConflict, sdkerrors.CategoryConflict, sdkerrors.IsWriteOutcomeUnknown},
		{sdkerrors.APICodeExpressionLiteral, http.StatusBadRequest, sdkerrors.CategoryValidation, sdkerrors.IsExpressionLiteral},
		{sdkerrors.APICodeLimitResetTimeRequired, http.StatusBadRequest, sdkerrors.CategoryValidation, sdkerrors.IsLimitResetTimeRequired},
		{sdkerrors.APICodeLimitTimeZoneInvalid, http.StatusBadRequest, sdkerrors.CategoryValidation, sdkerrors.IsLimitTimeZoneInvalid},
		{sdkerrors.APICodeReceivedFundsConfigInvalid, http.StatusBadRequest, sdkerrors.CategoryValidation, sdkerrors.IsReceivedFundsConfigInvalid},
		{sdkerrors.APICodeReceivedFundsLimitAlreadyActive, http.StatusConflict, sdkerrors.CategoryConflict, sdkerrors.IsReceivedFundsLimitAlreadyActive},
		{sdkerrors.APICodeLimitSubjectNotAllowed, http.StatusBadRequest, sdkerrors.CategoryValidation, sdkerrors.IsLimitSubjectNotAllowed},
		{sdkerrors.APICodeLimitSubjectInvalid, http.StatusBadRequest, sdkerrors.CategoryValidation, sdkerrors.IsLimitSubjectInvalid},
		{sdkerrors.APICodeLimitSubjectEffectiveTooSoon, http.StatusBadRequest, sdkerrors.CategoryValidation, sdkerrors.IsLimitSubjectEffectiveTooSoon},
		{sdkerrors.APICodeLimitCountPerInvalid, http.StatusBadRequest, sdkerrors.CategoryValidation, sdkerrors.IsLimitCountPerInvalid},
		{sdkerrors.APICodeLimitIntervalInvalid, http.StatusBadRequest, sdkerrors.CategoryValidation, sdkerrors.IsLimitIntervalInvalid},
		{sdkerrors.APICodePolicyOrganizationConflict, http.StatusUnprocessableEntity, sdkerrors.CategoryUnprocessable, sdkerrors.IsPolicyOrganizationConflict},
	}
}

func tracerCodeErr(c tracerCodeCase) error {
	return sdkerrors.ErrorFromHTTPResponse(c.status, "req-1", "tracer error", c.code, "policy", "p-1")
}

// TestTracerCodesPredicateMatrix checks that each predicate accepts its own
// code and refuses the others, and refuses nil and a code with a prefix.
func TestTracerCodesPredicateMatrix(t *testing.T) {
	cases := tracerCodeCases()

	for _, pc := range cases {
		assert.False(t, pc.pred(nil), pc.code)
		assert.False(t, pc.pred(&sdkerrors.Error{APICode: "TRC-" + pc.code}), pc.code)

		for _, ec := range cases {
			t.Run(fmt.Sprintf("%s on %s", pc.code, ec.code), func(t *testing.T) {
				assert.Equal(t, pc.code == ec.code, pc.pred(tracerCodeErr(ec)))
			})
		}
	}
}

// TestTracerCodesKeepStatusClassification guards that naming these codes
// changes no classification: the category comes from the HTTP status and none
// of them is retryable, 0601 included.
func TestTracerCodesKeepStatusClassification(t *testing.T) {
	for _, c := range tracerCodeCases() {
		t.Run(c.code, func(t *testing.T) {
			var sdkErr *sdkerrors.Error

			require.ErrorAs(t, tracerCodeErr(c), &sdkErr)
			assert.Equal(t, c.category, sdkErr.Category)
			assert.False(t, sdkErr.Retryable())
			assert.Equal(t, c.code, sdkErr.APICode)
		})
	}
}

// TestExpressionLiteralWrapped checks that IsExpressionLiteral reaches the
// 0606 *Error through a %w chain, as the other code predicates do.
func TestExpressionLiteralWrapped(t *testing.T) {
	sdkErr := sdkerrors.ErrorFromHTTPResponse(http.StatusBadRequest, "req-1", "tracer error", sdkerrors.APICodeExpressionLiteral, "rule", "")

	assert.True(t, sdkerrors.IsExpressionLiteral(fmt.Errorf("facade: %w", sdkErr)), "single %%w wrap")
	assert.True(t, sdkerrors.IsExpressionLiteral(fmt.Errorf("outer: %w", fmt.Errorf("facade: %w", sdkErr))), "double %%w wrap")
	assert.True(t, sdkerrors.IsValidationError(fmt.Errorf("facade: %w", sdkErr)))
}

// TestExpressionLiteralRefusesOtherExpressionCodes guards that a server which
// does not emit 0606 is not recognized: the 0340 expression syntax code, and
// a 0605 answered with HTTP 400, the number this refusal carried in unreleased
// Midaz builds before it was renumbered. Both stay validation errors, and
// IsWriteOutcomeUnknown keeps reading the code alone.
func TestExpressionLiteralRefusesOtherExpressionCodes(t *testing.T) {
	cases := []struct {
		name                string
		code                string
		writeOutcomeUnknown bool
	}{
		{name: "0340 expression syntax", code: "0340", writeOutcomeUnknown: false},
		{name: "0605 at HTTP 400", code: sdkerrors.APICodeWriteOutcomeUnknown, writeOutcomeUnknown: true},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := sdkerrors.ErrorFromHTTPResponse(http.StatusBadRequest, "req-1", "tracer error", c.code, "rule", "")

			var sdkErr *sdkerrors.Error

			require.ErrorAs(t, err, &sdkErr)
			assert.False(t, sdkerrors.IsExpressionLiteral(err))
			assert.Equal(t, sdkerrors.CategoryValidation, sdkErr.Category)
			assert.False(t, sdkErr.Retryable())
			assert.True(t, sdkerrors.IsValidationError(err))
			assert.Equal(t, c.writeOutcomeUnknown, sdkerrors.IsWriteOutcomeUnknown(err))
		})
	}
}
