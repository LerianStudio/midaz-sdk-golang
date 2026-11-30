// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
)

// maxFeeDebtCollectFieldLength is the longest account alias and balance key a
// collection accepts, in characters.
const maxFeeDebtCollectFieldLength = 100

// FeeDebtStatus narrows a fee debt listing by what remains of each debt.
type FeeDebtStatus string

const (
	// FeeDebtStatusOpen lists the debts whose remaining amount is above zero.
	FeeDebtStatusOpen FeeDebtStatus = "open"

	// FeeDebtStatusSettled lists every other debt: paid or canceled in full.
	FeeDebtStatusSettled FeeDebtStatus = "settled"
)

// FeeDebtOriginType is the mechanism whose fee opened a fee debt. Decoding
// accepts any value, so an origin a newer server adds reads as its raw string.
type FeeDebtOriginType string

const (
	// FeeDebtOriginTypeFeePackage is a fee of a fee package charged on a
	// transaction.
	FeeDebtOriginTypeFeePackage FeeDebtOriginType = "fee_package"

	// FeeDebtOriginTypeAccountPlan is a fee of the debtor's account plan
	// charged on a transaction.
	FeeDebtOriginTypeAccountPlan FeeDebtOriginType = "account_plan"

	// FeeDebtOriginTypeFeeCharge is a service fee charged through the fee
	// charges of an account.
	FeeDebtOriginTypeFeeCharge FeeDebtOriginType = "fee_charge"

	// FeeDebtOriginTypeBillingCharge is a maintenance fee charged through a
	// billing charge, identified by the charge.
	FeeDebtOriginTypeBillingCharge FeeDebtOriginType = "billing_charge"

	// FeeDebtOriginTypeBillingPackage is a maintenance fee charged before the
	// ledger recorded billing charges, identified by the package.
	FeeDebtOriginTypeBillingPackage FeeDebtOriginType = "billing_package"
)

// FeeDebtEntryKind is the kind of a recorded change of a fee debt. Decoding
// accepts any value, so a kind a newer server adds reads as its raw string.
type FeeDebtEntryKind string

const (
	// FeeDebtEntryKindOpened is the opening of the debt.
	FeeDebtEntryKindOpened FeeDebtEntryKind = "opened"

	// FeeDebtEntryKindSettled is a payment of the debt, by a later credit or a
	// collection.
	FeeDebtEntryKindSettled FeeDebtEntryKind = "settled"

	// FeeDebtEntryKindCanceled is the cancellation of what stayed open, when
	// the charge that opened the debt is canceled.
	FeeDebtEntryKindCanceled FeeDebtEntryKind = "canceled"

	// FeeDebtEntryKindRefunded is a refund recorded on the debt.
	FeeDebtEntryKindRefunded FeeDebtEntryKind = "refunded"

	// FeeDebtEntryKindReopened is a reopening recorded on the debt.
	FeeDebtEntryKindReopened FeeDebtEntryKind = "reopened"
)

// FeeDebt is the share of a deferrable fee a debtor balance could not fund,
// owed to a fee account and settled by the debtor's later credits or by a
// collection. The SDK follows the Midaz 4.6.0 contract of this route, served
// on /v2 only.
type FeeDebt struct {
	// ID is the debt identifier: the origin transaction id and the fee debit
	// posting the debt opened in, as <transactionId>:from:0:debit. It is not a
	// UUID.
	ID string `json:"id"`

	// OrganizationID is the organization that owns the ledger.
	OrganizationID string `json:"organizationId"`

	// LedgerID is the ledger of the debt.
	LedgerID string `json:"ledgerId"`

	// DebtorBalance is the debtor balance, as alias#key.
	DebtorBalance string `json:"debtorBalance"`

	// CreditBalance is the fee account balance the debt pays, as alias#key.
	CreditBalance string `json:"creditBalance"`

	// OriginTransactionID is the transaction that opened the debt.
	OriginTransactionID string `json:"originTransactionId"`

	// Origin is the mechanism whose fee opened the debt. Origin is nil on a
	// debt recorded before the ledger kept the origin. The contract says such a
	// debt that has a FeePackageID is to be read as of origin fee_package; the
	// SDK does not fill Origin in that case.
	Origin *FeeDebtOrigin `json:"origin,omitempty"`

	// FeePackageID is the fee package that charged the fee; empty unless a fee
	// package opened the debt.
	FeePackageID string `json:"feePackageId,omitempty"`

	// AssetCode is the asset of the debt.
	AssetCode string `json:"assetCode"`

	// Seq is the settlement order among the debtor's debts, oldest first.
	Seq int `json:"seq"`

	// OpenedAmount is the amount the debt opened with, as the server
	// serializes it (for example "5").
	OpenedAmount string `json:"openedAmount"`

	// Remaining is what is still owed, as the server serializes it; "0" once
	// the debt is paid or canceled in full.
	Remaining string `json:"remaining"`

	// Entries are the recorded changes of the debt, oldest first.
	Entries []FeeDebtEntry `json:"entries"`

	// OpenedAt is when the debt opened; nil when the server does not send it.
	OpenedAt *time.Time `json:"openedAt,omitempty"`

	// CreatedAt is when the earliest recorded change was applied.
	CreatedAt time.Time `json:"createdAt"`

	// UpdatedAt is when the latest recorded change was applied.
	UpdatedAt time.Time `json:"updatedAt"`
}

// FeeDebtOrigin is the mechanism whose fee opened a fee debt.
type FeeDebtOrigin struct {
	// Type is the kind of mechanism.
	Type FeeDebtOriginType `json:"type"`

	// ID identifies the fee package, account plan, fee charge, billing charge
	// or billing package that Type names.
	ID string `json:"id"`
}

// FeeDebtEntry is one recorded change of a fee debt.
type FeeDebtEntry struct {
	// Kind is the kind of change.
	Kind FeeDebtEntryKind `json:"kind"`

	// TransactionID is the transaction that recorded the change.
	TransactionID string `json:"transactionId"`

	// PostingRef is the posting of the transaction the change refers to (for
	// example "from:0:debit" or "collect"); empty when the server sends none,
	// as on a canceled entry.
	PostingRef string `json:"postingRef,omitempty"`

	// Amount is the amount of the change, as the server serializes it.
	Amount string `json:"amount"`

	// AppliedAt is when the change was applied.
	AppliedAt time.Time `json:"appliedAt"`
}

// FeeDebtCollection is the outcome of collecting a balance's open fee debts.
type FeeDebtCollection struct {
	// Collected is the amount settled, as the server serializes it; "0" when
	// nothing was collected.
	Collected string `json:"collected"`

	// TransactionID is the transaction recording the settlement; nil when
	// nothing was collected.
	TransactionID *string `json:"transactionId,omitempty"`
}

// FeeDebtList is a page of a fee debt listing together with OpenTotal, what
// the debtor balance owes over all its open debts, not only this page.
//
// The listing is CURSOR-paginated, oldest first; the embedded ListResponse
// carries the items and the pagination (limit, next_cursor, prev_cursor).
type FeeDebtList struct {
	ListResponse[FeeDebt]

	// OpenTotal is what the debtor balance owes over all its open debts, each
	// counting at most its opened amount. The server sends it only when the
	// listing is narrowed to one account (AccountAlias), and then "0" when
	// nothing is owed; it is nil otherwise, which is distinct from zero.
	OpenTotal *string `json:"openTotal,omitempty"`
}

// UnmarshalJSON decodes the items and the pagination the same way
// ListResponse does, and openTotal beside them. Without it the UnmarshalJSON
// promoted from the embedded ListResponse would drop openTotal.
func (l *FeeDebtList) UnmarshalJSON(data []byte) error {
	if l == nil {
		return errors.New("fee debt list receiver cannot be nil")
	}

	var page ListResponse[FeeDebt]
	if err := json.Unmarshal(data, &page); err != nil {
		return err
	}

	var extra struct {
		OpenTotal *string `json:"openTotal"`
	}
	if err := json.Unmarshal(data, &extra); err != nil {
		return err
	}

	*l = FeeDebtList{ListResponse: page, OpenTotal: extra.OpenTotal}

	return nil
}

// MarshalJSON encodes the embedded ListResponse as ListResponse does and adds
// openTotal when it is set. Without it the MarshalJSON promoted from the
// embedded ListResponse would drop OpenTotal.
func (l FeeDebtList) MarshalJSON() ([]byte, error) {
	body, err := l.ListResponse.MarshalJSON()
	if err != nil || l.OpenTotal == nil {
		return body, err
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, err
	}

	openTotal, err := json.Marshal(*l.OpenTotal)
	if err != nil {
		return nil, err
	}

	fields["openTotal"] = openTotal

	return json.Marshal(fields)
}

// FeeDebtsListOpts is the typed options struct for listing the fee debts of a
// ledger and their iterators.
//
// Fee debts are CURSOR-paginated, oldest first, and narrowed to one debtor
// balance in settlement order when AccountAlias is set. The listing accepts no
// sort or date range, which is why this type does not embed CursorListOpts.
//
// Status and OriginType are passed to the server as given, so a value a newer
// server accepts is not refused by the SDK; the server refuses an unknown one.
//
// FeeDebtsListOpts is a value type. Concurrent-safe by construction — the
// entity layer never mutates a caller's opts.
type FeeDebtsListOpts struct {
	// AccountAlias narrows the listing to the debts of this debtor account and
	// makes the response carry OpenTotal. Empty lists every debtor.
	AccountAlias string

	// BalanceKey narrows the listing to one balance of AccountAlias; it
	// requires AccountAlias. Empty is the server default ("default").
	BalanceKey string

	// Status narrows by what remains of each debt. Empty lists both.
	Status FeeDebtStatus

	// OriginType narrows by the mechanism that opened each debt. Empty lists
	// every origin.
	OriginType FeeDebtOriginType

	// Limit is the maximum number of items per page. Zero falls back to the
	// server default (10); values above MaxLimit are refused by Validate.
	Limit int

	// Cursor is the server-issued opaque pagination token. Empty means the
	// first page.
	Cursor string
}

// Validate enforces SDK-side preconditions on FeeDebtsListOpts: a limit from 0
// to MaxLimit and a BalanceKey only together with an AccountAlias. Status and
// OriginType are not checked.
func (o FeeDebtsListOpts) Validate() error {
	const operation = "FeeDebtsListOpts.Validate"

	if err := validateCursorLimitSort(operation, CursorListOpts{Limit: o.Limit}); err != nil {
		return err
	}

	if o.BalanceKey != "" && o.AccountAlias == "" {
		return sdkerrors.NewValidationError(operation, "balance key requires an account alias", nil)
	}

	return nil
}

// ToQueryParams renders a FeeDebtsListOpts into the wire query map.
//
// Exported because the entity layer in package entities calls it. Treat as an
// internal contract; not part of the user-facing API.
//
// Only the keys the endpoint documents are emitted: account_alias,
// balance_key, status, origin_type, limit and cursor.
func (o FeeDebtsListOpts) ToQueryParams() map[string]string {
	params := make(map[string]string)

	if o.AccountAlias != "" {
		params["account_alias"] = o.AccountAlias
	}

	if o.BalanceKey != "" {
		params["balance_key"] = o.BalanceKey
	}

	if o.Status != "" {
		params["status"] = string(o.Status)
	}

	if o.OriginType != "" {
		params["origin_type"] = string(o.OriginType)
	}

	if o.Limit > 0 {
		params[QueryParamLimit] = strconv.Itoa(o.Limit)
	}

	if o.Cursor != "" {
		params[QueryParamCursor] = o.Cursor
	}

	return params
}

// CollectFeeDebtsInput is the payload for collecting a balance's open fee
// debts from its available funds, oldest first, in one transaction.
//
// The server schema is closed, so every optional field is omitted when unset.
// IdempotencyKey is not part of the body: it travels as the X-Idempotency
// header.
type CollectFeeDebtsInput struct {
	// AccountAlias is the alias of the debtor account, up to 100 characters.
	// Required.
	AccountAlias string `json:"accountAlias"`

	// BalanceKey is the key of the debtor balance, up to 100 characters. Empty
	// is the default balance.
	BalanceKey string `json:"balanceKey,omitempty"`

	// MaxAmount is the most the collection may settle, greater than zero, as a
	// decimal string (for example "1.00"). Empty collects everything the
	// balance owes. Its format is checked by the server.
	MaxAmount string `json:"maxAmount,omitempty"`

	// IdempotencyKey is the caller-supplied key of the collection. It travels
	// as the X-Idempotency HEADER, never in the body, which is why it is
	// excluded from the wire shape. The key is taken from this field, then
	// from the call context, then generated when the client enables
	// idempotency; X-TTL is sent when the context sets it. With a key, a retry
	// returns the first collection and the SDK may retry the call; without
	// one, every call is a new collection and the retry layer does not resend
	// it.
	IdempotencyKey string `json:"-"`
}

// NewCollectFeeDebtsInput builds a collection payload for the debtor account.
func NewCollectFeeDebtsInput(accountAlias string) *CollectFeeDebtsInput {
	return &CollectFeeDebtsInput{AccountAlias: accountAlias}
}

// WithBalanceKey sets the key of the debtor balance.
func (input *CollectFeeDebtsInput) WithBalanceKey(balanceKey string) *CollectFeeDebtsInput {
	if input == nil {
		return nil
	}

	input.BalanceKey = balanceKey

	return input
}

// WithMaxAmount caps what the collection may settle.
func (input *CollectFeeDebtsInput) WithMaxAmount(maxAmount string) *CollectFeeDebtsInput {
	if input == nil {
		return nil
	}

	input.MaxAmount = maxAmount

	return input
}

// WithIdempotencyKey sets the idempotency key of the collection, sent as the
// X-Idempotency header.
func (input *CollectFeeDebtsInput) WithIdempotencyKey(key string) *CollectFeeDebtsInput {
	if input == nil {
		return nil
	}

	input.IdempotencyKey = key

	return input
}

// Validate enforces what the contract declares for a collection payload: an
// account alias of at most 100 characters and a balance key of at most 100
// characters. A blank (whitespace-only) alias is refused as missing. The format of MaxAmount and every rule that depends on server
// state are left to the server.
func (input *CollectFeeDebtsInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	// Lengths are counted in RUNES, not bytes, to match the server's maxLength.
	switch {
	case strings.TrimSpace(input.AccountAlias) == "":
		errs.Append("accountAlias", "is required")
	case utf8.RuneCountInString(input.AccountAlias) > maxFeeDebtCollectFieldLength:
		errs.Append("accountAlias", "must not exceed "+strconv.Itoa(maxFeeDebtCollectFieldLength)+" characters")
	}

	if utf8.RuneCountInString(input.BalanceKey) > maxFeeDebtCollectFieldLength {
		errs.Append("balanceKey", "must not exceed "+strconv.Itoa(maxFeeDebtCollectFieldLength)+" characters")
	}

	return errs.OrNil()
}
