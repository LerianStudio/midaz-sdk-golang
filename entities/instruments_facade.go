// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"fmt"
	"io"
	"iter"
	"net/http"
	"strconv"
	"strings"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

// instrumentsFacade is the Epic 3.1 (Task 3.1.3) hand-written facade over the
// generated genledger.ClientWithResponses for CRM instruments.
//
// RE-HOMING: this targets the GENERATED ledger-plane surface. The
// Create/Get/Update/Delete verbs are holder-in-path
// (/organizations/{org}/holders/{holderId}/instruments); the List verb is
// org-scoped (/organizations/{org}/instruments) and narrows to a holder via the
// holder_id query param — NOT a path segment. It deliberately does NOT match the
// superseded legacy entities/instruments wire; that legacy file is a
// model/method-set reference only.
//
// Instruments are PAGE-paginated by the server: the response carries no
// next_cursor and no total. ListPages delegates to pageSeq, which sends page=1,
// 2, ... and stops on the first page that comes back with fewer items than the
// limit. opts.Cursor is still sent as a query param via a request editor (the
// generated ListInstrumentsV2Params has no cursor slot), as before, but the
// server does not use it on this route; the caller's opts are never mutated.
//
// The generated ListInstrumentsV2Params exposes slots for holder_id/limit/page/
// sort_order/include_deleted/document. Since v4.6.0 the contract also declares
// banking_details_*, related_party_* and regulatory_fields_participant_document
// filters, which the facade sends through their slots. Filters.Type is not sent
// at all: the ledger ignores it, and InstrumentsListOpts.Validate refuses a set
// value before any request.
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
// GetCustomFieldValue reads one custom field value of an instrument by key, and
// ListCustomFieldValueChanges, ListCustomFieldValueChangesPages and
// ListCustomFieldValueChangesAll walk the history of that value, oldest first.
// Both are reads, sent with no X-Idempotency. The history is CURSOR-paginated,
// unlike the instrument listing above: the iterators follow next_cursor and stop
// when it comes back empty or equal to the one sent. No error, log or message of
// these methods carries a field value.
type instrumentsFacade struct {
	ledger *genledger.ClientWithResponses
	// enableIdempotency gates auto-generated X-Idempotency keys on writes; an
	// explicit or context-supplied key stamps regardless.
	enableIdempotency bool
}

// newInstrumentsFacade wires the facade over a ledger plane client.
func newInstrumentsFacade(ledger *genledger.ClientWithResponses, enableIdempotency bool) *instrumentsFacade {
	return &instrumentsFacade{ledger: ledger, enableIdempotency: enableIdempotency}
}

// List retrieves one page of instruments for a holder. The generated list
// endpoint is org-scoped, so the holder is carried as the holder_id query param.
// opts.Page selects the page (zero means the first page and is not sent).
// opts.Cursor, when set, is still injected as a query param via
// listInstrumentsReqEditors, as before, but the server does not use it on this
// route. The caller's opts are never mutated.
func (f *instrumentsFacade) List(ctx context.Context, orgID, holderID string, opts models.InstrumentsListOpts) (*models.ListResponse[models.Instrument], error) {
	const operation = "Instruments.List"

	// holderID is the one QUERY parameter this helper guards, and that is
	// deliberate rather than an oversight. It is what scopes the list to a
	// single holder, so an empty one does not 400 — it drops out of the query
	// string and widens the request to every instrument in the organization.
	// The caller asked for one holder's instruments and would page through the
	// whole tenant instead, so it is refused here alongside the path ids.
	if err := requirePathIDs(operation, "orgID", orgID, "holderID", holderID); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListInstrumentsV2(ctx, orgID, listInstrumentsParams(holderID, opts), listInstrumentsReqEditors(opts)...)

	return readList[models.Instrument](operation, resp, err)
}

// ListPages yields one page per iteration, starting at opts.Page (page 1 when
// zero) and advancing the page number while the response reports more results.
// pageSeq works on a value copy, so the caller's opts is never mutated.
func (f *instrumentsFacade) ListPages(ctx context.Context, orgID, holderID string, opts models.InstrumentsListOpts) iter.Seq2[*models.ListResponse[models.Instrument], error] {
	return pageSeq(ctx, opts,
		func(o *models.InstrumentsListOpts) *int { return &o.Page },
		func(current models.InstrumentsListOpts) (*models.ListResponse[models.Instrument], error) {
			return f.List(ctx, orgID, holderID, current)
		})
}

// ListAll yields every instrument for a holder across pages, transparently
// advancing pagination.
func (f *instrumentsFacade) ListAll(ctx context.Context, orgID, holderID string, opts models.InstrumentsListOpts) iter.Seq2[models.Instrument, error] {
	return flattenPages(f.ListPages(ctx, orgID, holderID, opts))
}

// Create registers a new instrument under a holder via the write-facade pattern
// (marshal input -> rewindable *bytes.Reader -> WithBody variant). Auto-
// idempotency is wired via idempotencyEditors (gated on enableIdempotency). The
// server returns 201 on success.
func (f *instrumentsFacade) Create(ctx context.Context, orgID, holderID string, input *models.CreateInstrumentInput) (*models.Instrument, error) {
	const operation = "Instruments.Create"

	if err := requirePathIDs(operation, "orgID", orgID, "holderID", holderID); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.Instrument](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateInstrumentV2WithBody(ctx, orgID, holderID, &genledger.CreateInstrumentV2Params{}, jsonContentType, body, idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}

// Get retrieves one instrument by ID under a holder. When the context is tagged
// with sdkctx.WithIncludeDeleted, soft-deleted instruments are included.
func (f *instrumentsFacade) Get(ctx context.Context, orgID, holderID, id string) (*models.Instrument, error) {
	const operation = "Instruments.Get"

	if err := requirePathIDs(operation, "orgID", orgID, "holderID", holderID, "id", id); err != nil {
		return nil, err
	}

	params := &genledger.GetInstrumentByIDV2Params{}
	if sdkctx.IncludeDeletedFromContext(ctx) {
		params.IncludeDeleted = strPtr("true")
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetInstrumentByIDV2(ctx, orgID, holderID, id, params)

	return readOne[models.Instrument](operation, resp, err)
}

// Update patches an instrument by ID under a holder. Same write-facade pattern as
// Create; the server returns 200 on success.
func (f *instrumentsFacade) Update(ctx context.Context, orgID, holderID, id string, input *models.UpdateInstrumentInput) (*models.Instrument, error) {
	const operation = "Instruments.Update"

	if err := requirePathIDs(operation, "orgID", orgID, "holderID", holderID, "id", id); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.Instrument](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.UpdateInstrumentV2WithBody(ctx, orgID, holderID, id, jsonContentType, body, idempotencyEditors(ctx, f.enableIdempotency)...))
	})
}

// Delete removes an instrument by ID under a holder. Soft delete by default; when
// the context is tagged with sdkctx.WithHardDelete the deletion is permanent. The
// server returns 204 with no body on success.
func (f *instrumentsFacade) Delete(ctx context.Context, orgID, holderID, id string) error {
	const operation = "Instruments.Delete"

	if err := requirePathIDs(operation, "orgID", orgID, "holderID", holderID, "id", id); err != nil {
		return err
	}

	params := &genledger.DeleteInstrumentV2Params{}
	if sdkctx.HardDeleteFromContext(ctx) {
		params.HardDelete = strPtr("true")
	}

	//nolint:bodyclose // deleteResource drains and closes the body via readRawResponse.
	resp, err := f.ledger.DeleteInstrumentV2(ctx, orgID, holderID, id, params, idempotencyEditors(ctx, f.enableIdempotency)...)

	return deleteResource(operation, resp, err)
}

// DeleteRelatedParty removes one related party from an instrument via
// DELETE .../instruments/{instrumentId}/related-parties/{relatedPartyId}. The
// server returns 204 with no body on success.
func (f *instrumentsFacade) DeleteRelatedParty(ctx context.Context, orgID, holderID, instrumentID, relatedPartyID string) error {
	const operation = "Instruments.DeleteRelatedParty"

	if err := requirePathIDs(operation, "orgID", orgID, "holderID", holderID, "instrumentID", instrumentID, "relatedPartyID", relatedPartyID); err != nil {
		return err
	}

	//nolint:bodyclose // deleteResource drains and closes the body via readRawResponse.
	resp, err := f.ledger.DeleteRelatedPartyV2(ctx, orgID, holderID, instrumentID, relatedPartyID, idempotencyEditors(ctx, f.enableIdempotency)...)

	return deleteResource(operation, resp, err)
}

// ListAccountsByHolder retrieves one page of accounts owned by a holder via
// GET .../holders/{holderId}/accounts. The server paginates this route by page
// number: opts.Page selects the page (zero means the first page and is not
// sent) and travels in the generated page slot.
//
// The ledger is a parameter even though it is not a path segment: it travels as
// the ledger_id query parameter, which narrows the org-wide listing to one
// ledger. It stays required — the SDK does not expose the unnarrowed listing.
func (f *instrumentsFacade) ListAccountsByHolder(ctx context.Context, orgID, ledgerID, holderID string, opts models.AccountsListOpts) (*models.ListResponse[models.Account], error) {
	const operation = "Instruments.ListAccountsByHolder"

	// ledgerID is guarded alongside the two path ids although it travels as a
	// query parameter, for the same reason List guards holderID: the parameter is
	// optional to the server, so an empty one does not 400 — it drops out of the
	// query string and widens the request to every account the holder owns across
	// every ledger in the organization. The caller asked for one ledger's
	// accounts and would page through all of them instead.
	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "holderID", holderID); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	if err := refuseUndeclaredHolderAccountFilters(operation, opts); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListAccountsByHolderV2(ctx, orgID, holderID, listAccountsByHolderParams(ledgerID, opts))

	return readList[models.Account](operation, resp, err)
}

// ListAccountsByHolderPages yields one page of holder accounts per iteration,
// starting at opts.Page (page 1 when zero) and advancing the page number while
// the response reports more results. pageSeq works on a value copy, so the
// caller's opts is never mutated.
func (f *instrumentsFacade) ListAccountsByHolderPages(ctx context.Context, orgID, ledgerID, holderID string, opts models.AccountsListOpts) iter.Seq2[*models.ListResponse[models.Account], error] {
	return pageSeq(ctx, opts,
		func(o *models.AccountsListOpts) *int { return &o.Page },
		func(current models.AccountsListOpts) (*models.ListResponse[models.Account], error) {
			return f.ListAccountsByHolder(ctx, orgID, ledgerID, holderID, current)
		})
}

// ListAccountsByHolderAll yields every account owned by a holder across pages,
// transparently advancing pagination.
func (f *instrumentsFacade) ListAccountsByHolderAll(ctx context.Context, orgID, ledgerID, holderID string, opts models.AccountsListOpts) iter.Seq2[models.Account, error] {
	return flattenPages(f.ListAccountsByHolderPages(ctx, orgID, ledgerID, holderID, opts))
}

// listInstrumentsParams renders the fields that have a slot in the generated
// ListInstrumentsV2Params. holder_id is always set (the list is org-scoped and
// scopes to a holder via this query param); page is sent only when Page > 0.
// The banking-details, regulatory and
// related-party filters each have a slot and are sent as written, only when
// set. The cursor has no slot and is carried by listInstrumentsReqEditors
// instead.
func listInstrumentsParams(holderID string, opts models.InstrumentsListOpts) *genledger.ListInstrumentsV2Params {
	params := &genledger.ListInstrumentsV2Params{HolderId: strPtr(holderID)}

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

	if opts.Filters.IncludeDeleted {
		params.IncludeDeleted = strPtr("true")
	}

	if opts.Filters.BankingDetailsAccount != "" {
		params.BankingDetailsAccount = strPtr(opts.Filters.BankingDetailsAccount)
	}

	if opts.Filters.BankingDetailsBranch != "" {
		params.BankingDetailsBranch = strPtr(opts.Filters.BankingDetailsBranch)
	}

	if opts.Filters.BankingDetailsIBAN != "" {
		params.BankingDetailsIban = strPtr(opts.Filters.BankingDetailsIBAN)
	}

	if opts.Filters.RegulatoryFieldsParticipantDocument != "" {
		params.RegulatoryFieldsParticipantDocument = strPtr(opts.Filters.RegulatoryFieldsParticipantDocument)
	}

	if opts.Filters.RelatedPartyDocument != "" {
		params.RelatedPartyDocument = strPtr(opts.Filters.RelatedPartyDocument)
	}

	if opts.Filters.RelatedPartyRole != "" {
		params.RelatedPartyRole = strPtr(opts.Filters.RelatedPartyRole)
	}

	return params
}

// listInstrumentsReqEditors carries opts.Cursor (sent as before, though the
// server paginates this route by page and does not use it), which the generated
// ListInstrumentsV2Params has no slot for: the ledger OAS omits cursor from the
// instruments list endpoint, so the SDK injects it as a query param rather than
// dropping it silently. Dates are intentionally NOT emitted: the endpoint
// declares no start_date/end_date and there is no evidence the server honors
// them, so InstrumentsListOpts.Validate (ValidateCursorListOptsNoDates) rejects
// a set date rather than sending a silently-ignored filter. Filters.Type is not
// emitted either: the ledger does not apply it, and InstrumentsListOpts.Validate
// refuses a set value before any request. Returns nil when no cursor is set so
// the common path adds zero overhead.
func listInstrumentsReqEditors(opts models.InstrumentsListOpts) []genledger.RequestEditorFn {
	var editors []genledger.RequestEditorFn

	if opts.Cursor != "" {
		editors = append(editors, setQueryParam("cursor", opts.Cursor))
	}

	return editors
}

// refuseUndeclaredHolderAccountFilters rejects the AccountsListOpts fields the
// holder-accounts endpoint cannot express, rather than accepting and dropping
// them.
//
// This endpoint reuses AccountsListOpts because it answers with
// models.Account, but it honours little of it: only limit, page and sort_order
// reach the wire, each through its generated parameter slot (the route
// paginates by page number). The date range has no declared parameter, and none
// of the twelve AccountsFilters fields does either.
//
// Refusing is the position the instruments list already takes for its own dates
// (ValidateCursorListOptsNoDates): a filter with no wire slot is worse than an
// absent one, because the caller reads an unnarrowed result set as a narrowed
// one. The refusal is FACADE-LOCAL rather than in AccountsListOpts.Validate,
// because the regular accounts list does honour every one of these fields.
func refuseUndeclaredHolderAccountFilters(operation string, opts models.AccountsListOpts) error {
	undeclared := []struct {
		field string
		set   bool
	}{
		{"StartDate", opts.StartDate != ""},
		{"EndDate", opts.EndDate != ""},
		{"Filters.Type", opts.Filters.Type != ""},
		{"Filters.Status", opts.Filters.Status != ""},
		{"Filters.AssetCode", opts.Filters.AssetCode != ""},
		{"Filters.HolderID", opts.Filters.HolderID != ""},
		{"Filters.PortfolioID", opts.Filters.PortfolioID != ""},
		{"Filters.SegmentID", opts.Filters.SegmentID != ""},
		{"Filters.Alias", opts.Filters.Alias != ""},
		{"Filters.ParentAccountID", opts.Filters.ParentAccountID != ""},
		{"Filters.Name", opts.Filters.Name != ""},
		{"Filters.EntityID", opts.Filters.EntityID != ""},
		{"Filters.IncludeDeleted", opts.Filters.IncludeDeleted},
		{"Filters.Blocked", opts.Filters.Blocked},
	}

	var named []string

	for _, f := range undeclared {
		if f.set {
			named = append(named, f.field)
		}
	}

	if len(named) == 0 {
		return nil
	}

	return errors.NewValidationError(operation, fmt.Sprintf(
		"the holder-accounts listing does not narrow by %s; it honours only Limit, Page and "+
			"SortDirection, so sending these would return every account the holder owns as if it "+
			"had been narrowed. Narrow client-side, or use V2.Accounts.List with Filters.HolderID",
		strings.Join(named, ", ")), nil)
}

// listAccountsByHolderParams renders the fields that have a slot in the generated
// ListAccountsByHolderV2Params (ledger_id/limit/page/sort_order); page is sent
// only when Page > 0.
//
// ledger_id narrows the org-wide listing to one ledger. The SDK always sends it:
// the facade requires a ledger from the caller, so the unnarrowed org-wide listing
// is deliberately not reachable through this surface.
func listAccountsByHolderParams(ledgerID string, opts models.AccountsListOpts) *genledger.ListAccountsByHolderV2Params {
	params := &genledger.ListAccountsByHolderV2Params{LedgerId: strPtr(ledgerID)}

	if opts.Limit > 0 {
		params.Limit = strPtr(strconv.Itoa(opts.Limit))
	}

	if opts.Page > 0 {
		params.Page = strPtr(strconv.Itoa(opts.Page))
	}

	if opts.SortDirection != "" {
		params.SortOrder = strPtr(string(opts.SortDirection))
	}

	return params
}

// GetCustomFieldValue reads the value of one custom field of an instrument by
// key, under its holder. An instrument with no value for a declared key answers
// State "absent", which is a successful read and not an error; a key that is not
// declared answers 404/0007 (403/0043 to a caller without catalog read) and a
// caller with no read access to the field 403/0043, the same with and without a
// value. A number comes back as a json.Number holding the server's exact text.
func (f *instrumentsFacade) GetCustomFieldValue(ctx context.Context, orgID, holderID, instrumentID, key string) (*models.CustomFieldValue, error) {
	const operation = "Instruments.GetCustomFieldValue"

	if err := requirePathIDs(operation, "orgID", orgID, "holderID", holderID, "instrumentID", instrumentID, "key", key); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetInstrumentCustomFieldValueV2(ctx, orgID, holderID, instrumentID, key)

	return readOne[models.CustomFieldValue](operation, resp, err)
}

// ListCustomFieldValueChanges retrieves one cursor page of the changes of an
// instrument's custom field value, oldest first. The server sends no total; a
// page whose items are null or empty is an empty page, not an error.
func (f *instrumentsFacade) ListCustomFieldValueChanges(ctx context.Context, orgID, holderID, instrumentID, key string, opts models.CustomFieldValueChangesListOpts) (*models.ListResponse[models.CustomFieldValueChange], error) {
	const operation = "Instruments.ListCustomFieldValueChanges"

	if err := requirePathIDs(operation, "orgID", orgID, "holderID", holderID, "instrumentID", instrumentID, "key", key); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListInstrumentCustomFieldValueHistoryV2(ctx, orgID, holderID, instrumentID, key, instrumentCustomFieldValueHistoryParams(opts))

	return readList[models.CustomFieldValueChange](operation, resp, err)
}

// ListCustomFieldValueChangesPages yields one cursor page of value changes per
// iteration, following next_cursor and stopping when it comes back empty or
// equal to the one sent. The caller's opts is never mutated.
func (f *instrumentsFacade) ListCustomFieldValueChangesPages(ctx context.Context, orgID, holderID, instrumentID, key string, opts models.CustomFieldValueChangesListOpts) iter.Seq2[*models.ListResponse[models.CustomFieldValueChange], error] {
	return cursorSeq(ctx, opts,
		func(o *models.CustomFieldValueChangesListOpts) *string { return &o.Cursor },
		func(current models.CustomFieldValueChangesListOpts) (*models.ListResponse[models.CustomFieldValueChange], error) {
			return f.ListCustomFieldValueChanges(ctx, orgID, holderID, instrumentID, key, current)
		})
}

// ListCustomFieldValueChangesAll yields every change of an instrument's custom
// field value across cursor pages, oldest first.
func (f *instrumentsFacade) ListCustomFieldValueChangesAll(ctx context.Context, orgID, holderID, instrumentID, key string, opts models.CustomFieldValueChangesListOpts) iter.Seq2[models.CustomFieldValueChange, error] {
	return flattenPages(f.ListCustomFieldValueChangesPages(ctx, orgID, holderID, instrumentID, key, opts))
}

// instrumentCustomFieldValueHistoryParams renders the value history options
// into the generated params; a field is set only when the option is.
func instrumentCustomFieldValueHistoryParams(opts models.CustomFieldValueChangesListOpts) *genledger.ListInstrumentCustomFieldValueHistoryV2Params {
	params := &genledger.ListInstrumentCustomFieldValueHistoryV2Params{}

	if opts.Limit > 0 {
		params.Limit = strPtr(strconv.Itoa(opts.Limit))
	}

	if opts.Cursor != "" {
		params.Cursor = strPtr(opts.Cursor)
	}

	return params
}
