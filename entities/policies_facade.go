// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"io"
	"net/http"
	"strconv"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/gentracer"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// policiesFacade is the Tracer policies facade (Midaz 4.7.0 and later).
//
// Create, Publish and Revert send X-Idempotency as the other creates do: the
// sdkctx.WithIdempotencyKey key, else a new random key per call when the client
// uses WithIdempotency(true), else none. With a key the retry layer may resend
// them and the Tracer answers the resend with the first outcome; without one each
// is sent once. A key reused with another body answers 409 with code 0084.
// Delete never sends a key and is sent once: a resent delete that landed answers
// 404/0604. SetRules and SetLimits name a working revision and send no key.
type policiesFacade struct {
	tracer            *gentracer.ClientWithResponses
	enableIdempotency bool
}

// newPoliciesFacade wires the facade over a tracer plane client.
func newPoliciesFacade(tracer *gentracer.ClientWithResponses, enableIdempotency bool) *policiesFacade {
	return &policiesFacade{tracer: tracer, enableIdempotency: enableIdempotency}
}

// Create registers an unpublished policy with an empty working set; it
// evaluates nothing until published. X-Idempotency as described on the facade.
func (f *policiesFacade) Create(ctx context.Context, input *models.CreatePolicyInput) (*models.Policy, error) {
	const operation = "Policies.Create"

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.Policy](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.tracer.CreatePolicyWithBody(ctx, nil, jsonContentType, body, idempotencyEditorsTracer(ctx, f.enableIdempotency)...))
	})
}

// Get reads a policy with its working set: the rules (in evaluation order) and
// limits its next revision will hold. Evaluation reads the published revision
// (see GetRevision), not the working set.
func (f *policiesFacade) Get(ctx context.Context, id string) (*models.PolicyDetail, error) {
	const operation = "Policies.Get"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetPolicy(ctx, id)

	return readOne[models.PolicyDetail](operation, resp, err)
}

// List returns the policies not deleted, by name, each with its published
// revision. The route is not paginated.
func (f *policiesFacade) List(ctx context.Context) ([]models.Policy, error) {
	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.ListPolicies(ctx)

	env, err := readOne[struct {
		Items []models.Policy `json:"items"`
	}]("Policies.List", resp, err)
	if err != nil {
		return nil, err
	}

	return env.Items, nil
}

// Update changes a policy's name or description. Neither is part of a revision,
// so the change applies at once and publishes nothing.
func (f *policiesFacade) Update(ctx context.Context, id string, input *models.UpdatePolicyInput) (*models.Policy, error) {
	const operation = "Policies.Update"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	if err := validationErr(operation, input.Validate()); err != nil {
		return nil, err
	}

	return writeJSON[models.Policy](ctx, operation, input, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.tracer.UpdatePolicyWithBody(ctx, id, jsonContentType, body, idempotencyEditorsTracer(ctx, f.enableIdempotency)...))
	})
}

// Delete soft-deletes a policy, which then has no published revision; its
// revisions stay readable. A policy that bindings still attach to a ledger is
// refused with 409 and code 0600: delete its bindings first.
func (f *policiesFacade) Delete(ctx context.Context, id string) error {
	const operation = "Policies.Delete"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return err
	}

	//nolint:bodyclose // deleteResource drains and closes the body via readRawResponse.
	resp, err := f.tracer.DeletePolicy(ctx, id, nil)

	return deleteResource(operation, resp, err)
}

// SetRules replaces the rules of the policy's next revision with ruleIDs, in
// evaluation order; an empty non-nil slice clears them and nil is refused by the
// server (0009). workingRevision is the one read from Get or the last edit; a
// working set that changed since answers 409 (0603) with nothing written.
// No verdict changes until Publish, but a policy of one organization may take a listed DRAFT
// rule for good, or answers 0647 when it cannot (see docs/mapping/external_apis.md).
func (f *policiesFacade) SetRules(ctx context.Context, id string, workingRevision int64, ruleIDs []string) (*models.PolicyWorkingSet, error) {
	const operation = "Policies.SetRules"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	revision, err := workingRevisionParam(operation, workingRevision)
	if err != nil {
		return nil, err
	}

	body := gentracer.SetPolicyRulesRequest{RuleIds: ruleIDs}

	return writeJSON[models.PolicyWorkingSet](ctx, operation, body, func(r io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.tracer.SetPolicyRulesWithBody(ctx, id, &gentracer.SetPolicyRulesParams{WorkingRevision: revision}, jsonContentType, r, idempotencyEditorsTracerEdit(ctx, f.enableIdempotency, workingRevision)...))
	})
}

// SetLimits replaces the limits of the policy's next revision with limitIDs.
// Each limit must exist and appear once; an empty non-nil slice removes all limits.
// workingRevision is as for SetRules. No verdict changes until Publish, but a policy
// of one organization may take a listed DRAFT limit for good, or answers 0647.
func (f *policiesFacade) SetLimits(ctx context.Context, id string, workingRevision int64, limitIDs []string) (*models.PolicyWorkingSet, error) {
	const operation = "Policies.SetLimits"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	revision, err := workingRevisionParam(operation, workingRevision)
	if err != nil {
		return nil, err
	}

	body := gentracer.SetPolicyLimitsRequest{LimitIds: limitIDs}

	return writeJSON[models.PolicyWorkingSet](ctx, operation, body, func(r io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.tracer.SetPolicyLimitsWithBody(ctx, id, &gentracer.SetPolicyLimitsParams{WorkingRevision: revision}, jsonContentType, r, idempotencyEditorsTracerEdit(ctx, f.enableIdempotency, workingRevision)...))
	})
}

// Publish pins the working set as the next revision and makes it the published
// one. workingRevision is the working set you reviewed; one that changed since
// answers 409 (0603) and nothing is published. Refused with 422 and code 0593 or 0594 (see docs/mapping/external_apis.md).
// X-Idempotency as described on the facade.
func (f *policiesFacade) Publish(ctx context.Context, id string, workingRevision int64) (*models.PolicyRevision, error) {
	const operation = "Policies.Publish"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	revision, err := workingRevisionParam(operation, workingRevision)
	if err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.PublishPolicy(ctx, id, &gentracer.PublishPolicyParams{WorkingRevision: revision}, idempotencyEditorsTracer(ctx, f.enableIdempotency)...)

	return readOne[models.PolicyRevision](operation, resp, err)
}

// workingRevisionParam renders the working revision a policy edit or publish
// must name. The server refuses one without it (400), so a missing one fails locally.
func workingRevisionParam(operation string, workingRevision int64) (string, error) {
	if workingRevision < 1 {
		return "", errors.NewValidationError(operation,
			"workingRevision is required: pass the working revision you read, from 1", nil)
	}

	return strconv.FormatInt(workingRevision, 10), nil
}

// Revert publishes a new revision copying the pins of an earlier one; refused
// with 422 and code 0594 when published policies would hold different limit versions.
// X-Idempotency as described on the facade.
func (f *policiesFacade) Revert(ctx context.Context, id string, revision int64) (*models.PolicyRevision, error) {
	const operation = "Policies.Revert"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	return writeJSON[models.PolicyRevision](ctx, operation, gentracer.RevertPolicyRequest{Revision: revision}, func(body io.Reader) (*http.Response, []byte, error) {
		return readRawResponse(f.tracer.RevertPolicyWithBody(ctx, id, nil, jsonContentType, body, idempotencyEditorsTracer(ctx, f.enableIdempotency)...))
	})
}

// ListRevisions returns the revisions of a policy, oldest first, with who
// published each one and when, without their pins. The route is not paginated.
func (f *policiesFacade) ListRevisions(ctx context.Context, id string) ([]models.PolicyRevisionSummary, error) {
	const operation = "Policies.ListRevisions"

	if err := requirePathIDs(operation, "id", id); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.ListPolicyRevisions(ctx, id)

	env, err := readOne[struct {
		Items []models.PolicyRevisionSummary `json:"items"`
	}](operation, resp, err)
	if err != nil {
		return nil, err
	}

	return env.Items, nil
}

// GetRevision reads one revision with the rules (version and position) and
// limits (version) it pins. Revisions start at 1.
func (f *policiesFacade) GetRevision(ctx context.Context, id string, revision int64) (*models.PolicyRevision, error) {
	const operation = "Policies.GetRevision"

	number := strconv.FormatInt(revision, 10)

	// requirePathIDs on number satisfies the repo's path-guard structural test.
	if err := requirePathIDs(operation, "id", id, "revision", number); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetPolicyRevision(ctx, id, number)

	return readOne[models.PolicyRevision](operation, resp, err)
}
