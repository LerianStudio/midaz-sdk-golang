package entities

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/auth"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// planeTestRetryOptions returns a VALID retry policy with retries DISABLED
// (MaxRetries=0). Facade unit tests assert decode/paging/error-mapping logic,
// not retry timing; the retry round tripper is exercised directly in
// retry_roundtripper_test.go. Disabling retries in the shared plane-client test
// harness keeps facade tests single-attempt and deterministic — the same
// behavior they had before the plane path gained a retry layer.
func planeTestRetryOptions() retry.Options {
	return retry.Options{
		MaxRetries:    0,
		InitialDelay:  time.Millisecond,
		MaxDelay:      time.Millisecond,
		BackoffFactor: 2.0,
	}
}

// TestNewPlaneClients_ListOrganizationsRoundTrip is the Phase 1 milestone: the
// two-plane builder produces a ledger *ClientWithResponses whose typed
// ListOrganizations round-trips end-to-end against an httptest server, with
// the shared Bearer token injected by the auth round tripper.
func TestNewPlaneClients_ListOrganizationsRoundTrip(t *testing.T) {
	var gotAuth, gotPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"items":[],"limit":10}`))
	}))
	defer srv.Close()

	planes, err := newPlaneClients(planeClientsConfig{
		ledgerURL: srv.URL,
		tracerURL: srv.URL + "/v1",
		auth: authRoundTripperConfig{
			tokenProvider: func(context.Context) (string, error) { return "tok-1", nil },
		},
		httpClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("newPlaneClients: %v", err)
	}
	if planes.Ledger == nil || planes.Tracer == nil {
		t.Fatalf("both plane clients must be non-nil, got ledger=%v tracer=%v", planes.Ledger, planes.Tracer)
	}

	limit := "10"
	resp, err := planes.Ledger.ListOrganizationsWithResponse(context.Background(), &genledger.ListOrganizationsParams{Limit: &limit})
	if err != nil {
		t.Fatalf("ListOrganizationsWithResponse: %v", err)
	}
	if resp.StatusCode() != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", resp.StatusCode(), string(resp.Body))
	}
	if gotAuth != "Bearer tok-1" {
		t.Fatalf("Authorization = %q, want %q", gotAuth, "Bearer tok-1")
	}
	if gotPath != "/v1/organizations" {
		t.Fatalf("request path = %q, want /v1/organizations", gotPath)
	}
}

// TestNewPlaneClients_ZeroDelayPreservesMaxRetries proves F4: a caller that
// intentionally sets MaxRetries=0 but leaves the delays zero must NOT get
// MaxRetries resurrected to the default (3) by the fallback. A persistent 503
// on a GET must therefore be a single attempt.
func TestNewPlaneClients_ZeroDelayPreservesMaxRetries(t *testing.T) {
	var count int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&count, 1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"title":"unavailable"}`))
	}))
	defer srv.Close()

	planes, err := newPlaneClients(planeClientsConfig{
		ledgerURL: srv.URL,
		tracerURL: srv.URL + "/v1",
		auth: authRoundTripperConfig{
			tokenProvider: func(context.Context) (string, error) { return "tok-1", nil },
		},
		httpClient:   srv.Client(),
		retryOptions: retry.Options{MaxRetries: 0, InitialDelay: 0}, // MaxRetries intentional, delays unset
	})
	if err != nil {
		t.Fatalf("newPlaneClients: %v", err)
	}

	_, _ = planes.Tracer.ListRulesWithResponse(context.Background(), nil)

	if got := atomic.LoadInt32(&count); got != 1 {
		t.Fatalf("request count = %d, want 1 (MaxRetries=0 must be preserved, not resurrected to 3)", got)
	}
}

// TestNewPlaneClients_TracerAPIKey verifies the tracer plane uses X-API-Key
// when configured, while the ledger plane still uses the shared Bearer.
func TestNewPlaneClients_TracerAPIKey(t *testing.T) {
	var tracerAuth, tracerAPIKey string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tracerAuth = r.Header.Get("Authorization")
		tracerAPIKey = r.Header.Get("X-API-Key")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer srv.Close()

	planes, err := newPlaneClients(planeClientsConfig{
		ledgerURL: srv.URL,
		tracerURL: srv.URL + "/v1",
		auth: authRoundTripperConfig{
			tokenProvider: func(context.Context) (string, error) { return "tok-1", nil },
		},
		tracerAPIKey: "tracer-key-9",
		httpClient:   srv.Client(),
	})
	if err != nil {
		t.Fatalf("newPlaneClients: %v", err)
	}

	if _, err := planes.Tracer.ListRulesWithResponse(context.Background(), nil); err != nil {
		t.Fatalf("ListRulesWithResponse: %v", err)
	}
	if tracerAPIKey != "tracer-key-9" {
		t.Fatalf("tracer X-API-Key = %q, want %q", tracerAPIKey, "tracer-key-9")
	}
	if tracerAuth != "" {
		t.Fatalf("tracer Authorization = %q, want empty (X-API-Key branch)", tracerAuth)
	}
}

// TestAccessManagerAuthConfig_TokenProviderMarksTokenFetchError checks when the
// token provider marks a failure with auth.ErrAccessManagerTokenFetch: only
// when the error comes from the token request and the caller's context is alive.
func TestAccessManagerAuthConfig_TokenProviderMarksTokenFetchError(t *testing.T) {
	// release is closed before the servers so held handlers return first.
	release := make(chan struct{})
	am := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(am.Close)

	holder := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(holder.Close)
	t.Cleanup(func() { close(release) })

	newProvider := func(t *testing.T, source auth.CredentialSource, address string) func(context.Context) (string, error) {
		t.Helper()

		// The token cache and in-flight sharing are global per credential, so
		// each case gets its own client id.
		pluginAuth := auth.AccessManager{
			Enabled:           true,
			Address:           address,
			AllowInsecureHTTP: true,
			CredentialSource:  source,
		}
		cfg := createMockPluginAuthConfig(pluginAuth)
		provider := accessManagerAuthConfig(cfg, cfg.pluginAuth).tokenProvider
		require.NotNil(t, provider)

		return provider
	}

	credentials := func(t *testing.T) auth.CredentialSource {
		t.Helper()

		return auth.CredentialSourceFunc(func(context.Context) (string, string, error) {
			return t.Name(), "secret-" + t.Name(), nil
		})
	}

	t.Run("token request error with a live context is marked", func(t *testing.T) {
		provider := newProvider(t, credentials(t), am.URL)

		_, err := provider(context.Background())

		require.Error(t, err)
		assert.True(t, auth.IsAccessManagerTokenFetchError(err), "got %v", err)

		var tokenErr *auth.AccessManagerTokenRequestError
		require.ErrorAs(t, err, &tokenErr)
		assert.Equal(t, http.StatusServiceUnavailable, tokenErr.StatusCode())
	})

	t.Run("credential source error is not marked", func(t *testing.T) {
		provider := newProvider(t, auth.CredentialSourceFunc(func(context.Context) (string, string, error) {
			return "", "", errors.New("no credential")
		}), am.URL)

		_, err := provider(context.Background())

		require.Error(t, err)
		assert.False(t, auth.IsAccessManagerTokenFetchError(err), "got %v", err)
	})

	t.Run("context canceled before the request is not marked", func(t *testing.T) {
		provider := newProvider(t, credentials(t), am.URL)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := provider(ctx)

		require.Error(t, err)
		assert.False(t, auth.IsAccessManagerTokenFetchError(err), "got %v", err)
	})

	t.Run("context canceled during the request is not marked", func(t *testing.T) {
		provider := newProvider(t, credentials(t), holder.URL)
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(100*time.Millisecond, cancel)
		t.Cleanup(cancel)

		_, err := provider(ctx)

		require.Error(t, err)
		assert.False(t, auth.IsAccessManagerTokenFetchError(err), "got %v", err)
	})

	t.Run("deadline already expired is not marked", func(t *testing.T) {
		provider := newProvider(t, credentials(t), am.URL)
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		t.Cleanup(cancel)

		_, err := provider(ctx)

		require.Error(t, err)
		assert.False(t, auth.IsAccessManagerTokenFetchError(err), "got %v", err)
	})

	t.Run("deadline expiring during the request is not marked", func(t *testing.T) {
		provider := newProvider(t, credentials(t), holder.URL)
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		t.Cleanup(cancel)

		_, err := provider(ctx)

		require.Error(t, err)
		assert.False(t, auth.IsAccessManagerTokenFetchError(err), "got %v", err)
	})
}

// fakeDeadlineContext reports a fixed deadline and error regardless of time.
type fakeDeadlineContext struct {
	context.Context

	deadline time.Time
	err      error
}

func (c fakeDeadlineContext) Deadline() (time.Time, bool) { return c.deadline, !c.deadline.IsZero() }
func (c fakeDeadlineContext) Err() error                  { return c.err }

func TestMarkTokenFetchError(t *testing.T) {
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	// Deadline already past while Err() is still nil: the timer race.
	racedCtx := fakeDeadlineContext{Context: context.Background(), deadline: time.Now().Add(-time.Second)}

	typed := func(status int, local bool, cause error) error {
		return &auth.AccessManagerTokenRequestError{StatusCodeValue: status, LocalValidationFailed: local, Err: cause}
	}

	tests := []struct {
		name string
		ctx  context.Context
		err  error
		want bool
	}{
		{"503 without context error, live context", context.Background(), typed(503, false, errors.New("bad status")), true},
		{"503 without context error, canceled context", canceledCtx, typed(503, false, errors.New("bad status")), true},
		{"canceled in chain, canceled context", canceledCtx, typed(0, false, context.Canceled), false},
		{"deadline in chain, deadline passed and Err nil", racedCtx, typed(0, false, context.DeadlineExceeded), false},
		{"deadline in chain, live context without deadline", context.Background(), typed(0, false, context.DeadlineExceeded), true},
		{"local validation", context.Background(), typed(0, true, errors.New("missing_client_id")), false},
		{"no token type", context.Background(), errors.New("access manager credential source: boom"), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := markTokenFetchError(tt.ctx, tt.err)

			assert.Equal(t, tt.want, auth.IsAccessManagerTokenFetchError(got), "got %v", got)

			if tt.want {
				var tokenErr *auth.AccessManagerTokenRequestError
				require.ErrorAs(t, got, &tokenErr)
			} else {
				assert.Equal(t, tt.err, got)
			}
		})
	}
}
