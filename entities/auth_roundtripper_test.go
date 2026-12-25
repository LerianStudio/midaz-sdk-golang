package entities

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	obsruntime "github.com/LerianStudio/lib-observability/v3/runtime"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/auth"
)

// countingRoundTripper is a controllable base transport for the auth-layer
// tests: it records how many times it was invoked and returns a canned
// response so a test can prove whether the replay/injection paths hit the
// wire at all.
type countingRoundTripper struct {
	calls    int32
	response func(*http.Request) *http.Response
}

func (c *countingRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	atomic.AddInt32(&c.calls, 1)

	return c.response(req), nil
}

// TestAuthRefreshRoundTripper_BearerInjection verifies the Bearer branch: when
// no API key is configured, the round tripper injects the provider's token as
// "Authorization: Bearer <tok>".
func TestAuthRefreshRoundTripper_BearerInjection(t *testing.T) {
	var gotAuth, gotAPIKey string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotAPIKey = r.Header.Get("X-API-Key")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	rt := newAuthRefreshRoundTripper(http.DefaultTransport, authRoundTripperConfig{
		tokenProvider: func(context.Context) (string, error) { return "tok-abc", nil },
	})

	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	defer resp.Body.Close()

	if gotAuth != "Bearer tok-abc" {
		t.Fatalf("Authorization = %q, want %q", gotAuth, "Bearer tok-abc")
	}
	if gotAPIKey != "" {
		t.Fatalf("X-API-Key = %q, want empty (Bearer branch)", gotAPIKey)
	}
}

// TestAuthRefreshRoundTripper_APIKeyInjection verifies the tracer X-API-Key
// branch: when an API key is configured, the round tripper injects
// "X-API-Key: <key>" and does NOT attach a Bearer token.
func TestAuthRefreshRoundTripper_APIKeyInjection(t *testing.T) {
	var gotAuth, gotAPIKey string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotAPIKey = r.Header.Get("X-API-Key")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	rt := newAuthRefreshRoundTripper(http.DefaultTransport, authRoundTripperConfig{
		apiKey: "key-xyz",
		// A provider is still wired (shared across planes), but the API-key
		// branch must ignore it.
		tokenProvider: func(context.Context) (string, error) { return "tok-abc", nil },
	})

	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	defer resp.Body.Close()

	if gotAPIKey != "key-xyz" {
		t.Fatalf("X-API-Key = %q, want %q", gotAPIKey, "key-xyz")
	}
	if gotAuth != "" {
		t.Fatalf("Authorization = %q, want empty (API-key branch)", gotAuth)
	}
}

// TestAuthRefreshRoundTripper_RefreshReplayOnce is the money-path guard. On a
// 401, the round tripper must reauthenticate ONCE and replay the SAME request
// exactly once — with the X-Idempotency header byte-identical across both
// attempts. A second 401 must not trigger a second refresh; it surfaces as-is.
func TestAuthRefreshRoundTripper_RefreshReplayOnce(t *testing.T) {
	const idemKey = "caller-supplied-idempotency-key"

	var (
		attempts   int32
		seenAuths  []string
		seenIdem   []string
		seenBodies []string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		seenAuths = append(seenAuths, r.Header.Get("Authorization"))
		seenIdem = append(seenIdem, r.Header.Get("X-Idempotency"))
		body, _ := io.ReadAll(r.Body)
		seenBodies = append(seenBodies, string(body))

		if n == 1 {
			// First attempt: stale token → 401.
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	var refreshCalls int32
	rt := newAuthRefreshRoundTripper(http.DefaultTransport, authRoundTripperConfig{
		tokenProvider: func(context.Context) (string, error) {
			n := atomic.AddInt32(&refreshCalls, 1)
			if n == 1 {
				return "stale-token", nil
			}
			return "fresh-token", nil
		},
	})

	req, err := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(`{"amount":100}`))
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("X-Idempotency", idemKey)

	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("final status = %d, want 200", resp.StatusCode)
	}
	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Fatalf("server attempts = %d, want 2 (original + one replay)", got)
	}
	if len(seenIdem) != 2 || seenIdem[0] != idemKey || seenIdem[1] != idemKey {
		t.Fatalf("X-Idempotency across attempts = %v, want both %q (money-path: key must survive replay unchanged)", seenIdem, idemKey)
	}
	if len(seenBodies) != 2 || seenBodies[0] != seenBodies[1] {
		t.Fatalf("request bodies across attempts = %v, want identical replay", seenBodies)
	}
	if seenAuths[0] != "Bearer stale-token" || seenAuths[1] != "Bearer fresh-token" {
		t.Fatalf("auth headers = %v, want [Bearer stale-token, Bearer fresh-token]", seenAuths)
	}
}

// TestAuthRefreshRoundTripper_RefreshOnlyOnceOnPersistent401 verifies the latch:
// if refresh succeeds but the replay still 401s, the round tripper does NOT
// loop — it returns the second 401 and refreshes exactly once.
func TestAuthRefreshRoundTripper_RefreshOnlyOnceOnPersistent401(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	// The invalidator fires only on the refresh path (not on the initial
	// seed injection), so it is the clean signal for "how many refreshes".
	var refreshes int32
	rt := newAuthRefreshRoundTripper(http.DefaultTransport, authRoundTripperConfig{
		tokenProvider:    func(context.Context) (string, error) { return "any-token", nil },
		tokenInvalidator: func(context.Context) { atomic.AddInt32(&refreshes, 1) },
	})

	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("final status = %d, want 401", resp.StatusCode)
	}
	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Fatalf("server attempts = %d, want 2 (original + one replay, no more)", got)
	}
	if got := atomic.LoadInt32(&refreshes); got != 1 {
		t.Fatalf("refreshes = %d, want exactly 1", got)
	}
}

// TestAuthRefreshRoundTripper_UnrewindableBodyNoReplay is the money-path guard
// for the unrewindable-body fallback: a request with a non-nil Body but no
// GetBody cannot be safely replayed (a replay would carry an empty body). On a
// 401, the round tripper must surface the ORIGINAL 401 verbatim — no second
// RoundTrip, no panic, no body mutation.
func TestAuthRefreshRoundTripper_UnrewindableBodyNoReplay(t *testing.T) {
	orig := &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader("first-401"))}
	base := &countingRoundTripper{response: func(*http.Request) *http.Response { return orig }}

	rt := newAuthRefreshRoundTripper(base, authRoundTripperConfig{
		tokenProvider: func(context.Context) (string, error) { return "fresh-token", nil },
	})

	// Body != nil, GetBody == nil → unrewindable. http.NewRequest sets GetBody
	// for strings.Reader, so build the request by hand and null it out.
	req, _ := http.NewRequest(http.MethodPost, "http://example.invalid/v1/x", strings.NewReader(`{"amount":100}`))
	req.GetBody = nil

	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	defer resp.Body.Close()

	if resp != orig {
		t.Fatalf("response = %p, want the original 401 %p (unrewindable body must not be replayed)", resp, orig)
	}
	if got := atomic.LoadInt32(&base.calls); got != 1 {
		t.Fatalf("base RoundTrip calls = %d, want 1 (no replay of an unrewindable body)", got)
	}
}

// TestAuthRefreshRoundTripper_TokenProviderErrorNoRequest verifies the auth
// error path: when the token provider fails, RoundTrip returns that error and
// never touches the wire (base RoundTripper is not called).
func TestAuthRefreshRoundTripper_TokenProviderErrorNoRequest(t *testing.T) {
	wantErr := errors.New("access manager unreachable")
	base := &countingRoundTripper{response: func(*http.Request) *http.Response {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}
	}}

	rt := newAuthRefreshRoundTripper(base, authRoundTripperConfig{
		tokenProvider: func(context.Context) (string, error) { return "", wantErr },
	})

	req, _ := http.NewRequest(http.MethodGet, "http://example.invalid/v1/x", nil)
	//nolint:bodyclose // token-provider failure makes RoundTrip return (nil, err); resp is asserted nil below, so there is no body to close.
	resp, err := rt.RoundTrip(req)
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v (token provider error must surface)", err, wantErr)
	}
	if resp != nil {
		t.Fatalf("resp = %v, want nil when auth injection fails", resp)
	}
	if got := atomic.LoadInt32(&base.calls); got != 0 {
		t.Fatalf("base RoundTrip calls = %d, want 0 (no request sent on auth failure)", got)
	}
}

// trackedBody is an instrumented response body that records whether it was
// read to the end and closed, so a test can prove the 401 connection is
// released before the round tripper returns an error.
type trackedBody struct {
	reader *strings.Reader
	closed atomic.Bool
}

func newTrackedBody(content string) *trackedBody {
	return &trackedBody{reader: strings.NewReader(content)}
}

func (b *trackedBody) Read(p []byte) (int, error) { return b.reader.Read(p) }

func (b *trackedBody) Close() error {
	b.closed.Store(true)

	return nil
}

// drained reports whether the whole payload was consumed. Call it only after
// RoundTrip returned (same goroutine, no concurrent reader).
func (b *trackedBody) drained() bool { return b.reader.Len() == 0 }

// unauthorizedTransport answers every request with a 401 carrying a tracked
// body and counts the calls.
func unauthorizedTransport(body *trackedBody) *countingRoundTripper {
	return &countingRoundTripper{response: func(*http.Request) *http.Response {
		return &http.Response{StatusCode: http.StatusUnauthorized, Body: body}
	}}
}

// TestAuthRefreshRoundTripper_RefreshFailure covers the post-401 refresh
// failure: a transient Access Manager failure surfaces the token error, every
// other failure keeps the original 401.
// failingRefreshProvider returns a token on its first call and, from the second
// (the post-401 refresh) on, panics with panicValue when set or returns refreshErr.
func failingRefreshProvider(calls *int32, refreshErr error, panicValue any) func(context.Context) (string, error) {
	return func(context.Context) (string, error) {
		if atomic.AddInt32(calls, 1) == 1 {
			return "initial-token", nil
		}

		if panicValue != nil {
			panic(panicValue)
		}

		return "", refreshErr
	}
}

func TestAuthRefreshRoundTripper_RefreshFailure(t *testing.T) {
	tokenErr := func(status int, localValidation bool) error {
		return &auth.AccessManagerTokenRequestError{
			Operation:             "token",
			Phase:                 "exchange",
			StatusCodeValue:       status,
			LocalValidationFailed: localValidation,
			HTTPRequestSent:       false,
			Err:                   errors.New("access manager failure"),
		}
	}

	keyFailure := errors.New("no credential in context")
	sourceFailure := errors.New("access manager credential source: boom")

	// requireTokenStatus checks that the cause reaches the token request error
	// with the given status.
	requireTokenStatus := func(status int) func(*testing.T, error) {
		return func(t *testing.T, cause error) {
			t.Helper()

			var reqErr *auth.AccessManagerTokenRequestError
			require.ErrorAs(t, cause, &reqErr)
			assert.Equal(t, status, reqErr.StatusCode())
		}
	}
	requireIs := func(target error) func(*testing.T, error) {
		return func(t *testing.T, cause error) {
			t.Helper()
			require.ErrorIs(t, cause, target)
		}
	}

	tests := []struct {
		name        string
		refreshErr  error
		keyErr      error
		panicValue  any
		wantSurface bool
		wantStatus  int
		// checkCause inspects the refresh cause of a kept 401.
		checkCause func(*testing.T, error)
	}{
		{name: "AM 503", refreshErr: tokenErr(http.StatusServiceUnavailable, false), wantSurface: true, wantStatus: 503},
		{name: "AM 408", refreshErr: tokenErr(http.StatusRequestTimeout, false), wantSurface: true, wantStatus: 408},
		{name: "AM 425", refreshErr: tokenErr(http.StatusTooEarly, false), wantSurface: true, wantStatus: 425},
		{name: "AM 429", refreshErr: tokenErr(http.StatusTooManyRequests, false), wantSurface: true, wantStatus: 429},
		{name: "AM 500", refreshErr: tokenErr(http.StatusInternalServerError, false), wantSurface: true, wantStatus: 500},
		{name: "AM 502", refreshErr: tokenErr(http.StatusBadGateway, false), wantSurface: true, wantStatus: 502},
		{name: "AM 504", refreshErr: tokenErr(http.StatusGatewayTimeout, false), wantSurface: true, wantStatus: 504},
		{
			name: "token request ceiling (status 0, deadline in chain)",
			refreshErr: &auth.AccessManagerTokenRequestError{
				Operation: "token", Phase: "exchange", Err: context.DeadlineExceeded,
			},
			wantSurface: true,
		},
		{name: "bare context error from provider", refreshErr: context.DeadlineExceeded, checkCause: requireIs(context.DeadlineExceeded)},
		{name: "provider panic", panicValue: "boom", checkCause: func(t *testing.T, cause error) {
			t.Helper()
			assert.NotContains(t, cause.Error(), "boom")
		}},
		{name: "connection refused", refreshErr: tokenErr(0, false), wantSurface: true, wantStatus: 0},
		{name: "AM 401", refreshErr: tokenErr(http.StatusUnauthorized, false), checkCause: requireTokenStatus(http.StatusUnauthorized)},
		{name: "AM 403", refreshErr: tokenErr(http.StatusForbidden, false), checkCause: requireTokenStatus(http.StatusForbidden)},
		{name: "AM 404", refreshErr: tokenErr(http.StatusNotFound, false), checkCause: requireTokenStatus(http.StatusNotFound)},
		{name: "local validation", refreshErr: tokenErr(0, true), checkCause: func(t *testing.T, cause error) {
			t.Helper()

			var reqErr *auth.AccessManagerTokenRequestError
			require.ErrorAs(t, cause, &reqErr)
			assert.Zero(t, reqErr.StatusCode())
			assert.True(t, reqErr.AccessManagerLocalValidationFailed())
		}},
		{name: "refreshKey error", keyErr: keyFailure, checkCause: requireIs(keyFailure)},
		{name: "credential source error", refreshErr: sourceFailure, checkCause: requireIs(sourceFailure)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := newTrackedBody("unauthorized-payload")
			base := unauthorizedTransport(body)

			var providerCalls int32

			cfg := authRoundTripperConfig{tokenProvider: failingRefreshProvider(&providerCalls, tt.refreshErr, tt.panicValue)}
			if tt.keyErr != nil {
				cfg.refreshKey = func(context.Context) (string, error) { return "", tt.keyErr }
			}

			rt := newAuthRefreshRoundTripper(base, cfg)

			req, err := http.NewRequest(http.MethodGet, "http://example.invalid/v1/x", nil)
			require.NoError(t, err)

			resp, err := rt.RoundTrip(req) //nolint:bodyclose // closed through the tracked body below
			assert.EqualValues(t, 1, atomic.LoadInt32(&base.calls), "base transport must be called exactly once")

			if !tt.wantSurface {
				require.NoError(t, err)
				require.NotNil(t, resp)
				assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
				assert.False(t, body.closed.Load(), "the original 401 is handed to the caller, not closed")

				cause := refreshCauseFromResponse(resp)
				require.Error(t, cause)
				require.NotNil(t, tt.checkCause, "every kept-401 row checks its cause")
				tt.checkCause(t, cause)

				return
			}

			require.Error(t, err)
			assert.Nil(t, resp)

			var tokenReqErr *auth.AccessManagerTokenRequestError
			require.ErrorAs(t, err, &tokenReqErr)
			assert.Equal(t, tt.wantStatus, tokenReqErr.StatusCode())
			assert.True(t, body.drained(), "the 401 body must be read to the end")
			assert.True(t, body.closed.Load(), "the 401 body must be closed")
		})
	}
}

// TestAuthRefreshRoundTripper_RefreshPanicRecordedOnSpan checks that a panic
// in the post-401 refresh goes through the lib-observability runtime: the
// request's span gets the panic event and the error status, and the original
// 401 is still handed back.
func TestAuthRefreshRoundTripper_RefreshPanicRecordedOnSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	tracerProvider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))

	t.Cleanup(func() { _ = tracerProvider.Shutdown(context.Background()) })

	ctx, span := tracerProvider.Tracer("auth-refresh-panic-test").Start(context.Background(), "plane-request")

	body := newTrackedBody("unauthorized-panic-payload")
	base := unauthorizedTransport(body)

	var providerCalls int32

	rt := newAuthRefreshRoundTripper(base, authRoundTripperConfig{
		tokenProvider: failingRefreshProvider(&providerCalls, nil, "boom"),
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.invalid/v1/x", nil)
	require.NoError(t, err)

	resp, err := rt.RoundTrip(req)
	require.NoError(t, err)
	require.NotNil(t, resp)

	defer resp.Body.Close()

	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	span.End()

	spans := recorder.Ended()
	require.Len(t, spans, 1)

	var panicAttrs map[string]string

	for _, event := range spans[0].Events() {
		if event.Name != obsruntime.PanicSpanEventName {
			continue
		}

		panicAttrs = make(map[string]string, len(event.Attributes))
		for _, kv := range event.Attributes {
			panicAttrs[string(kv.Key)] = kv.Value.AsString()
		}
	}

	require.NotNil(t, panicAttrs, "the refresh panic must be recorded on the request's span")
	assert.Equal(t, "midaz-sdk", panicAttrs["panic.component"])
	assert.Equal(t, "auth.token_refresh", panicAttrs["panic.goroutine_name"])
	assert.Equal(t, codes.Error, spans[0].Status().Code)
}

// refreshGate is a token provider whose post-401 exchange blocks until the
// test releases it. The first call per request (auth injection) returns the
// stale token; the exchange is detected through the invalidator.
type refreshGate struct {
	refreshing atomic.Bool
	exchanges  atomic.Int32

	// Recorded inside the exchange; read only after done is closed.
	invalidatorValue any
	providerValue    any
	providerErrAfter error
	started          chan struct{}
	release          chan struct{}
	done             chan struct{}
	once             sync.Once
	doneOnce         sync.Once
}

func newRefreshGate() *refreshGate {
	return &refreshGate{
		started: make(chan struct{}),
		release: make(chan struct{}),
		done:    make(chan struct{}),
	}
}

func (g *refreshGate) open() { g.once.Do(func() { close(g.release) }) }

func (g *refreshGate) invalidate(ctx context.Context) {
	g.invalidatorValue = ctx.Value(leaderValueKey{})
	g.refreshing.Store(true)
}

func (g *refreshGate) provide(ctx context.Context) (string, error) {
	if !g.refreshing.Load() {
		return "stale-token", nil
	}

	if g.exchanges.Add(1) == 1 {
		close(g.started)
	}

	<-g.release

	g.providerValue = ctx.Value(leaderValueKey{})
	g.providerErrAfter = ctx.Err()

	defer g.doneOnce.Do(func() { close(g.done) })

	return "fresh-token", nil
}

func waitOrFail(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()

	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// TestAuthRefreshRoundTripper_RefreshOwnDeadline verifies that a request whose
// own deadline expires, or that is cancelled, while it waits for the refresh
// gets its own context error, with the 401 closed.
func TestAuthRefreshRoundTripper_RefreshOwnDeadline(t *testing.T) {
	tests := []struct {
		name string
		// newCtx returns the request context and a function that ends it
		// once the exchange is in flight (nil when the context ends by itself).
		newCtx  func() (context.Context, context.CancelFunc, func())
		wantErr error
	}{
		{
			name: "deadline",
			newCtx: func() (context.Context, context.CancelFunc, func()) {
				ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)

				return ctx, cancel, nil
			},
			wantErr: context.DeadlineExceeded,
		},
		{
			name: "cancellation",
			newCtx: func() (context.Context, context.CancelFunc, func()) {
				ctx, cancel := context.WithCancel(context.Background())

				return ctx, cancel, cancel
			},
			wantErr: context.Canceled,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gate := newRefreshGate()
			t.Cleanup(gate.open)

			body := newTrackedBody("unauthorized-payload")
			base := unauthorizedTransport(body)

			rt := newAuthRefreshRoundTripper(base, authRoundTripperConfig{
				tokenProvider:    gate.provide,
				tokenInvalidator: gate.invalidate,
			})

			ctx, cancel, end := tt.newCtx()
			defer cancel()

			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://example.invalid/v1/x", nil)
			require.NoError(t, err)

			var (
				resp    *http.Response
				callErr error
			)

			returned := make(chan struct{})

			go func() {
				defer close(returned)

				resp, callErr = rt.RoundTrip(req) //nolint:bodyclose // closed through the tracked body below
			}()

			if end != nil {
				waitOrFail(t, gate.started, "the exchange to start")
				end()
			}

			waitOrFail(t, returned, "RoundTrip to return on its own context ending")

			require.Error(t, callErr)
			require.ErrorIs(t, callErr, tt.wantErr)
			assert.Nil(t, resp)
			assert.True(t, body.drained())
			assert.True(t, body.closed.Load())
			assert.EqualValues(t, 1, atomic.LoadInt32(&base.calls))

			// The fake exchange ignores its cancel; let it finish and wait for it.
			waitOrFail(t, gate.started, "the exchange to start")
			gate.open()
			waitOrFail(t, gate.done, "the exchange to finish")
		})
	}
}

// TestAuthRefreshRoundTripper_RefreshFlightTimeout verifies that the shared
// exchange is bounded: a provider that only returns on ctx.Done ends with a
// context error (without the token type), and the original 401 is kept.
func TestAuthRefreshRoundTripper_RefreshFlightTimeout(t *testing.T) {
	var (
		refreshing atomic.Bool
		providerEr = make(chan error, 1)
	)

	body := newTrackedBody("unauthorized-payload")
	base := unauthorizedTransport(body)

	rt := newAuthRefreshRoundTripper(base, authRoundTripperConfig{
		tokenInvalidator: func(context.Context) { refreshing.Store(true) },
		tokenProvider: func(ctx context.Context) (string, error) {
			if !refreshing.Load() {
				return "stale-token", nil
			}

			<-ctx.Done()
			providerEr <- ctx.Err()

			return "", ctx.Err()
		},
	})
	rt.flightTimeout = 20 * time.Millisecond

	req, err := http.NewRequest(http.MethodGet, "http://example.invalid/v1/x", nil)
	require.NoError(t, err)

	var (
		resp    *http.Response
		callErr error
	)

	returned := make(chan struct{})

	go func() {
		defer close(returned)

		resp, callErr = rt.RoundTrip(req) //nolint:bodyclose // the 401 is handed back; asserted below
	}()

	waitOrFail(t, returned, "RoundTrip to return after the flight timeout")

	select {
	case flightErr := <-providerEr:
		require.ErrorIs(t, flightErr, context.DeadlineExceeded)
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not observe the flight deadline")
	}

	require.NoError(t, callErr)
	require.NotNil(t, resp)
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	cause := refreshCauseFromResponse(resp)
	require.Error(t, cause)
	require.ErrorIs(t, cause, context.DeadlineExceeded)
}

// A hung refresh exchange that its only request gave up on must not hold the
// next call.
func TestAuthRefreshRoundTripper_AbandonedRefreshIsNotJoined(t *testing.T) {
	var exchanges atomic.Int32

	hung := make(chan struct{})

	accessManager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := exchanges.Add(1)
		if n == 2 {
			// The body must be read for the server to see the client leave.
			_, _ = io.Copy(io.Discard, r.Body)

			close(hung)
			<-r.Context().Done()

			return
		}

		_, _ = fmt.Fprintf(w, `{"accessToken":"token-%d","expiresIn":3600}`, n)
	}))
	t.Cleanup(accessManager.Close)

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer token-1" {
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	t.Cleanup(api.Close)

	mgr := auth.AccessManager{Enabled: true, Address: accessManager.URL, ClientID: "abandoned-client", ClientSecret: "abandoned-secret"}
	rt := newAuthRefreshRoundTripper(http.DefaultTransport, authRoundTripperConfig{
		tokenProvider: func(ctx context.Context) (string, error) {
			return auth.GetTokenFromAccessManager(ctx, mgr, accessManager.Client())
		},
		tokenInvalidator: func(ctx context.Context) { auth.InvalidateAccessManagerTokenContext(ctx, mgr) },
	})

	call := func(ctx context.Context) (int, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, api.URL, nil)
		require.NoError(t, err)

		resp, err := rt.RoundTrip(req)
		if err != nil {
			return 0, err
		}
		defer func() { require.NoError(t, resp.Body.Close()) }()

		return resp.StatusCode, nil
	}

	first, giveUp := context.WithCancel(context.Background())
	go func() {
		<-hung
		giveUp()
	}()

	_, err := call(first)
	require.ErrorIs(t, err, context.Canceled)

	second, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	status, err := call(second)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, status)
	assert.EqualValues(t, 3, exchanges.Load())
}

// A refresh exchange that hung past the threshold must not hold a later call,
// even while another request of the same 401 burst still waits on it.
func TestAuthRefreshRoundTripper_HungRefreshExchangeIsNotJoined(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var exchanges atomic.Int32

		client := &http.Client{Transport: refreshCauseRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			n := exchanges.Add(1)
			if n == 2 {
				<-req.Context().Done()

				return nil, req.Context().Err()
			}

			body := fmt.Sprintf(`{"accessToken":"token-%d","expiresIn":3600}`, n)

			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}

		mgr := auth.AccessManager{Enabled: true, Address: "http://localhost:4000", ClientID: "burst-client", ClientSecret: "burst-secret"}
		auth.InvalidateAccessManagerToken(mgr)

		// Holds the 401s until both requests of the burst have sent.
		unauthorized := make(chan struct{})
		api := refreshCauseRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			status := http.StatusOK
			if r.Header.Get("Authorization") == "Bearer token-1" {
				<-unauthorized

				status = http.StatusUnauthorized
			}

			return &http.Response{StatusCode: status, Body: http.NoBody, Request: r}, nil
		})
		rt := newAuthRefreshRoundTripper(api, authRoundTripperConfig{
			tokenProvider: func(ctx context.Context) (string, error) {
				return auth.GetTokenFromAccessManager(ctx, mgr, client)
			},
			tokenInvalidator: func(ctx context.Context) { auth.InvalidateAccessManagerTokenContext(ctx, mgr) },
		})

		call := func(timeout time.Duration) (int, error) {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()

			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://api.invalid", nil)
			if err != nil {
				return 0, err
			}

			resp, err := rt.RoundTrip(req)
			if err != nil {
				return 0, err
			}

			return resp.StatusCode, resp.Body.Close()
		}

		start := func(timeout time.Duration) <-chan error {
			result := make(chan error, 1)

			go func() {
				_, err := call(timeout)
				result <- err
			}()

			synctest.Wait()

			return result
		}

		a, b := start(6*time.Second), start(25*time.Second)

		close(unauthorized)
		require.ErrorIs(t, <-a, context.DeadlineExceeded)

		status, err := call(10 * time.Second)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, status)
		assert.EqualValues(t, 3, exchanges.Load())

		require.ErrorIs(t, <-b, context.DeadlineExceeded)
	})
}

// TestAuthRefreshRoundTripper_RefreshLeaderDeadlineDoesNotLeak verifies that
// the deadline of the request that started a shared refresh ends only its own
// wait: a second request joined to the same exchange still gets the new token.
func TestAuthRefreshRoundTripper_RefreshLeaderDeadlineDoesNotLeak(t *testing.T) {
	gate := newRefreshGate()
	t.Cleanup(gate.open)

	var (
		mu    sync.Mutex
		auths []string
	)

	followerAtKey := make(chan struct{})
	followerAtBase := make(chan struct{})

	base := &countingRoundTripper{response: func(req *http.Request) *http.Response {
		mu.Lock()
		auths = append(auths, req.Header.Get("Authorization"))
		mu.Unlock()

		if req.Context().Value(followerKey{}) != nil && req.Header.Get("Authorization") == "Bearer stale-token" {
			// The follower holds its 401 back until the leader's exchange is
			// in flight, so it joins that exchange instead of starting one.
			close(followerAtBase)

			select {
			case <-gate.started:
			case <-time.After(5 * time.Second):
			}
		}

		if req.Header.Get("Authorization") == "Bearer fresh-token" {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok"))}
		}

		return &http.Response{StatusCode: http.StatusUnauthorized, Body: io.NopCloser(strings.NewReader("401"))}
	}}

	rt := newAuthRefreshRoundTripper(base, authRoundTripperConfig{
		tokenProvider:    gate.provide,
		tokenInvalidator: gate.invalidate,
		refreshKey: func(ctx context.Context) (string, error) {
			if ctx.Value(followerKey{}) != nil {
				close(followerAtKey)
			}

			return "same-credential", nil
		},
	})

	var wg sync.WaitGroup

	followerCtx := context.WithValue(context.Background(), followerKey{}, true)

	followerReq, err := http.NewRequestWithContext(followerCtx, http.MethodGet, "http://example.invalid/v1/follower", nil)
	require.NoError(t, err)

	var (
		leaderResp, followerResp *http.Response
		leaderErr, followerErr   error
	)

	// The follower authenticates first (the provider is not gated yet) and
	// parks in the base transport; the leader then starts the exchange.
	wg.Add(1)

	go func() {
		defer wg.Done()

		followerResp, followerErr = rt.RoundTrip(followerReq) //nolint:bodyclose // closed through defer followerResp.Body.Close() below
	}()

	waitOrFail(t, followerAtBase, "the follower to reach the base transport")

	leaderCtx, cancelLeader := context.WithTimeout(
		context.WithValue(context.Background(), leaderValueKey{}, "leader-credential"), 200*time.Millisecond)
	defer cancelLeader()

	leaderReq, err := http.NewRequestWithContext(leaderCtx, http.MethodGet, "http://example.invalid/v1/leader", nil)
	require.NoError(t, err)

	wg.Add(1)

	go func() {
		defer wg.Done()

		leaderResp, leaderErr = rt.RoundTrip(leaderReq) //nolint:bodyclose // asserted nil below
	}()

	// The follower's 401 is released once the leader's exchange is blocked,
	// so it reaches the shared refresh while that exchange is in flight.
	waitOrFail(t, gate.started, "the leader's exchange to start")
	waitOrFail(t, followerAtKey, "the follower to reach the refresh")

	// Wait for the leader to give up on its own deadline, then release.
	require.Eventually(t, func() bool { return leaderCtx.Err() != nil }, 5*time.Second, time.Millisecond)
	gate.open()

	allDone := make(chan struct{})

	go func() {
		wg.Wait()
		close(allDone)
	}()

	waitOrFail(t, allDone, "both requests to return")
	waitOrFail(t, gate.done, "the exchange to finish")

	require.Error(t, leaderErr)
	require.ErrorIs(t, leaderErr, context.DeadlineExceeded)
	assert.Nil(t, leaderResp)

	require.NoError(t, followerErr)
	require.NotNil(t, followerResp)

	defer followerResp.Body.Close()

	assert.Equal(t, http.StatusOK, followerResp.StatusCode)
	assert.EqualValues(t, 1, gate.exchanges.Load(), "both requests must share one exchange")

	// The shared exchange is detached from the leader's deadline but keeps its
	// context values (a CredentialSource reads them).
	require.NoError(t, gate.providerErrAfter, "the leader's deadline must not reach the shared exchange")
	assert.Equal(t, "leader-credential", gate.invalidatorValue)
	assert.Equal(t, "leader-credential", gate.providerValue)

	mu.Lock()
	defer mu.Unlock()

	assert.Contains(t, auths, "Bearer fresh-token", "the follower replay must carry the new token")
	assert.Equal(t, 1, countOf(auths, "Bearer fresh-token"), "auths=%v", auths)
}

type followerKey struct{}

// leaderValueKey carries a value on the leader request context, standing in for
// what a CredentialSource reads from it.
type leaderValueKey struct{}

func countOf(values []string, want string) int {
	n := 0

	for _, v := range values {
		if v == want {
			n++
		}
	}

	return n
}

// TestEntity_Planes_NilSafe pins the nil-receiver contract on the Planes
// accessor: a nil *Entity returns nil rather than panicking.
func TestEntity_Planes_NilSafe(t *testing.T) {
	var e *Entity
	if got := e.Planes(); got != nil {
		t.Fatalf("(*Entity)(nil).Planes() = %v, want nil", got)
	}
}
