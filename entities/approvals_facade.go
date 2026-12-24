// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"encoding/json"
	"iter"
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

// ListPages yields one cursor page per iteration until nextCursor is empty.
func (f *changeRequestsFacade) ListPages(ctx context.Context, opts models.ChangeRequestsListOpts) iter.Seq2[*models.ListResponse[models.ChangeRequest], error] {
	return func(yield func(*models.ListResponse[models.ChangeRequest], error) bool) {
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

			if !yield(page, nil) || page.Pagination.NextCursor == "" {
				return
			}

			current.Cursor = page.Pagination.NextCursor
		}
	}
}

// ListAll yields every change request the filters match.
func (f *changeRequestsFacade) ListAll(ctx context.Context, opts models.ChangeRequestsListOpts) iter.Seq2[models.ChangeRequest, error] {
	return flattenPages(f.ListPages(ctx, opts))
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
