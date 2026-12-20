package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation/core"
)

const maxLedgerNameLength = 256

// Ledger is the SDK-native ledger response type (Track 7E — audit 7.1).
type Ledger struct {
	ID             string          `json:"id" example:"00000000-0000-0000-0000-000000000000" format:"uuid"`
	Name           string          `json:"name" example:"Treasury Operations" maxLength:"256"`
	OrganizationID string          `json:"organizationId" example:"00000000-0000-0000-0000-000000000000" format:"uuid"`
	Status         Status          `json:"status"`
	CreatedAt      time.Time       `json:"createdAt" example:"2021-01-01T00:00:00Z" format:"date-time"`
	UpdatedAt      time.Time       `json:"updatedAt" example:"2021-01-01T00:00:00Z" format:"date-time"`
	DeletedAt      *time.Time      `json:"deletedAt" example:"2021-01-01T00:00:00Z" format:"date-time"`
	Metadata       map[string]any  `json:"metadata,omitempty"`
	Settings       *LedgerSettings `json:"settings,omitempty"`
}

// LedgerSettings is the SDK-native ledger settings response type. It mirrors the
// generated wire shape: accounting validation, transaction-level override
// policy, and tracer behavior are required blocks (non-pointer); the
// cross-ledger and balances blocks are optional (pointer) and omitted from the
// wire body when nil, so a creation payload that does not set them is
// unchanged.
type LedgerSettings struct {
	Accounting AccountingValidation `json:"accounting"`
	Overrides  OverridePolicy       `json:"overrides"`
	Tracer     TracerSettings       `json:"tracer"`
	// CrossLedger reports whether the ledger may take part in cross-ledger
	// transactions. It is nil when the server does not report the block, which
	// is distinct from a block with Enabled false. Requires Midaz v4.1.0 or
	// later.
	CrossLedger *CrossLedgerSettings `json:"crossLedger,omitempty"`
	// Balances reports how long deleted balances are kept before they are
	// archived. It is nil when the server does not report the block, which is
	// distinct from a block with DeletedRetentionDays 0. Because LedgerSettings
	// is also CreateLedgerInput.Settings, settings read from a ledger and reused
	// in a creation payload carry the retention along. Requires Midaz v4.5.0 or
	// later.
	Balances *BalanceRetentionSettings `json:"balances,omitempty"`
}

// CrossLedgerSettings is the cross-ledger settings block of a ledger. Requires
// Midaz v4.1.0 or later.
type CrossLedgerSettings struct {
	// Enabled reports whether the ledger may take part in cross-ledger
	// transactions.
	Enabled bool `json:"enabled"`
}

// BalanceRetentionSettings is the balances settings block of a ledger. Requires
// Midaz v4.5.0 or later.
type BalanceRetentionSettings struct {
	// DeletedRetentionDays is how many days a deleted balance is kept before it
	// is archived. The server accepts 0 to 3650 whole days; 0 keeps deleted
	// balances forever.
	DeletedRetentionDays int64 `json:"deletedRetentionDays"`
}

// AccountingValidation is the accounting-related validation settings struct.
type AccountingValidation struct {
	RequireHolder       bool `json:"requireHolder"`
	ValidateAccountType bool `json:"validateAccountType"`
	ValidateRoutes      bool `json:"validateRoutes"`
}

// OverridePolicy gates which transaction-level skips a ledger permits.
type OverridePolicy struct {
	AllowFeeSkip    bool `json:"allowFeeSkip"`
	AllowHolderSkip bool `json:"allowHolderSkip"`
	AllowTracerSkip bool `json:"allowTracerSkip"`

	// AllowDebtSettlementSkip permits skip.debtSettlement on a /v2 direct
	// (Midaz 4.8.0+). Omitted when false so a ledger create against an older
	// server, whose strict decoder refuses the key, is unchanged.
	AllowDebtSettlementSkip bool `json:"allowDebtSettlementSkip,omitempty"`
}

// TracerSettings configures the ledger's tracer failure posture, mode, timeout
// and flow.
type TracerSettings struct {
	FailPosture string `json:"failPosture"`
	Mode        string `json:"mode"`
	TimeoutMs   int64  `json:"timeoutMs"`

	// Flow (Midaz 4.7.0+; empty means "reserve"): "reserve" holds limit capacity
	// and Mode decides whether a deny blocks; "decide" has Tracer decide per
	// control, Mode covering controls no binding decides; its refusal blocks.
	// Mode off makes no call whatever the flow.
	Flow string `json:"flow,omitempty"`
}

// UpdateLedgerSettingsAccountingInput is the partial accounting settings payload.
type UpdateLedgerSettingsAccountingInput struct {
	RequireHolder       *bool `json:"requireHolder,omitempty"`
	ValidateAccountType *bool `json:"validateAccountType,omitempty"`
	ValidateRoutes      *bool `json:"validateRoutes,omitempty"`
}

// UpdateLedgerSettingsOverridesInput is the partial override-policy payload.
type UpdateLedgerSettingsOverridesInput struct {
	AllowFeeSkip    *bool `json:"allowFeeSkip,omitempty"`
	AllowHolderSkip *bool `json:"allowHolderSkip,omitempty"`
	AllowTracerSkip *bool `json:"allowTracerSkip,omitempty"`

	AllowDebtSettlementSkip *bool `json:"allowDebtSettlementSkip,omitempty"`
}

// UpdateLedgerSettingsTracerInput is the partial tracer-settings payload.
type UpdateLedgerSettingsTracerInput struct {
	FailPosture *string `json:"failPosture,omitempty"`
	Mode        *string `json:"mode,omitempty"`
	TimeoutMs   *int64  `json:"timeoutMs,omitempty"`
	Flow        *string `json:"flow,omitempty"`
}

// UpdateLedgerSettingsCrossLedgerInput is the partial cross-ledger settings
// payload. Requires Midaz v4.1.0 or later.
type UpdateLedgerSettingsCrossLedgerInput struct {
	// Enabled sets whether the ledger may take part in cross-ledger
	// transactions.
	Enabled *bool `json:"enabled,omitempty"`
}

// UpdateLedgerSettingsBalancesInput is the partial balances settings payload.
// Requires Midaz v4.5.0 or later.
type UpdateLedgerSettingsBalancesInput struct {
	// DeletedRetentionDays sets how many days a deleted balance is kept before
	// it is archived. The server accepts 0 to 3650 whole days; 0 keeps deleted
	// balances forever.
	DeletedRetentionDays *int64 `json:"deletedRetentionDays,omitempty"`
}

// UpdateLedgerSettingsInput is the partial ledger settings patch payload. It
// carries the accounting, overrides, tracer, crossLedger and balances settings
// blocks; each is omitted from the wire body until a setter touches it.
type UpdateLedgerSettingsInput struct {
	Accounting *UpdateLedgerSettingsAccountingInput `json:"accounting,omitempty"`
	Overrides  *UpdateLedgerSettingsOverridesInput  `json:"overrides,omitempty"`
	Tracer     *UpdateLedgerSettingsTracerInput     `json:"tracer,omitempty"`
	// CrossLedger is the cross-ledger block. Requires Midaz v4.1.0 or later;
	// an older server rejects a patch that carries it.
	CrossLedger *UpdateLedgerSettingsCrossLedgerInput `json:"crossLedger,omitempty"`
	// Balances is the balances retention block. Requires Midaz v4.5.0 or
	// later; an older server rejects a patch that carries it.
	Balances *UpdateLedgerSettingsBalancesInput `json:"balances,omitempty"`
}

// NewUpdateLedgerSettingsInput creates a new empty ledger settings patch.
func NewUpdateLedgerSettingsInput() *UpdateLedgerSettingsInput {
	return &UpdateLedgerSettingsInput{}
}

// WithRequireHolder sets the requireHolder accounting flag.
func (input *UpdateLedgerSettingsInput) WithRequireHolder(enabled bool) *UpdateLedgerSettingsInput {
	if input == nil {
		return nil
	}

	if input.Accounting == nil {
		input.Accounting = &UpdateLedgerSettingsAccountingInput{}
	}

	input.Accounting.RequireHolder = &enabled

	return input
}

// WithValidateAccountType sets the validateAccountType accounting flag.
func (input *UpdateLedgerSettingsInput) WithValidateAccountType(enabled bool) *UpdateLedgerSettingsInput {
	if input == nil {
		return nil
	}

	if input.Accounting == nil {
		input.Accounting = &UpdateLedgerSettingsAccountingInput{}
	}

	input.Accounting.ValidateAccountType = &enabled

	return input
}

// WithValidateRoutes sets the validateRoutes accounting flag.
func (input *UpdateLedgerSettingsInput) WithValidateRoutes(enabled bool) *UpdateLedgerSettingsInput {
	if input == nil {
		return nil
	}

	if input.Accounting == nil {
		input.Accounting = &UpdateLedgerSettingsAccountingInput{}
	}

	input.Accounting.ValidateRoutes = &enabled

	return input
}

// WithAllowFeeSkip sets the allowFeeSkip override flag.
func (input *UpdateLedgerSettingsInput) WithAllowFeeSkip(enabled bool) *UpdateLedgerSettingsInput {
	if input == nil {
		return nil
	}

	if input.Overrides == nil {
		input.Overrides = &UpdateLedgerSettingsOverridesInput{}
	}

	input.Overrides.AllowFeeSkip = &enabled

	return input
}

// WithAllowHolderSkip sets the allowHolderSkip override flag.
func (input *UpdateLedgerSettingsInput) WithAllowHolderSkip(enabled bool) *UpdateLedgerSettingsInput {
	if input == nil {
		return nil
	}

	if input.Overrides == nil {
		input.Overrides = &UpdateLedgerSettingsOverridesInput{}
	}

	input.Overrides.AllowHolderSkip = &enabled

	return input
}

// WithAllowTracerSkip sets the allowTracerSkip override flag.
func (input *UpdateLedgerSettingsInput) WithAllowTracerSkip(enabled bool) *UpdateLedgerSettingsInput {
	if input == nil {
		return nil
	}

	if input.Overrides == nil {
		input.Overrides = &UpdateLedgerSettingsOverridesInput{}
	}

	input.Overrides.AllowTracerSkip = &enabled

	return input
}

// WithAllowDebtSettlementSkip sets the allowDebtSettlementSkip override flag.
func (input *UpdateLedgerSettingsInput) WithAllowDebtSettlementSkip(enabled bool) *UpdateLedgerSettingsInput {
	if input == nil {
		return nil
	}

	if input.Overrides == nil {
		input.Overrides = &UpdateLedgerSettingsOverridesInput{}
	}

	input.Overrides.AllowDebtSettlementSkip = &enabled

	return input
}

// WithTracerFailPosture sets the tracer failPosture.
func (input *UpdateLedgerSettingsInput) WithTracerFailPosture(posture string) *UpdateLedgerSettingsInput {
	if input == nil {
		return nil
	}

	if input.Tracer == nil {
		input.Tracer = &UpdateLedgerSettingsTracerInput{}
	}

	input.Tracer.FailPosture = &posture

	return input
}

// WithTracerMode sets the tracer mode.
func (input *UpdateLedgerSettingsInput) WithTracerMode(mode string) *UpdateLedgerSettingsInput {
	if input == nil {
		return nil
	}

	if input.Tracer == nil {
		input.Tracer = &UpdateLedgerSettingsTracerInput{}
	}

	input.Tracer.Mode = &mode

	return input
}

// WithTracerFlow sets the tracer flow, "reserve" or "decide". Midaz 4.7.0 and
// later; an older server refuses the field.
func (input *UpdateLedgerSettingsInput) WithTracerFlow(flow string) *UpdateLedgerSettingsInput {
	if input == nil {
		return nil
	}

	if input.Tracer == nil {
		input.Tracer = &UpdateLedgerSettingsTracerInput{}
	}

	input.Tracer.Flow = &flow

	return input
}

// WithTracerTimeoutMs sets the tracer timeoutMs.
func (input *UpdateLedgerSettingsInput) WithTracerTimeoutMs(ms int64) *UpdateLedgerSettingsInput {
	if input == nil {
		return nil
	}

	if input.Tracer == nil {
		input.Tracer = &UpdateLedgerSettingsTracerInput{}
	}

	input.Tracer.TimeoutMs = &ms

	return input
}

// WithCrossLedgerEnabled sets the crossLedger enabled flag. Requires Midaz
// v4.1.0 or later; an older server rejects the field with a validation error.
func (input *UpdateLedgerSettingsInput) WithCrossLedgerEnabled(enabled bool) *UpdateLedgerSettingsInput {
	if input == nil {
		return nil
	}

	if input.CrossLedger == nil {
		input.CrossLedger = &UpdateLedgerSettingsCrossLedgerInput{}
	}

	input.CrossLedger.Enabled = &enabled

	return input
}

// WithBalancesDeletedRetentionDays sets the balances deletedRetentionDays, the
// number of days a deleted balance is kept before it is archived. The server
// accepts 0 to 3650 whole days; 0 keeps deleted balances forever and is sent
// explicitly. The SDK does not validate the range: the server answers a value
// outside it with a 400 and code 0176. Requires Midaz v4.5.0 or later; an older
// server rejects the field with a validation error.
func (input *UpdateLedgerSettingsInput) WithBalancesDeletedRetentionDays(days int64) *UpdateLedgerSettingsInput {
	if input == nil {
		return nil
	}

	if input.Balances == nil {
		input.Balances = &UpdateLedgerSettingsBalancesInput{}
	}

	input.Balances.DeletedRetentionDays = &days

	return input
}

// hasChanges reports whether any accounting field has been set.
func (input *UpdateLedgerSettingsAccountingInput) hasChanges() bool {
	if input == nil {
		return false
	}

	return input.RequireHolder != nil ||
		input.ValidateAccountType != nil ||
		input.ValidateRoutes != nil
}

// hasChanges reports whether any override-policy field has been set.
func (input *UpdateLedgerSettingsOverridesInput) hasChanges() bool {
	if input == nil {
		return false
	}

	return input.AllowFeeSkip != nil ||
		input.AllowHolderSkip != nil ||
		input.AllowTracerSkip != nil ||
		input.AllowDebtSettlementSkip != nil
}

// hasChanges reports whether any tracer field has been set.
func (input *UpdateLedgerSettingsTracerInput) hasChanges() bool {
	if input == nil {
		return false
	}

	return input.FailPosture != nil ||
		input.Mode != nil ||
		input.TimeoutMs != nil ||
		input.Flow != nil
}

// hasChanges reports whether the cross-ledger enabled flag has been set.
func (input *UpdateLedgerSettingsCrossLedgerInput) hasChanges() bool {
	if input == nil {
		return false
	}

	return input.Enabled != nil
}

// hasChanges reports whether the balances retention has been set.
func (input *UpdateLedgerSettingsBalancesInput) hasChanges() bool {
	if input == nil {
		return false
	}

	return input.DeletedRetentionDays != nil
}

// hasChanges reports whether any field on the patch has been set.
func (input *UpdateLedgerSettingsInput) hasChanges() bool {
	if input == nil {
		return false
	}

	return input.Accounting.hasChanges() ||
		input.Overrides.hasChanges() ||
		input.Tracer.hasChanges() ||
		input.CrossLedger.hasChanges() ||
		input.Balances.hasChanges()
}

// Validate validates the UpdateLedgerSettingsInput fields.
//
// An empty patch (no setters invoked) is rejected. The server treats an
// empty PATCH as a no-op which would silently mask a programming error,
// so the SDK refuses to send one.
func (input *UpdateLedgerSettingsInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	if !input.hasChanges() {
		return errors.New("empty update payload not allowed")
	}

	return nil
}

// CreateLedgerInput is the SDK-native ledger creation payload.
type CreateLedgerInput struct {
	Name     string          `json:"name" maxLength:"256"`
	Status   Status          `json:"status"`
	Metadata map[string]any  `json:"metadata"`
	Settings *LedgerSettings `json:"settings,omitempty"`
}

// UpdateLedgerInput is the SDK-native ledger patch payload.
type UpdateLedgerInput struct {
	Name     string         `json:"name" example:"Treasury Operations Global" maxLength:"256"`
	Status   Status         `json:"status"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// NewCreateLedgerInput creates a new CreateLedgerInput with required fields.
func NewCreateLedgerInput(name string) *CreateLedgerInput {
	return &CreateLedgerInput{
		Name: name,
	}
}

// WithStatus sets the status.
func (input *CreateLedgerInput) WithStatus(status Status) *CreateLedgerInput {
	if input == nil {
		return nil
	}

	input.Status = status

	return input
}

// WithMetadata sets the metadata.
func (input *CreateLedgerInput) WithMetadata(metadata map[string]any) *CreateLedgerInput {
	if input == nil {
		return nil
	}

	input.Metadata = cloneAnyMap(metadata)

	return input
}

// Validate validates the CreateLedgerInput fields.
func (input *CreateLedgerInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	name := strings.TrimSpace(input.Name)
	if name == "" {
		errs.Append("name", "is required")
	} else if len(name) > maxLedgerNameLength {
		errs.Append("name", fmt.Sprintf("must be at most %d characters", maxLedgerNameLength))
	}

	if input.Metadata != nil {
		if err := core.ValidateMetadata(input.Metadata); err != nil {
			errs.Append("metadata", "invalid: "+err.Error())
		}
	}

	return errs.OrNil()
}

// MarshalJSON omits optional create fields when callers leave them unset.
func (input *CreateLedgerInput) MarshalJSON() ([]byte, error) {
	if input == nil {
		return []byte("null"), nil
	}

	fields := map[string]any{}
	addStringField(fields, "name", input.Name)
	addStatusField(fields, input.Status)
	addMetadataField(fields, input.Metadata)

	if input.Settings != nil {
		fields["settings"] = input.Settings
	}

	return json.Marshal(fields)
}

// NewUpdateLedgerInput creates a new UpdateLedgerInput.
func NewUpdateLedgerInput() *UpdateLedgerInput {
	return &UpdateLedgerInput{}
}

// WithName sets the name for UpdateLedgerInput.
func (input *UpdateLedgerInput) WithName(name string) *UpdateLedgerInput {
	if input == nil {
		return nil
	}

	input.Name = name

	return input
}

// WithStatus sets the status for UpdateLedgerInput.
func (input *UpdateLedgerInput) WithStatus(status Status) *UpdateLedgerInput {
	if input == nil {
		return nil
	}

	input.Status = status

	return input
}

// WithMetadata sets the metadata for UpdateLedgerInput.
func (input *UpdateLedgerInput) WithMetadata(metadata map[string]any) *UpdateLedgerInput {
	if input == nil {
		return nil
	}

	input.Metadata = cloneAnyMap(metadata)

	return input
}

// Validate validates the UpdateLedgerInput fields.
//
// Empty-payload short-circuits; all other field violations accumulate.
func (input *UpdateLedgerInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	if !input.hasChanges() {
		return errors.New("empty update payload not allowed")
	}

	var errs validation.FieldErrors

	if input.Name != "" {
		trimmed := strings.TrimSpace(input.Name)
		switch {
		case trimmed == "":
			errs.Append("name", "must not be blank")
		case len(trimmed) > maxLedgerNameLength:
			errs.Append("name", fmt.Sprintf("must be at most %d characters", maxLedgerNameLength))
		}
	}

	if input.Metadata != nil {
		if err := core.ValidateMetadata(input.Metadata); err != nil {
			errs.Append("metadata", "invalid: "+err.Error())
		}
	}

	return errs.OrNil()
}

func (input *UpdateLedgerInput) hasChanges() bool {
	if input == nil {
		return false
	}

	return strings.TrimSpace(input.Name) != "" || !IsStatusEmpty(input.Status) || input.Metadata != nil
}

// MarshalJSON emits only fields explicitly set on the SDK PATCH input.
func (input *UpdateLedgerInput) MarshalJSON() ([]byte, error) {
	if input == nil {
		return []byte("null"), nil
	}

	fields := map[string]any{}
	addStringField(fields, "name", input.Name)
	addStatusField(fields, input.Status)
	addMetadataField(fields, input.Metadata)

	return json.Marshal(fields)
}
