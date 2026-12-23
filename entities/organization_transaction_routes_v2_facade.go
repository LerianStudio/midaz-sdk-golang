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

// organizationTransactionRoutesV2Facade serves the /v2 transaction-route
// surface scoped to an organization,
// /v2/organizations/{organizationId}/transaction-routes, with no ledger in the
// path. Requires Midaz v4.1.0 or later. An older server is expected to answer
// the path with 404, as the /v1 surface does for it (code 0484); this was not
// observed against an old server. The SDK passes the server's refusal through
// unchanged.
//
// A route created here belongs to the organization, not to a ledger: the
// server returns it without ledgerId, so its LedgerID is the zero UUID. The
// organization scope also reaches the routes created under each of its
// ledgers: List returns them beside the organization's own, each with the
// ledgerId the server serves, and Get, Update and Delete act on them by ID.
//
// The models carry the route's Alias (Midaz v4.5.0+) and its
// OptionalOperationRoutes (Midaz v4.3.0+) both ways, and the list honors
// Filters.Alias (Midaz v4.5.0+), sent as alias only when filled. Each is sent
// only when filled; a server older than those versions is expected to refuse
// the fields, and the SDK passes that refusal through without resending.
//
// Writes follow the X-Idempotency rule of the by-ledger route facades: no key
// by default, a generated key when idempotency is enabled on the client, and
// the context key (sdkctx.WithIdempotencyKey) whenever one is supplied.
//
// The list is CURSOR-paginated, not page-numbered.
type organizationTransactionRoutesV2Facade struct {
	ledger *genledger.ClientWithResponses
	// enableIdempotency gates auto-generated X-Idempotency keys on writes; an
	// explicit or context-supplied key stamps regardless.
	enableIdempotency bool
}

// newOrganizationTransactionRoutesV2Facade wires the facade over a ledger plane client.
func newOrganizationTransactionRoutesV2Facade(ledger *genledger.ClientWithResponses, enableIdempotency bool) *organizationTransactionRoutesV2Facade {
	return &organizationTransactionRoutesV2Facade{ledger: ledger, enableIdempotency: enableIdempotency}
}

// List retrieves one cursor page of the transaction routes an organization
// reaches: its own and those of every ledger under it.
func (f *organizationTransactionRoutesV2Facade) List(ctx context.Context, orgID string, opts models.TransactionRoutesListOpts) (*models.ListResponse[models.TransactionRoute], error) {
	const operation = "V2.OrganizationTransactionRoutes.List"

	if err := requirePathIDs(operation, "orgID", orgID); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListOrganizationTransactionRoutesV2(ctx, orgID, listOrganizationTransactionRoutesV2Params(opts), listTransactionRoutesReqEditors(opts)...)

	return readList[models.TransactionRoute](operation, resp, err)
}

// Pages yields one cursor page per iteration, advancing by the response
// next_cursor until it is empty.
func (f *organizationTransactionRoutesV2Facade) Pages(ctx context.Context, orgID string, opts models.TransactionRoutesListOpts) iter.Seq2[*models.ListResponse[models.TransactionRoute], error] {
	return cursorSeq(ctx, opts,
		func(o *models.TransactionRoutesListOpts) *string { return &o.Cursor },
		func(current models.TransactionRoutesListOpts) (*models.ListResponse[models.TransactionRoute], error) {
			return f.List(ctx, orgID, current)
		})
}

// All yields every transaction route across pages.
func (f *organizationTransactionRoutesV2Facade) All(ctx context.Context, orgID string, opts models.TransactionRoutesListOpts) iter.Seq2[models.TransactionRoute, error] {
	return flattenPages(f.Pages(ctx, orgID, opts))
}

// Create registers a new transaction route on the organization. The route
// returned has no ledger: its LedgerID is the zero UUID.
func (f *organizationTransactionRoutesV2Facade) Create(ctx context.Context, orgID string, input *models.CreateTransactionRouteInput) (*models.TransactionRoute, error) {
	const operation = "V2.OrganizationTransactionRoutes.Create"

	if err := requirePathIDs(operation, "orgID", orgID); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.TransactionRoute](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateOrganizationTransactionRouteV2WithBody(ctx, orgID, nil, jsonContentType, body,
			idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}

// Get retrieves one transaction route by ID, whether it belongs to the
// organization or to one of its ledgers.
func (f *organizationTransactionRoutesV2Facade) Get(ctx context.Context, orgID, id string) (*models.TransactionRoute, error) {
	const operation = "V2.OrganizationTransactionRoutes.Get"

	if err := requirePathIDs(operation, "orgID", orgID, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetOrganizationTransactionRouteByIDV2(ctx, orgID, id)

	return readOne[models.TransactionRoute](operation, resp, err)
}

// Update patches a transaction route by ID, whether it belongs to the
// organization or to one of its ledgers.
func (f *organizationTransactionRoutesV2Facade) Update(ctx context.Context, orgID, id string, input *models.UpdateTransactionRouteInput) (*models.TransactionRoute, error) {
	const operation = "V2.OrganizationTransactionRoutes.Update"

	if err := requirePathIDs(operation, "orgID", orgID, "id", id); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.TransactionRoute](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.UpdateOrganizationTransactionRouteV2WithBody(ctx, orgID, id, jsonContentType, body,
			idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}

// Delete removes a transaction route by ID, whether it belongs to the
// organization or to one of its ledgers.
func (f *organizationTransactionRoutesV2Facade) Delete(ctx context.Context, orgID, id string) error {
	const operation = "V2.OrganizationTransactionRoutes.Delete"

	if err := requirePathIDs(operation, "orgID", orgID, "id", id); err != nil {
		return err
	}

	//nolint:bodyclose // deleteResource drains and closes the body via readRawResponse.
	resp, err := f.ledger.DeleteOrganizationTransactionRouteV2(ctx, orgID, id, idempotencyEditors(ctx, f.enableIdempotency)...)

	return deleteResource(operation, resp, err)
}

// MoveAlias transfers a name from input.FromTransactionRouteID to id without
// deleting the source (Midaz v4.8.0+). The same key and body replay a recorded
// success. After a timeout, a 5xx or 0605, read both routes before any resend.
func (f *organizationTransactionRoutesV2Facade) MoveAlias(ctx context.Context, orgID, id string, input *models.MoveTransactionRouteAliasInput) (*models.MoveTransactionRouteAliasResult, error) {
	const operation = "V2.OrganizationTransactionRoutes.MoveAlias"

	if err := requirePathIDs(operation, "orgID", orgID, "id", id); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.MoveTransactionRouteAliasResult](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.MoveOrganizationTransactionRouteAliasV2WithBody(ctx, orgID, id, nil, jsonContentType, body,
			idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}
