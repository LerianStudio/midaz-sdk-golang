// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package midaz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/auth"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

const (
	refreshTokenPath = "/v1/login/oauth/access_token"
	refreshTokenBody = `{"accessToken":"fixture-initial-token","expiresIn":3600}` // #nosec G101 -- synthetic token fixture
	resourceProblem  = `{"status":401,"code":"UNAUTHORIZED","detail":"resource refused"}`
	resourceRequest  = "fixture-request-id"
)

type refreshFacadeCall func(context.Context, *Client) error

func refreshAccount(ctx context.Context, c *Client) error {
	_, err := c.V2.Accounts.Get(ctx, transportTestOrgID, transportTestLedgerID, transportTestOrgID)
	return err
}

func refreshWrite(ctx context.Context, c *Client) error {
	_, err := c.V2.Transactions.CreateDirect(ctx, transportTestOrgID, transportTestLedgerID, facadeTransportInput())
	return err
}

func refreshTestAccessManager(address string) AccessManager {
	return AccessManager{
		Address: address,
		CredentialSource: CredentialSourceFunc(func(context.Context) (string, string, error) {
			return "fixture-client", "fixture-oauth-secret", nil
		}),
	}
}

func refreshFacadeServer(t *testing.T, token, resource http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == refreshTokenPath {
			token(w, r)
			return
		}
		resource(w, r)
	}))
	t.Cleanup(server.Close)
	return server
}

func writeRefreshTestResponse(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func requireRefreshCause(t *testing.T, err error, status int) string {
	t.Helper()
	cause, ok := sdkerrors.TokenRefreshCause(err)
	require.True(t, ok, "no diagnostic on %v", err)
	assert.True(t, auth.IsAccessManagerTokenFetchError(cause))
	var token *auth.AccessManagerTokenRequestError
	require.ErrorAs(t, cause, &token)
	assert.Equal(t, status, token.StatusCode())
	return cause.Error()
}

func requireNoRefreshCause(t *testing.T, err error) {
	t.Helper()
	cause, ok := sdkerrors.TokenRefreshCause(err)
	assert.False(t, ok)
	assert.NoError(t, cause)
}

func requireSameFacadeError(t *testing.T, baseline, err error) {
	t.Helper()
	var want, got *sdkerrors.Error
	require.Equal(t, reflect.TypeFor[*sdkerrors.Error](), reflect.TypeOf(baseline))
	require.Equal(t, reflect.TypeFor[*sdkerrors.Error](), reflect.TypeOf(err))
	require.ErrorAs(t, baseline, &want)
	require.ErrorAs(t, err, &got)
	assert.Equal(t, want.Message, got.Message)
	assert.Equal(t, want.Code, got.Code)
	assert.Equal(t, want.Category, got.Category)
	assert.Equal(t, want.RequestID, got.RequestID)
	assert.Equal(t, want.Err, got.Err)
	assert.Equal(t, want.Error(), got.Error())
	assert.Equal(t, fmt.Sprintf("%+v", want), fmt.Sprintf("%+v", got))
	wantHTTP, wantHasHTTP := sdkerrors.ActualHTTPStatus(baseline)
	gotHTTP, gotHasHTTP := sdkerrors.ActualHTTPStatus(err)
	assert.Equal(t, wantHTTP, gotHTTP)
	assert.Equal(t, wantHasHTTP, gotHasHTTP)
	assert.Equal(t, sdkerrors.IsAuthenticationError(baseline), sdkerrors.IsAuthenticationError(err))
	assert.Equal(t, sdkerrors.IsNotFoundError(baseline), sdkerrors.IsNotFoundError(err))
	assert.Equal(t, errors.Unwrap(baseline), errors.Unwrap(err))
	var token *auth.AccessManagerTokenRequestError
	require.NotErrorAs(t, err, &token)
	require.NotErrorIs(t, err, auth.ErrAccessManagerTokenFetch)
	options := &retry.Options{RetryableHTTPCodes: []int{http.StatusServiceUnavailable}}
	assert.Equal(t, retry.IsRetryableError(baseline, options), retry.IsRetryableError(err, options))
	wantJSON, jsonErr := json.Marshal(baseline)
	require.NoError(t, jsonErr)
	gotJSON, jsonErr := json.Marshal(err)
	require.NoError(t, jsonErr)
	assert.True(t, bytes.Equal(wantJSON, gotJSON), "got JSON %s, want %s", gotJSON, wantJSON)
}

func TestFacadeTokenRefreshCauseAcrossResponseMappers(t *testing.T) {
	cases := []struct {
		name   string
		status int
		call   refreshFacadeCall
	}{
		{"ledger v1 one", http.StatusNotFound, func(ctx context.Context, c *Client) error {
			_, err := c.V1.Organizations.Get(ctx, transportTestOrgID)
			return err
		}},
		{"ledger v2 one", http.StatusNotFound, refreshAccount},
		{"ledger v2 list", http.StatusForbidden, func(ctx context.Context, c *Client) error {
			_, err := c.V2.Accounts.List(ctx, transportTestOrgID, transportTestLedgerID, models.AccountsListOpts{})
			return err
		}},
		{"ledger v1 slice", http.StatusForbidden, func(ctx context.Context, c *Client) error {
			_, err := c.V1.Accounts.BalancesAtTimestamp(ctx, transportTestOrgID, transportTestLedgerID, transportTestOrgID, "2026-12-10T03:04:05Z")
			return err
		}},
		{"ledger v2 delete", http.StatusForbidden, func(ctx context.Context, c *Client) error {
			return c.V2.Organizations.Delete(ctx, transportTestOrgID)
		}},
		{"ledger v1 cancel", http.StatusForbidden, func(ctx context.Context, c *Client) error {
			_, err := c.V1.Transactions.Cancel(ctx, transportTestOrgID, transportTestLedgerID, transportTestOrgID)
			return err
		}},
		{"ledger v2 cancel", http.StatusForbidden, func(ctx context.Context, c *Client) error {
			_, err := c.V2.Transactions.Cancel(ctx, transportTestOrgID, transportTestLedgerID, transportTestOrgID)
			return err
		}},
		{"ledger v2 head", http.StatusForbidden, func(ctx context.Context, c *Client) error {
			_, err := c.V2.Organizations.Count(ctx)
			return err
		}},
		{"tracer rule delete", http.StatusForbidden, func(ctx context.Context, c *Client) error {
			return c.Rules.Delete(ctx, transportTestOrgID)
		}},
		{"tracer limit delete", http.StatusNotFound, func(ctx context.Context, c *Client) error {
			return c.Limits.Delete(ctx, transportTestOrgID)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			const tokenBody = "synthetic-response-body-kept-private"
			var tokens, resources atomic.Int32
			srv := refreshFacadeServer(t, func(w http.ResponseWriter, _ *http.Request) {
				if tokens.Add(1) == 1 {
					writeRefreshTestResponse(w, http.StatusOK, refreshTokenBody)
					return
				}
				writeRefreshTestResponse(w, tc.status, tokenBody)
			}, func(w http.ResponseWriter, r *http.Request) {
				resources.Add(1)
				w.Header().Set("X-Request-ID", resourceRequest)
				if r.Method == http.MethodHead {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				writeRefreshTestResponse(w, http.StatusUnauthorized, resourceProblem)
			})
			ctx := t.Context()
			c := newFacadeTransportClient(t, srv.URL, WithAccessManager(refreshTestAccessManager(srv.URL)))
			ref := newFacadeTransportClient(t, srv.URL)
			err := tc.call(ctx, c)
			require.True(t, sdkerrors.IsAuthenticationError(err), "got %v", err)
			assert.False(t, sdkerrors.IsNotFoundError(err))
			wrapped := fmt.Errorf("calling operation: %w", err)
			diagnostic := requireRefreshCause(t, wrapped, tc.status)
			for _, fixture := range []string{"fixture-initial-token", "fixture-oauth-secret", tokenBody} {
				assert.NotContains(t, diagnostic, fixture)
			}
			baseline := tc.call(ctx, ref)
			requireNoRefreshCause(t, baseline)
			requireSameFacadeError(t, baseline, err)
			assert.EqualValues(t, 2, tokens.Load())
			assert.EqualValues(t, 2, resources.Load())
		})
	}
}

func TestFacadeTokenRefreshCauseReceivesInvalidTokenDocument(t *testing.T) {
	var exchanges atomic.Int32
	srv := refreshFacadeServer(t, func(w http.ResponseWriter, _ *http.Request) {
		if exchanges.Add(1) == 1 {
			writeRefreshTestResponse(w, http.StatusOK, refreshTokenBody)
			return
		}
		writeRefreshTestResponse(w, http.StatusOK, "invalid JSON")
	}, func(w http.ResponseWriter, _ *http.Request) {
		writeRefreshTestResponse(w, http.StatusUnauthorized, resourceProblem)
	})
	c := newFacadeTransportClient(t, srv.URL, WithAccessManager(refreshTestAccessManager(srv.URL)))
	err := refreshAccount(t.Context(), c)
	require.True(t, sdkerrors.IsAuthenticationError(err), "got %v", err)
	requireRefreshCause(t, err, http.StatusOK)
	assert.EqualValues(t, 2, exchanges.Load())
}

func TestFacadeTransientTokenRefreshFailuresSurfaceTokenError(t *testing.T) {
	cases := []struct {
		name   string
		status int
		reject http.HandlerFunc
	}{
		{"throttled", http.StatusTooManyRequests, func(w http.ResponseWriter, _ *http.Request) {
			writeRefreshTestResponse(w, http.StatusTooManyRequests, "synthetic throttled body")
		}},
		{"unavailable", http.StatusServiceUnavailable, func(w http.ResponseWriter, _ *http.Request) {
			writeRefreshTestResponse(w, http.StatusServiceUnavailable, "synthetic unavailable body")
		}},
		{"no token HTTP response", 0, func(w http.ResponseWriter, _ *http.Request) {
			conn, _, err := http.NewResponseController(w).Hijack()
			if err == nil {
				_ = conn.Close()
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var exchanges atomic.Int32
			srv := refreshFacadeServer(t, func(w http.ResponseWriter, r *http.Request) {
				if exchanges.Add(1) == 1 {
					writeRefreshTestResponse(w, http.StatusOK, refreshTokenBody)
					return
				}
				tc.reject(w, r)
			}, func(w http.ResponseWriter, _ *http.Request) {
				writeRefreshTestResponse(w, http.StatusUnauthorized, resourceProblem)
			})
			c := newFacadeTransportClient(t, srv.URL, WithAccessManager(refreshTestAccessManager(srv.URL)))
			err := refreshAccount(t.Context(), c)
			require.Error(t, err)
			assert.True(t, auth.IsAccessManagerTokenFetchError(err), "got %v", err)
			var token *auth.AccessManagerTokenRequestError
			require.ErrorAs(t, err, &token)
			assert.Equal(t, tc.status, token.StatusCode())
			assert.False(t, sdkerrors.IsAuthenticationError(err))
			assert.False(t, sdkerrors.HTTPRequestSent(err), "a 401 is not a write that landed")
			requireNoRefreshCause(t, err)
			assert.EqualValues(t, 2, exchanges.Load())
		})
	}
}

func TestFacadeTokenRefreshCausePreservesCredentialSourceError(t *testing.T) {
	const localDetail = "synthetic private value from credential source"
	original := errors.New(localDetail)
	var rejected atomic.Bool
	var exchanges atomic.Int32
	srv := refreshFacadeServer(t, func(w http.ResponseWriter, _ *http.Request) {
		exchanges.Add(1)
		writeRefreshTestResponse(w, http.StatusOK, refreshTokenBody)
	}, func(w http.ResponseWriter, _ *http.Request) {
		rejected.Store(true)
		writeRefreshTestResponse(w, http.StatusUnauthorized, resourceProblem)
	})
	am := refreshTestAccessManager(srv.URL)
	am.CredentialSource = CredentialSourceFunc(func(context.Context) (string, string, error) {
		if rejected.Load() {
			return "", "", original
		}
		return "fixture-client", "fixture-oauth-secret", nil
	})
	c := newFacadeTransportClient(t, srv.URL, WithAccessManager(am))
	err := refreshAccount(t.Context(), c)
	require.True(t, sdkerrors.IsAuthenticationError(err), "got %v", err)
	cause, ok := sdkerrors.TokenRefreshCause(err)
	require.True(t, ok)
	require.ErrorIs(t, cause, original)
	var token *auth.AccessManagerTokenRequestError
	require.NotErrorAs(t, cause, &token)
	assert.NotContains(t, cause.Error(), localDetail)
	assert.NotContains(t, err.Error(), localDetail)
	assert.EqualValues(t, 1, exchanges.Load())
}

func TestFacadeTokenRefreshCauseAbsent(t *testing.T) {
	cases := []struct {
		name, apiKey             string
		resourceStatus, amStatus int
		resourceHits, tokenHits  int32
	}{
		{name: "actual missing account", resourceStatus: http.StatusNotFound, amStatus: http.StatusOK, resourceHits: 1, tokenHits: 1},
		{name: "initial token refusal", resourceStatus: http.StatusUnauthorized, amStatus: http.StatusServiceUnavailable, tokenHits: 1},
		{name: "anonymous unauthorized", resourceStatus: http.StatusUnauthorized, resourceHits: 1},
		{name: "tracer API key unauthorized", apiKey: "fixture-tracer-key", resourceStatus: http.StatusUnauthorized, amStatus: http.StatusOK, resourceHits: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var tokens, resources atomic.Int32
			srv := refreshFacadeServer(t, func(w http.ResponseWriter, _ *http.Request) {
				tokens.Add(1)
				writeRefreshTestResponse(w, tc.amStatus, refreshTokenBody)
			}, func(w http.ResponseWriter, r *http.Request) {
				resources.Add(1)
				assert.Equal(t, tc.apiKey, r.Header.Get("X-API-Key"))
				w.WriteHeader(tc.resourceStatus)
			})
			var opts []Option
			if tc.amStatus != 0 {
				opts = append(opts, WithAccessManager(refreshTestAccessManager(srv.URL)))
			}
			call := refreshFacadeCall(refreshAccount)
			if tc.apiKey != "" {
				opts = append(opts, WithTracerAPIKey(tc.apiKey))
				call = func(ctx context.Context, c *Client) error {
					_, err := c.Rules.Get(ctx, transportTestOrgID)
					return err
				}
			}
			err := call(t.Context(), newFacadeTransportClient(t, srv.URL, opts...))
			require.Error(t, err)
			requireNoRefreshCause(t, err)
			assert.Equal(t, tc.resourceStatus == http.StatusNotFound, sdkerrors.IsNotFoundError(err))
			assert.Equal(t, tc.resourceHits, resources.Load())
			assert.Equal(t, tc.tokenHits, tokens.Load())
		})
	}
}

func TestFacadeTokenRefreshCauseFollowsResourceBodyPrecedence(t *testing.T) {
	cases := []struct {
		name, body string
		truncated  bool
		haveCause  bool
	}{
		{name: "empty body", haveCause: true},
		{name: "invalid JSON", body: "invalid JSON", haveCause: true},
		{name: "divergent envelope status", body: `{"status":404,"detail":"missing account"}`, haveCause: true},
		{name: "read failure", body: "{", truncated: true},
		{name: "over response limit", body: strings.Repeat("x", 10<<20+1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var tokens atomic.Int32
			srv := refreshFacadeServer(t, func(w http.ResponseWriter, _ *http.Request) {
				if tokens.Add(1) == 1 {
					writeRefreshTestResponse(w, http.StatusOK, refreshTokenBody)
					return
				}
				w.WriteHeader(http.StatusNotFound)
			}, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-Request-ID", resourceRequest)
				if tc.truncated {
					w.Header().Set("Content-Length", "99")
				}
				writeRefreshTestResponse(w, http.StatusUnauthorized, tc.body)
			})
			c := newFacadeTransportClient(t, srv.URL, WithAccessManager(refreshTestAccessManager(srv.URL)))
			baseline := newFacadeTransportClient(t, srv.URL)
			want := refreshAccount(t.Context(), baseline)
			err := refreshAccount(t.Context(), c)
			require.Error(t, err)
			requireSameFacadeError(t, want, err)
			if tc.haveCause {
				requireRefreshCause(t, err, http.StatusNotFound)
			} else {
				requireNoRefreshCause(t, err)
				assert.True(t, sdkerrors.IsInternalError(err))
			}
			assert.EqualValues(t, 2, tokens.Load())
		})
	}
}

type refreshWriteRequest struct {
	method, path, key, ttl, body, authorization string
}

type refreshPolicyCall struct {
	status, classifiedStatus int
	requestID                string
}

func TestFacadeTokenRefreshCausePreservesWriteAttempts(t *testing.T) {
	cases := []struct {
		name           string
		resourceStatus []int
		tokenStatus    []int
		retry          bool
		wantPolicy     []refreshPolicyCall
		wantCause      int
	}{
		{
			name:           "refresh failure sends a single write",
			resourceStatus: []int{http.StatusUnauthorized},
			tokenStatus:    []int{http.StatusOK, http.StatusForbidden},
			wantCause:      http.StatusForbidden,
		},
		{
			name:           "successful refresh replays the same write",
			resourceStatus: []int{http.StatusUnauthorized, http.StatusOK},
			tokenStatus:    []int{http.StatusOK, http.StatusOK},
		},
		{
			name:           "replay unauthorized has no refresh error",
			resourceStatus: []int{http.StatusUnauthorized, http.StatusUnauthorized},
			tokenStatus:    []int{http.StatusOK, http.StatusOK},
		},
		{
			name:           "policy retry succeeds after failed refresh",
			resourceStatus: []int{http.StatusUnauthorized, http.StatusOK},
			tokenStatus:    []int{http.StatusOK, http.StatusForbidden, http.StatusOK},
			retry:          true,
			wantPolicy:     []refreshPolicyCall{{http.StatusUnauthorized, http.StatusUnauthorized, "request-1"}},
		},
		{
			name:           "policy retry retains the final refresh only",
			resourceStatus: []int{http.StatusUnauthorized, http.StatusUnauthorized},
			tokenStatus:    []int{http.StatusOK, http.StatusForbidden, http.StatusOK, http.StatusNotFound},
			retry:          true,
			wantPolicy:     []refreshPolicyCall{{http.StatusUnauthorized, http.StatusUnauthorized, "request-1"}, {http.StatusUnauthorized, http.StatusUnauthorized, "request-2"}},
			wantCause:      http.StatusNotFound,
		},
		{
			name:           "policy retry has no final resource response",
			resourceStatus: []int{http.StatusUnauthorized, 0},
			tokenStatus:    []int{http.StatusOK, http.StatusForbidden, http.StatusOK},
			retry:          true,
			wantPolicy:     []refreshPolicyCall{{http.StatusUnauthorized, http.StatusUnauthorized, "request-1"}, {}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, observed := newRefreshWriteServer(t, tc.tokenStatus, tc.resourceStatus)

			var policyCalls []refreshPolicyCall
			opts := []Option{WithAccessManager(refreshTestAccessManager(srv.URL))}
			if tc.retry {
				opts = append(opts,
					WithRetryOptions(retry.WithMaxRetries(1), retry.WithInitialDelay(time.Millisecond)),
					observeRefreshRetryPolicy(t, &policyCalls),
				)
			}

			c := newFacadeTransportClient(t, srv.URL, opts...)
			ctx := sdkctx.WithIdempotencyKey(t.Context(), "fixture-write-key")
			ctx = sdkctx.WithIdempotencyTTL(ctx, 90)
			err := refreshWrite(ctx, c)
			switch last := tc.resourceStatus[len(tc.resourceStatus)-1]; last {
			case http.StatusOK:
				require.NoError(t, err)
			case 0:
				require.Error(t, err)
				assert.False(t, sdkerrors.HTTPResponseReceived(err))
			default:
				require.True(t, sdkerrors.IsAuthenticationError(err), "got %v", err)
			}
			if tc.wantCause == 0 {
				requireNoRefreshCause(t, err)
			} else {
				requireRefreshCause(t, err, tc.wantCause)
			}
			assert.Equal(t, tc.wantPolicy, policyCalls)
			assert.EqualValues(t, len(tc.tokenStatus), observed.exchanges.Load())
			requireRefreshWrites(t, observed, len(tc.resourceStatus), tc.retry)
		})
	}
}

type refreshWriteObservation struct {
	exchanges atomic.Int32
	mu        sync.Mutex
	requests  []refreshWriteRequest
}

func newRefreshWriteServer(t *testing.T, tokenStatuses, resourceStatuses []int) (*httptest.Server, *refreshWriteObservation) {
	t.Helper()
	observed := &refreshWriteObservation{}
	srv := refreshFacadeServer(t, func(w http.ResponseWriter, _ *http.Request) {
		n := int(observed.exchanges.Add(1))
		if n > len(tokenStatuses) {
			t.Errorf("unexpected token exchange %d", n)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if status := tokenStatuses[n-1]; status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		writeRefreshTestResponse(w, http.StatusOK, fmt.Sprintf(`{"accessToken":"token-%d","expiresIn":3600}`, n))
	}, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		observed.mu.Lock()
		observed.requests = append(observed.requests, refreshWriteRequest{
			method: r.Method, path: r.URL.Path, body: string(body),
			key: r.Header.Get("X-Idempotency"), ttl: r.Header.Get("X-TTL"),
			authorization: r.Header.Get("Authorization"),
		})
		n := len(observed.requests)
		observed.mu.Unlock()

		if n > len(resourceStatuses) {
			t.Errorf("unexpected resource attempt %d", n)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("X-Request-ID", fmt.Sprintf("request-%d", n))
		switch status := resourceStatuses[n-1]; status {
		case 0:
			conn, _, hijackErr := http.NewResponseController(w).Hijack()
			if assert.NoError(t, hijackErr) {
				_ = conn.Close()
			}
		case http.StatusOK:
			writeRefreshTestResponse(w, status, fmt.Sprintf(`{"id":%q}`, transportTestOrgID))
		default:
			writeRefreshTestResponse(w, status, resourceProblem)
		}
	})
	return srv, observed
}

func observeRefreshRetryPolicy(t *testing.T, calls *[]refreshPolicyCall) Option {
	t.Helper()
	return WithCustomRetryPolicy(func(resp *http.Response, err error) bool {
		requireNoRefreshCause(t, err)
		require.NotErrorIs(t, err, auth.ErrAccessManagerTokenFetch)
		if resp == nil {
			require.Error(t, err)
			*calls = append(*calls, refreshPolicyCall{})
			return false
		}

		var classified interface{ StatusCode() int }
		require.ErrorAs(t, err, &classified)
		*calls = append(*calls, refreshPolicyCall{resp.StatusCode, classified.StatusCode(), resp.Header.Get("X-Request-ID")})
		return resp.StatusCode == http.StatusUnauthorized
	})
}

func requireRefreshWrites(t *testing.T, observed *refreshWriteObservation, count int, policyRetry bool) {
	t.Helper()
	observed.mu.Lock()
	defer observed.mu.Unlock()
	sent := observed.requests
	require.Len(t, sent, count)
	require.NotEmpty(t, sent[0].body)
	assert.Equal(t, "Bearer token-1", sent[0].authorization)
	for _, req := range sent {
		assert.Equal(t, http.MethodPost, req.method)
		assert.Equal(t, "/v2/transactions/direct", req.path)
		assert.Equal(t, "fixture-write-key", req.key)
		assert.Equal(t, "90", req.ttl)
		assert.Equal(t, sent[0].body, req.body)
	}
	if len(sent) == 2 {
		wantToken := "Bearer token-2"
		if policyRetry {
			wantToken = "Bearer token-3"
		}
		assert.Equal(t, wantToken, sent[1].authorization)
	}
}

func TestFacadeTokenRefreshCauseIsolatesCredentials(t *testing.T) {
	type credentialContextKey struct{}
	const (
		firstCredential  = "client-first"
		secondCredential = "client-second"
	)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var mu sync.Mutex
	var arrivals atomic.Int32
	bothArrived := make(chan struct{})
	exchanges := map[string]int{}
	wantStatus := map[string]int{firstCredential: http.StatusNotFound, secondCredential: http.StatusForbidden}
	srv := refreshFacadeServer(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ClientID string `json:"clientId"`
		}
		if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&body)) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		status, known := wantStatus[body.ClientID]
		if !assert.True(t, known) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		exchanges[body.ClientID]++
		n := exchanges[body.ClientID]
		mu.Unlock()
		if n == 1 {
			writeRefreshTestResponse(w, http.StatusOK, fmt.Sprintf(`{"accessToken":%q,"expiresIn":3600}`, body.ClientID))
			return
		}
		w.WriteHeader(status)
	}, func(w http.ResponseWriter, r *http.Request) {
		credential := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if arrivals.Add(1) == 2 {
			close(bothArrived)
		}
		select {
		case <-bothArrived:
			w.Header().Set("X-Request-ID", credential)
			writeRefreshTestResponse(w, http.StatusUnauthorized, resourceProblem)
		case <-ctx.Done():
			w.WriteHeader(http.StatusRequestTimeout)
		}
	})
	am := refreshTestAccessManager(srv.URL)
	am.CredentialSource = CredentialSourceFunc(func(callCtx context.Context) (string, string, error) {
		credential, ok := callCtx.Value(credentialContextKey{}).(string)
		if !ok {
			return "", "", errors.New("missing credential in context")
		}
		return credential, "fixture-concurrent-secret", nil
	})
	c := newFacadeTransportClient(t, srv.URL, WithAccessManager(am))
	type result struct {
		credential string
		err        error
	}
	results := make(chan result, len(wantStatus))
	for credential := range wantStatus {
		go func() {
			callCtx := context.WithValue(ctx, credentialContextKey{}, credential)
			results <- result{credential, refreshAccount(callCtx, c)}
		}()
	}
	for range wantStatus {
		select {
		case outcome := <-results:
			var operationErr *sdkerrors.Error
			require.ErrorAs(t, outcome.err, &operationErr)
			assert.Equal(t, outcome.credential, operationErr.RequestID)
			requireRefreshCause(t, outcome.err, wantStatus[outcome.credential])
		case <-ctx.Done():
			t.Fatalf("both facade calls did not finish: %v", ctx.Err())
		}
	}
	assert.EqualValues(t, 2, arrivals.Load())
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, map[string]int{firstCredential: 2, secondCredential: 2}, exchanges)
}
