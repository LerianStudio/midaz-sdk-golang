package entities

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/auth"
)

type refreshCauseRoundTripFunc func(*http.Request) (*http.Response, error)

func (f refreshCauseRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type refreshCauseBody struct {
	io.Reader
	closes int
}

func (b *refreshCauseBody) Close() error {
	b.closes++
	return nil
}

func TestAuthRefreshRoundTripper_TokenRefreshCause(t *testing.T) {
	tests := []struct {
		name        string
		tokenStatus int
		hasRequest  bool
		surfaced    bool
		// localValidation makes the refresh fail local validation (an empty
		// client secret) before any token request is sent.
		localValidation bool
	}{
		{name: "not found", tokenStatus: http.StatusNotFound, hasRequest: true},
		{name: "forbidden", tokenStatus: http.StatusForbidden},
		{name: "throttled surfaces the token error", tokenStatus: http.StatusTooManyRequests, surfaced: true},
		{name: "unavailable surfaces the token error", tokenStatus: http.StatusServiceUnavailable, hasRequest: true, surfaced: true},
		{name: "without response surfaces the token error", surfaced: true},
		{name: "invalid token document", tokenStatus: http.StatusOK},
		{name: "local validation", localValidation: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkAuthRefreshCauseResponse(t, tt.tokenStatus, tt.hasRequest, tt.surfaced, tt.localValidation)
		})
	}
}

// checkAuthRefreshCauseResponse drives a 401 followed by a failed refresh. A
// definitive failure keeps the 401 and carries the cause; a transient one
// (surfaced) returns the token error with no response and no cause.
func checkAuthRefreshCauseResponse(t *testing.T, tokenStatus int, hasRequest, surfaced, localValidation bool) {
	t.Helper()

	const (
		resourceBody = "original resource response"
		tokenPayload = "synthetic-token-response-payload"
	)
	var (
		exchanges   int
		invalidated atomic.Bool
	)
	am := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer am.Close()

	networkErr := errors.New("synthetic-token-network-payload")
	tokenClient := &http.Client{
		Transport: refreshCauseRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			exchanges++
			if exchanges == 1 {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body: io.NopCloser(strings.NewReader(
						`{"accessToken":"initial-token","tokenType":"Bearer","expiresIn":3600}`)),
					Request: req,
				}, nil
			}
			if tokenStatus == 0 {
				return nil, networkErr
			}
			return &http.Response{
				StatusCode: tokenStatus,
				Body:       io.NopCloser(strings.NewReader(tokenPayload)),
				Request:    req,
			}, nil
		}),
	}

	manager := auth.AccessManager{
		Enabled: true, Address: am.URL, ClientID: "synthetic-client", ClientSecret: "synthetic-secret",
	}
	body := &refreshCauseBody{Reader: strings.NewReader(resourceBody)}
	wireHeader := http.Header{"X-Request-Id": {"original-request-id"}}
	wire := &http.Response{StatusCode: http.StatusUnauthorized, Header: wireHeader, Body: body}
	base := &countingRoundTripper{response: func(req *http.Request) *http.Response {
		assert.Equal(t, "Bearer initial-token", req.Header.Get("Authorization"))
		assert.Equal(t, "caller-key", req.Header.Get("X-Idempotency"))
		assert.Equal(t, "90", req.Header.Get("X-TTL"))
		if hasRequest {
			wire.Request = req.WithContext(context.WithValue(req.Context(), credCtxKey{}, "wire"))
		}
		return wire
	}}

	rt := newAuthRefreshRoundTripper(base, authRoundTripperConfig{
		tokenProvider: func(ctx context.Context) (string, error) {
			current := manager
			if localValidation && invalidated.Load() {
				current.ClientSecret = ""
			}

			return auth.GetTokenFromAccessManager(ctx, current, tokenClient)
		},
		refreshKey: manager.TokenCacheKey,
		tokenInvalidator: func(ctx context.Context) {
			invalidated.Store(true)
			auth.InvalidateAccessManagerTokenContext(ctx, manager)
		},
	})

	req := httptest.NewRequest(http.MethodPost, "/v2/organizations", strings.NewReader("{}"))
	req.Header.Set("X-Idempotency", "caller-key")
	req.Header.Set("X-TTL", "90")
	resp, err := rt.RoundTrip(req)
	if surfaced {
		require.Error(t, err)
		assert.Nil(t, resp)
		assert.EqualValues(t, 1, atomic.LoadInt32(&base.calls))
		assert.Equal(t, 2, exchanges)
		// The 401 body is drained and closed before the error is returned.
		assert.Equal(t, 1, body.closes)

		var tokenErr *auth.AccessManagerTokenRequestError
		require.ErrorAs(t, err, &tokenErr)
		assert.Equal(t, tokenStatus, tokenErr.StatusCode())
		if tokenStatus == 0 {
			require.ErrorIs(t, err, networkErr)
		}
		assert.NoError(t, refreshCauseFromResponse(wire))

		return
	}

	require.NoError(t, err)
	t.Cleanup(func() {
		if body.closes == 0 {
			_ = resp.Body.Close()
		}
	})

	assert.EqualValues(t, 1, atomic.LoadInt32(&base.calls))
	wantExchanges := 2
	if localValidation {
		// Local validation fails before the second token request is sent.
		wantExchanges = 1
	}
	assert.Equal(t, wantExchanges, exchanges)
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	assert.Equal(t, wireHeader, resp.Header)
	assert.Same(t, body, resp.Body)
	assert.Zero(t, body.closes)
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, resourceBody, string(raw))
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, 1, body.closes)

	cause := refreshCauseFromResponse(resp)
	require.Error(t, cause)
	require.True(t, auth.IsAccessManagerTokenFetchError(cause))
	var tokenErr *auth.AccessManagerTokenRequestError
	require.ErrorAs(t, cause, &tokenErr)
	assert.Equal(t, tokenStatus, tokenErr.StatusCode())
	assert.Equal(t, localValidation, tokenErr.AccessManagerLocalValidationFailed())
	assert.NotContains(t, cause.Error(), tokenPayload)
	assert.NotContains(t, cause.Error(), networkErr.Error())
	require.NoError(t, refreshCauseFromResponse(wire))
	require.NotSame(t, wire, resp)
	require.NotSame(t, req, resp.Request)
	if hasRequest {
		assert.Equal(t, "wire", resp.Request.Context().Value(credCtxKey{}))
		assert.NotSame(t, wire.Request, resp.Request)
	} else {
		assert.Nil(t, wire.Request)
		assert.Equal(t, req.URL, resp.Request.URL)
	}
	assert.Nil(t, req.Context().Value(credCtxKey{}))
}

func TestCredentialSource_TokenRefreshCauseKeepsLocalIdentity(t *testing.T) {
	const sensitive = "synthetic-credential-material-without-a-field-name"
	localErr := errors.New(sensitive)
	manager := auth.AccessManager{
		Address: "https://example.invalid",
		CredentialSource: auth.CredentialSourceFunc(func(context.Context) (string, string, error) {
			return "", "", localErr
		}),
	}
	rt := newAuthRefreshRoundTripper(&countingRoundTripper{response: func(*http.Request) *http.Response {
		return &http.Response{StatusCode: http.StatusUnauthorized, Body: http.NoBody}
	}}, authRoundTripperConfig{
		tokenProvider: func(context.Context) (string, error) { return "initial-token", nil },
		refreshKey:    manager.TokenCacheKey,
	})

	resp, err := rt.RoundTrip(httptest.NewRequest(http.MethodGet, "/resource", nil))
	require.NoError(t, err)
	defer resp.Body.Close()

	cause := refreshCauseFromResponse(resp)
	require.ErrorIs(t, cause, localErr)
	var tokenErr *auth.AccessManagerTokenRequestError
	assert.NotErrorAs(t, cause, &tokenErr)

	serialized, err := json.Marshal(cause)
	require.NoError(t, err)
	assert.NotContains(t, string(serialized), sensitive)
	assert.NotContains(t, cause.Error(), sensitive)
	assert.NotContains(t, fmt.Sprintf("%+v / %#v", cause, cause), sensitive)
}

func TestAuthRefreshRoundTripper_TokenRefreshCauseAbsent(t *testing.T) {
	tests := []struct {
		name          string
		status        int
		apiKey        string
		anonymous     bool
		empty         bool
		unrewindable  bool
		wantSends     int
		wantProviders int
	}{
		{name: "anonymous", status: http.StatusUnauthorized, anonymous: true, wantSends: 1},
		{name: "api key", status: http.StatusUnauthorized, apiKey: "synthetic-api-key", wantSends: 1},
		{name: "other status", status: http.StatusNotFound, wantSends: 1, wantProviders: 1},
		{name: "empty refresh", status: http.StatusUnauthorized, empty: true, wantSends: 1, wantProviders: 2},
		{name: "replay 401", status: http.StatusUnauthorized, wantSends: 2, wantProviders: 2},
		{name: "unrewindable body", status: http.StatusUnauthorized, unrewindable: true, wantSends: 1, wantProviders: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls, providers int
			var bodies []*refreshCauseBody
			cfg := authRoundTripperConfig{apiKey: tt.apiKey, tokenProvider: func(context.Context) (string, error) {
				providers++
				if providers == 2 && tt.empty {
					return " \t", nil
				}
				return "initial-token", nil
			}}
			if tt.anonymous {
				cfg.tokenProvider = nil
			}

			rt := newAuthRefreshRoundTripper(refreshCauseRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				data, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				require.NoError(t, req.Body.Close())
				assert.Equal(t, "test payload", string(data))
				assert.Equal(t, "caller-key", req.Header.Get("X-Idempotency"))
				assert.Equal(t, "90", req.Header.Get("X-TTL"))
				body := &refreshCauseBody{Reader: strings.NewReader("resource response")}
				bodies = append(bodies, body)
				return &http.Response{StatusCode: tt.status, Body: body, Request: req}, nil
			}), cfg)

			req, err := http.NewRequest(http.MethodPost, "http://example.invalid/resource", strings.NewReader("test payload"))
			require.NoError(t, err)
			req.Header.Set("X-Idempotency", "caller-key")
			req.Header.Set("X-TTL", "90")
			if tt.unrewindable {
				req.GetBody = nil
			}

			resp, err := rt.RoundTrip(req)
			require.NoError(t, err)
			defer resp.Body.Close()
			assert.Equal(t, tt.status, resp.StatusCode)
			require.NoError(t, refreshCauseFromResponse(resp))
			assert.Equal(t, tt.wantSends, calls)
			assert.Equal(t, tt.wantProviders, providers)
			if tt.wantSends == 2 {
				assert.Equal(t, 1, bodies[0].closes)
			}
		})
	}
}

func TestRetryComposesWithAuthReplay_TokenRefreshCauseFollowsLastAttempt(t *testing.T) {
	tests := []struct {
		name            string
		finalStatus     int
		finalCause      int
		wantPolicyCalls int
		wantRefreshes   int
	}{
		{name: "success", finalStatus: http.StatusOK, wantPolicyCalls: 1, wantRefreshes: 1},
		{name: "transport error", wantPolicyCalls: 2, wantRefreshes: 1},
		{name: "second refresh error", finalStatus: http.StatusUnauthorized, finalCause: http.StatusForbidden, wantPolicyCalls: 2, wantRefreshes: 2},
		{name: "no second refresh error", finalStatus: http.StatusUnauthorized, wantPolicyCalls: 2, wantRefreshes: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkRetryRefreshCauseLastAttempt(t, tt.finalStatus, tt.finalCause, tt.wantPolicyCalls, tt.wantRefreshes)
		})
	}
}

func checkRetryRefreshCauseLastAttempt(t *testing.T, finalStatus, finalCause, wantPolicyCalls, wantRefreshes int) {
	t.Helper()

	lost := errors.New("resource connection failed")
	var requests, refreshes, policyCalls int
	var refreshing bool
	authRT := newAuthRefreshRoundTripper(refreshCauseRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		status := http.StatusUnauthorized
		if requests == 2 {
			status = finalStatus
		}
		if status == 0 {
			return nil, lost
		}
		return &http.Response{StatusCode: status, Request: req, Body: http.NoBody}, nil
	}), authRoundTripperConfig{
		tokenInvalidator: func(context.Context) { refreshing = true },
		tokenProvider: func(context.Context) (string, error) {
			if !refreshing {
				return "initial-token", nil
			}
			refreshing = false
			refreshes++
			if refreshes == 1 {
				return "", &auth.AccessManagerTokenRequestError{StatusCodeValue: http.StatusNotFound}
			}
			if finalCause != 0 {
				return "", &auth.AccessManagerTokenRequestError{StatusCodeValue: finalCause}
			}
			return "", nil
		},
	})

	rt := newRetryRoundTripper(authRT, retryEnabledOptions(1), func(resp *http.Response, err error) bool {
		policyCalls++
		if resp == nil {
			require.ErrorIs(t, err, lost)
			return false
		}
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		var statusErr interface{ StatusCode() int }
		require.ErrorAs(t, err, &statusErr)
		assert.Equal(t, http.StatusUnauthorized, statusErr.StatusCode())
		assert.False(t, auth.IsAccessManagerTokenFetchError(err))
		return true
	})
	req, err := http.NewRequest(http.MethodGet, "http://example.invalid/resource", nil)
	require.NoError(t, err)
	resp, err := rt.RoundTrip(req)

	assert.Equal(t, 2, requests)
	assert.Equal(t, wantPolicyCalls, policyCalls)
	assert.Equal(t, wantRefreshes, refreshes)
	if finalStatus == 0 {
		assert.Nil(t, resp)
		require.ErrorIs(t, err, lost)
		return
	}

	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, finalStatus, resp.StatusCode)
	cause := refreshCauseFromResponse(resp)
	if finalCause == 0 {
		assert.NoError(t, cause)
		return
	}
	var tokenErr *auth.AccessManagerTokenRequestError
	require.ErrorAs(t, cause, &tokenErr)
	assert.Equal(t, finalCause, tokenErr.StatusCode())
}

func TestCredentialSource_ConcurrentTokenRefreshCauses(t *testing.T) {
	synctest.Test(t, checkConcurrentTokenRefreshCauses)
}

func checkConcurrentTokenRefreshCauses(t *testing.T) {
	t.Helper()

	type credentialKey struct{}
	type requestKey struct{}
	type credential struct {
		status    int
		exchanges atomic.Int32
	}

	credentials := map[string]*credential{
		"first":  {status: http.StatusNotFound},
		"second": {status: http.StatusForbidden},
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	exchangeStarted := make(chan struct{}, 4)
	releaseExchanges := make(chan struct{})
	cfg := authRoundTripperConfig{
		refreshKey: func(ctx context.Context) (string, error) {
			return ctx.Value(credentialKey{}).(string), nil
		},
		tokenProvider: func(ctx context.Context) (string, error) {
			// injectAuth calls the provider before the resource has seen
			// this request. The fake wire marks that request before its 401.
			if !ctx.Value(requestKey{}).(*atomic.Bool).Load() {
				return "initial-token", nil
			}
			c := credentials[ctx.Value(credentialKey{}).(string)]
			c.exchanges.Add(1)
			exchangeStarted <- struct{}{}
			select {
			case <-releaseExchanges:
				return "", &auth.AccessManagerTokenRequestError{StatusCodeValue: c.status}
			case <-ctx.Done():
				return "", ctx.Err()
			}
		},
	}
	base := &countingRoundTripper{response: func(req *http.Request) *http.Response {
		req.Context().Value(requestKey{}).(*atomic.Bool).Store(true)
		return &http.Response{StatusCode: http.StatusUnauthorized, Request: req, Body: http.NoBody}
	}}
	rt := newAuthRefreshRoundTripper(base, cfg)
	type outcome struct {
		name       string
		wantStatus int
		cause      error
		err        error
	}
	results := make(chan outcome, 4)
	for name, c := range credentials {
		for range 2 {
			reqCtx := context.WithValue(ctx, credentialKey{}, name)
			reqCtx = context.WithValue(reqCtx, requestKey{}, &atomic.Bool{})
			go func() {
				resp, err := rt.RoundTrip(httptest.NewRequestWithContext(reqCtx, http.MethodGet, "/resource", nil))
				if err != nil {
					results <- outcome{name: name, wantStatus: c.status, err: err}
					return
				}
				cause := refreshCauseFromResponse(resp)
				results <- outcome{name: name, wantStatus: c.status, cause: cause, err: resp.Body.Close()}
			}()
		}
	}

	// All callers reach either the exchange barrier or the same-key
	// singleflight wait before either credential's exchange may finish.
	synctest.Wait()
	assert.Len(t, exchangeStarted, 2)
	close(releaseExchanges)
	causes := map[string][]error{}
	for range 4 {
		select {
		case result := <-results:
			require.NoError(t, result.err)
			causes[result.name] = append(causes[result.name], result.cause)
			var tokenErr *auth.AccessManagerTokenRequestError
			require.ErrorAs(t, result.cause, &tokenErr)
			assert.Equal(t, result.wantStatus, tokenErr.StatusCode())
		case <-ctx.Done():
			t.Fatal("credential refreshes did not complete")
		}
	}
	assert.EqualValues(t, 4, atomic.LoadInt32(&base.calls))
	// The two waiters of one credential share a flight; each still gets its
	// own diagnostic, never the shared singleflight error.
	for name, shared := range causes {
		require.Len(t, shared, 2, name)
		require.NotSame(t, shared[0], shared[1], name)
	}
	for _, c := range credentials {
		assert.EqualValues(t, 1, c.exchanges.Load())
	}
}

func TestRetryComposesWithAuthReplay_TokenRefreshCauseDoesNotFollowReusedContext(t *testing.T) {
	var (
		policyCtx     context.Context
		providerCalls int
	)
	authRT := newAuthRefreshRoundTripper(refreshCauseRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		status := http.StatusUnauthorized
		if req.URL.Path == "/missing" {
			status = http.StatusNotFound
		}
		return &http.Response{StatusCode: status, Request: req, Body: http.NoBody}, nil
	}), authRoundTripperConfig{
		tokenProvider: func(context.Context) (string, error) {
			providerCalls++
			switch providerCalls {
			case 2:
				return "", &auth.AccessManagerTokenRequestError{StatusCodeValue: http.StatusForbidden}
			case 5:
				return "", nil
			default:
				return "initial-token", nil
			}
		},
	})

	rt := newRetryRoundTripper(authRT, retryEnabledOptions(1), func(resp *http.Response, _ error) bool {
		policyCtx = resp.Request.Context()
		return false
	})
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://example.invalid/first", nil)
	require.NoError(t, err)
	resp, err := rt.RoundTrip(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.Error(t, refreshCauseFromResponse(resp))
	require.NotNil(t, policyCtx)

	for _, path := range []string{"/missing", "/still-unauthorized"} {
		nextReq, err := http.NewRequestWithContext(policyCtx, http.MethodGet, "http://example.invalid"+path, nil)
		require.NoError(t, err)
		nextResp, err := authRT.RoundTrip(nextReq)
		require.NoError(t, err)
		require.NoError(t, nextResp.Body.Close())
		assert.NoError(t, refreshCauseFromResponse(nextResp), "resource %s", path)
	}
}

func TestAuthRefreshRoundTripper_TokenRefreshCauseContextDoesNotRetainResponse(t *testing.T) {
	collected := make(chan struct{})
	retainedContext := func() context.Context {
		req := httptest.NewRequest(http.MethodGet, "/resource", nil)
		wire := http.Response{StatusCode: http.StatusUnauthorized, Request: req, Body: http.NoBody}
		resp := withRefreshCause(req, wire, errors.New("refresh unavailable"))
		require.NoError(t, resp.Body.Close())
		runtime.AddCleanup(resp, func(done chan struct{}) { close(done) }, collected)
		return resp.Request.Context()
	}()

	// Keep the context reachable as a retry callback would, while allowing the
	// response holding the original body and request to become unreachable.
	defer func() { runtime.KeepAlive(retainedContext) }()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()

	for {
		runtime.GC()
		select {
		case <-collected:
			return
		case <-deadline.C:
			t.Fatal("the retained context kept the resource response reachable")
		default:
		}
	}
}
