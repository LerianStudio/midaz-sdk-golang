// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"time"
)

// FeeChargeStatus is the status of a service fee charge and of each of its
// items. Decoding accepts any value, so a status a newer server adds reads as
// its raw string.
type FeeChargeStatus string

const (
	// FeeChargeStatusApproved marks an item whose fee is not deferrable, and a
	// charge with no deferred item.
	FeeChargeStatusApproved FeeChargeStatus = "APPROVED"

	// FeeChargeStatusDeferred marks an item whose fee is deferrable, whether the
	// unit was paid or not, and a charge with at least one deferred item.
	FeeChargeStatusDeferred FeeChargeStatus = "DEFERRED"
)

// FeeChargeItemOutcome is what a service fee charge did with one unit of a
// service code. Decoding accepts any value, so an outcome a newer server adds
// reads as its raw string.
type FeeChargeItemOutcome string

const (
	// FeeChargeItemOutcomeCharged is a unit past the free quota, charged at the
	// fee's flat amount.
	FeeChargeItemOutcomeCharged FeeChargeItemOutcome = "charged"

	// FeeChargeItemOutcomeQuota is a unit inside the free quota of its fee,
	// charged nothing.
	FeeChargeItemOutcomeQuota FeeChargeItemOutcome = "quota"

	// FeeChargeItemOutcomeNotCovered is a code the account's plan does not
	// declare, or any code of an account without a plan; it consumes nothing.
	FeeChargeItemOutcomeNotCovered FeeChargeItemOutcome = "not_covered"
)

// FeeCharge is a service fee charge of an account: the service codes charged
// against the account's plan, the total and the fee transactions posted.
// Midaz serves fee charges from 4.6.0 on the /v2 surface.
type FeeCharge struct {
	// ID is the charge identifier.
	ID string `json:"id"`

	// OrganizationID is the organization that owns the account.
	OrganizationID string `json:"organizationId"`

	// LedgerID is the ledger of the account.
	LedgerID string `json:"ledgerId"`

	// AccountID is the charged account.
	AccountID string `json:"accountId"`

	// AccountPlanID is the plan the charge was decided against; empty when the
	// account had no plan (the server sends null).
	AccountPlanID string `json:"accountPlanId"`

	// AccountPlanVersion is the plan version the charge was decided against;
	// zero when the account had no plan.
	AccountPlanVersion int `json:"accountPlanVersion"`

	// Description is the charge description; empty when none was sent.
	Description string `json:"description,omitempty"`

	// Metadata is the charge metadata; nil when none was sent.
	Metadata map[string]any `json:"metadata,omitempty"`

	// Items holds one entry per unit of each service code charged.
	Items []FeeChargeItem `json:"items"`

	// TotalAmount is the charged total, as the server serializes it (for
	// example "3"). It is what was charged, not what was paid.
	TotalAmount string `json:"totalAmount"`

	// AssetCode is the asset of the account and of the charge.
	AssetCode string `json:"assetCode"`

	// FeeTransactionIDs are the fee transactions posted; empty when no unit was
	// charged or every charged unit only opened a fee debt.
	FeeTransactionIDs []string `json:"feeTransactionIds"`

	// Status is FeeChargeStatusDeferred when one item is deferred, and
	// FeeChargeStatusApproved otherwise.
	Status FeeChargeStatus `json:"status"`

	// Period is the quota period the charge was counted in, as YYYY-MM.
	Period string `json:"period"`

	// CreatedAt is when the charge was recorded.
	CreatedAt time.Time `json:"createdAt"`

	// CanceledAt is when the charge was canceled; nil while it is not.
	CanceledAt *time.Time `json:"canceledAt,omitempty"`
}

// FeeChargeItem is one unit of a service code in a service fee charge.
type FeeChargeItem struct {
	// ServiceCode is the service code charged.
	ServiceCode string `json:"serviceCode"`

	// FeeKey is the key of the plan fee that declares the code; empty when the
	// code is not covered.
	FeeKey string `json:"feeKey"`

	// Outcome is what the charge did with the unit.
	Outcome FeeChargeItemOutcome `json:"outcome"`

	// Unit is the position of the unit in the fee's usage for the period; zero
	// when the code is not covered.
	Unit int `json:"unit"`

	// FreeQuota is the free quota of the fee.
	FreeQuota int `json:"freeQuota"`

	// Amount is the amount charged for the unit, as the server serializes it
	// ("0" for a quota or not covered unit).
	Amount string `json:"amount"`

	// Status is FeeChargeStatusDeferred when the fee is deferrable, and
	// FeeChargeStatusApproved otherwise.
	Status FeeChargeStatus `json:"status"`
}
