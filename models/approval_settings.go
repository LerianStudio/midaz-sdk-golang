// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

// Resources the Tracer can put under four eyes, as a ChangeRequest names them.
const (
	ApprovalResourceRules    = "rules"
	ApprovalResourceLimits   = "limits"
	ApprovalResourcePolicies = "policies"
	ApprovalResourceBindings = "bindings"

	// ApprovalResourceSettings is the resource of a request to turn a setting off.
	ApprovalResourceSettings = "approval-settings"
)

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
