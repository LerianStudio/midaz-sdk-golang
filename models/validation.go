// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"errors"
	"fmt"
	"strings"
	"time"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
	"github.com/shopspring/decimal"
)

// Validation decision enum. The tracer's evaluation verdict for a transaction.
// The server is the sole authority on these values; the SDK exposes them for
// callers to compare against and to pass as a list filter.
const (
	DecisionAllow  = "ALLOW"
	DecisionDeny   = "DENY"
	DecisionReview = "REVIEW"
)

// Validation checks, the values of the checks field (Midaz 4.7.0 and later).
const (
	ValidationCheckRules  = "rules"
	ValidationCheckLimits = "limits"
)

// ValidateTransactionInput is the SDK-native payload for evaluating a
// transaction against the tracer's active rules and limits (POST /v1/validations).
//
// RequestID is the caller-supplied idempotency key: the tracer dedups on this
// BODY field (not the X-Idempotency header), so a repeated RequestID replays the
// prior verdict (server returns 200) instead of re-evaluating (201). Amount is
// exact decimal money, NEVER float — it encodes as a quoted string on the wire.
type ValidateTransactionInput struct {
	// RequestID is the caller-supplied idempotency key (UUID). Required.
	RequestID string `json:"requestId"`

	// Amount is the transaction amount as exact decimal money. Required, > 0.
	Amount decimal.Decimal `json:"amount"`

	// Asset is the ISO-4217 asset code. Required, exactly 3 chars.
	Asset string `json:"asset"`

	// TransactionTimestamp is the transaction time (RFC3339). Required; the
	// server enforces a window (≤ now+skew, ≥ now-24h).
	TransactionTimestamp string `json:"transactionTimestamp"`

	// Account is the account party. Required.
	Account AccountContext `json:"account"`

	// Segment is the optional segment party.
	Segment *SegmentContext `json:"segment,omitempty"`

	// Portfolio is the optional portfolio party.
	Portfolio *PortfolioContext `json:"portfolio,omitempty"`

	// Merchant is the optional merchant party.
	Merchant *MerchantContext `json:"merchant,omitempty"`

	// TransactionType is the optional transaction type (e.g. CARD, WIRE, PIX).
	TransactionType *string `json:"transactionType,omitempty"`

	// SubType is the optional transaction sub-type.
	SubType *string `json:"subType,omitempty"`

	// Metadata is optional free-form context attached to the request.
	Metadata map[string]any `json:"metadata,omitempty"`

	// Checks picks what is evaluated: ValidationCheckRules, ValidationCheckLimits
	// or both (empty). A resend with the same RequestID must keep the same Checks,
	// or the server answers 409 (code 0084). Midaz 4.7.0 and later.
	Checks []string `json:"checks,omitempty"`

	// LedgerID is the ledger the transaction belongs to (UUID); its bindings set each control's instruction only when
	// a published policy applies to OrganizationID or to the whole client. Midaz 4.7.0 and later.
	LedgerID *string `json:"ledgerId,omitempty"`

	// OrganizationID is the Midaz organization (UUID) whose policies, rules and limits apply besides the whole
	// client's, taken as sent, not checked against the ledger. Nil applies only the latter; a blank value is
	// refused locally. An older Tracer ignores it: in a rolling upgrade an older pod applies a policy of one
	// organization to every organization, and stops applying to them the rules and limits that are in no policy.
	OrganizationID *string `json:"organizationId,omitempty"`
}

// NewValidateTransactionInput builds a validation payload with the required
// fields. Amount must be strictly positive and Asset exactly 3 characters —
// Validate enforces both before the round trip.
func NewValidateTransactionInput(requestID string, amount decimal.Decimal, asset, transactionTimestamp string, account AccountContext) *ValidateTransactionInput {
	return &ValidateTransactionInput{
		RequestID:            requestID,
		Amount:               amount,
		Asset:                asset,
		TransactionTimestamp: transactionTimestamp,
		Account:              account,
	}
}

// WithSegment sets the optional segment context.
func (input *ValidateTransactionInput) WithSegment(segment SegmentContext) *ValidateTransactionInput {
	if input == nil {
		return nil
	}

	input.Segment = &segment

	return input
}

// WithPortfolio sets the optional portfolio context.
func (input *ValidateTransactionInput) WithPortfolio(portfolio PortfolioContext) *ValidateTransactionInput {
	if input == nil {
		return nil
	}

	input.Portfolio = &portfolio

	return input
}

// WithMerchant sets the optional merchant context.
func (input *ValidateTransactionInput) WithMerchant(merchant MerchantContext) *ValidateTransactionInput {
	if input == nil {
		return nil
	}

	input.Merchant = &merchant

	return input
}

// WithTransactionType sets the optional transaction type.
func (input *ValidateTransactionInput) WithTransactionType(transactionType string) *ValidateTransactionInput {
	if input == nil {
		return nil
	}

	input.TransactionType = &transactionType

	return input
}

// WithSubType sets the optional transaction sub-type.
func (input *ValidateTransactionInput) WithSubType(subType string) *ValidateTransactionInput {
	if input == nil {
		return nil
	}

	input.SubType = &subType

	return input
}

// WithMetadata sets the optional request metadata.
func (input *ValidateTransactionInput) WithMetadata(metadata map[string]any) *ValidateTransactionInput {
	if input == nil {
		return nil
	}

	input.Metadata = metadata

	return input
}

// WithChecks sets what is evaluated (ValidationCheckRules, ValidationCheckLimits or both).
func (input *ValidateTransactionInput) WithChecks(checks ...string) *ValidateTransactionInput {
	if input == nil {
		return nil
	}

	input.Checks = checks

	return input
}

// WithLedgerID sets the ledger the transaction belongs to.
func (input *ValidateTransactionInput) WithLedgerID(ledgerID string) *ValidateTransactionInput {
	if input == nil {
		return nil
	}

	input.LedgerID = &ledgerID

	return input
}

// WithOrganizationID sets the organization of the transaction.
func (input *ValidateTransactionInput) WithOrganizationID(organizationID string) *ValidateTransactionInput {
	if input == nil {
		return nil
	}

	input.OrganizationID = &organizationID

	return input
}

// Validate enforces SDK-side preconditions before the round trip: RequestID
// non-empty, Amount strictly positive, Asset exactly 3 chars,
// TransactionTimestamp non-empty, an Account (non-empty AccountID) and no blank OrganizationID.
func (input *ValidateTransactionInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	if strings.TrimSpace(input.RequestID) == "" {
		errs.Append("requestId", "is required")
	}

	if !input.Amount.GreaterThan(decimal.Zero) {
		errs.Append("amount", "must be greater than zero")
	}

	if len(input.Asset) != assetCodeLength {
		errs.Append("asset", fmt.Sprintf("must be exactly %d characters", assetCodeLength))
	}

	if strings.TrimSpace(input.TransactionTimestamp) == "" {
		errs.Append("transactionTimestamp", "is required")
	}

	if strings.TrimSpace(input.Account.AccountID) == "" {
		errs.Append("account", "is required")
	}

	if input.OrganizationID != nil && strings.TrimSpace(*input.OrganizationID) == "" {
		errs.Append("organizationId", "must not be blank")
	}

	return errs.OrNil()
}

// ValidationResponse is the tracer's verdict for a just-evaluated transaction
// (the POST /v1/validations body). Decision is one of DecisionAllow/Deny/Review.
// ProcessingTimeMs is a display float (never money); the money lives in the
// per-limit LimitUsageDetail triple.
type ValidationResponse struct {
	// Decision is the verdict (ALLOW, DENY, REVIEW).
	Decision string `json:"decision"`

	// Reason is the human-readable explanation for the decision.
	Reason string `json:"reason"`

	// MatchedRuleIDs are the rules that matched (UUID strings).
	MatchedRuleIDs []string `json:"matchedRuleIds"`

	// EvaluatedRuleIDs are all rules evaluated (UUID strings).
	EvaluatedRuleIDs []string `json:"evaluatedRuleIds"`

	// LimitUsageDetails is the per-limit usage breakdown (money is decimal).
	LimitUsageDetails []LimitUsageDetail `json:"limitUsageDetails"`

	// ProcessingTimeMs is the evaluation duration in milliseconds (display float).
	ProcessingTimeMs float64 `json:"processingTimeMs"`

	// TotalRulesLoaded is the number of rules considered.
	TotalRulesLoaded int `json:"totalRulesLoaded"`

	// Truncated reports whether the rule/limit set was truncated for cost.
	Truncated bool `json:"truncated"`

	// ValidationID is the server-issued validation record identity (UUID).
	ValidationID string `json:"validationId"`

	// RequestID echoes the caller-supplied idempotency key (UUID).
	RequestID string `json:"requestId"`

	// EvaluatedAt is when the evaluation ran.
	EvaluatedAt time.Time `json:"evaluatedAt"`

	// Conclusive is false when a rule was left out (see InconclusiveRuleIDs); nil
	// (no rule evaluated, an old replay, or a repeat after 24 hours) does not mean
	// conclusive. Midaz 4.7.0 and later.
	Conclusive *bool `json:"conclusive,omitempty"`

	// InconclusiveRuleIDs are the rules left out of the decision because they
	// depended on a field the request lacks or named as unreadable (UUIDs).
	// Midaz 4.7.0 and later.
	InconclusiveRuleIDs []string `json:"inconclusiveRuleIds"`

	// MissingFields are the projection paths the inconclusive rules depended on
	// that the request does not carry, listed for every leg lacking the field,
	// even one the rule did not read (for example operations[0].account.segment).
	// Midaz 4.7.0 and later.
	MissingFields []string `json:"missingFields"`

	// UnavailableFields are the projection paths the inconclusive rules depended
	// on that the request named as unreadable, listed for every leg that names
	// the field, even one the rule did not read. Midaz 4.7.0 and later.
	UnavailableFields []string `json:"unavailableFields"`

	// InstructionSource is BINDING or FALLBACK. Nil while no published policy
	// applies and for a partner request. Midaz 4.7.0 and later.
	InstructionSource *string `json:"instructionSource,omitempty"`

	// LedgerID echoes the ledger the request named. Nil when it named none and on
	// a repeat answered from the stored record. Midaz 4.7.0 and later.
	LedgerID *string `json:"ledgerId,omitempty"`

	// OrganizationID echoes the organization the verdict was judged for. Nil when the
	// request named none, on a Tracer that ignores it and on a repeat answered from the
	// stored record: check it when you rely on a policy of one organization.
	OrganizationID *string `json:"organizationId,omitempty"`

	// Policies is every published policy that applies, per control. Empty while none
	// applies and for a request a partner made. Midaz 4.7.0 and later.
	Policies []PolicyEvaluation `json:"policies,omitempty"`
}

// TransactionValidation is the full stored validation record returned by Get. It
// carries the party contexts and the decimal Amount the verdict was computed
// against. Mirrors the generated gentracer.TransactionValidation with money as
// decimal.Decimal.
//
// The decision fields (Outcome, InstructionSource, Policies, Sources) and the
// ledger identity (OrganizationID, LedgerID, TransactionID) arrived with Tracer
// 4.6.0. A server that does not send them leaves them at the zero value.
type TransactionValidation struct {
	// ValidationID is the record identity (UUID).
	ValidationID string `json:"validationId"`

	// RequestID is the caller-supplied idempotency key (UUID).
	RequestID string `json:"requestId"`

	// OrganizationID is the Midaz organization of the transaction a reservation
	// decided on (UUID). Absent for a validation or rules-only request, and for
	// records written before the ledger sent it.
	OrganizationID *string `json:"organizationId,omitempty"`

	// LedgerID is the Midaz ledger of the transaction a reservation decided on
	// (UUID). Absent for a validation or rules-only request, and for records
	// written before the ledger sent it.
	LedgerID *string `json:"ledgerId,omitempty"`

	// TransactionID is the ledger transaction a reservation decided on (UUID).
	// Absent for a rules-only evaluation.
	TransactionID *string `json:"transactionId,omitempty"`

	// Decision is the verdict (ALLOW, DENY, REVIEW).
	Decision string `json:"decision"`

	// Reason is the human-readable explanation for the decision.
	Reason string `json:"reason"`

	// Outcome is the effect the caller obeyed (REFUSE or PROCEED). Absent for a
	// record a decision did not write.
	Outcome *string `json:"outcome,omitempty"`

	// InstructionSource is where the instructions came from: BINDING, or
	// FALLBACK when at least one control used the caller's fallback mode. Absent
	// for a record a decision did not write.
	InstructionSource *string `json:"instructionSource,omitempty"`

	// Policies is the evaluation of every policy, per control. Absent for a
	// record a decision did not write and for a request a partner made.
	Policies []PolicyEvaluation `json:"policies,omitempty"`

	// Sources is the outcome per source of a reserve with more than one source.
	// Absent for any other record and for a request a partner made.
	Sources []ValidationSource `json:"sources,omitempty"`

	// Amount is the evaluated transaction amount as exact decimal money.
	Amount decimal.Decimal `json:"amount"`

	// Asset is the ISO-4217 asset code.
	Asset string `json:"asset"`

	// Scheme is the payment scheme of the validated transaction (e.g. PIX).
	// Empty when the server does not send it.
	Scheme string `json:"scheme"`

	// TransactionType is the transaction type (e.g. CARD, WIRE, PIX). The
	// server sends the same value as Scheme under this former name.
	TransactionType string `json:"transactionType"`

	// SubType is the optional transaction sub-type.
	SubType *string `json:"subType,omitempty"`

	// Account is the account party.
	Account AccountContext `json:"account"`

	// Segment is the optional segment party.
	Segment *SegmentContext `json:"segment,omitempty"`

	// Portfolio is the optional portfolio party.
	Portfolio *PortfolioContext `json:"portfolio,omitempty"`

	// Merchant is the optional merchant party.
	Merchant *MerchantContext `json:"merchant,omitempty"`

	// MatchedRuleIDs are the rules that matched (UUID strings).
	MatchedRuleIDs []string `json:"matchedRuleIds"`

	// EvaluatedRuleIDs are all rules evaluated (UUID strings).
	EvaluatedRuleIDs []string `json:"evaluatedRuleIds"`

	// LimitUsageDetails is the per-limit usage breakdown (money is decimal).
	LimitUsageDetails []LimitUsageDetail `json:"limitUsageDetails"`

	// ProcessingTimeMs is the evaluation duration in milliseconds (display float).
	ProcessingTimeMs float64 `json:"processingTimeMs"`

	// TotalRulesLoaded is the number of rules considered.
	TotalRulesLoaded int `json:"totalRulesLoaded"`

	// Truncated reports whether the rule/limit set was truncated for cost.
	Truncated bool `json:"truncated"`

	// Metadata is optional free-form context stored with the record.
	Metadata map[string]any `json:"metadata,omitempty"`

	// TransactionTimestamp is the transaction time the verdict applied to.
	TransactionTimestamp time.Time `json:"transactionTimestamp"`

	// CreatedAt is when the record was stored.
	CreatedAt time.Time `json:"createdAt"`
}

// ValidationSummary is one item in the validations cursor list: a compact stored
// verdict with the account/segment/portfolio identity as bare UUID strings and
// the decimal Amount. Mirrors the generated gentracer.ValidationSummary.
//
// The decision fields (Outcome, InstructionSource, Policies, Sources) and the
// ledger identity (OrganizationID, LedgerID, TransactionID) arrived with Tracer
// 4.6.0. A server that does not send them leaves them at the zero value.
type ValidationSummary struct {
	// ValidationID is the record identity (UUID).
	ValidationID string `json:"validationId"`

	// OrganizationID is the Midaz organization of the transaction a reservation
	// decided on (UUID). Absent for a validation or rules-only request, and for
	// records written before the ledger sent it.
	OrganizationID *string `json:"organizationId,omitempty"`

	// LedgerID is the Midaz ledger of the transaction a reservation decided on
	// (UUID). Absent for a validation or rules-only request, and for records
	// written before the ledger sent it.
	LedgerID *string `json:"ledgerId,omitempty"`

	// TransactionID is the ledger transaction a reservation decided on (UUID).
	// Absent for a rules-only evaluation.
	TransactionID *string `json:"transactionId,omitempty"`

	// AccountID is the account the verdict applied to (UUID).
	AccountID string `json:"accountId"`

	// SegmentID is the optional segment the verdict applied to (UUID).
	SegmentID *string `json:"segmentId,omitempty"`

	// PortfolioID is the optional portfolio the verdict applied to (UUID).
	PortfolioID *string `json:"portfolioId,omitempty"`

	// Amount is the evaluated transaction amount as exact decimal money.
	Amount decimal.Decimal `json:"amount"`

	// Asset is the ISO-4217 asset code.
	Asset string `json:"asset"`

	// Decision is the verdict (ALLOW, DENY, REVIEW).
	Decision string `json:"decision"`

	// Reason is the human-readable explanation for the decision.
	Reason string `json:"reason"`

	// Outcome is the effect the caller obeyed (REFUSE or PROCEED). Absent for a
	// record a decision did not write.
	Outcome *string `json:"outcome,omitempty"`

	// InstructionSource is where the instructions came from: BINDING, or
	// FALLBACK when at least one control used the caller's fallback mode. Absent
	// for a record a decision did not write.
	InstructionSource *string `json:"instructionSource,omitempty"`

	// Policies is the evaluation of every policy, per control. Absent for a
	// record a decision did not write and for a request a partner made.
	Policies []PolicyEvaluation `json:"policies,omitempty"`

	// Sources is the outcome per source of a reserve with more than one source.
	// Absent for any other record and for a request a partner made.
	Sources []ValidationSource `json:"sources,omitempty"`

	// Scheme is the payment scheme of the validated transaction (e.g. PIX).
	// Empty when the server does not send it.
	Scheme string `json:"scheme"`

	// TransactionType is the transaction type (e.g. CARD, WIRE, PIX). The
	// server sends the same value as Scheme under this former name.
	TransactionType string `json:"transactionType"`

	// MatchedRuleIDs are the rules that matched (UUID strings).
	MatchedRuleIDs []string `json:"matchedRuleIds"`

	// ExceededLimitIDs are the limits the transaction exceeded (UUID strings).
	ExceededLimitIDs []string `json:"exceededLimitIds"`

	// ProcessingTimeMs is the evaluation duration in milliseconds (display float).
	ProcessingTimeMs float64 `json:"processingTimeMs"`

	// CreatedAt is when the record was stored.
	CreatedAt time.Time `json:"createdAt"`
}

// LimitUsageDetail is one limit's usage against a transaction. LimitAmount,
// CurrentUsage, and AttemptedAmount are exact decimal money (quoted strings on
// the wire), NEVER float. Exceeded/Skipped are the per-limit outcome flags.
type LimitUsageDetail struct {
	// LimitID is the limit this detail describes (UUID).
	LimitID string `json:"limitId"`

	// LimitAmount is the limit ceiling as exact decimal money.
	LimitAmount decimal.Decimal `json:"limitAmount"`

	// CurrentUsage is the usage already accrued in the window (decimal money).
	CurrentUsage decimal.Decimal `json:"currentUsage"`

	// AttemptedAmount is the amount this transaction would add (decimal money).
	AttemptedAmount decimal.Decimal `json:"attemptedAmount"`

	// Exceeded reports whether this limit would be breached.
	Exceeded bool `json:"exceeded"`

	// Period is the accrual window (server-defined).
	Period string `json:"period"`

	// Scope is the matched scope descriptor (server-defined).
	Scope string `json:"scope"`

	// SkipReason explains why the limit was skipped, when applicable.
	SkipReason *string `json:"skipReason,omitempty"`

	// Skipped reports whether the limit was skipped during evaluation.
	Skipped *bool `json:"skipped,omitempty"`

	// ReceivedFunds is the RECEIVED_FUNDS detail a reserve stored; nil otherwise.
	ReceivedFunds *ReceivedFundsUsageDetail `json:"receivedFunds,omitempty"`
}

// PolicyEvaluation is the evaluation of one policy in a stored validation, with
// the verdict of each control it ran. Mirrors the generated
// gentracer.PolicyEvaluation.
type PolicyEvaluation struct {
	// PolicyID is the evaluated policy. Empty for the active rules and limits
	// evaluated as one.
	PolicyID string `json:"policyId"`

	// Revision is the revision of the evaluated policy. Zero for the active
	// rules and limits evaluated as one.
	Revision int `json:"revision"`

	// Controls is the evaluation of each control of the policy.
	Controls []ControlEvaluation `json:"controls"`
}

// ControlEvaluation is the evaluation of one control (RULES or LIMITS) inside a
// policy. Mirrors the generated gentracer.ControlEvaluation, with the ids as
// plain strings.
type ControlEvaluation struct {
	// Control is the control evaluated: RULES or LIMITS.
	Control string `json:"control"`

	// Verdict is what the control decided: ALLOW, DENY, REVIEW or NOT_EVALUATED.
	Verdict string `json:"verdict"`

	// Instruction is what the caller does with the verdict: ENFORCE, ADVISORY,
	// AUDIT or OFF. An OFF binding under the ENFORCE fallback is applied and
	// reported as AUDIT.
	Instruction string `json:"instruction"`

	// Effect is this control's contribution: REFUSE when the instruction is
	// ENFORCE and the verdict is DENY or REVIEW, PROCEED otherwise.
	Effect string `json:"effect"`

	// DecidedBy are the rules (RULES control) or limits (LIMITS control) that
	// produced the verdict (UUID strings).
	DecidedBy []string `json:"decidedBy"`

	// BindingID is the binding that decided the instruction. Absent when it came
	// from the fallback mode.
	BindingID *string `json:"bindingId,omitempty"`
}

// ValidationSource is the outcome for one source of a reserve with more than
// one source. Amount is exact decimal money (a quoted string on the wire),
// NEVER float. Mirrors the generated gentracer.ValidationSource.
type ValidationSource struct {
	// AccountID is the source account. Empty for the entry that groups the
	// external legs.
	AccountID string `json:"accountId"`

	// AccountType is the optional source account type.
	AccountType *string `json:"accountType,omitempty"`

	// SegmentID is the optional segment of the source.
	SegmentID *string `json:"segmentId,omitempty"`

	// PortfolioID is the optional portfolio of the source.
	PortfolioID *string `json:"portfolioId,omitempty"`

	// Amount is the source amount as exact decimal money.
	Amount decimal.Decimal `json:"amount"`

	// Decision is the optional verdict for this source (ALLOW, DENY, REVIEW).
	Decision *string `json:"decision,omitempty"`

	// MatchedRuleIDs is the one rule behind the rules' verdict for this source
	// (Midaz 4.7.0 and later); nil when no rule decided it.
	MatchedRuleIDs []string `json:"matchedRuleIds,omitempty"`

	// ExceededLimitIDs are the limits this source exceeded (UUID strings).
	ExceededLimitIDs []string `json:"exceededLimitIds,omitempty"`
}

// ValidationsListOpts is the typed options struct for the validations cursor
// list. It embeds CursorListOpts for the shared cursor/sort-order/date fields,
// adds SortBy, and attaches a typed Filters sub-struct.
//
// Unlike the rules and limits lists, this endpoint HAS native start_date/end_date
// query slots, so date filtering IS supported. But the tracer server strict-parses
// those dates as RFC3339 — diverging from the ledger plane, which also takes a
// bare YYYY-MM-DD — so Validate uses ValidateCursorListOptsRFC3339Dates (not
// the plain ValidateCursorListOpts, and not the NoDates variant). Callers must
// pass RFC3339 (e.g. 2026-01-01T00:00:00Z), never a bare date.
type ValidationsListOpts struct {
	CursorListOpts

	// SortBy names the sort field (created_at, processing_time_ms), verbatim; Midaz
	// 4.7.0 and later refuses processing_time_ms when the dates reach an archived
	// day (422, code 0588). Empty is the server default.
	SortBy string

	// Filters narrows the result set. Zero value means no narrowing.
	Filters ValidationsFilters
}

// ValidationsFilters is the typed filter set for the validations endpoint. Each
// field maps to a native query-param slot on the generated ListValidationsParams.
type ValidationsFilters struct {
	Decision        string
	AccountID       string
	MatchedRuleID   string
	ExceededLimitID string
	SegmentID       string
	PortfolioID     string
	TransactionType string // sent as transaction_type; the server reads it as the former name of Scheme, and when both are sent they must carry the same value

	// Scheme narrows to a payment scheme (e.g. PIX), sent as the scheme query
	// parameter verbatim; the server trims, upper-cases and validates it, and
	// refuses a value out of its format. When TransactionType is also sent,
	// both must carry the same value. Empty means no filter.
	Scheme string

	// TransactionID narrows to the validations a reservation decided on for that
	// ledger transaction, sent as transaction_id. It MUST be a UUID in its
	// 36-character hyphenated form (either letter case); Validate refuses any
	// other value before the request is sent. Empty means no filter.
	TransactionID string
}

// Validate enforces the shared cursor-list preconditions (limit bounds, sort
// direction, date range). Date filtering IS supported here — the generated
// ListValidationsParams has native start_date/end_date slots — but the tracer
// server strict-parses those as RFC3339, so this defers to
// ValidateCursorListOptsRFC3339Dates (diverging from the ledger plane, which
// also takes a bare YYYY-MM-DD). Filters.TransactionID, when set, must be a
// UUID. The other
// filter values are passed through; the server validates them.
func (o ValidationsListOpts) Validate() error {
	const operation = "ValidationsListOpts.Validate"

	if err := ValidateCursorListOptsRFC3339Dates(operation, o.CursorListOpts); err != nil {
		return err
	}

	// Filled is tested without trimming, as on the other filters: a value of
	// only spaces is a value the caller set, and it is not a UUID.
	if o.Filters.TransactionID != "" && !validation.IsValidUUID(o.Filters.TransactionID) {
		return sdkerrors.NewValidationError(operation,
			"TransactionID must be a valid UUID", fmt.Errorf("got %q", o.Filters.TransactionID))
	}

	return nil
}
