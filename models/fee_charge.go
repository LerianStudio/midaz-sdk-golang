// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
)

const (
	// maxFeeChargeServiceCodes is the most service codes one charge accepts.
	maxFeeChargeServiceCodes = 100

	// maxFeeChargeDescriptionLength is the longest charge description, in
	// characters.
	maxFeeChargeDescriptionLength = 256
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
// The SDK follows the Midaz 4.6.0 contract of this route, served on /v2 only.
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

// ChargeServiceFeesInput is the payload for charging service fees to an
// account. Each occurrence of a code in ServiceCodes is one unit.
//
// The server schema is closed, so every optional field is omitted when unset.
// IdempotencyKey is not part of the body: it travels as the X-Idempotency
// header, which the server requires on this operation.
type ChargeServiceFeesInput struct {
	// ServiceCodes are the service codes to charge, one unit per occurrence,
	// from 1 to 100. Required.
	ServiceCodes []string `json:"serviceCodes"`

	// Description is the optional charge description, up to 256 characters.
	Description string `json:"description,omitempty"`

	// Metadata is the optional charge metadata. The key feeChargeId is reserved
	// by the server.
	Metadata map[string]any `json:"metadata,omitempty"`

	// IdempotencyKey is the caller-supplied key of the charge, unique per
	// account. It travels as the X-Idempotency HEADER, never in the body, which
	// is why it is excluded from the wire shape. The key is taken from this
	// field, then from the call context, then generated when the client enables
	// idempotency; without any of them the charge is refused locally. A
	// generated key is new on every call, so it protects a transport retry of
	// the same call but not a second call of the application: set a key of your
	// own to charge at most once.
	IdempotencyKey string `json:"-"`
}

// NewChargeServiceFeesInput builds a service fee charge payload for the given
// service codes, one unit per occurrence. The codes are copied.
func NewChargeServiceFeesInput(serviceCodes ...string) *ChargeServiceFeesInput {
	return &ChargeServiceFeesInput{ServiceCodes: slices.Clone(serviceCodes)}
}

// WithDescription sets the optional charge description.
func (input *ChargeServiceFeesInput) WithDescription(description string) *ChargeServiceFeesInput {
	if input == nil {
		return nil
	}

	input.Description = description

	return input
}

// WithMetadata sets the optional charge metadata. The map is copied.
func (input *ChargeServiceFeesInput) WithMetadata(metadata map[string]any) *ChargeServiceFeesInput {
	if input == nil {
		return nil
	}

	input.Metadata = cloneAnyMap(metadata)

	return input
}

// WithIdempotencyKey sets the idempotency key of the charge, sent as the
// X-Idempotency header.
func (input *ChargeServiceFeesInput) WithIdempotencyKey(key string) *ChargeServiceFeesInput {
	if input == nil {
		return nil
	}

	input.IdempotencyKey = key

	return input
}

// Validate enforces what the contract declares for a charge payload: from 1 to
// 100 service codes and a description of at most 256 characters. Whether a
// code is declared by the account's plan, and every other rule that depends on
// server state, is left to the server. The idempotency key is checked by the
// facade, after it is resolved from the input, the context or the client.
func (input *ChargeServiceFeesInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	switch {
	case len(input.ServiceCodes) == 0:
		errs.Append("serviceCodes", "at least one service code is required")
	case len(input.ServiceCodes) > maxFeeChargeServiceCodes:
		errs.Append("serviceCodes", "must not exceed "+strconv.Itoa(maxFeeChargeServiceCodes)+" items")
	}

	// Counted in RUNES, not bytes, to match the server's maxLength.
	if utf8.RuneCountInString(input.Description) > maxFeeChargeDescriptionLength {
		errs.Append("description", "must not exceed "+strconv.Itoa(maxFeeChargeDescriptionLength)+" characters")
	}

	return errs.OrNil()
}

// FeeChargesListOpts is the typed options struct for listing the fee charges of
// an account and their iterators.
//
// Fee charges are PAGE-paginated (Page + Limit), newest first, and the
// response carries no total: Pagination.HasMore() does not apply, so iteration
// stops on the first page shorter than the limit. The server refuses a cursor
// on this listing.
//
// FeeChargesListOpts is a value type. Concurrent-safe by construction — the
// entity layer never mutates a caller's opts.
type FeeChargesListOpts struct {
	PageListOpts

	// Period narrows the listing to one quota period, in the YYYY-MM format.
	// Empty lists every period.
	Period string
}

// Validate enforces SDK-side preconditions on FeeChargesListOpts: a limit from
// 0 to MaxLimit, a non-negative page and a Period in the YYYY-MM format when
// set.
func (o FeeChargesListOpts) Validate() error {
	if err := ValidatePageListOpts("FeeChargesListOpts.Validate", o.PageListOpts); err != nil {
		return err
	}

	if o.Period == "" {
		return nil
	}

	if _, err := time.Parse(accountPlanUsagePeriodFormat, o.Period); err != nil {
		return sdkerrors.NewValidationError("FeeChargesListOpts.Validate",
			"period must be YYYY-MM",
			fmt.Errorf("got %q", o.Period))
	}

	return nil
}

// ToQueryParams renders a FeeChargesListOpts into the wire query map.
//
// Exported because the entity layer in package entities calls it. Treat as an
// internal contract; not part of the user-facing API.
//
// Only the keys the endpoint documents are emitted: limit, page and period.
// The inherited sort and date-range fields are not sent.
func (o FeeChargesListOpts) ToQueryParams() map[string]string {
	params := accountPlanPageQueryParams(o.PageListOpts)

	if o.Period != "" {
		params["period"] = o.Period
	}

	return params
}
