// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"encoding/json"
	"io"
	"iter"
	"net/http"
	"strconv"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/gentracer"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// validationsFacade is the tracer-plane validations facade (a twin of
// rulesFacade/limitsFacade). It exposes only models.* + *errors.Error; the
// generated types never leak. Money (Amount, the LimitUsageDetail triple) is
// shopspring/decimal end to end — never float.
//
// It creates the shared context models (models.AccountContext et al.) that
// Epic 4.2's reservation facade reuses.
type validationsFacade struct {
	tracer *gentracer.ClientWithResponses
}

// newValidationsFacade wires the facade over a tracer plane client.
func newValidationsFacade(tracer *gentracer.ClientWithResponses) *validationsFacade {
	return &validationsFacade{tracer: tracer}
}

// Evaluate submits a transaction for validation against the active rules/limits.
//
// The server returns 200 on an idempotent replay (dedup on the requestId BODY
// field, never the X-Idempotency header) and 201 on a new verdict, but the
// generated ValidateTransactionResp parser fills JSON200 on an exact 200 only —
// a status-exact parse would DROP the 201 body. So the write routes through the
// raw ...WithBody call + readRawResponse + the 2xx success gate in writeJSON,
// which decodes ANY 2xx (200 and 201 alike) into models.ValidationResponse
// WITHOUT surfacing the replay/new distinction. The opaque openapi_types.File
// body forces the WithBody variant regardless.
//
// On a 504 (code 0422 after 2 seconds, 0564 when the request budget ends first;
// Midaz 4.7.0 and later) nothing is recorded: resending the same requestId
// evaluates again. The SDK adds no retry of its own.
func (f *validationsFacade) Evaluate(ctx context.Context, input *models.ValidateTransactionInput) (*models.ValidationResponse, error) {
	const operation = "Validations.Evaluate"

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.ValidationResponse](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.tracer.ValidateTransactionWithBody(ctx, jsonContentType, body))
	})
}

// EvaluateProjection is Evaluate with the full projection body (the transaction
// and every leg, Midaz 4.7.0 and later). A Tracer that predates the shape answers
// non-2xx, returned as *errors.Error; the 504 of Evaluate applies here too.
func (f *validationsFacade) EvaluateProjection(ctx context.Context, input *models.ValidateProjectionInput) (*models.ValidationResponse, error) {
	const operation = "Validations.EvaluateProjection"

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.ValidationResponse](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.tracer.ValidateTransactionWithBody(ctx, jsonContentType, body))
	})
}

// EvaluateRulesOnly is Evaluate on POST /v1/validations/rules-only: judged by rules alone, no limit
// checked or counted. A Tracer without the route answers non-2xx, returned as *errors.Error.
// A requestId stored through either route answers 409 (code 0084) on the other route.
// Midaz 4.7.0 and later: the 504 of Evaluate applies, and Checks other than empty or
// [rules] answers 400 (code 0047).
//
// Deprecated: since Midaz 4.7.0 the route aliases POST /v1/validations (header
// Deprecation: true). Use Evaluate with models.ValidationCheckRules in Checks;
// a Tracer before 4.7 ignores Checks, so keep EvaluateRulesOnly there.
func (f *validationsFacade) EvaluateRulesOnly(ctx context.Context, input *models.ValidateTransactionInput) (*models.ValidationResponse, error) {
	const operation = "Validations.EvaluateRulesOnly"

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.ValidationResponse](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.tracer.ValidateTransactionRulesOnlyWithBody(ctx, jsonContentType, body))
	})
}

// Get retrieves one stored validation record by ID.
func (f *validationsFacade) Get(ctx context.Context, id string) (*models.TransactionValidation, error) {
	const operation = "Validations.Get"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetValidation(ctx, id)

	return readOne[models.TransactionValidation](operation, resp, err)
}

// ListReservations reads the holds the ledger's reserve placed on spending
// limits for the transaction this validation decided on
// (GET /v1/validations/{validation_id}/reservations, Tracer 4.6.0). It is the
// read that replaces the legacy Reservations facade, whose HTTP routes left the
// Tracer in 4.2.0.
//
// The tracer wraps the list as {reservations:[...]}; the facade returns the
// slice. A validation with no transaction, or whose transaction held nothing,
// answers an empty list, returned as an empty non-nil slice. An unknown
// validation answers 404 (code 0432), and a Tracer that does not serve the
// route answers 404 too; both come back as *errors.Error.
func (f *validationsFacade) ListReservations(ctx context.Context, validationID string) ([]models.ValidationReservation, error) {
	const operation = "Validations.ListReservations"

	if err := requirePathIDs(operation, "validationID", validationID); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.ListValidationReservations(ctx, validationID)

	env, err := readOne[struct {
		Reservations []models.ValidationReservation `json:"reservations"`
	}](operation, resp, err)
	if err != nil {
		return nil, err
	}

	if env.Reservations == nil {
		return []models.ValidationReservation{}, nil
	}

	return env.Reservations, nil
}

// List retrieves one cursor page of stored validations.
//
// The tracer serializes the list as the FLAT domain-keyed envelope
// {transactionValidations:[...],hasMore,nextCursor} — NOT the {items,pagination}
// shape models.ListResponse[T].UnmarshalJSON expects (it reads Items only from
// the "items" key). Decoding the raw body straight into ListResponse would yield
// EMPTY Items — total data loss. So the body decodes into a local envelope struct
// keyed on "transactionValidations" and maps into the public ListResponse.
func (f *validationsFacade) List(ctx context.Context, opts models.ValidationsListOpts) (*models.ListResponse[models.ValidationSummary], error) {
	const operation = "Validations.List"

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readRawResponse closes resp.Body via defer before returning.
	httpResp, body, err := readRawResponse(f.tracer.ListValidations(ctx, listValidationsParams(opts)))
	if err != nil {
		return nil, transportErr(operation, err)
	}

	if err := guardListBody(operation, httpResp.StatusCode, body, httpResp); err != nil {
		return nil, err
	}

	var env struct {
		TransactionValidations []models.ValidationSummary `json:"transactionValidations"`
		NextCursor             string                     `json:"nextCursor"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, errors.NewResponseDecodeError(operation, httpResp.StatusCode, err)
	}

	return &models.ListResponse[models.ValidationSummary]{
		Items:      env.TransactionValidations,
		Pagination: models.Pagination{NextCursor: env.NextCursor},
	}, nil
}

// ListPages yields one cursor page per iteration, advancing by the response
// nextCursor until it is empty. On Midaz 4.7.0 and later a page can hold fewer
// rows than Limit, or none, and still carry NextCursor; only an empty one ends the list.
func (f *validationsFacade) ListPages(ctx context.Context, opts models.ValidationsListOpts) iter.Seq2[*models.ListResponse[models.ValidationSummary], error] {
	return func(yield func(*models.ListResponse[models.ValidationSummary], error) bool) {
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

			if page.Pagination.NextCursor == "" {
				return
			}

			current.Cursor = page.Pagination.NextCursor
		}
	}
}

// ListAll yields every validation across cursor pages, transparently advancing
// pagination.
func (f *validationsFacade) ListAll(ctx context.Context, opts models.ValidationsListOpts) iter.Seq2[models.ValidationSummary, error] {
	return flattenPages(f.ListPages(ctx, opts))
}

// listValidationsParams renders the typed opts into the generated
// ListValidationsParams. Every filter has a native *string slot; there is no
// request editor.
//
//nolint:gocyclo,cyclop // A flat sequence of independent, optional filter guards (one per query param); complexity is one guard per filter the facade exposes, not branching logic. Any "simplification" (loop/table) would obscure the exact query-param wiring this validations list depends on.
func listValidationsParams(opts models.ValidationsListOpts) *gentracer.ListValidationsParams {
	params := &gentracer.ListValidationsParams{}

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

	if opts.StartDate != "" {
		params.StartDate = strPtr(opts.StartDate)
	}

	if opts.EndDate != "" {
		params.EndDate = strPtr(opts.EndDate)
	}

	if opts.Filters.Decision != "" {
		params.Decision = strPtr(opts.Filters.Decision)
	}

	if opts.Filters.AccountID != "" {
		params.AccountId = strPtr(opts.Filters.AccountID)
	}

	if opts.Filters.MatchedRuleID != "" {
		params.MatchedRuleId = strPtr(opts.Filters.MatchedRuleID)
	}

	if opts.Filters.ExceededLimitID != "" {
		params.ExceededLimitId = strPtr(opts.Filters.ExceededLimitID)
	}

	if opts.Filters.SegmentID != "" {
		params.SegmentId = strPtr(opts.Filters.SegmentID)
	}

	if opts.Filters.PortfolioID != "" {
		params.PortfolioId = strPtr(opts.Filters.PortfolioID)
	}

	if opts.Filters.TransactionType != "" {
		params.TransactionType = strPtr(opts.Filters.TransactionType)
	}

	if opts.Filters.Scheme != "" {
		params.Scheme = strPtr(opts.Filters.Scheme)
	}

	if opts.Filters.TransactionID != "" {
		params.TransactionId = strPtr(opts.Filters.TransactionID)
	}

	return params
}
