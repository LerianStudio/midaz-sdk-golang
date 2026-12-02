// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// Identifiers of the captured exchanges below.
const (
	dbOrgID    = "01a1f04d-4fbf-7807-9a5d-29e2d4f05e29"
	dbLedgerID = "01a1f04d-6335-7295-86e1-46caef9af890"
	dbScope    = "/organizations/" + dbOrgID + "/ledgers/" + dbLedgerID
)

// The literals below are response bodies captured from a local Midaz ledger
// (develop, auth off) on 2026-12-02, verbatim, except the ones marked as
// derived or inferred.
const (
	// ledger-assets-v2 and ledger-assets-v1: GET .../dashboard/assets, 200, the
	// same body on both versions.
	dbAssets = `{"assets":[{"asset":"BRL","accounts":32,"available":"20460","onHold":"0"}],"updatedAt":"2026-12-02T19:53:00.888516758Z"}`
	// ledger-assets-v2-ledger-inexistente: GET .../dashboard/assets on a ledger
	// that does not exist, 200.
	dbAssetsUnknownLedger = `{"assets":[],"updatedAt":"2026-12-02T19:53:00.944230456Z"}`
	// ledger-metrics-v2-padrao: GET .../dashboard/metrics with no query, 200.
	dbMetricsDefault = `{"total":71,"byStatus":{"APPROVED":71,"CANCELED":0,"CREATED":0,"NOTED":0,"PENDING":0},"volumeByAsset":[{"asset":"BRL","amount":"21450","transactions":71}],"reversalsByAsset":[],"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.900319176Z"}`
	// ledger-metrics-v1-7d: GET /v1/.../dashboard/metrics?period=7d, 200.
	dbMetrics7dV1 = `{"total":0,"byStatus":{"APPROVED":0,"CANCELED":0,"CREATED":0,"NOTED":0,"PENDING":0},"volumeByAsset":[],"reversalsByAsset":[],"windowStart":"2026-11-25T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.913874487Z"}`
	// ledger-metrics-v2-ledger-inexistente: GET .../dashboard/metrics on a
	// ledger that does not exist, 200: every field present, all zero.
	dbMetricsUnknownLedger = `{"total":0,"byStatus":{"APPROVED":0,"CANCELED":0,"CREATED":0,"NOTED":0,"PENDING":0},"volumeByAsset":[],"reversalsByAsset":[],"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.94907635Z"}`
	// ledger-volume-v2-7d: GET /v2/.../dashboard/volume?period=7d, 200.
	dbVolume7d = `{"points":[{"date":"2026-11-25","transactions":0,"byAsset":[]},{"date":"2026-11-26","transactions":0,"byAsset":[]},{"date":"2026-11-27","transactions":0,"byAsset":[]},{"date":"2026-11-28","transactions":0,"byAsset":[]},{"date":"2026-11-29","transactions":0,"byAsset":[]},{"date":"2026-11-30","transactions":0,"byAsset":[]},{"date":"2026-12-01","transactions":0,"byAsset":[]},{"date":"2026-12-02","transactions":0,"byAsset":[]}],"windowStart":"2026-11-25T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.920548204Z"}`
	// ledger-volume-v1-datas: GET
	// /v1/.../dashboard/volume?start_date=2026-11-30&end_date=2026-12-02, 200.
	dbVolumeDatesV1 = `{"points":[{"date":"2026-11-30","transactions":0,"byAsset":[]},{"date":"2026-12-01","transactions":0,"byAsset":[]},{"date":"2026-12-02","transactions":0,"byAsset":[]}],"windowStart":"2026-11-30T00:00:00Z","windowEnd":"2026-12-03T00:00:00Z","updatedAt":"2026-12-02T19:53:00.928432874Z"}`
	// ledger-janela-invalida-v2-periodo: /v2, period=15d, 400/0498 in
	// application/problem+json. The server answers the same body to the
	// captured period-and-dates, start-only, more-than-90-days and malformed
	// date windows.
	dbErrWindowV2 = `{"type":"https://errors.lerian.studio/v1/0498","title":"Invalid Dashboard Window","status":400,"detail":"Invalid dashboard window: use period (7d, 30d, 90d) or start_date/end_date (RFC3339, or yyyy-mm-dd / yyyy-mm-dd hh:mm:ss in UTC; at most 90 days apart), never both.","code":"0498","entityType":"Dashboard"}`
	// ledger-janela-invalida-v1-periodo: /v1, period=15d, 400/0498 in the legacy
	// application/json shape.
	dbErrWindowV1 = `{"title":"Invalid Dashboard Window","message":"Invalid dashboard window: use period (7d, 30d, 90d) or start_date/end_date (RFC3339, or yyyy-mm-dd / yyyy-mm-dd hh:mm:ss in UTC; at most 90 days apart), never both.","code":"0498"}`
	// Inferred: ledger-rota-inexistente-v2, the 404/0484 of a route the current
	// ledger does not have (.../dashboard/nope), taken as what a server without
	// the dashboard routes answers. Not executed against an older server.
	dbErrNoRouteV2 = `{"type":"https://errors.lerian.studio/v1/0484","title":"Route Not Found","status":404,"detail":"The requested route does not exist. Please verify the HTTP method and path and try again.","code":"0484"}`
	// Inferred: ledger-rota-inexistente-v1, the /v1 legacy shape of the same
	// 404/0484.
	dbErrNoRouteV1 = `{"code":"0484","message":"The requested route does not exist. Please verify the HTTP method and path and try again.","title":"Route Not Found"}`

	// Derived: a 503 was not reproduced on the local ledger and the contract
	// names no code for it. The shapes come from dbErrWindowV2 and
	// dbErrWindowV1; the title and detail are written here.
	dbErrUnavailableV2 = `{"type":"about:blank","title":"Service Unavailable","status":503,"detail":"The dashboard could not be read. Please try again."}`
	// Derived: the same 503 in the /v1 legacy shape.
	dbErrUnavailableV1 = `{"title":"Service Unavailable","message":"The dashboard could not be read. Please try again."}`
	// Derived: a status the SDK does not know (SETTLING) in byStatus, in the
	// shape of dbMetricsDefault.
	dbMetricsUnknownStatus = `{"total":72,"byStatus":{"APPROVED":71,"CANCELED":0,"CREATED":0,"NOTED":0,"PENDING":0,"SETTLING":1},"volumeByAsset":[{"asset":"BRL","amount":"21450","transactions":71}],"reversalsByAsset":[],"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.900319176Z"}`
	// Derived: the local ledger had no transactions in the 7d window. A day
	// with three transactions in two assets, in the shape of dbVolume7d.
	dbVolumePointWithAssets = `{"points":[{"date":"2026-12-01","transactions":0,"byAsset":[]},{"date":"2026-12-02","transactions":3,"byAsset":[{"asset":"BRL","amount":"150.75","transactions":2},{"asset":"USD","amount":"20.5","transactions":1}]}],"windowStart":"2026-11-25T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.920548204Z"}`
	// Derived: amounts past float64 precision and a count past int32, in the
	// shape of dbAssets.
	dbAssetsExactValues = `{"assets":[{"asset":"BRL","accounts":3000000000,"available":"1234567890123.00000001","onHold":"0.00000002"}],"updatedAt":"2026-12-02T19:53:00.888516758Z"}`
	// Derived: an amount past float64 precision and counts past int32, in the
	// shape of dbMetricsDefault.
	dbMetricsExactValues = `{"total":3000000000,"byStatus":{"APPROVED":3000000000},"volumeByAsset":[{"asset":"BRL","amount":"1234567890123.00000001","transactions":3000000000}],"reversalsByAsset":[],"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.900319176Z"}`
)

// dbFacade is what both dashboard facades serve.
type dbFacade interface {
	GetAssets(ctx context.Context, orgID, ledgerID string) (*models.LedgerDashboardAssets, error)
	GetMetrics(ctx context.Context, orgID, ledgerID string, window models.DashboardWindow) (*models.LedgerDashboardMetrics, error)
	GetVolume(ctx context.Context, orgID, ledgerID string, window models.DashboardWindow) (*models.LedgerDashboardVolume, error)
}

// dbSurface is one of the two facades, reached over a ledger client.
type dbSurface struct {
	name            string
	prefix          string
	operationPrefix string
	orgParam        string
	refusalType     string
	windowBody      string
	noRouteBody     string
	unavailableBody string
	facade          func(*genledger.ClientWithResponses) dbFacade
}

func dbSurfaces() []dbSurface {
	return []dbSurface{
		{
			name: "v1", prefix: "/v1", operationPrefix: "Dashboards.", orgParam: "organizationID",
			refusalType: "application/json", windowBody: dbErrWindowV1, noRouteBody: dbErrNoRouteV1, unavailableBody: dbErrUnavailableV1,
			facade: func(ledger *genledger.ClientWithResponses) dbFacade { return newDashboardsFacade(ledger) },
		},
		{
			name: "v2", prefix: "/v2", operationPrefix: "V2.Dashboards.", orgParam: "orgID",
			refusalType: "application/problem+json", windowBody: dbErrWindowV2, noRouteBody: dbErrNoRouteV2, unavailableBody: dbErrUnavailableV2,
			facade: func(ledger *genledger.ClientWithResponses) dbFacade { return newDashboardsV2Facade(ledger) },
		},
	}
}

// dbRead is one of the three reads. call reports whether a result came back,
// so the tables can check the nil result of a refusal on every read.
type dbRead struct {
	name     string
	method   string
	path     string
	windowed bool
	okBody   string
	call     func(ctx context.Context, f dbFacade, orgID, ledgerID string, window models.DashboardWindow) (bool, error)
}

func dbReads() []dbRead {
	return []dbRead{
		{
			name: "assets", method: "GetAssets", path: "/dashboard/assets", okBody: dbAssets,
			call: func(ctx context.Context, f dbFacade, orgID, ledgerID string, _ models.DashboardWindow) (bool, error) {
				got, err := f.GetAssets(ctx, orgID, ledgerID)
				return got != nil, err
			},
		},
		{
			name: "metrics", method: "GetMetrics", path: "/dashboard/metrics", windowed: true, okBody: dbMetricsDefault,
			call: func(ctx context.Context, f dbFacade, orgID, ledgerID string, window models.DashboardWindow) (bool, error) {
				got, err := f.GetMetrics(ctx, orgID, ledgerID, window)
				return got != nil, err
			},
		},
		{
			name: "volume", method: "GetVolume", path: "/dashboard/volume", windowed: true, okBody: dbVolume7d,
			call: func(ctx context.Context, f dbFacade, orgID, ledgerID string, window models.DashboardWindow) (bool, error) {
				got, err := f.GetVolume(ctx, orgID, ledgerID, window)
				return got != nil, err
			},
		},
	}
}

// dbWindowedReads is the metrics and volume reads, the two that take a window.
func dbWindowedReads() []dbRead {
	var out []dbRead

	for _, r := range dbReads() {
		if r.windowed {
			out = append(out, r)
		}
	}

	return out
}

// dbAssetVolume is the expected content of one LedgerDashboardAssetVolume.
type dbAssetVolume struct {
	asset        string
	amount       string
	transactions int64
}

// assertDBAssetVolumes checks got item by item. A nil want expects a nil slice;
// a non-nil empty want expects a non-nil empty slice.
func assertDBAssetVolumes(t *testing.T, want []dbAssetVolume, got []models.LedgerDashboardAssetVolume) {
	t.Helper()

	if want == nil {
		assert.Nil(t, got)
		return
	}

	require.NotNil(t, got)
	require.Len(t, got, len(want))

	for i, w := range want {
		assert.Equal(t, w.asset, got[i].Asset)
		assert.True(t, decimal.RequireFromString(w.amount).Equal(got[i].Amount), "amount = %s, want %s", got[i].Amount, w.amount)
		assert.Equal(t, w.transactions, got[i].Transactions)
	}
}

// assertDBInstant checks that got is the instant written in want.
func assertDBInstant(t *testing.T, want string, got time.Time) {
	t.Helper()

	wantTime, err := time.Parse(time.RFC3339Nano, want)
	require.NoError(t, err)
	assert.True(t, wantTime.Equal(got), "instant = %s, want %s", got.Format(time.RFC3339Nano), want)
}

// assertDBDates checks the dates of a series, in order.
func assertDBDates(t *testing.T, want []string, got []models.LedgerDashboardVolumePoint) {
	t.Helper()

	dates := make([]string, 0, len(got))
	for _, p := range got {
		dates = append(dates, p.Date)
	}

	assert.Equal(t, want, dates)
}

// dbRefusingServer fails the test if any request reaches it.
func dbRefusingServer(t *testing.T) (*apServer, *httptest.Server) {
	t.Helper()

	return newAPServerFunc(t, func(*http.Request) (int, string) {
		t.Error("server must not be hit for a locally refused read")
		return http.StatusOK, dbMetricsDefault
	})
}

// dbWithout returns body with the top-level field removed, or set to JSON null
// when asNull is true.
func dbWithout(t *testing.T, body, field string, asNull bool) string {
	t.Helper()

	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(body), &fields))
	require.Contains(t, fields, field)

	if asNull {
		fields[field] = json.RawMessage("null")
	} else {
		delete(fields, field)
	}

	out, err := json.Marshal(fields)
	require.NoError(t, err)

	return string(out)
}

func TestDashboardsFacade_Reads(t *testing.T) {
	byStatusAllZero := map[string]int64{"APPROVED": 0, "CANCELED": 0, "CREATED": 0, "NOTED": 0, "PENDING": 0}

	type readRow struct {
		scenario  string
		surface   string
		path      string
		body      string
		wantQuery url.Values // nil: the request carries no query at all
		read      func(t *testing.T, f dbFacade)
	}

	// Six rows below, plus three per version.
	tests := make([]readRow, 0, 12)
	tests = append(tests, []readRow{
		{
			scenario: "ledger-assets-lidos-v2", surface: "v2", path: "/dashboard/assets", body: dbAssets,
			read: func(t *testing.T, f dbFacade) {
				t.Helper()

				got, err := f.GetAssets(context.Background(), dbOrgID, dbLedgerID)
				require.NoError(t, err)
				require.Len(t, got.Assets, 1)
				assert.Equal(t, "BRL", got.Assets[0].Asset)
				assert.Equal(t, int64(32), got.Assets[0].Accounts)
				assert.True(t, decimal.RequireFromString("20460").Equal(got.Assets[0].Available))
				assert.True(t, decimal.RequireFromString("0").Equal(got.Assets[0].OnHold))
				assertDBInstant(t, "2026-12-02T19:53:00.888516758Z", got.UpdatedAt)
			},
		},
		{
			scenario: "ledger-assets-lidos-v1", surface: "v1", path: "/dashboard/assets", body: dbAssets,
			read: func(t *testing.T, f dbFacade) {
				t.Helper()

				got, err := f.GetAssets(context.Background(), dbOrgID, dbLedgerID)
				require.NoError(t, err)
				require.Len(t, got.Assets, 1)
				assert.Equal(t, "BRL", got.Assets[0].Asset)
				assert.Equal(t, int64(32), got.Assets[0].Accounts)
				assert.True(t, decimal.RequireFromString("20460").Equal(got.Assets[0].Available))
				assert.True(t, decimal.RequireFromString("0").Equal(got.Assets[0].OnHold))
				assertDBInstant(t, "2026-12-02T19:53:00.888516758Z", got.UpdatedAt)
			},
		},
		{
			scenario: "ledger-metrics-lidas-v2", surface: "v2", path: "/dashboard/metrics", body: dbMetricsDefault,
			read: func(t *testing.T, f dbFacade) {
				t.Helper()

				got, err := f.GetMetrics(context.Background(), dbOrgID, dbLedgerID, models.DashboardWindow{})
				require.NoError(t, err)
				assert.Equal(t, int64(71), got.Total)
				assert.Equal(t, map[string]int64{"APPROVED": 71, "CANCELED": 0, "CREATED": 0, "NOTED": 0, "PENDING": 0}, got.ByStatus)
				assertDBAssetVolumes(t, []dbAssetVolume{{"BRL", "21450", 71}}, got.VolumeByAsset)
				assertDBAssetVolumes(t, []dbAssetVolume{}, got.ReversalsByAsset)
				assertDBInstant(t, "2026-11-02T19:54:00Z", got.WindowStart)
				assertDBInstant(t, "2026-12-02T19:54:00Z", got.WindowEnd)
				assertDBInstant(t, "2026-12-02T19:53:00.900319176Z", got.UpdatedAt)
			},
		},
		{
			scenario: "ledger-metrics-lidas-v1", surface: "v1", path: "/dashboard/metrics", body: dbMetrics7dV1,
			wantQuery: url.Values{"period": {"7d"}},
			read: func(t *testing.T, f dbFacade) {
				t.Helper()

				got, err := f.GetMetrics(context.Background(), dbOrgID, dbLedgerID, models.DashboardWindow{Period: "7d"})
				require.NoError(t, err)
				assert.Equal(t, int64(0), got.Total)
				assert.Equal(t, byStatusAllZero, got.ByStatus)
				assertDBAssetVolumes(t, []dbAssetVolume{}, got.VolumeByAsset)
				assertDBAssetVolumes(t, []dbAssetVolume{}, got.ReversalsByAsset)
				assertDBInstant(t, "2026-11-25T19:54:00Z", got.WindowStart)
			},
		},
		{
			scenario: "ledger-volume-lido-v2", surface: "v2", path: "/dashboard/volume", body: dbVolume7d,
			wantQuery: url.Values{"period": {"7d"}},
			read: func(t *testing.T, f dbFacade) {
				t.Helper()

				got, err := f.GetVolume(context.Background(), dbOrgID, dbLedgerID, models.DashboardWindow{Period: "7d"})
				require.NoError(t, err)
				assertDBDates(t, []string{
					"2026-11-25", "2026-11-26", "2026-11-27", "2026-11-28",
					"2026-11-29", "2026-11-30", "2026-12-01", "2026-12-02",
				}, got.Points)
				assertDBInstant(t, "2026-11-25T19:54:00Z", got.WindowStart)
				assertDBInstant(t, "2026-12-02T19:54:00Z", got.WindowEnd)
				assertDBInstant(t, "2026-12-02T19:53:00.920548204Z", got.UpdatedAt)
			},
		},
		{
			scenario: "ledger-volume-lido-v1", surface: "v1", path: "/dashboard/volume", body: dbVolumeDatesV1,
			wantQuery: url.Values{"start_date": {"2026-11-30"}, "end_date": {"2026-12-02"}},
			read: func(t *testing.T, f dbFacade) {
				t.Helper()

				got, err := f.GetVolume(context.Background(), dbOrgID, dbLedgerID,
					models.DashboardWindow{StartDate: "2026-11-30", EndDate: "2026-12-02"})
				require.NoError(t, err)
				assertDBDates(t, []string{"2026-11-30", "2026-12-01", "2026-12-02"}, got.Points)
				assertDBInstant(t, "2026-11-30T00:00:00Z", got.WindowStart)
				assertDBInstant(t, "2026-12-03T00:00:00Z", got.WindowEnd)
			},
		},
	}...)

	// The scenarios below hold on both versions.
	for _, s := range []string{"v1", "v2"} {
		tests = append(tests, []readRow{
			{
				// Captured on /v2 (ledger-assets-v2-ledger-inexistente), served
				// here on both versions.
				scenario: "ledger-assets-vazios-entregues/" + s, surface: s, path: "/dashboard/assets", body: dbAssetsUnknownLedger,
				read: func(t *testing.T, f dbFacade) {
					t.Helper()

					got, err := f.GetAssets(context.Background(), dbOrgID, dbLedgerID)
					require.NoError(t, err)
					require.NotNil(t, got)
					assert.NotNil(t, got.Assets)
					assert.Empty(t, got.Assets)
					assertDBInstant(t, "2026-12-02T19:53:00.944230456Z", got.UpdatedAt)
				},
			},
			{
				scenario: "ledger-metrics-status-desconhecido-entregue/" + s, surface: s, path: "/dashboard/metrics", body: dbMetricsUnknownStatus,
				read: func(t *testing.T, f dbFacade) {
					t.Helper()

					got, err := f.GetMetrics(context.Background(), dbOrgID, dbLedgerID, models.DashboardWindow{})
					require.NoError(t, err)
					assert.Equal(t, int64(72), got.Total)
					assert.Equal(t, map[string]int64{"APPROVED": 71, "CANCELED": 0, "CREATED": 0, "NOTED": 0, "PENDING": 0, "SETTLING": 1}, got.ByStatus)
				},
			},
			{
				scenario: "ledger-volume-ponto-com-ativos/" + s, surface: s, path: "/dashboard/volume", body: dbVolumePointWithAssets,
				read: func(t *testing.T, f dbFacade) {
					t.Helper()

					got, err := f.GetVolume(context.Background(), dbOrgID, dbLedgerID, models.DashboardWindow{})
					require.NoError(t, err)
					require.Len(t, got.Points, 2)
					assert.Equal(t, "2026-12-02", got.Points[1].Date)
					assert.Equal(t, int64(3), got.Points[1].Transactions)
					assertDBAssetVolumes(t, []dbAssetVolume{{"BRL", "150.75", 2}, {"USD", "20.5", 1}}, got.Points[1].ByAsset)
				},
			},
		}...)
	}

	surfaces := map[string]dbSurface{}
	for _, s := range dbSurfaces() {
		surfaces[s.name] = s
	}

	for _, tt := range tests {
		t.Run(tt.scenario, func(t *testing.T) {
			s := surfaces[tt.surface]
			rec, srv := newAPServer(t, http.StatusOK, tt.body)

			tt.read(t, s.facade(newTestLedgerClient(t, srv)))

			req := rec.only(t)
			assert.Equal(t, http.MethodGet, req.method)
			assert.Equal(t, s.prefix+dbScope+tt.path, req.path)
			assert.Empty(t, req.body, "a dashboard read carries no body")

			if tt.wantQuery == nil {
				assert.Empty(t, req.raw, "the request carries no query")
			} else {
				assert.Equal(t, tt.wantQuery, req.query)
			}
		})
	}
}

func TestDashboardsFacade_WindowSentAsGiven(t *testing.T) {
	tests := []struct {
		scenario  string
		window    models.DashboardWindow
		wantQuery url.Values // nil: the request carries no query at all
	}{
		{scenario: "ledger-janela-zero-sem-query"},
		{
			scenario:  "ledger-janela-por-periodo",
			window:    models.DashboardWindow{Period: "90d"},
			wantQuery: url.Values{"period": {"90d"}},
		},
		{
			scenario:  "ledger-janela-por-datas-como-informadas",
			window:    models.DashboardWindow{StartDate: "2026-11-30T00:00:00-03:00", EndDate: "2026-12-02 23:59:59"},
			wantQuery: url.Values{"start_date": {"2026-11-30T00:00:00-03:00"}, "end_date": {"2026-12-02 23:59:59"}},
		},
	}

	for _, s := range dbSurfaces() {
		for _, r := range dbWindowedReads() {
			for _, tt := range tests {
				t.Run(tt.scenario+"/"+s.name+"/"+r.name, func(t *testing.T) {
					// The captured body of the read, reused as the reply to every
					// window: the request is what is checked here.
					rec, srv := newAPServer(t, http.StatusOK, r.okBody)

					ok, err := r.call(context.Background(), s.facade(newTestLedgerClient(t, srv)), dbOrgID, dbLedgerID, tt.window)
					require.NoError(t, err)
					assert.True(t, ok)

					req := rec.only(t)
					assert.Equal(t, s.prefix+dbScope+r.path, req.path)

					if tt.wantQuery == nil {
						assert.Empty(t, req.raw, "the zero window sends no query")
					} else {
						assert.Equal(t, tt.wantQuery, req.query)
					}
				})
			}
		}
	}
}

func TestDashboardsFacade_LocalWindowRefusals(t *testing.T) {
	tests := []struct {
		scenario string
		window   models.DashboardWindow
	}{
		{"ledger-janela-periodo-com-datas-recusada/period and start", models.DashboardWindow{Period: "7d", StartDate: "2026-11-01"}},
		{"ledger-janela-periodo-com-datas-recusada/period and end", models.DashboardWindow{Period: "7d", EndDate: "2026-11-02"}},
		{"ledger-janela-periodo-com-datas-recusada/period and both dates", models.DashboardWindow{Period: "7d", StartDate: "2026-11-01", EndDate: "2026-11-02"}},
		{"ledger-janela-data-sozinha-recusada/start only", models.DashboardWindow{StartDate: "2026-11-01"}},
		{"ledger-janela-data-sozinha-recusada/end only", models.DashboardWindow{EndDate: "2026-11-02"}},
		// A blank Period is not empty: it is compared with "" as given, so it is
		// ambiguous with a date.
		{"ledger-janela-periodo-com-datas-recusada/blank period and start", models.DashboardWindow{Period: " ", StartDate: "2026-11-01"}},
	}

	for _, s := range dbSurfaces() {
		for _, r := range dbWindowedReads() {
			for _, tt := range tests {
				t.Run(tt.scenario+"/"+s.name+"/"+r.name, func(t *testing.T) {
					rec, srv := dbRefusingServer(t)

					ok, err := r.call(context.Background(), s.facade(newTestLedgerClient(t, srv)), dbOrgID, dbLedgerID, tt.window)
					require.Error(t, err)
					assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)

					var sdkErr *sdkerrors.Error
					require.ErrorAs(t, err, &sdkErr)
					assert.Equal(t, s.operationPrefix+r.method, sdkErr.Operation)
					assert.False(t, ok, "the result must be nil alongside the error")
					assert.Empty(t, rec.all(), "a refused window must never reach the server")
				})
			}
		}
	}
}

func TestDashboardsFacade_PathIDRefusals(t *testing.T) {
	valid := [2]string{dbOrgID, dbLedgerID}

	for _, s := range dbSurfaces() {
		for _, r := range dbReads() {
			for position, param := range [2]string{s.orgParam, "ledgerID"} {
				for _, bad := range []string{"", " ", "..", "a/b", `a\b`, "a%2Fb", " " + valid[position]} {
					t.Run("ledger-dashboard-id-invalido-recusado/"+s.name+"/"+r.name+"/"+param+"="+strconv.Quote(bad), func(t *testing.T) {
						rec, srv := dbRefusingServer(t)

						values := valid
						values[position] = bad

						ok, err := r.call(context.Background(), s.facade(newTestLedgerClient(t, srv)), values[0], values[1], models.DashboardWindow{})
						require.Error(t, err)
						assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)

						var sdkErr *sdkerrors.Error
						require.ErrorAs(t, err, &sdkErr)
						assert.Equal(t, s.operationPrefix+r.method, sdkErr.Operation)
						assert.Contains(t, err.Error(), param)
						assert.False(t, ok)
						assert.Empty(t, rec.all(), "a refused path id must never reach the server")
					})
				}
			}
		}

		for _, r := range dbWindowedReads() {
			t.Run("ledger-dashboard-id-invalido-recusado/"+s.name+"/"+r.name+"/ids before window", func(t *testing.T) {
				rec, srv := dbRefusingServer(t)

				ok, err := r.call(context.Background(), s.facade(newTestLedgerClient(t, srv)), "", dbLedgerID,
					models.DashboardWindow{Period: "7d", StartDate: "2026-11-01"})
				require.Error(t, err)
				assert.Contains(t, err.Error(), s.orgParam, "the path ids are checked before the window")
				assert.NotContains(t, err.Error(), "ambiguous dashboard window")
				assert.False(t, ok)
				assert.Empty(t, rec.all())
			})
		}
	}
}

func TestDashboardsFacade_WindowValueReachesTheServer(t *testing.T) {
	// Only an ambiguous window is refused locally; the server refuses the rest
	// with 0498. Captured: period=15d, start_date=2026-01-01&end_date=2026-12-01
	// and start_date=ontem&end_date=hoje all answered the body of
	// ledger-janela-invalida-v2-periodo on /v2; on /v1 only period=15d was
	// captured, and its body is reused for the other two. The whitespace rows
	// were not captured: the 0498 body is reused as their reply, and what is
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

	for _, s := range dbSurfaces() {
		for _, r := range dbWindowedReads() {
			for _, tt := range tests {
				t.Run("ledger-janela-valor-segue-ao-servidor/"+s.name+"/"+r.name+"/"+tt.name, func(t *testing.T) {
					rec, srv := newAPServer(t, http.StatusBadRequest, s.windowBody)

					ok, err := r.call(context.Background(), s.facade(newTestLedgerClient(t, srv)), dbOrgID, dbLedgerID, tt.window)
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
}

// dbRefusal is one server refusal served to a dashboard read.
type dbRefusal struct {
	name        string
	windowed    bool // only the reads that take a window
	status      int
	contentType string
	body        string
	wantCode    string // empty: the body carries no code
}

// checkDBServerRefusal serves tt to read r of surface s and checks that the
// refusal comes back with its status and code, no result, and exactly one
// request on the read's path.
func checkDBServerRefusal(t *testing.T, s dbSurface, r dbRead, tt dbRefusal) {
	t.Helper()

	var (
		mu    sync.Mutex
		paths []string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		paths = append(paths, req.URL.Path)
		mu.Unlock()

		w.Header().Set("Content-Type", tt.contentType)
		w.WriteHeader(tt.status)
		_, _ = w.Write([]byte(tt.body))
	}))
	t.Cleanup(srv.Close)

	window := models.DashboardWindow{}
	if tt.windowed {
		window.Period = "15d"
	}

	ok, err := r.call(context.Background(), s.facade(newTestLedgerClient(t, srv)), dbOrgID, dbLedgerID, window)
	require.Error(t, err)

	var sdkErr *sdkerrors.Error
	require.ErrorAs(t, err, &sdkErr)
	assert.Equal(t, tt.status, sdkerrors.GetStatusCode(err))

	if tt.wantCode != "" {
		assert.Equal(t, tt.wantCode, sdkErr.APICode)
	}

	assert.False(t, ok)

	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, []string{s.prefix + dbScope + r.path}, paths, "one request, and no alternative path is tried")
}

func TestDashboardsFacade_ServerRefusalsKeepStatusAndCode(t *testing.T) {
	for _, s := range dbSurfaces() {
		refusals := []dbRefusal{
			// ledger-janela-invalida-repassada-v1, ledger-janela-invalida-repassada-v2:
			// captured bodies
			{"ledger-janela-invalida-repassada-" + s.name, true, http.StatusBadRequest, s.refusalType, s.windowBody, "0498"},
			// inferred bodies, see dbErrNoRouteV2
			{"ledger-servidor-sem-a-rota-de-dashboard/" + s.name, false, http.StatusNotFound, s.refusalType, s.noRouteBody, "0484"},
			// derived bodies, client without retry
			{"ledger-dashboard-indisponibilidade-repassada/" + s.name, false, http.StatusServiceUnavailable, s.refusalType, s.unavailableBody, ""},
		}

		for _, r := range dbReads() {
			for _, tt := range refusals {
				if tt.windowed && !r.windowed {
					continue
				}

				t.Run(tt.name+"/"+r.name, func(t *testing.T) {
					checkDBServerRefusal(t, s, r, tt)
				})
			}
		}
	}
}

func TestDashboardsFacade_EmptySuccessBody(t *testing.T) {
	// Derived bodies. A 2xx without a dashboard is an error with a nil result.
	for _, s := range dbSurfaces() {
		for _, r := range dbReads() {
			for _, body := range []string{"", "null", "{}"} {
				t.Run("ledger-dashboard-corpo-vazio/"+s.name+"/"+r.name+"/"+strconv.Quote(body), func(t *testing.T) {
					srv := emptyBodyServer(t, http.StatusOK, body)

					ok, err := r.call(context.Background(), s.facade(newTestLedgerClient(t, srv)), dbOrgID, dbLedgerID, models.DashboardWindow{})
					require.Error(t, err)
					assert.True(t, sdkerrors.IsResponseDecodeError(err), "want a response-decode error, got %v", err)
					assert.False(t, ok, "the result must be nil alongside the error")
				})
			}
		}
	}
}

func TestDashboardsFacade_IncompleteResponseRefused(t *testing.T) {
	// Derived bodies: the captured body of each read with one top-level field
	// removed, or a required non-list field set to null. A list set to null is
	// accepted (see TestDashboardsFacade_NullListAccepted).
	type incomplete struct {
		scenario string
		read     string
		body     string
		missing  string
	}

	cases := []incomplete{
		{"ledger-assets-incompletos-recusados", "assets", `{"message":"ok"}`, "updatedAt, assets"},
	}

	add := func(scenario, read, captured string, required, lists []string) {
		for _, field := range append(append([]string(nil), required...), lists...) {
			cases = append(cases, incomplete{scenario + "/no " + field, read, dbWithout(t, captured, field, false), field})
		}

		for _, field := range required {
			cases = append(cases, incomplete{scenario + "/" + field + " null", read, dbWithout(t, captured, field, true), field})
		}
	}

	add("ledger-assets-incompletos-recusados", "assets", dbAssets, []string{"updatedAt"}, []string{"assets"})
	add("ledger-metrics-incompletas-recusadas", "metrics", dbMetricsDefault,
		[]string{"total", "byStatus", "windowStart", "windowEnd", "updatedAt"}, []string{"volumeByAsset", "reversalsByAsset"})
	add("ledger-volume-incompleto-recusado", "volume", dbVolume7d,
		[]string{"windowStart", "windowEnd", "updatedAt"}, []string{"points"})

	reads := map[string]dbRead{}
	for _, r := range dbReads() {
		reads[r.name] = r
	}

	for _, s := range dbSurfaces() {
		for _, c := range cases {
			r := reads[c.read]

			t.Run(c.scenario+"/"+s.name, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusOK, c.body)

				ok, err := r.call(context.Background(), s.facade(newTestLedgerClient(t, srv)), dbOrgID, dbLedgerID, models.DashboardWindow{})
				require.Error(t, err)
				assert.True(t, sdkerrors.IsResponseDecodeError(err), "want a response-decode error, got %v", err)
				assert.Contains(t, err.Error(), "missing "+c.missing)

				var sdkErr *sdkerrors.Error
				require.ErrorAs(t, err, &sdkErr)
				assert.Equal(t, s.operationPrefix+r.method, sdkErr.Operation)
				assert.False(t, ok, "the result must be nil alongside the error")
				assert.Len(t, rec.all(), 1)
			})
		}
	}
}

func TestDashboardsFacade_NullListAccepted(t *testing.T) {
	// Derived bodies: the captured body of each read with one list set to null,
	// which the contract allows.
	for _, s := range dbSurfaces() {
		t.Run("ledger-dashboard-lista-nula-aceita/"+s.name+"/assets", func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusOK, dbWithout(t, dbAssets, "assets", true))

			got, err := s.facade(newTestLedgerClient(t, srv)).GetAssets(context.Background(), dbOrgID, dbLedgerID)
			require.NoError(t, err)
			require.NotNil(t, got)
			assert.Nil(t, got.Assets)
			assertDBInstant(t, "2026-12-02T19:53:00.888516758Z", got.UpdatedAt)
		})

		t.Run("ledger-dashboard-lista-nula-aceita/"+s.name+"/metrics volumeByAsset", func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusOK, dbWithout(t, dbMetricsDefault, "volumeByAsset", true))

			got, err := s.facade(newTestLedgerClient(t, srv)).GetMetrics(context.Background(), dbOrgID, dbLedgerID, models.DashboardWindow{})
			require.NoError(t, err)
			require.NotNil(t, got)
			assertDBAssetVolumes(t, nil, got.VolumeByAsset)
			assertDBAssetVolumes(t, []dbAssetVolume{}, got.ReversalsByAsset)
			assert.Equal(t, int64(71), got.Total)
		})

		t.Run("ledger-dashboard-lista-nula-aceita/"+s.name+"/metrics reversalsByAsset", func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusOK, dbWithout(t, dbMetricsDefault, "reversalsByAsset", true))

			got, err := s.facade(newTestLedgerClient(t, srv)).GetMetrics(context.Background(), dbOrgID, dbLedgerID, models.DashboardWindow{})
			require.NoError(t, err)
			require.NotNil(t, got)
			assertDBAssetVolumes(t, []dbAssetVolume{{"BRL", "21450", 71}}, got.VolumeByAsset)
			assertDBAssetVolumes(t, nil, got.ReversalsByAsset)
		})

		t.Run("ledger-dashboard-lista-nula-aceita/"+s.name+"/volume points", func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusOK, dbWithout(t, dbVolume7d, "points", true))

			got, err := s.facade(newTestLedgerClient(t, srv)).GetVolume(context.Background(), dbOrgID, dbLedgerID, models.DashboardWindow{})
			require.NoError(t, err)
			require.NotNil(t, got)
			assert.Nil(t, got.Points)
			assertDBInstant(t, "2026-11-25T19:54:00Z", got.WindowStart)
		})
	}
}

func TestDashboardsFacade_ExplicitZerosDelivered(t *testing.T) {
	// Captured on /v2 (ledger-metrics-v2-ledger-inexistente), served here on
	// both versions.
	for _, s := range dbSurfaces() {
		t.Run("ledger-dashboard-zeros-explicitos-entregues/"+s.name, func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusOK, dbMetricsUnknownLedger)

			got, err := s.facade(newTestLedgerClient(t, srv)).GetMetrics(context.Background(), dbOrgID, dbLedgerID, models.DashboardWindow{})
			require.NoError(t, err)
			require.NotNil(t, got)
			assert.Equal(t, int64(0), got.Total)
			assert.Equal(t, map[string]int64{"APPROVED": 0, "CANCELED": 0, "CREATED": 0, "NOTED": 0, "PENDING": 0}, got.ByStatus)
			assertDBAssetVolumes(t, []dbAssetVolume{}, got.VolumeByAsset)
			assertDBAssetVolumes(t, []dbAssetVolume{}, got.ReversalsByAsset)
			assertDBInstant(t, "2026-12-02T19:53:00.94907635Z", got.UpdatedAt)
		})
	}
}

func TestDashboardsFacade_ExactValues(t *testing.T) {
	// Derived bodies, see dbAssetsExactValues and dbMetricsExactValues.
	for _, s := range dbSurfaces() {
		t.Run("ledger-dashboard-valores-exatos/"+s.name+"/assets", func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusOK, dbAssetsExactValues)

			got, err := s.facade(newTestLedgerClient(t, srv)).GetAssets(context.Background(), dbOrgID, dbLedgerID)
			require.NoError(t, err)
			require.Len(t, got.Assets, 1)
			assert.Equal(t, int64(3000000000), got.Assets[0].Accounts)
			assert.True(t, decimal.RequireFromString("1234567890123.00000001").Equal(got.Assets[0].Available),
				"available = %s", got.Assets[0].Available)
			assert.True(t, decimal.RequireFromString("0.00000002").Equal(got.Assets[0].OnHold),
				"onHold = %s", got.Assets[0].OnHold)
		})

		t.Run("ledger-dashboard-valores-exatos/"+s.name+"/metrics", func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusOK, dbMetricsExactValues)

			got, err := s.facade(newTestLedgerClient(t, srv)).GetMetrics(context.Background(), dbOrgID, dbLedgerID, models.DashboardWindow{})
			require.NoError(t, err)
			assert.Equal(t, int64(3000000000), got.Total)
			assertDBAssetVolumes(t, []dbAssetVolume{{"BRL", "1234567890123.00000001", 3000000000}}, got.VolumeByAsset)
		})
	}
}

func TestDashboardsFacade_ReadRetriedOn503(t *testing.T) {
	// The 503 bodies are derived (see dbErrUnavailableV2); the 200 body is
	// captured.
	for _, s := range dbSurfaces() {
		t.Run("ledger-dashboard-repetido-em-503/"+s.name, func(t *testing.T) {
			var calls atomic.Int32

			rec, srv := newAPServerFunc(t, func(*http.Request) (int, string) {
				if calls.Add(1) == 1 {
					return http.StatusServiceUnavailable, s.unavailableBody
				}

				return http.StatusOK, dbMetricsDefault
			})

			got, err := s.facade(newRetryingBalancesLedgerClient(t, srv)).GetMetrics(context.Background(), dbOrgID, dbLedgerID,
				models.DashboardWindow{Period: "30d"})
			require.NoError(t, err)

			reqs := rec.all()
			require.Len(t, reqs, 2, "one 503 and one retry")

			for _, req := range reqs {
				assert.Equal(t, http.MethodGet, req.method)
				assert.Equal(t, s.prefix+dbScope+"/dashboard/metrics", req.path)
				assert.Equal(t, url.Values{"period": {"30d"}}, req.query)
				assert.Empty(t, req.body)
			}

			assert.Equal(t, reqs[0].raw, reqs[1].raw, "the retry sends the same request")

			require.NotNil(t, got)
			assert.Equal(t, int64(71), got.Total)
			assertDBAssetVolumes(t, []dbAssetVolume{{"BRL", "21450", 71}}, got.VolumeByAsset)
		})
	}
}
