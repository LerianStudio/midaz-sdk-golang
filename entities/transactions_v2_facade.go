// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

// transactionsV2Facade serves the /v2 transaction surface. It is the money-write
// crown jewel of this version, and it diverges from its /v1 sibling more than
// any other family — in the URL, in the request body, and in the response.
//
// # The creates are TOP-LEVEL and carry their scope in the body
//
// /v1 posts to .../organizations/{org}/ledgers/{ledger}/transactions/{style} and
// resolves the scope from the URL. /v2 posts to a bare /v2/transactions/{action}
// and resolves the scope from the BODY: every debit and every credit leg names
// the organization and ledger its account belongs to, all of them must name the
// SAME pair, and that pair is the ledger the transaction is created in. A
// request whose legs disagree is refused by the server.
//
// The facade still takes orgID and ledgerID as arguments, and that is a
// deliberate choice with a money-path reason. Making the caller repeat the pair
// on every leg is not just tedious, it is the exact shape of mistake the server
// refuses: one leg out of twelve pointing at the wrong ledger. So the facade
// stamps the addressed pair onto every leg that leaves it empty, and refuses a
// leg that names a different one. The argument is the scope; the body is where
// it travels.
//
// # The four actions differ only by endpoint
//
// direct, hold, block and unblock all take the identical body. Nothing in the
// payload says which one runs: direct settles immediately, hold opens the
// transaction PENDING for a later commit or cancel, and block/unblock label the
// resulting operations. Posting the same bytes to two of them is two different
// transactions, which is why the server folds the action into its own
// no-key idempotency identity — two byte-identical bodies to /direct and /hold
// cannot replay each other's result.
//
// # The response is TransactionV2, not Transaction
//
// It drops four /v1 fields the surface does not serve and keeps two /v1 dropped.
// See models.TransactionV2. The list, the reads, the patch and the three
// lifecycle transitions all answer with it.
//
// # Cross-ledger creates are separate methods
//
// CreateDirectCrossLedger and CreateHoldCrossLedger post to the same direct and
// hold endpoints a body whose legs name MORE than one organization and ledger
// pair, and return the CrossLedgerTransactionGroupV2 the server creates. They
// take no orgID or ledgerID and stamp nothing: each leg's pair is the caller's
// data. The creates above keep their addressed pair, their stamping and their
// refusal of a leg in another ledger unchanged.
type transactionsV2Facade struct {
	ledger *genledger.ClientWithResponses
	// enableIdempotency gates auto-generated X-Idempotency keys on creates; an
	// explicit input/context key stamps regardless, and the lifecycle actions
	// (commit/cancel/revert) are unaffected.
	enableIdempotency bool
}

// newTransactionsV2Facade wires the facade over a ledger plane client.
func newTransactionsV2Facade(ledger *genledger.ClientWithResponses, enableIdempotency bool) *transactionsV2Facade {
	return &transactionsV2Facade{ledger: ledger, enableIdempotency: enableIdempotency}
}

// CreateDirect posts a transaction that settles immediately, via
// POST /v2/transactions/direct.
func (f *transactionsV2Facade) CreateDirect(ctx context.Context, orgID, ledgerID string, input *models.CreateTransactionV2Input) (*models.TransactionV2, error) {
	const operation = "V2.Transactions.CreateDirect"

	scoped, params, err := prepareCreate(ctx, operation, f.enableIdempotency, orgID, ledgerID, input)
	if err != nil {
		return nil, err
	}

	return writeJSON[models.TransactionV2](ctx, operation, scoped, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateTransactionDirectV2WithBody(ctx,
			&genledger.CreateTransactionDirectV2Params{XIdempotency: params.XIdempotency, XTTL: params.XTTL},
			jsonContentType, body, params.mark...))
	})
}

// CreateHold opens a transaction PENDING, holding the value on the debit side
// until a later Commit or Cancel, via POST /v2/transactions/hold.
func (f *transactionsV2Facade) CreateHold(ctx context.Context, orgID, ledgerID string, input *models.CreateTransactionV2Input) (*models.TransactionV2, error) {
	const operation = "V2.Transactions.CreateHold"

	scoped, params, err := prepareCreate(ctx, operation, f.enableIdempotency, orgID, ledgerID, input)
	if err != nil {
		return nil, err
	}

	return writeJSON[models.TransactionV2](ctx, operation, scoped, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateTransactionHoldV2WithBody(ctx,
			&genledger.CreateTransactionHoldV2Params{XIdempotency: params.XIdempotency, XTTL: params.XTTL},
			jsonContentType, body, params.mark...))
	})
}

// CreateBlock posts a transaction that BLOCKS value on the accounts it names,
// via POST /v2/transactions/block. It settles immediately, like CreateDirect;
// the block label lands on the resulting operations. Release it with
// CreateUnblock, not with Cancel.
func (f *transactionsV2Facade) CreateBlock(ctx context.Context, orgID, ledgerID string, input *models.CreateTransactionV2Input) (*models.TransactionV2, error) {
	const operation = "V2.Transactions.CreateBlock"

	scoped, params, err := prepareCreate(ctx, operation, f.enableIdempotency, orgID, ledgerID, input)
	if err != nil {
		return nil, err
	}

	return writeJSON[models.TransactionV2](ctx, operation, scoped, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateTransactionBlockV2WithBody(ctx,
			&genledger.CreateTransactionBlockV2Params{XIdempotency: params.XIdempotency, XTTL: params.XTTL},
			jsonContentType, body, params.mark...))
	})
}

// CreateUnblock releases value a block transaction held, via
// POST /v2/transactions/unblock. Same body and same immediate settlement as
// CreateBlock, with the opposing label.
func (f *transactionsV2Facade) CreateUnblock(ctx context.Context, orgID, ledgerID string, input *models.CreateTransactionV2Input) (*models.TransactionV2, error) {
	const operation = "V2.Transactions.CreateUnblock"

	scoped, params, err := prepareCreate(ctx, operation, f.enableIdempotency, orgID, ledgerID, input)
	if err != nil {
		return nil, err
	}

	return writeJSON[models.TransactionV2](ctx, operation, scoped, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateTransactionUnblockV2WithBody(ctx,
			&genledger.CreateTransactionUnblockV2Params{XIdempotency: params.XIdempotency, XTTL: params.XTTL},
			jsonContentType, body, params.mark...))
	})
}

// CreateBatch posts direct and hold items as ONE atomic batch, all or none in Order,
// via POST /v2/transactions/batch, each item scoped and validated like a single create;
// it returns the transactions in Order. The batch has one key, from sdkctx as on every
// create (else an auto key), so an item carrying its own IdempotencyKey is refused.
func (f *transactionsV2Facade) CreateBatch(ctx context.Context, orgID, ledgerID string, items []models.TransactionBatchItemV2) ([]*models.TransactionV2, error) {
	const operation = "V2.Transactions.CreateBatch"

	scoped := make([]models.TransactionBatchItemV2, len(items))

	for i, item := range items {
		itemOp := fmt.Sprintf("%s.transactions[%d]", operation, i)

		input, err := scopeTransactionV2(itemOp, orgID, ledgerID, item.CreateTransactionV2Input)
		if err != nil {
			return nil, err
		}

		if input.IdempotencyKey != "" {
			return nil, errors.NewValidationError(itemOp, "IdempotencyKey is not honoured inside a batch; set the batch key with sdkctx.WithIdempotencyKey", nil)
		}

		if err := validationErr(itemOp, input.Validate()); err != nil {
			return nil, err
		}

		scoped[i] = item
		scoped[i].CreateTransactionV2Input = input
	}

	var params genledger.CreateAtomicTransactionBatchV2Params

	key, ttl, mark := resolveIdempotency(ctx, "", f.enableIdempotency)
	applyIdempotency(&params.XIdempotency, &params.XTTL, key, ttl)

	request := struct {
		Transactions []models.TransactionBatchItemV2 `json:"transactions"`
	}{scoped}

	out, err := writeJSON[struct {
		Transactions []*models.TransactionV2 `json:"transactions"`
	}](ctx, operation, request, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateAtomicTransactionBatchV2WithBody(ctx, &params, jsonContentType, body, mark...))
	})
	if err != nil {
		return nil, err
	}

	return out.Transactions, nil
}

// CreateDirectCrossLedger posts a transaction whose legs name more than one
// organization and ledger pair, via POST /v2/transactions/direct, and returns
// the atomic group the server creates: one transaction per ledger, bound by
// GroupID, in the order the server served them.
//
// Unlike CreateDirect it takes no orgID or ledgerID. A cross-ledger request has
// no single addressed pair, so every leg names its own organization and ledger;
// the facade trims surrounding whitespace from them and fills nothing. Legs that
// all name one pair (compared ignoring letter case) are refused before the
// request leaves: use CreateDirect for them.
//
// It requires Midaz v4.1.0 or later and crossLedger.enabled on every ledger the
// legs name. The SDK checks neither; the server's refusal (0249 when the setting
// is off, 0499 from a server that takes legs in one pair only) comes back as the
// API error with its status and code.
//
// Idempotency follows CreateDirect: an input or sdkctx key travels as
// X-Idempotency, and a keyless call carries one only when automatic idempotency
// is on. The server documents keeping a key after a failed or timed-out create
// for single-ledger creates, not for cross-ledger ones, so retrying with the
// same key is not assured to replay the first outcome.
func (f *transactionsV2Facade) CreateDirectCrossLedger(ctx context.Context, input *models.CreateTransactionV2Input) (*models.CrossLedgerTransactionGroupV2, error) {
	const operation = "V2.Transactions.CreateDirectCrossLedger"

	prepared, params, err := prepareCrossLedgerCreate(ctx, operation, "CreateDirect", f.enableIdempotency, input)
	if err != nil {
		return nil, err
	}

	return writeCrossLedgerGroupV2(ctx, operation, prepared, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateTransactionDirectV2WithBody(ctx,
			&genledger.CreateTransactionDirectV2Params{XIdempotency: params.XIdempotency, XTTL: params.XTTL},
			jsonContentType, body, params.mark...))
	})
}

// CreateHoldCrossLedger opens a transaction PENDING whose legs name more than
// one organization and ledger pair, via POST /v2/transactions/hold, and returns
// the group the server creates.
//
// The group carries ONLY the parts the hold reserved, as PENDING transactions;
// the remaining parts are created when the hold is committed. Do not expect one
// transaction per ledger the legs name. Commit or Cancel a returned transaction
// by its ID, as with CreateHold: the whole group moves, and the call returns the
// addressed member.
//
// Scope, refusals, server requirements and idempotency are those of
// CreateDirectCrossLedger, with CreateHold as the single-ledger alternative.
func (f *transactionsV2Facade) CreateHoldCrossLedger(ctx context.Context, input *models.CreateTransactionV2Input) (*models.CrossLedgerTransactionGroupV2, error) {
	const operation = "V2.Transactions.CreateHoldCrossLedger"

	prepared, params, err := prepareCrossLedgerCreate(ctx, operation, "CreateHold", f.enableIdempotency, input)
	if err != nil {
		return nil, err
	}

	return writeCrossLedgerGroupV2(ctx, operation, prepared, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateTransactionHoldV2WithBody(ctx,
			&genledger.CreateTransactionHoldV2Params{XIdempotency: params.XIdempotency, XTTL: params.XTTL},
			jsonContentType, body, params.mark...))
	})
}

// writeCrossLedgerGroupV2 posts a cross-ledger create through writeJSON and
// refuses a 2xx that is not a group.
//
// writeJSON already refuses an empty body, null, {} and unreadable JSON. What it
// cannot see is a body that decodes cleanly into the group type while carrying
// no group: a single-transaction 201 sets neither groupId nor transactions, and
// handing back that zero-valued group with a nil error would read as success.
// Like decodeLifecycleV2's group without the expected member, it is a decode
// error, because the request may already have taken effect.
func writeCrossLedgerGroupV2(ctx context.Context, operation string, input *models.CreateTransactionV2Input, send func(body io.Reader) (*http.Response, []byte, error)) (*models.CrossLedgerTransactionGroupV2, error) {
	var status int

	group, err := writeJSON[models.CrossLedgerTransactionGroupV2](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		resp, raw, err := send(body)
		status = statusOf(resp)

		return resp, raw, err
	})
	if err != nil {
		return nil, err
	}

	if group.GroupID == "" || len(group.Transactions) == 0 {
		return nil, errors.NewResponseDecodeError(operation, status,
			fmt.Errorf("2xx response is not a cross-ledger group: groupId %q, %d transactions", group.GroupID, len(group.Transactions)))
	}

	return group, nil
}

// createParams carries the resolved idempotency headers between prepareCreate
// and each action, which needs them in its own generated params type. The four
// generated types are field-identical and mutually unassignable, so one neutral
// carrier beats four near-copies of the resolution.
type createParams struct {
	XIdempotency *string
	XTTL         *string
	mark         []genledger.RequestEditorFn
}

// prepareCreate runs everything the four create actions share: refuse a bad
// scope, stamp it onto every leg, refuse a bad payload, and resolve the
// idempotency key.
//
// The order matters. Scoping runs BEFORE validation because a leg's scope is
// something the facade fills in — validating first would refuse the very bodies
// the facade exists to complete. Both run before anything reaches the wire.
func prepareCreate(ctx context.Context, operation string, gate bool, orgID, ledgerID string, input *models.CreateTransactionV2Input) (*models.CreateTransactionV2Input, createParams, error) {
	scoped, err := scopeTransactionV2(operation, orgID, ledgerID, input)
	if err != nil {
		return nil, createParams{}, err
	}

	if err := validationErr(operation, scoped.Validate()); err != nil {
		return nil, createParams{}, err
	}

	key, ttl, mark := resolveIdempotency(ctx, input.IdempotencyKey, gate)
	params := createParams{mark: mark}
	applyIdempotency(&params.XIdempotency, &params.XTTL, key, ttl)

	return scoped, params, nil
}

// scopeTransactionV2 returns a copy of input whose every leg names orgID and
// ledgerID, refusing any leg that already names a different pair.
//
// It COPIES rather than stamping in place. Debits and Credits are slices, so
// writing through them would mutate the caller's own input — and a caller who
// reuses one input across two ledgers would silently post the second
// transaction against the first ledger.
//
// A leg that already names a pair keeps its own spelling, and the comparison
// ignores letter case, because a UUID's text spelling does: two legs that spell
// one ledger in different cases name one ledger, and refusing that would reject
// a request that never left a single ledger. This is the same rule the server
// applies when it resolves the scope from the body.
func scopeTransactionV2(operation, orgID, ledgerID string, input *models.CreateTransactionV2Input) (*models.CreateTransactionV2Input, error) {
	if input == nil {
		return nil, errors.NewValidationError(operation, "input cannot be nil", nil)
	}

	// The addressed pair is trimmed ONCE, here, so every leg below is filled from
	// and compared against one spelling. Testing the trimmed form while stamping
	// the raw one is what let a padded orgID produce a body whose legs disagree:
	// the leg the facade filled carried " uuid ", the leg that already named the
	// scope carried "uuid", and the server refuses a body whose legs name
	// different ledgers — pointing at nothing the caller can see in their input.
	orgID, ledgerID = strings.TrimSpace(orgID), strings.TrimSpace(ledgerID)

	if orgID == "" {
		return nil, errors.NewMissingParameterError(operation, "orgID")
	}

	if ledgerID == "" {
		return nil, errors.NewMissingParameterError(operation, "ledgerID")
	}

	scoped := *input

	debits, err := scopeV2Legs(operation, "debits", orgID, ledgerID, input.Debits)
	if err != nil {
		return nil, err
	}

	credits, err := scopeV2Legs(operation, "credits", orgID, ledgerID, input.Credits)
	if err != nil {
		return nil, err
	}

	scoped.Debits, scoped.Credits = debits, credits

	return &scoped, nil
}

// scopeV2Legs copies one side's legs, filling an empty scope and refusing a
// contradicting one. The refusal names the side and the index so a caller with
// twelve legs knows which one to fix.
func scopeV2Legs(operation, side, orgID, ledgerID string, legs []models.TransactionV2Leg) ([]models.TransactionV2Leg, error) {
	if legs == nil {
		return nil, nil
	}

	out := make([]models.TransactionV2Leg, len(legs))
	copy(out, legs)

	for i := range out {
		if err := scopeLegField(operation, side, i, "organizationId", orgID, &out[i].OrganizationID); err != nil {
			return nil, err
		}

		if err := scopeLegField(operation, side, i, "ledgerId", ledgerID, &out[i].LedgerID); err != nil {
			return nil, err
		}
	}

	return out, nil
}

// scopeLegField fills one leg identifier from the addressed scope, or refuses it
// when the leg names something else.
//
// Both the emptiness test and the comparison ignore surrounding whitespace, and
// the leg keeps the TRIMMED value. Testing one and comparing the other is what
// made a leg spelling the addressed ledger with a stray space read as a leg
// naming a DIFFERENT ledger — a refusal whose message pointed at a conflict that
// did not exist. Storing the trimmed value keeps the accepted spelling and the
// spelling that reaches the ledger the same: these two fields are ones the
// facade already owns, since it stamps them whenever a leg leaves them empty.
//
// addressed arrives already trimmed from scopeTransactionV2, which is what makes
// the filled leg and the kept leg carry one spelling rather than two.
func scopeLegField(operation, side string, index int, field, addressed string, leg *string) error {
	trimmed := strings.TrimSpace(*leg)
	if trimmed == "" {
		*leg = addressed

		return nil
	}

	if !strings.EqualFold(trimmed, addressed) {
		return errors.NewValidationError(operation, fmt.Sprintf(
			"%s[%d].%s is %q, but the transaction was addressed to %q; every leg of a v2 transaction must name the same organization and ledger",
			side, index, field, *leg, addressed), nil)
	}

	*leg = trimmed

	return nil
}

// prepareCrossLedgerCreate runs everything the two cross-ledger creates share:
// refuse a nil input, copy the legs with their scope trimmed, refuse a bad
// payload, refuse legs that never leave one organization and ledger pair, and
// resolve the idempotency key. Nothing reaches the wire before it returns.
//
// It fills NO scope, which is the whole difference from prepareCreate. A
// cross-ledger request has no addressed pair: the pair each leg names is the
// data, so a leg without one is refused by Validate rather than completed.
//
// The single-pair refusal compares organization and ledger ignoring letter case,
// the rule the server applies when it counts the pairs of a body. Without it a
// request spelling one ledger in two cases would leave as cross-ledger and come
// back as a single-ledger refusal. single names the method the caller should
// use instead.
func prepareCrossLedgerCreate(ctx context.Context, operation, single string, gate bool, input *models.CreateTransactionV2Input) (*models.CreateTransactionV2Input, createParams, error) {
	if input == nil {
		return nil, createParams{}, errors.NewValidationError(operation, "input cannot be nil", nil)
	}

	trimmed := *input
	trimmed.Debits = trimV2LegScopes(input.Debits)
	trimmed.Credits = trimV2LegScopes(input.Credits)

	if err := validationErr(operation, trimmed.Validate()); err != nil {
		return nil, createParams{}, err
	}

	if !legsSpanTwoScopes(trimmed.Debits, trimmed.Credits) {
		return nil, createParams{}, errors.NewValidationError(operation, fmt.Sprintf(
			"every leg names the same organization and ledger; a cross-ledger create needs legs in at least two organization and ledger pairs, use %s for a single-ledger transaction",
			single), nil)
	}

	key, ttl, mark := resolveIdempotency(ctx, trimmed.IdempotencyKey, gate)
	params := createParams{mark: mark}
	applyIdempotency(&params.XIdempotency, &params.XTTL, key, ttl)

	return &trimmed, params, nil
}

// trimV2LegScopes copies one side's legs with the surrounding whitespace removed
// from each leg's organization and ledger, filling nothing.
//
// It COPIES for the same reason scopeTransactionV2 does: writing through the
// caller's slice would change their input. Only the two identifiers are
// rewritten; a leg's Share pointer is shared with the caller's leg and only read.
// Trimming is what scopeLegField does to a leg that keeps its own pair, and
// here it also keeps " uuid " and "uuid" from counting as two pairs and reaching
// a server that does not trim.
func trimV2LegScopes(legs []models.TransactionV2Leg) []models.TransactionV2Leg {
	if legs == nil {
		return nil
	}

	out := make([]models.TransactionV2Leg, len(legs))
	copy(out, legs)

	for i := range out {
		out[i].OrganizationID = strings.TrimSpace(out[i].OrganizationID)
		out[i].LedgerID = strings.TrimSpace(out[i].LedgerID)
	}

	return out
}

// legsSpanTwoScopes reports whether the legs name at least two distinct
// organization and ledger pairs, comparing both identifiers ignoring letter
// case. Two pairs exist exactly when some leg differs from the first one, so
// the scan stops at the first leg that does.
func legsSpanTwoScopes(sides ...[]models.TransactionV2Leg) bool {
	var first *models.TransactionV2Leg

	for _, legs := range sides {
		for i := range legs {
			leg := &legs[i]

			if first == nil {
				first = leg

				continue
			}

			if !strings.EqualFold(leg.OrganizationID, first.OrganizationID) || !strings.EqualFold(leg.LedgerID, first.LedgerID) {
				return true
			}
		}
	}

	return false
}

// Get retrieves one transaction by ID. A server on the Midaz 4.6.0 contract
// returns it with its fee list in Fees.
//
// When ctx is tagged with sdkctx.WithoutTransactionFees, the request carries
// include_fees=false, and a 4.6.0 server answers without the list (Fees nil).
// Untagged, the request carries no query, as before the list existed.
func (f *transactionsV2Facade) Get(ctx context.Context, orgID, ledgerID, transactionID string) (*models.TransactionV2, error) {
	const operation = "V2.Transactions.Get"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "transactionID", transactionID); err != nil {
		return nil, err
	}

	var params *genledger.GetTransactionV2Params
	if sdkctx.TransactionFeesSuppressed(ctx) {
		params = &genledger.GetTransactionV2Params{IncludeFees: strPtr("false")}
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetTransactionV2(ctx, orgID, ledgerID, transactionID, params)

	return readOne[models.TransactionV2](operation, resp, err)
}

// GetFees retrieves only the fee list of one transaction: the fees the ledger
// evaluated for it, with Recorded and Available passed on as served (see
// models.TransactionFees). The SDK follows the Midaz 4.6.0 contract of this
// route, served on /v2 only, and does not check the server version. Any error
// response, the 404 for a transaction that does not exist included, comes
// back as the API error with the server's status and code. How a server
// earlier than 4.6.0 answers the route was not tested.
//
// When the ledger cannot read the list, the route answers 503 (code 0567)
// instead of a list. GetFees gives it no handling of its own: the SDK retries
// it as it retries any read answered with 503, and once the attempts are spent
// returns it as the API error.
//
// It sends no query whatever the context carries; sdkctx.WithoutTransactionFees
// applies to Get only.
func (f *transactionsV2Facade) GetFees(ctx context.Context, orgID, ledgerID, transactionID string) (*models.TransactionFees, error) {
	const operation = "V2.Transactions.GetFees"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "transactionID", transactionID); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetTransactionFeesV2(ctx, orgID, ledgerID, transactionID)

	return readOne[models.TransactionFees](operation, resp, err)
}

// List retrieves one cursor page of transactions under an org+ledger.
//
// The metadata predicate, the date range and Filters.ParentTransactionID narrow
// the result set; the parent filter is sent as parent_transaction_id on List
// and on every page Pages and All request. Asking for any other narrowing is
// REFUSED here rather than sent and ignored, which is
// the position operationsV2Facade.ListOperations already takes for its own
// filters: a filter with no wire slot is worse than an absent one, because the
// caller reads a full unfiltered result set as if it had been narrowed. On a
// money surface that is a reconciliation reading every transaction in the ledger
// and believing it read one status.
//
// The /v1 list refuses the same six, for the same reason and on the same
// evidence: both routes call ONE server function (transaction_handler.go:500 and
// transaction_v2_mirror_handler.go:148 both invoke handler.getAllTransactions),
// so the two surfaces cannot differ on those. See V1.Transactions.List for the
// full handler trace. The one difference is the SDK's: the /v1 list also
// refuses Filters.ParentTransactionID, which this list sends.
//
// Count is unaffected on both surfaces: countTransactionsByFilters and its /v2
// twin DO declare status and route, so those two filters are honoured there.
// Count refuses Filters.ParentTransactionID on both surfaces. Note what Count's
// default window is before reaching for it — see Count.
func (f *transactionsV2Facade) List(ctx context.Context, orgID, ledgerID string, opts models.TransactionsListOpts) (*models.ListResponse[models.TransactionV2], error) {
	const operation = "V2.Transactions.List"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	if err := refuseUndeclaredListFilters(operation, opts.Filters); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetAllTransactionsV2(ctx, orgID, ledgerID, listTransactionsV2Params(opts),
		metadataFilterEditors(opts)...)

	return readList[models.TransactionV2](operation, resp, err)
}

// refuseUndeclaredListFilters rejects the TransactionsFilters fields NEITHER
// transaction list honours, naming every one the caller set so a caller with
// three of them set fixes all three at once. Both List methods call it.
//
// Status and Route are on the list because the LIST route ignores them; the
// count endpoint declares and honours both, and Count does not call this.
func refuseUndeclaredListFilters(operation string, filters models.TransactionsFilters) error {
	undeclared := []struct {
		field string
		value string
	}{
		{"AssetCode", filters.AssetCode},
		{"Status", filters.Status},
		{"Reference", filters.Reference},
		{"SourceAccount", filters.SourceAccount},
		{"DestinationAccount", filters.DestinationAccount},
		{"Route", filters.Route},
	}

	var named []string

	for _, f := range undeclared {
		// Deliberately NOT TrimSpace: a value that is only whitespace is still a
		// value the caller SET, and trimming first let it slip both nets at once
		// — unnamed by this refusal, and unsent by any editor — so the caller got
		// the same silent full result set the refusal exists to prevent, this
		// time at a nonsense input. Emptiness here means the zero value.
		if f.value != "" {
			named = append(named, f.field)
		}
	}

	if len(named) == 0 {
		return nil
	}

	// The text is kept as it was for compatibility: callers and tests match it.
	// It predates the parent filter, which the /v2 list also honours
	// (Filters.ParentTransactionID) and which never reaches this refusal.
	return errors.NewValidationError(operation, fmt.Sprintf(
		"the transaction list does not narrow by %s on either surface; it honours only the "+
			"metadata predicate and the date range, so sending these would return every "+
			"transaction in the ledger unfiltered. Narrow client-side, carry the identifier in "+
			"metadata, or use Count for Status and Route — noting that Count with no date range "+
			"counts TODAY only, not the whole ledger",
		strings.Join(named, ", ")), nil)
}

// refuseUndeclaredCountFilters is refuseUndeclaredListFilters for the COUNT
// endpoint, whose honoured set is the complement of the list's: count declares
// status and route, and declares neither the metadata predicate nor the four
// account/asset/reference filters. Both Count methods call it.
//
// It exists for the same reason its list sibling does, and the failure it
// prevents is worse here. A dropped list filter returns more rows than the
// caller narrowed for, which a caller reading item ids may still notice. A
// dropped count filter returns a NUMBER — one that is plausible, unattributable,
// and read as the narrowed total it is not. countTransactionsV2Params and
// countTransactionsParams have no slot for any of these, and the count route
// carries no metadata editor, so every one of them was previously sent nowhere
// and reported as honoured.
func refuseUndeclaredCountFilters(operation string, filters models.TransactionsFilters) error {
	// A *bool has no empty string: a non-nil pointer, false included, is a value the caller set.
	restricted := ""
	if filters.Restricted != nil {
		restricted = "set"
	}

	undeclared := []struct {
		field string
		value string
	}{
		{"AssetCode", filters.AssetCode},
		{"Reference", filters.Reference},
		{"SourceAccount", filters.SourceAccount},
		{"DestinationAccount", filters.DestinationAccount},
		// The predicate is named by its key alone: Validate has already refused a
		// half-set pair, so a set key means a caller asking for metadata narrowing.
		{"MetadataKey", filters.MetadataKey},
		// The /v1 count declares no parent_transaction_id, and the /v2 count
		// accepts it but returns the same total with or without it, so on both
		// surfaces it would be reported as honoured while counting everything.
		{"ParentTransactionID", filters.ParentTransactionID},
		// No count route declares restricted, so it would count every transaction.
		{"Restricted", restricted},
	}

	var named []string

	for _, f := range undeclared {
		// Deliberately NOT TrimSpace, for the reason refuseUndeclaredListFilters
		// gives: a whitespace-only value is still a value the caller SET.
		if f.value != "" {
			named = append(named, f.field)
		}
	}

	if len(named) == 0 {
		return nil
	}

	return errors.NewValidationError(operation, fmt.Sprintf(
		"the transaction count does not narrow by %s on either surface; it honours only Status, "+
			"Route and the date range, so sending these would return a count of every transaction "+
			"in the window rather than the narrowed one. Count the narrowed set client-side from "+
			"List, or drop the filter",
		strings.Join(named, ", ")), nil)
}

// Pages yields one cursor page per iteration, advancing by the response
// next_cursor until it is empty. Every page request carries the same filters,
// Filters.ParentTransactionID included.
func (f *transactionsV2Facade) Pages(ctx context.Context, orgID, ledgerID string, opts models.TransactionsListOpts) iter.Seq2[*models.ListResponse[models.TransactionV2], error] {
	return cursorSeq(ctx, opts,
		func(o *models.TransactionsListOpts) *string { return &o.Cursor },
		func(current models.TransactionsListOpts) (*models.ListResponse[models.TransactionV2], error) {
			return f.List(ctx, orgID, ledgerID, current)
		})
}

// All yields every transaction across cursor pages, with the filters of
// Pages, Filters.ParentTransactionID included.
func (f *transactionsV2Facade) All(ctx context.Context, orgID, ledgerID string, opts models.TransactionsListOpts) iter.Seq2[models.TransactionV2, error] {
	return flattenPages(f.Pages(ctx, orgID, ledgerID, opts))
}

// Update patches a transaction's mutable fields — description and metadata.
// The value it moved and the accounts it touched are immutable by design.
func (f *transactionsV2Facade) Update(ctx context.Context, orgID, ledgerID, transactionID string, input *models.UpdateTransactionV2Input) (*models.TransactionV2, error) {
	const operation = "V2.Transactions.Update"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "transactionID", transactionID); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.TransactionV2](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.UpdateTransactionV2WithBody(ctx, orgID, ledgerID, transactionID,
			jsonContentType, body, idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}

// Commit finalizes a PENDING transaction (PENDING → APPROVED). On a member of a
// cross-ledger group the whole group commits, and Commit returns the addressed
// member.
//
// The action carries no body and is not auto-idempotent: it stamps
// X-Idempotency only when the caller supplied a key through
// sdkctx.WithIdempotencyKey. Committing twice is refused by the ledger on the
// second attempt, so an auto key would buy nothing.
func (f *transactionsV2Facade) Commit(ctx context.Context, orgID, ledgerID, transactionID string) (*models.TransactionV2, error) {
	const operation = "V2.Transactions.Commit"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "transactionID", transactionID); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readLifecycleV2 drains and closes the body via readRawResponse.
	resp, err := f.ledger.CommitTransactionV2WithBody(ctx, orgID, ledgerID, transactionID, jsonContentType, nil, actionIdempotencyEditors(ctx)...)

	return readLifecycleV2(operation, resp, err, func(tx *models.TransactionV2) bool {
		return strings.EqualFold(tx.ID, transactionID)
	})
}

// Revert reverses a committed transaction. It returns the CHILD reversal
// transaction — a new record whose ParentTransactionID points at the original —
// and never mutates the original. On a member of a cross-ledger group the whole
// group reverts, and Revert returns the reversal of the addressed member.
func (f *transactionsV2Facade) Revert(ctx context.Context, orgID, ledgerID, transactionID string) (*models.TransactionV2, error) {
	return f.revert(ctx, "V2.Transactions.Revert", orgID, ledgerID, transactionID, models.RevertTransactionV2Input{})
}

// RevertWithDescription is Revert with a description for the reverse
// transaction (Midaz 4.7.0 and later); an empty one keeps the original's. It
// is a shortcut for RevertWithInput with only Description set, and sends the
// same body.
func (f *transactionsV2Facade) RevertWithDescription(ctx context.Context, orgID, ledgerID, transactionID, description string) (*models.TransactionV2, error) {
	return f.revert(ctx, "V2.Transactions.RevertWithDescription", orgID, ledgerID, transactionID,
		models.RevertTransactionV2Input{Description: description})
}

// RevertWithInput is Revert with the optional revert body (Midaz 4.7.0 and
// later): the description of the reverse transaction and a single-use
// account-block exception that lets the reverse debit a blocked account. Only
// the filled fields are sent; an input with every field empty sends no body,
// exactly as Revert. A nil input or a malformed exception ID is refused before
// any request.
//
// Like Revert, it stamps X-Idempotency only when the caller supplied a key
// through sdkctx.WithIdempotencyKey, never an auto key, and without a key the
// request is sent once and not retried. When sending an exception, set a key:
// the exception is consumed on use, and a key lets the retry layer and the
// server deduplicate a resend after a lost response.
func (f *transactionsV2Facade) RevertWithInput(ctx context.Context, orgID, ledgerID, transactionID string, input *models.RevertTransactionV2Input) (*models.TransactionV2, error) {
	const operation = "V2.Transactions.RevertWithInput"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "transactionID", transactionID); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return f.revert(ctx, operation, orgID, ledgerID, transactionID, *input)
}

func (f *transactionsV2Facade) revert(ctx context.Context, operation, orgID, ledgerID, transactionID string, input models.RevertTransactionV2Input) (*models.TransactionV2, error) {
	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "transactionID", transactionID); err != nil {
		return nil, err
	}

	raw, err := revertV2Body(operation, input)
	if err != nil {
		return nil, err
	}

	var body io.Reader
	if raw != nil {
		body = bytes.NewReader(raw)
	}

	//nolint:bodyclose // readLifecycleV2 drains and closes the body via readRawResponse.
	resp, err := f.ledger.RevertTransactionV2WithBody(ctx, orgID, ledgerID, transactionID, jsonContentType, body, actionIdempotencyEditors(ctx)...)

	return readLifecycleV2(operation, resp, err, func(tx *models.TransactionV2) bool {
		return strings.EqualFold(tx.ParentTransactionID, transactionID)
	})
}

// revertV2Body builds the optional revert body: nil, so no body at all, when
// the input fills no field, else the generated RevertV2Request carrying only
// the filled fields.
func revertV2Body(operation string, input models.RevertTransactionV2Input) ([]byte, error) {
	var req genledger.RevertV2Request

	if input.Description != "" {
		description := input.Description
		req.Description = &description
	}

	if input.AccountBlockExceptionID != "" {
		exceptionID, err := uuid.Parse(input.AccountBlockExceptionID)
		if err != nil {
			return nil, errors.NewValidationError(operation, "accountBlockExceptionId must be a valid UUID", err)
		}

		req.AccountBlockExceptionId = &exceptionID
	}

	if req.Description == nil && req.AccountBlockExceptionId == nil {
		return nil, nil
	}

	raw, err := json.Marshal(req)
	if err != nil {
		return nil, errors.NewInternalError(operation, err)
	}

	return raw, nil
}

// lifecycleV2Response is a /v2 commit, cancel or revert 201: a TransactionV2, or
// the CrossLedgerTransactionGroupV2 when the transaction belongs to a group.
type lifecycleV2Response struct {
	models.TransactionV2
	GroupID      string                 `json:"groupId"`
	Transactions []models.TransactionV2 `json:"transactions"`
}

// readLifecycleV2 reads a commit or revert answer through decodeLifecycleV2.
func readLifecycleV2(operation string, resp *http.Response, err error, isMember func(*models.TransactionV2) bool) (*models.TransactionV2, error) {
	//nolint:bodyclose // readRawResponse closes resp.Body via defer before returning.
	httpResp, body, err := readRawResponse(resp, err)
	if err != nil {
		return nil, transportErr(operation, err)
	}

	return decodeLifecycleV2(operation, httpResp, body, isMember)
}

// decodeLifecycleV2 decodes a lifecycle answer. From a group it returns the
// member isMember picks; a group without one is a decode error naming the group.
func decodeLifecycleV2(operation string, resp *http.Response, body []byte, isMember func(*models.TransactionV2) bool) (*models.TransactionV2, error) {
	out, err := decodeOne[lifecycleV2Response](operation, resp.StatusCode, body, resp)
	if err != nil {
		return nil, err
	}

	if out.Transactions == nil {
		return &out.TransactionV2, nil
	}

	for i := range out.Transactions {
		if isMember(&out.Transactions[i]) {
			return &out.Transactions[i], nil
		}
	}

	return nil, errors.NewResponseDecodeError(operation, resp.StatusCode,
		fmt.Errorf("cross-ledger group %s carries no transaction for this call", out.GroupID))
}

// Cancel aborts a PENDING transaction (PENDING → CANCELED), releasing the value
// the hold reserved. On a member of a cross-ledger group the whole group
// cancels, and Cancel returns the addressed member.
//
// It is the ONE single-object call that tolerates a 2xx carrying no resource.
// Everything else on both surfaces refuses that shape in decodeOne, because a
// zero-valued model with a nil error is indistinguishable from a real result.
//
// The exemption is NOT "the server's /v2 projection is nil-preserving", which an
// earlier version of this comment claimed. That projection (newTransactionV2,
// components/ledger/internal/adapters/http/in/transaction_v2_output.go:232) is
// shared by the creates, commit, cancel, revert, get and update alike, and its
// nil branch is not reachable from any of their success paths — so it singles
// cancel out from nothing, and the same argument would exempt commit and revert
// too. What actually justifies it is narrower:
//
//	Cancel's answer is fully determined by the request. The transaction the
//	caller named is CANCELED, and the caller supplied its id. Synthesizing
//	that invents nothing.
//
// Commit and Revert are not determined that way. A revert answers with a NEW
// CHILD transaction whose id the caller cannot know, and a commit answers with
// the settled state the caller called in order to observe. Synthesizing either
// would fabricate money data, so both fail loudly through the shared guard.
//
// WHAT THE SYNTHESIZED VALUE CARRIES, AND WHAT IT DOES NOT. Only ID and
// Status.Code. Amount, AssetCode, Operations, Metadata and every timestamp are
// the ZERO value, with a nil error — so a caller that reads Operations or
// CreatedAt off a Cancel result gets an empty slice and a zero time rather than
// a failure. Read the transaction back with Get if the record matters.
//
// The tolerated shape is a proxy or gateway that dropped the body, not a
// documented server behaviour, and against the pinned server the branch is
// unreachable: CancelTransactionV2 is a shell over the same commitTransaction
// core the /v1 cancel calls and always projects a populated body
// (transaction_handler_v2.go:208-213; the /v1 shell is
// transaction_handler.go:293-298). It is kept for parity with the /v1 cancel,
// where the empty shape was observed.
func (f *transactionsV2Facade) Cancel(ctx context.Context, orgID, ledgerID, transactionID string) (*models.TransactionV2, error) {
	const operation = "V2.Transactions.Cancel"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "transactionID", transactionID); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readRawResponse closes resp.Body via defer before returning.
	resp, body, err := readRawResponse(f.ledger.CancelTransactionV2(ctx, orgID, ledgerID, transactionID, actionIdempotencyEditors(ctx)...))
	if err != nil {
		return nil, transportErr(operation, err)
	}

	if !isSuccess(resp.StatusCode) {
		return nil, decodeFacadeProblem(resp.StatusCode, body, resp)
	}

	if isEmptyBody(body) {
		return &models.TransactionV2{
			ID:     transactionID,
			Status: models.Status{Code: string(models.TransactionStatusCanceled)},
		}, nil
	}

	return decodeLifecycleV2(operation, resp, body, func(tx *models.TransactionV2) bool {
		return strings.EqualFold(tx.ID, transactionID)
	})
}

// Count returns the number of transactions matching the count-endpoint filters.
// Only status, route and the date range are honoured there; cursor, limit and
// sort do not apply to a count. Every other filter, Filters.ParentTransactionID
// included, is refused before the request is sent.
//
// THE DEFAULT WINDOW IS TODAY, NOT THE WHOLE LEDGER. The SDK omits the dates
// when opts leaves them unset, and the server then fills them in with the
// current UTC day: buildCountFilter defaults an absent start_date to today at
// 00:00:00 and an absent end_date to today at 23:59:59.999999999
// (count_transactions_by_filters.go:63-65 and 75-77). So Count with a zero
// TransactionsListOpts answers "how many transactions today", which a caller
// reading it as the ledger total will misread — and the number looks plausible.
//
// To count any other span, set StartDate and EndDate in the SAME formats List
// takes, from the same opts struct: a pure date (YYYY-MM-DD) or a date-time in
// RFC3339 (with "Z" or an offset), YYYY-MM-DDTHH:MM:SS or YYYY-MM-DD HH:MM:SS,
// where a value without a zone is read as UTC. The two bounds may use different
// formats. A pure date names a WHOLE day and both bounds are inclusive:
// 2026-01-01 to 2026-01-31 counts from the first instant of January 1st through
// the last instant of January 31st. A date-time bound names that exact instant.
// On Midaz v4.5.0 and later an end at 00:00:00 or 23:59:59 in its own offset is
// read as the whole day, so Count agrees with List; a ledger before v4.5.0 reads
// a date-time end on Count as that exact instant (its lists still widen it), so
// on those ledgers use a pure-date end to count a whole day.
// (countTransactionsParams sends every bound as RFC3339, because a Midaz ledger
// before v4.5.0 accepts only RFC3339 on this endpoint: a pure date is widened to
// the day boundaries, a zoneless date-time gets "Z" with the same clock, and an
// RFC3339 value goes as written, never converted to UTC, so the server reads the
// end's clock in its own offset.)
func (f *transactionsV2Facade) Count(ctx context.Context, orgID, ledgerID string, opts models.TransactionsListOpts) (int, error) {
	if err := requirePathIDs("V2.Transactions.Count", "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return 0, err
	}

	if err := opts.Validate(); err != nil {
		return 0, err
	}

	if err := refuseUndeclaredCountFilters("V2.Transactions.Count", opts.Filters); err != nil {
		return 0, err
	}

	//nolint:bodyclose // readCount closes resp.Body via defer.
	return readCount(f.ledger.CountTransactionsByFiltersV2(ctx, orgID, ledgerID, countTransactionsV2Params(opts)))
}
