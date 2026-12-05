// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"encoding/json"
	"io"
	"iter"
	"net/http"
	"strconv"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// feeDebtsFacade is the hand-written facade over the generated
// genledger.ClientWithResponses for fee debts: the share of a deferrable fee a
// debtor balance could not fund, listed with the account's open total, read
// one by one, and collected on demand. The public surface is models.* plus
// *errors.Error; the generated types never leak.
//
// # Server versions
//
// The SDK follows the Midaz 4.6.0 contract of these routes, served on /v2
// only. Against a server without them the SDK passes the 404 on; this was not
// executed against an older server. The facade does not check the server
// version before calling.
//
// # Idempotency of Collect
//
// Collect carries X-Idempotency when a key resolves: from the input, then the
// context, then a generated one when the client enables idempotency; X-TTL
// rides along when the context sets it. With a key the server answers a repeat
// with the first collection, so the SDK may retry the call on a transient
// failure. Without a key every call is a new collection: the retry layer never
// resends it (a timeout or a 5xx is not retried); the auth layer, below it, may
// resend it once after a 401 when the client authenticates with a Bearer token
// provider, with the refreshed token. A retry under a caller-supplied key
// (input or context) may meet the first attempt still in flight and get
// 409/0084, which is passed on; under a key the SDK generated, the retry layer
// retries that 409/0084 itself, because the claim is the call's own earlier
// attempt.
//
// # Pagination
//
// The listing is CURSOR-paginated, oldest first. The iterators follow
// next_cursor and stop when it comes back empty or equal to the one sent.
type feeDebtsFacade struct {
	ledger *genledger.ClientWithResponses
	// enableIdempotency gates the auto-generated X-Idempotency key on Collect;
	// an explicit or context-supplied key stamps regardless.
	enableIdempotency bool
}

// newFeeDebtsFacade wires the facade over a ledger plane client.
func newFeeDebtsFacade(ledger *genledger.ClientWithResponses, enableIdempotency bool) *feeDebtsFacade {
	return &feeDebtsFacade{ledger: ledger, enableIdempotency: enableIdempotency}
}

// List retrieves one cursor page of the fee debts of a ledger, with OpenTotal
// when opts narrow the listing to one account.
//
// The body is the ledger's list envelope plus openTotal, so it decodes into
// models.FeeDebtList after the same refusals every list read makes
// (guardListBody): a 2xx with an empty body, null or {} is an error, not an
// empty page.
func (f *feeDebtsFacade) List(ctx context.Context, orgID, ledgerID string, opts models.FeeDebtsListOpts) (*models.FeeDebtList, error) {
	const operation = "V2.FeeDebts.List"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readRawResponse closes resp.Body via defer before returning.
	httpResp, body, err := readRawResponse(f.ledger.ListFeeDebtsV2(ctx, orgID, ledgerID, feeDebtsListParams(opts)))
	if err != nil {
		return nil, transportErr(operation, err)
	}

	if err := guardListBody(operation, httpResp.StatusCode, body, httpResp); err != nil {
		return nil, err
	}

	var list models.FeeDebtList
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, errors.NewResponseDecodeError(operation, httpResp.StatusCode, err)
	}

	if list.Items == nil {
		list.Items = []models.FeeDebt{}
	}

	return &list, nil
}

// Pages yields one cursor page of fee debts per iteration, following
// next_cursor and stopping when it comes back empty or equal to the one sent.
// OpenTotal is a total of the account, not of a page, so it is only on List.
func (f *feeDebtsFacade) Pages(ctx context.Context, orgID, ledgerID string, opts models.FeeDebtsListOpts) iter.Seq2[*models.ListResponse[models.FeeDebt], error] {
	return cursorSeq(ctx, opts,
		func(o *models.FeeDebtsListOpts) *string { return &o.Cursor },
		func(current models.FeeDebtsListOpts) (*models.ListResponse[models.FeeDebt], error) {
			list, err := f.List(ctx, orgID, ledgerID, current)
			if err != nil {
				return nil, err
			}

			return &list.ListResponse, nil
		})
}

// All yields every fee debt across cursor pages.
func (f *feeDebtsFacade) All(ctx context.Context, orgID, ledgerID string, opts models.FeeDebtsListOpts) iter.Seq2[models.FeeDebt, error] {
	return flattenPages(f.Pages(ctx, orgID, ledgerID, opts))
}

// Get reads one fee debt. Its id is not a UUID: it is the origin transaction
// id and the fee debit posting, as <transactionId>:from:0:debit, and it is sent
// in the path as the listing returns it.
func (f *feeDebtsFacade) Get(ctx context.Context, orgID, ledgerID, id string) (*models.FeeDebt, error) {
	const operation = "V2.FeeDebts.Get"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetFeeDebtV2(ctx, orgID, ledgerID, id)

	return readOne[models.FeeDebt](operation, resp, err)
}

// Collect settles the open fee debts of a debtor balance from its available
// funds, oldest first, up to input.MaxAmount, in one transaction, and returns
// what was collected. Collected is "0" and TransactionID nil when nothing was
// settled.
//
// The body carries the account alias and only the optional fields the input
// sets. X-Idempotency is sent only when a key resolves (input, then context,
// then a generated one when the client enables idempotency), with X-TTL when
// the context sets it; then a repeat answers the first collection and the SDK
// may retry a transient failure. Without a key each call collects again, the
// retry layer does not resend it, and a context TTL without a key is not sent
// either. See the type doc for the 401 resend and for how a 409/0084 on a retry
// is handled.
func (f *feeDebtsFacade) Collect(ctx context.Context, orgID, ledgerID string, input *models.CollectFeeDebtsInput) (*models.FeeDebtCollection, error) {
	const operation = "V2.FeeDebts.Collect"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	key, ttl, mark := resolveIdempotency(ctx, input.IdempotencyKey, f.enableIdempotency)

	// Without a key the params stay nil: no X-Idempotency, no X-TTL, and the
	// retry layer sends the keyless write once.
	var params *genledger.CollectFeeDebtsV2Params
	if key != "" {
		params = &genledger.CollectFeeDebtsV2Params{}
		applyIdempotency(&params.XIdempotency, &params.XTTL, key, ttl)
	}

	return writeJSON[models.FeeDebtCollection](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CollectFeeDebtsV2WithBody(ctx, orgID, ledgerID, params, jsonContentType, body, mark...))
	})
}

// feeDebtsListParams renders the fee debt listing options into the generated
// params; a field is set only when the option is. Status and OriginType are
// passed as given.
func feeDebtsListParams(opts models.FeeDebtsListOpts) *genledger.ListFeeDebtsV2Params {
	params := &genledger.ListFeeDebtsV2Params{}

	if opts.AccountAlias != "" {
		params.AccountAlias = strPtr(opts.AccountAlias)
	}

	if opts.BalanceKey != "" {
		params.BalanceKey = strPtr(opts.BalanceKey)
	}

	if opts.Status != "" {
		params.Status = strPtr(string(opts.Status))
	}

	if opts.OriginType != "" {
		params.OriginType = strPtr(string(opts.OriginType))
	}

	if opts.Limit > 0 {
		params.Limit = strPtr(strconv.Itoa(opts.Limit))
	}

	if opts.Cursor != "" {
		params.Cursor = strPtr(opts.Cursor)
	}

	return params
}
