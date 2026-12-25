package auth

import (
	"context"
	"encoding/json"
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
)

func TestGetTokenFromAccessManager_ValidatesEnabledCredentialsAndClient(t *testing.T) {
	tests := []struct {
		name       string
		mgr        AccessManager
		client     *http.Client
		wantError  string
		wantReason string
		wantScheme string
		wantHost   string
	}{
		{name: "disabled auth", mgr: AccessManager{Enabled: false}, client: http.DefaultClient, wantError: "plugin authentication is not enabled", wantReason: "auth_disabled"},
		{name: "missing address", mgr: AccessManager{Enabled: true, ClientID: "client", ClientSecret: "secret"}, client: http.DefaultClient, wantError: "plugin auth address is required", wantReason: "missing_address"},
		{name: "missing client id", mgr: AccessManager{Enabled: true, Address: "http://localhost:4000", ClientSecret: "secret"}, client: http.DefaultClient, wantError: "client id is required", wantReason: "missing_client_id"},
		{name: "missing client secret", mgr: AccessManager{Enabled: true, Address: "http://localhost:4000", ClientID: "client"}, client: http.DefaultClient, wantError: "client secret is required", wantReason: "missing_client_secret"},
		{name: "nil http client", mgr: AccessManager{Enabled: true, Address: "http://localhost:4000", ClientID: "client", ClientSecret: "secret"}, client: nil, wantError: "HTTP client cannot be nil", wantReason: "nil_http_client", wantScheme: "http", wantHost: "localhost:4000"},
		{name: "malformed endpoint", mgr: AccessManager{Enabled: true, Address: "https://auth.example.com/%zz", ClientID: "client", ClientSecret: "secret"}, client: http.DefaultClient, wantError: "invalid plugin auth address", wantReason: "malformed_endpoint"},
		{name: "missing scheme", mgr: AccessManager{Enabled: true, Address: "auth.example.com", ClientID: "client", ClientSecret: "secret"}, client: http.DefaultClient, wantError: "must include scheme", wantReason: "missing_scheme"},
		{name: "missing host", mgr: AccessManager{Enabled: true, Address: "https:///auth", ClientID: "client", ClientSecret: "secret"}, client: http.DefaultClient, wantError: "must include host", wantReason: "missing_host", wantScheme: "https"},
		{name: "userinfo", mgr: AccessManager{Enabled: true, Address: "https://user:pass@auth.example.com", ClientID: "client", ClientSecret: "secret"}, client: http.DefaultClient, wantError: "must not include user information", wantReason: "userinfo_not_allowed", wantScheme: "https", wantHost: "auth.example.com"},
		{name: "invalid scheme", mgr: AccessManager{Enabled: true, Address: "ftp://auth.example.com", ClientID: "client", ClientSecret: "secret"}, client: http.DefaultClient, wantError: "unsupported URL scheme", wantReason: "invalid_scheme", wantScheme: "ftp", wantHost: "auth.example.com"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := GetTokenFromAccessManager(context.Background(), tt.mgr, tt.client)
			require.Error(t, err)
			require.Contains(t, err.Error(), tt.wantError)

			var tokenErr *AccessManagerTokenRequestError
			require.ErrorAs(t, err, &tokenErr)
			require.Equal(t, accessManagerTokenRequestOperation, tokenErr.Operation)
			require.Equal(t, accessManagerTokenFetchPhase, tokenErr.Phase)
			require.True(t, tokenErr.LocalValidationFailed)
			require.False(t, tokenErr.HTTPRequestSent)
			require.Equal(t, tt.wantReason, tokenErr.ValidationReason)
			require.Equal(t, tt.wantScheme, tokenErr.EndpointScheme)
			require.Equal(t, tt.wantHost, tokenErr.EndpointHost)
			require.NotContains(t, err.Error(), "super-secret-value")
			require.NotContains(t, err.Error(), "user:pass")
			require.NotContains(t, err.Error(), "Authorization")
		})
	}
}

func TestGetTokenFromAccessManager_NormalizesTrailingSlash(t *testing.T) {
	var seenPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path

		w.Header().Set("Content-Type", "application/json")

		if err := json.NewEncoder(w).Encode(TokenResponse{AccessToken: "token", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)}); err != nil {
			t.Errorf("encode token response: %v", err)
		}
	}))
	defer srv.Close()

	mgr := AccessManager{Enabled: true, Address: srv.URL + "/", ClientID: "client", ClientSecret: "secret"}
	InvalidateAccessManagerToken(mgr)
	token, err := GetTokenFromAccessManager(context.Background(), mgr, srv.Client())
	require.NoError(t, err)
	require.Equal(t, "token", token)
	require.Equal(t, "/v1/login/oauth/access_token", seenPath)
}

func TestGetTokenFromAccessManager_BoundsResponseBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)

		_, err := w.Write(make([]byte, maxAccessManagerResponseBodyBytes+1))
		if err != nil {
			t.Errorf("write response body: %v", err)
		}
	}))
	defer srv.Close()

	mgr := AccessManager{Enabled: true, Address: srv.URL, ClientID: "client", ClientSecret: "secret"}
	InvalidateAccessManagerToken(mgr)
	_, err := GetTokenFromAccessManager(context.Background(), mgr, srv.Client())
	require.Error(t, err)
	require.Contains(t, err.Error(), "response body exceeds")
}

func TestGetTokenFromAccessManager_CachesTokenUntilRefreshWindow(t *testing.T) {
	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		call := calls.Add(1)

		w.Header().Set("Content-Type", "application/json")

		// Use fmt.Sprintf so call counts above 9 still produce a sensible
		// token string. The previous expression — "token-" + string('0'+call)
		// — relied on rune arithmetic and only worked for single-digit
		// values, which silently corrupted assertions on higher counts.
		if err := json.NewEncoder(w).Encode(TokenResponse{AccessToken: fmt.Sprintf("token-%d", call), ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)}); err != nil {
			t.Errorf("encode token response: %v", err)
		}
	}))
	defer srv.Close()

	mgr := AccessManager{Enabled: true, Address: srv.URL, ClientID: "client", ClientSecret: "secret"}
	InvalidateAccessManagerToken(mgr)
	first, err := GetTokenFromAccessManager(context.Background(), mgr, srv.Client())
	require.NoError(t, err)
	second, err := GetTokenFromAccessManager(context.Background(), mgr, srv.Client())
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.Equal(t, int32(1), calls.Load())
}

func TestGetTokenFromAccessManager_CachesAccessManagerExpiresIn(t *testing.T) {
	tests := []struct {
		name      string
		expiry    string
		exchanges int32
	}{
		{name: "expiresIn seconds is cached", expiry: `,"expiresIn":3600`, exchanges: 1},
		{name: "no expiry is never cached", expiry: "", exchanges: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls atomic.Int32

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"accessToken":"token-%d","tokenType":"Bearer"%s}`, calls.Add(1), tt.expiry)
			}))
			defer srv.Close()

			mgr := AccessManager{Enabled: true, Address: srv.URL, ClientID: "client", ClientSecret: "secret"}
			InvalidateAccessManagerToken(mgr)

			for range 2 {
				_, err := GetTokenFromAccessManager(context.Background(), mgr, srv.Client())
				require.NoError(t, err)
			}

			require.Equal(t, tt.exchanges, calls.Load())
		})
	}
}

func TestGetTokenFromAccessManager_BoundsLongCallerDeadlineForSingleflightRequest(t *testing.T) {
	deadline := time.Now().Add(time.Hour)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	var gotDeadline time.Time
	var hasDeadline bool
	client := &http.Client{Transport: accessManagerRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		gotDeadline, hasDeadline = req.Context().Deadline()
		return accessManagerTokenResponse(req), nil
	})}

	mgr := AccessManager{Enabled: true, Address: "http://localhost:4000", ClientID: "deadline-client", ClientSecret: "deadline-secret"}
	InvalidateAccessManagerToken(mgr)

	token, err := GetTokenFromAccessManager(ctx, mgr, client)

	require.NoError(t, err)
	require.Equal(t, "token", token)
	require.True(t, hasDeadline)
	require.WithinDuration(t, time.Now().Add(accessManagerTokenRequestTimeout), gotDeadline, time.Second)
	require.True(t, gotDeadline.Before(deadline))
}

// joinSignalContext closes joined the first time Done is asked for, which
// GetTokenFromAccessManager does once it is waiting on the shared exchange.
type joinSignalContext struct {
	context.Context

	once   *sync.Once
	joined chan struct{}
}

func (c joinSignalContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.joined) })

	return c.Context.Done()
}

func TestGetTokenFromAccessManager_CancelledCallerDoesNotAbortTheSharedExchange(t *testing.T) {
	received := make(chan struct{}, 2)
	release := make(chan struct{})
	client := &http.Client{Transport: accessManagerRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		received <- struct{}{}

		select {
		case <-release:
			return accessManagerTokenResponse(req), nil
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	})}

	mgr := AccessManager{Enabled: true, Address: "http://localhost:4000", ClientID: "shared-client", ClientSecret: "shared-secret"}
	InvalidateAccessManagerToken(mgr)

	firstCtx, cancelFirst := context.WithCancel(context.Background())
	defer cancelFirst()

	firstErr := make(chan error, 1)

	go func() {
		_, err := GetTokenFromAccessManager(firstCtx, mgr, client)
		firstErr <- err
	}()

	<-received

	second := joinSignalContext{Context: context.Background(), once: &sync.Once{}, joined: make(chan struct{})}
	secondToken := make(chan string, 1)
	secondErr := make(chan error, 1)

	go func() {
		token, err := GetTokenFromAccessManager(second, mgr, client)
		secondToken <- token
		secondErr <- err
	}()

	<-second.joined
	cancelFirst()
	require.ErrorIs(t, <-firstErr, context.Canceled)
	close(release)

	require.NoError(t, <-secondErr)
	require.Equal(t, "token", <-secondToken)
}

func TestGetTokenFromAccessManager_OnlyTheAbandonedExchangeIsReplaced(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hung, slow := make(chan struct{}), make(chan struct{})

		var calls atomic.Int32

		client := &http.Client{Transport: accessManagerRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			switch calls.Add(1) {
			case 1:
				<-hung

				// An error caches nothing into a later run of this test.
				return nil, context.Canceled
			case 2:
				<-slow
			}

			return accessManagerTokenResponse(req), nil
		})}

		mgr := AccessManager{Enabled: true, Address: "http://localhost:4000", ClientID: "hung-client", ClientSecret: "hung-secret"}
		InvalidateAccessManagerToken(mgr)

		join := joiner(t, mgr, client)

		cancelA, resultA := join()
		cancelB, resultB := join()
		_, resultE := join()

		// Past the hang threshold, the next caller replaces the exchange.
		time.Sleep(6 * time.Second)
		cancelA()
		require.ErrorIs(t, <-resultA, context.Canceled)

		_, resultC := join()
		require.Equal(t, int32(2), calls.Load())

		// B still waits on the first exchange: giving up must not drop the second.
		cancelB()
		require.ErrorIs(t, <-resultB, context.Canceled)

		// Nor must the first exchange ending while the second is open.
		close(hung)
		require.Error(t, <-resultE)

		_, resultD := join()

		close(slow)
		require.NoError(t, <-resultC)
		require.NoError(t, <-resultD)
		require.Equal(t, int32(2), calls.Load())
	})
}

// joiner starts callers with a one minute deadline and returns once each waits.
func joiner(t *testing.T, mgr AccessManager, client *http.Client) func() (context.CancelFunc, <-chan error) {
	t.Helper()

	return func() (context.CancelFunc, <-chan error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		t.Cleanup(cancel)

		result := make(chan error, 1)

		go func() {
			_, err := GetTokenFromAccessManager(ctx, mgr, client)
			result <- err
		}()

		synctest.Wait()

		return cancel, result
	}
}

func TestGetTokenFromAccessManager_ShortDeadlinesDoNotReplaceAYoungExchange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slow := make(chan struct{})

		var calls atomic.Int32

		client := &http.Client{Transport: accessManagerRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls.Add(1)
			<-slow

			return accessManagerTokenResponse(req), nil
		})}

		mgr := AccessManager{Enabled: true, Address: "http://localhost:4000", ClientID: "mixed-client", ClientSecret: "mixed-secret"}
		InvalidateAccessManagerToken(mgr)

		_, long := joiner(t, mgr, client)()

		for range 4 {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			_, err := GetTokenFromAccessManager(ctx, mgr, client)

			cancel()
			require.ErrorIs(t, err, context.DeadlineExceeded)
		}

		close(slow)
		require.NoError(t, <-long)
		require.Equal(t, int32(1), calls.Load())
	})
}

func TestGetTokenFromAccessManager_APanickingExchangeReleasesItsCallers(t *testing.T) {
	var calls atomic.Int32

	client := &http.Client{Transport: accessManagerRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			panic("transport boom")
		}

		return accessManagerTokenResponse(req), nil
	})}

	mgr := AccessManager{Enabled: true, Address: "http://localhost:4000", ClientID: "panic-client", ClientSecret: "panic-secret"}
	InvalidateAccessManagerToken(mgr)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	_, err := GetTokenFromAccessManager(ctx, mgr, client)
	require.Error(t, err)
	require.NoError(t, ctx.Err())

	_, err = GetTokenFromAccessManager(ctx, mgr, client)
	require.NoError(t, err)
}

func TestGetTokenFromAccessManager_TheLastCallerToGiveUpCancelsTheExchange(t *testing.T) {
	received, canceled := make(chan struct{}, 1), make(chan struct{}, 1)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })

	client := &http.Client{Transport: accessManagerRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		received <- struct{}{}

		select {
		case <-req.Context().Done():
			canceled <- struct{}{}
		case <-release:
		}

		return nil, context.Canceled
	})}

	mgr := AccessManager{Enabled: true, Address: "http://localhost:4000", ClientID: "left-client", ClientSecret: "left-secret"}
	InvalidateAccessManagerToken(mgr)

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)

	go func() {
		_, err := GetTokenFromAccessManager(ctx, mgr, client)
		result <- err
	}()

	<-received
	cancel()
	require.ErrorIs(t, <-result, context.Canceled)

	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("the abandoned exchange still holds its connection")
	}
}

func TestGetTokenFromAccessManager_DeadContextSendsNoCredential(t *testing.T) {
	received := make(chan struct{}, 1)
	client := &http.Client{Transport: accessManagerRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		received <- struct{}{}

		return accessManagerTokenResponse(req), nil
	})}

	mgr := AccessManager{Enabled: true, Address: "http://localhost:4000", ClientID: "dead-client", ClientSecret: "dead-secret"}
	InvalidateAccessManagerToken(mgr)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := GetTokenFromAccessManager(ctx, mgr, client)
	require.ErrorIs(t, err, context.Canceled)

	select {
	case <-received:
		t.Fatal("a canceled context sent the credential")
	case <-time.After(200 * time.Millisecond):
	}
}

func TestGetTokenFromAccessManager_RejectsInternalHTTPAccessManagerBeforeOutbound(t *testing.T) {
	var called atomic.Bool

	client := &http.Client{Transport: accessManagerRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		called.Store(true)

		return accessManagerTokenResponse(req), nil
	})}

	mgr := AccessManager{
		Enabled:      true,
		Address:      "http://plugin-access-manager-auth.midaz-plugins.svc.cluster.local:4000",
		ClientID:     "internal-client",
		ClientSecret: "internal-secret",
	}
	InvalidateAccessManagerToken(mgr)

	token, err := GetTokenFromAccessManager(context.Background(), mgr, client)

	require.Error(t, err)
	require.Empty(t, token)
	require.False(t, called.Load(), "local URL validation must fail before the caller HTTP client is invoked")

	var tokenErr *AccessManagerTokenRequestError
	require.ErrorAs(t, err, &tokenErr)
	require.Equal(t, "access_manager.token_request", tokenErr.Operation)
	require.Equal(t, "token_fetch", tokenErr.Phase)
	require.Equal(t, "http", tokenErr.EndpointScheme)
	require.Equal(t, "plugin-access-manager-auth.midaz-plugins.svc.cluster.local:4000", tokenErr.EndpointHost)
	require.Equal(t, "/v1/login/oauth/access_token", tokenErr.EndpointPath)
	require.True(t, tokenErr.LocalValidationFailed)
	require.False(t, tokenErr.HTTPRequestSent)
	require.Equal(t, "insecure_scheme", tokenErr.ValidationReason)
	require.Zero(t, tokenErr.StatusCode())

	rendered := err.Error()
	require.Contains(t, rendered, "endpoint=http://plugin-access-manager-auth.midaz-plugins.svc.cluster.local:4000/v1/login/oauth/access_token")
	require.Contains(t, rendered, "httpRequestSent=false")
	require.Contains(t, rendered, "localValidationFailed=true")
	require.Contains(t, rendered, "validationReason=insecure_scheme")
	require.NotContains(t, rendered, "internal-secret")
	require.NotContains(t, rendered, "Bearer")
}

func TestGetTokenFromAccessManager_AllowsInternalHTTPWhenExplicitlyEnabled(t *testing.T) {
	var called atomic.Bool
	var seenScheme, seenHost, seenPath string

	client := &http.Client{Transport: accessManagerRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		called.Store(true)
		seenScheme = req.URL.Scheme
		seenHost = req.URL.Host
		seenPath = req.URL.Path

		return accessManagerTokenResponse(req), nil
	})}

	mgr := AccessManager{
		Enabled:           true,
		Address:           "http://plugin-access-manager-auth.midaz-plugins.svc.cluster.local:4000",
		ClientID:          "internal-client",
		ClientSecret:      "internal-secret",
		AllowInsecureHTTP: true,
	}
	InvalidateAccessManagerToken(mgr)

	token, err := GetTokenFromAccessManager(context.Background(), mgr, client)

	require.NoError(t, err)
	require.Equal(t, "token", token)
	require.True(t, called.Load())
	require.Equal(t, "http", seenScheme)
	require.Equal(t, "plugin-access-manager-auth.midaz-plugins.svc.cluster.local:4000", seenHost)
	require.Equal(t, accessManagerOAuthLoginPath, seenPath)
}

func TestGetTokenFromAccessManager_BlocksCrossOriginRedirectWithCustomPolicy(t *testing.T) {
	var redirected atomic.Bool

	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected.Store(true)
		w.WriteHeader(http.StatusOK)
		_, err := w.Write([]byte(`{"accessToken":"stolen"}`))
		assert.NoError(t, err)
	}))
	defer destination.Close()

	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", destination.URL+accessManagerOAuthLoginPath)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer source.Close()

	client := source.Client()
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return nil
	}

	mgr := AccessManager{
		Enabled:      true,
		Address:      source.URL,
		ClientID:     "redirect-client",
		ClientSecret: "redirect-secret",
	}
	InvalidateAccessManagerToken(mgr)

	token, err := GetTokenFromAccessManager(context.Background(), mgr, client)

	require.Error(t, err)
	require.Empty(t, token)
	require.False(t, redirected.Load(), "cross-origin redirect must not receive Access Manager credentials")
	require.Contains(t, err.Error(), "authenticated redirect")
	require.NotContains(t, err.Error(), "redirect-secret")
}

func TestGetTokenFromAccessManager_AllowsHTTPSAccessManagerWithCallerClient(t *testing.T) {
	var called atomic.Bool
	var seenPath string

	client := &http.Client{Transport: accessManagerRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		called.Store(true)
		seenPath = req.URL.Path

		return accessManagerTokenResponse(req), nil
	})}

	mgr := AccessManager{
		Enabled:      true,
		Address:      "https://auth.stg.lerian.io",
		ClientID:     "internal-client",
		ClientSecret: "internal-secret",
	}
	InvalidateAccessManagerToken(mgr)

	token, err := GetTokenFromAccessManager(context.Background(), mgr, client)

	require.NoError(t, err)
	require.True(t, called.Load())
	require.Equal(t, "/v1/login/oauth/access_token", seenPath)
	require.Equal(t, "token", token)
}

type accessManagerRoundTripFunc func(*http.Request) (*http.Response, error)

func (fn accessManagerRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func accessManagerTokenResponse(req *http.Request) *http.Response {
	body := `{"accessToken":"token","expiresAt":"` + time.Now().Add(time.Hour).Format(time.RFC3339) + `"}`
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
}
