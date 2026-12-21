// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"fmt"
	"strings"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
	"github.com/shopspring/decimal"
)

// ReceivedFundsConfig is the RECEIVED_FUNDS block of a limit or a limit version
// (Midaz 4.8.0 and later). The hours are local to the limit's TimeZone and the
// range may cross midnight. ExtraHolidays are local dates (YYYY-MM-DD). The
// server rejects unknown fields and requires both booleans, so neither is omitted.
type ReceivedFundsConfig struct {
	OffHoursStart        string            `json:"offHoursStart"`
	OffHoursEnd          string            `json:"offHoursEnd"`
	IncludeCarnival      bool              `json:"includeCarnival"`
	IncludeCorpusChristi bool              `json:"includeCorpusChristi"`
	ExtraHolidays        []string          `json:"extraHolidays,omitempty"`
	Caps                 ReceivedFundsCaps `json:"caps"`
	MandatoryFrom        *time.Time        `json:"mandatoryFrom,omitempty"`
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

// validateReceivedFundsCreate checks the fields the type fixes: no ceiling on
// MaxAmount (the caps live in the block), a time zone and the block itself.
// Scopes are optional. The block's content is the server's to judge.
func validateReceivedFundsCreate(errs *validation.FieldErrors, input *CreateLimitInput) {
	if !input.MaxAmount.IsZero() {
		errs.Append("maxAmount", "must be 0 for RECEIVED_FUNDS; the caps live in receivedFunds.caps")
	}

	if strings.TrimSpace(input.TimeZone) == "" {
		errs.Append("timeZone", "is required for RECEIVED_FUNDS")
	}

	if input.ReceivedFunds == nil {
		errs.Append("receivedFunds", "is required for RECEIVED_FUNDS")
	}

	if len(input.Scopes) > maxLimitScopes {
		errs.Append("scopes", fmt.Sprintf("must be at most %d entries", maxLimitScopes))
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
