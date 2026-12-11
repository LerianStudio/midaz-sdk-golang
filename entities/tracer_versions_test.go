// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/gentracer"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

type seenRequest struct{ method, path, query, body string }

func versionServer(t *testing.T, seen *seenRequest, status int, response string) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*seen = seenRequest{r.Method, r.URL.Path, r.URL.RawQuery, string(b)}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(srv.Close)

	return srv
}

const publishedBody = `{"id":"x","version":3,"policyRevisions":[{"policyId":"p-1","revision":7}]}`

func TestRulesFacade_Publish(t *testing.T) {
	var seen seenRequest
	f := newTestRulesFacade(t, versionServer(t, &seen, http.StatusOK, publishedBody))

	got, err := f.Publish(context.Background(), ruleID, &models.PublishVersionOpts{DraftVersion: 3})
	require.NoError(t, err)

	assert.Equal(t, seenRequest{http.MethodPost, "/v1/rules/" + ruleID + "/publish", "draftVersion=3", ""}, seen)
	assert.Equal(t, &models.PublishedVersion{
		ID: "x", Version: 3,
		PolicyRevisions: []models.PolicyRevisionRef{{PolicyID: "p-1", Revision: 7}},
	}, got)
}

// A publish sends the context key and is retried with it: the Tracer answers the
// resend with the first outcome instead of adding a revision.
func TestPublish_RetriesWithIdempotencyKey(t *testing.T) {
	for name, publish := range map[string]func(c *gentracer.ClientWithResponses, ctx context.Context) error{
		"rules": func(c *gentracer.ClientWithResponses, ctx context.Context) error {
			_, err := newRulesFacade(c, true).Publish(ctx, ruleID, &models.PublishVersionOpts{DraftVersion: 1})
			return err
		},
		"limits": func(c *gentracer.ClientWithResponses, ctx context.Context) error {
			_, err := newLimitsFacade(c, true).Publish(ctx, ruleID, &models.PublishVersionOpts{DraftVersion: 1})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			var keys sync.Map
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				keys.Store(calls.Add(1), r.Header.Get("X-Idempotency"))
				w.WriteHeader(http.StatusBadGateway)
			}))
			t.Cleanup(srv.Close)

			ctx := sdkctx.WithIdempotencyKey(context.Background(), "ctx-key")

			require.Error(t, publish(newRetryingTestTracerClient(t, srv), ctx))
			assert.EqualValues(t, 1+tracerTestRetries, calls.Load())
			keys.Range(func(_, key any) bool {
				assert.Equal(t, "ctx-key", key)
				return true
			})
		})
	}
}

// An edit built on a version is sent once: the resend of one that already landed
// would answer 0603 for a write that happened. An edit without one still retries.
func TestUpdate_DraftVersionSendsOnceWithoutIdempotencyKey(t *testing.T) {
	for _, tt := range []struct {
		name         string
		draftVersion int64
		wantCalls    int
		wantKey      bool
	}{
		{"with draft version", 4, 1, false},
		{"without draft version", 0, 1 + tracerTestRetries, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var calls int
			var key string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				key = r.Header.Get("X-Idempotency")
				w.WriteHeader(http.StatusBadGateway)
			}))
			t.Cleanup(srv.Close)

			in := models.NewUpdateRuleInput().WithExpression("true")
			in.DraftVersion = tt.draftVersion

			_, err := newRulesFacade(newRetryingTestTracerClient(t, srv), true).Update(context.Background(), ruleID, in)
			require.Error(t, err)
			assert.Equal(t, tt.wantCalls, calls)
			assert.Equal(t, tt.wantKey, key != "")
		})
	}
}

func TestRulesFacade_PublishConflict(t *testing.T) {
	var seen seenRequest
	f := newTestRulesFacade(t, versionServer(t, &seen, http.StatusConflict,
		`{"code":"0603","title":"Conflict","status":409,"detail":"draft changed"}`))

	_, err := f.Publish(context.Background(), ruleID, &models.PublishVersionOpts{DraftVersion: 2})
	require.Error(t, err)
	assert.Equal(t, http.StatusConflict, sdkerrors.GetStatusCode(err))

	var apiErr *sdkerrors.Error
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, "0603", apiErr.APICode)
}

func TestRulesFacade_ListVersions(t *testing.T) {
	var seen seenRequest
	f := newTestRulesFacade(t, versionServer(t, &seen, http.StatusOK, `{"items":[
		{"ruleId":"`+ruleID+`","version":2,"expression":"transaction.amount > 5","action":"REVIEW",
		 "scopes":[{"scheme":"PIX"}],"createdBy":"user:abc","createdAt":"2026-01-02T00:00:00Z"},
		{"ruleId":"`+ruleID+`","version":1,"expression":"true","action":"ALLOW","scopes":[],
		 "createdBy":"system","createdAt":"2026-01-01T00:00:00Z"}]}`))

	got, err := f.ListVersions(context.Background(), ruleID)
	require.NoError(t, err)

	assert.Equal(t, seenRequest{http.MethodGet, "/v1/rules/" + ruleID + "/versions", "", ""}, seen)
	require.Len(t, got, 2)
	assert.Equal(t, int64(2), got[0].Version)
	assert.Equal(t, "REVIEW", got[0].Action)
	assert.Equal(t, "user:abc", got[0].CreatedBy)
	require.Len(t, got[0].Scopes, 1)
	assert.Equal(t, "PIX", *got[0].Scopes[0].Scheme)
	assert.Empty(t, got[1].Scopes)
}

func TestRulesFacade_UpdateDraft(t *testing.T) {
	tests := []struct {
		name      string
		input     *models.UpdateRuleInput
		wantQuery string
	}{
		{"applies at once by default", models.NewUpdateRuleInput().WithAction("DENY"), ""},
		{"draft", models.NewUpdateRuleInput().WithAction("DENY").AsDraft(), "draft=true"},
		{"draft built on a version", &models.UpdateRuleInput{Action: strPtr("DENY"), Draft: true, DraftVersion: 4}, "draft=true&draftVersion=4"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var seen seenRequest
			f := newTestRulesFacade(t, versionServer(t, &seen, http.StatusOK,
				`{"ruleId":"`+ruleID+`","name":"r","expression":"true","action":"DENY","status":"ACTIVE","currentVersion":1,"draftVersion":2,`+
					`"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"}`))

			rule, err := f.Update(context.Background(), ruleID, tt.input)
			require.NoError(t, err)

			assert.Equal(t, seenRequest{http.MethodPatch, "/v1/rules/" + ruleID, tt.wantQuery, `{"action":"DENY"}`}, seen)
			assert.Equal(t, int64(1), *rule.CurrentVersion)
			assert.Equal(t, int64(2), *rule.DraftVersion)
		})
	}
}

func TestLimitsFacade_Publish(t *testing.T) {
	var seen seenRequest
	f := newTestLimitsFacade(t, versionServer(t, &seen, http.StatusOK, publishedBody))

	got, err := f.Publish(context.Background(), limitID, &models.PublishVersionOpts{DraftVersion: 5})
	require.NoError(t, err)

	assert.Equal(t, seenRequest{http.MethodPost, "/v1/limits/" + limitID + "/publish", "draftVersion=5", ""}, seen)
	assert.Equal(t, int64(3), got.Version)
	assert.Equal(t, []models.PolicyRevisionRef{{PolicyID: "p-1", Revision: 7}}, got.PolicyRevisions)
}

func TestLimitsFacade_ListVersions(t *testing.T) {
	var seen seenRequest
	f := newTestLimitsFacade(t, versionServer(t, &seen, http.StatusOK, `{"items":[
		{"limitId":"`+limitID+`","version":2,"limitType":"DAILY","maxAmount":"`+moneyPrecise+`","asset":"USD",
		 "scopes":[{"scheme":"PIX"}],"activeTimeStart":"08:00","activeTimeEnd":"18:00","resetTime":"09:00",
		 "createdBy":"api_key:ops","createdAt":"2026-01-02T00:00:00Z"}]}`))

	got, err := f.ListVersions(context.Background(), limitID)
	require.NoError(t, err)

	assert.Equal(t, seenRequest{http.MethodGet, "/v1/limits/" + limitID + "/versions", "", ""}, seen)
	require.Len(t, got, 1)
	assert.Equal(t, moneyPrecise, got[0].MaxAmount.String())
	assert.Equal(t, "08:00", *got[0].ActiveTimeStart)
	assert.Equal(t, "09:00", *got[0].ResetTime)
	assert.Nil(t, got[0].CustomStartDate)
}

func TestLimitsFacade_UpdateDraft(t *testing.T) {
	var seen seenRequest
	resp := strings.TrimSuffix(limitJSON(limitID, "ACTIVE", "10"), "}") + `,"currentVersion":2,"draftVersion":3}`
	f := newTestLimitsFacade(t, versionServer(t, &seen, http.StatusOK, resp))

	got, err := f.Update(context.Background(), limitID, models.NewUpdateLimitInput().WithName("n").AsDraft())
	require.NoError(t, err)
	require.NotNil(t, got.CurrentVersion)
	require.NotNil(t, got.DraftVersion)
	assert.Equal(t, int64(2), *got.CurrentVersion)
	assert.Equal(t, int64(3), *got.DraftVersion)
	assert.Equal(t, seenRequest{http.MethodPatch, "/v1/limits/" + limitID, "draft=true", `{"name":"n"}`}, seen)
}

func TestLimitsFacade_UpdateDraftBuiltOnVersion(t *testing.T) {
	var seen seenRequest
	f := newTestLimitsFacade(t, versionServer(t, &seen, http.StatusOK, limitJSON(limitID, "ACTIVE", "10")))

	in := models.NewUpdateLimitInput().WithName("n").AsDraft()
	in.DraftVersion = 2

	_, err := f.Update(context.Background(), limitID, in)
	require.NoError(t, err)
	assert.Equal(t, "draft=true&draftVersion=2", seen.query)
}

func TestPublish_RequiresDraftVersion(t *testing.T) {
	var seen seenRequest
	srv := versionServer(t, &seen, http.StatusOK, publishedBody)
	rules, limits := newTestRulesFacade(t, srv), newTestLimitsFacade(t, srv)

	for name, opts := range map[string]*models.PublishVersionOpts{"nil": nil, "zero": {}, "negative": {DraftVersion: -1}} {
		t.Run(name, func(t *testing.T) {
			_, err := rules.Publish(context.Background(), ruleID, opts)
			require.True(t, sdkerrors.IsValidationError(err))
			_, err = limits.Publish(context.Background(), limitID, opts)
			require.True(t, sdkerrors.IsValidationError(err))
			assert.Equal(t, seenRequest{}, seen)
		})
	}
}

func TestVersionCalls_RequireID(t *testing.T) {
	var seen seenRequest
	srv := versionServer(t, &seen, http.StatusOK, `{}`)
	rules, limits := newTestRulesFacade(t, srv), newTestLimitsFacade(t, srv)

	_, err := limits.ListVersions(context.Background(), " ")
	require.Error(t, err)
	_, err = rules.ListVersions(context.Background(), "")
	require.Error(t, err)
	assert.Empty(t, seen.path)
}
