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

// customFieldDefinitionsFacade is the hand-written facade over the generated
// genledger.ClientWithResponses for the CRM custom field catalog: the
// definitions of an organization per entity (holder, instrument), the preview
// of a rule and the revision history of a definition. The public surface is
// models.* plus *errors.Error; the generated types never leak.
//
// # X-Idempotency and automatic retry
//
// The server reads no X-Idempotency header on any of the three writes. Create
// follows the create rule (the sdkctx.WithIdempotencyKey key, else a new random
// key per call with WithIdempotency(true), else none) but is sent once, with or
// without a key: a resend after a landed create would answer 409/0622 for a
// definition that exists. Update and Validate never send the header and, being
// keyless, are sent once too: a resent update after a landed one would answer
// 409/0625, because the first one raised the version. Validate stores nothing,
// so a caller may repeat it freely.
//
// The auth layer, below the retry layer, may resend any of these writes once
// after a 401 when the client authenticates with a Bearer token provider, with
// the refreshed token.
//
// # Pagination
//
// The two listings are CURSOR-paginated: the iterators follow next_cursor and
// stop when it comes back empty or equal to the one sent. A page whose items
// are null or empty is an empty page, not an error.
//
// # PII
//
// No error, log or message of this facade carries a sample, a pattern, an
// option or a label.
type customFieldDefinitionsFacade struct {
	ledger *genledger.ClientWithResponses
	// enableIdempotency gates the generated X-Idempotency key on Create only; a
	// context key stamps regardless. Update and Validate never send one.
	enableIdempotency bool
}

// newCustomFieldDefinitionsFacade wires the facade over a ledger plane client.
func newCustomFieldDefinitionsFacade(ledger *genledger.ClientWithResponses, enableIdempotency bool) *customFieldDefinitionsFacade {
	return &customFieldDefinitionsFacade{ledger: ledger, enableIdempotency: enableIdempotency}
}

// List retrieves one cursor page of the custom field definitions of an
// organization for one entity. opts.Entity is required and refused locally when
// missing or not holder or instrument.
func (f *customFieldDefinitionsFacade) List(ctx context.Context, orgID string, opts models.CustomFieldDefinitionsListOpts) (*models.ListResponse[models.CustomFieldDefinition], error) {
	const operation = "V2.CustomFieldDefinitions.List"

	if err := requirePathIDs(operation, "orgID", orgID); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListCustomFieldDefinitionsV2(ctx, orgID, customFieldDefinitionsListParams(opts))

	return readList[models.CustomFieldDefinition](operation, resp, err)
}

// Pages yields one cursor page of definitions per iteration, following
// next_cursor and stopping when it comes back empty or equal to the one sent.
func (f *customFieldDefinitionsFacade) Pages(ctx context.Context, orgID string, opts models.CustomFieldDefinitionsListOpts) iter.Seq2[*models.ListResponse[models.CustomFieldDefinition], error] {
	return cursorSeq(ctx, opts,
		func(o *models.CustomFieldDefinitionsListOpts) *string { return &o.Cursor },
		func(current models.CustomFieldDefinitionsListOpts) (*models.ListResponse[models.CustomFieldDefinition], error) {
			return f.List(ctx, orgID, current)
		})
}

// All yields every definition of the entity across cursor pages.
func (f *customFieldDefinitionsFacade) All(ctx context.Context, orgID string, opts models.CustomFieldDefinitionsListOpts) iter.Seq2[models.CustomFieldDefinition, error] {
	return flattenPages(f.Pages(ctx, orgID, opts))
}

// Create registers a custom field definition under an organization and returns
// it. The owner is the caller's, set by the server; the input carries no owner.
// It sends X-Idempotency by the create rule and is sent once: see the type doc.
func (f *customFieldDefinitionsFacade) Create(ctx context.Context, orgID string, input *models.CreateCustomFieldDefinitionInput) (*models.CustomFieldDefinition, error) {
	const operation = "V2.CustomFieldDefinitions.Create"

	if err := requirePathIDs(operation, "orgID", orgID); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.CustomFieldDefinition](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.CreateCustomFieldDefinitionV2WithBody(ctx, orgID, jsonContentType, body, idempotencyEditorsOnce(ctx, f.enableIdempotency)...))
	})
}

// Get reads a custom field definition by ID.
func (f *customFieldDefinitionsFacade) Get(ctx context.Context, orgID, id string) (*models.CustomFieldDefinition, error) {
	const operation = "V2.CustomFieldDefinitions.Get"

	if err := requirePathIDs(operation, "orgID", orgID, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetCustomFieldDefinitionV2(ctx, orgID, id)

	return readOne[models.CustomFieldDefinition](operation, resp, err)
}

// Update patches a custom field definition and returns it at its new version.
// Only the members the input sets change; input.ExpectedVersion is required and
// a stale one answers 409/0625. It is sent once, without X-Idempotency: see the
// type doc.
func (f *customFieldDefinitionsFacade) Update(ctx context.Context, orgID, id string, input *models.UpdateCustomFieldDefinitionInput) (*models.CustomFieldDefinition, error) {
	const operation = "V2.CustomFieldDefinitions.Update"

	if err := requirePathIDs(operation, "orgID", orgID, "id", id); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.CustomFieldDefinition](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.UpdateCustomFieldDefinitionV2WithBody(ctx, orgID, id, jsonContentType, body))
	})
}

// Validate previews a rule against a sample, without creating a definition, a
// value or a history entry. A sample that does not match is the answer
// {Matches: false}, not an error. The sample is never echoed back. It is sent
// once, without X-Idempotency: see the type doc.
func (f *customFieldDefinitionsFacade) Validate(ctx context.Context, orgID string, input *models.ValidateCustomFieldRuleInput) (*models.CustomFieldRuleValidation, error) {
	const operation = "V2.CustomFieldDefinitions.Validate"

	if err := requirePathIDs(operation, "orgID", orgID); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.CustomFieldRuleValidation](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.ledger.ValidateCustomFieldRuleV2WithBody(ctx, orgID, jsonContentType, body))
	})
}

// ListRevisions retrieves one cursor page of the revisions of a definition,
// oldest first.
func (f *customFieldDefinitionsFacade) ListRevisions(ctx context.Context, orgID, id string, opts models.CustomFieldDefinitionRevisionsListOpts) (*models.ListResponse[models.CustomFieldDefinitionRevision], error) {
	const operation = "V2.CustomFieldDefinitions.ListRevisions"

	if err := requirePathIDs(operation, "orgID", orgID, "id", id); err != nil {
		return nil, err
	}

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.ledger.ListCustomFieldDefinitionHistoryV2(ctx, orgID, id, customFieldDefinitionRevisionsParams(opts))

	return readList[models.CustomFieldDefinitionRevision](operation, resp, err)
}

// RevisionPages yields one cursor page of revisions per iteration, following
// next_cursor and stopping when it comes back empty or equal to the one sent.
func (f *customFieldDefinitionsFacade) RevisionPages(ctx context.Context, orgID, id string, opts models.CustomFieldDefinitionRevisionsListOpts) iter.Seq2[*models.ListResponse[models.CustomFieldDefinitionRevision], error] {
	return cursorSeq(ctx, opts,
		func(o *models.CustomFieldDefinitionRevisionsListOpts) *string { return &o.Cursor },
		func(current models.CustomFieldDefinitionRevisionsListOpts) (*models.ListResponse[models.CustomFieldDefinitionRevision], error) {
			return f.ListRevisions(ctx, orgID, id, current)
		})
}

// AllRevisions yields every revision of a definition across cursor pages.
func (f *customFieldDefinitionsFacade) AllRevisions(ctx context.Context, orgID, id string, opts models.CustomFieldDefinitionRevisionsListOpts) iter.Seq2[models.CustomFieldDefinitionRevision, error] {
	return flattenPages(f.RevisionPages(ctx, orgID, id, opts))
}

// customFieldDefinitionsListParams renders the definition listing options into
// the generated params: entity is always sent, limit and cursor only when set.
func customFieldDefinitionsListParams(opts models.CustomFieldDefinitionsListOpts) *genledger.ListCustomFieldDefinitionsV2Params {
	params := &genledger.ListCustomFieldDefinitionsV2Params{
		Entity: genledger.ListCustomFieldDefinitionsV2ParamsEntity(opts.Entity),
	}

	if opts.Limit > 0 {
		params.Limit = strPtr(strconv.Itoa(opts.Limit))
	}

	if opts.Cursor != "" {
		params.Cursor = strPtr(opts.Cursor)
	}

	return params
}

// customFieldDefinitionRevisionsParams renders the revision listing options
// into the generated params; a field is set only when the option is.
func customFieldDefinitionRevisionsParams(opts models.CustomFieldDefinitionRevisionsListOpts) *genledger.ListCustomFieldDefinitionHistoryV2Params {
	params := &genledger.ListCustomFieldDefinitionHistoryV2Params{}

	if opts.Limit > 0 {
		params.Limit = strPtr(strconv.Itoa(opts.Limit))
	}

	if opts.Cursor != "" {
		params.Cursor = strPtr(opts.Cursor)
	}

	return params
}
