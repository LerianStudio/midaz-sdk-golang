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
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// transactionRoutesFacade is the Phase 2 (Task 2.3.2) hand-written facade over
// the generated genledger.ClientWithResponses. It preserves the prior wire
// format byte-for-byte:
// same org+ledger-scoped /transaction-routes path, same verbs (List/Get GET,
// Create POST, Update PATCH, Delete DELETE), and the same query params.
//
// Transaction routes compose operation-routes by ID. The create body carries
// operationRoutes as a FLAT array of UUID strings (models.CreateTransactionRouteInput
// embeds []uuid.UUID, which json.Marshal renders as ["<uuid>", ...]) — never an
// array of objects. This matches the legacy json.Marshal(input) wire.
//
// Like operation-routes, this is a CURSOR-paginated list. Pages advances by
// echoing the response next_cursor back into the request and stops on an empty
// cursor — never HasMore(), whose page-based heuristic can loop forever on a
// full terminal page that carries no cursor.
//
// ListTransactionRoutesParams exposes slots for limit/start_date/end_date/
// sort_order/cursor. The name/status/operation_route_id filters have no slot in
// the ledger OAS, so the facade injects each as a query param via a request
// editor (matching the legacy ToQueryParams wire keys).
//
// Auto-idempotency IS wired: each write threads idempotencyEditors(ctx,
// f.enableIdempotency), which stamps X-Idempotency (and X-TTL when set) on the
// outbound request, gated on enableIdempotency. An explicit or context-supplied
// key (sdkctx.WithIdempotencyKey) stamps regardless of the gate. Writes stay
// replay-safe via the rewindable *bytes.Reader body in writeJSON. The public
// surface stays models.* + *errors.Error; the generated types never leak.
type transactionRoutesFacade struct {
	ledger *genledger.ClientWithResponses
	// enableIdempotency gates auto-generated X-Idempotency keys on writes; an
	// explicit or context-supplied key stamps regardless.
	enableIdempotency bool
}

// newTransactionRoutesFacade wires the facade over a ledger plane client.
func newTransactionRoutesFacade(ledger *genledger.ClientWithResponses, enableIdempotency bool) *transactionRoutesFacade {
	return &transactionRoutesFacade{ledger: ledger, enableIdempotency: enableIdempotency}
}

// List retrieves one cursor page of transaction routes under an org+ledger.
//
// Filters.Alias is refused with a validation error before any request: the /v1
// server ignores the alias parameter and returns every route, which would read
// exactly like a narrowed page. Use V2.TransactionRoutes.List to filter by
// alias.
func (f *transactionRoutesFacade) List(ctx context.Context, orgID, ledgerID string, opts models.TransactionRoutesListOpts) (*models.ListResponse[models.TransactionRoute], error) {
	const operation = "TransactionRoutes.List"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	// The alias filter is a /v2 list feature. Refusing it here, rather than
	// dropping it, keeps a caller from reading every route as the one route the
	// alias names. Pages and All call List, so they refuse it too.
	if opts.Filters.Alias != "" {
		return nil, errors.NewValidationError(operation,
			"the /v1 transaction route list does not narrow by the Alias filter; use V2.TransactionRoutes.List, "+
				"which sends it as alias", nil)
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListTransactionRoutes(ctx, orgID, ledgerID, listTransactionRoutesParams(opts), listTransactionRoutesReqEditors(opts)...)

	return readList[models.TransactionRoute](operation, resp, err)
}

// Pages yields one cursor page per iteration, advancing by the response
// next_cursor until it is empty. It refuses what List refuses, including
// Filters.Alias; use V2.TransactionRoutes.Pages for that filter.
func (f *transactionRoutesFacade) Pages(ctx context.Context, orgID, ledgerID string, opts models.TransactionRoutesListOpts) iter.Seq2[*models.ListResponse[models.TransactionRoute], error] {
	return func(yield func(*models.ListResponse[models.TransactionRoute], error) bool) {
		current := opts

		for {
			if ctx.Err() != nil {
				yield(nil, ctx.Err())
				return
			}

			page, err := f.List(ctx, orgID, ledgerID, current)
			if err != nil {
				yield(nil, err)
				return
			}

			if !yield(page, nil) {
				return
			}

			// Cursor-pure stop: this endpoint paginates by next_cursor, so the
			// only sound terminal signal is an empty cursor. HasMore()'s
			// page-based heuristic would loop forever on a full terminal page
			// that carries no next_cursor.
			if page.Pagination.NextCursor == "" {
				return
			}

			current.Cursor = page.Pagination.NextCursor
		}
	}
}

// All yields every transaction route across cursor pages, transparently
// advancing pagination. It refuses what List refuses, including Filters.Alias;
// use V2.TransactionRoutes.All for that filter.
func (f *transactionRoutesFacade) All(ctx context.Context, orgID, ledgerID string, opts models.TransactionRoutesListOpts) iter.Seq2[models.TransactionRoute, error] {
	return flattenPages(f.Pages(ctx, orgID, ledgerID, opts))
}

// Create registers a new transaction route under an org+ledger via the
// write-facade pattern (marshal input -> rewindable *bytes.Reader -> WithBody
// variant). The input's operationRoutes serialize as a flat UUID array. The
// server returns 200 on success.
//
// A filled Alias or a non-empty OptionalOperationRoutes is refused with a
// validation error before any request, because the /v1 server rejects both
// fields (code 0053). A non-empty OperationRouteLinks is refused the same way,
// because the /v1 server rejects objects in operationRoutes (code 0094). Use
// V2.TransactionRoutes.Create for them.
func (f *transactionRoutesFacade) Create(ctx context.Context, orgID, ledgerID string, input *models.CreateTransactionRouteInput) (*models.TransactionRoute, error) {
	const operation = "TransactionRoutes.Create"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	// Refused before Validate so a malformed alias gets the "use /v2" answer
	// rather than the alias format rule. A nil input falls through to Validate.
	if input != nil {
		if err := refuseV1TransactionRouteBodyFields(operation, input.Alias, len(input.OptionalOperationRoutes) > 0,
			len(input.OperationRouteLinks) > 0, "V2.TransactionRoutes.Create"); err != nil {
			return nil, err
		}
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.TransactionRoute](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateTransactionRouteWithBody(ctx, orgID, ledgerID, nil, jsonContentType, body, idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}

// Get retrieves one transaction route by ID under an org+ledger.
func (f *transactionRoutesFacade) Get(ctx context.Context, orgID, ledgerID, id string) (*models.TransactionRoute, error) {
	const operation = "TransactionRoutes.Get"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetTransactionRouteByID(ctx, orgID, ledgerID, id)

	return readOne[models.TransactionRoute](operation, resp, err)
}

// Update patches a transaction route by ID under an org+ledger. Same
// write-facade pattern as Create; the server returns 200 on success.
//
// A filled Alias or any non-nil OptionalOperationRoutes, the empty list
// included, is refused with a validation error before any request, because the
// /v1 server rejects both fields (code 0053). Any non-nil OperationRouteLinks,
// the empty list included, is refused the same way, because the /v1 server
// rejects objects in operationRoutes (code 0094). Use
// V2.TransactionRoutes.Update for them.
func (f *transactionRoutesFacade) Update(ctx context.Context, orgID, ledgerID, id string, input *models.UpdateTransactionRouteInput) (*models.TransactionRoute, error) {
	const operation = "TransactionRoutes.Update"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "id", id); err != nil {
		return nil, err
	}

	// Same order as Create. An empty list is refused too: it would be sent as
	// [] and the /v1 server rejects the field whatever its value.
	if input != nil {
		if err := refuseV1TransactionRouteBodyFields(operation, input.Alias, input.OptionalOperationRoutes != nil,
			input.OperationRouteLinks != nil, "V2.TransactionRoutes.Update"); err != nil {
			return nil, err
		}
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.TransactionRoute](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.UpdateTransactionRouteWithBody(ctx, orgID, ledgerID, id, jsonContentType, body, idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}

// Delete removes a transaction route by ID under an org+ledger. The server
// returns 204 with no body on success.
func (f *transactionRoutesFacade) Delete(ctx context.Context, orgID, ledgerID, id string) error {
	const operation = "TransactionRoutes.Delete"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "id", id); err != nil {
		return err
	}

	//nolint:bodyclose // deleteResource drains and closes the body via readRawResponse.
	resp, err := f.ledger.DeleteTransactionRoute(ctx, orgID, ledgerID, id, idempotencyEditors(ctx, f.enableIdempotency)...)

	return deleteResource(operation, resp, err)
}

// refuseV1TransactionRouteBodyFields refuses, with a validation error naming
// the field, the transaction-route body fields only /v2 accepts: the /v1
// server rejects alias and optionalOperationRoutes with code 0053, and the
// OperationRouteLinks objects in operationRoutes with code 0094. v2Method
// names the /v2 facade method the caller should use instead.
func refuseV1TransactionRouteBodyFields(operation, alias string, optionalRoutesSet, routeLinksSet bool, v2Method string) error {
	if alias != "" {
		return errors.NewValidationError(operation,
			"the /v1 transaction route body does not accept alias; use "+v2Method+", which sends it", nil)
	}

	if optionalRoutesSet {
		return errors.NewValidationError(operation,
			"the /v1 transaction route body does not accept optionalOperationRoutes; use "+v2Method+", which sends it", nil)
	}

	if routeLinksSet {
		return errors.NewValidationError(operation,
			"the /v1 transaction route body does not accept OperationRouteLinks, the operationRoutes items as objects; use "+
				v2Method+", which sends them", nil)
	}

	return nil
}

// listTransactionRoutesParams renders the cursor/sort/date fields that have a
// slot in the generated ListTransactionRoutesParams. The name/status/
// operation_route_id filters have no slot and are carried by
// listTransactionRoutesReqEditors instead.
func listTransactionRoutesParams(opts models.TransactionRoutesListOpts) *genledger.ListTransactionRoutesParams {
	params := &genledger.ListTransactionRoutesParams{}

	if opts.Limit > 0 {
		params.Limit = strPtr(strconv.Itoa(opts.Limit))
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

	return params
}

// listTransactionRoutesReqEditors carries the filters the generated
// ListTransactionRoutesParams cannot express. The ledger OAS omits name,
// status, and operation_route_id from the transaction-routes list endpoint, so
// the SDK injects each as a query param (matching the legacy ToQueryParams wire
// keys) rather than dropping it silently. Returns nil when none is set so the
// common path adds zero overhead.
func listTransactionRoutesReqEditors(opts models.TransactionRoutesListOpts) []genledger.RequestEditorFn {
	var editors []genledger.RequestEditorFn

	if opts.Filters.Name != "" {
		editors = append(editors, setQueryParam("name", opts.Filters.Name))
	}

	if opts.Filters.Status != "" {
		editors = append(editors, setQueryParam("status", opts.Filters.Status))
	}

	if opts.Filters.OperationRouteID != "" {
		editors = append(editors, setQueryParam("operation_route_id", opts.Filters.OperationRouteID))
	}

	return editors
}
