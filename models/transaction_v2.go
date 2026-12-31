// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation/core"
)

// The /v2 transaction surface is a different contract from /v1, not a renamed
// one, so it gets its own types instead of shared structs with
// version-conditional fields.
//
// What actually changed, read off the server contract rather than inferred:
//
//   - The REQUEST is flat. /v1 nests a send envelope (send.source.from,
//     send.distribute.to) with four creation styles behind four endpoints; /v2
//     has two leg arrays, debits and credits, and the action lives in the URL
//     (direct, hold, block, unblock).
//   - Each leg names the organization and ledger its account belongs to. All of
//     them must name the SAME pair, and that pair is what the transaction is
//     created in — the URL carries no scope at all.
//   - A leg carries EXACTLY ONE value expression: an explicit amount, or a share
//     of the transaction total. Both, or neither, is refused.
//   - The RESPONSE dropped four /v1 fields (chartOfAccountsGroupName, route,
//     source, destination) and kept two /v1 dropped (feesSkipped, tracerSkipped),
//     renaming the alias lists to debit/credit.
//
// Money values travel as decimal STRINGS on both surfaces, never as floats.

// Leg-count and share bounds the server publishes and enforces. Checking them
// here turns a round trip into a local refusal, and keeps the SDK's message
// specific about which side and which entry is wrong.
const (
	// maxTransactionV2Legs bounds one side of a v2 transaction.
	maxTransactionV2Legs = 500

	// maxSharePercentage bounds both share factors. They share an upper bound, so
	// whether a body is accepted does not depend on which factor carries the
	// larger number.
	maxSharePercentage = 100
)

// TransactionV2 is a transaction as the /v2 surface returns it.
//
// It is NOT models.Transaction with fields added. Four /v1 fields are absent
// because /v2 does not serve them — chartOfAccountsGroupName, route, source and
// destination — and reading them off a v2 response was never possible. In
// exchange it carries FeesSkipped and TracerSkipped, which /v1 dropped, and
// names the participating account aliases Debit and Credit rather than Source
// and Destination.
type TransactionV2 struct {
	// ID is the server-generated identifier of the transaction.
	ID string `json:"id"`

	// Amount is the transaction total as an exact decimal string. It is the
	// value the legs' share expressions divide.
	Amount string `json:"amount"`

	// AssetCode identifies the asset every leg moves.
	AssetCode string `json:"assetCode"`

	// Description is the human-readable description of the transaction.
	Description string `json:"description,omitempty"`

	// Status is the processing status. The canonical set is the same as /v1:
	// CREATED, PENDING, APPROVED, CANCELED, NOTED.
	Status Status `json:"status"`

	// Debit lists the aliases of the accounts value moved out of.
	Debit []string `json:"debit,omitempty"`

	// Credit lists the aliases of the accounts value moved into.
	Credit []string `json:"credit,omitempty"`

	// LedgerID is the ledger the transaction was created in — the ledger every
	// leg of the request named.
	LedgerID string `json:"ledgerId"`

	// OrganizationID is the organization the transaction was created in.
	OrganizationID string `json:"organizationId"`

	// ParentTransactionID points at the transaction this one reverses, when it
	// is a reversal child.
	ParentTransactionID string `json:"parentTransactionId,omitempty"`

	// RouteID is the UUID of the transaction route that shaped it.
	RouteID string `json:"routeId,omitempty"`

	// Scheme is the payment scheme the transaction declared, as the server
	// normalized it: trimmed and upper-cased. Empty when none was declared or
	// the server does not serve the field.
	Scheme string `json:"scheme,omitempty"`

	// SubType is the subType the transaction declared, as the server normalized
	// it: trimmed and lower-cased. Empty when none was declared or the server
	// does not serve the field.
	SubType string `json:"subType,omitempty"`

	// CreatedBy is the authenticated caller that created the transaction: a
	// person's user id or an application's client id. Empty when the ledger
	// does not record creators.
	CreatedBy string `json:"createdBy,omitempty"`

	// FeesSkipped reports that the fee engine did not run for this transaction.
	// /v1 dropped this field; /v2 keeps it.
	FeesSkipped bool `json:"feesSkipped"`

	// TracerSkipped reports that Tracer validation did not run for this
	// transaction. /v1 dropped this field; /v2 keeps it.
	TracerSkipped bool `json:"tracerSkipped"`

	// DebtSettlementSkipped reports that an honored skip.debtSettlement kept
	// this transaction's credits from repaying overdraft or collecting fee debt.
	// Empty (false) when the server does not serve the field.
	DebtSettlementSkipped bool `json:"debtSettlementSkipped"`

	// Restricted reports the label the transaction declared; the ledger only
	// records it. False when none was declared or the server does not serve it.
	Restricted bool `json:"restricted,omitempty"`

	// Operations are the individual debits and credits the transaction produced.
	Operations []OperationV2 `json:"operations,omitempty"`

	// Metadata holds the flat custom attributes carried on the transaction,
	// with the fee keys the ledger writes itself. Of those, feeApplied,
	// packageAppliedID and feeExemption are deprecated on the server: Fees
	// answers the same per fee. The server still writes and returns them, and
	// the SDK passes them on unchanged.
	Metadata map[string]any `json:"metadata,omitempty"`

	// CreatedAt is when the transaction was created.
	CreatedAt time.Time `json:"createdAt"`

	// UpdatedAt is when the transaction was last updated.
	UpdatedAt time.Time `json:"updatedAt"`

	// DeletedAt is when the transaction was soft-deleted, if it was.
	DeletedAt *time.Time `json:"deletedAt,omitempty"`

	// Fees is the list of fees the ledger evaluated for the transaction. The
	// Midaz 4.6.0 contract serves it on the direct and hold creates (a replayed
	// idempotent create included), on each transaction of an atomic batch and
	// of a cross-ledger group, and on the read by id. See TransactionFees for
	// what Recorded and Available mean.
	//
	// Nil means the response did not carry the list, for one of three causes:
	//
	//   - the operation does not serve it: the listing, update, commit, cancel
	//     and revert answer without it (V2.Transactions.Get or
	//     V2.Transactions.GetFees afterwards returns it);
	//   - the read by id ran with a context tagged by
	//     sdkctx.WithoutTransactionFees (include_fees=false);
	//   - the server predates the Midaz 4.6.0 contract.
	//
	// The server deprecated accountPlanFees and the metadata keys feeApplied,
	// packageAppliedID and feeExemption: the list answers the same per fee,
	// with what each fee amounted to and why an exempt one charged nothing.
	// The server still writes and returns them, and the SDK does not expose
	// accountPlanFees.
	Fees *TransactionFees `json:"fees,omitempty"`

	// Order is the one-based logical order the server assigns the transaction
	// in a batch or a cross-ledger group. On CreateBatch it is the Order the
	// item declared, not its index in the request array; on a cross-ledger
	// group it numbers the per-ledger transactions in decomposition order, and
	// the grouped Commit, Cancel and Revert answers number their members too.
	// Zero means the response did not carry it, as with the single-ledger
	// creates, the read by id and the listing.
	Order int `json:"order,omitempty"`

	// GroupID is the cross-ledger group the transaction belongs to. The server
	// sends it on every transaction of a cross-ledger group, wherever the
	// transaction is answered: the group answers of the creates, Commit,
	// Cancel and Revert, the read by id, the listing and Update. Empty means
	// the transaction is not in a group or the response did not carry the id.
	GroupID string `json:"groupId,omitempty"`
}

// OperationV2 is one accounting entry of a /v2 transaction.
//
// It differs from models.Operation by exactly the two fields /v2 dropped:
// chartOfAccounts and route. The operation route survives as the RouteID /
// RouteCode / RouteDescription trio; only the legacy free-text route label is
// gone.
type OperationV2 struct {
	// ID is the server-generated identifier of the operation.
	ID string `json:"id"`

	// TransactionID is the transaction that produced this operation.
	TransactionID string `json:"transactionId"`

	// Description is the human-readable description of the operation.
	Description string `json:"description,omitempty"`

	// Type is the operation type (DEBIT, CREDIT, and the BLOCK / UNBLOCK labels
	// the block actions stamp).
	Type string `json:"type"`

	// AssetCode identifies the asset moved.
	AssetCode string `json:"assetCode"`

	// Amount is the value moved, as an exact decimal.
	Amount Amount `json:"amount"`

	// Balance is the affected balance as it stood BEFORE the operation.
	Balance OperationBalance `json:"balance"`

	// BalanceAfter is the affected balance as it stood AFTER the operation.
	BalanceAfter OperationBalance `json:"balanceAfter"`

	// Status is the operation status.
	Status Status `json:"status"`

	// AccountID is the account the operation posted against.
	AccountID string `json:"accountId"`

	// AccountAlias is the human-readable alias of that account.
	AccountAlias string `json:"accountAlias,omitempty"`

	// BalanceID is the specific balance the operation moved.
	BalanceID string `json:"balanceId"`

	// BalanceKey names which of the account's balances was moved.
	BalanceKey string `json:"balanceKey,omitempty"`

	// BalanceAffected reports whether the operation changed a balance.
	BalanceAffected *bool `json:"balanceAffected,omitempty"`

	// Direction is the accounting direction, debit or credit.
	Direction string `json:"direction,omitempty"`

	// OrganizationID is the organization the operation belongs to.
	OrganizationID string `json:"organizationId"`

	// LedgerID is the ledger the operation belongs to.
	LedgerID string `json:"ledgerId"`

	// RouteID is the UUID of the operation route applied.
	RouteID string `json:"routeId,omitempty"`

	// RouteCode is the human-readable code of that operation route.
	RouteCode string `json:"routeCode,omitempty"`

	// RouteDescription is the human-readable description of that route.
	RouteDescription string `json:"routeDescription,omitempty"`

	// Metadata holds the flat custom attributes carried on the operation.
	Metadata map[string]any `json:"metadata,omitempty"`

	// CreatedAt is when the operation was created.
	CreatedAt time.Time `json:"createdAt"`

	// UpdatedAt is when the operation was last updated.
	UpdatedAt time.Time `json:"updatedAt"`

	// DeletedAt is when the operation was soft-deleted, if it was.
	DeletedAt *time.Time `json:"deletedAt,omitempty"`
}

// CrossLedgerTransactionGroupV2 is the atomic group a /v2 direct or hold create
// returns when its legs name more than one organization and ledger pair. The
// server creates one transaction per ledger and binds them under GroupID.
//
// Transactions keeps the order the server served, the same rule CreateBatch
// follows; the SDK does not sort or regroup them.
//
// A hold does NOT return one transaction per ledger: the group carries only the
// parts the hold reserved, as PENDING transactions, and the remaining parts are
// created when the hold is committed. Read len(Transactions) instead of
// assuming one entry per ledger the legs named.
type CrossLedgerTransactionGroupV2 struct {
	// GroupID is the server-generated identifier binding the transactions of
	// the group.
	GroupID string `json:"groupId"`

	// Transactions are the transactions the server created, in the order it
	// served them.
	Transactions []TransactionV2 `json:"transactions"`
}

// TransactionFeeOutcome is what happened to one fee evaluated for a /v2
// transaction. Decoding accepts any value, so an outcome a newer server adds
// reads as its raw string.
type TransactionFeeOutcome string

const (
	// TransactionFeeOutcomeCharged is a fee the transaction charged.
	TransactionFeeOutcomeCharged TransactionFeeOutcome = "charged"

	// TransactionFeeOutcomeExempt is a fee that charged nothing; Reason says
	// why and Amount is "0".
	TransactionFeeOutcomeExempt TransactionFeeOutcome = "exempt"

	// TransactionFeeOutcomeQuota is an account plan fee inside the free quota
	// of its period, charged nothing; Amount is "0".
	TransactionFeeOutcomeQuota TransactionFeeOutcome = "quota"

	// TransactionFeeOutcomeReleased is the fee of a hold that was canceled, as
	// the hold reads after the cancel.
	TransactionFeeOutcomeReleased TransactionFeeOutcome = "released"

	// TransactionFeeOutcomeReversed is the fee on the reversal transaction a
	// revert creates; the reverted transaction keeps its own outcome.
	TransactionFeeOutcomeReversed TransactionFeeOutcome = "reversed"
)

// TransactionFeeReason is why an exempt fee charged nothing. Decoding accepts
// any value, so a reason a newer server adds reads as its raw string.
type TransactionFeeReason string

const (
	// TransactionFeeReasonAllAccountsExempt is a fee skipped because the source
	// and the destination accounts are all exempt from it.
	TransactionFeeReasonAllAccountsExempt TransactionFeeReason = "all_accounts_exempt"

	// TransactionFeeReasonAllSourceAccountsExempt is a fee skipped because
	// every source account is exempt from it.
	TransactionFeeReasonAllSourceAccountsExempt TransactionFeeReason = "all_source_accounts_exempt"

	// TransactionFeeReasonAllDestinationAccountsExempt is a fee skipped
	// because every destination account is exempt from it.
	TransactionFeeReasonAllDestinationAccountsExempt TransactionFeeReason = "all_destination_accounts_exempt"

	// TransactionFeeReasonCrossLedgerBridge is a fee skipped on a part of a
	// cross-ledger group whose only payer would be the @external bridge
	// account, which never pays a fee.
	TransactionFeeReasonCrossLedgerBridge TransactionFeeReason = "cross_ledger_bridge"

	// TransactionFeeReasonExternalSourcePaysNoFees is a fee skipped because the
	// request set ExternalPaysNoFees and only the external source would pay it.
	TransactionFeeReasonExternalSourcePaysNoFees TransactionFeeReason = "external_source_pays_no_fees"

	// TransactionFeeReasonZeroFeeAmount is a fee the package priced at zero.
	TransactionFeeReasonZeroFeeAmount TransactionFeeReason = "zero_fee_amount"
)

// TransactionFeeSource is the fee configuration a fee was evaluated from.
// Decoding accepts any value, so a source a newer server adds reads as its raw
// string.
type TransactionFeeSource string

const (
	// TransactionFeeSourcePackage is a fee of a fee package.
	TransactionFeeSourcePackage TransactionFeeSource = "package"

	// TransactionFeeSourceAccountPlan is a fee of the account plan of the
	// source account it was evaluated for.
	TransactionFeeSourceAccountPlan TransactionFeeSource = "account_plan"
)

// TransactionFees is the list of fees the ledger evaluated for a /v2
// transaction, as the transaction responses and V2.Transactions.GetFees carry
// it. The SDK follows the Midaz 4.6.0 contract of the list and passes Recorded
// and Available on exactly as served: it does not read again, does not turn a
// state into an error and does not fetch the list by another route.
//
// What the two flags mean together:
//
//   - Recorded and Available true: Items is the list, in the order the fees
//     were evaluated.
//   - Recorded false, Available true: the transaction has no list. That
//     includes a transaction with no fee evaluated, one created before the
//     ledger recorded lists, one with its fees skipped and an annotation. It
//     also includes a transaction that DID pay a fee on a ledger that does not
//     record lists (TRANSACTION_FEE_ITEMS_ENABLED off), so Recorded false does
//     not mean "no fee": the fee operations of the transaction show what
//     was charged.
//   - Available false: the ledger could not read the list when it answered.
//     Recorded is false and Items is empty, which then say nothing about the
//     fees of the transaction. By the contract, a create always answers with
//     Available true and the dedicated route (V2.Transactions.GetFees) answers
//     503 (code 0567) instead, which comes back as the API error once the
//     SDK's retries are spent; that leaves the read by id
//     (V2.Transactions.Get) as the answer that carries this state, with 200.
//     The read is still a success; read the transaction again to get the
//     list.
type TransactionFees struct {
	// TransactionID is the transaction the list belongs to.
	TransactionID string `json:"transactionId"`

	// Recorded reports whether the transaction has a list.
	Recorded bool `json:"recorded"`

	// Available reports whether the ledger could read the list. False only when
	// it could not; by the contract, only the read by id carries false.
	Available bool `json:"available"`

	// Items holds one entry per fee evaluated, in evaluation order. Empty when
	// Recorded or Available is false.
	Items []TransactionFeeItem `json:"items"`
}

// TransactionFeeItem is one fee evaluated for a /v2 transaction: where it came
// from, what it amounted to and what happened to it.
//
// The optional fields depend on the source and on the fee: PackageID is set on
// a package fee; AccountID, AccountAlias, AccountPlanID, AccountPlanVersion,
// Unit and FreeQuota on an account plan fee; Reason on an exempt fee; and
// Collected, Deferred and FeeDebtIDs on a deferrable fee of a direct
// transaction. A field the server does not send stays nil or empty, never a
// zero that could be read as a value.
type TransactionFeeItem struct {
	// FeeKey is the key of the fee in the package or account plan version it
	// was evaluated from.
	FeeKey string `json:"feeKey"`

	// Label is the label of the fee when it was evaluated; renaming the fee
	// later does not change it.
	Label string `json:"label"`

	// Source is the fee configuration the fee was evaluated from.
	Source TransactionFeeSource `json:"source"`

	// AssetCode is the asset of Amount, which may differ from the asset of the
	// transaction.
	AssetCode string `json:"assetCode"`

	// Amount is the fee amount, as the server serializes it (for example "2");
	// "0" when the outcome is exempt or quota.
	Amount string `json:"amount"`

	// Deductible reports whether the fee is taken from what the destination
	// receives instead of being paid on top by the source.
	Deductible bool `json:"deductible"`

	// Outcome is what happened to the fee.
	Outcome TransactionFeeOutcome `json:"outcome"`

	// Reason is why the fee charged nothing; empty unless the outcome is
	// exempt.
	Reason TransactionFeeReason `json:"reason,omitempty"`

	// PackageID is the fee package the fee belongs to; empty unless the source
	// is package.
	PackageID string `json:"packageId,omitempty"`

	// AccountID is the source account the fee was evaluated for; empty unless
	// the source is account_plan.
	AccountID string `json:"accountId,omitempty"`

	// AccountAlias is the alias of that account; empty unless the source is
	// account_plan.
	AccountAlias string `json:"accountAlias,omitempty"`

	// AccountPlanID is the account plan the fee belongs to; empty unless the
	// source is account_plan.
	AccountPlanID string `json:"accountPlanId,omitempty"`

	// AccountPlanVersion is the account plan version the fee was read from;
	// nil unless the source is account_plan.
	AccountPlanVersion *int64 `json:"accountPlanVersion,omitempty"`

	// Unit is the ordinal of the unit the transaction consumed in the period;
	// nil unless the source is account_plan.
	Unit *int64 `json:"unit,omitempty"`

	// FreeQuota is the number of units per period the fee charges nothing for;
	// nil unless the source is account_plan.
	FreeQuota *int64 `json:"freeQuota,omitempty"`

	// Collected is the share of Amount the payers funded, as the server
	// serializes it; empty unless the fee is deferrable and the transaction is
	// direct.
	Collected string `json:"collected,omitempty"`

	// Deferred is the share of Amount that became fee debt, as the server
	// serializes it; "0" when the payers funded the whole fee, and empty unless
	// the fee is deferrable and the transaction is direct.
	Deferred string `json:"deferred,omitempty"`

	// FeeDebtIDs are the fee debts the fee opened, one per payer left owing.
	// On decode it is nil when the server does not send the key, and empty, not
	// nil, when the server sends [] because the payers funded the whole fee. On
	// encode omitempty drops it in both cases, so an empty slice is not sent
	// back as []. The ids are not UUIDs: they have the form
	// <transactionId>:from:<n>:debit, as FeeDebt.ID.
	FeeDebtIDs []string `json:"feeDebtIds,omitempty"`
}

// CreateTransactionV2Input is the request body every /v2 create action takes —
// direct, hold, block and unblock share it exactly. Which action runs is decided
// by the endpoint, never by this payload.
//
// Debits and Credits are both required and non-empty; one debit against many
// credits, or the reverse, is a valid request. Amount is the transaction total
// that the legs' share expressions divide.
//
// The organization and ledger on each leg may be left empty when the input is
// handed to a facade: the facade stamps the pair the caller addressed onto every
// leg and refuses a leg that names a different one. Filling them by hand is
// supported and verified rather than ignored.
type CreateTransactionV2Input struct {
	// Asset is the asset code every leg moves. Required.
	Asset string `json:"asset"`

	// Amount is the transaction total, an exact decimal string. Required and
	// strictly positive.
	Amount string `json:"amount"`

	// Debits are the legs value moves OUT of. Required, 1..500 entries.
	Debits []TransactionV2Leg `json:"debits"`

	// Credits are the legs value moves INTO. Required, 1..500 entries.
	Credits []TransactionV2Leg `json:"credits"`

	// Description is an optional human-readable description.
	Description string `json:"description,omitempty"`

	// Code is an optional reference code.
	Code string `json:"code,omitempty"`

	// RouteID is the optional TRANSACTION route UUID.
	RouteID string `json:"routeId,omitempty"`

	// RouteAlias is the optional alias of the TRANSACTION route, the alternative
	// to RouteID: 1 to 100 letters, digits, '_' or '-', and not read as a UUID
	// by uuid.Parse, which the server uses (the hyphenated form, 32 hexadecimal
	// digits, or 38 characters around a hyphenated UUID, in any case). Fill
	// RouteID or RouteAlias, not both. The server
	// resolves the alias to the route's UUID, so the transaction it returns
	// answers RouteID; an alias that names no route is refused by the server
	// (code 0579).
	RouteAlias string `json:"routeAlias,omitempty"`

	// OperationRouteID is the optional default OPERATION route UUID. A leg's own
	// OperationRouteID overrides it for that leg.
	OperationRouteID string `json:"operationRouteId,omitempty"`

	// OperationRouteAlias is the optional alias of the default OPERATION route
	// link, the alternative to OperationRouteID, in the same format as
	// RouteAlias. Fill OperationRouteID or OperationRouteAlias, not both. A
	// leg's own operation route overrides it for that leg. It is resolved inside
	// the transaction route for the legs that inherit it, so when any leg names
	// no operation route of its own, RouteID or RouteAlias MUST be filled as
	// well. When every leg names its own, the server discards it unresolved.
	OperationRouteAlias string `json:"operationRouteAlias,omitempty"`

	// Metadata holds flat custom attributes. Values must be flat — no nesting.
	Metadata map[string]any `json:"metadata,omitempty"`

	// Scheme is the optional payment scheme of the transaction, for example
	// PIX, WIRE, CARD or CRYPTO. After trimming and upper-casing it must be 1 to
	// 50 characters of A-Z, 0-9, '_' or '-'. The SDK checks that form locally but
	// sends the value exactly as given; the server normalizes it and the
	// transaction it returns carries the normalized form. A value of only spaces
	// is accepted and treated by the server as absent.
	Scheme string `json:"scheme,omitempty"`

	// SubType is the optional subType of the transaction, for example instant
	// or refund. After trimming and lower-casing it must be at most 50 bytes.
	// The SDK checks that form locally but sends the value exactly as given; the
	// server normalizes it and the transaction it returns carries the
	// normalized form. A value of only spaces is accepted and treated by the
	// server as absent.
	//
	// Rollout: send SubType only after Tracer and every ledger pod run a
	// version that accepts it, Tracer first. A ledger that predates the field
	// refuses the whole body with code 0053, and a whole batch with 0517.
	SubType string `json:"subType,omitempty"`

	// AccountBlockExceptionID is the optional single-use account-block
	// exception, a UUID. It authorizes one debit of an exact amount out of a
	// blocked source account and is consumed on use. The SDK checks only its
	// UUID format: the server refuses it on the hold action (code 0509) and
	// refuses an exception that does not exist, expired, was already used or
	// does not cover this debit (code 0508).
	AccountBlockExceptionID string `json:"accountBlockExceptionId,omitempty"`

	// Skip carries the per-call control opt-outs. Nil omits it from the wire.
	Skip *TransactionV2Skip `json:"skip,omitempty"`

	// ReleaseSettlesDebt makes canceling a hold repay overdraft and fee debt up
	// to the released amount; commit settles nothing. Any other action and any
	// cross-ledger request (the cross-ledger hold too) return 0610. One-way.
	// From Midaz 4.10.0, canceling a hold that was created with route validation
	// always repays used overdraft without it.
	ReleaseSettlesDebt bool `json:"releaseSettlesDebt,omitempty"`

	// ExternalPaysNoFees spares an external source from fees on top; single-ledger
	// direct only (single create or batch item), else 0610. An older Midaz
	// answers 400 0053 on a single create and 400 0517 on a batch.
	ExternalPaysNoFees bool `json:"externalPaysNoFees,omitempty"`

	// NoOverdraft keeps every source account of this transaction from drawing
	// overdraft, so a short balance is refused with 422 0018. Destinations follow
	// their usual rules, and a deferrable fee can still open a fee debt. Every /v2
	// create takes it (direct, hold, block, unblock, batch item, cross-ledger);
	// reads do not return it.
	//
	// Requires Midaz 4.10.0: send it only after every ledger instance runs that
	// version, since an older one answers 400 0053 on a single create and 400 0517
	// on a batch. Before rolling back below it, stop every producer that sends it.
	NoOverdraft bool `json:"noOverdraft,omitempty"`

	// Restricted is a label the ledger only records: returned on reads and
	// inherited by a revert, it changes nothing about posting. Accepted wherever
	// scheme is (cross-ledger direct and hold too). One-way, like ReleaseSettlesDebt.
	Restricted bool `json:"restricted,omitempty"`

	// Counterparty is the optional counterparty of the transaction, accepted
	// wherever Scheme is (all /v2 creates, cross-ledger included). The ledger
	// only forwards it to the Tracer; the server refuses a bad shape.
	Counterparty *Counterparty `json:"counterparty,omitempty"`

	// IdempotencyKey is the caller-supplied key for this create. It travels as
	// the X-Idempotency HEADER, never in the body, which is why it is excluded
	// from the wire shape. Leave it empty to let the SDK generate one.
	IdempotencyKey string `json:"-"`
}

// CounterpartyKind is the kind of a transaction counterparty.
type CounterpartyKind string

// The kinds the /v2 create accepts.
const (
	// CounterpartyKindExternalAccount is an account at another institution.
	CounterpartyKindExternalAccount CounterpartyKind = "EXTERNAL_ACCOUNT"
	// CounterpartyKindInternalAccount is an account at the same institution outside this ledger.
	CounterpartyKindInternalAccount CounterpartyKind = "INTERNAL_ACCOUNT"
	// CounterpartyKindBill is a bill (boleto).
	CounterpartyKindBill CounterpartyKind = "BILL"
)

// Counterparty is the other side of a transaction. Kind is required; the four
// account fields are required for EXTERNAL_ACCOUNT and INTERNAL_ACCOUNT and
// refused for BILL.
type Counterparty struct {
	Kind          CounterpartyKind `json:"kind"`
	Institution   string           `json:"institution,omitempty"`
	Branch        string           `json:"branch,omitempty"`
	AccountNumber string           `json:"accountNumber,omitempty"`
	AccountType   string           `json:"accountType,omitempty"`
}

// TransactionBatchAction is what one item of an atomic /v2 batch does.
type TransactionBatchAction string

// The two actions an atomic batch accepts, the endpoints CreateDirect and
// CreateHold post to on their own.
const (
	TransactionBatchActionDirect TransactionBatchAction = "direct"
	TransactionBatchActionHold   TransactionBatchAction = "hold"
)

// TransactionBatchItemV2 is one batch item: the create body, flat on the wire beside
// Action and Order (one-based, consecutive; an earlier order may fund a later one).
// The batch carries one idempotency key, so CreateBatch refuses an item that sets IdempotencyKey.
type TransactionBatchItemV2 struct {
	Action TransactionBatchAction `json:"action"`
	Order  int                    `json:"order"`

	// CapToBatchCredit caps a hold by earlier direct credits, less fees and
	// earlier capped holds. Invalid items or no net credit return 0610. Not
	// persisted: send only after every ledger pod runs the release; no rollback rule.
	CapToBatchCredit bool `json:"capToBatchCredit,omitempty"`

	*CreateTransactionV2Input
}

// TransactionV2Skip carries /v2 control opt-outs. Each requires its ledger
// override; otherwise the server answers 0490 (errors.IsSkipNotPermitted).
type TransactionV2Skip struct {
	Fees   bool `json:"fees,omitempty"`
	Tracer bool `json:"tracer,omitempty"`

	// DebtSettlement keeps the credits of a /v2 direct from repaying overdraft
	// or collecting fee debt. Any other action or a cross-ledger body is
	// refused with 0610.
	DebtSettlement bool `json:"debtSettlement,omitempty"`
}

// TransactionV2Leg is one leg of a transaction side.
//
// Fill EXACTLY ONE value expression: Amount for an explicit value, or Share for
// a percentage of the transaction total. A leg carrying both, or neither, is
// refused before the request leaves.
type TransactionV2Leg struct {
	// Alias is the account this leg posts against. Required.
	Alias string `json:"alias"`

	// OrganizationID is the organization that account belongs to. Required on
	// the wire; a facade fills it from the organization the caller addressed
	// when it is left empty here.
	OrganizationID string `json:"organizationId"`

	// LedgerID is the ledger that account belongs to. Same filling rule as
	// OrganizationID.
	LedgerID string `json:"ledgerId"`

	// Amount is this leg's explicit value, an exact decimal string. Mutually
	// exclusive with Share.
	Amount string `json:"amount,omitempty"`

	// Share expresses this leg's value as a percentage of the transaction total
	// instead of an absolute amount. Mutually exclusive with Amount.
	Share *TransactionV2Share `json:"share,omitempty"`

	// OperationRouteID overrides the request-level operation route for this leg.
	OperationRouteID string `json:"operationRouteId,omitempty"`

	// OperationRouteAlias is the alternative to OperationRouteID: the alias of
	// this leg's operation route link, in the format of
	// CreateTransactionV2Input.RouteAlias. Fill OperationRouteID or
	// OperationRouteAlias, not both. It is resolved inside the transaction
	// route, so the transaction MUST carry RouteID or RouteAlias.
	OperationRouteAlias string `json:"operationRouteAlias,omitempty"`

	// Description is this leg's own human-readable note, distinct from the
	// transaction-level Description. Optional, at most 256 characters.
	Description string `json:"description,omitempty"`

	// Metadata holds flat custom attributes stored on the operation this leg
	// produces, under the same rules as the transaction metadata. The fee keys
	// the ledger reserves, such as feeLeg, are refused by the server (code
	// 0512), not by the SDK.
	Metadata map[string]any `json:"metadata,omitempty"`
}

// TransactionV2Share expresses a leg's value as a percentage of the transaction
// total. The resolved value is total x (Percentage/100) x
// (PercentageOfPercentage/100).
type TransactionV2Share struct {
	// Percentage is this leg's share of the total, in percent. Required, 1..100.
	// Zero moves nothing while the transaction still commits, so it is refused
	// rather than accepted as "no share".
	Percentage int64 `json:"percentage"`

	// PercentageOfPercentage narrows Percentage, in percent: 25 against a
	// Percentage of 60 yields 15% of the total.
	//
	// ZERO MEANS NO NARROWING, not a zero share — on an int64 it is
	// indistinguishable from the field being absent, and absent has to mean
	// "take the whole Percentage". That is why its lower bound is 0 where
	// Percentage's is 1.
	PercentageOfPercentage int64 `json:"percentageOfPercentage,omitempty"`
}

// Validate enforces the /v2 create contract locally, so a malformed transaction
// is refused before it can reach a ledger.
//
// It checks the same obligations the server does, in the server's own terms: the
// asset and a strictly positive total, both sides present and within the 500-leg
// bound, one value expression per leg, a complete scope on every leg, and flat
// metadata. What it deliberately does NOT check is whether each side's legs sum
// to the total — that needs the resolved per-leg values a share expression only
// yields server-side, and a client-side half-answer would refuse valid bodies.
//
// For the optional contract fields it checks only what the body alone decides
// and the contract fixes: the normalized form of Scheme and SubType, an ID and
// an alias of the same route filled together, the route alias format, an
// operation route alias without a transaction route (on a leg, or on the
// transaction when a leg inherits it), flat leg metadata and the
// UUID format of AccountBlockExceptionID. It MUST NOT rewrite any of them: the
// body carries the caller's values as given. What depends on ledger state or on
// the action is left to the server: an alias that names no route (0579), an
// exception that is not valid (0508) or is sent on a hold (0509), and metadata
// keys the ledger reserves (0512).
func (input *CreateTransactionV2Input) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	if input.Asset == "" {
		errs.Append("asset", "is required")
	}

	if err := validatePositiveDecimalString(input.Amount); err != nil {
		errs.Append("amount", err.Error())
	}

	appendV2SideErrors(&errs, "debits", input.Debits)
	appendV2SideErrors(&errs, "credits", input.Credits)

	if len(input.Metadata) > 0 {
		if err := core.ValidateMetadata(input.Metadata); err != nil {
			errs.Append("metadata", "invalid: "+err.Error())
		}
	}

	appendV2ClassificationErrors(&errs, input.Scheme, input.SubType)
	appendV2RouteErrors(&errs, input)

	if input.AccountBlockExceptionID != "" && !validation.IsValidUUID(input.AccountBlockExceptionID) {
		errs.Append("accountBlockExceptionId", "must be a valid UUID")
	}

	return errs.OrNil()
}

// Classification and route-alias bounds the server publishes and enforces on the
// /v2 create body.
const (
	// maxTransactionSchemeLength bounds the normalized scheme, in characters.
	maxTransactionSchemeLength = 50

	// maxTransactionSubTypeBytes bounds the normalized subType, in BYTES.
	maxTransactionSubTypeBytes = 50
)

// transactionSchemePattern is the form the server requires of a scheme after
// trimming and upper-casing it. Its bound comes from maxTransactionSchemeLength,
// so the pattern and the refusal message cannot disagree.
var transactionSchemePattern = regexp.MustCompile(fmt.Sprintf(`^[A-Z0-9_-]{1,%d}$`, maxTransactionSchemeLength))

// routeAliasPattern is the form the server requires of routeAlias and of
// operationRouteAlias, at the transaction level and on a leg. Its source is the
// server's RouteAliasAcceptedPattern. An alias that also reads as a UUID is
// refused separately, by isValidRouteAlias.
var routeAliasPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,100}$`)

// routeAliasRule is the refusal text shared by every route alias field.
const routeAliasRule = "must be 1 to 100 letters, digits, '_' or '-', and must not be a UUID, with or without hyphens"

// isValidRouteAlias reports whether alias has the route-alias form and is not
// read as a UUID. The UUID check is the server's own: it parses the alias with
// uuid.Parse and refuses the alias when that succeeds, which covers the
// hyphenated form and 32 hexadecimal digits in any case, and also any 38-byte
// value whose middle 36 bytes are a hyphenated UUID, whatever its first and
// last byte.
func isValidRouteAlias(alias string) bool {
	if !routeAliasPattern.MatchString(alias) {
		return false
	}

	_, err := uuid.Parse(alias)

	return err != nil
}

// appendV2ClassificationErrors checks scheme and subType in the form the server
// normalizes them to, without rewriting either.
//
// The normalized form is a local copy that is judged and discarded: the body
// carries the caller's value byte for byte, and the server applies its own
// normalization. A value of only spaces normalizes to empty, which the server
// treats as absent, so it is accepted here too. The subType bound is measured
// AFTER lower-casing because lower-casing can change the byte count.
func appendV2ClassificationErrors(errs *validation.FieldErrors, scheme, subType string) {
	if normalized := strings.TrimSpace(scheme); normalized != "" &&
		!transactionSchemePattern.MatchString(strings.ToUpper(normalized)) {
		errs.Append("scheme", fmt.Sprintf(
			"must be 1 to %d characters of A-Z, 0-9, '_' or '-' after trimming and upper-casing", maxTransactionSchemeLength))
	}

	if len(strings.ToLower(strings.TrimSpace(subType))) > maxTransactionSubTypeBytes {
		errs.Append("subType", fmt.Sprintf(
			"must be at most %d bytes after trimming and lower-casing", maxTransactionSubTypeBytes))
	}
}

// appendV2RouteErrors checks the transaction-level route fields and the one
// leg rule that needs the transaction: an operation route alias is resolved
// inside the transaction route, so it requires RouteID or RouteAlias. On a leg
// that holds always; on the transaction it holds only when some leg inherits
// the alias by naming no operation route of its own.
//
// A field counts as filled when it is not empty, WITHOUT trimming: a value of
// only spaces is a value the caller set, and the server reads it as one.
func appendV2RouteErrors(errs *validation.FieldErrors, input *CreateTransactionV2Input) {
	appendV2RouteFormErrors(errs, input)
	appendV2OperationAliasWithoutRouteErrors(errs, input)
}

// appendV2RouteFormErrors checks the transaction-level route fields on their
// own: an ID and its alias filled together, and the alias format.
func appendV2RouteFormErrors(errs *validation.FieldErrors, input *CreateTransactionV2Input) {
	if input.RouteID != "" && input.RouteAlias != "" {
		errs.Append("routeAlias", "cannot be sent with routeId; send the ID or the alias, not both")
	}

	if input.OperationRouteID != "" && input.OperationRouteAlias != "" {
		errs.Append("operationRouteAlias", "cannot be sent with operationRouteId; send the ID or the alias, not both")
	}

	if input.RouteAlias != "" && !isValidRouteAlias(input.RouteAlias) {
		errs.Append("routeAlias", routeAliasRule)
	}

	if input.OperationRouteAlias != "" && !isValidRouteAlias(input.OperationRouteAlias) {
		errs.Append("operationRouteAlias", routeAliasRule)
	}
}

// appendV2OperationAliasWithoutRouteErrors refuses an operation route alias
// that has no transaction route to resolve in: on any leg, and on the
// transaction when a leg inherits it.
func appendV2OperationAliasWithoutRouteErrors(errs *validation.FieldErrors, input *CreateTransactionV2Input) {
	if input.RouteID != "" || input.RouteAlias != "" {
		return
	}

	const withoutRoute = "requires routeId or routeAlias on the transaction: an operation route alias is resolved inside a transaction route"

	// The transaction-level alias is resolved only for the legs that inherit
	// it. When every leg names its own operation route the server discards it
	// unresolved and accepts the body, so it is refused only when a leg inherits.
	if input.OperationRouteAlias != "" && anyV2LegInheritsOperationRoute(input) {
		errs.Append("operationRouteAlias", withoutRoute+", and a leg without its own operation route inherits it")
	}

	for _, side := range []struct {
		name string
		legs []TransactionV2Leg
	}{{"debits", input.Debits}, {"credits", input.Credits}} {
		for i, leg := range side.legs {
			if leg.OperationRouteAlias != "" {
				errs.Append(fmt.Sprintf("%s[%d]", side.name, i), "operationRouteAlias "+withoutRoute)
			}
		}
	}
}

// anyV2LegInheritsOperationRoute reports whether some leg names no operation
// route of its own, and therefore takes the transaction-level one.
func anyV2LegInheritsOperationRoute(input *CreateTransactionV2Input) bool {
	for _, legs := range [][]TransactionV2Leg{input.Debits, input.Credits} {
		for _, leg := range legs {
			if leg.OperationRouteID == "" && leg.OperationRouteAlias == "" {
				return true
			}
		}
	}

	return false
}

// appendV2SideErrors validates one side's leg array, naming each failure by the
// side and the index a caller can find it at.
func appendV2SideErrors(errs *validation.FieldErrors, side string, legs []TransactionV2Leg) {
	switch {
	case len(legs) == 0:
		errs.Append(side, "must carry at least one leg")
		return
	case len(legs) > maxTransactionV2Legs:
		errs.Append(side, fmt.Sprintf("carries %d legs, at most %d are allowed", len(legs), maxTransactionV2Legs))

		return
	}

	for i, leg := range legs {
		if err := leg.validate(); err != nil {
			errs.Append(fmt.Sprintf("%s[%d]", side, i), err.Error())
		}
	}
}

// aliasSeparator is the character Midaz builds and parses its COMPOSITE aliases
// with, and therefore the one character a client-supplied alias may not contain.
// See TransactionV2Leg.validate.
const aliasSeparator = "#"

// validate enforces the per-leg obligations: an alias free of the composite
// separator, a complete scope, and exactly one value expression.
// It also refuses an operation route ID and alias filled together, a malformed
// operation route alias, and metadata the transaction metadata rule refuses.
func (leg TransactionV2Leg) validate() error {
	if leg.Alias == "" {
		return errors.New("alias is required")
	}

	// The ledger refuses an alias containing '#' on every v2 leg, and the reason
	// is a lost entry rather than a formatting preference. Downstream it rewrites
	// each accepted alias into a composite "index#alias#balanceKey" form and keys
	// its per-entry maps on that string; an alias that ALREADY looks composite is
	// left spelled exactly as the client sent it, so a client-forged one reaches
	// those maps unmutated. There it either collides with another entry's key or
	// matches none of them, and a transaction that loses one side's entry moves
	// value in one direction only.
	//
	// The rule is narrow on purpose — only '#', not the full registered-alias
	// charset — because '/' must stay legal for "@external/<ASSET>", the alias
	// every ledger's external account carries and the only way to spell funding
	// or withdrawal on a surface with no inflow/outflow action.
	// (pkg/mtransaction/v2_input.go validateV2Alias; AliasSeparator in
	// pkg/mtransaction/transaction.go.)
	if strings.Contains(leg.Alias, aliasSeparator) {
		return fmt.Errorf("alias %q must not contain %q: the ledger builds its internal composite "+
			"aliases with that character and refuses a client-supplied one", leg.Alias, aliasSeparator)
	}

	if leg.OrganizationID == "" || leg.LedgerID == "" {
		return errors.New("organizationId and ledgerId are required on every leg")
	}

	// Same bound the transaction-level description carries, because it is the
	// same "max=256" the ledger applies to both. Counted in RUNES, not bytes:
	// the server's maxLength runs utf8.RuneCountInString, so a byte count would
	// refuse locally a description the ledger accepts.
	if utf8.RuneCountInString(leg.Description) > maxTransactionDescriptionLength {
		return fmt.Errorf("description must not exceed %d characters", maxTransactionDescriptionLength)
	}

	if err := leg.validateOperationRouteAndMetadata(); err != nil {
		return err
	}

	hasAmount := leg.Amount != ""
	hasShare := leg.Share != nil

	switch {
	case hasAmount && hasShare:
		return errors.New("a leg carries either amount or share, never both")
	case !hasAmount && !hasShare:
		return errors.New("a leg must carry either amount or share")
	case hasAmount:
		return validatePositiveDecimalString(leg.Amount)
	default:
		return leg.Share.validate()
	}
}

// validateOperationRouteAndMetadata is what the leg can judge on its own about
// its operation route and metadata. Whether an operation route alias has a
// transaction route to resolve in depends on the transaction, so Validate
// checks that part.
func (leg TransactionV2Leg) validateOperationRouteAndMetadata() error {
	if leg.OperationRouteID != "" && leg.OperationRouteAlias != "" {
		return errors.New("operationRouteAlias cannot be sent with operationRouteId; send the ID or the alias, not both")
	}

	if leg.OperationRouteAlias != "" && !isValidRouteAlias(leg.OperationRouteAlias) {
		return errors.New("operationRouteAlias " + routeAliasRule)
	}

	// The same rule the transaction metadata follows. Keys the ledger reserves
	// for itself are not listed here: that list is the server's to keep.
	if len(leg.Metadata) > 0 {
		if err := core.ValidateMetadata(leg.Metadata); err != nil {
			return fmt.Errorf("metadata invalid: %w", err)
		}
	}

	return nil
}

// validate enforces the two share bounds.
func (share *TransactionV2Share) validate() error {
	if share.Percentage < 1 || share.Percentage > maxSharePercentage {
		return fmt.Errorf("share percentage must be between 1 and %d, got %d", maxSharePercentage, share.Percentage)
	}

	if share.PercentageOfPercentage < 0 || share.PercentageOfPercentage > maxSharePercentage {
		return fmt.Errorf("share percentageOfPercentage must be between 0 and %d, got %d",
			maxSharePercentage, share.PercentageOfPercentage)
	}

	return nil
}

// UpdateTransactionV2Input patches the mutable fields of a /v2 transaction:
// description and metadata, which are the whole of what a posted transaction can
// change. The value it moved and the accounts it touched are immutable by
// design.
//
// It is a distinct type from UpdateTransactionInput only because /v1's carries a
// vestigial ExternalID field. Both surfaces send the SAME request schema —
// updateTransaction and updateTransactionV2 both reference
// TransactionUpdateTransactionInput — and /v1's ExternalID is json:"-", so it
// never reaches the wire either. The two types are wire-identical.
//
// The ledger spec marks BOTH description and metadata required on that schema,
// and this input omits each when empty anyway. That is safe, not a gamble: the
// server never applies that schema at request time. Both update routes register
// with SkipValidateBody and read a raw body
// (components/ledger/internal/adapters/http/in/transaction_routes.go:142 and
// transaction_v2_mirror_register.go:60), then decode imperatively into a struct
// whose only validators are "max=256" on the description and per-entry bounds on
// the metadata — no required tag on either
// (components/ledger/internal/adapters/postgres/transaction/transaction.go:90).
// A description-only patch is accepted.
type UpdateTransactionV2Input struct {
	// Description replaces the transaction description.
	Description string `json:"description,omitempty"`

	// Metadata replaces the transaction metadata.
	Metadata map[string]any `json:"metadata,omitempty"`
}

// Validate refuses an empty patch: a PATCH that changes nothing is a write that
// costs a round trip and an audit entry for no effect, and it is far more often
// a caller bug than an intention.
//
// The description bound matches UpdateTransactionInput.Validate on /v1, because
// the two surfaces share one server-side struct and one "max=256" validator.
func (input *UpdateTransactionV2Input) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	if input.Description == "" && len(input.Metadata) == 0 {
		return errors.New("update requires at least one of description or metadata")
	}

	// Counted in RUNES, not bytes, to match the server's maxLength.
	if utf8.RuneCountInString(input.Description) > maxTransactionDescriptionLength {
		return fmt.Errorf("description must not exceed %d characters", maxTransactionDescriptionLength)
	}

	if len(input.Metadata) > 0 {
		if err := core.ValidateMetadata(input.Metadata); err != nil {
			return err
		}
	}

	return nil
}
