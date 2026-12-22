// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"time"

	"github.com/shopspring/decimal"
)

// RuleVersion is one immutable version of a rule's content (Midaz 4.7.0 and
// later): the expression, action and scopes as they were when the version was
// written.
type RuleVersion struct {
	// RuleID is the rule the version belongs to.
	RuleID string `json:"ruleId"`

	// Version is the version number.
	Version int64 `json:"version"`

	// Expression is the CEL predicate of this version.
	Expression string `json:"expression"`

	// Action is the outcome of this version (ALLOW, DENY, REVIEW).
	Action string `json:"action"`

	// Scopes narrows the transactions this version applies to.
	Scopes []Scope `json:"scopes"`

	// CreatedBy is who wrote the version: user:<sub>, api_key:<label> or system.
	CreatedBy string `json:"createdBy"`

	// CreatedAt is when the version was written.
	CreatedAt time.Time `json:"createdAt"`
}

// LimitVersion is one immutable version of what a limit enforces (Midaz 4.7.0
// and later). MaxAmount is exact decimal money.
type LimitVersion struct {
	// LimitID is the limit the version belongs to.
	LimitID string `json:"limitId"`

	// Version is the version number.
	Version int64 `json:"version"`

	// LimitType is the accrual window of the limit.
	LimitType string `json:"limitType"`

	// MaxAmount is the ceiling of this version.
	MaxAmount decimal.Decimal `json:"maxAmount"`

	// Asset is the asset code of the limit.
	Asset string `json:"asset"`

	// Scopes narrows the transactions this version applies to.
	Scopes []Scope `json:"scopes"`

	// ActiveTimeStart is the daily active window start (HH:MM), when set.
	ActiveTimeStart *string `json:"activeTimeStart,omitempty"`

	// ActiveTimeEnd is the daily active window end (HH:MM), when set.
	ActiveTimeEnd *string `json:"activeTimeEnd,omitempty"`

	// CustomStartDate is the CUSTOM-window lower bound, when set.
	CustomStartDate *time.Time `json:"customStartDate,omitempty"`

	// CustomEndDate is the CUSTOM-window upper bound, when set.
	CustomEndDate *time.Time `json:"customEndDate,omitempty"`

	// ResetTime is the time of day the accrual window resets, when set.
	ResetTime *string `json:"resetTime,omitempty"`

	// ReceivedFunds is the RECEIVED_FUNDS block as of this version; nil on other
	// types. The time zone is immutable and lives on the Limit.
	ReceivedFunds *ReceivedFundsConfig `json:"receivedFunds,omitempty"`

	// CreatedBy is who wrote the version: user:<sub>, api_key:<label> or system.
	CreatedBy string `json:"createdBy"`

	// CreatedAt is when the version was written.
	CreatedAt time.Time `json:"createdAt"`
}

// PolicyRevisionRef names the policy revision a publish created.
type PolicyRevisionRef struct {
	// PolicyID is the policy that got the revision.
	PolicyID string `json:"policyId"`

	// Revision is the revision number, now the policy's published revision.
	Revision int64 `json:"revision"`
}

// PublishedVersion is the result of publishing a rule or limit draft (Midaz
// 4.7.0 and later).
type PublishedVersion struct {
	// ID is the rule or limit whose draft was published.
	ID string `json:"id"`

	// Version is the version now current.
	Version int64 `json:"version"`

	// PolicyRevisions holds one new revision per published policy that contains
	// the rule or limit, pinning the new version.
	PolicyRevisions []PolicyRevisionRef `json:"policyRevisions"`
}

// PublishVersionOpts names the draft a rule or limit publish makes current.
// The server requires it: a publish without a positive DraftVersion is refused
// locally and nothing is sent.
type PublishVersionOpts struct {
	// DraftVersion is the draft version the caller reviewed: when the pending
	// draft is another one, or there is none, the server answers 409 (0603).
	DraftVersion int64
}
