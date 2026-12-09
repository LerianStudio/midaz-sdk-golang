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

// ledgerCodeCase pairs one of the ledger codes catalogued in ledger_codes.go
// with its predicate and the HTTP status the server v4.6.0 answers it with.
type ledgerCodeCase struct {
	name   string
	code   string
	status int
	pred   func(error) bool
}

func ledgerCodeCases() []ledgerCodeCase {
	return []ledgerCodeCase{
		{"0542 balance state unavailable", sdkerrors.APICodeBalanceStateUnavailable, http.StatusServiceUnavailable, sdkerrors.IsBalanceStateUnavailable},
		{"0567 dependency unavailable", sdkerrors.APICodeDependencyUnavailable, http.StatusServiceUnavailable, sdkerrors.IsDependencyUnavailable},
		{"0570 transaction outcome uncertain", sdkerrors.APICodeTransactionOutcomeUncertain, http.StatusServiceUnavailable, sdkerrors.IsTransactionOutcomeUncertain},
		{"0515 batch input legs limit exceeded", sdkerrors.APICodeTransactionBatchInputLegsLimitExceeded, http.StatusBadRequest, sdkerrors.IsTransactionBatchInputLegsLimitExceeded},
		{"0526 account administrative operation in progress", sdkerrors.APICodeAccountAdministrativeOperationInProgress, http.StatusConflict, sdkerrors.IsAccountAdministrativeOperationInProgress},
		{"0529 fee debt record pending", sdkerrors.APICodeFeeDebtRecordPending, http.StatusConflict, sdkerrors.IsFeeDebtRecordPending},
		{"0548 account plan fee match ambiguous", sdkerrors.APICodeAccountPlanFeeMatchAmbiguous, http.StatusUnprocessableEntity, sdkerrors.IsAccountPlanFeeMatchAmbiguous},
		{"0559 account plan version conflict", sdkerrors.APICodeAccountPlanVersionConflict, http.StatusConflict, sdkerrors.IsAccountPlanVersionConflict},
		{"0173 overdraft limit below usage", sdkerrors.APICodeOverdraftLimitBelowUsage, http.StatusUnprocessableEntity, sdkerrors.IsOverdraftLimitBelowUsage},
	}
}

// ledgerCodeErr builds a realistic *Error for code, going through the
// HTTP-response constructor production uses, with the server's status.
func ledgerCodeErr(status int, code string) error {
	return sdkerrors.ErrorFromHTTPResponse(status, "req-1", "ledger error", code, "transaction", "tx-1")
}

// TestLedgerCodesConstants pins the constant values to the server contract
// (github.com/LerianStudio/midaz/v4/pkg/constant v4.6.0). contract/drift_test.go
// compares them against the server constants themselves.
func TestLedgerCodesConstants(t *testing.T) {
	assert.Equal(t, "0542", sdkerrors.APICodeBalanceStateUnavailable)
	assert.Equal(t, "0567", sdkerrors.APICodeDependencyUnavailable)
	assert.Equal(t, "0570", sdkerrors.APICodeTransactionOutcomeUncertain)
	assert.Equal(t, "0515", sdkerrors.APICodeTransactionBatchInputLegsLimitExceeded)
	assert.Equal(t, "0526", sdkerrors.APICodeAccountAdministrativeOperationInProgress)
	assert.Equal(t, "0529", sdkerrors.APICodeFeeDebtRecordPending)
	assert.Equal(t, "0548", sdkerrors.APICodeAccountPlanFeeMatchAmbiguous)
	assert.Equal(t, "0173", sdkerrors.APICodeOverdraftLimitBelowUsage)
}

// TestLedgerCodesPredicateMatrix checks every predicate against every code:
// each predicate accepts its own code and refuses every other code in the table.
func TestLedgerCodesPredicateMatrix(t *testing.T) {
	cases := ledgerCodeCases()

	for _, pc := range cases {
		for _, ec := range cases {
			want := pc.code == ec.code

			t.Run(fmt.Sprintf("%s on %s", pc.name, ec.code), func(t *testing.T) {
				assert.Equal(t, want, pc.pred(ledgerCodeErr(ec.status, ec.code)))
			})
		}
	}
}

// TestLedgerCodesRejectForeignInput checks that no predicate matches an input
// without one of its codes, and that none panics on nil.
func TestLedgerCodesRejectForeignInput(t *testing.T) {
	inputs := []struct {
		name string
		err  error
	}{
		{"nil", nil},
		{"stdlib error", stderrors.New("0542")},
		{"sdk error without api code", &sdkerrors.Error{Category: sdkerrors.CategoryNetwork}},
		{"decoded error without api code", ledgerCodeErr(http.StatusServiceUnavailable, "")},
		{"other catalog 0490", ledgerCodeErr(http.StatusUnprocessableEntity, sdkerrors.APICodeSkipNotPermitted)},
		{"other catalog CRM-0006", ledgerCodeErr(http.StatusNotFound, sdkerrors.APICodeHolderNotFound)},
		{"service prefix CRM-0542", &sdkerrors.Error{APICode: "CRM-0542"}},
		{"leading space 0542", &sdkerrors.Error{APICode: " 0542"}},
		{"decoded leading space 0570", ledgerCodeErr(http.StatusServiceUnavailable, " 0570")},
	}

	for _, pc := range ledgerCodeCases() {
		for _, in := range inputs {
			t.Run(fmt.Sprintf("%s refuses %s", pc.name, in.name), func(t *testing.T) {
				assert.NotPanics(t, func() {
					assert.False(t, pc.pred(in.err))
				})
			})
		}
	}
}

// TestLedgerCodesWrapped checks that a predicate reaches the *Error through a
// %w chain and through errors.Join, as the existing code predicates do
// (errors.As finds the first *Error in the tree).
func TestLedgerCodesWrapped(t *testing.T) {
	for _, c := range ledgerCodeCases() {
		t.Run(c.name, func(t *testing.T) {
			sdkErr := ledgerCodeErr(c.status, c.code)

			assert.True(t, c.pred(fmt.Errorf("facade: %w", sdkErr)), "single %%w wrap")
			assert.True(t, c.pred(fmt.Errorf("outer: %w", fmt.Errorf("facade: %w", sdkErr))), "double %%w wrap")
			assert.True(t, c.pred(stderrors.Join(stderrors.New("context"), sdkErr)), "errors.Join after a plain error")
		})
	}
}

// TestLedgerCodesReadOnlyFirstSDKError guards that a predicate reads only the
// first *Error errors.As finds, with no scan further down the chain: an outer
// *Error carrying another code hides an inner *Error carrying the code.
func TestLedgerCodesReadOnlyFirstSDKError(t *testing.T) {
	for _, c := range ledgerCodeCases() {
		t.Run(c.name, func(t *testing.T) {
			inner := &sdkerrors.Error{APICode: c.code}

			outerOther := &sdkerrors.Error{APICode: sdkerrors.APICodeSkipNotPermitted, Err: inner}
			assert.False(t, c.pred(outerOther), "outer *Error with another code wraps the inner code")

			outerSame := &sdkerrors.Error{APICode: c.code, Err: &sdkerrors.Error{APICode: sdkerrors.APICodeSkipNotPermitted}}
			assert.True(t, c.pred(outerSame), "outer *Error carries the code")

			joined := stderrors.Join(&sdkerrors.Error{APICode: sdkerrors.APICodeSkipNotPermitted}, inner)
			assert.False(t, c.pred(joined), "errors.Join: the first *Error carries another code")
		})
	}
}

// TestLedgerCodesDecodeKeepsStatusClassification guards that naming these codes
// changes no classification: the category, ErrorCode and Retryable() come from
// the HTTP status alone. The 503 codes stay network and retryable; the 400, 409
// and 422 codes stay non-retryable.
func TestLedgerCodesDecodeKeepsStatusClassification(t *testing.T) {
	expected := map[int]struct {
		category  sdkerrors.ErrorCategory
		code      sdkerrors.ErrorCode
		retryable bool
	}{
		http.StatusServiceUnavailable:  {sdkerrors.CategoryNetwork, sdkerrors.CodeServiceUnavailable, true},
		http.StatusBadRequest:          {sdkerrors.CategoryValidation, sdkerrors.CodeValidation, false},
		http.StatusConflict:            {sdkerrors.CategoryConflict, sdkerrors.CodeAlreadyExists, false},
		http.StatusUnprocessableEntity: {sdkerrors.CategoryUnprocessable, sdkerrors.CodeUnprocessable, false},
	}

	for _, c := range ledgerCodeCases() {
		t.Run(c.name, func(t *testing.T) {
			want, ok := expected[c.status]
			require.True(t, ok, "no expectation for status %d", c.status)

			var sdkErr *sdkerrors.Error
			require.ErrorAs(t, ledgerCodeErr(c.status, c.code), &sdkErr)

			assert.Equal(t, c.code, sdkErr.APICode)
			assert.Equal(t, c.status, sdkErr.StatusCode)
			assert.Equal(t, want.category, sdkErr.Category)
			assert.Equal(t, want.code, sdkErr.Code)
			assert.Equal(t, want.retryable, sdkErr.Retryable())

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

// TestAccountPlanVersionConflict pins the 0559 pair: the constant, a decoded
// 409/0559 recognised with the 409 classification kept, and another 409 code
// not recognised.
func TestAccountPlanVersionConflict(t *testing.T) {
	assert.Equal(t, "0559", sdkerrors.APICodeAccountPlanVersionConflict)

	t.Run("plan-conflito-0559", func(t *testing.T) {
		err := ledgerCodeErr(http.StatusConflict, "0559")

		assert.True(t, sdkerrors.IsAccountPlanVersionConflict(err))

		var sdkErr *sdkerrors.Error
		require.ErrorAs(t, err, &sdkErr)
		assert.Equal(t, "0559", sdkErr.APICode)
		assert.Equal(t, sdkerrors.CategoryConflict, sdkErr.Category)
		assert.Equal(t, sdkerrors.CodeAlreadyExists, sdkErr.Code)
	})

	t.Run("plan-outro-409-nao-e-0559", func(t *testing.T) {
		assert.False(t, sdkerrors.IsAccountPlanVersionConflict(ledgerCodeErr(http.StatusConflict, "0084")))
	})
}
