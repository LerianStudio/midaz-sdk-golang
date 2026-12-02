// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/gentracer"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// The literals below are response bodies captured from a local Tracer (auth
// off) on 2026-12-02, verbatim, except the ones marked as derived or inferred.
// The data behind them: five validations (2 ALLOW, 2 DENY, 1 REVIEW; BRL and
// USD; scheme PIX).
const (
	// tracer-metrics-padrao: GET /v1/dashboard/metrics with no query, 200.
	tdbMetrics = `{"transactionsProcessed":5,"allowed":2,"fraudsBlocked":2,"manualReviews":1,"approvalRate":0.4,"fraudDetectionRate":0.4,"manualReviewRate":0.2,"amountSavedByAsset":[{"asset":"USD","amount":"7000"},{"asset":"BRL","amount":"5000"}],"avgProcessingTimeMs":0.9721075999999998,"activeRules":0,"activeLimits":0,"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.966080194Z"}`
	// tracer-volume-7d: GET /v1/dashboard/volume?period=7d, 200.
	tdbVolume7d = `{"points":[{"date":"2026-12-02","volume":5}],"windowStart":"2026-11-25T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.967832247Z"}`
	// tracer-volume-janela-sem-dados: GET
	// /v1/dashboard/volume?start_date=2026-10-01&end_date=2026-10-03, 200.
	tdbVolumeNoData = `{"points":[],"windowStart":"2026-10-01T00:00:00Z","windowEnd":"2026-10-04T00:00:00Z","updatedAt":"2026-12-02T19:53:00.975253799Z"}`
	// tracer-top-rules-padrao: GET /v1/dashboard/top-rules with no query, 200.
	tdbTopRules = `{"rules":[{"name":"card11071-deny-high","matches":2,"executions":5,"detectionRate":0.4,"avgProcessingMs":0.38262399999999996},{"name":"card11071-review-mid","matches":1,"executions":5,"detectionRate":0.2,"avgProcessingMs":0.393844}],"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.969941417Z"}`
	// tracer-fraud-types-padrao: GET /v1/dashboard/fraud-types with no query,
	// 200.
	tdbFraudTypes = `{"types":[{"type":"PIX","count":3,"percentage":1,"total":5}],"totalFlagged":3,"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.971838878Z"}`
	// tracer-janela-invalida-periodo: GET /v1/dashboard/metrics?period=15d, 400/0498
	// in application/problem+json. The server answers the same body to the
	// captured period-and-dates (volume) and end-only (top-rules) windows.
	tdbErrWindow = `{"type":"https://errors.lerian.studio/v1/0498","title":"Invalid Dashboard Window","status":400,"detail":"Invalid dashboard window: use period (7d, 30d, 90d) or start_date/end_date (RFC3339, or yyyy-mm-dd / yyyy-mm-dd hh:mm:ss in UTC; at most 90 days apart), never both.","code":"0498","entityType":"Dashboard"}`
	// Inferred: tracer-rota-inexistente, the 404/0484 of a route the current
	// Tracer does not have (/v1/dashboard/nope), taken as what a Tracer without
	// the dashboard routes answers. Not executed against an older server.
	tdbErrNoRoute = `{"type":"https://errors.lerian.studio/v1/0484","title":"Route Not Found","status":404,"detail":"The requested route does not exist. Please verify the HTTP method and path and try again.","code":"0484"}`

	// Derived: a 401 was not captured (the local Tracer runs with auth off).
	// The contract declares 401 as application/json UnauthorizedError or, under
	// plugin auth, application/problem+json Error, and names no code value; the
	// problem+json shape is used, with no code, and the title and detail are
	// written here.
	tdbErrUnauthorized = `{"type":"about:blank","title":"Unauthorized","status":401,"detail":"Missing or invalid credentials."}`
	// Derived: a 503 was not reproduced and the contract names no code for it.
	// The shape comes from tdbErrWindow; the title and detail are written here.
	tdbErrUnavailable = `{"type":"about:blank","title":"Service Unavailable","status":503,"detail":"The dashboard could not be read. Please try again."}`
	// Derived: the local Tracer blocked value in two assets, so it sent neither
	// amountSaved nor asset. One asset with blocked value, in the shape of
	// tdbMetrics.
	tdbMetricsSingleAsset = `{"transactionsProcessed":5,"allowed":2,"fraudsBlocked":2,"manualReviews":1,"approvalRate":0.4,"fraudDetectionRate":0.4,"manualReviewRate":0.2,"amountSaved":"5000","asset":"BRL","amountSavedByAsset":[{"asset":"BRL","amount":"5000"}],"avgProcessingTimeMs":0.9721075999999998,"activeRules":2,"activeLimits":0,"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.966080194Z"}`
	// Derived: the local Tracer rules carried no product type, in the shape of
	// tdbTopRules.
	tdbTopRulesProductType = `{"rules":[{"name":"high-value-wire","matches":2,"executions":5,"detectionRate":0.4,"avgProcessingMs":41.2,"productType":"WIRE"}],"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.969941417Z"}`
	// Derived: an amount past float64 precision and a count past int32, in the
	// shape of tdbMetrics.
	tdbMetricsExactValues = `{"transactionsProcessed":3000000000,"allowed":2,"fraudsBlocked":2,"manualReviews":1,"approvalRate":0.4,"fraudDetectionRate":0.4,"manualReviewRate":0.2,"amountSavedByAsset":[{"asset":"BRL","amount":"1234567890123.00000001"}],"avgProcessingTimeMs":0.9721075999999998,"activeRules":0,"activeLimits":0,"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.966080194Z"}`
)

// tdbRead is one of the four Tracer dashboard reads. call reports whether a
// result came back, so the tables can check the nil result of a refusal on
// every read.
type tdbRead struct {
	name     string
	method   string
	path     string
	okBody   string
	required []string
	lists    []string
	call     func(ctx context.Context, f *tracerDashboardsFacade, window models.DashboardWindow) (bool, error)
}

func tdbReads() []tdbRead {
	return []tdbRead{
		{
			name: "metrics", method: "GetMetrics", path: "/v1/dashboard/metrics", okBody: tdbMetrics,
			required: []string{
				"transactionsProcessed", "allowed", "fraudsBlocked", "manualReviews",
				"approvalRate", "fraudDetectionRate", "manualReviewRate", "avgProcessingTimeMs",
				"activeRules", "activeLimits", "windowStart", "windowEnd", "updatedAt",
			},
			lists: []string{"amountSavedByAsset"},
			call: func(ctx context.Context, f *tracerDashboardsFacade, window models.DashboardWindow) (bool, error) {
				got, err := f.GetMetrics(ctx, window)
				return got != nil, err
			},
		},
		{
			name: "volume", method: "GetVolume", path: "/v1/dashboard/volume", okBody: tdbVolume7d,
			required: []string{"windowStart", "windowEnd", "updatedAt"},
			lists:    []string{"points"},
			call: func(ctx context.Context, f *tracerDashboardsFacade, window models.DashboardWindow) (bool, error) {
				got, err := f.GetVolume(ctx, window)
				return got != nil, err
			},
		},
		{
			name: "top-rules", method: "GetTopRules", path: "/v1/dashboard/top-rules", okBody: tdbTopRules,
			required: []string{"windowStart", "windowEnd", "updatedAt"},
			lists:    []string{"rules"},
			call: func(ctx context.Context, f *tracerDashboardsFacade, window models.DashboardWindow) (bool, error) {
				got, err := f.GetTopRules(ctx, window)
				return got != nil, err
			},
		},
		{
			name: "fraud-types", method: "GetFraudTypes", path: "/v1/dashboard/fraud-types", okBody: tdbFraudTypes,
			required: []string{"totalFlagged", "windowStart", "windowEnd", "updatedAt"},
			lists:    []string{"types"},
			call: func(ctx context.Context, f *tracerDashboardsFacade, window models.DashboardWindow) (bool, error) {
				got, err := f.GetFraudTypes(ctx, window)
				return got != nil, err
			},
		},
	}
}

func newTestTracerDashboardsFacade(t *testing.T, srv *httptest.Server) *tracerDashboardsFacade {
	t.Helper()

	return newTracerDashboardsFacade(newTestTracerClient(t, srv))
}

// newRetryingTracerClient builds a tracer plane client whose retry engine is
// ENABLED, so a retryable read is retried.
func newRetryingTracerClient(t *testing.T, srv *httptest.Server) *gentracer.ClientWithResponses {
	t.Helper()

	planes, err := newPlaneClients(planeClientsConfig{
		ledgerURL: srv.URL,
		tracerURL: srv.URL + "/v1",
		auth: authRoundTripperConfig{
			tokenProvider: func(context.Context) (string, error) { return "tok-1", nil },
		},
		httpClient:   srv.Client(),
		retryOptions: fastRetryOpts(),
	})
	require.NoError(t, err)

	return planes.Tracer
}

// assertTDBAssetAmounts checks the blocked amounts item by item. A nil want
// expects a nil slice.
func assertTDBAssetAmounts(t *testing.T, want [][2]string, got []models.TracerDashboardAssetAmount) {
	t.Helper()

	if want == nil {
		assert.Nil(t, got)
		return
	}

	require.Len(t, got, len(want))

	for i, w := range want {
		assert.Equal(t, w[0], got[i].Asset)
		assert.True(t, decimal.RequireFromString(w[1]).Equal(got[i].Amount), "amount = %s, want %s", got[i].Amount, w[1])
	}
}

func TestTracerDashboardsFacade_Reads(t *testing.T) {
	tests := []struct {
		scenario  string
		path      string
		body      string
		wantQuery url.Values // nil: the request carries no query at all
		read      func(t *testing.T, f *tracerDashboardsFacade)
	}{
		{
			scenario: "tracer-metrics-lidas", path: "/v1/dashboard/metrics", body: tdbMetrics,
			read: func(t *testing.T, f *tracerDashboardsFacade) {
				t.Helper()

				got, err := f.GetMetrics(context.Background(), models.DashboardWindow{})
				require.NoError(t, err)
				assert.Equal(t, int64(5), got.TransactionsProcessed)
				assert.Equal(t, int64(2), got.Allowed)
				assert.Equal(t, int64(2), got.FraudsBlocked)
				assert.Equal(t, int64(1), got.ManualReviews)
				assert.InDelta(t, 0.4, got.ApprovalRate, 0)
				assert.InDelta(t, 0.4, got.FraudDetectionRate, 0)
				assert.InDelta(t, 0.2, got.ManualReviewRate, 0)
				assertTDBAssetAmounts(t, [][2]string{{"USD", "7000"}, {"BRL", "5000"}}, got.AmountSavedByAsset)
				assert.InDelta(t, 0.9721075999999998, got.AvgProcessingTimeMs, 0)
				assert.Equal(t, int64(0), got.ActiveRules)
				assert.Equal(t, int64(0), got.ActiveLimits)
				assert.Nil(t, got.AmountSaved, "the single blocked amount is absent")
				assert.Nil(t, got.Asset, "the single asset is absent")
				assertDBInstant(t, "2026-11-02T19:54:00Z", got.WindowStart)
				assertDBInstant(t, "2026-12-02T19:54:00Z", got.WindowEnd)
				assertDBInstant(t, "2026-12-02T19:53:00.966080194Z", got.UpdatedAt)
			},
		},
		{
			scenario: "tracer-metrics-ativo-unico", path: "/v1/dashboard/metrics", body: tdbMetricsSingleAsset,
			read: func(t *testing.T, f *tracerDashboardsFacade) {
				t.Helper()

				got, err := f.GetMetrics(context.Background(), models.DashboardWindow{})
				require.NoError(t, err)
				require.NotNil(t, got.AmountSaved)
				assert.True(t, decimal.RequireFromString("5000").Equal(*got.AmountSaved), "amountSaved = %s", got.AmountSaved)
				require.NotNil(t, got.Asset)
				assert.Equal(t, "BRL", *got.Asset)
				assertTDBAssetAmounts(t, [][2]string{{"BRL", "5000"}}, got.AmountSavedByAsset)
			},
		},
		{
			scenario: "tracer-volume-lido", path: "/v1/dashboard/volume", body: tdbVolume7d,
			wantQuery: url.Values{"period": {"7d"}},
			read: func(t *testing.T, f *tracerDashboardsFacade) {
				t.Helper()

				got, err := f.GetVolume(context.Background(), models.DashboardWindow{Period: "7d"})
				require.NoError(t, err)
				assert.Equal(t, []models.TracerDashboardVolumePoint{{Date: "2026-12-02", Volume: 5}}, got.Points,
					"exactly the one point served, no day added")
				assertDBInstant(t, "2026-11-25T19:54:00Z", got.WindowStart)
			},
		},
		{
			scenario: "tracer-volume-sem-dados", path: "/v1/dashboard/volume", body: tdbVolumeNoData,
			wantQuery: url.Values{"start_date": {"2026-10-01"}, "end_date": {"2026-10-03"}},
			read: func(t *testing.T, f *tracerDashboardsFacade) {
				t.Helper()

				got, err := f.GetVolume(context.Background(), models.DashboardWindow{StartDate: "2026-10-01", EndDate: "2026-10-03"})
				require.NoError(t, err)
				require.NotNil(t, got)
				assert.NotNil(t, got.Points)
				assert.Empty(t, got.Points)
				assertDBInstant(t, "2026-10-04T00:00:00Z", got.WindowEnd)
			},
		},
		{
			scenario: "tracer-top-rules-lidas", path: "/v1/dashboard/top-rules", body: tdbTopRules,
			read: func(t *testing.T, f *tracerDashboardsFacade) {
				t.Helper()

				got, err := f.GetTopRules(context.Background(), models.DashboardWindow{})
				require.NoError(t, err)
				require.Len(t, got.Rules, 2)
				assert.Equal(t, "card11071-deny-high", got.Rules[0].Name)
				assert.Equal(t, int64(2), got.Rules[0].Matches)
				assert.Equal(t, int64(5), got.Rules[0].Executions)
				assert.InDelta(t, 0.4, got.Rules[0].DetectionRate, 0)
				assert.InDelta(t, 0.38262399999999996, got.Rules[0].AvgProcessingMs, 0)
				assert.Nil(t, got.Rules[0].ProductType)
				assert.Equal(t, "card11071-review-mid", got.Rules[1].Name)
				assert.Equal(t, int64(1), got.Rules[1].Matches)
				assert.Equal(t, int64(5), got.Rules[1].Executions)
				assert.InDelta(t, 0.2, got.Rules[1].DetectionRate, 0)
				assert.InDelta(t, 0.393844, got.Rules[1].AvgProcessingMs, 0)
				assert.Nil(t, got.Rules[1].ProductType)
				assertDBInstant(t, "2026-12-02T19:53:00.969941417Z", got.UpdatedAt)
			},
		},
		{
			scenario: "tracer-top-rules-com-tipo-de-produto", path: "/v1/dashboard/top-rules", body: tdbTopRulesProductType,
			read: func(t *testing.T, f *tracerDashboardsFacade) {
				t.Helper()

				got, err := f.GetTopRules(context.Background(), models.DashboardWindow{})
				require.NoError(t, err)
				require.Len(t, got.Rules, 1)
				require.NotNil(t, got.Rules[0].ProductType)
				assert.Equal(t, "WIRE", *got.Rules[0].ProductType)
			},
		},
		{
			scenario: "tracer-fraud-types-lidos", path: "/v1/dashboard/fraud-types", body: tdbFraudTypes,
			read: func(t *testing.T, f *tracerDashboardsFacade) {
				t.Helper()

				got, err := f.GetFraudTypes(context.Background(), models.DashboardWindow{})
				require.NoError(t, err)
				assert.Equal(t, int64(3), got.TotalFlagged)
				assert.Equal(t, []models.TracerDashboardFraudType{{Type: "PIX", Count: 3, Percentage: 1, Total: 5}}, got.Types)
				assertDBInstant(t, "2026-12-02T19:53:00.971838878Z", got.UpdatedAt)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.scenario, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, tt.body)

			tt.read(t, newTestTracerDashboardsFacade(t, srv))

			req := rec.only(t)
			assert.Equal(t, http.MethodGet, req.method)
			assert.Equal(t, tt.path, req.path)
			assert.Empty(t, req.body, "a dashboard read carries no body")

			if tt.wantQuery == nil {
				assert.Empty(t, req.raw, "the request carries no query")
			} else {
				assert.Equal(t, tt.wantQuery, req.query)
			}
		})
	}
}

func TestTracerDashboardsFacade_WindowSentAsGiven(t *testing.T) {
	tests := []struct {
		scenario  string
		window    models.DashboardWindow
		wantQuery url.Values
	}{
		{
			scenario:  "tracer-janela-por-periodo",
			window:    models.DashboardWindow{Period: "90d"},
			wantQuery: url.Values{"period": {"90d"}},
		},
		{
			scenario:  "tracer-janela-por-datas-como-informadas",
			window:    models.DashboardWindow{StartDate: "2026-12-01", EndDate: "2026-12-02"},
			wantQuery: url.Values{"start_date": {"2026-12-01"}, "end_date": {"2026-12-02"}},
		},
		{
			scenario:  "tracer-janela-por-datas-como-informadas/offset and space",
			window:    models.DashboardWindow{StartDate: "2026-11-30T00:00:00-03:00", EndDate: "2026-12-02 23:59:59"},
			wantQuery: url.Values{"start_date": {"2026-11-30T00:00:00-03:00"}, "end_date": {"2026-12-02 23:59:59"}},
		},
	}

	for _, r := range tdbReads() {
		for _, tt := range tests {
			t.Run(tt.scenario+"/"+r.name, func(t *testing.T) {
				// The captured body of the read, reused as the reply to every
				// window: the request is what is checked here.
				rec, srv := newAPServer(t, http.StatusOK, r.okBody)

				ok, err := r.call(context.Background(), newTestTracerDashboardsFacade(t, srv), tt.window)
				require.NoError(t, err)
				assert.True(t, ok)

				req := rec.only(t)
				assert.Equal(t, r.path, req.path)
				assert.Equal(t, tt.wantQuery, req.query)
			})
		}
	}
}

func TestTracerDashboardsFacade_LocalWindowRefusals(t *testing.T) {
	tests := []struct {
		scenario string
		window   models.DashboardWindow
	}{
		{"tracer-janela-periodo-com-datas-recusada/period and start", models.DashboardWindow{Period: "7d", StartDate: "2026-11-01"}},
		{"tracer-janela-periodo-com-datas-recusada/period and end", models.DashboardWindow{Period: "7d", EndDate: "2026-11-02"}},
		{"tracer-janela-periodo-com-datas-recusada/period and both dates", models.DashboardWindow{Period: "7d", StartDate: "2026-11-01", EndDate: "2026-11-02"}},
		// A blank Period is not empty: it is compared with "" as given, so it is
		// ambiguous with a date.
		{"tracer-janela-periodo-com-datas-recusada/blank period and start", models.DashboardWindow{Period: " ", StartDate: "2026-11-01"}},
		{"tracer-janela-data-sozinha-recusada/start only", models.DashboardWindow{StartDate: "2026-11-01"}},
		{"tracer-janela-data-sozinha-recusada/end only", models.DashboardWindow{EndDate: "2026-11-02"}},
	}

	for _, r := range tdbReads() {
		for _, tt := range tests {
			t.Run(tt.scenario+"/"+r.name, func(t *testing.T) {
				rec, srv := dbRefusingServer(t)

				ok, err := r.call(context.Background(), newTestTracerDashboardsFacade(t, srv), tt.window)
				require.Error(t, err)
				assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)

				var sdkErr *sdkerrors.Error
				require.ErrorAs(t, err, &sdkErr)
				assert.Equal(t, "TracerDashboards."+r.method, sdkErr.Operation)
				assert.False(t, ok, "the result must be nil alongside the error")
				assert.Empty(t, rec.all(), "a refused window must never reach the server")
			})
		}
	}
}

func TestTracerDashboardsFacade_WindowValueReachesTheServer(t *testing.T) {
	// Only an ambiguous window is refused locally; the server refuses the rest
	// with 0498. Captured: period=15d on metrics. The other values were not
	// captured: the same 0498 body is reused as their reply, and what is
	// checked is that the values leave the SDK untouched (no trimming).
	tests := []struct {
		name      string
		window    models.DashboardWindow
		wantQuery url.Values
	}{
		{"period 15d", models.DashboardWindow{Period: "15d"}, url.Values{"period": {"15d"}}},
		{"more than 90 days", models.DashboardWindow{StartDate: "2026-01-01", EndDate: "2026-12-01"},
			url.Values{"start_date": {"2026-01-01"}, "end_date": {"2026-12-01"}}},
		{"malformed dates", models.DashboardWindow{StartDate: "ontem", EndDate: "hoje"},
			url.Values{"start_date": {"ontem"}, "end_date": {"hoje"}}},
		{"padded period", models.DashboardWindow{Period: " 7d "}, url.Values{"period": {" 7d "}}},
		{"blank period", models.DashboardWindow{Period: " "}, url.Values{"period": {" "}}},
		{"padded dates", models.DashboardWindow{StartDate: " 2026-11-30", EndDate: "2026-12-02 "},
			url.Values{"start_date": {" 2026-11-30"}, "end_date": {"2026-12-02 "}}},
	}

	for _, r := range tdbReads() {
		for _, tt := range tests {
			t.Run("tracer-janela-valor-segue-ao-servidor/"+r.name+"/"+tt.name, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusBadRequest, tdbErrWindow)

				ok, err := r.call(context.Background(), newTestTracerDashboardsFacade(t, srv), tt.window)
				require.Error(t, err)

				req := rec.only(t)
				assert.Equal(t, tt.wantQuery, req.query, "the window reaches the server as given")

				var sdkErr *sdkerrors.Error
				require.ErrorAs(t, err, &sdkErr)
				assert.Equal(t, http.StatusBadRequest, sdkerrors.GetStatusCode(err))
				assert.Equal(t, "0498", sdkErr.APICode)
				assert.False(t, ok)
			})
		}
	}
}

func TestTracerDashboardsFacade_ServerRefusalsKeepStatusAndCode(t *testing.T) {
	refusals := []struct {
		name     string
		status   int
		body     string
		wantCode string // empty: the body carries no code
		// wantRequests is the number of identical requests the server sees: the
		// auth layer refreshes the token and replays a 401 once.
		wantRequests int
	}{
		// captured body
		{"tracer-janela-invalida-repassada", http.StatusBadRequest, tdbErrWindow, "0498", 1},
		// derived body, see tdbErrUnauthorized
		{"tracer-credencial-recusada-repassada", http.StatusUnauthorized, tdbErrUnauthorized, "", 2},
		// inferred body, see tdbErrNoRoute
		{"tracer-servidor-sem-a-rota-de-dashboard", http.StatusNotFound, tdbErrNoRoute, "0484", 1},
	}

	for _, r := range tdbReads() {
		for _, tt := range refusals {
			t.Run(tt.name+"/"+r.name, func(t *testing.T) {
				var (
					mu    sync.Mutex
					paths []string
				)

				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					mu.Lock()
					paths = append(paths, req.URL.Path)
					mu.Unlock()

					w.Header().Set("Content-Type", "application/problem+json")
					w.WriteHeader(tt.status)
					_, _ = w.Write([]byte(tt.body))
				}))
				t.Cleanup(srv.Close)

				ok, err := r.call(context.Background(), newTestTracerDashboardsFacade(t, srv), models.DashboardWindow{Period: "15d"})
				require.Error(t, err)

				var sdkErr *sdkerrors.Error
				require.ErrorAs(t, err, &sdkErr)
				assert.Equal(t, tt.status, sdkerrors.GetStatusCode(err))

				if tt.wantCode != "" {
					assert.Equal(t, tt.wantCode, sdkErr.APICode)
				}

				assert.False(t, ok)

				want := make([]string, tt.wantRequests)
				for i := range want {
					want[i] = r.path
				}

				mu.Lock()
				defer mu.Unlock()
				assert.Equal(t, want, paths, "no alternative path is tried")
			})
		}
	}
}

func TestTracerDashboardsFacade_EmptySuccessBody(t *testing.T) {
	// Derived bodies. A 2xx without a dashboard is an error with a nil result.
	for _, r := range tdbReads() {
		for _, body := range []string{"", "null", "{}"} {
			t.Run("tracer-dashboard-corpo-vazio/"+r.name+"/"+strconv.Quote(body), func(t *testing.T) {
				srv := emptyBodyServer(t, http.StatusOK, body)

				ok, err := r.call(context.Background(), newTestTracerDashboardsFacade(t, srv), models.DashboardWindow{})
				require.Error(t, err)
				assert.True(t, sdkerrors.IsResponseDecodeError(err), "want a response-decode error, got %v", err)
				assert.False(t, ok, "the result must be nil alongside the error")
			})
		}
	}
}

func TestTracerDashboardsFacade_IncompleteResponseRefused(t *testing.T) {
	// Derived bodies: the captured body of each read with one top-level field
	// removed, or a required non-list field set to null. A list set to null is
	// accepted (see TestTracerDashboardsFacade_NullListAccepted).
	for _, r := range tdbReads() {
		scenario := "tracer-series-incompletas-recusadas"
		if r.name == "metrics" {
			// The fourteen required fields: thirteen values and one list.
			require.Len(t, append(append([]string(nil), r.required...), r.lists...), 14)

			scenario = "tracer-metrics-incompletas-recusadas"
		}

		type incomplete struct {
			name, body, missing string
		}

		var cases []incomplete

		for _, field := range append(append([]string(nil), r.required...), r.lists...) {
			cases = append(cases, incomplete{"no " + field, dbWithout(t, r.okBody, field, false), field})
		}

		for _, field := range r.required {
			cases = append(cases, incomplete{field + " null", dbWithout(t, r.okBody, field, true), field})
		}

		for _, c := range cases {
			t.Run(scenario+"/"+r.name+"/"+c.name, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusOK, c.body)

				ok, err := r.call(context.Background(), newTestTracerDashboardsFacade(t, srv), models.DashboardWindow{})
				require.Error(t, err)
				assert.True(t, sdkerrors.IsResponseDecodeError(err), "want a response-decode error, got %v", err)
				assert.Contains(t, err.Error(), "missing "+c.missing)

				var sdkErr *sdkerrors.Error
				require.ErrorAs(t, err, &sdkErr)
				assert.Equal(t, "TracerDashboards."+r.method, sdkErr.Operation)
				assert.False(t, ok, "the result must be nil alongside the error")
				assert.Len(t, rec.all(), 1)
			})
		}
	}
}

func TestTracerDashboardsFacade_NullListAccepted(t *testing.T) {
	// Derived bodies: the captured body of each read with its list set to null,
	// which the contract allows.
	t.Run("tracer-dashboard-lista-nula-aceita/metrics", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, dbWithout(t, tdbMetrics, "amountSavedByAsset", true))

		got, err := newTestTracerDashboardsFacade(t, srv).GetMetrics(context.Background(), models.DashboardWindow{})
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Nil(t, got.AmountSavedByAsset)
		assert.Equal(t, int64(5), got.TransactionsProcessed)
	})

	t.Run("tracer-dashboard-lista-nula-aceita/volume", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, dbWithout(t, tdbVolume7d, "points", true))

		got, err := newTestTracerDashboardsFacade(t, srv).GetVolume(context.Background(), models.DashboardWindow{})
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Nil(t, got.Points)
		assertDBInstant(t, "2026-11-25T19:54:00Z", got.WindowStart)
	})

	t.Run("tracer-dashboard-lista-nula-aceita/top-rules", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, dbWithout(t, tdbTopRules, "rules", true))

		got, err := newTestTracerDashboardsFacade(t, srv).GetTopRules(context.Background(), models.DashboardWindow{})
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Nil(t, got.Rules)
		assertDBInstant(t, "2026-12-02T19:53:00.969941417Z", got.UpdatedAt)
	})

	t.Run("tracer-dashboard-lista-nula-aceita/fraud-types", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, dbWithout(t, tdbFraudTypes, "types", true))

		got, err := newTestTracerDashboardsFacade(t, srv).GetFraudTypes(context.Background(), models.DashboardWindow{})
		require.NoError(t, err)
		require.NotNil(t, got)
		assert.Nil(t, got.Types)
		assert.Equal(t, int64(3), got.TotalFlagged)
	})
}

func TestTracerDashboardsFacade_OptionalsAbsentAccepted(t *testing.T) {
	// tdbMetrics is captured without amountSaved and asset; the derived
	// single-asset body has both removed here to check the same on a body that
	// had them.
	bodies := []struct {
		name string
		body string
	}{
		{"captured without them", tdbMetrics},
		{"single asset with both removed", dbWithout(t, dbWithout(t, tdbMetricsSingleAsset, "amountSaved", false), "asset", false)},
	}

	for _, b := range bodies {
		t.Run("tracer-opcionais-ausentes-aceitos/"+b.name, func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusOK, b.body)

			got, err := newTestTracerDashboardsFacade(t, srv).GetMetrics(context.Background(), models.DashboardWindow{})
			require.NoError(t, err)
			require.NotNil(t, got)
			assert.Nil(t, got.AmountSaved)
			assert.Nil(t, got.Asset)
		})
	}

	t.Run("tracer-opcionais-ausentes-aceitos/top-rules without productType", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, tdbTopRules)

		got, err := newTestTracerDashboardsFacade(t, srv).GetTopRules(context.Background(), models.DashboardWindow{})
		require.NoError(t, err)
		require.Len(t, got.Rules, 2)
		assert.Nil(t, got.Rules[0].ProductType)
	})
}

func TestTracerDashboardsFacade_ExactValues(t *testing.T) {
	t.Run("tracer-dashboard-valores-exatos", func(t *testing.T) {
		// Derived body, see tdbMetricsExactValues.
		_, srv := newAPServer(t, http.StatusOK, tdbMetricsExactValues)

		got, err := newTestTracerDashboardsFacade(t, srv).GetMetrics(context.Background(), models.DashboardWindow{})
		require.NoError(t, err)
		assert.Equal(t, int64(3000000000), got.TransactionsProcessed)
		assertTDBAssetAmounts(t, [][2]string{{"BRL", "1234567890123.00000001"}}, got.AmountSavedByAsset)
	})

	t.Run("tracer-proporcao-nao-convertida/metrics", func(t *testing.T) {
		// Captured body: approvalRate 0.4 stays 0.4, never 40.
		_, srv := newAPServer(t, http.StatusOK, tdbMetrics)

		got, err := newTestTracerDashboardsFacade(t, srv).GetMetrics(context.Background(), models.DashboardWindow{})
		require.NoError(t, err)
		assert.InDelta(t, 0.4, got.ApprovalRate, 0)
	})

	t.Run("tracer-proporcao-nao-convertida/fraud-types", func(t *testing.T) {
		// Captured body: percentage 1 stays 1, never 100 or 0.01.
		_, srv := newAPServer(t, http.StatusOK, tdbFraudTypes)

		got, err := newTestTracerDashboardsFacade(t, srv).GetFraudTypes(context.Background(), models.DashboardWindow{})
		require.NoError(t, err)
		require.Len(t, got.Types, 1)
		assert.InDelta(t, 1.0, got.Types[0].Percentage, 0)
	})
}

func TestTracerDashboardsFacade_ReadRetriedOn503(t *testing.T) {
	// The 503 body is derived (see tdbErrUnavailable); the 200 body is captured.
	t.Run("tracer-dashboard-repetido-em-503", func(t *testing.T) {
		var calls atomic.Int32

		rec, srv := newAPServerFunc(t, func(*http.Request) (int, string) {
			if calls.Add(1) == 1 {
				return http.StatusServiceUnavailable, tdbErrUnavailable
			}

			return http.StatusOK, tdbMetrics
		})

		got, err := newTracerDashboardsFacade(newRetryingTracerClient(t, srv)).GetMetrics(context.Background(),
			models.DashboardWindow{Period: "30d"})
		require.NoError(t, err)

		reqs := rec.all()
		require.Len(t, reqs, 2, "one 503 and one retry")

		for _, req := range reqs {
			assert.Equal(t, http.MethodGet, req.method)
			assert.Equal(t, "/v1/dashboard/metrics", req.path)
			assert.Equal(t, url.Values{"period": {"30d"}}, req.query)
			assert.Empty(t, req.body)
		}

		assert.Equal(t, reqs[0].raw, reqs[1].raw, "the retry sends the same request")

		require.NotNil(t, got)
		assert.Equal(t, int64(5), got.TransactionsProcessed)
		assertTDBAssetAmounts(t, [][2]string{{"USD", "7000"}, {"BRL", "5000"}}, got.AmountSavedByAsset)
	})
}

func TestTracerDashboardsFacade_WiredOnEntity(t *testing.T) {
	baseURLs := map[string]string{
		"onboarding": "https://api.example.com/onboarding",
		"tracer":     "https://api.example.com/tracer/v1",
	}

	entity, err := NewEntityWithConfig(&mockPluginAuthConfig{httpClient: http.DefaultClient, baseURLs: baseURLs})
	require.NoError(t, err)
	assert.NotNil(t, entity.TracerDashboards, "initServices must build the Tracer dashboards accessor")

	assert.Nil(t, (&Entity{}).TracerDashboards, "a zero-value Entity leaves the accessor nil, like its neighbours")
}
