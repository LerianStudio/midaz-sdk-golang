// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"time"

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
