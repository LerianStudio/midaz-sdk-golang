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

// errWithAPICode builds a realistic *Error carrying the given raw API code,
// going through the HTTP-response constructor production uses.
func errWithAPICode(apiCode string) error {
	return sdkerrors.ErrorFromHTTPResponse(http.StatusConflict, "req-1", "lifecycle error", apiCode, "transaction", "tx-1")
}

func TestIsRevertAlreadyExistsError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil error", err: nil, want: false},
		{name: "0087 revert already exists", err: errWithAPICode(sdkerrors.APICodeRevertAlreadyExists), want: true},
		{name: "0088 already a revert", err: errWithAPICode(sdkerrors.APICodeAlreadyARevert), want: true},
		{name: "0099 status precondition", err: errWithAPICode(sdkerrors.APICodeStatusPreconditionFailed), want: false},
		{name: "0089 cannot revert", err: errWithAPICode(sdkerrors.APICodeCannotRevert), want: false},
		{name: "0486 pending transaction locked", err: errWithAPICode(sdkerrors.APICodePendingTransactionLocked), want: false},
		{name: "0511 transaction already transitioned", err: errWithAPICode(sdkerrors.APICodeTransactionAlreadyTransitioned), want: false},
		{name: "unrelated api code", err: errWithAPICode("0042"), want: false},
		{name: "no api code", err: errWithAPICode(""), want: false},
		{name: "plain error", err: stderrors.New("boom"), want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, sdkerrors.IsRevertAlreadyExistsError(tt.err))
		})
	}
}

func TestIsStatusPreconditionError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil error", err: nil, want: false},
		{name: "0099 status precondition", err: errWithAPICode(sdkerrors.APICodeStatusPreconditionFailed), want: true},
		{name: "0087 revert already exists", err: errWithAPICode(sdkerrors.APICodeRevertAlreadyExists), want: false},
		{name: "0486 pending transaction locked", err: errWithAPICode(sdkerrors.APICodePendingTransactionLocked), want: false},
		{name: "0511 transaction already transitioned", err: errWithAPICode(sdkerrors.APICodeTransactionAlreadyTransitioned), want: false},
		{name: "plain error", err: stderrors.New("boom"), want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, sdkerrors.IsStatusPreconditionError(tt.err))
		})
	}
}

func TestIsCannotRevertError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil error", err: nil, want: false},
		{name: "0089 cannot revert", err: errWithAPICode(sdkerrors.APICodeCannotRevert), want: true},
		{name: "0087 revert already exists", err: errWithAPICode(sdkerrors.APICodeRevertAlreadyExists), want: false},
		{name: "0486 pending transaction locked", err: errWithAPICode(sdkerrors.APICodePendingTransactionLocked), want: false},
		{name: "0511 transaction already transitioned", err: errWithAPICode(sdkerrors.APICodeTransactionAlreadyTransitioned), want: false},
		{name: "plain error", err: stderrors.New("boom"), want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, sdkerrors.IsCannotRevertError(tt.err))
		})
	}
}

// TestLifecycleAPICodeConstants pins the constant string values to the server
// contract (github.com/LerianStudio/midaz/v4/pkg/constant). If the server set
// drifts, this guards against silent divergence.
func TestLifecycleAPICodeConstants(t *testing.T) {
	assert.Equal(t, "0021", sdkerrors.APICodeParentTransactionIDNotFound)
	assert.Equal(t, "0087", sdkerrors.APICodeRevertAlreadyExists)
	assert.Equal(t, "0088", sdkerrors.APICodeAlreadyARevert)
	assert.Equal(t, "0089", sdkerrors.APICodeCannotRevert)
	assert.Equal(t, "0090", sdkerrors.APICodeAmbiguousRevert)
	assert.Equal(t, "0091", sdkerrors.APICodeParentIDSameID)
	assert.Equal(t, "0099", sdkerrors.APICodeStatusPreconditionFailed)
	assert.Equal(t, "0165", sdkerrors.APICodeRevertOnlyBidirectional)
	assert.Equal(t, "0486", sdkerrors.APICodePendingTransactionLocked)
	assert.Equal(t, "0511", sdkerrors.APICodeTransactionAlreadyTransitioned)
}

func TestIsPendingTransactionLocked(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "0486 pending transaction locked", err: errWithAPICode(sdkerrors.APICodePendingTransactionLocked), want: true},
		{name: "0486 decoded with its literal value", err: ledgerCodeErr(http.StatusConflict, "0486"), want: true},
		{name: "0099 status precondition", err: errWithAPICode(sdkerrors.APICodeStatusPreconditionFailed), want: false},
		{name: "0511 transaction already transitioned", err: errWithAPICode(sdkerrors.APICodeTransactionAlreadyTransitioned), want: false},
		{name: "0087 revert already exists", err: errWithAPICode(sdkerrors.APICodeRevertAlreadyExists), want: false},
		{name: "0084 idempotency", err: errWithAPICode("0084"), want: false},
		{name: "unrelated api code", err: errWithAPICode("0042"), want: false},
		{name: "no api code", err: errWithAPICode(""), want: false},
		{name: "nil error", err: nil, want: false},
		{name: "plain error", err: stderrors.New("boom"), want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, sdkerrors.IsPendingTransactionLocked(tt.err))
		})
	}
}

// TestIsPendingTransactionLockedMeaningsIndistinguishable pins a documented
// limitation: 0486 has two meanings on the server (the same transition still
// in progress, or the opposite transition that already won), told apart only
// by the X-Idempotency-Held response header. *Error cannot carry the response
// header, so any two 0486 errors are indistinguishable to the predicates: both
// report true from IsPendingTransactionLocked and every lifecycle predicate
// answers them alike. Revisit this test if *Error ever gains headers.
func TestIsPendingTransactionLockedMeaningsIndistinguishable(t *testing.T) {
	first := sdkerrors.ErrorFromHTTPResponse(http.StatusConflict, "req-1",
		"pending transaction locked, retry shortly", sdkerrors.APICodePendingTransactionLocked, "transaction", "tx-1")
	second := sdkerrors.ErrorFromHTTPResponse(http.StatusConflict, "req-2",
		"pending transaction locked, retry shortly", sdkerrors.APICodePendingTransactionLocked, "transaction", "tx-2")

	assert.True(t, sdkerrors.IsPendingTransactionLocked(first))
	assert.True(t, sdkerrors.IsPendingTransactionLocked(second))

	predicates := map[string]func(error) bool{
		"IsStatusPreconditionError":  sdkerrors.IsStatusPreconditionError,
		"IsRevertAlreadyExistsError": sdkerrors.IsRevertAlreadyExistsError,
		"IsCannotRevertError":        sdkerrors.IsCannotRevertError,
	}

	for _, p := range lifecycleTransitionPredicates() {
		predicates[p.name] = p.pred
	}

	for name, pred := range predicates {
		assert.Equal(t, pred(first), pred(second), name)
	}
}

func TestIsTransactionAlreadyTransitioned(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "0511 transaction already transitioned", err: errWithAPICode(sdkerrors.APICodeTransactionAlreadyTransitioned), want: true},
		{name: "0511 decoded with its literal value", err: ledgerCodeErr(http.StatusConflict, "0511"), want: true},
		{name: "0099 status precondition", err: errWithAPICode(sdkerrors.APICodeStatusPreconditionFailed), want: false},
		{name: "0486 pending transaction locked", err: errWithAPICode(sdkerrors.APICodePendingTransactionLocked), want: false},
		{name: "0087 revert already exists", err: errWithAPICode(sdkerrors.APICodeRevertAlreadyExists), want: false},
		{name: "0084 idempotency", err: errWithAPICode("0084"), want: false},
		{name: "unrelated api code", err: errWithAPICode("0042"), want: false},
		{name: "no api code", err: errWithAPICode(""), want: false},
		{name: "nil error", err: nil, want: false},
		{name: "plain error", err: stderrors.New("boom"), want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, sdkerrors.IsTransactionAlreadyTransitioned(tt.err))
		})
	}
}

// lifecycleTransitionCodeCase pairs one of the transition codes catalogued in
// lifecycle_codes.go with the HTTP status the server v4.6.0 maps it to, and a
// hand-written membership row: which of the two transition predicates must
// match it.
type lifecycleTransitionCodeCase struct {
	name         string
	code         string
	status       int
	locked       bool
	transitioned bool
}

func lifecycleTransitionCodeCases() []lifecycleTransitionCodeCase {
	return []lifecycleTransitionCodeCase{
		{"0486 pending transaction locked", sdkerrors.APICodePendingTransactionLocked, http.StatusConflict, true, false},
		{"0511 transaction already transitioned", sdkerrors.APICodeTransactionAlreadyTransitioned, http.StatusConflict, false, true},
	}
}

// lifecycleTransitionPredicate names one of the two transition predicates and
// reads its expected answer from a case's membership row.
type lifecycleTransitionPredicate struct {
	name string
	pred func(error) bool
	want func(lifecycleTransitionCodeCase) bool
}

func lifecycleTransitionPredicates() []lifecycleTransitionPredicate {
	return []lifecycleTransitionPredicate{
		{"IsPendingTransactionLocked", sdkerrors.IsPendingTransactionLocked, func(c lifecycleTransitionCodeCase) bool { return c.locked }},
		{"IsTransactionAlreadyTransitioned", sdkerrors.IsTransactionAlreadyTransitioned, func(c lifecycleTransitionCodeCase) bool { return c.transitioned }},
	}
}

// TestLifecycleTransitionCodesRejectForeignInput checks that no transition
// predicate matches an input without its exact code, and that none panics on
// nil.
func TestLifecycleTransitionCodesRejectForeignInput(t *testing.T) {
	inputs := []struct {
		name string
		err  error
	}{
		{"nil", nil},
		{"typed nil *Error", (*sdkerrors.Error)(nil)},
		{"stdlib error 0486", stderrors.New("0486")},
		{"stdlib error 0511", stderrors.New("0511")},
		{"sdk error without api code", &sdkerrors.Error{Category: sdkerrors.CategoryConflict}},
		{"decoded error without api code", ledgerCodeErr(http.StatusConflict, "")},
		{"service prefix TRN-0486", &sdkerrors.Error{APICode: "TRN-0486"}},
		{"service prefix TRN-0511", &sdkerrors.Error{APICode: "TRN-0511"}},
		{"leading space 0486", &sdkerrors.Error{APICode: " 0486"}},
		{"trailing space 0486", &sdkerrors.Error{APICode: "0486 "}},
		{"leading space 0511", &sdkerrors.Error{APICode: " 0511"}},
		{"trailing space 0511", &sdkerrors.Error{APICode: "0511 "}},
		{"decoded leading space 0486", ledgerCodeErr(http.StatusConflict, " 0486")},
		{"decoded trailing space 0511", ledgerCodeErr(http.StatusConflict, "0511 ")},
		{"status precondition 0099", ledgerCodeErr(http.StatusConflict, sdkerrors.APICodeStatusPreconditionFailed)},
		{"idempotency 0084", ledgerCodeErr(http.StatusConflict, "0084")},
	}

	for _, p := range lifecycleTransitionPredicates() {
		for _, in := range inputs {
			t.Run(fmt.Sprintf("%s refuses %s", p.name, in.name), func(t *testing.T) {
				assert.NotPanics(t, func() {
					assert.False(t, p.pred(in.err))
				})
			})
		}
	}
}

// TestLifecycleTransitionCodesWrapped checks that a transition predicate
// reaches the *Error through a %w chain and through errors.Join, as the other
// code predicates do (errors.As finds the first *Error in the tree).
func TestLifecycleTransitionCodesWrapped(t *testing.T) {
	for _, c := range lifecycleTransitionCodeCases() {
		for _, p := range lifecycleTransitionPredicates() {
			if !p.want(c) {
				continue
			}

			t.Run(fmt.Sprintf("%s on %s", p.name, c.name), func(t *testing.T) {
				sdkErr := ledgerCodeErr(c.status, c.code)

				assert.True(t, p.pred(fmt.Errorf("facade: %w", sdkErr)), "single wrap")
				assert.True(t, p.pred(fmt.Errorf("outer: %w", fmt.Errorf("facade: %w", sdkErr))), "double wrap")
				assert.True(t, p.pred(stderrors.Join(stderrors.New("context"), sdkErr)), "errors.Join after a plain error")
			})
		}
	}
}

// TestLifecycleCodesPreserveClassification guards that naming 0486 and 0511
// changes no classification: the category, ErrorCode and Retryable() come from
// the 409 status alone, both stay non-retryable and IsConflictError reports
// true, and every other code predicate answers false, as it did before these
// codes were named.
func TestLifecycleCodesPreserveClassification(t *testing.T) {
	// Every code predicate other than the two transition predicates; none of
	// them matched 0486 or 0511 before these codes were named. A new
	// code-based predicate in pkg/errors must be appended to this list.
	neighbours := []struct {
		name string
		pred func(error) bool
	}{
		{"IsRevertAlreadyExistsError", sdkerrors.IsRevertAlreadyExistsError},
		{"IsStatusPreconditionError", sdkerrors.IsStatusPreconditionError},
		{"IsCannotRevertError", sdkerrors.IsCannotRevertError},
		{"IsIdempotencyError", sdkerrors.IsIdempotencyError},
		{"IsInsufficientBalanceError", sdkerrors.IsInsufficientBalanceError},
		{"IsAccountEligibilityError", sdkerrors.IsAccountEligibilityError},
		{"IsAssetMismatchError", sdkerrors.IsAssetMismatchError},
		{"IsSkipNotPermitted", sdkerrors.IsSkipNotPermitted},
		{"IsTransactionControlNotSupported", sdkerrors.IsTransactionControlNotSupported},
		{"IsMetadataIndexUniqueNotSupported", sdkerrors.IsMetadataIndexUniqueNotSupported},
		{"IsTransactionReservationDenied", sdkerrors.IsTransactionReservationDenied},
		{"IsHolderRequired", sdkerrors.IsHolderRequired},
		{"IsHolderNotFound", sdkerrors.IsHolderNotFound},
		{"IsFeeError", sdkerrors.IsFeeError},
		{"IsPartnerRefusal", sdkerrors.IsPartnerRefusal},
		{"IsBalanceStateUnavailable", sdkerrors.IsBalanceStateUnavailable},
		{"IsDependencyUnavailable", sdkerrors.IsDependencyUnavailable},
		{"IsTransactionOutcomeUncertain", sdkerrors.IsTransactionOutcomeUncertain},
		{"IsTransactionBatchInputLegsLimitExceeded", sdkerrors.IsTransactionBatchInputLegsLimitExceeded},
		{"IsAccountAdministrativeOperationInProgress", sdkerrors.IsAccountAdministrativeOperationInProgress},
		{"IsFeeDebtRecordPending", sdkerrors.IsFeeDebtRecordPending},
		{"IsAccountPlanFeeMatchAmbiguous", sdkerrors.IsAccountPlanFeeMatchAmbiguous},
		{"IsOverdraftLimitBelowUsage", sdkerrors.IsOverdraftLimitBelowUsage},
		{"IsAccountBlocked", sdkerrors.IsAccountBlocked},
		{"IsAccountTransactionRestricted", sdkerrors.IsAccountTransactionRestricted},
		{"IsAccountClosed", sdkerrors.IsAccountClosed},
		{"IsAccountingRouteRefusal", sdkerrors.IsAccountingRouteRefusal},
		{"IsRouteAliasMoveSourceMismatch", sdkerrors.IsRouteAliasMoveSourceMismatch},
		{"IsRouteAliasMoveRolesMismatch", sdkerrors.IsRouteAliasMoveRolesMismatch},
		{"IsCustomFieldKeyInvalid", sdkerrors.IsCustomFieldKeyInvalid},
		{"IsCustomFieldKeyReserved", sdkerrors.IsCustomFieldKeyReserved},
		{"IsCustomFieldKeyAlreadyRegistered", sdkerrors.IsCustomFieldKeyAlreadyRegistered},
		{"IsCustomFieldIdentityImmutable", sdkerrors.IsCustomFieldIdentityImmutable},
		{"IsCustomFieldOwnerNotAssignable", sdkerrors.IsCustomFieldOwnerNotAssignable},
		{"IsCustomFieldDefinitionVersionObsolete", sdkerrors.IsCustomFieldDefinitionVersionObsolete},
		{"IsCustomFieldCatalogRevisionObsolete", sdkerrors.IsCustomFieldCatalogRevisionObsolete},
		{"IsCustomFieldSensitivityLocked", sdkerrors.IsCustomFieldSensitivityLocked},
		{"IsCustomFieldRuleIncompatible", sdkerrors.IsCustomFieldRuleIncompatible},
		{"IsCustomFieldRuleVerificationFailed", sdkerrors.IsCustomFieldRuleVerificationFailed},
		{"IsCustomFieldTypeInvalid", sdkerrors.IsCustomFieldTypeInvalid},
		{"IsCustomFieldPatternInvalid", sdkerrors.IsCustomFieldPatternInvalid},
		{"IsCustomFieldOptionsInvalid", sdkerrors.IsCustomFieldOptionsInvalid},
		{"IsCustomFieldWriteStateInvalid", sdkerrors.IsCustomFieldWriteStateInvalid},
		{"IsCustomFieldRequiredLimitExceeded", sdkerrors.IsCustomFieldRequiredLimitExceeded},
		{"IsCustomFieldValueRejected", sdkerrors.IsCustomFieldValueRejected},
		{"IsCustomFieldMapInvalid", sdkerrors.IsCustomFieldMapInvalid},
		{"IsCustomFieldWriteConflict", sdkerrors.IsCustomFieldWriteConflict},
		{"IsCustomFieldsUnavailable", sdkerrors.IsCustomFieldsUnavailable},
	}

	for _, c := range lifecycleTransitionCodeCases() {
		t.Run(c.name, func(t *testing.T) {
			err := ledgerCodeErr(c.status, c.code)

			var sdkErr *sdkerrors.Error
			require.ErrorAs(t, err, &sdkErr)

			assert.Equal(t, c.code, sdkErr.APICode)
			assert.Equal(t, http.StatusConflict, sdkErr.StatusCode)
			assert.Equal(t, sdkerrors.CategoryConflict, sdkErr.Category)
			assert.Equal(t, sdkerrors.CodeAlreadyExists, sdkErr.Code)
			assert.False(t, sdkErr.Retryable(), "Retryable()")
			assert.True(t, sdkerrors.IsConflictError(err), "IsConflictError")

			for _, n := range neighbours {
				assert.False(t, n.pred(err), n.name)
			}

			// The same status without an API code classifies identically, so
			// the code itself carries no override.
			var bare *sdkerrors.Error
			require.ErrorAs(t, ledgerCodeErr(c.status, ""), &bare)
			assert.Equal(t, bare.Category, sdkErr.Category)
			assert.Equal(t, bare.Code, sdkErr.Code)
			assert.Equal(t, bare.Retryable(), sdkErr.Retryable())
		})
	}
}
