// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"io"
	"iter"
	"net/http"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
)

// accountsV2Facade serves the /v2 account surface.
//
// It is NARROWER than [accountsFacade] by design, and the difference is a
// deliberate de-duplication rather than a gap. On /v1 the same three
// account-scoped endpoints — a account's balances, its operations, its balances
// at an instant — are reachable through both V1.Accounts and
// V1.Balances/V1.Operations. Both spellings work, both are tested, and both
// exist because they were written at different times.
//
// V2 has ONE spelling per endpoint: those three live on [balancesV2Facade] and
// [operationsV2Facade], where the resource they return is named. A caller
// looking for balances reaches for Balances, and there is no second answer to
// keep in sync.
//
// What V2 adds over the V1 sibling is the external-account lookup, which /v1
// generated but never exposed until this epic.
//
// V2 also adds Close and CreateBlockExceptions, which follow the Midaz 4.6.0
// contract of their routes, served on /v2 only. Against a server without them
// the SDK passes the refusal on; this was not executed against an older server.
// The facade does not check the server version before calling.
//
// # Close and CreateBlockExceptions: sent once
//
// This section covers Close and CreateBlockExceptions only; every other write
// of the facade keeps the idempotency gate described on enableIdempotency.
//
// Close never sends X-Idempotency nor X-TTL — not by default, not with
// WithIdempotency(true) and not with a key in the context: the server does not
// read the key on the close, and a second close answers 409/0521.
//
// CreateBlockExceptions sends X-Idempotency as the other creates do: the
// sdkctx.WithIdempotencyKey key (with X-TTL from sdkctx.WithIdempotencyTTL),
// else a new random key per call with WithIdempotency(true), else none. Midaz
// 4.6 serves the route without honoring the key (a second batch with the same
// key creates new exceptions with new identifiers), so the batch is sent once
// with or without a key; on Midaz 4.7 a key reused with another body answers
// 409/0084.
//
// The retry layer never resends either of them (a timeout or a 5xx is not
// retried); the auth layer, below it, may resend them once after a 401 when the
// client authenticates with a Bearer token provider, with the refreshed token.
// Whether to repeat a failed call is the caller's decision: see each method for
// what a repeat does.
type accountsV2Facade struct {
	ledger *genledger.ClientWithResponses
	// enableIdempotency gates auto-generated X-Idempotency keys on writes; an
	// explicit or context-supplied key stamps regardless.
	enableIdempotency bool
}

// newAccountsV2Facade wires the facade over a ledger plane client.
func newAccountsV2Facade(ledger *genledger.ClientWithResponses, enableIdempotency bool) *accountsV2Facade {
	return &accountsV2Facade{ledger: ledger, enableIdempotency: enableIdempotency}
}

// List retrieves one page of accounts under an org+ledger.
func (f *accountsV2Facade) List(ctx context.Context, orgID, ledgerID string, opts models.AccountsListOpts) (*models.ListResponse[models.Account], error) {
	const operation = "V2.Accounts.List"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListAccountsV2(ctx, orgID, ledgerID, listAccountsV2Params(opts), listAccountsReqEditors(opts)...)

	return readList[models.Account](operation, resp, err)
}

// Pages yields one full page per iteration, advancing by page number.
func (f *accountsV2Facade) Pages(ctx context.Context, orgID, ledgerID string, opts models.AccountsListOpts) iter.Seq2[*models.ListResponse[models.Account], error] {
	return pageSeq(ctx, opts,
		func(o *models.AccountsListOpts) *int { return &o.Page },
		func(current models.AccountsListOpts) (*models.ListResponse[models.Account], error) {
			return f.List(ctx, orgID, ledgerID, current)
		})
}

// All yields every account across pages.
func (f *accountsV2Facade) All(ctx context.Context, orgID, ledgerID string, opts models.AccountsListOpts) iter.Seq2[models.Account, error] {
	return flattenPages(f.Pages(ctx, orgID, ledgerID, opts))
}

// Create registers a new account under an org+ledger.
func (f *accountsV2Facade) Create(ctx context.Context, orgID, ledgerID string, input *models.CreateAccountInput) (*models.Account, error) {
	const operation = "V2.Accounts.Create"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.Account](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateAccountV2WithBody(ctx, orgID, ledgerID, &genledger.CreateAccountV2Params{},
			jsonContentType, body, idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}

// Get retrieves one account by ID.
func (f *accountsV2Facade) Get(ctx context.Context, orgID, ledgerID, id string) (*models.Account, error) {
	const operation = "V2.Accounts.Get"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetAccountByIDV2(ctx, orgID, ledgerID, id)

	return readOne[models.Account](operation, resp, err)
}

// GetByAlias retrieves one account by its alias, a path segment on
// .../accounts/alias/{alias}.
func (f *accountsV2Facade) GetByAlias(ctx context.Context, orgID, ledgerID, alias string) (*models.Account, error) {
	const operation = "V2.Accounts.GetByAlias"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "alias", alias); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetAccountByAliasV2(ctx, orgID, ledgerID, alias)

	return readOne[models.Account](operation, resp, err)
}

// GetByExternalCode retrieves the ledger's EXTERNAL account for an asset code —
// the counterparty every deposit is drawn from and every withdrawal is paid
// into. The code is the bare asset code ("USD"); the "@external/USD" alias
// spelling is prohibited on the alias route, so this is the only way in.
func (f *accountsV2Facade) GetByExternalCode(ctx context.Context, orgID, ledgerID, code string) (*models.Account, error) {
	const operation = "V2.Accounts.GetByExternalCode"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "code", code); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetAccountExternalByCodeV2(ctx, orgID, ledgerID, code)

	return readOne[models.Account](operation, resp, err)
}

// Update patches an account by ID.
func (f *accountsV2Facade) Update(ctx context.Context, orgID, ledgerID, id string, input *models.UpdateAccountInput) (*models.Account, error) {
	const operation = "V2.Accounts.Update"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "id", id); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.Account](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.UpdateAccountV2WithBody(ctx, orgID, ledgerID, id, jsonContentType, body,
			idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}

// Delete removes an account by ID.
func (f *accountsV2Facade) Delete(ctx context.Context, orgID, ledgerID, id string) error {
	const operation = "V2.Accounts.Delete"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "id", id); err != nil {
		return err
	}

	//nolint:bodyclose // deleteResource drains and closes the body via readRawResponse.
	resp, err := f.ledger.DeleteAccountV2(ctx, orgID, ledgerID, id, &genledger.DeleteAccountV2Params{},
		idempotencyEditors(ctx, f.enableIdempotency)...)

	return deleteResource(operation, resp, err)
}

// Close closes an account by ID. The server closes only an account whose
// balances are all exactly zero; closing is permanent and every later movement
// that touches the account is refused (0519). The account keeps its status:
// the closing instant is read back as ClosedAt through Get. Close itself makes
// no read.
//
// The request carries no body and no X-Idempotency, and is sent once: see the
// type doc. A 2xx is success, and every refusal comes back as an error with
// the HTTP status and the Midaz code, none turned into success. After a timeout
// the outcome is unknown: repeating the call and getting 409/0521 means the
// account is already closed. The other refusals the contract names are 422 for
// an external account (0074), balances that are not zero (0523), funds held by
// a pending transaction (0524) or pending fees (0527, 0528); 409 for a closing
// already in progress (0522), an account held by another operation (0526) or
// accounting still settling (0518), the last two of which the contract says
// may be retried later; and 503 (0520) for an unavailable dependency. The SDK
// repeats none of them: that is the caller's decision.
func (f *accountsV2Facade) Close(ctx context.Context, orgID, ledgerID, id string) error {
	const operation = "V2.Accounts.Close"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "id", id); err != nil {
		return err
	}

	// The close answers 204 with no body, which is the shape deleteResource
	// decides on: success on the status alone, the RFC 9457 error otherwise.
	//
	//nolint:bodyclose // deleteResource drains and closes the body via readRawResponse.
	resp, err := f.ledger.CloseAccountV2(ctx, orgID, ledgerID, id)

	return deleteResource(operation, resp, err)
}

// CreateBlockExceptions creates a batch of 1 to 100 single-use exceptions, each
// authorizing one debit of an exact amount from a blocked account, and returns
// them in request order with their identifier and ExpiresAt. A transaction
// create sends the identifier as AccountBlockExceptionID; the exception expires
// on first use or when its TTL elapses (server default 300 seconds when the
// input leaves it unset).
//
// The batch is validated locally first (input.Validate) and nothing is sent
// when it is refused. Whether an alias exists is left to the server (404/0507).
// The request carries X-Idempotency by the create rule and is sent once: see
// the type doc. Repeating the call against Midaz 4.6 creates NEW exceptions,
// and after a timeout the ones the first call may have created stay valid
// until their TTL elapses without the caller holding their identifiers, so
// prefer a short TTL. A 2xx without the result is an error, never an empty
// batch.
func (f *accountsV2Facade) CreateBlockExceptions(ctx context.Context, orgID, ledgerID string, input *models.CreateAccountBlockExceptionsInput) (*models.AccountBlockExceptions, error) {
	const operation = "V2.Accounts.CreateBlockExceptions"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.AccountBlockExceptions](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateAccountBlockExceptionsV2WithBody(ctx, orgID, ledgerID, nil, jsonContentType, body, idempotencyEditorsOnce(ctx, f.enableIdempotency)...))
	})
}

// Count returns the total number of accounts under an org+ledger.
func (f *accountsV2Facade) Count(ctx context.Context, orgID, ledgerID string) (int, error) {
	if err := requirePathIDs("V2.Accounts.Count", "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return 0, err
	}

	//nolint:bodyclose // readCount closes resp.Body via defer.
	return readCount(f.ledger.CountAccountsV2(ctx, orgID, ledgerID))
}
