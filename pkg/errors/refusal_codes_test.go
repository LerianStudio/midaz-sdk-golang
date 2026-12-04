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

// refusalCodeCase pairs one of the refusal codes catalogued in refusal_codes.go
// with the HTTP status the server v4.6.0 answers it with, and a hand-written
// membership row: which of the four refusal predicates must match it.
type refusalCodeCase struct {
	name       string
	code       string
	status     int
	blocked    bool
	restricted bool
	closed     bool
	route      bool
}

func refusalCodeCases() []refusalCodeCase {
	return []refusalCodeCase{
		{"0502 account blocked", sdkerrors.APICodeAccountBlocked, http.StatusUnprocessableEntity, true, false, false, false},
		{"0024 account status transaction restriction", sdkerrors.APICodeAccountStatusTransactionRestriction, http.StatusUnprocessableEntity, false, true, false, false},
		{"0519 account closed", sdkerrors.APICodeAccountClosed, http.StatusUnprocessableEntity, false, false, true, false},
		{"0492 overdraft route not configured", sdkerrors.APICodeOverdraftRouteNotConfigured, http.StatusUnprocessableEntity, false, false, false, true},
		{"0101 operation route not found", sdkerrors.APICodeOperationRouteNotFound, http.StatusNotFound, false, false, false, true},
		{"0102 no operation routes found", sdkerrors.APICodeNoOperationRoutesFound, http.StatusNotFound, false, false, false, true},
		{"0103 invalid operation route type", sdkerrors.APICodeInvalidOperationRouteType, http.StatusBadRequest, false, false, false, true},
		{"0104 missing operation routes", sdkerrors.APICodeMissingOperationRoutes, http.StatusBadRequest, false, false, false, true},
		{"0105 transaction route not found", sdkerrors.APICodeTransactionRouteNotFound, http.StatusNotFound, false, false, false, true},
		{"0106 no transaction routes found", sdkerrors.APICodeNoTransactionRoutesFound, http.StatusNotFound, false, false, false, true},
		{"0114 transaction route not informed", sdkerrors.APICodeTransactionRouteNotInformed, http.StatusUnprocessableEntity, false, false, false, true},
		{"0115 invalid transaction route id", sdkerrors.APICodeInvalidTransactionRouteID, http.StatusBadRequest, false, false, false, true},
		{"0116 accounting route count mismatch", sdkerrors.APICodeAccountingRouteCountMismatch, http.StatusUnprocessableEntity, false, false, false, true},
		{"0117 accounting route not found", sdkerrors.APICodeAccountingRouteNotFound, http.StatusUnprocessableEntity, false, false, false, true},
		{"0152 direction route mismatch", sdkerrors.APICodeDirectionRouteMismatch, http.StatusUnprocessableEntity, false, false, false, true},
		{"0155 invalid route action", sdkerrors.APICodeInvalidRouteAction, http.StatusBadRequest, false, false, false, true},
		{"0157 no routes for action", sdkerrors.APICodeNoRoutesForAction, http.StatusUnprocessableEntity, false, false, false, true},
		{"0158 too many operation routes", sdkerrors.APICodeTooManyOperationRoutes, http.StatusBadRequest, false, false, false, true},
	}
}

// refusalPredicate names one of the four refusal predicates and reads its
// expected answer from a case's membership row.
type refusalPredicate struct {
	name string
	pred func(error) bool
	want func(refusalCodeCase) bool
}

func refusalPredicates() []refusalPredicate {
	return []refusalPredicate{
		{"IsAccountBlocked", sdkerrors.IsAccountBlocked, func(c refusalCodeCase) bool { return c.blocked }},
		{"IsAccountTransactionRestricted", sdkerrors.IsAccountTransactionRestricted, func(c refusalCodeCase) bool { return c.restricted }},
		{"IsAccountClosed", sdkerrors.IsAccountClosed, func(c refusalCodeCase) bool { return c.closed }},
		{"IsAccountingRouteRefusal", sdkerrors.IsAccountingRouteRefusal, func(c refusalCodeCase) bool { return c.route }},
	}
}

// TestRefusalCodesConstants pins the constant values to the server contract
// (github.com/LerianStudio/midaz/v4/pkg/constant v4.6.0). contract/drift_test.go
// compares them against the server constants themselves.
func TestRefusalCodesConstants(t *testing.T) {
	assert.Equal(t, "0024", sdkerrors.APICodeAccountStatusTransactionRestriction)
	assert.Equal(t, "0502", sdkerrors.APICodeAccountBlocked)
	assert.Equal(t, "0519", sdkerrors.APICodeAccountClosed)
	assert.Equal(t, "0492", sdkerrors.APICodeOverdraftRouteNotConfigured)
	assert.Equal(t, "0101", sdkerrors.APICodeOperationRouteNotFound)
	assert.Equal(t, "0102", sdkerrors.APICodeNoOperationRoutesFound)
	assert.Equal(t, "0103", sdkerrors.APICodeInvalidOperationRouteType)
	assert.Equal(t, "0104", sdkerrors.APICodeMissingOperationRoutes)
	assert.Equal(t, "0105", sdkerrors.APICodeTransactionRouteNotFound)
	assert.Equal(t, "0106", sdkerrors.APICodeNoTransactionRoutesFound)
	assert.Equal(t, "0114", sdkerrors.APICodeTransactionRouteNotInformed)
	assert.Equal(t, "0115", sdkerrors.APICodeInvalidTransactionRouteID)
	assert.Equal(t, "0116", sdkerrors.APICodeAccountingRouteCountMismatch)
	assert.Equal(t, "0117", sdkerrors.APICodeAccountingRouteNotFound)
	assert.Equal(t, "0152", sdkerrors.APICodeDirectionRouteMismatch)
	assert.Equal(t, "0155", sdkerrors.APICodeInvalidRouteAction)
	assert.Equal(t, "0157", sdkerrors.APICodeNoRoutesForAction)
	assert.Equal(t, "0158", sdkerrors.APICodeTooManyOperationRoutes)
}

// TestRefusalCodesPredicateMatrix checks every refusal predicate against every
// refusal code, each with the server's status. The expected answer comes from
// the hand-written membership row of the case: IsAccountBlocked matches only
// 0502, IsAccountTransactionRestricted only 0024, IsAccountClosed only 0519,
// and IsAccountingRouteRefusal the closed list of 15 route codes.
func TestRefusalCodesPredicateMatrix(t *testing.T) {
	// Guard the table itself: a deleted row must not shrink the coverage
	// silently.
	cases := refusalCodeCases()
	require.Len(t, cases, 18)

	var blocked, restricted, closed, route int

	for _, c := range cases {
		if c.blocked {
			blocked++
		}

		if c.restricted {
			restricted++
		}

		if c.closed {
			closed++
		}

		if c.route {
			route++
		}
	}

	require.Equal(t, 1, blocked, "rows matching IsAccountBlocked")
	require.Equal(t, 1, restricted, "rows matching IsAccountTransactionRestricted")
	require.Equal(t, 1, closed, "rows matching IsAccountClosed")
	require.Equal(t, 15, route, "rows matching IsAccountingRouteRefusal")

	for _, p := range refusalPredicates() {
		for _, c := range cases {
			want := p.want(c)

			t.Run(fmt.Sprintf("%s on %s", p.name, c.name), func(t *testing.T) {
				assert.Equal(t, want, p.pred(ledgerCodeErr(c.status, c.code)))
			})
		}
	}
}

// TestRefusalCodesBlockedLegIndistinguishable guards that no leg can be
// inferred from a 0502 refusal: both legs carry the same status and code, and
// the predicates ignore the message and the IDs, so a source and a destination
// refusal get the same answer from every refusal predicate.
func TestRefusalCodesBlockedLegIndistinguishable(t *testing.T) {
	source := sdkerrors.ErrorFromHTTPResponse(http.StatusUnprocessableEntity, "req-1",
		"source account blocked", sdkerrors.APICodeAccountBlocked, "transaction", "tx-1")
	destination := sdkerrors.ErrorFromHTTPResponse(http.StatusUnprocessableEntity, "req-2",
		"destination account blocked", sdkerrors.APICodeAccountBlocked, "transaction", "tx-2")

	assert.True(t, sdkerrors.IsAccountBlocked(source), "source leg")
	assert.True(t, sdkerrors.IsAccountBlocked(destination), "destination leg")

	for _, p := range refusalPredicates() {
		assert.Equal(t, p.pred(source), p.pred(destination), p.name)
	}
}

// TestRefusalCodesRejectForeignInput checks that no refusal predicate matches
// an input without one of its codes, and that none panics on nil.
func TestRefusalCodesRejectForeignInput(t *testing.T) {
	inputs := []struct {
		name string
		err  error
	}{
		{"nil", nil},
		{"stdlib error", stderrors.New("0502")},
		{"sdk error without api code", &sdkerrors.Error{Category: sdkerrors.CategoryUnprocessable}},
		{"decoded error without api code", ledgerCodeErr(http.StatusUnprocessableEntity, "")},
		{"service prefix CRM-0502", &sdkerrors.Error{APICode: "CRM-0502"}},
		{"service prefix CRM-0024", &sdkerrors.Error{APICode: "CRM-0024"}},
		{"service prefix CRM-0519", &sdkerrors.Error{APICode: "CRM-0519"}},
		{"service prefix CRM-0114", &sdkerrors.Error{APICode: "CRM-0114"}},
		{"leading space 0502", &sdkerrors.Error{APICode: " 0502"}},
		{"decoded leading space 0502", ledgerCodeErr(http.StatusUnprocessableEntity, " 0502")},
		{"route code outside the list 0150", ledgerCodeErr(http.StatusUnprocessableEntity, "0150")},
		{"route code outside the list 0255", ledgerCodeErr(http.StatusUnprocessableEntity, "0255")},
		{"other catalog 0018", ledgerCodeErr(http.StatusUnprocessableEntity, "0018")},
		{"other catalog 0490", ledgerCodeErr(http.StatusUnprocessableEntity, sdkerrors.APICodeSkipNotPermitted)},
	}

	for _, p := range refusalPredicates() {
		for _, in := range inputs {
			t.Run(fmt.Sprintf("%s refuses %s", p.name, in.name), func(t *testing.T) {
				assert.NotPanics(t, func() {
					assert.False(t, p.pred(in.err))
				})
			})
		}
	}
}

// TestRefusalCodesWrapped checks that a refusal predicate reaches the *Error
// through a %w chain and through errors.Join, as the existing code predicates
// do (errors.As finds the first *Error in the tree). Each code is checked with
// every predicate its membership row says matches it.
func TestRefusalCodesWrapped(t *testing.T) {
	for _, c := range refusalCodeCases() {
		for _, p := range refusalPredicates() {
			if !p.want(c) {
				continue
			}

			t.Run(fmt.Sprintf("%s on %s", p.name, c.name), func(t *testing.T) {
				sdkErr := ledgerCodeErr(c.status, c.code)

				assert.True(t, p.pred(fmt.Errorf("facade: %w", sdkErr)), "single %%w wrap")
				assert.True(t, p.pred(fmt.Errorf("outer: %w", fmt.Errorf("facade: %w", sdkErr))), "double %%w wrap")
				assert.True(t, p.pred(stderrors.Join(stderrors.New("context"), sdkErr)), "errors.Join after a plain error")
			})
		}
	}
}

// TestRefusalCodesReadOnlyFirstSDKError guards that a refusal predicate reads
// only the first *Error errors.As finds, with no scan further down the chain:
// an outer *Error carrying another code hides an inner *Error carrying a
// refusal code.
func TestRefusalCodesReadOnlyFirstSDKError(t *testing.T) {
	for _, c := range refusalCodeCases() {
		for _, p := range refusalPredicates() {
			if !p.want(c) {
				continue
			}

			t.Run(fmt.Sprintf("%s on %s", p.name, c.name), func(t *testing.T) {
				inner := &sdkerrors.Error{APICode: c.code}

				outerOther := &sdkerrors.Error{APICode: sdkerrors.APICodeSkipNotPermitted, Err: inner}
				assert.False(t, p.pred(outerOther), "outer *Error with another code wraps the inner code")

				outerSame := &sdkerrors.Error{APICode: c.code, Err: &sdkerrors.Error{APICode: sdkerrors.APICodeSkipNotPermitted}}
				assert.True(t, p.pred(outerSame), "outer *Error carries the code")

				joined := stderrors.Join(&sdkerrors.Error{APICode: sdkerrors.APICodeSkipNotPermitted}, inner)
				assert.False(t, p.pred(joined), "errors.Join: the first *Error carries another code")
			})
		}
	}
}

// TestRefusalCodesPreserveClassification guards that naming these codes
// changes no classification: the category, ErrorCode and Retryable() come from
// the HTTP status alone, every refusal stays non-retryable, the status
// predicates answer by status, and the neighbouring code predicates do not
// match any refusal code.
func TestRefusalCodesPreserveClassification(t *testing.T) {
	expected := map[int]struct {
		category   sdkerrors.ErrorCategory
		code       sdkerrors.ErrorCode
		retryable  bool
		notFound   bool
		validation bool
	}{
		http.StatusBadRequest:          {sdkerrors.CategoryValidation, sdkerrors.CodeValidation, false, false, true},
		http.StatusNotFound:            {sdkerrors.CategoryNotFound, sdkerrors.CodeNotFound, false, true, false},
		http.StatusUnprocessableEntity: {sdkerrors.CategoryUnprocessable, sdkerrors.CodeUnprocessable, false, false, false},
	}

	for _, c := range refusalCodeCases() {
		t.Run(c.name, func(t *testing.T) {
			want, ok := expected[c.status]
			require.True(t, ok, "no expectation for status %d", c.status)

			err := ledgerCodeErr(c.status, c.code)

			var sdkErr *sdkerrors.Error
			require.ErrorAs(t, err, &sdkErr)

			assert.Equal(t, c.code, sdkErr.APICode)
			assert.Equal(t, c.status, sdkErr.StatusCode)
			assert.Equal(t, want.category, sdkErr.Category)
			assert.Equal(t, want.code, sdkErr.Code)
			assert.Equal(t, want.retryable, sdkErr.Retryable())
			assert.Equal(t, want.notFound, sdkerrors.IsNotFoundError(err), "IsNotFoundError")
			assert.Equal(t, want.validation, sdkerrors.IsValidationError(err), "IsValidationError")

			assert.False(t, sdkerrors.IsInsufficientBalanceError(err), "IsInsufficientBalanceError")
			assert.False(t, sdkerrors.IsAccountEligibilityError(err), "IsAccountEligibilityError")
			assert.False(t, sdkerrors.IsIdempotencyError(err), "IsIdempotencyError")
			assert.False(t, sdkerrors.IsTransactionReservationDenied(err), "IsTransactionReservationDenied")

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
