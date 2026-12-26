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
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

// holdersFacade is the Epic 3.1 (Task 3.1.2) hand-written facade over the
// generated genledger.ClientWithResponses for CRM holders.
//
// RE-HOMING: this targets the GENERATED ledger-plane surface —
// /organizations/{org}/holders (org-in-path). It deliberately does NOT match
// the superseded legacy entities/holders.go wire ({crm}/holders, org-in-header);
// that legacy file is a model/method-set reference only.
//
// Holders are PAGE-paginated by the server: the response carries no
// next_cursor and no total. Pages delegates to pageSeq, which sends page=1, 2,
// ... and stops on the first page that comes back with fewer items than the
// limit. opts.Cursor is still sent as a query param via a request editor (the
// generated ListHoldersV2Params has no cursor slot), as before, but the server
// does not use it on this route; the caller's opts are never mutated.
//
// The generated ListHoldersV2Params exposes slots for limit/page/sort_order/
// include_deleted/external_id/document. Filters.Name and Filters.Status are not
// sent at all: the ledger ignores them, and HoldersListOpts.Validate refuses a
// set value before any request.
//
// Auto-idempotency IS wired: each write threads idempotencyEditors(ctx,
// f.enableIdempotency), which stamps X-Idempotency (and X-TTL when set) on the
// outbound request, gated on enableIdempotency. An explicit or context-supplied
// key (sdkctx.WithIdempotencyKey) stamps regardless of the gate. Writes stay
// replay-safe via the rewindable *bytes.Reader body in writeJSON. The public
// surface stays models.* + *errors.Error; the generated types never leak.
//
// # Custom fields
//
// GetCustomFieldValue reads one custom field value of a holder by key, and
// ListCustomFieldValueChanges, CustomFieldValueChangePages and
// AllCustomFieldValueChanges walk the history of that value, oldest first. Both
// are reads, sent with no X-Idempotency. The history is CURSOR-paginated, unlike
// the holder listing above: the iterators follow next_cursor and stop when it
// comes back empty or equal to the one sent. No error, log or message of these
// methods carries a field value.
type holdersFacade struct {
	ledger *genledger.ClientWithResponses
	// enableIdempotency gates auto-generated X-Idempotency keys on writes; an
	// explicit or context-supplied key stamps regardless.
	enableIdempotency bool
}

// newHoldersFacade wires the facade over a ledger plane client.
func newHoldersFacade(ledger *genledger.ClientWithResponses, enableIdempotency bool) *holdersFacade {
	return &holdersFacade{ledger: ledger, enableIdempotency: enableIdempotency}
}

// List retrieves one page of holders under an organization. opts.Page selects
// the page (zero means the first page and is not sent). opts.Cursor, when set,
// is still injected as a query param via listHoldersReqEditors, as before, but
// the server does not use it on this route. The caller's opts are never
// mutated.
func (f *holdersFacade) List(ctx context.Context, orgID string, opts models.HoldersListOpts) (*models.ListResponse[models.Holder], error) {
	const operation = "Holders.List"

	if err := requirePathIDs(operation, "orgID", orgID); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListHoldersV2(ctx, orgID, listHoldersParams(opts), listHoldersReqEditors(opts)...)

	return readList[models.Holder](operation, resp, err)
}

// Pages yields one page per iteration, starting at opts.Page (page 1 when
// zero) and advancing the page number while the response reports more results.
// pageSeq works on a value copy, so the caller's opts is never mutated.
func (f *holdersFacade) Pages(ctx context.Context, orgID string, opts models.HoldersListOpts) iter.Seq2[*models.ListResponse[models.Holder], error] {
	return pageSeq(ctx, opts,
		func(o *models.HoldersListOpts) *int { return &o.Page },
		func(current models.HoldersListOpts) (*models.ListResponse[models.Holder], error) {
			return f.List(ctx, orgID, current)
		})
}

// All yields every holder across pages, transparently advancing pagination.
func (f *holdersFacade) All(ctx context.Context, orgID string, opts models.HoldersListOpts) iter.Seq2[models.Holder, error] {
	return flattenPages(f.Pages(ctx, orgID, opts))
}

// Create registers a new holder under an organization via the write-facade
// pattern (marshal input -> rewindable *bytes.Reader -> WithBody variant).
// Auto-idempotency is wired via idempotencyEditors (gated on enableIdempotency).
// The server returns 201 on success.
func (f *holdersFacade) Create(ctx context.Context, orgID string, input *models.CreateHolderInput) (*models.Holder, error) {
	const operation = "Holders.Create"

	if err := requirePathIDs(operation, "orgID", orgID); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.Holder](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateHolderV2WithBody(ctx, orgID, &genledger.CreateHolderV2Params{}, jsonContentType, body, idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}

// Get retrieves one holder by ID under an organization. When the context is
// tagged with sdkctx.WithIncludeDeleted, soft-deleted holders are included
// (mirrors legacy holders.go).
func (f *holdersFacade) Get(ctx context.Context, orgID, id string) (*models.Holder, error) {
	const operation = "Holders.Get"

	if err := requirePathIDs(operation, "orgID", orgID, "id", id); err != nil {
		return nil, err
	}

	params := &genledger.GetHolderByIDV2Params{}
	if sdkctx.IncludeDeletedFromContext(ctx) {
		params.IncludeDeleted = strPtr("true")
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetHolderByIDV2(ctx, orgID, id, params)

	return readOne[models.Holder](operation, resp, err)
}

// Update patches a holder by ID under an organization. Same write-facade pattern
// as Create; the server returns 200 on success.
func (f *holdersFacade) Update(ctx context.Context, orgID, id string, input *models.UpdateHolderInput) (*models.Holder, error) {
	const operation = "Holders.Update"

	if err := requirePathIDs(operation, "orgID", orgID, "id", id); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.Holder](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.UpdateHolderV2WithBody(ctx, orgID, id, jsonContentType, body, idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}

// Delete removes a holder by ID under an organization. Soft delete by default;
// when the context is tagged with sdkctx.WithHardDelete the deletion is
// permanent. The server returns 204 with no body on success.
func (f *holdersFacade) Delete(ctx context.Context, orgID, id string) error {
	const operation = "Holders.Delete"

	if err := requirePathIDs(operation, "orgID", orgID, "id", id); err != nil {
		return err
	}

	params := &genledger.DeleteHolderV2Params{}
	if sdkctx.HardDeleteFromContext(ctx) {
		params.HardDelete = strPtr("true")
	}

	//nolint:bodyclose // deleteResource drains and closes the body via readRawResponse.
	resp, err := f.ledger.DeleteHolderV2(ctx, orgID, id, params, idempotencyEditors(ctx, f.enableIdempotency)...)

	return deleteResource(operation, resp, err)
}

// listHoldersParams renders the fields that have a slot in the generated
// ListHoldersV2Params, page included (sent only when Page > 0). The cursor has
// no slot and is carried by listHoldersReqEditors instead.
func listHoldersParams(opts models.HoldersListOpts) *genledger.ListHoldersV2Params {
	params := &genledger.ListHoldersV2Params{}

	if opts.Limit > 0 {
		params.Limit = strPtr(strconv.Itoa(opts.Limit))
	}

	if opts.Page > 0 {
		params.Page = strPtr(strconv.Itoa(opts.Page))
	}

	if opts.SortDirection != "" {
		params.SortOrder = strPtr(string(opts.SortDirection))
	}

	if opts.Filters.Document != "" {
		params.Document = strPtr(opts.Filters.Document)
	}

	if opts.Filters.ExternalID != "" {
		params.ExternalId = strPtr(opts.Filters.ExternalID)
	}

	if opts.Filters.IncludeDeleted {
		params.IncludeDeleted = strPtr("true")
	}

	return params
}

// listHoldersReqEditors carries opts.Cursor (sent as before, though the server
// paginates this route by page and does not use it), which the generated
// ListHoldersV2Params has no slot for: the ledger OAS omits cursor from the
// holders list endpoint, so the SDK injects it as a query param rather than
// dropping it silently. Dates are intentionally NOT emitted: the endpoint
// declares no start_date/end_date and there is no evidence the server honors
// them, so HoldersListOpts.Validate (ValidateCursorListOptsNoDates) rejects a set
// date rather than sending a silently-ignored filter. Filters.Name and
// Filters.Status are not emitted either: the ledger does not apply them, and
// HoldersListOpts.Validate refuses a set value before any request. Returns nil
// when no cursor is set so the common path adds zero overhead.
func listHoldersReqEditors(opts models.HoldersListOpts) []genledger.RequestEditorFn {
	var editors []genledger.RequestEditorFn

	if opts.Cursor != "" {
		editors = append(editors, setQueryParam("cursor", opts.Cursor))
	}

	return editors
}

// GetCustomFieldValue reads the value of one custom field of a holder by key.
// A holder with no value for a declared key answers State "absent", which is a
// successful read and not an error; a key that is not declared answers 404/0007
// (403/0043 to a caller without catalog read) and a caller with no read access
// to the field 403/0043, the same with and without a value. A number comes back
// as a json.Number holding the server's exact text.
func (f *holdersFacade) GetCustomFieldValue(ctx context.Context, orgID, holderID, key string) (*models.CustomFieldValue, error) {
	const operation = "Holders.GetCustomFieldValue"

	if err := requirePathIDs(operation, "orgID", orgID, "holderID", holderID, "key", key); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetHolderCustomFieldValueV2(ctx, orgID, holderID, key)

	return readOne[models.CustomFieldValue](operation, resp, err)
}

// ListCustomFieldValueChanges retrieves one cursor page of the changes of a
// holder's custom field value, oldest first. The server sends no total; a page
// whose items are null or empty is an empty page, not an error.
func (f *holdersFacade) ListCustomFieldValueChanges(ctx context.Context, orgID, holderID, key string, opts models.CustomFieldValueChangesListOpts) (*models.ListResponse[models.CustomFieldValueChange], error) {
	const operation = "Holders.ListCustomFieldValueChanges"

	if err := requirePathIDs(operation, "orgID", orgID, "holderID", holderID, "key", key); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListHolderCustomFieldValueHistoryV2(ctx, orgID, holderID, key, holderCustomFieldValueHistoryParams(opts))

	return readList[models.CustomFieldValueChange](operation, resp, err)
}

// CustomFieldValueChangePages yields one cursor page of value changes per
// iteration, following next_cursor and stopping when it comes back empty or
// equal to the one sent. The caller's opts is never mutated.
func (f *holdersFacade) CustomFieldValueChangePages(ctx context.Context, orgID, holderID, key string, opts models.CustomFieldValueChangesListOpts) iter.Seq2[*models.ListResponse[models.CustomFieldValueChange], error] {
	return cursorSeq(ctx, opts,
		func(o *models.CustomFieldValueChangesListOpts) *string { return &o.Cursor },
		func(current models.CustomFieldValueChangesListOpts) (*models.ListResponse[models.CustomFieldValueChange], error) {
			return f.ListCustomFieldValueChanges(ctx, orgID, holderID, key, current)
		})
}

// AllCustomFieldValueChanges yields every change of a holder's custom field
// value across cursor pages, oldest first.
func (f *holdersFacade) AllCustomFieldValueChanges(ctx context.Context, orgID, holderID, key string, opts models.CustomFieldValueChangesListOpts) iter.Seq2[models.CustomFieldValueChange, error] {
	return flattenPages(f.CustomFieldValueChangePages(ctx, orgID, holderID, key, opts))
}

// holderCustomFieldValueHistoryParams renders the value history options into
// the generated params; a field is set only when the option is.
func holderCustomFieldValueHistoryParams(opts models.CustomFieldValueChangesListOpts) *genledger.ListHolderCustomFieldValueHistoryV2Params {
	params := &genledger.ListHolderCustomFieldValueHistoryV2Params{}

	if opts.Limit > 0 {
		params.Limit = strPtr(strconv.Itoa(opts.Limit))
	}

	if opts.Cursor != "" {
		params.Cursor = strPtr(opts.Cursor)
	}

	return params
}
