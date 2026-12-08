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

// accountTypesFacade is the Phase 2 (Task 2.1.b) hand-written facade over the
// generated genledger.ClientWithResponses, following the Organizations exemplar.
// The public surface is exactly models.AccountType + *errors.Error + the
// List/Pages/All trinaldo + full CRUD.
//
// Account types are organization+ledger scoped, so every method threads orgID
// and ledgerID through to the generated client.
//
// Two wire notes specific to this resource:
//   - The response carries uuid.UUID IDs (models.AccountType.ID et al.); they
//     decode straight from the JSON body via json.Unmarshal, so nothing special
//     is needed on the read path.
//   - ListAccountTypesParams exposes both Page and Cursor. The server
//     paginates this route by cursor and ignores page: Cursor carries
//     opts.Cursor, and Page is still sent when the caller sets it, as before,
//     although it has no effect on the server.
type accountTypesFacade struct {
	ledger *genledger.ClientWithResponses
	// enableIdempotency gates auto-generated X-Idempotency keys on writes; an
	// explicit or context-supplied key stamps regardless.
	enableIdempotency bool
}

// newAccountTypesFacade wires the facade over a ledger plane client.
func newAccountTypesFacade(ledger *genledger.ClientWithResponses, enableIdempotency bool) *accountTypesFacade {
	return &accountTypesFacade{ledger: ledger, enableIdempotency: enableIdempotency}
}

// List retrieves one page of account types under an org+ledger, normalized into
// the public model. opts.Cursor selects the page (empty means the first page
// and is not sent).
func (f *accountTypesFacade) List(ctx context.Context, orgID, ledgerID string, opts models.AccountTypesListOpts) (*models.ListResponse[models.AccountType], error) {
	const operation = "AccountTypes.List"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListAccountTypes(ctx, orgID, ledgerID, listAccountTypesParams(opts), listAccountTypesReqEditors(opts)...)

	return readList[models.AccountType](operation, resp, err)
}

// Pages yields one cursor page per iteration, starting at opts.Cursor (the
// first page when empty) and advancing by the response next_cursor until it is
// empty or repeats the cursor just sent. Every request carries the same
// filters, and page only when the caller set opts.Page.
func (f *accountTypesFacade) Pages(ctx context.Context, orgID, ledgerID string, opts models.AccountTypesListOpts) iter.Seq2[*models.ListResponse[models.AccountType], error] {
	return cursorSeq(ctx, opts,
		func(o *models.AccountTypesListOpts) *string { return &o.Cursor },
		func(current models.AccountTypesListOpts) (*models.ListResponse[models.AccountType], error) {
			return f.List(ctx, orgID, ledgerID, current)
		})
}

// All yields every account type across cursor pages, transparently advancing
// pagination.
func (f *accountTypesFacade) All(ctx context.Context, orgID, ledgerID string, opts models.AccountTypesListOpts) iter.Seq2[models.AccountType, error] {
	return flattenPages(f.Pages(ctx, orgID, ledgerID, opts))
}

// Create registers a new account type under an org+ledger via the write-facade
// pattern (marshal input -> rewindable *bytes.Reader -> WithBody variant).
func (f *accountTypesFacade) Create(ctx context.Context, orgID, ledgerID string, input *models.CreateAccountTypeInput) (*models.AccountType, error) {
	const operation = "AccountTypes.Create"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.AccountType](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateAccountTypeWithBody(ctx, orgID, ledgerID, nil, jsonContentType, body,
			idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}

// Get retrieves one account type by ID under an org+ledger.
func (f *accountTypesFacade) Get(ctx context.Context, orgID, ledgerID, id string) (*models.AccountType, error) {
	const operation = "AccountTypes.Get"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetAccountTypeByID(ctx, orgID, ledgerID, id)

	return readOne[models.AccountType](operation, resp, err)
}

// Update patches an account type by ID under an org+ledger. Same write-facade
// pattern as Create.
func (f *accountTypesFacade) Update(ctx context.Context, orgID, ledgerID, id string, input *models.UpdateAccountTypeInput) (*models.AccountType, error) {
	const operation = "AccountTypes.Update"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "id", id); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.AccountType](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.UpdateAccountTypeWithBody(ctx, orgID, ledgerID, id, jsonContentType, body,
			idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}

// Delete removes an account type by ID under an org+ledger. The server returns
// 204 with no body on success.
func (f *accountTypesFacade) Delete(ctx context.Context, orgID, ledgerID, id string) error {
	const operation = "AccountTypes.Delete"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "id", id); err != nil {
		return err
	}

	//nolint:bodyclose // deleteResource drains and closes the body via readRawResponse.
	resp, err := f.ledger.DeleteAccountType(ctx, orgID, ledgerID, id, idempotencyEditors(ctx, f.enableIdempotency)...)

	return deleteResource(operation, resp, err)
}

// listAccountTypesParams renders the pagination/sort/date fields plus the one
// filter (key_value) that has a slot in the generated ListAccountTypesParams.
// Cursor is set when opts.Cursor is non-empty (the server paginates by cursor);
// Page is still set when opts.Page > 0, as before, although the server ignores
// it. The name and include_deleted filters have no slot and are carried by
// listAccountTypesReqEditors instead.
func listAccountTypesParams(opts models.AccountTypesListOpts) *genledger.ListAccountTypesParams {
	params := &genledger.ListAccountTypesParams{}

	if opts.Limit > 0 {
		params.Limit = strPtr(strconv.Itoa(opts.Limit))
	}

	if opts.Page > 0 {
		params.Page = strPtr(strconv.Itoa(opts.Page))
	}

	if opts.Cursor != "" {
		params.Cursor = strPtr(opts.Cursor)
	}

	if opts.SortDirection != "" {
		params.SortOrder = strPtr(string(opts.SortDirection))
	}

	if opts.StartDate != "" {
		params.StartDate = strPtr(opts.StartDate)
	}

	if opts.EndDate != "" {
		params.EndDate = strPtr(opts.EndDate)
	}

	if opts.Filters.KeyValue != "" {
		params.KeyValue = strPtr(opts.Filters.KeyValue)
	}

	return params
}

// listAccountTypesReqEditors carries the filters the generated
// ListAccountTypesParams cannot express. The ledger OAS omits name and
// include_deleted from the account-types list endpoint, so the SDK injects each
// as a query param rather than dropping it silently. Returns nil when neither
// is set so the common path adds zero overhead.
func listAccountTypesReqEditors(opts models.AccountTypesListOpts) []genledger.RequestEditorFn {
	var editors []genledger.RequestEditorFn

	if opts.Filters.Name != "" {
		editors = append(editors, setQueryParam("name", opts.Filters.Name))
	}

	if opts.Filters.IncludeDeleted {
		editors = append(editors, setQueryParam("include_deleted", "true"))
	}

	return editors
}
