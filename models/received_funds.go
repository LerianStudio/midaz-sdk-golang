// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"strings"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
	"github.com/shopspring/decimal"
)

// ReceivedFundsConfig is the RECEIVED_FUNDS block of a limit or a limit version
// (Midaz 4.8.0 and later). The hours are local to the limit's TimeZone and the
// band must cross midnight (end before start, e.g. 20:00 to 06:00). ExtraHolidays are local dates (YYYY-MM-DD). The
// server rejects unknown fields and requires both booleans, so neither is omitted.
type ReceivedFundsConfig struct {
	OffHoursStart        string            `json:"offHoursStart"`
	OffHoursEnd          string            `json:"offHoursEnd"`
	IncludeCarnival      bool              `json:"includeCarnival"`
	IncludeCorpusChristi bool              `json:"includeCorpusChristi"`
	ExtraHolidays        []string          `json:"extraHolidays,omitempty"`
	Caps                 ReceivedFundsCaps `json:"caps"`
	MandatoryFrom        *time.Time        `json:"mandatoryFrom,omitempty"`
	// ExcludedScopes lists the debits that are not payments (Midaz 4.8.0 and later): a debit of a
	// transaction whose scheme and sub type match an entry is neither checked nor counted, whatever
	// the limit's scopes; credits always count. Only Scheme (or TransactionType) and SubType may be set.
	// A PATCH replaces the whole block, so leaving it empty clears the stored list.
	ExcludedScopes []Scope `json:"excludedScopes,omitempty"`
}

// ReceivedFundsCaps are the per-holder-class ceilings. The three class caps are
// required; a nil NoHolder leaves an account without a holder outside the rule,
// while zero is a ceiling of zero.
type ReceivedFundsCaps struct {
	NaturalPerson  decimal.Decimal  `json:"naturalPerson"`
	SoleProprietor decimal.Decimal  `json:"soleProprietor"`
	LegalPerson    decimal.Decimal  `json:"legalPerson"`
	NoHolder       *decimal.Decimal `json:"noHolder,omitempty"`
}

// validateReceivedFundsCreate requires what the type adds (a time zone and the
// block), a zero MaxAmount, and caps scopes like the other types; scopes are optional here, and
// the block's content is the server's to judge.
func validateReceivedFundsCreate(errs *validation.FieldErrors, input *CreateLimitInput) {
	if !input.MaxAmount.IsZero() {
		errs.Append("maxAmount", "must be zero for RECEIVED_FUNDS")
	}

	if strings.TrimSpace(input.TimeZone) == "" {
		errs.Append("timeZone", "is required for RECEIVED_FUNDS")
	}

	if input.ReceivedFunds == nil {
		errs.Append("receivedFunds", "is required for RECEIVED_FUNDS")
	}

	if len(input.Scopes) > 0 {
		validateLimitScopes(errs, input.Scopes)
	}
}

// ReceivedFundsUsage is one account's RECEIVED_FUNDS block on a usage snapshot.
// Outside the block BlockKey is empty and every amount is zero.
type ReceivedFundsUsage struct {
	BlockKey         string          `json:"blockKey"`
	OpeningBalance   decimal.Decimal `json:"openingBalance"`
	Credited         decimal.Decimal `json:"credited"`
	Paid             decimal.Decimal `json:"paid"`
	PaidToRegistered decimal.Decimal `json:"paidToRegistered"`
	Used             decimal.Decimal `json:"used"`
}

// ReceivedFundsUsageDetail is the block a reserve stored on its validation
// record: only the accounts whose payment was checked, in account id order.
type ReceivedFundsUsageDetail struct {
	BlockKey string                      `json:"blockKey"`
	Accounts []ReceivedFundsAccountUsage `json:"accounts"`
}

// ReceivedFundsAccountUsage is one account's used amount against its ceiling.
type ReceivedFundsAccountUsage struct {
	AccountID string          `json:"accountId"`
	Used      decimal.Decimal `json:"used"`
	Cap       decimal.Decimal `json:"cap"`
}
