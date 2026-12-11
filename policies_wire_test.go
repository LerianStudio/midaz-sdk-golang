package midaz

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPoliciesReachTheTracerPlane pins the route of a policy write through the
// PUBLIC client: the call must reach the Tracer server at /v1/policies/{id}/rules
// with the configured X-API-Key and its JSON body, and never touch the Ledger.
func TestPoliciesReachTheTracerPlane(t *testing.T) {
	const apiKey = "trk-policies-test"

	var method, path, key, body string

	ledgerCalls := 0

	ledger := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		ledgerCalls++

		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ledger.Close()

	tracer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		method, path, key, body = r.Method, r.URL.Path, r.Header.Get("X-API-Key"), string(raw)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"policyId":"p-1","workingRevision":7,"ruleIds":["r-1"],"limitIds":[]}`))
	}))
	defer tracer.Close()

	c, err := New(
		WithConfig(createTestConfig(t)),
		WithLedgerURL(ledger.URL),
		WithTracerURL(tracer.URL+"/v1"),
		WithTracerAPIKey(apiKey),
	)
	require.NoError(t, err)

	got, err := c.Policies.SetRules(context.Background(), "p-1", 7, []string{"r-1"})
	require.NoError(t, err)
	require.Equal(t, []string{"r-1"}, got.RuleIDs)
	require.Equal(t, int64(7), got.WorkingRevision)

	require.Equal(t, http.MethodPut, method)
	require.Equal(t, "/v1/policies/p-1/rules", path)
	require.Equal(t, apiKey, key)
	require.JSONEq(t, `{"ruleIds":["r-1"]}`, body)
	require.Zero(t, ledgerCalls)
}
