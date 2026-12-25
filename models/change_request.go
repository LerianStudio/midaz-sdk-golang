// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"time"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// States of a ChangeRequest.
const (
	ChangeRequestPending   = "PENDING"
	ChangeRequestApplied   = "APPLIED"
	ChangeRequestRejected  = "REJECTED"
	ChangeRequestCancelled = "CANCELLED"
)

// ChangeRequest is a Tracer configuration write under four eyes, waiting for (or
// decided by) another person.
type ChangeRequest struct {
	ID string `json:"id"`
	// Resource is one of the ApprovalResource* values.
	Resource string `json:"resource"`
	// Operation is the operationId of the write.
	Operation string `json:"operation"`
	// TargetID is what the write changes; empty when it has no target.
	TargetID string `json:"targetId"`
	// TargetVersion is the target's version when the request was opened; 0 when
	// it has none.
	TargetVersion int64              `json:"targetVersion"`
	Input         ChangeRequestInput `json:"input"`
	// H is the lowercase hex SHA-256 of the write's envelope.
	H string `json:"h"`
	// Pins is, on a policy publication only, what it would pin.
	Pins *PolicyPins `json:"pins,omitempty"`
	// State is one of the ChangeRequest* states.
	State     string          `json:"state"`
	Requester ChangeRequester `json:"requester"`
	DecidedBy *string         `json:"decidedBy,omitempty"`
	// DecidedByName is the display name of who decided, else the user name or
	// e-mail on the token; nil when there is none.
	DecidedByName *string    `json:"decidedByName,omitempty"`
	DecidedAt     *time.Time `json:"decidedAt,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
	AppliedAt     *time.Time `json:"appliedAt,omitempty"`
}

// ChangeRequestInput is the write a request holds, as it was sent, and the organization
// its rule or limit belonged to then.
type ChangeRequestInput struct {
	Path  map[string]string `json:"path"`
	Query map[string]string `json:"query"`
	// Body is the JSON body of the write, or null.
	Body json.RawMessage `json:"body"`
	// OrganizationID is nil when the rule or limit belonged to the whole client, and on any other write.
	OrganizationID *string `json:"organizationId,omitempty"`
}

// ChangeRequester is who asked for the write.
type ChangeRequester struct {
	Subject string `json:"subject"`
	// Name is the display name when the request was opened, else the user name
	// or e-mail on the token; empty when there is none.
	Name string `json:"name,omitempty"`
	// Kind is "person" or "machine".
	Kind   string `json:"kind"`
	Origin string `json:"origin"`
	// Signed reports that the requester signed the write with a key.
	Signed bool `json:"signed"`
}

// PolicyPins is what a publication of a policy pins.
type PolicyPins struct {
	Rules  []PinnedRule  `json:"rules"`
	Limits []PinnedLimit `json:"limits"`
}

// ChangeRequestsListOpts narrows and paginates ChangeRequests.List. The route
// takes a limit and a cursor: a date or a sort direction is refused.
type ChangeRequestsListOpts struct {
	CursorListOpts

	// State is one of the ChangeRequest* states; empty means every state.
	State string
	// Resource is one of the ApprovalResource* values; empty means every one.
	Resource string
}

// Validate checks the pagination before the request.
func (o ChangeRequestsListOpts) Validate() error {
	const operation = "ChangeRequestsListOpts.Validate"

	if o.SortDirection != "" {
		return sdkerrors.NewValidationError(operation, "sorting is not supported by this endpoint", nil)
	}

	return ValidateCursorListOptsNoDates(operation, o.CursorListOpts)
}

// ChangeRequestFrom returns the change request a configuration write opened:
// ok is true only for the Tracer's 0642 refusal carrying one.
func ChangeRequestFrom(err error) (*ChangeRequest, bool) {
	raw, ok := sdkerrors.TracerChangeRequestJSON(err)
	if !ok {
		return nil, false
	}

	var out ChangeRequest
	if json.Unmarshal(raw, &out) != nil {
		return nil, false
	}

	return &out, true
}
