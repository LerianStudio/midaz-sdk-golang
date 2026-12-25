// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

const (
	policyID    = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	policyRule2 = "cccccccc-cccc-cccc-cccc-cccccccccccc"

	policyBody = `{"policyId":"` + policyID + `","name":"antifraude","description":"d","publishedRevision":2,` +
		`"createdAt":"2026-12-01T10:00:00Z","updatedAt":"2026-12-02T10:00:00Z","organizationId":"` + v46OrgID + `"}`
	workingSetBody = `{"policyId":"` + policyID + `","workingRevision":4,"ruleIds":["` + ruleID + `","` + policyRule2 + `"],"limitIds":null}`
	revisionBody   = `{"policyId":"` + policyID + `","revision":3,"publishedBy":"api_key:ops","publishedAt":"2026-12-03T10:00:00Z","revertedFrom":1,` +
		`"rules":[{"ruleId":"` + ruleID + `","version":4,"position":1}],"limits":[{"limitId":"` + policyRule2 + `","version":2}]}`
	revisionSummary = `{"policyId":"` + policyID + `","revision":1,"publishedBy":"system","publishedAt":"2026-12-01T10:00:00Z"}`
)

type policySeenRequest struct {
	method, path, query, body string
}

// policyServer answers every request with status and body and records each one.
func policyServer(t *testing.T, status int, body string) (*httptest.Server, func() []policySeenRequest) {
	t.Helper()

	var (
		mu   sync.Mutex
		seen []policySeenRequest
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)

		mu.Lock()
		seen = append(seen, policySeenRequest{r.Method, r.URL.Path, r.URL.RawQuery, string(raw)})
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	return srv, func() []policySeenRequest {
		mu.Lock()
		defer mu.Unlock()

		return append([]policySeenRequest(nil), seen...)
	}
}

func newTestPoliciesFacade(t *testing.T, srv *httptest.Server) *policiesFacade {
	t.Helper()

	return newPoliciesFacade(newTestTracerClient(t, srv), true)
}

// TestPoliciesFacade_Wire pins the exact method, path and JSON body of every
// policy route and the decoding of its realistic response.
func TestPoliciesFacade_Wire(t *testing.T) {
	ctx := context.Background()
	desc := "new"
	name := "renamed"
	orgID := v46OrgID

	cases := []struct {
		name   string
		status int
		resp   string
		want   policySeenRequest
		call   func(f *policiesFacade) (any, error)
		check  func(t *testing.T, got any)
	}{
		{
			name: "create", status: 201, resp: policyBody,
			want: policySeenRequest{http.MethodPost, "/v1/policies", "", `{"name":"antifraude","description":"d","organizationId":"` + v46OrgID + `"}`},
			call: func(f *policiesFacade) (any, error) {
				return f.Create(ctx, &models.CreatePolicyInput{Name: "antifraude", Description: "d", OrganizationID: &orgID})
			},
			check: func(t *testing.T, got any) {
				t.Helper()
				p := got.(*models.Policy)
				require.Equal(t, policyID, p.ID)
				require.Equal(t, int64(2), *p.PublishedRevision)
				require.Equal(t, 2026, p.UpdatedAt.Year())
				require.Equal(t, v46OrgID, *p.OrganizationID)
			},
		},
		{
			name: "create without description", status: 201, resp: policyBody,
			want: policySeenRequest{http.MethodPost, "/v1/policies", "", `{"name":"antifraude"}`},
			call: func(f *policiesFacade) (any, error) {
				return f.Create(ctx, &models.CreatePolicyInput{Name: "antifraude"})
			},
		},
		{
			name: "get", status: 200,
			resp: `{"policyId":"` + policyID + `","name":"antifraude","createdAt":"2026-12-01T10:00:00Z","updatedAt":"2026-12-01T10:00:00Z","workingSet":` + workingSetBody + `}`,
			want: policySeenRequest{http.MethodGet, "/v1/policies/" + policyID, "", ""},
			call: func(f *policiesFacade) (any, error) { return f.Get(ctx, policyID) },
			check: func(t *testing.T, got any) {
				t.Helper()
				d := got.(*models.PolicyDetail)
				require.Equal(t, "antifraude", d.Name)
				require.Nil(t, d.PublishedRevision)
				require.Equal(t, []string{ruleID, policyRule2}, d.WorkingSet.RuleIDs)
				require.Nil(t, d.WorkingSet.LimitIDs)
				require.Equal(t, int64(4), d.WorkingSet.WorkingRevision)
			},
		},
		{
			name: "list", status: 200, resp: `{"items":[` + policyBody + `]}`,
			want: policySeenRequest{http.MethodGet, "/v1/policies", "", ""},
			call: func(f *policiesFacade) (any, error) { return f.List(ctx) },
			check: func(t *testing.T, got any) {
				t.Helper()
				require.Len(t, got.([]models.Policy), 1)
				require.Equal(t, policyID, got.([]models.Policy)[0].ID)
			},
		},
		{
			name: "update", status: 200, resp: policyBody,
			want: policySeenRequest{http.MethodPatch, "/v1/policies/" + policyID, "", `{"name":"renamed","description":"new"}`},
			call: func(f *policiesFacade) (any, error) {
				return f.Update(ctx, policyID, &models.UpdatePolicyInput{Name: &name, Description: &desc})
			},
		},
		{
			name: "delete", status: 204, resp: "",
			want: policySeenRequest{http.MethodDelete, "/v1/policies/" + policyID, "", ""},
			call: func(f *policiesFacade) (any, error) { return nil, f.Delete(ctx, policyID) },
		},
		{
			name: "set rules", status: 200, resp: workingSetBody,
			want: policySeenRequest{http.MethodPut, "/v1/policies/" + policyID + "/rules", "workingRevision=4", `{"ruleIds":["` + ruleID + `","` + policyRule2 + `"]}`},
			call: func(f *policiesFacade) (any, error) {
				return f.SetRules(ctx, policyID, 4, []string{ruleID, policyRule2})
			},
			check: func(t *testing.T, got any) {
				t.Helper()
				require.Equal(t, []string{ruleID, policyRule2}, got.(*models.PolicyWorkingSet).RuleIDs)
				require.Equal(t, int64(4), got.(*models.PolicyWorkingSet).WorkingRevision)
			},
		},
		{
			name: "set rules empty clears", status: 200, resp: workingSetBody,
			want: policySeenRequest{http.MethodPut, "/v1/policies/" + policyID + "/rules", "workingRevision=4", `{"ruleIds":[]}`},
			call: func(f *policiesFacade) (any, error) { return f.SetRules(ctx, policyID, 4, []string{}) },
		},
		{
			name: "set limits", status: 200, resp: workingSetBody,
			want: policySeenRequest{http.MethodPut, "/v1/policies/" + policyID + "/limits", "workingRevision=4", `{"limitIds":["` + policyRule2 + `"]}`},
			call: func(f *policiesFacade) (any, error) { return f.SetLimits(ctx, policyID, 4, []string{policyRule2}) },
		},
		{
			name: "set limits empty clears", status: 200, resp: workingSetBody,
			want: policySeenRequest{http.MethodPut, "/v1/policies/" + policyID + "/limits", "workingRevision=4", `{"limitIds":[]}`},
			call: func(f *policiesFacade) (any, error) { return f.SetLimits(ctx, policyID, 4, []string{}) },
		},
		{
			name: "publish", status: 201, resp: revisionBody,
			want: policySeenRequest{http.MethodPost, "/v1/policies/" + policyID + "/publish", "workingRevision=4", ""},
			call: func(f *policiesFacade) (any, error) { return f.Publish(ctx, policyID, 4) },
			check: func(t *testing.T, got any) {
				t.Helper()
				r := got.(*models.PolicyRevision)
				require.Equal(t, int64(3), r.Revision)
				require.Equal(t, "api_key:ops", r.PublishedBy)
				require.Equal(t, int64(1), *r.RevertedFrom)
				require.Equal(t, []models.PinnedRule{{RuleID: ruleID, Version: 4, Position: 1}}, r.Rules)
				require.Equal(t, []models.PinnedLimit{{LimitID: policyRule2, Version: 2}}, r.Limits)
			},
		},
		{
			name: "revert", status: 201, resp: revisionBody,
			want: policySeenRequest{http.MethodPost, "/v1/policies/" + policyID + "/revert", "", `{"revision":1}`},
			call: func(f *policiesFacade) (any, error) { return f.Revert(ctx, policyID, 1) },
		},
		{
			name: "list revisions", status: 200, resp: `{"items":[` + revisionSummary + `]}`,
			want: policySeenRequest{http.MethodGet, "/v1/policies/" + policyID + "/revisions", "", ""},
			call: func(f *policiesFacade) (any, error) { return f.ListRevisions(ctx, policyID) },
			check: func(t *testing.T, got any) {
				t.Helper()
				s := got.([]models.PolicyRevisionSummary)
				require.Len(t, s, 1)
				require.Nil(t, s[0].RevertedFrom)
				require.Equal(t, "system", s[0].PublishedBy)
			},
		},
		{
			name: "get revision", status: 200, resp: revisionBody,
			want: policySeenRequest{http.MethodGet, "/v1/policies/" + policyID + "/revisions/3", "", ""},
			call: func(f *policiesFacade) (any, error) { return f.GetRevision(ctx, policyID, 3) },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, seen := policyServer(t, tc.status, tc.resp)

			got, err := tc.call(newTestPoliciesFacade(t, srv))
			require.NoError(t, err)

			require.Equal(t, []policySeenRequest{tc.want}, seen())

			if tc.check != nil {
				tc.check(t, got)
			}
		})
	}
}

// TestPoliciesFacade_LocalRefusals pins what is refused before any request.
func TestPoliciesFacade_LocalRefusals(t *testing.T) {
	ctx := context.Background()
	empty := ""

	cases := map[string]func(f *policiesFacade) error{
		"create without name": func(f *policiesFacade) error {
			_, err := f.Create(ctx, &models.CreatePolicyInput{Name: " "})
			return err
		},
		"create with a blank organization": func(f *policiesFacade) error {
			blank := " "
			_, err := f.Create(ctx, &models.CreatePolicyInput{Name: "antifraude", OrganizationID: &blank})

			return err
		},
		"create nil input": func(f *policiesFacade) error { _, err := f.Create(ctx, nil); return err },
		"update empty": func(f *policiesFacade) error {
			_, err := f.Update(ctx, policyID, &models.UpdatePolicyInput{})
			return err
		},
		"update blank name": func(f *policiesFacade) error {
			_, err := f.Update(ctx, policyID, &models.UpdatePolicyInput{Name: &empty})
			return err
		},
		"publish revision zero":        func(f *policiesFacade) error { _, err := f.Publish(ctx, policyID, 0); return err },
		"set rules revision zero":      func(f *policiesFacade) error { _, err := f.SetRules(ctx, policyID, 0, []string{}); return err },
		"set limits negative revision": func(f *policiesFacade) error { _, err := f.SetLimits(ctx, policyID, -1, []string{}); return err },
		"get without id":               func(f *policiesFacade) error { _, err := f.Get(ctx, ""); return err },
		"delete without id":            func(f *policiesFacade) error { return f.Delete(ctx, "") },
		"publish without id":           func(f *policiesFacade) error { _, err := f.Publish(ctx, "", 1); return err },
		"set rules without id":         func(f *policiesFacade) error { _, err := f.SetRules(ctx, "", 1, nil); return err },
		"list revisions no id":         func(f *policiesFacade) error { _, err := f.ListRevisions(ctx, ""); return err },
		"set limits without id":        func(f *policiesFacade) error { _, err := f.SetLimits(ctx, "", 1, nil); return err },
	}

	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			srv, seen := policyServer(t, 200, "{}")

			require.Error(t, call(newTestPoliciesFacade(t, srv)))
			require.Empty(t, seen(), "nothing may reach the server")
		})
	}
}

// TestPoliciesFacade_ServerRefusal maps an RFC 9457 refusal to *errors.Error
// with the server status and code, and a 2xx with no resource to a decode error.
func TestPoliciesFacade_ServerRefusal(t *testing.T) {
	srv, _ := policyServer(t, http.StatusUnprocessableEntity, `{"type":"about:blank","title":"x","status":422,"code":"0594","detail":"d"}`)

	_, err := newTestPoliciesFacade(t, srv).Publish(context.Background(), policyID, 4)
	require.Error(t, err)

	var sdkErr *sdkerrors.Error
	require.ErrorAs(t, err, &sdkErr)
	require.Equal(t, 422, sdkErr.StatusCode)
	require.Equal(t, "0594", sdkErr.APICode)

	srv, _ = policyServer(t, 200, "{}")

	_, err = newTestPoliciesFacade(t, srv).List(context.Background())
	require.True(t, sdkerrors.IsResponseDecodeError(err), "a list with no items key is not an empty list")
}

// TestPoliciesFacade_WriteRetryAndKey proves create, publish and revert send the
// context key and are retried with it on a retryable status, while delete is sent
// once and without a key: a resent delete that landed answers 404/0604.
func TestPoliciesFacade_WriteRetryAndKey(t *testing.T) {
	ctx := sdkctx.WithIdempotencyKey(context.Background(), "caller-key")

	for name, tc := range map[string]struct {
		call     func(f *policiesFacade) error
		wantHits int32
		wantKey  string
	}{
		"create": {call: func(f *policiesFacade) error {
			_, err := f.Create(ctx, &models.CreatePolicyInput{Name: "antifraude"})
			return err
		}, wantHits: 1 + tracerTestRetries, wantKey: "caller-key"},
		"delete": {call: func(f *policiesFacade) error { return f.Delete(ctx, policyID) }, wantHits: 1},
		"publish": {call: func(f *policiesFacade) error {
			_, err := f.Publish(ctx, policyID, 4)
			return err
		}, wantHits: 1 + tracerTestRetries, wantKey: "caller-key"},
		"revert": {call: func(f *policiesFacade) error {
			_, err := f.Revert(ctx, policyID, 1)
			return err
		}, wantHits: 1 + tracerTestRetries, wantKey: "caller-key"},
	} {
		t.Run(name, func(t *testing.T) {
			var (
				hits int32
				key  atomic.Value
			)

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				atomic.AddInt32(&hits, 1)
				key.Store(r.Header.Get(idempotencyHeader))
				w.WriteHeader(http.StatusServiceUnavailable)
			}))
			defer srv.Close()

			require.Error(t, tc.call(newPoliciesFacade(newRetryingTestTracerClient(t, srv), true)))
			require.Equal(t, tc.wantHits, atomic.LoadInt32(&hits))
			require.Equal(t, tc.wantKey, key.Load())
		})
	}
}

// TestPoliciesFacade_PublishRefusedLocallyWithKey is IK-06: a publish with an
// empty id or a working revision below 1 is a validation error and sends nothing,
// even with a context key and the gate on.
func TestPoliciesFacade_PublishRefusedLocallyWithKey(t *testing.T) {
	ctx := sdkctx.WithIdempotencyKey(context.Background(), "k1")

	for name, tc := range map[string]struct {
		id       string
		revision int64
	}{
		"empty id":      {id: "", revision: 1},
		"revision zero": {id: policyID, revision: 0},
	} {
		t.Run(name, func(t *testing.T) {
			var hits atomic.Int32

			srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
			defer srv.Close()

			_, err := newPoliciesFacade(newTestTracerClient(t, srv), true).Publish(ctx, tc.id, tc.revision)
			require.True(t, sdkerrors.IsValidationError(err), "err = %v, want a validation error", err)
			require.Zero(t, hits.Load())
		})
	}
}
