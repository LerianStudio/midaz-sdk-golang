// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"errors"
	"strings"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
	"github.com/shopspring/decimal"
)

// Operation directions of a projection leg.
const (
	ValidationDirectionSource      = "source"
	ValidationDirectionDestination = "destination"
)

// ValidateProjectionInput is the full-projection body of POST /v1/validations
// (Midaz 4.7.0 and later): the transaction as rules see it, with every leg. It is
// a separate shape from ValidateTransactionInput; the server refuses a body that
// mixes the two.
type ValidateProjectionInput struct {
	// RequestID is the caller-supplied idempotency key (UUID). Required.
	RequestID string `json:"requestId"`

	// Transaction is the transaction as rules see it. Required.
	Transaction ValidationQueryTransaction `json:"transaction"`

	// Operations is one entry per leg, sources and destinations. Required, with at
	// least one source whose account ID is set; at most 10000 entries.
	Operations []ValidationQueryOperation `json:"operations"`

	// UnavailableFields are the projection paths the caller tried to read and
	// could not (for example "operations[0].account.segment").
	UnavailableFields []string `json:"unavailableFields,omitempty"`

	// Checks picks what is evaluated: ValidationCheckRules, ValidationCheckLimits
	// or both. Empty evaluates both. A resend with the same RequestID must keep
	// the same Checks (empty and both are the same), or the server answers 409
	// (code 0084).
	Checks []string `json:"checks,omitempty"`

	// LedgerID is the ledger the transaction belongs to (UUID).
	LedgerID *string `json:"ledgerId,omitempty"`
}

// ValidationQueryTransaction is the transaction of a projection body.
type ValidationQueryTransaction struct {
	// Amount is the whole transaction's amount, positive. Required.
	Amount decimal.Decimal `json:"amount"`

	// Asset is the upper-case asset code. Required.
	Asset string `json:"asset"`

	// Scheme is the payment scheme (for example PIX). Required.
	Scheme string `json:"scheme"`

	// Timestamp is when the transaction happened (RFC3339). Required.
	Timestamp string `json:"timestamp"`

	// ID is the transaction ID (UUID), when the caller has one.
	ID *string `json:"id,omitempty"`

	// Description is read by rules and never recorded in the validation trail.
	Description *string `json:"description,omitempty"`

	// Route is the optional transaction route.
	Route *string `json:"route,omitempty"`

	// SubType is the optional sub type.
	SubType *string `json:"subType,omitempty"`

	// Merchant is the optional merchant party.
	Merchant *MerchantContext `json:"merchant,omitempty"`

	// Metadata is flat context: string, boolean or number values.
	Metadata map[string]any `json:"metadata,omitempty"`
}

// ValidationQueryOperation is one leg of a projection body.
type ValidationQueryOperation struct {
	// Direction is ValidationDirectionSource (debits the account) or
	// ValidationDirectionDestination (credits it). Required.
	Direction string `json:"direction"`

	// Account is the account of the leg. Required.
	Account ValidationQueryAccount `json:"account"`

	// Amount is the amount moving on this leg, not negative. Optional for a single
	// source; required on every source when there are several.
	Amount *decimal.Decimal `json:"amount,omitempty"`
}

// ValidationQueryAccount is the account of a projection leg; every field is
// optional, but a source needs ID.
type ValidationQueryAccount struct {
	ID        string            `json:"id,omitempty"`
	Alias     string            `json:"alias,omitempty"`
	Status    string            `json:"status,omitempty"`
	Type      string            `json:"type,omitempty"`
	Segment   *SegmentContext   `json:"segment,omitempty"`
	Portfolio *PortfolioContext `json:"portfolio,omitempty"`
	Metadata  map[string]any    `json:"metadata,omitempty"`
}

// NewValidateProjectionInput builds a projection payload with the required fields.
func NewValidateProjectionInput(requestID string, transaction ValidationQueryTransaction, operations ...ValidationQueryOperation) *ValidateProjectionInput {
	return &ValidateProjectionInput{RequestID: requestID, Transaction: transaction, Operations: operations}
}

// WithChecks sets what is evaluated (ValidationCheckRules, ValidationCheckLimits or both).
func (input *ValidateProjectionInput) WithChecks(checks ...string) *ValidateProjectionInput {
	if input == nil {
		return nil
	}

	input.Checks = checks

	return input
}

// WithLedgerID sets the ledger the transaction belongs to.
func (input *ValidateProjectionInput) WithLedgerID(ledgerID string) *ValidateProjectionInput {
	if input == nil {
		return nil
	}

	input.LedgerID = &ledgerID

	return input
}

// Validate enforces the required fields before the round trip: RequestID, a
// positive transaction Amount, an Asset, Scheme, Timestamp, and at
// least one operation.
func (input *ValidateProjectionInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	if strings.TrimSpace(input.RequestID) == "" {
		errs.Append("requestId", "is required")
	}

	if !input.Transaction.Amount.GreaterThan(decimal.Zero) {
		errs.Append("transaction.amount", "must be greater than zero")
	}

	if strings.TrimSpace(input.Transaction.Asset) == "" {
		errs.Append("transaction.asset", "is required")
	}

	if strings.TrimSpace(input.Transaction.Scheme) == "" {
		errs.Append("transaction.scheme", "is required")
	}

	if strings.TrimSpace(input.Transaction.Timestamp) == "" {
		errs.Append("transaction.timestamp", "is required")
	}

	if len(input.Operations) == 0 {
		errs.Append("operations", "at least one is required")
	}

	return errs.OrNil()
}
