// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"io"
	"iter"
	"net/http"
	"strconv"
	"strings"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// feeChargesFacade is the hand-written facade over the generated
// genledger.ClientWithResponses for the service fee charges of an account:
// charging service codes against the account's plan, listing, reading and
// canceling the charges. The public surface is models.* plus *errors.Error;
// the generated types never leak.
//
// # Server versions
//
// The SDK follows the Midaz 4.6.0 contract of these routes, served on /v2
// only. Against a server without them the SDK passes the 404 on; this was not
// executed against an older server. The facade does not check the server
// version before calling.
//
// # Idempotency
//
// Charge always carries X-Idempotency, which the server requires on this route.
// The key comes from the input, then the context, then a generated one when the
// client enables idempotency; sdkctx.WithoutAutoIdempotency on the context
// suppresses that generation. When none resolves, or the resolved one is blank,
// Charge is refused locally and nothing is sent. With the key the server
// answers a repeat with the recorded charge, so the SDK may retry a transient
// failure. A generated key is new on every call: it protects a transport retry
// of one call, not a second call of the application, so set a key of your own
// to charge at most once. A retry under a caller-supplied key (input or
// context) may meet the first attempt still in flight and get 409/0084, which
// is passed on; under a key the SDK generated, the retry layer retries that
// 409/0084 itself, because the claim is the call's own earlier attempt. X-TTL
// is not sent: the server does not read it here.
//
// Cancel never carries X-Idempotency, in any configuration: the server does not
// read it on this route and answers a second cancel from the charge's state
// (200 with the same canceledAt). Being keyless, the retry layer never resends
// it (a timeout or a 5xx is not retried); the auth layer, below it, may resend
// it once after a 401 when the client authenticates with a Bearer token
// provider, with the refreshed token. The caller may repeat it safely.
//
// # Pagination
//
// The listing is PAGE-paginated, newest first, and carries no total, so
// Pagination.HasMore() does not apply. The iterators start at page 1 (or
// opts.Page) and stop on the first page shorter than the limit the server
// echoes, like accountPlansFacade.Pages.
type feeChargesFacade struct {
	ledger *genledger.ClientWithResponses
	// enableIdempotency gates the auto-generated X-Idempotency key on Charge;
	// an explicit or context-supplied key stamps regardless.
	enableIdempotency bool
}

// newFeeChargesFacade wires the facade over a ledger plane client.
func newFeeChargesFacade(ledger *genledger.ClientWithResponses, enableIdempotency bool) *feeChargesFacade {
	return &feeChargesFacade{ledger: ledger, enableIdempotency: enableIdempotency}
}

// chargeKeyRequired is the message of the local refusal of a fee charge
// without an idempotency key.
const chargeKeyRequired = "IdempotencyKey is required: set ChargeServiceFeesInput.IdempotencyKey (WithIdempotencyKey), " +
	"put a key on the context with sdkctx.WithIdempotencyKey, or enable client idempotency with midaz.WithIdempotency(true)"

// Charge charges the service codes of the input to an account, one unit per
// occurrence, against the account's plan, and returns the recorded charge.
//
// The idempotency key is required: it comes from input.IdempotencyKey, then the
// context (sdkctx.WithIdempotencyKey), then a generated one when the client
// enables idempotency, unless the context carries
// sdkctx.WithoutAutoIdempotency. When none resolves, or the one that resolves
// is blank, Charge returns a validation error naming IdempotencyKey and the
// three ways to supply it, and sends nothing; a blank key does not fall through
// to the next source. A generated key is new on every call, so it protects a
// transport retry of this call but not a second call of the application: set a
// key of your own to charge at most once. With the key a transient failure is
// retried. A retry under a caller-supplied key that meets the first attempt
// still in flight gets 409/0084, which is passed on; under a generated key the
// retry layer retries that 409/0084 itself. X-TTL is not sent.
func (f *feeChargesFacade) Charge(ctx context.Context, orgID, ledgerID, accountID string, input *models.ChargeServiceFeesInput) (*models.FeeCharge, error) {
	const operation = "V2.FeeCharges.Charge"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "accountID", accountID); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	// The server reads no X-TTL on this route, so the resolved TTL is dropped.
	key, _, mark := resolveIdempotency(ctx, input.IdempotencyKey, f.enableIdempotency)
	if strings.TrimSpace(key) == "" {
		return nil, errors.NewValidationError(operation, chargeKeyRequired, nil)
	}

	params := &genledger.ChargeServiceFeesV2Params{XIdempotency: key}

	return writeJSON[models.FeeCharge](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.ChargeServiceFeesV2WithBody(ctx, orgID, ledgerID, accountID, params, jsonContentType, body, mark...))
	})
}

// List retrieves one page of the fee charges of an account, newest first.
//
// The response carries no total, so Pagination.HasMore() does not apply on
// this listing: iterate with Pages or All, which stop on the first short page.
func (f *feeChargesFacade) List(ctx context.Context, orgID, ledgerID, accountID string, opts models.FeeChargesListOpts) (*models.ListResponse[models.FeeCharge], error) {
	const operation = "V2.FeeCharges.List"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "accountID", accountID); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListFeeChargesV2(ctx, orgID, ledgerID, accountID, feeChargesListParams(opts))

	return readList[models.FeeCharge](operation, resp, err)
}

// Pages yields one page of fee charges per iteration. It starts at page 1, or
// at opts.Page when set, and stops on the first page shorter than the limit
// the server echoes. When the number of charges is an exact multiple of the
// limit, one extra request returns the empty page that ends the iteration.
func (f *feeChargesFacade) Pages(ctx context.Context, orgID, ledgerID, accountID string, opts models.FeeChargesListOpts) iter.Seq2[*models.ListResponse[models.FeeCharge], error] {
	return shortPageSeq(ctx, opts,
		func(o *models.FeeChargesListOpts) *int { return &o.Page },
		func(o models.FeeChargesListOpts) (*models.ListResponse[models.FeeCharge], error) {
			return f.List(ctx, orgID, ledgerID, accountID, o)
		})
}

// All yields every fee charge of an account across pages.
func (f *feeChargesFacade) All(ctx context.Context, orgID, ledgerID, accountID string, opts models.FeeChargesListOpts) iter.Seq2[models.FeeCharge, error] {
	return flattenPages(f.Pages(ctx, orgID, ledgerID, accountID, opts))
}

// Get reads one fee charge of an account. A canceled charge carries
// CanceledAt; an active one has it nil.
func (f *feeChargesFacade) Get(ctx context.Context, orgID, ledgerID, accountID, id string) (*models.FeeCharge, error) {
	const operation = "V2.FeeCharges.Get"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "accountID", accountID, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetFeeChargeV2(ctx, orgID, ledgerID, accountID, id)

	return readOne[models.FeeCharge](operation, resp, err)
}

// Cancel cancels a recorded fee charge of an account and returns it with
// CanceledAt. The request carries no body and never X-Idempotency, in any
// configuration: the server does not read the key here and answers a second
// cancel from the charge's state (200 with the same canceledAt). Being keyless,
// the retry layer never resends it (a timeout or a 5xx is not retried); the
// auth layer, below it, may resend it once after a 401 when the client
// authenticates with a Bearer token provider, with the refreshed token. The
// caller may repeat it safely.
func (f *feeChargesFacade) Cancel(ctx context.Context, orgID, ledgerID, accountID, id string) (*models.FeeCharge, error) {
	const operation = "V2.FeeCharges.Cancel"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "accountID", accountID, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.CancelFeeChargeV2(ctx, orgID, ledgerID, accountID, id)

	return readOne[models.FeeCharge](operation, resp, err)
}

// feeChargesListParams renders the fee charge listing options into the
// generated params; a field is set only when the option is.
func feeChargesListParams(opts models.FeeChargesListOpts) *genledger.ListFeeChargesV2Params {
	params := &genledger.ListFeeChargesV2Params{}

	if opts.Limit > 0 {
		params.Limit = strPtr(strconv.Itoa(opts.Limit))
	}

	if opts.Page > 0 {
		params.Page = strPtr(strconv.Itoa(opts.Page))
	}

	if opts.Period != "" {
		params.Period = strPtr(opts.Period)
	}

	return params
}
