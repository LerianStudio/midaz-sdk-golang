// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/gentracer"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

const (
	bindingID       = "cccccccc-cccc-cccc-cccc-cccccccccccc"
	bindingLedgerID = "11111111-1111-1111-1111-111111111111"
	bindingPolicyID = "22222222-2222-2222-2222-222222222222"
)

const bindingBody = `{"bindingId":"` + bindingID + `","ledgerId":"` + bindingLedgerID + `","policyId":"` + bindingPolicyID + `",` +
	`"position":2,"selector":{"scheme":"PIX"},"rulesAction":"ENFORCE","limitsAction":"INHERIT",` +
	`"createdAt":"2026-12-01T10:00:00Z","updatedAt":"2026-12-01T11:00:00Z"}`

const effectiveBody = `{"ledgerId":"` + bindingLedgerID + `","fallbackMode":"ENFORCE","policies":[` +
	`{"policyId":"` + bindingPolicyID + `","organizationId":"` + v46OrgID + `","policyName":"cards","publishedRevision":3,` +
	`"rules":{"action":"ENFORCE","source":"BINDING","bindingId":"` + bindingID + `","bindingPosition":2},` +
	`"limits":{"action":"ENFORCE","source":"FALLBACK"}}]}`

// TestBindingsFacade_Wire pins the method, path, query and JSON body each
// operation sends and the decoding of a realistic answer.
func TestBindingsFacade_Wire(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		response   string
		call       func(f *bindingsFacade) (any, error)
		wantMethod string
		wantPath   string
		wantQuery  string
		wantBody   string
		want       string
	}{
		{
			name: "create", status: http.StatusCreated, response: bindingBody,
			call: func(f *bindingsFacade) (any, error) {
				return f.Create(context.Background(), models.NewCreateBindingInput(bindingLedgerID, bindingPolicyID,
					models.BindingActionEnforce, models.BindingActionInherit).WithScheme("PIX").WithPosition(2).WithOrganizationID(v46OrgID))
			},
			wantMethod: http.MethodPost, wantPath: "/v1/bindings",
			wantBody: `{"ledgerId":"` + bindingLedgerID + `","policyId":"` + bindingPolicyID + `","position":2,` +
				`"selector":{"scheme":"PIX"},"rulesAction":"ENFORCE","limitsAction":"INHERIT","organizationId":"` + v46OrgID + `"}`,
			want: "binding",
		},
		{
			name: "create for every transaction", status: http.StatusCreated, response: bindingBody,
			call: func(f *bindingsFacade) (any, error) {
				return f.Create(context.Background(), models.NewCreateBindingInput(bindingLedgerID, bindingPolicyID,
					models.BindingActionOff, models.BindingActionAudit).WithSelector(models.BindingSelector{}))
			},
			wantMethod: http.MethodPost, wantPath: "/v1/bindings",
			wantBody: `{"ledgerId":"` + bindingLedgerID + `","policyId":"` + bindingPolicyID + `",` +
				`"selector":{},"rulesAction":"OFF","limitsAction":"AUDIT"}`,
			want: "binding",
		},
		{
			name: "create sends a blank scheme as given", status: http.StatusCreated, response: bindingBody,
			call: func(f *bindingsFacade) (any, error) {
				return f.Create(context.Background(), models.NewCreateBindingInput(bindingLedgerID, bindingPolicyID,
					models.BindingActionOff, models.BindingActionAudit).WithScheme(""))
			},
			wantMethod: http.MethodPost, wantPath: "/v1/bindings",
			wantBody: `{"ledgerId":"` + bindingLedgerID + `","policyId":"` + bindingPolicyID + `",` +
				`"selector":{"scheme":""},"rulesAction":"OFF","limitsAction":"AUDIT"}`,
			want: "binding",
		},
		{
			name: "create without a selector sends null for the server to refuse", status: http.StatusCreated, response: bindingBody,
			call: func(f *bindingsFacade) (any, error) {
				return f.Create(context.Background(), models.NewCreateBindingInput(bindingLedgerID, bindingPolicyID,
					models.BindingActionOff, models.BindingActionAudit))
			},
			wantMethod: http.MethodPost, wantPath: "/v1/bindings",
			wantBody: `{"ledgerId":"` + bindingLedgerID + `","policyId":"` + bindingPolicyID + `",` +
				`"selector":null,"rulesAction":"OFF","limitsAction":"AUDIT"}`,
			want: "binding",
		},
		{
			name: "get", status: http.StatusOK, response: bindingBody,
			call:       func(f *bindingsFacade) (any, error) { return f.Get(context.Background(), bindingID) },
			wantMethod: http.MethodGet, wantPath: "/v1/bindings/" + bindingID, want: "binding",
		},
		{
			name: "update only what is set", status: http.StatusOK, response: bindingBody,
			call: func(f *bindingsFacade) (any, error) {
				return f.Update(context.Background(), bindingID,
					models.NewUpdateBindingInput().WithSelector(models.BindingSelector{}).WithLimitsAction(models.BindingActionAdvisory))
			},
			wantMethod: http.MethodPatch, wantPath: "/v1/bindings/" + bindingID,
			wantBody: `{"limitsAction":"ADVISORY","selector":{}}`, want: "binding",
		},
		{
			name: "list by ledger and policy", status: http.StatusOK, response: `{"items":[` + bindingBody + `]}`,
			call: func(f *bindingsFacade) (any, error) {
				return f.List(context.Background(), models.BindingsListOpts{LedgerID: bindingLedgerID, PolicyID: bindingPolicyID})
			},
			wantMethod: http.MethodGet, wantPath: "/v1/bindings",
			wantQuery: "ledger_id=" + bindingLedgerID + "&policy_id=" + bindingPolicyID, want: "bindings",
		},
		{
			name: "list by policy", status: http.StatusOK, response: `{"items":[` + bindingBody + `]}`,
			call: func(f *bindingsFacade) (any, error) {
				return f.List(context.Background(), models.BindingsListOpts{PolicyID: bindingPolicyID})
			},
			wantMethod: http.MethodGet, wantPath: "/v1/bindings", wantQuery: "policy_id=" + bindingPolicyID, want: "bindings",
		},
		{
			name: "reorder", status: http.StatusOK, response: `{"items":[` + bindingBody + `]}`,
			call: func(f *bindingsFacade) (any, error) {
				return f.Reorder(context.Background(), &models.ReorderBindingsInput{
					LedgerID: bindingLedgerID, PolicyID: bindingPolicyID, BindingIDs: []string{bindingID, "dddddddd-dddd-dddd-dddd-dddddddddddd"},
				})
			},
			wantMethod: http.MethodPut, wantPath: "/v1/bindings/order",
			wantBody: `{"ledgerId":"` + bindingLedgerID + `","policyId":"` + bindingPolicyID + `",` +
				`"bindingIds":["` + bindingID + `","dddddddd-dddd-dddd-dddd-dddddddddddd"]}`,
			want: "bindings",
		},
		{
			name: "effective", status: http.StatusOK, response: effectiveBody,
			call: func(f *bindingsFacade) (any, error) {
				return f.GetEffective(context.Background(), models.EffectiveBindingsQuery{
					LedgerID: bindingLedgerID, FallbackMode: models.BindingActionEnforce, Scheme: "pix"})
			},
			wantMethod: http.MethodGet, wantPath: "/v1/bindings/effective",
			wantQuery: "fallback_mode=ENFORCE&ledger_id=" + bindingLedgerID + "&scheme=pix", want: "effective",
		},
		{
			name: "effective for one organization", status: http.StatusOK, response: effectiveBody,
			call: func(f *bindingsFacade) (any, error) {
				return f.GetEffective(context.Background(), models.EffectiveBindingsQuery{
					LedgerID: bindingLedgerID, OrganizationID: v46OrgID})
			},
			wantMethod: http.MethodGet, wantPath: "/v1/bindings/effective",
			wantQuery: "ledger_id=" + bindingLedgerID + "&organization_id=" + v46OrgID, want: "effective",
		},
		{
			name: "delete", status: http.StatusNoContent,
			call:       func(f *bindingsFacade) (any, error) { return nil, f.Delete(context.Background(), bindingID) },
			wantMethod: http.MethodDelete, wantPath: "/v1/bindings/" + bindingID,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var method, path, query, body string

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				method, path, query, body = r.Method, r.URL.Path, r.URL.Query().Encode(), string(b)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.response))
			}))
			defer srv.Close()

			got, err := tc.call(newBindingsFacade(newTestTracerClient(t, srv), false))
			require.NoError(t, err)

			assert.Equal(t, tc.wantMethod, method)
			assert.Equal(t, tc.wantPath, path)
			assert.Equal(t, tc.wantQuery, query)

			if tc.wantBody != "" {
				assert.JSONEq(t, tc.wantBody, body)
			}

			assertBindingDecoded(t, tc.want, got)
		})
	}
}

func assertBindingDecoded(t *testing.T, want string, got any) {
	t.Helper()

	switch want {
	case "binding":
		b, ok := got.(*models.Binding)
		require.True(t, ok)
		assert.Equal(t, bindingID, b.ID)
		assert.Equal(t, int64(2), b.Position)
		require.NotNil(t, b.Selector.Scheme)
		assert.Equal(t, "PIX", *b.Selector.Scheme)
		assert.Equal(t, models.BindingActionEnforce, b.RulesAction)
		assert.Equal(t, models.BindingActionInherit, b.LimitsAction)
		assert.Equal(t, 2026, b.CreatedAt.Year())
	case "bindings":
		list, ok := got.([]models.Binding)
		require.True(t, ok)
		require.Len(t, list, 1)
		assert.Equal(t, bindingPolicyID, list[0].PolicyID)
	case "effective":
		e, ok := got.(*models.EffectiveBindings)
		require.True(t, ok)
		require.Len(t, e.Policies, 1)
		p := e.Policies[0]
		assert.Equal(t, int64(3), p.PublishedRevision)
		require.NotNil(t, p.OrganizationID)
		assert.Equal(t, v46OrgID, *p.OrganizationID)
		assert.Equal(t, models.EffectiveSourceBinding, p.Rules.Source)
		assert.Equal(t, bindingID, p.Rules.BindingID)
		require.NotNil(t, p.Rules.BindingPosition)
		assert.Equal(t, int64(2), *p.Rules.BindingPosition)
		assert.Equal(t, models.EffectiveSourceFallback, p.Limits.Source)
		assert.Nil(t, p.Limits.BindingPosition)
	}
}

// TestBindingsFacade_ServerRefusal maps a taken position to the unified error
// with its status and code.
func TestBindingsFacade_ServerRefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"code":"0592","title":"Conflict","status":409}`))
	}))
	defer srv.Close()

	_, err := newBindingsFacade(newTestTracerClient(t, srv), false).Update(context.Background(), bindingID,
		models.NewUpdateBindingInput().WithPosition(1))

	var e *sdkerrors.Error
	require.ErrorAs(t, err, &e)
	assert.Equal(t, http.StatusConflict, e.StatusCode)
	assert.Equal(t, "0592", e.APICode)
}

// TestBindingsFacade_RefusesLocally pins the requests that never leave the SDK.
func TestBindingsFacade_RefusesLocally(t *testing.T) {
	var hits int

	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer srv.Close()

	f := newBindingsFacade(newTestTracerClient(t, srv), false)
	ctx := context.Background()

	var errs []error
	add := func(_ any, err error) { errs = append(errs, err) }

	add(f.Create(ctx, models.NewCreateBindingInput("", bindingPolicyID, "ENFORCE", "ENFORCE")))
	add(f.Create(ctx, nil))
	add(f.Update(ctx, bindingID, models.NewUpdateBindingInput()))
	add(f.Update(ctx, "", models.NewUpdateBindingInput().WithPosition(1)))
	add(f.Reorder(ctx, &models.ReorderBindingsInput{PolicyID: bindingPolicyID}))
	add(f.Get(ctx, ".."))
	add(f.GetEffective(ctx, models.EffectiveBindingsQuery{}))
	add(f.Create(ctx, models.NewCreateBindingInput(bindingLedgerID, bindingPolicyID, "ENFORCE", "ENFORCE").WithOrganizationID("  ")))
	add(f.GetEffective(ctx, models.EffectiveBindingsQuery{LedgerID: bindingLedgerID, OrganizationID: "  "}))
	require.ErrorContains(t, errs[len(errs)-1], "organizationID must not be blank")
	errs = append(errs, f.Delete(ctx, ""))

	for i, err := range errs {
		require.Error(t, err, "case %d", i)
	}

	assert.Zero(t, hits)
}

// TestBindingsFacade_WriteRetryAndKey proves create sends the context key and is
// retried with it on a retryable status, while delete is sent once and without a
// key: a resent delete that landed answers 404/0591.
func TestBindingsFacade_WriteRetryAndKey(t *testing.T) {
	ctx := sdkctx.WithIdempotencyKey(context.Background(), "caller-key")

	for name, tc := range map[string]struct {
		call     func(f *bindingsFacade) error
		wantHits int32
		wantKey  string
	}{
		"create": {call: func(f *bindingsFacade) error {
			_, err := f.Create(ctx, models.NewCreateBindingInput(bindingLedgerID, bindingPolicyID, "ENFORCE", "ENFORCE").WithScheme("PIX"))
			return err
		}, wantHits: 1 + tracerTestRetries, wantKey: "caller-key"},
		"delete": {call: func(f *bindingsFacade) error { return f.Delete(ctx, bindingID) }, wantHits: 1},
	} {
		t.Run(name, func(t *testing.T) {
			var (
				hits int32
				key  atomic.Value
			)

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				atomic.AddInt32(&hits, 1)
				key.Store(r.Header.Get(idempotencyHeader))
				w.WriteHeader(http.StatusBadGateway)
			}))
			defer srv.Close()

			require.Error(t, tc.call(newBindingsFacade(newRetryingTestTracerClient(t, srv), true)))
			require.Equal(t, tc.wantHits, atomic.LoadInt32(&hits))
			require.Equal(t, tc.wantKey, key.Load())
		})
	}

	assertRetryLayerActive(t, func(c *gentracer.ClientWithResponses) error {
		_, err := newBindingsFacade(c, false).Get(context.Background(), bindingID)

		return err
	})
}

// TestBindingsFacade_CreateSendsKeyAndTTL is IK-05: a create with a context key
// and TTL sends X-Idempotency and X-TTL, as the other Tracer creates do.
func TestBindingsFacade_CreateSendsKeyAndTTL(t *testing.T) {
	srv, get := idemTTLCaptureServer()
	defer srv.Close()

	ctx := sdkctx.WithIdempotencyTTL(sdkctx.WithIdempotencyKey(context.Background(), "k1"), 60)
	_, _ = newBindingsFacade(newTestTracerClient(t, srv), false).Create(ctx,
		models.NewCreateBindingInput(bindingLedgerID, bindingPolicyID, models.BindingActionEnforce, models.BindingActionInherit).WithScheme("PIX"))

	idem, ttl := get()
	assert.Equal(t, "k1", idem)
	assert.Equal(t, "60", ttl)
}
