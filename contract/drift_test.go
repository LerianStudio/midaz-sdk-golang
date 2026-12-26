// SPDX-License-Identifier: Elastic-2.0

// Package contract pins the SDK's transaction-status vocabulary and lifecycle
// error codes against the live Midaz server contract
// (github.com/LerianStudio/midaz/v4/pkg/constant — the server source of truth),
// and the CRM models against midaz/v3 and midaz/v4 pkg/mmodel.
//
// It deliberately lives in a SEPARATE nested Go module (contract/go.mod). The
// drift test imports the full Midaz server module; isolating it here keeps that
// dependency — and the server's entire transitive dependency graph — out of the
// SDK's published go.mod, so SDK consumers never inherit it. The `go build
// ./...` / `go test ./...` invocations at the SDK root skip this directory
// because it is a module boundary.
//
// Run with: make test-contract
package contract

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	srvconst "github.com/LerianStudio/midaz/v4/pkg/constant"
	v4mtransaction "github.com/LerianStudio/midaz/v4/pkg/mtransaction"
)

// TestTransactionStatusMatchesServer pins every SDK transaction-status constant
// to the server's source-of-truth value. A server rename or removal breaks
// compilation here (loud); a value change fails the assertion (loud).
//
// Coverage gap, stated explicitly: Go package-level consts are not enumerable
// at runtime, so this cannot auto-detect a NEW server status the SDK has not
// mirrored. If the server adds a status, add it to both this table and
// models.TransactionStatusCode.
func TestTransactionStatusMatchesServer(t *testing.T) {
	cases := []struct {
		name   string
		sdk    models.TransactionStatusCode
		server string
	}{
		{"created", models.TransactionStatusCreated, srvconst.CREATED},
		{"pending", models.TransactionStatusPending, srvconst.PENDING},
		{"approved", models.TransactionStatusApproved, srvconst.APPROVED},
		{"canceled", models.TransactionStatusCanceled, srvconst.CANCELED},
		{"noted", models.TransactionStatusNoted, srvconst.NOTED},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.server, string(c.sdk),
				"SDK transaction status %q drifted from server constant", c.name)
		})
	}
}

// TestLifecycleErrorCodesMatchServer pins the SDK's typed API codes (lifecycle /
// revert, catalog, the ledger codes from Midaz v4.2 to v4.6 in
// pkg/errors/ledger_codes.go, and the refusal codes in
// pkg/errors/refusal_codes.go, and the Tracer codes from Midaz 4.7 in
// pkg/errors/tracer_codes.go) to the server's error values (the server
// declares them as errors.New("00NN"), so the code is the error string).
//
// Same enumeration gap as above: a new server error code is not auto-detected;
// add it to both pkg/errors and this table.
func TestLifecycleErrorCodesMatchServer(t *testing.T) {
	cases := []struct {
		name   string
		sdk    string
		server error
	}{
		{"parent-not-found", sdkerrors.APICodeParentTransactionIDNotFound, srvconst.ErrParentTransactionIDNotFound},
		{"revert-already-exists", sdkerrors.APICodeRevertAlreadyExists, srvconst.ErrTransactionIDHasAlreadyParentTransaction},
		{"already-a-revert", sdkerrors.APICodeAlreadyARevert, srvconst.ErrTransactionIDIsAlreadyARevert},
		{"cannot-revert", sdkerrors.APICodeCannotRevert, srvconst.ErrTransactionCantRevert},
		{"ambiguous-revert", sdkerrors.APICodeAmbiguousRevert, srvconst.ErrTransactionAmbiguous},
		{"parent-id-same-id", sdkerrors.APICodeParentIDSameID, srvconst.ErrParentIDSameID},
		{"status-precondition", sdkerrors.APICodeStatusPreconditionFailed, srvconst.ErrCommitTransactionNotPending},
		{"pending-transaction-locked", sdkerrors.APICodePendingTransactionLocked, srvconst.ErrPendingTransactionLocked},
		{"transaction-already-transitioned", sdkerrors.APICodeTransactionAlreadyTransitioned, srvconst.ErrTransactionAlreadyTransitioned},
		{"revert-only-bidirectional", sdkerrors.APICodeRevertOnlyBidirectional, srvconst.ErrRevertOnlyBidirectional},
		{"holder-not-found", sdkerrors.APICodeHolderNotFound, srvconst.ErrHolderNotFound},
		{"holder-required", sdkerrors.APICodeHolderRequired, srvconst.ErrHolderRequired},
		{"skip-not-permitted", sdkerrors.APICodeSkipNotPermitted, srvconst.ErrSkipNotPermitted},
		{"transaction-control-not-supported", sdkerrors.APICodeTransactionControlNotSupported, srvconst.ErrTransactionControlNotSupported},
		{"metadata-index-unique-not-supported", sdkerrors.APICodeMetadataIndexUniqueNotSupported, srvconst.ErrMetadataIndexUniqueNotSupported},
		{"limit-reset-time-required", sdkerrors.APICodeLimitResetTimeRequired, srvconst.ErrLimitResetTimeRequired},
		{"limit-time-zone-invalid", sdkerrors.APICodeLimitTimeZoneInvalid, srvconst.ErrLimitTimeZoneInvalid},
		{"received-funds-config-invalid", sdkerrors.APICodeReceivedFundsConfigInvalid, srvconst.ErrReceivedFundsConfigInvalid},
		{"received-funds-limit-already-active", sdkerrors.APICodeReceivedFundsLimitAlreadyActive, srvconst.ErrReceivedFundsLimitAlreadyActive},
		{"limit-subject-not-allowed", sdkerrors.APICodeLimitSubjectNotAllowed, srvconst.ErrLimitSubjectNotAllowed},
		{"limit-subject-invalid", sdkerrors.APICodeLimitSubjectInvalid, srvconst.ErrLimitSubjectInvalid},
		{"limit-subject-effective-too-soon", sdkerrors.APICodeLimitSubjectEffectiveTooSoon, srvconst.ErrLimitSubjectEffectiveTooSoon},
		{"limit-count-per-invalid", sdkerrors.APICodeLimitCountPerInvalid, srvconst.ErrLimitCountPerInvalid},
		{"limit-interval-invalid", sdkerrors.APICodeLimitIntervalInvalid, srvconst.ErrLimitIntervalInvalid},
		{"approval-check-unavailable", sdkerrors.APICodeApprovalCheckUnavailable, srvconst.ErrApprovalCheckUnavailable},
		{"action-number-precision", sdkerrors.APICodeActionNumberPrecision, srvconst.ErrActionNumberPrecision},
		{"change-request-opened", sdkerrors.APICodeChangeRequestOpened, srvconst.ErrChangeRequestOpened},
		{"change-decision-refused", sdkerrors.APICodeChangeDecisionRefused, srvconst.ErrChangeDecisionRefused},
		{"change-request-target-changed", sdkerrors.APICodeChangeRequestTargetChanged, srvconst.ErrChangeRequestTargetChanged},
		{"change-request-not-pending", sdkerrors.APICodeChangeRequestNotPending, srvconst.ErrChangeRequestNotPending},
		{"policy-organization-conflict", sdkerrors.APICodePolicyOrganizationConflict, srvconst.ErrPolicyOrganizationConflict},
		{"reservation-denied", sdkerrors.APICodeTransactionReservationDenied, srvconst.ErrTransactionReservationDenied},
		{"reservation-review", sdkerrors.APICodeTransactionReservationReview, srvconst.ErrTransactionReservationReview},
		{"reservation-rejected", sdkerrors.APICodeTransactionReservationRejected, srvconst.ErrTransactionReservationRejected},
		{"reservation-rule-denied", sdkerrors.APICodeTransactionReservationRuleDenied, srvconst.ErrTransactionReservationRuleDenied},
		{"balance-state-unavailable", sdkerrors.APICodeBalanceStateUnavailable, srvconst.ErrBalanceStateUnavailable},
		{"dependency-unavailable", sdkerrors.APICodeDependencyUnavailable, srvconst.ErrDependencyUnavailable},
		{"transaction-outcome-uncertain", sdkerrors.APICodeTransactionOutcomeUncertain, srvconst.ErrTransactionOutcomeUncertain},
		{"batch-input-legs-limit-exceeded", sdkerrors.APICodeTransactionBatchInputLegsLimitExceeded, srvconst.ErrTransactionBatchInputLegsLimitExceeded},
		{"account-administrative-operation-in-progress", sdkerrors.APICodeAccountAdministrativeOperationInProgress, srvconst.ErrAccountAdministrativeOperationInProgress},
		{"fee-debt-record-pending", sdkerrors.APICodeFeeDebtRecordPending, srvconst.ErrFeeDebtRecordPending},
		{"account-plan-fee-match-ambiguous", sdkerrors.APICodeAccountPlanFeeMatchAmbiguous, srvconst.ErrAccountPlanFeeMatchAmbiguous},
		{"account-plan-version-conflict", sdkerrors.APICodeAccountPlanVersionConflict, srvconst.ErrAccountPlanVersionConflict},
		{"overdraft-limit-below-usage", sdkerrors.APICodeOverdraftLimitBelowUsage, srvconst.ErrOverdraftLimitBelowUsage},
		{"account-status-transaction-restriction", sdkerrors.APICodeAccountStatusTransactionRestriction, srvconst.ErrAccountStatusTransactionRestriction},
		{"account-blocked", sdkerrors.APICodeAccountBlocked, srvconst.ErrAccountBlocked},
		{"account-closed", sdkerrors.APICodeAccountClosed, srvconst.ErrAccountClosed},
		{"overdraft-route-not-configured", sdkerrors.APICodeOverdraftRouteNotConfigured, srvconst.ErrOverdraftRouteNotConfigured},
		{"operation-route-not-found", sdkerrors.APICodeOperationRouteNotFound, srvconst.ErrOperationRouteNotFound},
		{"no-operation-routes-found", sdkerrors.APICodeNoOperationRoutesFound, srvconst.ErrNoOperationRoutesFound},
		{"invalid-operation-route-type", sdkerrors.APICodeInvalidOperationRouteType, srvconst.ErrInvalidOperationRouteType},
		{"missing-operation-routes", sdkerrors.APICodeMissingOperationRoutes, srvconst.ErrMissingOperationRoutes},
		{"transaction-route-not-found", sdkerrors.APICodeTransactionRouteNotFound, srvconst.ErrTransactionRouteNotFound},
		{"no-transaction-routes-found", sdkerrors.APICodeNoTransactionRoutesFound, srvconst.ErrNoTransactionRoutesFound},
		{"transaction-route-not-informed", sdkerrors.APICodeTransactionRouteNotInformed, srvconst.ErrTransactionRouteNotInformed},
		{"invalid-transaction-route-id", sdkerrors.APICodeInvalidTransactionRouteID, srvconst.ErrInvalidTransactionRouteID},
		{"accounting-route-count-mismatch", sdkerrors.APICodeAccountingRouteCountMismatch, srvconst.ErrAccountingRouteCountMismatch},
		{"accounting-route-not-found", sdkerrors.APICodeAccountingRouteNotFound, srvconst.ErrAccountingRouteNotFound},
		{"direction-route-mismatch", sdkerrors.APICodeDirectionRouteMismatch, srvconst.ErrDirectionRouteMismatch},
		{"invalid-route-action", sdkerrors.APICodeInvalidRouteAction, srvconst.ErrInvalidRouteAction},
		{"no-routes-for-action", sdkerrors.APICodeNoRoutesForAction, srvconst.ErrNoRoutesForAction},
		{"too-many-operation-routes", sdkerrors.APICodeTooManyOperationRoutes, srvconst.ErrTooManyOperationRoutes},
		{"validation-sort-archived-days", sdkerrors.APICodeValidationSortArchivedDays, srvconst.ErrValidationSortArchivedDays},
		{"policy-name-already-exists", sdkerrors.APICodePolicyNameAlreadyExists, srvconst.ErrPolicyNameAlreadyExists},
		{"policy-revision-not-found", sdkerrors.APICodePolicyRevisionNotFound, srvconst.ErrPolicyRevisionNotFound},
		{"binding-not-found", sdkerrors.APICodeBindingNotFound, srvconst.ErrBindingNotFound},
		{"binding-position-taken", sdkerrors.APICodeBindingPositionTaken, srvconst.ErrBindingPositionTaken},
		{"bindings-ambiguous", sdkerrors.APICodeBindingsAmbiguous, srvconst.ErrBindingsAmbiguous},
		{"policy-limit-version-conflict", sdkerrors.APICodePolicyLimitVersionConflict, srvconst.ErrPolicyLimitVersionConflict},
		{"rule-referenced-by-policy", sdkerrors.APICodeRuleReferencedByPolicy, srvconst.ErrRuleReferencedByPolicy},
		{"limit-referenced-by-policy", sdkerrors.APICodeLimitReferencedByPolicy, srvconst.ErrLimitReferencedByPolicy},
		{"invalid-policy-order", sdkerrors.APICodeInvalidPolicyOrder, srvconst.ErrInvalidPolicyOrder},
		{"invalid-policy", sdkerrors.APICodeInvalidPolicy, srvconst.ErrInvalidPolicy},
		{"policy-has-bindings", sdkerrors.APICodePolicyHasBindings, srvconst.ErrPolicyHasBindings},
		{"policy-write-conflict", sdkerrors.APICodePolicyWriteConflict, srvconst.ErrPolicyWriteConflict},
		{"draft-version-pending", sdkerrors.APICodeDraftVersionPending, srvconst.ErrDraftVersionPending},
		{"draft-version-mismatch", sdkerrors.APICodeDraftVersionMismatch, srvconst.ErrDraftVersionMismatch},
		{"policy-not-found", sdkerrors.APICodePolicyNotFound, srvconst.ErrPolicyNotFound},
		{"write-outcome-unknown", sdkerrors.APICodeWriteOutcomeUnknown, srvconst.ErrWriteOutcomeUnknown},
		{"expression-literal", sdkerrors.APICodeExpressionLiteral, srvconst.ErrExpressionLiteral},
		{"route-alias-move-source-mismatch", sdkerrors.APICodeRouteAliasMoveSourceMismatch, srvconst.ErrRouteAliasMoveSourceMismatch},
		{"route-alias-move-roles-mismatch", sdkerrors.APICodeRouteAliasMoveRolesMismatch, srvconst.ErrRouteAliasMoveRolesMismatch},
		{"custom-field-key-invalid", sdkerrors.APICodeCustomFieldKeyInvalid, srvconst.ErrCustomFieldKeyInvalid},
		{"custom-field-key-reserved", sdkerrors.APICodeCustomFieldKeyReserved, srvconst.ErrCustomFieldKeyReserved},
		{"custom-field-key-already-registered", sdkerrors.APICodeCustomFieldKeyAlreadyRegistered, srvconst.ErrCustomFieldKeyAlreadyRegistered},
		{"custom-field-identity-immutable", sdkerrors.APICodeCustomFieldIdentityImmutable, srvconst.ErrCustomFieldIdentityImmutable},
		{"custom-field-owner-not-assignable", sdkerrors.APICodeCustomFieldOwnerNotAssignable, srvconst.ErrCustomFieldOwnerNotAssignable},
		{"custom-field-definition-version-obsolete", sdkerrors.APICodeCustomFieldDefinitionVersionObsolete, srvconst.ErrCustomFieldDefinitionVersionObsolete},
		{"custom-field-catalog-revision-obsolete", sdkerrors.APICodeCustomFieldCatalogRevisionObsolete, srvconst.ErrCustomFieldCatalogRevisionObsolete},
		{"custom-field-sensitivity-locked", sdkerrors.APICodeCustomFieldSensitivityLocked, srvconst.ErrCustomFieldSensitivityLocked},
		{"custom-field-rule-incompatible", sdkerrors.APICodeCustomFieldRuleIncompatible, srvconst.ErrCustomFieldRuleIncompatible},
		{"custom-field-rule-verification-failed", sdkerrors.APICodeCustomFieldRuleVerificationFailed, srvconst.ErrCustomFieldRuleVerificationFailed},
		{"custom-field-type-invalid", sdkerrors.APICodeCustomFieldTypeInvalid, srvconst.ErrCustomFieldTypeInvalid},
		{"custom-field-pattern-invalid", sdkerrors.APICodeCustomFieldPatternInvalid, srvconst.ErrCustomFieldPatternInvalid},
		{"custom-field-options-invalid", sdkerrors.APICodeCustomFieldOptionsInvalid, srvconst.ErrCustomFieldOptionsInvalid},
		{"custom-field-write-state-invalid", sdkerrors.APICodeCustomFieldWriteStateInvalid, srvconst.ErrCustomFieldWriteStateInvalid},
		{"custom-field-required-limit-exceeded", sdkerrors.APICodeCustomFieldRequiredLimitExceeded, srvconst.ErrCustomFieldRequiredLimitExceeded},
		{"custom-field-value-rejected", sdkerrors.APICodeCustomFieldValueRejected, srvconst.ErrCustomFieldValueRejected},
		{"custom-field-map-invalid", sdkerrors.APICodeCustomFieldMapInvalid, srvconst.ErrCustomFieldMapInvalid},
		{"custom-field-write-conflict", sdkerrors.APICodeCustomFieldWriteConflict, srvconst.ErrCustomFieldWriteConflict},
		{"custom-field-unavailable", sdkerrors.APICodeCustomFieldsUnavailable, srvconst.ErrCustomFieldsUnavailable},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.server.Error(), c.sdk,
				"SDK API code %q drifted from server constant", c.name)
		})
	}
}

// TestMappedLedgerCodesMatchServer pins each bare Midaz code in apiErrorCodeMappings (a new
// key is added here too) against the server constant: a renumbered server code stops
// mapping and fails here. 422 is the base so only the API code can set the result.
func TestMappedLedgerCodesMatchServer(t *testing.T) {
	cases := []struct {
		name   string
		server error
		want   sdkerrors.ErrorCode
	}{
		{"insufficient-funds", srvconst.ErrInsufficientFunds, sdkerrors.CodeInsufficientBalance},
		{"account-ineligibility", srvconst.ErrAccountIneligibility, sdkerrors.CodeAccountEligibility},
		{"overdraft-limit-exceeded", srvconst.ErrOverdraftLimitExceeded, sdkerrors.CodeInsufficientBalance},
		{"idempotency-key", srvconst.ErrIdempotencyKey, sdkerrors.CodeIdempotency},
		{"reservation-unavailable", srvconst.ErrTransactionReservationUnavailable, sdkerrors.CodeServiceUnavailable},
		{"change-request-opened", srvconst.ErrChangeRequestOpened, sdkerrors.CodeChangeRequestOpened},
		{"change-request-target-changed", srvconst.ErrChangeRequestTargetChanged, sdkerrors.CodeStaleChange},
		{"change-request-not-pending", srvconst.ErrChangeRequestNotPending, sdkerrors.CodeStaleChange},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := sdkerrors.ErrorFromHTTPResponse(http.StatusUnprocessableEntity, "", "", c.server.Error(), "", "")

			var sdkErr *sdkerrors.Error
			require.ErrorAs(t, err, &sdkErr)
			assert.Equal(t, c.want, sdkErr.Code, "server code %s no longer maps", c.server.Error())
		})
	}
}

// TestCounterpartyKindsMatchServer pins the counterparty kinds the SDK sends
// against the server's mtransaction constants.
func TestCounterpartyKindsMatchServer(t *testing.T) {
	assert.Equal(t, string(v4mtransaction.CounterpartyKindExternalAccount), string(models.CounterpartyKindExternalAccount))
	assert.Equal(t, string(v4mtransaction.CounterpartyKindInternalAccount), string(models.CounterpartyKindInternalAccount))
	assert.Equal(t, string(v4mtransaction.CounterpartyKindBill), string(models.CounterpartyKindBill))
}
