// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/gentracer"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// bindingsFacade is the Tracer bindings facade (Midaz 4.7.0 and later).
//
// Create sends X-Idempotency as the other creates do: the
// sdkctx.WithIdempotencyKey key, else a new random key per call when the client
// uses WithIdempotency(true), else none. With a key the retry layer may resend it
// and the Tracer answers the resend with the first binding; without one it is
// sent once. A key reused with another body answers 409 with code 0084. Update
// and Reorder send a key by the same rule. Delete never sends a key and is sent
// once: a resent delete that landed answers 404/0591.
type bindingsFacade struct {
	tracer            *gentracer.ClientWithResponses
	enableIdempotency bool
}

// newBindingsFacade wires the facade over a tracer plane client.
func newBindingsFacade(tracer *gentracer.ClientWithResponses, enableIdempotency bool) *bindingsFacade {
	return &bindingsFacade{tracer: tracer, enableIdempotency: enableIdempotency}
}

// Create binds a policy to a ledger (201). A position another binding of the
// policy holds in the ledger is refused with 409 and code 0592. X-Idempotency as
// described on the facade.
func (f *bindingsFacade) Create(ctx context.Context, input *models.CreateBindingInput) (*models.Binding, error) {
	const operation = "Bindings.Create"

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.Binding](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.tracer.CreateBindingWithBody(ctx, nil, jsonContentType, body, idempotencyEditorsTracer(ctx, f.enableIdempotency)...))
	})
}

// Get retrieves one binding by ID.
func (f *bindingsFacade) Get(ctx context.Context, id string) (*models.Binding, error) {
	const operation = "Bindings.Get"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetBinding(ctx, id)

	return readOne[models.Binding](operation, resp, err)
}

// Update changes a binding's position, selector (replaced whole) or instructions
// (PATCH, 200). A position another binding holds is refused with 409 and code
// 0592; swap positions with Reorder.
func (f *bindingsFacade) Update(ctx context.Context, id string, input *models.UpdateBindingInput) (*models.Binding, error) {
	const operation = "Bindings.Update"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.Binding](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.tracer.UpdateBindingWithBody(ctx, id, nil, jsonContentType, body, idempotencyEditorsTracer(ctx, f.enableIdempotency)...))
	})
}

// Delete removes a binding (204); the remaining positions keep their gaps.
func (f *bindingsFacade) Delete(ctx context.Context, id string) error {
	const operation = "Bindings.Delete"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return err
	}

	//nolint:bodyclose // deleteResource drains and closes the body via readRawResponse.
	resp, err := f.tracer.DeleteBinding(ctx, id, nil)

	return deleteResource(operation, resp, err)
}

// List returns the bindings of a ledger (by policy, then position), of a policy
// in every ledger (by ledger, then position), or of a policy in a ledger. The
// server requires a ledger, a policy or both, and the list is not paginated.
func (f *bindingsFacade) List(ctx context.Context, opts models.BindingsListOpts) ([]models.Binding, error) {
	const operation = "Bindings.List"

	params := &gentracer.ListBindingsParams{}
	if opts.LedgerID != "" {
		params.LedgerId = strPtr(opts.LedgerID)
	}

	if opts.PolicyID != "" {
		params.PolicyId = strPtr(opts.PolicyID)
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.tracer.ListBindings(ctx, params)

	page, err := readList[models.Binding](operation, resp, err)
	if err != nil {
		return nil, err
	}

	return page.Items, nil
}

// Reorder gives the policy's bindings in a ledger the positions 1..n in the order
// of input.BindingIDs, atomically, and returns them in that order.
func (f *bindingsFacade) Reorder(ctx context.Context, input *models.ReorderBindingsInput) ([]models.Binding, error) {
	const operation = "Bindings.Reorder"

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	payload, err := json.Marshal(input)
	if err != nil {
		return nil, errors.NewInternalError(operation, err)
	}

	//nolint:bodyclose // readList drains and closes the body via readRawResponse.
	resp, err := f.tracer.ReorderBindingsWithBody(ctx, nil, jsonContentType, bytes.NewReader(payload), idempotencyEditorsTracer(ctx, f.enableIdempotency)...)

	page, err := readList[models.Binding](operation, resp, err)
	if err != nil {
		return nil, err
	}

	return page.Items, nil
}

// GetEffective resolves, for a ledger and a transaction scheme, the instruction
// each control of every published policy the query selects gets and the binding that decided it.
// A read: nothing is evaluated and no limit moves.
func (f *bindingsFacade) GetEffective(ctx context.Context, query models.EffectiveBindingsQuery) (*models.EffectiveBindings, error) {
	const operation = "Bindings.GetEffective"

	if strings.TrimSpace(query.LedgerID) == "" {
		return nil, errors.NewMissingParameterError(operation, "ledgerID")
	}

	if query.OrganizationID != "" && strings.TrimSpace(query.OrganizationID) == "" {
		return nil, errors.NewValidationError(operation, "organizationID must not be blank", nil)
	}

	params := &gentracer.GetEffectiveBindingsParams{LedgerId: query.LedgerID}
	if query.FallbackMode != "" {
		params.FallbackMode = strPtr(query.FallbackMode)
	}

	if query.Scheme != "" {
		params.Scheme = strPtr(query.Scheme)
	}

	if query.OrganizationID != "" {
		params.OrganizationId = strPtr(query.OrganizationID)
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetEffectiveBindings(ctx, params)

	return readOne[models.EffectiveBindings](operation, resp, err)
}
