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

// organizationOperationRoutesV2Facade serves the /v2 operation-route surface
// scoped to an organization, /v2/organizations/{organizationId}/operation-routes,
// with no ledger in the path. Requires Midaz v4.1.0 or later. An older server is
// expected to answer the path with 404, as the /v1 surface does for it (code
// 0484); this was not observed against an old server. The SDK passes the
// server's refusal through unchanged.
//
// A route created here belongs to the organization, not to a ledger: the
// server returns it without ledgerId, so its LedgerID is the zero UUID. The
// organization scope also reaches the routes created under each of its
// ledgers: List returns them beside the organization's own, each with the
// ledgerId the server serves, and Get, Update and Delete act on them by ID.
//
// Writes follow the X-Idempotency rule of the by-ledger route facades: no key
// by default, a generated key when idempotency is enabled on the client, and
// the context key (sdkctx.WithIdempotencyKey) whenever one is supplied.
//
// The list is CURSOR-paginated, not page-numbered.
type organizationOperationRoutesV2Facade struct {
	ledger *genledger.ClientWithResponses
	// enableIdempotency gates auto-generated X-Idempotency keys on writes; an
	// explicit or context-supplied key stamps regardless.
	enableIdempotency bool
}

// newOrganizationOperationRoutesV2Facade wires the facade over a ledger plane client.
func newOrganizationOperationRoutesV2Facade(ledger *genledger.ClientWithResponses, enableIdempotency bool) *organizationOperationRoutesV2Facade {
	return &organizationOperationRoutesV2Facade{ledger: ledger, enableIdempotency: enableIdempotency}
}

// List retrieves one cursor page of the operation routes an organization
// reaches: its own and those of every ledger under it.
func (f *organizationOperationRoutesV2Facade) List(ctx context.Context, orgID string, opts models.OperationRoutesListOpts) (*models.ListResponse[models.OperationRoute], error) {
	const operation = "V2.OrganizationOperationRoutes.List"

	if err := requirePathIDs(operation, "orgID", orgID); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListOrganizationOperationRoutesV2(ctx, orgID, listOrganizationOperationRoutesV2Params(opts), listOperationRoutesReqEditors(opts)...)

	return readList[models.OperationRoute](operation, resp, err)
}

// Pages yields one cursor page per iteration, advancing by the response
// next_cursor until it is empty.
func (f *organizationOperationRoutesV2Facade) Pages(ctx context.Context, orgID string, opts models.OperationRoutesListOpts) iter.Seq2[*models.ListResponse[models.OperationRoute], error] {
	return cursorSeq(ctx, opts,
		func(o *models.OperationRoutesListOpts) *string { return &o.Cursor },
		func(current models.OperationRoutesListOpts) (*models.ListResponse[models.OperationRoute], error) {
			return f.List(ctx, orgID, current)
		})
}

// All yields every operation route across pages.
func (f *organizationOperationRoutesV2Facade) All(ctx context.Context, orgID string, opts models.OperationRoutesListOpts) iter.Seq2[models.OperationRoute, error] {
	return flattenPages(f.Pages(ctx, orgID, opts))
}

// Create registers a new operation route on the organization. The route
// returned has no ledger: its LedgerID is the zero UUID.
func (f *organizationOperationRoutesV2Facade) Create(ctx context.Context, orgID string, input *models.CreateOperationRouteInput) (*models.OperationRoute, error) {
	const operation = "V2.OrganizationOperationRoutes.Create"

	if err := requirePathIDs(operation, "orgID", orgID); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.OperationRoute](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateOrganizationOperationRouteV2WithBody(ctx, orgID, nil, jsonContentType, body,
			idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}

// Get retrieves one operation route by ID, whether it belongs to the
// organization or to one of its ledgers.
func (f *organizationOperationRoutesV2Facade) Get(ctx context.Context, orgID, id string) (*models.OperationRoute, error) {
	const operation = "V2.OrganizationOperationRoutes.Get"

	if err := requirePathIDs(operation, "orgID", orgID, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetOrganizationOperationRouteByIDV2(ctx, orgID, id)

	return readOne[models.OperationRoute](operation, resp, err)
}

// Update patches an operation route by ID, whether it belongs to the
// organization or to one of its ledgers.
func (f *organizationOperationRoutesV2Facade) Update(ctx context.Context, orgID, id string, input *models.UpdateOperationRouteInput) (*models.OperationRoute, error) {
	const operation = "V2.OrganizationOperationRoutes.Update"

	if err := requirePathIDs(operation, "orgID", orgID, "id", id); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.OperationRoute](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.UpdateOrganizationOperationRouteV2WithBody(ctx, orgID, id, jsonContentType, body,
			idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}

// Delete removes an operation route by ID, whether it belongs to the
// organization or to one of its ledgers.
func (f *organizationOperationRoutesV2Facade) Delete(ctx context.Context, orgID, id string) error {
	const operation = "V2.OrganizationOperationRoutes.Delete"

	if err := requirePathIDs(operation, "orgID", orgID, "id", id); err != nil {
		return err
	}

	//nolint:bodyclose // deleteResource drains and closes the body via readRawResponse.
	resp, err := f.ledger.DeleteOrganizationOperationRouteV2(ctx, orgID, id, idempotencyEditors(ctx, f.enableIdempotency)...)

	return deleteResource(operation, resp, err)
}
