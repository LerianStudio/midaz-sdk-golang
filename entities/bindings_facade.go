// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/gentracer"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// bindingsFacade is the tracer-plane bindings facade (Midaz 4.7.0 and later, a
// twin of rulesFacade): it attaches a policy to a ledger with one instruction per
// control. It exposes only models.* + *errors.Error; the generated types never
// leak. Writes stamp X-Idempotency like the rule and limit writes; the Tracer
// deduplicates none, so the retry layer sends a keyless write once.
type bindingsFacade struct {
	tracer            *gentracer.ClientWithResponses
	enableIdempotency bool
}

// newBindingsFacade wires the facade over a tracer plane client.
func newBindingsFacade(tracer *gentracer.ClientWithResponses, enableIdempotency bool) *bindingsFacade {
	return &bindingsFacade{tracer: tracer, enableIdempotency: enableIdempotency}
}

// Create binds a policy to a ledger (201). A position another binding of the
// policy holds in the ledger is refused with 409 and code 0592.
func (f *bindingsFacade) Create(ctx context.Context, input *models.CreateBindingInput) (*models.Binding, error) {
	const operation = "Bindings.Create"

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.Binding](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.tracer.CreateBindingWithBody(ctx, jsonContentType, body, idempotencyEditorsTracer(ctx, f.enableIdempotency)...))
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
		return readRawResponse(f.tracer.UpdateBindingWithBody(ctx, id, jsonContentType, body, idempotencyEditorsTracer(ctx, f.enableIdempotency)...))
	})
}

// Delete removes a binding (204); the remaining positions keep their gaps.
func (f *bindingsFacade) Delete(ctx context.Context, id string) error {
	const operation = "Bindings.Delete"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return err
	}

	//nolint:bodyclose // deleteResource drains and closes the body via readRawResponse.
	resp, err := f.tracer.DeleteBinding(ctx, id, idempotencyEditorsTracer(ctx, f.enableIdempotency)...)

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

	//nolint:bodyclose // decodeBindingList drains and closes the body via readRawResponse.
	resp, err := f.tracer.ListBindings(ctx, params)

	return decodeBindingList(operation, resp, err)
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

	//nolint:bodyclose // decodeBindingList drains and closes the body via readRawResponse.
	resp, err := f.tracer.ReorderBindingsWithBody(ctx, jsonContentType, bytes.NewReader(payload), idempotencyEditorsTracer(ctx, f.enableIdempotency)...)

	return decodeBindingList(operation, resp, err)
}

// GetEffective resolves, for a ledger and a transaction scheme, the instruction
// each control of every published policy gets and the binding that decided it.
// A read: nothing is evaluated and no limit moves.
func (f *bindingsFacade) GetEffective(ctx context.Context, query models.EffectiveBindingsQuery) (*models.EffectiveBindings, error) {
	const operation = "Bindings.GetEffective"

	if err := requirePathIDs(operation, "ledgerID", query.LedgerID); err != nil {
		return nil, err
	}

	params := &gentracer.GetEffectiveBindingsParams{LedgerId: query.LedgerID}
	if query.FallbackMode != "" {
		params.FallbackMode = strPtr(query.FallbackMode)
	}

	if query.Scheme != "" {
		params.Scheme = strPtr(query.Scheme)
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetEffectiveBindings(ctx, params)

	return readOne[models.EffectiveBindings](operation, resp, err)
}

// decodeBindingList maps the {items:[...]} envelope of the bindings list and
// reorder answers into a slice; a null items list is delivered as nil.
func decodeBindingList(operation string, resp *http.Response, err error) ([]models.Binding, error) {
	//nolint:bodyclose // readRawResponse closes resp.Body via defer before returning.
	httpResp, body, err := readRawResponse(resp, err)
	if err != nil {
		return nil, transportErr(operation, err)
	}

	if err := guardListBody(operation, httpResp.StatusCode, body, httpResp); err != nil {
		return nil, err
	}

	var env struct {
		Items []models.Binding `json:"items"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, errors.NewResponseDecodeError(operation, httpResp.StatusCode, err)
	}

	return env.Items, nil
}
