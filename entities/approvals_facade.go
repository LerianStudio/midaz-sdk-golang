// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/gentracer"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// approvalSettingsFacade reads the Tracer four-eyes settings. It only reads:
// changing them is a person's act.
type approvalSettingsFacade struct {
	tracer *gentracer.ClientWithResponses
}

func newApprovalSettingsFacade(tracer *gentracer.ClientWithResponses) *approvalSettingsFacade {
	return &approvalSettingsFacade{tracer: tracer}
}

// Get returns which configuration resources are under four eyes.
func (f *approvalSettingsFacade) Get(ctx context.Context) (*models.ApprovalSettings, error) {
	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetApprovalSettings(ctx)

	return readOne[models.ApprovalSettings]("ApprovalSettings.Get", resp, err)
}

// reviewHoldsFacade reads and changes on which rails the Tracer holds a REVIEW.
type reviewHoldsFacade struct {
	tracer *gentracer.ClientWithResponses
}

func newReviewHoldsFacade(tracer *gentracer.ClientWithResponses) *reviewHoldsFacade {
	return &reviewHoldsFacade{tracer: tracer}
}

// Get returns the review hold of each rail.
func (f *reviewHoldsFacade) Get(ctx context.Context) (*models.ReviewHoldRails, error) {
	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetReviewHolds(ctx)

	return readOne[models.ReviewHoldRails]("ReviewHolds.Get", resp, err)
}

// Update changes the rails set on input and returns both. Under four eyes it
// does not apply and returns the 0642 refusal models.ChangeRequestFrom reads.
// The Tracer puts no idempotency guard on the route, so it is sent once.
func (f *reviewHoldsFacade) Update(ctx context.Context, input *models.UpdateReviewHoldsInput) (*models.ReviewHoldRails, error) {
	const operation = "ReviewHolds.Update"

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.ReviewHoldRails](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.tracer.UpdateReviewHoldsWithBody(ctx, nil, jsonContentType, body))
	})
}

// changeRequestsFacade reads the Tracer change requests. It only reads:
// approving and rejecting are a person's acts.
type changeRequestsFacade struct {
	tracer *gentracer.ClientWithResponses
}

func newChangeRequestsFacade(tracer *gentracer.ClientWithResponses) *changeRequestsFacade {
	return &changeRequestsFacade{tracer: tracer}
}

// Get retrieves one change request by ID.
func (f *changeRequestsFacade) Get(ctx context.Context, id string) (*models.ChangeRequest, error) {
	const operation = "ChangeRequests.Get"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetChangeRequest(ctx, id)

	return readOne[models.ChangeRequest](operation, resp, err)
}

// List returns one cursor page of change requests, newest first.
func (f *changeRequestsFacade) List(ctx context.Context, opts models.ChangeRequestsListOpts) (*models.ListResponse[models.ChangeRequest], error) {
	const operation = "ChangeRequests.List"

	if err := opts.Validate(); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readRawResponse closes resp.Body via defer before returning.
	httpResp, body, err := readRawResponse(f.tracer.ListChangeRequests(ctx, listChangeRequestsParams(opts)))
	if err != nil {
		return nil, transportErr(operation, err)
	}

	if err := guardListBody(operation, httpResp.StatusCode, body, httpResp); err != nil {
		return nil, err
	}

	// The tracer's flat domain-keyed envelope, as rulesFacade.List explains.
	var env struct {
		ChangeRequests []models.ChangeRequest `json:"changeRequests"`
		NextCursor     string                 `json:"nextCursor"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, errors.NewResponseDecodeError(operation, httpResp.StatusCode, err)
	}

	return &models.ListResponse[models.ChangeRequest]{
		Items:      env.ChangeRequests,
		Pagination: models.Pagination{NextCursor: env.NextCursor},
	}, nil
}

func listChangeRequestsParams(opts models.ChangeRequestsListOpts) *gentracer.ListChangeRequestsParams {
	params := &gentracer.ListChangeRequestsParams{}

	if opts.Limit > 0 {
		params.Limit = strPtr(strconv.Itoa(opts.Limit))
	}

	if opts.Cursor != "" {
		params.Cursor = strPtr(opts.Cursor)
	}

	if opts.State != "" {
		params.State = strPtr(opts.State)
	}

	if opts.Resource != "" {
		params.Resource = strPtr(opts.Resource)
	}

	return params
}
