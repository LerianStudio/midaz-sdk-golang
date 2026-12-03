package midaz

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/stretchr/testify/require"
)

// TestTracerDashboardsReachTheTracerPlane pins the route of a windowed Tracer
// dashboard read through the PUBLIC client: built from public options with a
// Ledger and a Tracer base URL on two different servers, the read must reach
// the Tracer server at /v1/dashboard/volume with the window as query and the
// X-API-Key the client was configured with, and must never touch the Ledger.
func TestTracerDashboardsReachTheTracerPlane(t *testing.T) {
	const apiKey = "trk-dashboards-test"

	type seen struct {
		method, path, apiKey, bearer string
		query                        url.Values
	}

	var (
		mu          sync.Mutex
		tracerSeen  []seen
		ledgerCalls int
	)

	ledger := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		ledgerCalls++
		mu.Unlock()

		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ledger.Close()

	tracer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		tracerSeen = append(tracerSeen, seen{
			method: r.Method,
			path:   r.URL.Path,
			apiKey: r.Header.Get("X-API-Key"),
			bearer: r.Header.Get("Authorization"),
			query:  r.URL.Query(),
		})
		mu.Unlock()

		// The body of the tracer-volume-7d exchange captured from a local Tracer
		// on 2026-12-02.
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"points":[{"date":"2026-12-02","volume":5}],"windowStart":"2026-11-25T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.967832247Z"}`))
	}))
	defer tracer.Close()

	c, err := New(
		WithConfig(createTestConfig(t)),
		WithLedgerURL(ledger.URL),
		WithTracerURL(tracer.URL+"/v1"),
		WithTracerAPIKey(apiKey),
	)
	require.NoError(t, err)

	got, err := c.TracerDashboards.GetVolume(context.Background(), models.DashboardWindow{Period: "7d"})
	require.NoError(t, err)
	require.Equal(t, []models.TracerDashboardVolumePoint{{Date: "2026-12-02", Volume: 5}}, got.Points)

	mu.Lock()
	defer mu.Unlock()

	require.Equal(t, []seen{{
		method: http.MethodGet,
		path:   "/v1/dashboard/volume",
		apiKey: apiKey,
		query:  url.Values{"period": {"7d"}},
	}}, tracerSeen, "one GET on the Tracer plane, with the configured X-API-Key and no Bearer")
	require.Zero(t, ledgerCalls, "a Tracer dashboard read never reaches the Ledger")
}
