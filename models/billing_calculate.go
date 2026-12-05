// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
)

// BillingCalculateInput is the billing-calculation request. It mirrors the server
// DTO (feeshared/model/billing_calculation.go BillingCalculateRequest): the
// organization and the ledger BOTH travel as path segments and the ledger is the
// sole ledger authority — it is NOT part of this payload, and the server schema is
// closed (additionalProperties: false), so a body carrying ledgerId is rejected.
// Period is required and Type is optional — empty calculates both "volume" and
// "maintenance" packages, otherwise the calculation is restricted to the named
// type.
//
// Period must be "YYYY-MM" (monthly), "YYYY-Www" (weekly), or "YYYY-MM-DD"
// (daily), e.g. "2026-01", "2026-W13", or "2026-01-15".
type BillingCalculateInput struct {
	Period string `json:"period"`
	Type   string `json:"type,omitempty"`
}

// Validate enforces the SDK-side preconditions the server requires: Period is
// required. Period format is validated server-side.
func (input *BillingCalculateInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	if strings.TrimSpace(input.Period) == "" {
		errs.Append("period", "is required")
	}

	// Type is optional (empty calculates all package types); when set it must be
	// a valid billing type. Mirrors CreateBillingPackageInput's closed-set check.
	switch input.Type {
	case "", BillingPackageTypeVolume, BillingPackageTypeMaintenance:
	default:
		errs.Append("type", "must be one of: volume, maintenance")
	}

	return errs.OrNil()
}

// NewBillingCalculateInput builds a BillingCalculateInput with the required
// period. The ledger comes from the facade call's path argument, not from this
// payload. Type is optional (empty calculates all package types); set it with
// WithType.
func NewBillingCalculateInput(period string) *BillingCalculateInput {
	return &BillingCalculateInput{Period: period}
}

// WithType restricts the calculation to a single billing type (e.g. "volume"
// or "maintenance"). Empty (the default) calculates all types.
func (input *BillingCalculateInput) WithType(billingType string) *BillingCalculateInput {
	if input == nil {
		return nil
	}

	input.Type = billingType

	return input
}

// BillingCalculateResponse is the compound billing-calculation result. It mirrors
// the generated genledger.FeeBillingCalculateResponse: a per-package Results slice
// and a Summary. Results is empty when no packages matched the period.
type BillingCalculateResponse struct {
	Results []BillingCalculationResult `json:"results"`
	Summary BillingCalculateSummary    `json:"summary"`
}

// BillingCalculationResult is the billing outcome for a single billing package
// within the requested period. It mirrors the server DTO
// (billing_calculation.go BillingCalculationResult).
//
// Money is string, never float: TotalNetAmount rides the wire as a JSON string
// (the server marshals a decimal.Decimal with swaggertype:"string") and is
// modeled as string so a value like 0.333333333333333333 survives with no
// precision loss. TransactionPayload is the fee-engine transaction payload kept
// as raw JSON so its nested decimal metadata (unitPrice, discountAmount, ...) is
// never round-tripped through a float.
type BillingCalculationResult struct {
	BillingPackageID    string          `json:"billingPackageId"`
	BillingPackageLabel string          `json:"billingPackageLabel"`
	BillingType         string          `json:"billingType"`
	Period              string          `json:"period"`
	TotalAccounts       int64           `json:"totalAccounts"`
	TotalCharged        int64           `json:"totalCharged"`
	TotalSkipped        int64           `json:"totalSkipped"`
	TotalNetAmount      string          `json:"totalNetAmount"`
	TransactionPayload  json.RawMessage `json:"transactionPayload,omitempty"`

	// Timezone is the IANA timezone of the billing package: the period starts
	// and ends at midnight there. Midaz returns it from 4.6.0; it is empty on an
	// earlier server. The tag has no omitempty, so json.Marshal of a result
	// always emits the key, empty when read from an earlier server.
	Timezone string `json:"timezone"`
}

// BillingCalculateSummary aggregates the calculation across every result. It
// mirrors the server DTO (billing_calculation.go). TotalNetAmount is string
// (never float) — the money third rail.
type BillingCalculateSummary struct {
	TotalResults     int64  `json:"totalResults"`
	TotalVolume      int64  `json:"totalVolume"`
	TotalMaintenance int64  `json:"totalMaintenance"`
	TotalNetAmount   string `json:"totalNetAmount"`
}
