package models

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
	"github.com/shopspring/decimal"
)

// Balance is the SDK-native balance response type (Track 7E — audit 7.1).
type Balance struct {
	ID             string           `json:"id" example:"00000000-0000-0000-0000-000000000000" format:"uuid"`
	OrganizationID string           `json:"organizationId" example:"00000000-0000-0000-0000-000000000000" format:"uuid"`
	LedgerID       string           `json:"ledgerId" example:"00000000-0000-0000-0000-000000000000" format:"uuid"`
	AccountID      string           `json:"accountId" example:"00000000-0000-0000-0000-000000000000" format:"uuid"`
	Alias          string           `json:"alias" example:"@person1" maxLength:"256"`
	Key            string           `json:"key" example:"asset-freeze" maxLength:"100"`
	AssetCode      string           `json:"assetCode" example:"USD" minLength:"2" maxLength:"10"`
	Available      decimal.Decimal  `json:"available" example:"1500" minimum:"0"`
	OnHold         decimal.Decimal  `json:"onHold" example:"500" minimum:"0"`
	Version        int64            `json:"version" example:"1" minimum:"1"`
	AccountType    string           `json:"accountType" example:"creditCard" maxLength:"50"`
	Direction      string           `json:"direction,omitempty" example:"credit"`
	AllowSending   bool             `json:"allowSending" example:"true"`
	AllowReceiving bool             `json:"allowReceiving" example:"true"`
	Settings       *BalanceSettings `json:"settings,omitempty"`
	CreatedAt      time.Time        `json:"createdAt" example:"2021-01-01T00:00:00Z" format:"date-time"`
	UpdatedAt      time.Time        `json:"updatedAt" example:"2021-01-01T00:00:00Z" format:"date-time"`
	DeletedAt      *time.Time       `json:"deletedAt" example:"2021-01-01T00:00:00Z" format:"date-time"`
	Metadata       map[string]any   `json:"metadata,omitempty"`

	// OverdraftUsed is the overdraft amount the balance currently draws on,
	// decoded without floating point. The server always sends it; zero is
	// also what a server that does not send it leaves here.
	OverdraftUsed decimal.Decimal `json:"overdraftUsed" example:"0"`

	// Position is the position the server computes from the balance and its
	// overdraft. Nil means the response did not carry the block, as with a
	// server that does not send it.
	Position *BalancePosition `json:"position,omitempty"`
}

// BalanceHistory is the SDK-native balance history response type.
type BalanceHistory struct {
	ID             string           `json:"id" example:"00000000-0000-0000-0000-000000000000" format:"uuid"`
	OrganizationID string           `json:"organizationId" example:"00000000-0000-0000-0000-000000000000" format:"uuid"`
	LedgerID       string           `json:"ledgerId" example:"00000000-0000-0000-0000-000000000000" format:"uuid"`
	AccountID      string           `json:"accountId" example:"00000000-0000-0000-0000-000000000000" format:"uuid"`
	Alias          string           `json:"alias" example:"@person1" maxLength:"256"`
	Key            string           `json:"key" example:"asset-freeze" maxLength:"100"`
	AssetCode      string           `json:"assetCode" example:"USD" minLength:"2" maxLength:"10"`
	Available      decimal.Decimal  `json:"available" example:"1500" minimum:"0"`
	OnHold         decimal.Decimal  `json:"onHold" example:"500" minimum:"0"`
	Version        int64            `json:"version" example:"1" minimum:"1"`
	AccountType    string           `json:"accountType" example:"creditCard" maxLength:"50"`
	Direction      string           `json:"direction,omitempty" example:"credit"`
	AllowSending   bool             `json:"allowSending" example:"true"`
	AllowReceiving bool             `json:"allowReceiving" example:"true"`
	Settings       *BalanceSettings `json:"settings,omitempty"`
	CreatedAt      time.Time        `json:"createdAt" example:"2021-01-01T00:00:00Z" format:"date-time"`
	UpdatedAt      time.Time        `json:"updatedAt" example:"2021-01-01T00:00:00Z" format:"date-time"`
	DeletedAt      *time.Time       `json:"deletedAt" example:"2021-01-01T00:00:00Z" format:"date-time"`
	Metadata       map[string]any   `json:"metadata,omitempty"`

	// OverdraftUsed is the overdraft amount the server reports for the
	// requested instant, decoded without floating point. The Midaz
	// point-in-time reads do not reconstruct the overdraft in use and leave
	// it at zero, so a zero here does not show that no overdraft was in use.
	// Zero is also what a server that does not send it leaves here.
	OverdraftUsed decimal.Decimal `json:"overdraftUsed" example:"0"`

	// Position is the position the server computes for the requested instant.
	// The Midaz point-in-time reads restore neither the overdraft in use nor
	// the Settings, so Available is not net of a historical overdraft and
	// OverdraftLimitAvailable is zero whatever the settings were. Nil means
	// the response did not carry the block, as with a server that does not
	// send it.
	Position *BalancePosition `json:"position,omitempty"`
}

// BalancePosition is the position the server computes for a balance from its
// amounts and its overdraft settings. It is read-only: the server sends it on
// balance and balance history responses and the SDK never sends it.
type BalancePosition struct {
	// Available is the available amount minus the overdraft in use, decoded
	// without floating point. It may be negative: the SDK applies no minimum
	// and no validation to it.
	Available decimal.Decimal `json:"available"`

	// OnHold is the amount on hold, decoded without floating point.
	OnHold decimal.Decimal `json:"onHold"`

	// OverdraftLimitAvailable is the overdraft headroom the server reports,
	// decoded without floating point. A non-nil zero means no headroom: the
	// balance permits no overdraft (Settings nil or AllowOverdraft false) or a
	// finite limit is used up. Nil means an unlimited overdraft (AllowOverdraft
	// true, OverdraftLimitEnabled false) or a server that does not send the key;
	// read Settings (AllowOverdraft, OverdraftLimitEnabled, OverdraftLimit) to
	// tell the cases apart.
	OverdraftLimitAvailable *decimal.Decimal `json:"overdraftLimitAvailable,omitempty"`
}

// BalanceTotals is the SDK-native response type of the balance totals read: the
// sums of available and on-hold amounts and the number of balances of a ledger
// for one balance key and one asset.
//
// The sums cover only non-external balances: the balances of external accounts
// (such as @external/BRL) are left out of the totals and of the count.
//
// The totals are not an atomic snapshot: balances may change while the server
// computes them, so a transaction committed concurrently may or may not be
// reflected.
type BalanceTotals struct {
	// BalanceKey is the balance key the server answered for, which may differ
	// in case from the one sent.
	BalanceKey string `json:"balanceKey"`
	// AssetCode is the asset code the server answered for.
	AssetCode string `json:"assetCode"`
	// Available is the sum of the available amounts of the counted balances,
	// decoded without floating point.
	Available decimal.Decimal `json:"available"`
	// OnHold is the sum of the on-hold amounts of the counted balances,
	// decoded without floating point.
	OnHold decimal.Decimal `json:"onHold"`
	// Count is the number of non-external balances included in the sums.
	Count int64 `json:"count"`
}

const (
	// BalanceScopeTransactional identifies a balance that participates in transactions.
	BalanceScopeTransactional = "transactional"
	// BalanceScopeInternal identifies a system-managed internal balance.
	BalanceScopeInternal = "internal"
)

// BalanceSettings captures optional per-balance overdraft and scope settings.
type BalanceSettings struct {
	BalanceScope          string  `json:"balanceScope,omitempty"`
	AllowOverdraft        bool    `json:"allowOverdraft"`
	OverdraftLimitEnabled bool    `json:"overdraftLimitEnabled"`
	OverdraftLimit        *string `json:"overdraftLimit,omitempty"`
}

// NewDefaultBalanceSettings returns balance settings initialized with safe defaults.
func NewDefaultBalanceSettings() *BalanceSettings {
	return &BalanceSettings{BalanceScope: BalanceScopeTransactional}
}

// Validate enforces the balance settings contract.
func (s *BalanceSettings) Validate() error {
	if s == nil {
		return nil
	}

	var errs validation.FieldErrors

	switch s.BalanceScope {
	case "", BalanceScopeTransactional, BalanceScopeInternal:
	default:
		errs.Append("balanceScope", fmt.Sprintf("must be %q or %q", BalanceScopeTransactional, BalanceScopeInternal))
	}

	if s.OverdraftLimitEnabled && !s.AllowOverdraft {
		errs.Append("allowOverdraft", "must be true when overdraftLimitEnabled is true")
	}

	switch {
	case !s.OverdraftLimitEnabled:
		if s.OverdraftLimit != nil {
			errs.Append("overdraftLimit", "must be omitted when overdraftLimitEnabled is false")
		}
	case s.OverdraftLimit == nil || *s.OverdraftLimit == "":
		errs.Append("overdraftLimit", "is required when overdraftLimitEnabled is true")
	default:
		limit, err := decimal.NewFromString(*s.OverdraftLimit)
		if err != nil || !limit.IsPositive() {
			errs.Append("overdraftLimit", "must be a positive decimal")
		}
	}

	return errs.OrNil()
}

// UpdateBalanceInput is the input for updating a balance.
// This structure contains the fields that can be modified when updating an existing balance.
type UpdateBalanceInput struct {
	// AllowSending controls whether this balance can be used for outgoing transactions.
	AllowSending *bool `json:"allowSending,omitempty"`

	// AllowReceiving controls whether this balance can receive incoming transactions.
	AllowReceiving *bool `json:"allowReceiving,omitempty"`

	// Metadata is retained for backward compatibility only. It is not part of the
	// current Midaz UpdateBalance contract, is never serialized, and validation
	// rejects any attempt to set it.
	Metadata map[string]any `json:"-"`

	// Settings controls overdraft and balance scope behavior.
	Settings *BalanceSettings `json:"settings,omitempty"`
}

// Validate validates the UpdateBalanceInput fields.
func (input *UpdateBalanceInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	if input.Metadata != nil {
		return errors.New("metadata updates are no longer supported in UpdateBalanceInput")
	}

	if !input.hasChanges() {
		return errors.New("empty update payload not allowed")
	}

	if input.Settings != nil {
		return input.Settings.Validate()
	}

	return nil
}

func (input *UpdateBalanceInput) hasChanges() bool {
	if input == nil {
		return false
	}

	return input.AllowSending != nil || input.AllowReceiving != nil || input.Settings != nil
}

// NewUpdateBalanceInput creates a new UpdateBalanceInput.
func NewUpdateBalanceInput() *UpdateBalanceInput {
	return &UpdateBalanceInput{}
}

// WithAllowSending sets whether this balance can be used for outgoing transactions.
func (input *UpdateBalanceInput) WithAllowSending(allow bool) *UpdateBalanceInput {
	if input == nil {
		return nil
	}

	input.AllowSending = &allow

	return input
}

// WithAllowReceiving sets whether this balance can receive incoming transactions.
func (input *UpdateBalanceInput) WithAllowReceiving(allow bool) *UpdateBalanceInput {
	if input == nil {
		return nil
	}

	input.AllowReceiving = &allow

	return input
}

// WithMetadata sets legacy metadata data on UpdateBalanceInput.
// Deprecated: metadata is unsupported by the current Midaz UpdateBalance
// endpoint. The value is not sent and Validate rejects inputs that set it.
func (input *UpdateBalanceInput) WithMetadata(metadata map[string]any) *UpdateBalanceInput {
	if input == nil {
		return nil
	}

	input.Metadata = cloneAnyMap(metadata)

	return input
}

// WithSettings sets per-balance overdraft and scope settings.
func (input *UpdateBalanceInput) WithSettings(settings *BalanceSettings) *UpdateBalanceInput {
	if input == nil {
		return nil
	}

	input.Settings = settings

	return input
}

// CreateBalanceInput is the input for creating an additional balance for an account.
// This allows an account to have multiple balance entries (e.g., for different purposes like frozen funds).
type CreateBalanceInput struct {
	// Key is the unique identifier for this balance within the account
	Key string `json:"key"`

	// AllowSending indicates whether this balance can be used for outgoing transactions
	AllowSending *bool `json:"allowSending,omitempty"`

	// AllowReceiving indicates whether this balance can receive incoming transactions
	AllowReceiving *bool `json:"allowReceiving,omitempty"`

	// Direction is the accounting direction of the balance, such as "credit" or "debit".
	Direction *string `json:"direction,omitempty"`

	// Settings controls overdraft and balance scope behavior.
	Settings *BalanceSettings `json:"settings,omitempty"`
}

// NewCreateBalanceInput creates a new CreateBalanceInput with the required key.
func NewCreateBalanceInput(key string) *CreateBalanceInput {
	return &CreateBalanceInput{
		Key: key,
	}
}

// WithAllowSending sets whether this balance can be used for outgoing transactions.
func (input *CreateBalanceInput) WithAllowSending(allow bool) *CreateBalanceInput {
	if input == nil {
		return nil
	}

	input.AllowSending = &allow

	return input
}

// WithAllowReceiving sets whether this balance can receive incoming transactions.
func (input *CreateBalanceInput) WithAllowReceiving(allow bool) *CreateBalanceInput {
	if input == nil {
		return nil
	}

	input.AllowReceiving = &allow

	return input
}

// WithDirection sets the accounting direction for the balance.
func (input *CreateBalanceInput) WithDirection(direction string) *CreateBalanceInput {
	if input == nil {
		return nil
	}

	input.Direction = &direction

	return input
}

// WithSettings sets per-balance overdraft and scope settings.
func (input *CreateBalanceInput) WithSettings(settings *BalanceSettings) *CreateBalanceInput {
	if input == nil {
		return nil
	}

	input.Settings = settings

	return input
}

// Validate validates the CreateBalanceInput fields.
func (input *CreateBalanceInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	if input.Key == "" {
		errs.Append("key", "is required")
	}

	if input.Settings != nil {
		if err := input.Settings.Validate(); err != nil {
			// Settings.Validate already returns a FieldErrors with
			// the per-field messages. Surface its rendered form
			// under the "settings" namespace so callers see the
			// hierarchical context.
			errs.Append("settings", strings.TrimPrefix(err.Error(), "validation failed: "))
		}
	}

	return errs.OrNil()
}
