// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
)

const maxPolicyNameLength = 255

// Policy is a named group of rules and limits (Midaz 4.7.0 and later). It
// evaluates nothing until a revision is published.
type Policy struct {
	// ID is the policy identifier.
	ID string `json:"policyId"`
	// Name is unique among the policies not deleted.
	Name string `json:"name"`
	// Description is free text; empty when the server sends none.
	Description string `json:"description,omitempty"`
	// OrganizationID is the Midaz organization the policy holds for; nil when it
	// holds for the whole client.
	OrganizationID *string `json:"organizationId,omitempty"`
	// PublishedRevision is the revision evaluation reads; nil until the first
	// publication.
	PublishedRevision *int64 `json:"publishedRevision,omitempty"`
	// CreatedAt is when the policy was created.
	CreatedAt time.Time `json:"createdAt"`
	// UpdatedAt is when the policy was last changed.
	UpdatedAt time.Time `json:"updatedAt"`
}

// PolicyDetail is a [Policy] with its working set.
type PolicyDetail struct {
	Policy
	// WorkingSet is the unpublished edit: publishing pins each item at its
	// current version.
	WorkingSet PolicyWorkingSet `json:"workingSet"`
}

// PolicyWorkingSet is the rules and limits the next revision of a policy will
// hold. A list the server sends as null decodes as a nil slice.
type PolicyWorkingSet struct {
	// PolicyID is the policy the working set belongs to.
	PolicyID string `json:"policyId"`
	// RuleIDs are the rules in evaluation order.
	RuleIDs []string `json:"ruleIds"`
	// LimitIDs are the limits.
	LimitIDs []string `json:"limitIds"`
	// WorkingRevision is the revision of this working set, from 1; every edit advances it.
	// SetRules, SetLimits and Publish take the one the caller read.
	WorkingRevision int64 `json:"workingRevision"`
}

// PolicyRevision is one published revision of a policy with the rules and
// limits it pins. A list the server sends as null decodes as a nil slice.
type PolicyRevision struct {
	// PolicyID is the policy the revision belongs to.
	PolicyID string `json:"policyId"`
	// Revision is the revision number.
	Revision int64 `json:"revision"`
	// PublishedBy is user:<sub> under Access Manager, api_key:<label> with the
	// API key, or system.
	PublishedBy string `json:"publishedBy"`
	// PublishedAt is when the revision was published.
	PublishedAt time.Time `json:"publishedAt"`
	// RevertedFrom is the revision a revert copied the pins from; nil otherwise.
	RevertedFrom *int64 `json:"revertedFrom,omitempty"`
	// Rules are the pinned rules.
	Rules []PinnedRule `json:"rules"`
	// Limits are the pinned limits.
	Limits []PinnedLimit `json:"limits"`
}

// PolicyRevisionSummary is a revision as listed, without its pins.
type PolicyRevisionSummary struct {
	// PolicyID is the policy the revision belongs to.
	PolicyID string `json:"policyId"`
	// Revision is the revision number.
	Revision int64 `json:"revision"`
	// PublishedBy is who published the revision.
	PublishedBy string `json:"publishedBy"`
	// PublishedAt is when the revision was published.
	PublishedAt time.Time `json:"publishedAt"`
	// RevertedFrom is the revision a revert copied the pins from; nil otherwise.
	RevertedFrom *int64 `json:"revertedFrom,omitempty"`
}

// PinnedRule is a rule at the version and position a revision pins.
type PinnedRule struct {
	// RuleID is the pinned rule.
	RuleID string `json:"ruleId"`
	// Version is the rule version pinned.
	Version int64 `json:"version"`
	// Position is the rule's place in evaluation order, 1 first.
	Position int64 `json:"position"`
}

// PinnedLimit is a limit at the version a revision pins.
type PinnedLimit struct {
	// LimitID is the pinned limit.
	LimitID string `json:"limitId"`
	// Version is the limit version pinned.
	Version int64 `json:"version"`
}

// CreatePolicyInput creates a policy.
type CreatePolicyInput struct {
	// Name is required, unique among the policies not deleted, 1..255 characters.
	Name string `json:"name"`
	// Description is free text; left empty it is not sent.
	Description string `json:"description,omitempty"`
	// OrganizationID is the one Midaz organization (UUID) the policy holds for, and it never
	// changes. Nil is the whole client; a blank value is refused locally. A Tracer without
	// policies of one organization refuses it (400, 0094).
	OrganizationID *string `json:"organizationId,omitempty"`
}

// Validate checks the name and refuses a blank OrganizationID locally, before any request.
func (input *CreatePolicyInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	validatePolicyName(&errs, input.Name)

	if input.OrganizationID != nil && strings.TrimSpace(*input.OrganizationID) == "" {
		errs.Append("organizationId", "must not be blank")
	}

	return errs.OrNil()
}

// UpdatePolicyInput renames or describes a policy; a nil field is left as is.
type UpdatePolicyInput struct {
	// Name is the new name, 1..255 characters.
	Name *string `json:"name,omitempty"`
	// Description is the new description; a pointer to "" is sent as "".
	Description *string `json:"description,omitempty"`
}

// Validate refuses an empty update and checks a given name locally.
func (input *UpdatePolicyInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	if input.Name == nil && input.Description == nil {
		return errors.New("empty update payload not allowed")
	}

	var errs validation.FieldErrors

	if input.Name != nil {
		validatePolicyName(&errs, *input.Name)
	}

	return errs.OrNil()
}

func validatePolicyName(errs *validation.FieldErrors, name string) {
	switch {
	case strings.TrimSpace(name) == "":
		errs.Append("name", "is required")
	case utf8.RuneCountInString(strings.TrimSpace(name)) > maxPolicyNameLength:
		errs.Append("name", fmt.Sprintf("must be at most %d characters", maxPolicyNameLength))
	}
}
