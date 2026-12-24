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
	"github.com/shopspring/decimal"
)

// Limit type enum. A limit's LimitType selects the accrual window the server
// resets usage on. The server is the sole authority; the SDK validates against
// this closed set to fail fast before the round trip.
const (
	LimitTypeDaily          = "DAILY"
	LimitTypeWeekly         = "WEEKLY"
	LimitTypeMonthly        = "MONTHLY"
	LimitTypePerTransaction = "PER_TRANSACTION"
	LimitTypeCustom         = "CUSTOM"
	LimitTypeReceivedFunds  = "RECEIVED_FUNDS"
	LimitTypeInterval       = "INTERVAL"
)

// CountPer values: what a count limit keeps one counter for. COUNTERPARTY counts
// only reservations that carry the counterparty account key the rail guard sends;
// a counterparty the ledger path declares does not count.
const (
	LimitCountPerScope        = "SCOPE"
	LimitCountPerAccount      = "ACCOUNT"
	LimitCountPerCounterparty = "COUNTERPARTY"
)

const (
	maxLimitNameLength        = 255
	maxLimitDescriptionLength = 1000
	maxLimitScopes            = 100
	assetCodeLength           = 3
)

// Limit is the SDK-native tracer limit: a MaxAmount ceiling in an Asset,
// accrued over a LimitType window and scoped by one or more Scopes, with a
// DRAFT → ACTIVE → INACTIVE lifecycle. The wire shape mirrors the generated
// gentracer.Limit (camelCase tags, limitId as the identity field).
//
// MaxAmount is a shopspring/decimal.Decimal, NEVER a float: money must never
// round-trip through binary floating point. The wire encodes it as a quoted
// string and shopspring's default marshal is string-quoted, so the value
// survives create → decode at full precision.
type Limit struct {
	// ID is the server-issued limit identity (UUID).
	ID string `json:"limitId"`

	// Name is the human-readable limit name.
	Name string `json:"name"`

	// Description is an optional free-form description.
	Description *string `json:"description,omitempty"`

	// LimitType is the accrual window (DAILY, WEEKLY, MONTHLY, PER_TRANSACTION,
	// CUSTOM, RECEIVED_FUNDS, INTERVAL). Immutable after create — see UpdateLimitInput.
	LimitType string `json:"limitType"`

	// MaxAmount is the ceiling, as exact decimal money (never float).
	MaxAmount decimal.Decimal `json:"maxAmount"`

	// CountPer, when set, makes the limit count operations: MaxAmount is then the
	// maximum number of operations (a whole number) and the value is SCOPE,
	// ACCOUNT or COUNTERPARTY. COUNTERPARTY counts only reservations that carry the
	// counterparty account key the rail guard sends; a counterparty the ledger path
	// declares does not count.
	// Immutable after create (needs a Tracer that supports count limits).
	CountPer *string `json:"countPer,omitempty"`

	// IntervalMinutes is the bucket length of an INTERVAL limit, 1 to 10080
	// minutes. Immutable after create (needs a Tracer that supports count limits).
	IntervalMinutes *int `json:"intervalMinutes,omitempty"`

	// Asset is the ISO-4217 asset code. Immutable after create.
	Asset string `json:"asset"`

	// Scopes narrows the transactions this limit applies to (1-100 entries).
	Scopes []Scope `json:"scopes,omitempty"`

	// Status is the lifecycle state (DRAFT, ACTIVE, INACTIVE).
	Status string `json:"status"`

	// ActiveTimeStart bounds the daily active window start (HH:MM, optional).
	ActiveTimeStart *string `json:"activeTimeStart,omitempty"`

	// ActiveTimeEnd bounds the daily active window end (HH:MM, optional).
	ActiveTimeEnd *string `json:"activeTimeEnd,omitempty"`

	// CustomStartDate is the CUSTOM-window lower bound (optional).
	CustomStartDate *time.Time `json:"customStartDate,omitempty"`

	// CustomEndDate is the CUSTOM-window upper bound (optional).
	CustomEndDate *time.Time `json:"customEndDate,omitempty"`

	// ResetAt is when the current accrual window next resets.
	ResetAt *time.Time `json:"resetAt,omitempty"`

	// ResetTime is the time of day the accrual window resets (e.g. 09:00). Nil
	// when the server does not send it. Set it with CreateLimitInput.ResetTime;
	// UpdateLimitInput never carries it.
	ResetTime *string `json:"resetTime,omitempty"`

	// OvernightWindowWithoutResetTime is read-only. True when this DAILY, WEEKLY
	// or MONTHLY limit has an active window containing midnight UTC and no
	// ResetTime, so up to twice MaxAmount can pass in that window.
	OvernightWindowWithoutResetTime bool `json:"overnightWindowWithoutResetTime,omitempty"`

	// TimeZone is the IANA zone of a RECEIVED_FUNDS limit; empty on other types.
	// Immutable after create.
	TimeZone string `json:"timeZone,omitempty"`

	// ReceivedFunds is the RECEIVED_FUNDS block; nil on other types.
	ReceivedFunds *ReceivedFundsConfig `json:"receivedFunds,omitempty"`

	// OrganizationID is as in Rule.OrganizationID, set through Policies.SetLimits; always
	// nil on a RECEIVED_FUNDS limit, which belongs to the whole client.
	OrganizationID *string `json:"organizationId,omitempty"`

	// CurrentVersion is the version evaluation reads (Midaz 4.7.0 and later).
	CurrentVersion *int64 `json:"currentVersion,omitempty"`

	// DraftVersion is the pending unpublished version, when there is one (Midaz
	// 4.7.0 and later).
	DraftVersion *int64 `json:"draftVersion,omitempty"`

	// CreatedAt is the creation timestamp.
	CreatedAt time.Time `json:"createdAt"`

	// UpdatedAt is the last-update timestamp.
	UpdatedAt time.Time `json:"updatedAt"`
}

// UsageSnapshot is the point-in-time usage of a limit: how much of MaxAmount is
// consumed in the current window. CurrentUsage and LimitAmount are exact decimal
// money; UtilizationPercent is a display ratio (CurrentUsage/LimitAmount) and is
// a float64 by design — it is never used to move money.
type UsageSnapshot struct {
	// LimitID is the limit this snapshot describes (UUID).
	LimitID string `json:"limitId"`

	// CurrentUsage is the amount consumed in the current window (decimal money).
	CurrentUsage decimal.Decimal `json:"currentUsage"`

	// LimitAmount is the ceiling for the current window (decimal money).
	LimitAmount decimal.Decimal `json:"limitAmount"`

	// UtilizationPercent is the display ratio CurrentUsage/LimitAmount. Float64
	// is fine: it is a presentation value, never a money path.
	UtilizationPercent float64 `json:"utilizationPercent"`

	// NearLimit flags that usage is close to the ceiling.
	NearLimit bool `json:"nearLimit"`

	// ResetAt is when the current window resets.
	ResetAt *time.Time `json:"resetAt,omitempty"`

	// ReceivedFunds is the account's RECEIVED_FUNDS block; nil for other types.
	ReceivedFunds *ReceivedFundsUsage `json:"receivedFunds,omitempty"`
}

// CreateLimitInput is the SDK-native limit creation payload. Name, LimitType,
// MaxAmount, Asset, and at least one Scope are required. The date fields are
// wire strings on input (the server parses them). RECEIVED_FUNDS instead needs
// MaxAmount zero, a time zone and a block; scopes are optional.
type CreateLimitInput struct {
	Name            string          `json:"name"`
	Description     *string         `json:"description,omitempty"`
	LimitType       string          `json:"limitType"`
	MaxAmount       decimal.Decimal `json:"maxAmount"`
	Asset           string          `json:"asset"`
	Scopes          []Scope         `json:"scopes,omitempty"`
	ActiveTimeStart *string         `json:"activeTimeStart,omitempty"`
	ActiveTimeEnd   *string         `json:"activeTimeEnd,omitempty"`
	CustomStartDate *string         `json:"customStartDate,omitempty"`
	CustomEndDate   *string         `json:"customEndDate,omitempty"`

	// ResetTime is the UTC time of day (HH:MM) the window resets. Required (0611)
	// for a DAILY, WEEKLY or MONTHLY limit whose active window contains midnight
	// UTC. Immutable after create.
	ResetTime *string `json:"resetTime,omitempty"`

	// TimeZone is the IANA zone of a RECEIVED_FUNDS limit's hours. Immutable
	// after create; leave empty for every other type.
	TimeZone string `json:"timeZone,omitempty"`

	// CountPer, when set, makes the limit count operations: MaxAmount is then the
	// maximum number of operations (a whole number) and the value is SCOPE,
	// ACCOUNT or COUNTERPARTY. COUNTERPARTY counts only reservations that carry the
	// counterparty account key the rail guard sends; a counterparty the ledger path
	// declares does not count.
	// Immutable after create (needs a Tracer that supports count limits).
	CountPer *string `json:"countPer,omitempty"`

	// IntervalMinutes is the bucket length of an INTERVAL limit, 1 to 10080
	// minutes. Immutable after create (needs a Tracer that supports count limits).
	IntervalMinutes *int `json:"intervalMinutes,omitempty"`

	// ReceivedFunds is the RECEIVED_FUNDS block, required for that type only.
	ReceivedFunds *ReceivedFundsConfig `json:"receivedFunds,omitempty"`
}

// NewCreateLimitInput builds a limit creation payload with the required fields.
func NewCreateLimitInput(name, limitType string, maxAmount decimal.Decimal, asset string) *CreateLimitInput {
	return &CreateLimitInput{
		Name:      name,
		LimitType: limitType,
		MaxAmount: maxAmount,
		Asset:     asset,
	}
}

// WithDescription sets the optional description.
func (input *CreateLimitInput) WithDescription(description string) *CreateLimitInput {
	if input == nil {
		return nil
	}

	input.Description = &description

	return input
}

// WithScopes replaces the scope set.
func (input *CreateLimitInput) WithScopes(scopes []Scope) *CreateLimitInput {
	if input == nil {
		return nil
	}

	input.Scopes = scopes

	return input
}

// WithScope appends a single scope.
func (input *CreateLimitInput) WithScope(scope Scope) *CreateLimitInput {
	if input == nil {
		return nil
	}

	input.Scopes = append(input.Scopes, scope)

	return input
}

// WithActiveTimeWindow sets the daily active window (HH:MM strings).
func (input *CreateLimitInput) WithActiveTimeWindow(start, end string) *CreateLimitInput {
	if input == nil {
		return nil
	}

	input.ActiveTimeStart = &start
	input.ActiveTimeEnd = &end

	return input
}

// WithResetTime sets the UTC time of day (HH:MM) the window resets.
func (input *CreateLimitInput) WithResetTime(resetTime string) *CreateLimitInput {
	if input == nil {
		return nil
	}

	input.ResetTime = &resetTime

	return input
}

// WithCountPer makes the limit count operations per SCOPE, ACCOUNT or
// COUNTERPARTY; MaxAmount is then the maximum number of operations. COUNTERPARTY
// counts only reservations that carry the counterparty account key the rail
// guard sends; a counterparty the ledger path declares does not count.
func (input *CreateLimitInput) WithCountPer(per string) *CreateLimitInput {
	if input == nil {
		return nil
	}

	input.CountPer = &per

	return input
}

// WithIntervalMinutes sets the bucket length of an INTERVAL limit, in minutes.
func (input *CreateLimitInput) WithIntervalMinutes(minutes int) *CreateLimitInput {
	if input == nil {
		return nil
	}

	input.IntervalMinutes = &minutes

	return input
}

// WithReceivedFunds sets the RECEIVED_FUNDS time zone and block. Leave MaxAmount
// at zero for this type.
func (input *CreateLimitInput) WithReceivedFunds(timeZone string, cfg ReceivedFundsConfig) *CreateLimitInput {
	if input == nil {
		return nil
	}

	input.TimeZone = timeZone
	input.ReceivedFunds = &cfg

	return input
}

// WithCustomDateRange sets the CUSTOM-window date bounds (wire date strings).
func (input *CreateLimitInput) WithCustomDateRange(start, end string) *CreateLimitInput {
	if input == nil {
		return nil
	}

	input.CustomStartDate = &start
	input.CustomEndDate = &end

	return input
}

// Validate enforces SDK-side preconditions before the round trip: Name 1-255,
// LimitType in the closed enum, MaxAmount strictly positive, Asset exactly 3
// chars, 1-100 scopes.
func (input *CreateLimitInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	validateLimitName(&errs, input.Name)
	validateLimitType(&errs, input.LimitType)
	validateLimitAsset(&errs, input.Asset)

	// The type decides which fields apply, as on the server.
	if input.LimitType == LimitTypeReceivedFunds {
		validateReceivedFundsCreate(&errs, input)
	} else {
		validateLimitMaxAmount(&errs, input.MaxAmount)
		validateLimitScopes(&errs, input.Scopes)
	}

	if input.CountPer != nil {
		switch *input.CountPer {
		case LimitCountPerScope, LimitCountPerAccount, LimitCountPerCounterparty:
		default:
			errs.Append("countPer", fmt.Sprintf("must be one of %s, %s, %s",
				LimitCountPerScope, LimitCountPerAccount, LimitCountPerCounterparty))
		}
	}

	if input.Description != nil && len(*input.Description) > maxLimitDescriptionLength {
		errs.Append("description", fmt.Sprintf("must be at most %d characters", maxLimitDescriptionLength))
	}

	return errs.OrNil()
}

// UpdateLimitInput is the PATCH payload for a limit. It deliberately OMITS
// LimitType and Asset: those are immutable after create and the server
// rejects any update body containing either with a 400 (ErrLimitImmutableField).
// Because the fields do not exist here, the marshaled body can never carry them.
//
// Every field is a pointer: nil means "leave unchanged". MarshalJSON emits only
// the set fields (omit-unset) and Validate rejects a no-op PATCH.
type UpdateLimitInput struct {
	Name            *string          `json:"-"`
	Description     *string          `json:"-"`
	MaxAmount       *decimal.Decimal `json:"-"`
	Scopes          *[]Scope         `json:"-"`
	ActiveTimeStart *string          `json:"-"`
	ActiveTimeEnd   *string          `json:"-"`
	CustomStartDate *string          `json:"-"`
	CustomEndDate   *string          `json:"-"`

	// ReceivedFunds replaces the whole RECEIVED_FUNDS block (Midaz 4.8.0 and
	// later). The time zone is immutable and has no field here. Leave MaxAmount
	// unset for this type: the server refuses a non-zero one.
	ReceivedFunds *ReceivedFundsConfig `json:"-"`

	// Draft writes the change as the draft version instead of applying it at once
	// (Midaz 4.7.0 and later), sent as the draft query parameter. A Tracer older
	// than 4.7.0 applies it at once: a nil DraftVersion in the answer means so.
	Draft bool `json:"-"`

	// DraftVersion is the version the edit was built on: the pending draft, else
	// the current version (Midaz 4.7.0 and later). When a change of the limit fields
	// would build on another one, the server answers 409 (0603) and writes
	// nothing. Name and description are not versioned and change whatever this
	// says, and a Tracer without the check (older than 4.7.0, including its
	// release candidates up to rc.3) ignores it and applies the edit. An edit that
	// carries it is sent once, never resent by the retry layer. Zero builds on
	// whatever is pending.
	DraftVersion int64 `json:"-"`
}

// NewUpdateLimitInput builds an empty limit update payload.
func NewUpdateLimitInput() *UpdateLimitInput {
	return &UpdateLimitInput{}
}

// WithName sets the name for update.
func (input *UpdateLimitInput) WithName(name string) *UpdateLimitInput {
	if input == nil {
		return nil
	}

	input.Name = &name

	return input
}

// WithDescription sets the description for update.
func (input *UpdateLimitInput) WithDescription(description string) *UpdateLimitInput {
	if input == nil {
		return nil
	}

	input.Description = &description

	return input
}

// WithMaxAmount sets the ceiling for update (exact decimal money).
func (input *UpdateLimitInput) WithMaxAmount(maxAmount decimal.Decimal) *UpdateLimitInput {
	if input == nil {
		return nil
	}

	input.MaxAmount = &maxAmount

	return input
}

// WithScopes sets the scope set for update.
func (input *UpdateLimitInput) WithScopes(scopes []Scope) *UpdateLimitInput {
	if input == nil {
		return nil
	}

	input.Scopes = &scopes

	return input
}

// WithActiveTimeWindow sets the daily active window for update (HH:MM strings).
func (input *UpdateLimitInput) WithActiveTimeWindow(start, end string) *UpdateLimitInput {
	if input == nil {
		return nil
	}

	input.ActiveTimeStart = &start
	input.ActiveTimeEnd = &end

	return input
}

// WithCustomDateRange sets the CUSTOM-window date bounds for update (wire date strings).
func (input *UpdateLimitInput) WithCustomDateRange(start, end string) *UpdateLimitInput {
	if input == nil {
		return nil
	}

	input.CustomStartDate = &start
	input.CustomEndDate = &end

	return input
}

// AsDraft writes the content change as a draft version (Midaz 4.7.0 and later).
func (input *UpdateLimitInput) AsDraft() *UpdateLimitInput {
	if input == nil {
		return nil
	}

	input.Draft = true

	return input
}

// WithReceivedFunds replaces the RECEIVED_FUNDS block.
func (input *UpdateLimitInput) WithReceivedFunds(cfg ReceivedFundsConfig) *UpdateLimitInput {
	if input == nil {
		return nil
	}

	input.ReceivedFunds = &cfg

	return input
}

// isEmpty reports whether the PATCH carries no changes (a no-op update).
func (input *UpdateLimitInput) isEmpty() bool {
	if input == nil {
		return true
	}

	return input.Name == nil &&
		input.Description == nil &&
		input.MaxAmount == nil &&
		input.Scopes == nil &&
		input.ActiveTimeStart == nil &&
		input.ActiveTimeEnd == nil &&
		input.CustomStartDate == nil &&
		input.CustomEndDate == nil &&
		input.ReceivedFunds == nil
}

// Validate rejects an empty PATCH and checks each set field against the same
// bounds as create (LimitType and Asset are absent — immutable).
func (input *UpdateLimitInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	if input.isEmpty() {
		return errors.New("empty update payload not allowed")
	}

	var errs validation.FieldErrors

	if input.Name != nil {
		validateLimitName(&errs, *input.Name)
	}

	if input.MaxAmount != nil {
		validateLimitMaxAmount(&errs, *input.MaxAmount)
	}

	if input.Scopes != nil {
		validateLimitScopes(&errs, *input.Scopes)
	}

	if input.Description != nil && len(*input.Description) > maxLimitDescriptionLength {
		errs.Append("description", fmt.Sprintf("must be at most %d characters", maxLimitDescriptionLength))
	}

	return errs.OrNil()
}

// MarshalJSON emits only the fields explicitly set on the PATCH input, under
// their server wire names. LimitType and Asset are structurally absent, so
// the body can never carry an immutable field.
func (input *UpdateLimitInput) MarshalJSON() ([]byte, error) {
	if input == nil {
		return []byte("null"), nil
	}

	payload := map[string]any{}

	if input.Name != nil {
		payload["name"] = input.Name
	}

	if input.Description != nil {
		payload["description"] = input.Description
	}

	if input.MaxAmount != nil {
		payload["maxAmount"] = input.MaxAmount
	}

	if input.Scopes != nil {
		payload["scopes"] = input.Scopes
	}

	if input.ActiveTimeStart != nil {
		payload["activeTimeStart"] = input.ActiveTimeStart
	}

	if input.ActiveTimeEnd != nil {
		payload["activeTimeEnd"] = input.ActiveTimeEnd
	}

	if input.CustomStartDate != nil {
		payload["customStartDate"] = input.CustomStartDate
	}

	if input.CustomEndDate != nil {
		payload["customEndDate"] = input.CustomEndDate
	}

	if input.ReceivedFunds != nil {
		payload["receivedFunds"] = input.ReceivedFunds
	}

	return json.Marshal(payload)
}

// LimitsListOpts is the typed options struct for the limits cursor list. It
// embeds CursorListOpts for the shared cursor/sort-order/date fields, adds SortBy
// (the tracer accepts a sort_by field), and attaches a typed Filters sub-struct
// carrying only the filters the limits endpoint honors.
//
// This is a CURSOR-PAGINATED endpoint: no Page or Offset. Iterate by passing
// back the previous response's NextCursor.
type LimitsListOpts struct {
	CursorListOpts

	// SortBy names the sort field (created_at, updated_at, name, max_amount).
	// Empty falls back to the server default. Passed through verbatim.
	SortBy string

	// Filters narrows the result set. Zero value means no narrowing.
	Filters LimitsFilters
}

// LimitsFilters is the typed filter set for the limits endpoint. Each field maps
// to a native query-param slot on the generated ListLimitsParams.
type LimitsFilters struct {
	Name            string
	Status          string
	LimitType       string
	AccountID       string
	SegmentID       string
	PortfolioID     string
	MerchantID      string
	TransactionType string // sent as transaction_type; the server reads it as the former name of Scheme, and when both are sent they must carry the same value
	SubType         string

	// Scheme narrows to a payment scheme (e.g. PIX), sent as the scheme query
	// parameter verbatim; the server trims, upper-cases and validates it, and
	// refuses a value out of its format. When TransactionType is also sent,
	// both must carry the same value. Empty means no filter.
	Scheme string
}

// Validate enforces the shared cursor-list preconditions (limit bounds, sort
// direction) and REJECTS any date filter: the generated ListLimitsParams has no
// start_date/end_date slot, so a date would validate then silently drop,
// returning the full unfiltered set. Filter values are passed through — the
// server validates them.
func (o LimitsListOpts) Validate() error {
	return ValidateCursorListOptsNoDates("LimitsListOpts.Validate", o.CursorListOpts)
}

func validateLimitName(errs *validation.FieldErrors, name string) {
	trimmed := strings.TrimSpace(name)

	switch {
	case trimmed == "":
		errs.Append("name", "is required")
	case len(name) > maxLimitNameLength:
		errs.Append("name", fmt.Sprintf("must be at most %d characters", maxLimitNameLength))
	}
}

func validateLimitType(errs *validation.FieldErrors, limitType string) {
	switch limitType {
	case LimitTypeDaily, LimitTypeWeekly, LimitTypeMonthly, LimitTypePerTransaction, LimitTypeCustom, LimitTypeReceivedFunds, LimitTypeInterval:
	default:
		errs.Append("limitType", fmt.Sprintf("must be one of %s, %s, %s, %s, %s, %s, %s",
			LimitTypeDaily, LimitTypeWeekly, LimitTypeMonthly, LimitTypePerTransaction, LimitTypeCustom, LimitTypeReceivedFunds, LimitTypeInterval))
	}
}

func validateLimitMaxAmount(errs *validation.FieldErrors, maxAmount decimal.Decimal) {
	if !maxAmount.GreaterThan(decimal.Zero) {
		errs.Append("maxAmount", "must be greater than zero")
	}
}

func validateLimitAsset(errs *validation.FieldErrors, asset string) {
	if len(asset) != assetCodeLength {
		errs.Append("asset", fmt.Sprintf("must be exactly %d characters", assetCodeLength))
	}
}

func validateLimitScopes(errs *validation.FieldErrors, scopes []Scope) {
	switch {
	case len(scopes) == 0:
		errs.Append("scopes", "at least one scope is required")
	case len(scopes) > maxLimitScopes:
		errs.Append("scopes", fmt.Sprintf("must be at most %d entries", maxLimitScopes))
	}
}
