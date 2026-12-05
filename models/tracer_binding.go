// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
)

// Binding instructions (Midaz 4.7.0 and later). A binding gives each control of
// a policy, its rules and its limits, one instruction in a ledger. The server is
// the authority on the values; the SDK checks the closed set before the request.
const (
	// BindingActionEnforce evaluates the control and refuses on a violation.
	BindingActionEnforce = "ENFORCE"
	// BindingActionAdvisory evaluates the control and reports a violation without refusing.
	BindingActionAdvisory = "ADVISORY"
	// BindingActionAudit evaluates and records the control; it never refuses.
	BindingActionAudit = "AUDIT"
	// BindingActionOff evaluates nothing on an advisory ledger, and runs as AUDIT on an enforce ledger.
	BindingActionOff = "OFF"
	// BindingActionInherit leaves the control to the next binding or the ledger fallback.
	BindingActionInherit = "INHERIT"
)

// Ledger fallback modes accepted by EffectiveBindingsQuery.FallbackMode.
const (
	BindingFallbackEnforce  = "ENFORCE"
	BindingFallbackAdvisory = "ADVISORY"
)

// Instruction an effective view reports for a control, besides the binding
// actions ENFORCE, ADVISORY, AUDIT and OFF, and the source that decided it.
const (
	// EffectiveActionLedgerFallback means no binding decided the control and no fallback mode was given.
	EffectiveActionLedgerFallback = "LEDGER_FALLBACK"
	// EffectiveSourceBinding means a binding decided the control.
	EffectiveSourceBinding = "BINDING"
	// EffectiveSourceFallback means no binding decided the control.
	EffectiveSourceFallback = "FALLBACK"
)

// BindingSelector picks the transactions of a ledger a binding applies to. The
// zero value matches every transaction; Scheme matches one transaction scheme,
// compared without case.
type BindingSelector struct {
	Scheme string `json:"scheme,omitempty"`
}

// Binding attaches a policy to a ledger (Midaz 4.7.0 and later), with one
// instruction for the policy's rules and one for its limits. Bindings of one
// policy in one ledger are ordered by Position, 1 first; for each control the
// first matching binding that does not INHERIT decides.
type Binding struct {
	ID           string          `json:"bindingId"`
	LedgerID     string          `json:"ledgerId"`
	PolicyID     string          `json:"policyId"`
	Position     int64           `json:"position"`
	Selector     BindingSelector `json:"selector"`
	RulesAction  string          `json:"rulesAction"`
	LimitsAction string          `json:"limitsAction"`
	CreatedAt    time.Time       `json:"createdAt"`
	UpdatedAt    time.Time       `json:"updatedAt"`
}

// CreateBindingInput is the payload of Bindings.Create. LedgerID, PolicyID and
// both actions are required; an empty Selector matches every transaction of the
// ledger, and a Position of 0 appends after the policy's other bindings.
type CreateBindingInput struct {
	LedgerID     string          `json:"ledgerId"`
	PolicyID     string          `json:"policyId"`
	Position     int64           `json:"position,omitempty"`
	Selector     BindingSelector `json:"selector"`
	RulesAction  string          `json:"rulesAction"`
	LimitsAction string          `json:"limitsAction"`
}

// NewCreateBindingInput builds a binding with the required fields.
func NewCreateBindingInput(ledgerID, policyID, rulesAction, limitsAction string) *CreateBindingInput {
	return &CreateBindingInput{LedgerID: ledgerID, PolicyID: policyID, RulesAction: rulesAction, LimitsAction: limitsAction}
}

// WithPosition sets the position among the policy's bindings in the ledger.
func (input *CreateBindingInput) WithPosition(position int64) *CreateBindingInput {
	if input == nil {
		return nil
	}

	input.Position = position

	return input
}

// WithScheme restricts the binding to one transaction scheme.
func (input *CreateBindingInput) WithScheme(scheme string) *CreateBindingInput {
	if input == nil {
		return nil
	}

	input.Selector = BindingSelector{Scheme: scheme}

	return input
}

// Validate checks the required fields and the instruction enums before the request.
func (input *CreateBindingInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	requireBindingID(&errs, "ledgerId", input.LedgerID)
	requireBindingID(&errs, "policyId", input.PolicyID)
	validateBindingAction(&errs, "rulesAction", input.RulesAction)
	validateBindingAction(&errs, "limitsAction", input.LimitsAction)

	return errs.OrNil()
}

// UpdateBindingInput is the PATCH payload of Bindings.Update: a nil field is left
// unchanged. A set Selector replaces the whole selector, so an empty one makes
// the binding match every transaction. The ledger and the policy never change.
type UpdateBindingInput struct {
	Position     *int64           `json:"-"`
	Selector     *BindingSelector `json:"-"`
	RulesAction  *string          `json:"-"`
	LimitsAction *string          `json:"-"`
}

// NewUpdateBindingInput builds an empty binding update.
func NewUpdateBindingInput() *UpdateBindingInput {
	return &UpdateBindingInput{}
}

// WithPosition sets the new position; a position another binding holds is refused by the server.
func (input *UpdateBindingInput) WithPosition(position int64) *UpdateBindingInput {
	if input == nil {
		return nil
	}

	input.Position = &position

	return input
}

// WithSelector replaces the whole selector.
func (input *UpdateBindingInput) WithSelector(selector BindingSelector) *UpdateBindingInput {
	if input == nil {
		return nil
	}

	input.Selector = &selector

	return input
}

// WithRulesAction sets the instruction for the policy's rules.
func (input *UpdateBindingInput) WithRulesAction(action string) *UpdateBindingInput {
	if input == nil {
		return nil
	}

	input.RulesAction = &action

	return input
}

// WithLimitsAction sets the instruction for the policy's limits.
func (input *UpdateBindingInput) WithLimitsAction(action string) *UpdateBindingInput {
	if input == nil {
		return nil
	}

	input.LimitsAction = &action

	return input
}

// Validate rejects an empty update and checks each set instruction.
func (input *UpdateBindingInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	if input.Position == nil && input.Selector == nil && input.RulesAction == nil && input.LimitsAction == nil {
		return errors.New("empty update payload not allowed")
	}

	var errs validation.FieldErrors

	if input.RulesAction != nil {
		validateBindingAction(&errs, "rulesAction", *input.RulesAction)
	}

	if input.LimitsAction != nil {
		validateBindingAction(&errs, "limitsAction", *input.LimitsAction)
	}

	return errs.OrNil()
}

// MarshalJSON emits only the fields set on the update.
func (input *UpdateBindingInput) MarshalJSON() ([]byte, error) {
	if input == nil {
		return []byte("null"), nil
	}

	payload := map[string]any{}

	if input.Position != nil {
		payload["position"] = input.Position
	}

	if input.Selector != nil {
		payload["selector"] = input.Selector
	}

	if input.RulesAction != nil {
		payload["rulesAction"] = input.RulesAction
	}

	if input.LimitsAction != nil {
		payload["limitsAction"] = input.LimitsAction
	}

	return json.Marshal(payload)
}

// ReorderBindingsInput is the payload of Bindings.Reorder: every binding of the
// policy in the ledger, once each, which take positions 1..n in this order.
type ReorderBindingsInput struct {
	LedgerID   string   `json:"ledgerId"`
	PolicyID   string   `json:"policyId"`
	BindingIDs []string `json:"bindingIds"`
}

// Validate checks the required fields before the request.
func (input *ReorderBindingsInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	requireBindingID(&errs, "ledgerId", input.LedgerID)
	requireBindingID(&errs, "policyId", input.PolicyID)

	if len(input.BindingIDs) == 0 {
		errs.Append("bindingIds", "is required")
	}

	return errs.OrNil()
}

// BindingsListOpts filters Bindings.List. The server requires LedgerID, PolicyID
// or both: a ledger alone lists its bindings by policy, then position; a policy
// alone lists its bindings in every ledger, by ledger, then position. The list is
// not paginated.
type BindingsListOpts struct {
	LedgerID string
	PolicyID string
}

// EffectiveBindingsQuery is the scenario of Bindings.GetEffective.
type EffectiveBindingsQuery struct {
	// LedgerID is the ledger to resolve. Required.
	LedgerID string
	// FallbackMode is the ledger's fallback mode, ENFORCE or ADVISORY, which the
	// Tracer cannot read from the ledger settings. Without it, controls no
	// binding decides report LEDGER_FALLBACK.
	FallbackMode string
	// Scheme is the transaction scheme, compared without case. Without it, only
	// bindings with an empty selector match.
	Scheme string
}

// EffectiveControl is the instruction one control, the rules or the limits of a
// policy, gets in a scenario, and what decided it.
type EffectiveControl struct {
	// Action is ENFORCE, ADVISORY, AUDIT, OFF or LEDGER_FALLBACK. An OFF binding
	// reports AUDIT when the query's fallback mode is ENFORCE.
	Action string `json:"action"`
	// Source is BINDING when a binding decided the control, FALLBACK otherwise.
	Source string `json:"source"`
	// BindingID and BindingPosition identify the deciding binding; empty and nil on FALLBACK.
	BindingID       string `json:"bindingId,omitempty"`
	BindingPosition *int64 `json:"bindingPosition,omitempty"`
}

// EffectivePolicy is the effective instruction of one published policy.
type EffectivePolicy struct {
	PolicyID          string           `json:"policyId"`
	PolicyName        string           `json:"policyName"`
	PublishedRevision int64            `json:"publishedRevision"`
	Rules             EffectiveControl `json:"rules"`
	Limits            EffectiveControl `json:"limits"`
}

// EffectiveBindings is the instruction each control of every published policy
// gets in a ledger scenario. A read: nothing is evaluated and no limit moves.
type EffectiveBindings struct {
	LedgerID string `json:"ledgerId"`
	// FallbackMode echoes the query's fallback mode; empty when none was given.
	FallbackMode string            `json:"fallbackMode,omitempty"`
	Policies     []EffectivePolicy `json:"policies"`
}

func requireBindingID(errs *validation.FieldErrors, field, value string) {
	if strings.TrimSpace(value) == "" {
		errs.Append(field, "is required")
	}
}

func validateBindingAction(errs *validation.FieldErrors, field, action string) {
	switch action {
	case BindingActionEnforce, BindingActionAdvisory, BindingActionAudit, BindingActionOff, BindingActionInherit:
	default:
		errs.Append(field, fmt.Sprintf("must be one of %s, %s, %s, %s, %s", BindingActionEnforce,
			BindingActionAdvisory, BindingActionAudit, BindingActionOff, BindingActionInherit))
	}
}
