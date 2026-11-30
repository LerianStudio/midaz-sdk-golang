// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
)

// maxBillingChargeBatchLimit is the most accounts one billing charge call
// visits.
const maxBillingChargeBatchLimit = 500

// BillingChargeStatus is the status of a recorded maintenance charge. Decoding
// accepts any value, so a status a newer server adds reads as its raw string.
type BillingChargeStatus string

const (
	// BillingChargeStatusPosted is a charge that posted, with its fee
	// transaction or, for a deferrable package, with a fee debt only.
	BillingChargeStatusPosted BillingChargeStatus = "posted"

	// BillingChargeStatusRefused is a charge whose fee transaction the ledger
	// refused; Code carries the reason. A later call for the period tries it
	// again.
	BillingChargeStatusRefused BillingChargeStatus = "refused"

	// BillingChargeStatusCanceled is a posted charge that was canceled.
	BillingChargeStatusCanceled BillingChargeStatus = "canceled"
)

// BillingChargeItemStatus is what one billing charge call did for one account.
// Decoding accepts any value, so a status a newer server adds reads as its raw
// string.
type BillingChargeItemStatus string

const (
	// BillingChargeItemStatusPosted is an account charged by this call.
	BillingChargeItemStatusPosted BillingChargeItemStatus = "posted"

	// BillingChargeItemStatusReplayed is an account already charged, or
	// canceled, for the package and period; nothing was posted again.
	BillingChargeItemStatusReplayed BillingChargeItemStatus = "replayed"

	// BillingChargeItemStatusRefused is an account whose fee transaction the
	// ledger refused; Code carries the reason.
	BillingChargeItemStatusRefused BillingChargeItemStatus = "refused"

	// BillingChargeItemStatusInFlight is an account another call is posting.
	BillingChargeItemStatusInFlight BillingChargeItemStatus = "in_flight"
)

// BillingCharge is a recorded maintenance charge: the charge of one billing
// package to one account for one period. The SDK follows the Midaz 4.6.0
// contract of this route, served on /v2 only.
type BillingCharge struct {
	// ID is the charge identifier.
	ID string `json:"id"`

	// OrganizationID is the organization that owns the ledger.
	OrganizationID string `json:"organizationId"`

	// LedgerID is the ledger of the charge.
	LedgerID string `json:"ledgerId"`

	// BillingPackageID is the maintenance billing package charged.
	BillingPackageID string `json:"billingPackageId"`

	// AccountID is the charged account.
	AccountID string `json:"accountId"`

	// AccountAlias is the alias of the charged account.
	AccountAlias string `json:"accountAlias"`

	// Period is the charged period, as YYYY-MM.
	Period string `json:"period"`

	// Status is the charge status.
	Status BillingChargeStatus `json:"status"`

	// TransactionID is the fee transaction of the charge; nil when the charge
	// posted none (refused, or a deferrable fee that only opened a fee debt).
	TransactionID *string `json:"transactionId,omitempty"`

	// Amount is the maintenance fee charged, as the server serializes it (for
	// example "2").
	Amount string `json:"amount"`

	// AssetCode is the asset of the package.
	AssetCode string `json:"assetCode"`

	// Code is the error code the ledger refused the fee transaction with, for
	// example "0018" for insufficient funds; empty unless the charge is refused.
	Code string `json:"code,omitempty"`

	// CreatedAt is when the charge was recorded.
	CreatedAt time.Time `json:"createdAt"`

	// UpdatedAt is when the charge last changed.
	UpdatedAt time.Time `json:"updatedAt"`

	// CanceledAt is when the charge was canceled; nil while it is not.
	CanceledAt *time.Time `json:"canceledAt,omitempty"`
}

// BillingChargeResult is the outcome of one billing charge call: one item per
// account visited and where to resume. The SDK follows the Midaz 4.6.0
// contract of this route, served on /v2 only.
type BillingChargeResult struct {
	// Period is the charged period, as YYYY-MM.
	Period string `json:"period"`

	// Items holds one entry per account visited by the call, replayed ones
	// included.
	Items []BillingChargeItem `json:"items"`

	// HasMore reports whether accounts remain after the last one visited.
	HasMore bool `json:"hasMore"`

	// NextCursor resumes after the last account visited when passed to the next
	// call; empty when HasMore is false.
	NextCursor string `json:"nextCursor,omitempty"`
}

// BillingChargeItem is what a billing charge call did for one account.
type BillingChargeItem struct {
	// BillingPackageID is the maintenance billing package charged.
	BillingPackageID string `json:"billingPackageId"`

	// AccountID is the account visited.
	AccountID string `json:"accountId"`

	// AccountAlias is the alias of the account visited.
	AccountAlias string `json:"accountAlias"`

	// Status is what the call did for the account.
	Status BillingChargeItemStatus `json:"status"`

	// TransactionID is the fee transaction of the account's charge; nil when
	// there is none (refused, or a deferrable fee that only opened a fee debt).
	TransactionID *string `json:"transactionId,omitempty"`

	// Amount is the maintenance fee, as the server serializes it.
	Amount string `json:"amount"`

	// AssetCode is the asset of the package.
	AssetCode string `json:"assetCode"`

	// Code is the error code the ledger refused the fee transaction with;
	// empty unless the item is refused.
	Code string `json:"code,omitempty"`
}

// ChargeBillingInput is the payload of one billing charge call: the period to
// charge and, optionally, the package, the batch size and the cursor to resume
// from. Each call charges one batch; send the NextCursor of a result back with
// WithCursor to charge the next one.
//
// The server schema is closed, so every optional field is omitted when unset.
// The server does not read X-Idempotency on this route: it charges each
// package, account and period at most once, answering replayed for an account
// already charged. The SDK sends no key, and the retry layer does not resend
// the call.
type ChargeBillingInput struct {
	// Period is the period to charge, as YYYY-MM, not later than the current
	// month (UTC). Required.
	Period string `json:"period"`

	// BillingPackageID narrows the call to one maintenance billing package.
	// Empty charges every enabled maintenance package of the ledger.
	BillingPackageID string `json:"billingPackageId,omitempty"`

	// Limit is the most accounts the call visits, replayed ones included, from
	// 1 to 500. Zero is omitted and the server default (100) applies.
	Limit int `json:"limit,omitempty"`

	// Cursor resumes after the last account a previous call visited. Empty
	// starts from the first account.
	Cursor string `json:"cursor,omitempty"`
}

// NewChargeBillingInput builds a billing charge payload for the given period,
// as YYYY-MM.
func NewChargeBillingInput(period string) *ChargeBillingInput {
	return &ChargeBillingInput{Period: period}
}

// WithBillingPackageID narrows the call to one maintenance billing package.
func (input *ChargeBillingInput) WithBillingPackageID(billingPackageID string) *ChargeBillingInput {
	if input == nil {
		return nil
	}

	input.BillingPackageID = billingPackageID

	return input
}

// WithLimit sets the most accounts the call visits, from 1 to 500.
func (input *ChargeBillingInput) WithLimit(limit int) *ChargeBillingInput {
	if input == nil {
		return nil
	}

	input.Limit = limit

	return input
}

// WithCursor resumes after the last account a previous call visited: pass the
// NextCursor of its result.
func (input *ChargeBillingInput) WithCursor(cursor string) *ChargeBillingInput {
	if input == nil {
		return nil
	}

	input.Cursor = cursor

	return input
}

// Validate enforces what the contract declares for a billing charge payload: a
// period in the YYYY-MM format and a limit from 0 (omitted) to 500. A future
// period, the package id format and the cursor are left to the server.
func (input *ChargeBillingInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	switch {
	case input.Period == "":
		errs.Append("period", "is required")
	case !isBillingPeriod(input.Period):
		errs.Append("period", "must be YYYY-MM")
	}

	switch {
	case input.Limit < 0:
		errs.Append("limit", "must be greater than or equal to 0")
	case input.Limit > maxBillingChargeBatchLimit:
		errs.Append("limit", "must not exceed "+strconv.Itoa(maxBillingChargeBatchLimit))
	}

	return errs.OrNil()
}

// isBillingPeriod reports whether period is in the YYYY-MM format.
func isBillingPeriod(period string) bool {
	_, err := time.Parse(accountPlanUsagePeriodFormat, period)

	return err == nil
}

// BillingChargesListOpts is the typed options struct for listing the recorded
// maintenance charges of a period and their iterators.
//
// Billing charges are CURSOR-paginated, in id order: the response carries
// next_cursor while more pages remain and no total. The listing accepts no
// sort or date range, which is why this type does not embed CursorListOpts.
//
// BillingChargesListOpts is a value type. Concurrent-safe by construction — the
// entity layer never mutates a caller's opts.
type BillingChargesListOpts struct {
	// Period is the charged period, as YYYY-MM. Required.
	Period string

	// BillingPackageID narrows the listing to one billing package. Empty lists
	// every package.
	BillingPackageID string

	// Limit is the maximum number of items per page. Zero falls back to the
	// server default (10); values above MaxLimit are refused by Validate.
	Limit int

	// Cursor is the server-issued opaque pagination token. Empty means the
	// first page.
	Cursor string
}

// Validate enforces SDK-side preconditions on BillingChargesListOpts: a Period
// in the YYYY-MM format, which the listing requires, and a limit from 0 to
// MaxLimit.
func (o BillingChargesListOpts) Validate() error {
	const operation = "BillingChargesListOpts.Validate"

	if o.Period == "" {
		return sdkerrors.NewValidationError(operation, "period is required", nil)
	}

	if !isBillingPeriod(o.Period) {
		return sdkerrors.NewValidationError(operation,
			"period must be YYYY-MM",
			fmt.Errorf("got %q", o.Period))
	}

	return validateCursorLimitSort(operation, CursorListOpts{Limit: o.Limit})
}

// ToQueryParams renders a BillingChargesListOpts into the wire query map.
//
// Exported because the entity layer in package entities calls it. Treat as an
// internal contract; not part of the user-facing API.
//
// Only the keys the endpoint documents are emitted: period, billingPackageId,
// limit and cursor.
func (o BillingChargesListOpts) ToQueryParams() map[string]string {
	params := make(map[string]string)

	if o.Period != "" {
		params["period"] = o.Period
	}

	if o.BillingPackageID != "" {
		params["billingPackageId"] = o.BillingPackageID
	}

	if o.Limit > 0 {
		params[QueryParamLimit] = strconv.Itoa(o.Limit)
	}

	if o.Cursor != "" {
		params[QueryParamCursor] = o.Cursor
	}

	return params
}
