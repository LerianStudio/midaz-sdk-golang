// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"io"
	"iter"
	"net/http"
	"strconv"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
)

// billingChargesFacade is the hand-written facade over the generated
// genledger.ClientWithResponses for maintenance billing charges: charging the
// maintenance fee of a period one batch of accounts at a time, listing the
// recorded charges and canceling one. The public surface is models.* plus
// *errors.Error; the generated types never leak.
//
// # Server versions
//
// The SDK follows the Midaz 4.6.0 contract of these routes, served on /v2
// only. Against a server without them the SDK passes the 404 on; this was not
// executed against an older server. The facade does not check the server
// version before calling.
//
// # One batch per call
//
// Charge sends one request and charges one batch of accounts. While the result
// reports HasMore, the caller resumes with WithCursor(result.NextCursor); the
// SDK never fetches the next batch by itself. Starting over from the first
// account is safe: an account already charged for the package and period
// answers replayed and is not charged again.
//
// # No X-Idempotency, no automatic retry
//
// The server does not read X-Idempotency on these routes: it charges each
// package, account and period at most once, and answers a second cancel of a
// charge with the same canceledAt. Charge and Cancel therefore never send the
// header — not by default, not with WithIdempotency(true) and not with a key
// in the context. Being keyless, the retry layer never resends it (a timeout
// or a 5xx is not retried); the auth layer, below it, may resend it once after
// a 401 when the client authenticates with a Bearer token provider, with the
// refreshed token. The caller may repeat either safely, because the server
// answers from its own state.
//
// # Pagination
//
// The listing is CURSOR-paginated in id order and requires the period. The
// iterators follow next_cursor and stop when it comes back empty or equal to
// the one sent.
type billingChargesFacade struct {
	ledger *genledger.ClientWithResponses
}

// newBillingChargesFacade wires the facade over a ledger plane client. It
// takes no idempotency gate: see the type doc.
func newBillingChargesFacade(ledger *genledger.ClientWithResponses) *billingChargesFacade {
	return &billingChargesFacade{ledger: ledger}
}

// Charge charges the maintenance fee of input.Period to one batch of accounts
// and returns the batch: one item per account visited, HasMore and, while
// accounts remain, NextCursor. It sends one request; pass result.NextCursor
// back with input.WithCursor to charge the next batch. The SDK never fetches
// the next batch by itself.
//
// The body carries the period and only the optional fields the input sets,
// without X-Idempotency: see the type doc for how a keyless write is resent.
// Repeating the call, or starting over without a cursor, is safe: the contract
// records each charge durably before it posts, an account already charged
// answers replayed and posts nothing, an account another call is posting
// answers in_flight, and an account the ledger refused answers refused with its
// code and is tried again by a later call for the period. On the PostgreSQL
// engine, a request the ledger cannot take in time answers 503 (0576) with
// Retry-After before any work, so nothing was applied and the call may be sent
// again after that interval.
func (f *billingChargesFacade) Charge(ctx context.Context, orgID, ledgerID string, input *models.ChargeBillingInput) (*models.BillingChargeResult, error) {
	const operation = "V2.BillingCharges.Charge"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.BillingChargeResult](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.ChargeBillingV2WithBody(ctx, orgID, ledgerID, jsonContentType, body))
	})
}

// List retrieves one cursor page of the recorded maintenance charges of a
// period: posted, refused and canceled. opts.Period is required and refused
// locally when missing or not in the YYYY-MM format.
func (f *billingChargesFacade) List(ctx context.Context, orgID, ledgerID string, opts models.BillingChargesListOpts) (*models.ListResponse[models.BillingCharge], error) {
	const operation = "V2.BillingCharges.List"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListBillingChargesV2(ctx, orgID, ledgerID, billingChargesListParams(opts))

	return readList[models.BillingCharge](operation, resp, err)
}

// Pages yields one cursor page of billing charges per iteration, following
// next_cursor and stopping when it comes back empty or equal to the one sent.
func (f *billingChargesFacade) Pages(ctx context.Context, orgID, ledgerID string, opts models.BillingChargesListOpts) iter.Seq2[*models.ListResponse[models.BillingCharge], error] {
	return cursorSeq(ctx, opts,
		func(o *models.BillingChargesListOpts) *string { return &o.Cursor },
		func(current models.BillingChargesListOpts) (*models.ListResponse[models.BillingCharge], error) {
			return f.List(ctx, orgID, ledgerID, current)
		})
}

// All yields every billing charge of the period across cursor pages.
func (f *billingChargesFacade) All(ctx context.Context, orgID, ledgerID string, opts models.BillingChargesListOpts) iter.Seq2[models.BillingCharge, error] {
	return flattenPages(f.Pages(ctx, orgID, ledgerID, opts))
}

// Cancel cancels a posted maintenance charge and returns it with status
// canceled, CanceledAt and, when the charge posted one, its fee transaction.
// The request carries no body and no X-Idempotency: see the type doc for how a
// keyless write is resent. A second cancel answers 200 with the same charge and
// canceledAt, so the caller may repeat it safely.
func (f *billingChargesFacade) Cancel(ctx context.Context, orgID, ledgerID, id string) (*models.BillingCharge, error) {
	const operation = "V2.BillingCharges.Cancel"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.CancelBillingChargeV2(ctx, orgID, ledgerID, id)

	return readOne[models.BillingCharge](operation, resp, err)
}

// billingChargesListParams renders the billing charge listing options into
// the generated params; a field is set only when the option is.
func billingChargesListParams(opts models.BillingChargesListOpts) *genledger.ListBillingChargesV2Params {
	params := &genledger.ListBillingChargesV2Params{}

	if opts.Period != "" {
		params.Period = strPtr(opts.Period)
	}

	if opts.BillingPackageID != "" {
		params.BillingPackageId = strPtr(opts.BillingPackageID)
	}

	if opts.Limit > 0 {
		params.Limit = strPtr(strconv.Itoa(opts.Limit))
	}

	if opts.Cursor != "" {
		params.Cursor = strPtr(opts.Cursor)
	}

	return params
}
