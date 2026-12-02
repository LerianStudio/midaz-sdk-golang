package entities_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v4/entities"
	"github.com/LerianStudio/midaz-sdk-golang/v4/models"
	"github.com/LerianStudio/midaz-sdk-golang/v4/pkg/auth"
	"github.com/LerianStudio/midaz-sdk-golang/v4/pkg/config"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v4/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v4/pkg/retry"
	"github.com/stretchr/testify/require"
)

type refreshCase struct {
	status, retries, attempts int
	policy                    *bool
}

func TestRefreshPreservesNativeFailure(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			testRefreshFailure(t, refreshCase{status: status, attempts: 1})
		})
	}
}

func TestRefreshFailureCustomRetryPolicy(t *testing.T) {
	no, yes := false, true
	for name, tc := range map[string]refreshCase{
		"stop on 503":  {status: http.StatusServiceUnavailable, retries: 1, attempts: 1, policy: &no},
		"retry on 403": {status: http.StatusForbidden, retries: 1, attempts: 2, policy: &yes},
	} {
		t.Run(name, func(t *testing.T) { testRefreshFailure(t, tc) })
	}
}

func testRefreshFailure(t *testing.T, tc refreshCase) {
	t.Helper()
	var mu sync.Mutex
	var events []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		code := http.StatusUnauthorized
		if r.Method == http.MethodPost && r.URL.Path == "/v1/login/oauth/access_token" {
			code = tc.status
			if len(events) == 0 {
				code = http.StatusOK
			}
		}
		events = append(events, fmt.Sprintf("%s %s %d", r.Method, r.URL.Path, code))
		w.WriteHeader(code)
		if code == http.StatusOK {
			_, _ = w.Write([]byte(`{"accessToken":"synthetic","tokenType":"Bearer","expiresAt":"2099-01-01T00:00:00Z"}`))
		}
	}))
	defer srv.Close()
	cfg, err := config.NewConfig(config.WithBaseURL(srv.URL), config.WithAccessManager(auth.AccessManager{Address: srv.URL, ClientID: "synthetic", ClientSecret: "synthetic"}))
	require.NoError(t, err)
	entity, err := entities.NewEntityWithConfigContext(context.Background(), cfg)
	require.NoError(t, err)
	client := entity.GetEntityHTTPClient()
	require.NoError(t, client.WithRetryOptions(retry.WithMaxRetries(tc.retries), retry.WithInitialDelay(time.Millisecond)))
	policyCalls := 0
	if tc.policy != nil {
		client.SetCustomRetryPolicy(func(resp *http.Response, err error) bool {
			policyCalls++
			assertRefreshFailure(t, err, tc.status)
			if resp == nil || resp.StatusCode != http.StatusUnauthorized {
				t.Error("custom retry policy did not receive the unauthorized response")
			}
			return *tc.policy
		})
	}
	_, err = entity.Organizations.ListOrganizations(context.Background(), models.OrganizationsListOpts{})
	assertRefreshFailure(t, err, tc.status)
	mu.Lock()
	observed := append([]string(nil), events...)
	mu.Unlock()
	expected := make([]string, 0, 1+2*tc.attempts)
	expected = append(expected, "POST /v1/login/oauth/access_token 200")
	for range tc.attempts {
		expected = append(expected, "GET /v1/organizations 401", fmt.Sprintf("POST /v1/login/oauth/access_token %d", tc.status))
	}
	if fmt.Sprint(observed) != fmt.Sprint(expected) {
		t.Errorf("exchanges: got %v, want %v", observed, expected)
	}
	if tc.policy != nil && policyCalls != tc.attempts {
		t.Errorf("policy calls: got %d, want %d", policyCalls, tc.attempts)
	}
}

func assertRefreshFailure(t *testing.T, err error, status int) {
	t.Helper()
	var tokenErr *auth.AccessManagerTokenRequestError
	if !errors.As(err, &tokenErr) || tokenErr.StatusCode() != status || !auth.IsAccessManagerTokenFetchError(err) {
		t.Errorf("refresh cause not preserved: error type %T, want token request status %d", err, status)
	}
	actual, ok := sdkerrors.ActualHTTPStatus(err)
	if !ok || actual != status {
		t.Errorf("actual HTTP status: got %d, present %t, want %d", actual, ok, status)
	}
	if !sdkerrors.HTTPRequestSent(err) || !sdkerrors.HTTPResponseReceived(err) {
		t.Error("upstream request and response metadata not preserved")
	}
}
