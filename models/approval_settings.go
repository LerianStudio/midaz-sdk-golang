// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import "errors"

// Resources the Tracer can put under four eyes, as a ChangeRequest names them.
const (
	ApprovalResourceRules    = "rules"
	ApprovalResourceLimits   = "limits"
	ApprovalResourcePolicies = "policies"
	ApprovalResourceBindings = "bindings"
	// ApprovalResourceReviewHold is the resource of a ReviewHolds write.
	ApprovalResourceReviewHold = "reviewHold"

	// ApprovalResourceSettings is the resource of a request to turn a setting off.
	ApprovalResourceSettings = "approval-settings"
)

// ReviewHoldRails says on which rails the Tracer holds an order in REVIEW for a
// person instead of refusing it. A rail never set is off.
type ReviewHoldRails struct {
	Pix bool `json:"pix"`
	Str bool `json:"str"`
}

// UpdateReviewHoldsInput changes the review hold of the rails set; a nil rail
// keeps its value.
type UpdateReviewHoldsInput struct {
	Pix *bool `json:"pix,omitempty"`
	Str *bool `json:"str,omitempty"`
}

// Validate refuses a nil or empty change before the request.
func (input *UpdateReviewHoldsInput) Validate() error {
	if input == nil || (input.Pix == nil && input.Str == nil) {
		return errors.New("set at least one rail")
	}

	return nil
}

// ApprovalSettings says which configuration resources are under four eyes: a
// write that changes one of them opens a ChangeRequest instead of applying. All
// off is the default.
type ApprovalSettings struct {
	Rules    bool `json:"rules"`
	Limits   bool `json:"limits"`
	Policies bool `json:"policies"`
	Bindings bool `json:"bindings"`
	// ReviewHold covers the retention of REVIEW decisions.
	ReviewHold bool `json:"reviewHold"`
}
