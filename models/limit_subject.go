// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"time"

	"github.com/shopspring/decimal"
)

// LimitSubject is one per-account line of a RECEIVED_FUNDS limit (Midaz 4.8.0 and
// later): an own cap, an exemption (Uncapped) or a registered destination. The
// server never returns a branch or an account number, only DestinationKey.
type LimitSubject struct {
	ID          string `json:"id"`
	LimitID     string `json:"limitId"`
	SubjectKind string `json:"subjectKind"`
	SubjectID   string `json:"subjectId"`
	State       string `json:"state"`
	Origin      string `json:"origin"`
	CreatedBy   string `json:"createdBy"`
	// Uncapped is always present: true takes the account out of every count.
	Uncapped bool `json:"uncapped"`
	// MaxAmount is set only on an own-cap line.
	MaxAmount *decimal.Decimal `json:"maxAmount,omitempty"`
	// DestinationKey is the hash of a registered destination. It does not anonymise.
	DestinationKey string     `json:"destinationKey,omitempty"`
	Justification  string     `json:"justification,omitempty"`
	ReviewDueAt    *time.Time `json:"reviewDueAt,omitempty"`
	EffectiveFrom  time.Time  `json:"effectiveFrom"`
	CreatedAt      time.Time  `json:"createdAt"`
	SupersededAt   *time.Time `json:"supersededAt,omitempty"`
}

// LimitSubjectPage is one cursor page of LimitSubjects. Subjects is never nil.
type LimitSubjectPage struct {
	Subjects   []LimitSubject `json:"subjects"`
	NextCursor string         `json:"nextCursor,omitempty"`
	HasMore    bool           `json:"hasMore"`
}

// LimitSubjectDestination is a registered destination at another bank. The SDK
// sends it as typed; the server judges the formats (0616).
type LimitSubjectDestination struct {
	Institution   string `json:"institution"`
	Branch        string `json:"branch"`
	AccountNumber string `json:"accountNumber"`
	AccountType   string `json:"accountType"`
}

// LimitSubjectInput is the PUT body of one account line. Every field is optional
// on the wire: the combinations (cap, exemption, destination, opt-in with an
// empty body) and the justification and review date they need are the server's
// to judge (0616, 0617).
type LimitSubjectInput struct {
	MaxAmount            *decimal.Decimal         `json:"maxAmount,omitempty"`
	Uncapped             bool                     `json:"uncapped,omitempty"`
	Justification        string                   `json:"justification,omitempty"`
	ReviewDueAt          *time.Time               `json:"reviewDueAt,omitempty"`
	EffectiveFrom        *time.Time               `json:"effectiveFrom,omitempty"`
	Destination          *LimitSubjectDestination `json:"destination,omitempty"`
	DestinationAccountID string                   `json:"destinationAccountId,omitempty"`
}

// LimitSubjectsListOpts narrows and pages the lines of a limit. Zero values send
// nothing; Limit (1-100) and the filters are the server's to judge.
type LimitSubjectsListOpts struct {
	AccountID string
	// ReviewDue lists only the lines whose review date has passed.
	ReviewDue bool
	Limit     int
	Cursor    string
}
