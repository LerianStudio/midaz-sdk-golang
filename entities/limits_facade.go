// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"iter"
	"net/http"
	"strconv"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/gentracer"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// limitsFacade is the tracer-plane limits facade (the twin of rulesFacade). It
// exposes only models.* + *errors.Error; the generated types never leak. Money
// (models.Limit.MaxAmount, UsageSnapshot.CurrentUsage/LimitAmount) is
// shopspring/decimal end to end — never float.
type limitsFacade struct {
	tracer *gentracer.ClientWithResponses
	// enableIdempotency gates auto-generated X-Idempotency keys on writes; an
	// explicit or context-supplied key stamps regardless.
	enableIdempotency bool
}

// newLimitsFacade wires the facade over a tracer plane client.
func newLimitsFacade(tracer *gentracer.ClientWithResponses, enableIdempotency bool) *limitsFacade {
	return &limitsFacade{tracer: tracer, enableIdempotency: enableIdempotency}
}

// Create registers a new limit. The server returns 201, and the generated
// CreateLimitResp parser is status-EXACT (it fills JSON201 on exactly 201 and
// nothing else), so the write routes through the raw ...WithBody call +
// readRawResponse + the 2xx success gate in writeJSON instead: the facade decodes
// any 2xx into models.Limit and therefore does not break if the server ever
// answers a different success status. The opaque openapi_types.File body forces
// the WithBody variant regardless.
func (f *limitsFacade) Create(ctx context.Context, input *models.CreateLimitInput) (*models.Limit, error) {
	const operation = "Limits.Create"

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	lim, err := writeJSON[models.Limit](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.tracer.CreateLimitWithBody(ctx, nil, jsonContentType, body, idempotencyEditorsTracer(ctx, f.enableIdempotency)...))
	})
	// A Tracer without count limits drops countPer and stores a value limit; it
	// is returned with the error so the caller can find and delete the DRAFT.
	if err == nil && input.CountPer != nil && (lim.CountPer == nil || *lim.CountPer != *input.CountPer) {
		return lim, fmt.Errorf("%s: %w", operation, errors.ErrCountLimitsUnsupported)
	}

	return lim, err
}

// Get retrieves one limit by ID.
func (f *limitsFacade) Get(ctx context.Context, id string) (*models.Limit, error) {
	const operation = "Limits.Get"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetLimit(ctx, id)

	return readOne[models.Limit](operation, resp, err)
}

// Update patches a limit by ID (PATCH, 200). LimitType and Asset are immutable
// and structurally absent from UpdateLimitInput, so the body never carries them.
// With input.Draft the content change is written as the draft version (Midaz
// 4.7.0 and later).
func (f *limitsFacade) Update(ctx context.Context, id string, input *models.UpdateLimitInput) (*models.Limit, error) {
	const operation = "Limits.Update"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.Limit](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.tracer.UpdateLimitWithBody(ctx, id, &gentracer.UpdateLimitParams{Draft: draftQuery(input.Draft), DraftVersion: editBaseQuery(input.DraftVersion)}, jsonContentType, body, idempotencyEditorsTracerEdit(ctx, f.enableIdempotency, input.DraftVersion)...))
	})
}

// Publish makes the pending draft version current (Midaz 4.7.0 and later) and
// reports the new revision of every published policy that pins the limit.
// It sends X-Idempotency as Create does (the context key, or a random one with
// WithIdempotency(true)); with a key the retry layer may resend it and the Tracer
// answers the resend with the first outcome instead of adding a revision. A key
// reused with another request answers 409 with code 0084.
func (f *limitsFacade) Publish(ctx context.Context, id string, opts *models.PublishVersionOpts) (*models.PublishedVersion, error) {
	const operation = "Limits.Publish"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	draftVersion, err := publishDraftVersion(operation, opts)
	if err != nil {
		return nil, err
	}

	params := &gentracer.PublishLimitVersionParams{DraftVersion: draftVersion}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.PublishLimitVersion(ctx, id, params, idempotencyEditorsTracer(ctx, f.enableIdempotency)...)

	return readOne[models.PublishedVersion](operation, resp, err)
}

// ListVersions returns every version of a limit, oldest first (Midaz 4.7.0 and later).
func (f *limitsFacade) ListVersions(ctx context.Context, id string) ([]models.LimitVersion, error) {
	const operation = "Limits.ListVersions"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.ListLimitVersions(ctx, id)

	list, err := readOne[versionList[models.LimitVersion]](operation, resp, err)
	if err != nil {
		return nil, err
	}

	return list.Items, nil
}

// Delete removes a limit by ID. The server returns 204 with no body, so there is
// nothing to decode — only a non-2xx maps into the unified error.
func (f *limitsFacade) Delete(ctx context.Context, id string) error {
	const operation = "Limits.Delete"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return err
	}

	//nolint:bodyclose // readRawResponse closes resp.Body via defer before returning.
	resp, body, err := readRawResponse(f.tracer.DeleteLimit(ctx, id, nil, idempotencyEditorsTracer(ctx, f.enableIdempotency)...))
	if err != nil {
		return transportErr(operation, err)
	}

	if !isSuccess(resp.StatusCode) {
		return decodeFacadeProblem(resp.StatusCode, body, resp)
	}

	return nil
}

// Activate transitions a limit to ACTIVE (body-less POST, 200 + limit).
func (f *limitsFacade) Activate(ctx context.Context, id string) (*models.Limit, error) {
	const operation = "Limits.Activate"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	// nil params: the key touch is a person's and is never sent here.
	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.ActivateLimit(ctx, id, nil, idempotencyEditorsTracer(ctx, false)...)

	return readOne[models.Limit](operation, resp, err)
}

// Deactivate transitions a limit to INACTIVE (body-less POST, 200 + limit).
func (f *limitsFacade) Deactivate(ctx context.Context, id string) (*models.Limit, error) {
	const operation = "Limits.Deactivate"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	// nil params: the key touch is a person's and is never sent here.
	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.DeactivateLimit(ctx, id, nil, idempotencyEditorsTracer(ctx, false)...)

	return readOne[models.Limit](operation, resp, err)
}

// Draft transitions a limit back to DRAFT (body-less POST, 200 + limit).
func (f *limitsFacade) Draft(ctx context.Context, id string) (*models.Limit, error) {
	return limitTransition(ctx, "Limits.Draft", f.tracer.DraftLimit, id)
}

// GetUsage retrieves the point-in-time usage snapshot for a limit (200). Money
// fields decode into decimal.Decimal; UtilizationPercent is a display float.
func (f *limitsFacade) GetUsage(ctx context.Context, id string) (*models.UsageSnapshot, error) {
	const operation = "Limits.GetUsage"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetLimitUsage(ctx, id, nil)

	return readOne[models.UsageSnapshot](operation, resp, err)
}

// GetAccountUsage reads the usage snapshot of one account (200), sent as
// ?accountId=. A RECEIVED_FUNDS limit needs it and answers receivedFunds; the
// server ignores it on every other type. The UUID format is the server's (0082).
func (f *limitsFacade) GetAccountUsage(ctx context.Context, id, accountID string) (*models.UsageSnapshot, error) {
	const operation = "Limits.GetAccountUsage"

	if err := requirePathIDs(operation, "id", id, "accountID", accountID); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetLimitUsage(ctx, id, &gentracer.GetLimitUsageParams{AccountId: &accountID})

	return readOne[models.UsageSnapshot](operation, resp, err)
}

// limitTransition runs a body-less lifecycle POST through the raw call so success
// is decided on 2xx (never the status-exact generated parser) and the 200 body
// decodes into models.Limit. Lifecycle transitions are actions (autoGen=false):
// no auto-gen key, but a caller-supplied ctx/explicit key still rides.
func limitTransition(ctx context.Context, operation string, call func(context.Context, string, ...gentracer.RequestEditorFn) (*http.Response, error), id string) (*models.Limit, error) {
	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readRawResponse closes resp.Body via defer before returning.
	resp, body, err := readRawResponse(call(ctx, id, idempotencyEditorsTracer(ctx, false)...))
	if err != nil {
		return nil, transportErr(operation, err)
	}

	return decodeOne[models.Limit](operation, resp.StatusCode, body, resp)
}

// List retrieves one cursor page of limits.
//
// The tracer serializes lists as the FLAT domain-keyed envelope
// {limits:[...],hasMore,nextCursor} — NOT the {items,pagination} shape
// models.ListResponse[T].UnmarshalJSON expects (it reads Items only from the
// "items" key). Decoding the raw body straight into ListResponse would yield
// EMPTY Items — total data loss. So the body decodes into a local envelope struct
// (models.Limit tags match the wire) and maps into the public ListResponse.
func (f *limitsFacade) List(ctx context.Context, opts models.LimitsListOpts) (*models.ListResponse[models.Limit], error) {
	const operation = "Limits.List"

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readRawResponse closes resp.Body via defer before returning.
	httpResp, body, err := readRawResponse(f.tracer.ListLimits(ctx, listLimitsParams(opts)))
	if err != nil {
		return nil, transportErr(operation, err)
	}

	if err := guardListBody(operation, httpResp.StatusCode, body, httpResp); err != nil {
		return nil, err
	}

	var env struct {
		Limits     []models.Limit `json:"limits"`
		NextCursor string         `json:"nextCursor"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, errors.NewResponseDecodeError(operation, httpResp.StatusCode, err)
	}

	return &models.ListResponse[models.Limit]{
		Items:      env.Limits,
		Pagination: models.Pagination{NextCursor: env.NextCursor},
	}, nil
}

// ListPages yields one cursor page per iteration, advancing by the response
// nextCursor until it is empty.
func (f *limitsFacade) ListPages(ctx context.Context, opts models.LimitsListOpts) iter.Seq2[*models.ListResponse[models.Limit], error] {
	return func(yield func(*models.ListResponse[models.Limit], error) bool) {
		current := opts

		for {
			if ctx.Err() != nil {
				yield(nil, ctx.Err())
				return
			}

			page, err := f.List(ctx, current)
			if err != nil {
				yield(nil, err)
				return
			}

			if !yield(page, nil) {
				return
			}

			// Cursor-pure stop: the tracer paginates by nextCursor, so the only
			// sound terminal signal is an empty cursor. HasMore()'s page-based
			// heuristic does not apply to this flat cursor envelope.
			if page.Pagination.NextCursor == "" {
				return
			}

			current.Cursor = page.Pagination.NextCursor
		}
	}
}

// ListAll yields every limit across cursor pages, transparently advancing
// pagination.
func (f *limitsFacade) ListAll(ctx context.Context, opts models.LimitsListOpts) iter.Seq2[models.Limit, error] {
	return flattenPages(f.ListPages(ctx, opts))
}

// listLimitsParams renders the typed opts into the generated ListLimitsParams.
// Every filter has a native *string slot; there is no request editor.
func listLimitsParams(opts models.LimitsListOpts) *gentracer.ListLimitsParams {
	params := &gentracer.ListLimitsParams{}

	if opts.Limit > 0 {
		params.Limit = strPtr(strconv.Itoa(opts.Limit))
	}

	if opts.Cursor != "" {
		params.Cursor = strPtr(opts.Cursor)
	}

	if opts.SortDirection != "" {
		params.SortOrder = strPtr(string(opts.SortDirection))
	}

	if opts.SortBy != "" {
		params.SortBy = strPtr(opts.SortBy)
	}

	if opts.Filters.Name != "" {
		params.Name = strPtr(opts.Filters.Name)
	}

	if opts.Filters.Status != "" {
		params.Status = strPtr(opts.Filters.Status)
	}

	if opts.Filters.LimitType != "" {
		params.LimitType = strPtr(opts.Filters.LimitType)
	}

	if opts.Filters.AccountID != "" {
		params.AccountId = strPtr(opts.Filters.AccountID)
	}

	if opts.Filters.SegmentID != "" {
		params.SegmentId = strPtr(opts.Filters.SegmentID)
	}

	if opts.Filters.PortfolioID != "" {
		params.PortfolioId = strPtr(opts.Filters.PortfolioID)
	}

	if opts.Filters.MerchantID != "" {
		params.MerchantId = strPtr(opts.Filters.MerchantID)
	}

	if opts.Filters.TransactionType != "" {
		params.TransactionType = strPtr(opts.Filters.TransactionType)
	}

	if opts.Filters.SubType != "" {
		params.SubType = strPtr(opts.Filters.SubType)
	}

	if opts.Filters.Scheme != "" {
		params.Scheme = strPtr(opts.Filters.Scheme)
	}

	return params
}

// ListSubjects retrieves one cursor page of the ACTIVE per-account lines of a
// RECEIVED_FUNDS limit. Any other limit type answers 400 (0615).
func (f *limitsFacade) ListSubjects(ctx context.Context, limitID string, opts models.LimitSubjectsListOpts) (*models.ListResponse[models.LimitSubject], error) {
	const operation = "Limits.ListSubjects"

	if err := requirePathIDs(operation, "limitID", limitID); err != nil {
		return nil, err
	}

	if err := models.ValidateCursorListOptsNoDates(operation, models.CursorListOpts{Limit: opts.Limit}); err != nil {
		return nil, err
	}

	params := &gentracer.ListLimitSubjectsParams{}
	if opts.AccountID != "" {
		params.AccountId = strPtr(opts.AccountID)
	}

	if opts.ReviewDue {
		params.ReviewDue = strPtr("true")
	}

	if opts.Limit > 0 {
		params.Limit = strPtr(strconv.Itoa(opts.Limit))
	}

	if opts.Cursor != "" {
		params.Cursor = strPtr(opts.Cursor)
	}

	//nolint:bodyclose // readRawResponse closes resp.Body via defer before returning.
	httpResp, body, err := readRawResponse(f.tracer.ListLimitSubjects(ctx, limitID, params))
	if err != nil {
		return nil, transportErr(operation, err)
	}

	if err := guardListBody(operation, httpResp.StatusCode, body, httpResp); err != nil {
		return nil, err
	}

	var env struct {
		Subjects   []models.LimitSubject `json:"subjects"`
		NextCursor string                `json:"nextCursor"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, errors.NewResponseDecodeError(operation, httpResp.StatusCode, err)
	}

	return &models.ListResponse[models.LimitSubject]{
		Items:      env.Subjects,
		Pagination: models.Pagination{NextCursor: env.NextCursor},
	}, nil
}

// ListSubjectsPages yields one cursor page per iteration until the cursor is empty.
func (f *limitsFacade) ListSubjectsPages(ctx context.Context, limitID string, opts models.LimitSubjectsListOpts) iter.Seq2[*models.ListResponse[models.LimitSubject], error] {
	return func(yield func(*models.ListResponse[models.LimitSubject], error) bool) {
		current := opts

		for {
			if ctx.Err() != nil {
				yield(nil, ctx.Err())
				return
			}

			page, err := f.ListSubjects(ctx, limitID, current)
			if err != nil {
				yield(nil, err)
				return
			}

			if !yield(page, nil) || page.Pagination.NextCursor == "" {
				return
			}

			current.Cursor = page.Pagination.NextCursor
		}
	}
}

// ListSubjectsAll yields every line across cursor pages.
func (f *limitsFacade) ListSubjectsAll(ctx context.Context, limitID string, opts models.LimitSubjectsListOpts) iter.Seq2[models.LimitSubject, error] {
	return flattenPages(f.ListSubjectsPages(ctx, limitID, opts))
}

// PutSubject writes one account line and ends the line it replaces. No key is
// sent, once only (unstampedWrites): after a timeout read the account's lines
// (ListSubjects by account) before writing again. 0615-0617 are the server's.
func (f *limitsFacade) PutSubject(ctx context.Context, limitID, accountID string, input models.LimitSubjectInput) (*models.LimitSubject, error) {
	const operation = "Limits.PutSubject"

	if err := requirePathIDs(operation, "limitID", limitID, "accountID", accountID); err != nil {
		return nil, err
	}

	return writeJSON[models.LimitSubject](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.tracer.PutLimitSubjectWithBody(ctx, limitID, accountID, nil, jsonContentType, body))
	})
}

// DeleteSubject ends the account's line without a destination, or with a
// non-empty destinationKey only the line of that destination. It answers 204
// also when there was no line.
func (f *limitsFacade) DeleteSubject(ctx context.Context, limitID, accountID, destinationKey string) error {
	const operation = "Limits.DeleteSubject"

	if err := requirePathIDs(operation, "limitID", limitID, "accountID", accountID); err != nil {
		return err
	}

	params := &gentracer.DeleteLimitSubjectParams{}
	if destinationKey != "" {
		params.DestinationKey = strPtr(destinationKey)
	}

	//nolint:bodyclose // deleteResource drains and closes the body via readRawResponse.
	resp, err := f.tracer.DeleteLimitSubject(ctx, limitID, accountID, params)

	return deleteResource(operation, resp, err)
}
