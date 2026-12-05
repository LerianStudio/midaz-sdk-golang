// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/gentracer"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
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
	`{"policyId":"` + bindingPolicyID + `","policyName":"cards","publishedRevision":3,` +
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
					models.BindingActionEnforce, models.BindingActionInherit).WithScheme("PIX").WithPosition(2))
			},
			wantMethod: http.MethodPost, wantPath: "/v1/bindings",
			wantBody: `{"ledgerId":"` + bindingLedgerID + `","policyId":"` + bindingPolicyID + `","position":2,` +
				`"selector":{"scheme":"PIX"},"rulesAction":"ENFORCE","limitsAction":"INHERIT"}`,
			want: "binding",
		},
		{
			name: "create without position or scheme", status: http.StatusCreated, response: bindingBody,
			call: func(f *bindingsFacade) (any, error) {
				return f.Create(context.Background(), models.NewCreateBindingInput(bindingLedgerID, bindingPolicyID,
					models.BindingActionOff, models.BindingActionAudit))
			},
			wantMethod: http.MethodPost, wantPath: "/v1/bindings",
			wantBody: `{"ledgerId":"` + bindingLedgerID + `","policyId":"` + bindingPolicyID + `",` +
				`"selector":{},"rulesAction":"OFF","limitsAction":"AUDIT"}`,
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
					LedgerID: bindingLedgerID, FallbackMode: models.BindingFallbackEnforce, Scheme: "pix"})
			},
			wantMethod: http.MethodGet, wantPath: "/v1/bindings/effective",
			wantQuery: "fallback_mode=ENFORCE&ledger_id=" + bindingLedgerID + "&scheme=pix", want: "effective",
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
		assert.Equal(t, models.BindingSelector{Scheme: "PIX"}, b.Selector)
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
		assert.Equal(t, models.EffectiveSourceBinding, p.Rules.Source)
		assert.Equal(t, bindingID, p.Rules.BindingID)
		require.NotNil(t, p.Rules.BindingPosition)
		assert.Equal(t, int64(2), *p.Rules.BindingPosition)
		assert.Equal(t, models.EffectiveSourceFallback, p.Limits.Source)
		assert.Nil(t, p.Limits.BindingPosition)
	}
}

// TestBindingsFacade_ListBodies pins that a null items list is a nil
// slice, and that a body carrying no envelope at all is refused.
func TestBindingsFacade_ListBodies(t *testing.T) {
	for _, tc := range []struct {
		body    string
		wantErr bool
	}{{`{"items":null}`, false}, {`{}`, true}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(tc.body))
		}))

		got, err := newBindingsFacade(newTestTracerClient(t, srv), false).List(context.Background(), models.BindingsListOpts{LedgerID: bindingLedgerID})
		srv.Close()

		if tc.wantErr {
			require.Error(t, err, tc.body)
			assert.True(t, sdkerrors.IsResponseDecodeError(err))

			continue
		}

		require.NoError(t, err)
		assert.Nil(t, got)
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
	add(f.Create(ctx, models.NewCreateBindingInput(bindingLedgerID, bindingPolicyID, "ENFORCE", "STRICT")))
	add(f.Create(ctx, nil))
	add(f.Update(ctx, bindingID, models.NewUpdateBindingInput()))
	add(f.Update(ctx, bindingID, models.NewUpdateBindingInput().WithRulesAction("nope")))
	add(f.Update(ctx, "", models.NewUpdateBindingInput().WithPosition(1)))
	add(f.Reorder(ctx, &models.ReorderBindingsInput{LedgerID: bindingLedgerID, PolicyID: bindingPolicyID}))
	add(f.Get(ctx, ".."))
	add(f.GetEffective(ctx, models.EffectiveBindingsQuery{}))
	errs = append(errs, f.Delete(ctx, ""))

	for i, err := range errs {
		require.Error(t, err, "case %d", i)
	}

	assert.Zero(t, hits)
}

// TestBindingsFacade_RetryEligibility pins that a keyless create is sent once
// on a 503 (the Tracer deduplicates none), a keyed one is retried, and a read is
// retried.
func TestBindingsFacade_RetryEligibility(t *testing.T) {
	problem := `{"code":"TRACER-0503","title":"Service Unavailable","status":503}`
	create := func(gate bool) func(*gentracer.ClientWithResponses) error {
		return func(c *gentracer.ClientWithResponses) error {
			_, err := newBindingsFacade(c, gate).Create(context.Background(),
				models.NewCreateBindingInput(bindingLedgerID, bindingPolicyID, "ENFORCE", "ENFORCE"))

			return err
		}
	}

	hits, err := countTracerRequests(t, http.StatusServiceUnavailable, "application/problem+json", problem, create(false))
	require.Error(t, err)
	assert.Equal(t, 1, hits, "keyless create")

	hits, err = countTracerRequests(t, http.StatusServiceUnavailable, "application/problem+json", problem, create(true))
	require.Error(t, err)
	assert.Equal(t, 1+tracerTestRetries, hits, "keyed create")

	assertRetryLayerActive(t, func(c *gentracer.ClientWithResponses) error {
		_, err := newBindingsFacade(c, false).Get(context.Background(), bindingID)

		return err
	})
}
