package models

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Response bodies of GET .../dashboard/{assets,metrics,volume}.
const (
	// capturedLedgerDashboardAssetsV2 is the 200 body of the ledger-assets-v2
	// exchange served by a local Midaz ledger on 2026-12-02.
	capturedLedgerDashboardAssetsV2 = `{"assets":[{"asset":"BRL","accounts":32,"available":"20460","onHold":"0"}],"updatedAt":"2026-12-02T19:53:00.888516758Z"}`
	// capturedLedgerDashboardMetricsV2 is the 200 body of the
	// ledger-metrics-v2-padrao exchange (no window sent) served by a local Midaz
	// ledger on 2026-12-02.
	capturedLedgerDashboardMetricsV2 = `{"total":71,"byStatus":{"APPROVED":71,"CANCELED":0,"CREATED":0,"NOTED":0,"PENDING":0},"volumeByAsset":[{"asset":"BRL","amount":"21450","transactions":71}],"reversalsByAsset":[],"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.900319176Z"}`
	// capturedLedgerDashboardVolumeV2 is the 200 body of the ledger-volume-v2-7d
	// exchange (period=7d) served by a local Midaz ledger on 2026-12-02.
	capturedLedgerDashboardVolumeV2 = `{"points":[{"date":"2026-11-25","transactions":0,"byAsset":[]},{"date":"2026-11-26","transactions":0,"byAsset":[]},{"date":"2026-11-27","transactions":0,"byAsset":[]},{"date":"2026-11-28","transactions":0,"byAsset":[]},{"date":"2026-11-29","transactions":0,"byAsset":[]},{"date":"2026-11-30","transactions":0,"byAsset":[]},{"date":"2026-12-01","transactions":0,"byAsset":[]},{"date":"2026-12-02","transactions":0,"byAsset":[]}],"windowStart":"2026-11-25T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.920548204Z"}`

	// Derived: the local ledger has no such values. Amounts past float64
	// precision and counts past int32, in the shape of
	// capturedLedgerDashboardAssetsV2.
	derivedLedgerDashboardAssetsExactValues = `{"assets":[{"asset":"BRL","accounts":3000000000,"available":"1234567890123.00000001","onHold":"0.00000002"}],"updatedAt":"2026-12-02T19:53:00.888516758Z"}`
	// Derived: the local ledger has no such values, no reversals and no status
	// outside the five it knows. Amounts past float64 precision, counts past
	// int32 and a status key the SDK does not know (SETTLING), in the shape of
	// capturedLedgerDashboardMetricsV2.
	derivedLedgerDashboardMetricsExactValues = `{"total":3000000008,"byStatus":{"APPROVED":3000000001,"SETTLING":7},"volumeByAsset":[{"asset":"BRL","amount":"1234567890123.00000001","transactions":3000000000}],"reversalsByAsset":[{"asset":"BRL","amount":"0.00000002","transactions":1}],"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.900319176Z"}`
	// Derived: the local ledger had no transactions in the 7d window. A day
	// with two assets and counts past int32, in the shape of
	// capturedLedgerDashboardVolumeV2.
	derivedLedgerDashboardVolumePointWithAssets = `{"points":[{"date":"2026-12-01","transactions":0,"byAsset":[]},{"date":"2026-12-02","transactions":3000000003,"byAsset":[{"asset":"BRL","amount":"150.75","transactions":3000000002},{"asset":"USD","amount":"20.5","transactions":1}]}],"windowStart":"2026-12-01T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.920548204Z"}`

	// Derived: every list sent as null, which the contract allows, with the
	// other fields of the captured bodies.
	derivedLedgerDashboardAssetsNullList  = `{"assets":null,"updatedAt":"2026-12-02T19:53:00.888516758Z"}`
	derivedLedgerDashboardMetricsNullList = `{"total":0,"byStatus":{"APPROVED":0},"volumeByAsset":null,"reversalsByAsset":null,"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.900319176Z"}`
	derivedLedgerDashboardVolumeNullList  = `{"points":null,"windowStart":"2026-11-25T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.920548204Z"}`
	// Derived: a point whose byAsset is sent as null, which the contract
	// allows, with the other fields of capturedLedgerDashboardVolumeV2.
	derivedLedgerDashboardVolumePointNullByAsset = `{"points":[{"date":"2026-12-02","transactions":0,"byAsset":null}],"windowStart":"2026-11-25T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.920548204Z"}`
)

// wantLedgerDashboardAssetVolume is the expected content of one
// LedgerDashboardAssetVolume, with the amount as its decimal text.
type wantLedgerDashboardAssetVolume struct {
	asset        string
	amount       string
	transactions int64
}

// assertLedgerDashboardAssetVolumes checks got against want item by item. A nil
// want expects a nil slice; a non-nil empty want expects a non-nil empty slice.
func assertLedgerDashboardAssetVolumes(t *testing.T, want []wantLedgerDashboardAssetVolume, got []LedgerDashboardAssetVolume) {
	t.Helper()

	if want == nil {
		assert.Nil(t, got)

		return
	}

	require.NotNil(t, got)
	require.Len(t, got, len(want))

	for i, w := range want {
		assert.Equal(t, w.asset, got[i].Asset, "item %d asset", i)
		assert.True(t, decimal.RequireFromString(w.amount).Equal(got[i].Amount),
			"item %d amount = %s, want %s", i, got[i].Amount, w.amount)
		assert.Equal(t, w.transactions, got[i].Transactions, "item %d transactions", i)
	}
}

// assertDashboardInstant checks that got is the instant written in want.
func assertDashboardInstant(t *testing.T, want string, got time.Time, field string) {
	t.Helper()

	wantTime, err := time.Parse(time.RFC3339Nano, want)
	require.NoError(t, err)
	assert.True(t, wantTime.Equal(got), "%s = %s, want %s", field, got.Format(time.RFC3339Nano), want)
}

func TestLedgerDashboardAssetsDecodes(t *testing.T) {
	type wantPosition struct {
		asset     string
		accounts  int64
		available string
		onHold    string
	}

	tests := []struct {
		name          string
		body          string
		wantAssets    []wantPosition
		wantUpdatedAt string
	}{
		{
			name:          "ledger-assets-v2",
			body:          capturedLedgerDashboardAssetsV2,
			wantAssets:    []wantPosition{{asset: "BRL", accounts: 32, available: "20460", onHold: "0"}},
			wantUpdatedAt: "2026-12-02T19:53:00.888516758Z",
		},
		{
			name:          "ledger-dashboard-valores-exatos",
			body:          derivedLedgerDashboardAssetsExactValues,
			wantAssets:    []wantPosition{{asset: "BRL", accounts: 3000000000, available: "1234567890123.00000001", onHold: "0.00000002"}},
			wantUpdatedAt: "2026-12-02T19:53:00.888516758Z",
		},
		{
			name:          "ledger-dashboard-lista-nula-aceita",
			body:          derivedLedgerDashboardAssetsNullList,
			wantAssets:    nil,
			wantUpdatedAt: "2026-12-02T19:53:00.888516758Z",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got LedgerDashboardAssets
			require.NoError(t, json.Unmarshal([]byte(tt.body), &got))

			if tt.wantAssets == nil {
				assert.Nil(t, got.Assets)
			} else {
				require.Len(t, got.Assets, len(tt.wantAssets))

				for i, w := range tt.wantAssets {
					assert.Equal(t, w.asset, got.Assets[i].Asset)
					assert.Equal(t, w.accounts, got.Assets[i].Accounts)
					assert.True(t, decimal.RequireFromString(w.available).Equal(got.Assets[i].Available),
						"available = %s, want %s", got.Assets[i].Available, w.available)
					assert.True(t, decimal.RequireFromString(w.onHold).Equal(got.Assets[i].OnHold),
						"onHold = %s, want %s", got.Assets[i].OnHold, w.onHold)
				}
			}

			assertDashboardInstant(t, tt.wantUpdatedAt, got.UpdatedAt, "updatedAt")
		})
	}
}

func TestLedgerDashboardMetricsDecodes(t *testing.T) {
	tests := []struct {
		name          string
		body          string
		wantTotal     int64
		wantByStatus  map[string]int64
		wantVolume    []wantLedgerDashboardAssetVolume
		wantReversals []wantLedgerDashboardAssetVolume
	}{
		{
			name:      "ledger-metrics-v2-padrao",
			body:      capturedLedgerDashboardMetricsV2,
			wantTotal: 71,
			wantByStatus: map[string]int64{
				"APPROVED": 71, "CANCELED": 0, "CREATED": 0, "NOTED": 0, "PENDING": 0,
			},
			wantVolume:    []wantLedgerDashboardAssetVolume{{asset: "BRL", amount: "21450", transactions: 71}},
			wantReversals: []wantLedgerDashboardAssetVolume{},
		},
		{
			name:          "ledger-dashboard-valores-exatos",
			body:          derivedLedgerDashboardMetricsExactValues,
			wantTotal:     3000000008,
			wantByStatus:  map[string]int64{"APPROVED": 3000000001, "SETTLING": 7},
			wantVolume:    []wantLedgerDashboardAssetVolume{{asset: "BRL", amount: "1234567890123.00000001", transactions: 3000000000}},
			wantReversals: []wantLedgerDashboardAssetVolume{{asset: "BRL", amount: "0.00000002", transactions: 1}},
		},
		{
			name:          "ledger-dashboard-lista-nula-aceita",
			body:          derivedLedgerDashboardMetricsNullList,
			wantTotal:     0,
			wantByStatus:  map[string]int64{"APPROVED": 0},
			wantVolume:    nil,
			wantReversals: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got LedgerDashboardMetrics
			require.NoError(t, json.Unmarshal([]byte(tt.body), &got))

			assert.Equal(t, tt.wantTotal, got.Total)
			assert.Equal(t, tt.wantByStatus, got.ByStatus)
			assertLedgerDashboardAssetVolumes(t, tt.wantVolume, got.VolumeByAsset)
			assertLedgerDashboardAssetVolumes(t, tt.wantReversals, got.ReversalsByAsset)
			assertDashboardInstant(t, "2026-11-02T19:54:00Z", got.WindowStart, "windowStart")
			assertDashboardInstant(t, "2026-12-02T19:54:00Z", got.WindowEnd, "windowEnd")
			assertDashboardInstant(t, "2026-12-02T19:53:00.900319176Z", got.UpdatedAt, "updatedAt")
		})
	}
}

func TestLedgerDashboardVolumeDecodes(t *testing.T) {
	type wantPoint struct {
		date         string
		transactions int64
		byAsset      []wantLedgerDashboardAssetVolume
	}

	emptyDay := func(date string) wantPoint {
		return wantPoint{date: date, byAsset: []wantLedgerDashboardAssetVolume{}}
	}

	tests := []struct {
		name            string
		body            string
		wantPoints      []wantPoint
		wantWindowStart string
		wantWindowEnd   string
	}{
		{
			name: "ledger-volume-v2-7d",
			body: capturedLedgerDashboardVolumeV2,
			wantPoints: []wantPoint{
				emptyDay("2026-11-25"), emptyDay("2026-11-26"), emptyDay("2026-11-27"), emptyDay("2026-11-28"),
				emptyDay("2026-11-29"), emptyDay("2026-11-30"), emptyDay("2026-12-01"), emptyDay("2026-12-02"),
			},
			wantWindowStart: "2026-11-25T19:54:00Z",
			wantWindowEnd:   "2026-12-02T19:54:00Z",
		},
		{
			name: "ledger-volume-ponto-com-ativos",
			body: derivedLedgerDashboardVolumePointWithAssets,
			wantPoints: []wantPoint{
				emptyDay("2026-12-01"),
				{
					date:         "2026-12-02",
					transactions: 3000000003,
					byAsset: []wantLedgerDashboardAssetVolume{
						{asset: "BRL", amount: "150.75", transactions: 3000000002},
						{asset: "USD", amount: "20.5", transactions: 1},
					},
				},
			},
			wantWindowStart: "2026-12-01T19:54:00Z",
			wantWindowEnd:   "2026-12-02T19:54:00Z",
		},
		{
			name:            "ledger-dashboard-lista-nula-aceita",
			body:            derivedLedgerDashboardVolumeNullList,
			wantPoints:      nil,
			wantWindowStart: "2026-11-25T19:54:00Z",
			wantWindowEnd:   "2026-12-02T19:54:00Z",
		},
		{
			name:            "ledger-dashboard-lista-nula-aceita-byAsset",
			body:            derivedLedgerDashboardVolumePointNullByAsset,
			wantPoints:      []wantPoint{{date: "2026-12-02", transactions: 0, byAsset: nil}},
			wantWindowStart: "2026-11-25T19:54:00Z",
			wantWindowEnd:   "2026-12-02T19:54:00Z",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got LedgerDashboardVolume
			require.NoError(t, json.Unmarshal([]byte(tt.body), &got))

			if tt.wantPoints == nil {
				assert.Nil(t, got.Points)
			} else {
				require.Len(t, got.Points, len(tt.wantPoints))

				for i, w := range tt.wantPoints {
					assert.Equal(t, w.date, got.Points[i].Date, "point %d date", i)
					assert.Equal(t, w.transactions, got.Points[i].Transactions, "point %d transactions", i)
					assertLedgerDashboardAssetVolumes(t, w.byAsset, got.Points[i].ByAsset)
				}
			}

			assertDashboardInstant(t, tt.wantWindowStart, got.WindowStart, "windowStart")
			assertDashboardInstant(t, tt.wantWindowEnd, got.WindowEnd, "windowEnd")
			assertDashboardInstant(t, "2026-12-02T19:53:00.920548204Z", got.UpdatedAt, "updatedAt")
		})
	}
}
