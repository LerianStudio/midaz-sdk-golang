// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"time"
)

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
