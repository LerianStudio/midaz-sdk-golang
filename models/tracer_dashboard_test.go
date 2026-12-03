package models

import (
	"encoding/json"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Response bodies of GET /v1/dashboard/{metrics,volume,top-rules,fraud-types}
// on the Tracer.
const (
	// capturedTracerDashboardMetrics is the 200 body of the tracer-metrics-padrao
	// exchange (no window sent) served by a local Tracer on 2026-12-02.
	capturedTracerDashboardMetrics = `{"transactionsProcessed":5,"allowed":2,"fraudsBlocked":2,"manualReviews":1,"approvalRate":0.4,"fraudDetectionRate":0.4,"manualReviewRate":0.2,"amountSavedByAsset":[{"asset":"USD","amount":"7000"},{"asset":"BRL","amount":"5000"}],"avgProcessingTimeMs":0.9721075999999998,"activeRules":0,"activeLimits":0,"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.966080194Z"}`
	// capturedTracerDashboardVolume is the 200 body of the tracer-volume-7d
	// exchange (period=7d) served by a local Tracer on 2026-12-02.
	capturedTracerDashboardVolume = `{"points":[{"date":"2026-12-02","volume":5}],"windowStart":"2026-11-25T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.967832247Z"}`
	// capturedTracerDashboardVolumeNoData is the 200 body of the
	// tracer-volume-janela-sem-dados exchange
	// (start_date=2026-10-01&end_date=2026-10-03) served by a local Tracer on
	// 2026-12-02.
	capturedTracerDashboardVolumeNoData = `{"points":[],"windowStart":"2026-10-01T00:00:00Z","windowEnd":"2026-10-04T00:00:00Z","updatedAt":"2026-12-02T19:53:00.975253799Z"}`
	// capturedTracerDashboardTopRules is the 200 body of the
	// tracer-top-rules-padrao exchange (no window sent) served by a local Tracer
	// on 2026-12-02.
	capturedTracerDashboardTopRules = `{"rules":[{"name":"card11071-deny-high","matches":2,"executions":5,"detectionRate":0.4,"avgProcessingMs":0.38262399999999996},{"name":"card11071-review-mid","matches":1,"executions":5,"detectionRate":0.2,"avgProcessingMs":0.393844}],"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.969941417Z"}`
	// capturedTracerDashboardFraudTypes is the 200 body of the
	// tracer-fraud-types-padrao exchange (no window sent) served by a local
	// Tracer on 2026-12-02.
	capturedTracerDashboardFraudTypes = `{"types":[{"type":"PIX","count":3,"percentage":1,"total":5}],"totalFlagged":3,"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.971838878Z"}`

	// Derived: the local Tracer blocked value in two assets, so it sent neither
	// amountSaved nor asset, and it had no active rule or limit. One asset with
	// blocked value past float64 precision, and non-zero activeRules (2) and
	// activeLimits (1), in the shape of capturedTracerDashboardMetrics.
	derivedTracerDashboardMetricsSingleAsset = `{"transactionsProcessed":5,"allowed":2,"fraudsBlocked":2,"manualReviews":1,"approvalRate":0.4,"fraudDetectionRate":0.4,"manualReviewRate":0.2,"amountSaved":"1234567890123.00000001","asset":"BRL","amountSavedByAsset":[{"asset":"BRL","amount":"1234567890123.00000001"}],"avgProcessingTimeMs":0.9721075999999998,"activeRules":2,"activeLimits":1,"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.966080194Z"}`
	// Derived: the local Tracer has no such values. An amount past float64
	// precision and every count past int32, in the shape of
	// capturedTracerDashboardMetrics.
	derivedTracerDashboardMetricsExactValues = `{"transactionsProcessed":3000000000,"allowed":2147483648,"fraudsBlocked":2147483649,"manualReviews":2147483650,"approvalRate":0.25,"fraudDetectionRate":0.5,"manualReviewRate":0.125,"amountSavedByAsset":[{"asset":"BRL","amount":"1234567890123.00000001"}],"avgProcessingTimeMs":12.4,"activeRules":3000000001,"activeLimits":3000000002,"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.966080194Z"}`
	// Derived: the local Tracer rules carried no product type. A rule with
	// productType and counts past int32, in the shape of
	// capturedTracerDashboardTopRules.
	derivedTracerDashboardTopRulesProductType = `{"rules":[{"name":"high-value-wire","matches":3000000000,"executions":3000000001,"detectionRate":0.063,"avgProcessingMs":41.2,"productType":"WIRE"}],"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.969941417Z"}`
	// Derived: two slices with counts past int32 whose counts add up to
	// totalFlagged and whose percentages are count/totalFlagged (0.75 and
	// 0.25), in the shape of capturedTracerDashboardFraudTypes. The total
	// values are arbitrary: the contract does not describe the field.
	derivedTracerDashboardFraudTypesExactValues = `{"types":[{"type":"CARD","count":3000000000,"percentage":0.75,"total":3000000005},{"type":"OTHER","count":1000000000,"percentage":0.25,"total":1000000005}],"totalFlagged":4000000000,"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.971838878Z"}`
	// Derived: a day count past int32, in the shape of
	// capturedTracerDashboardVolume.
	derivedTracerDashboardVolumeExactValues = `{"points":[{"date":"2026-12-02","volume":3000000000}],"windowStart":"2026-11-25T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.967832247Z"}`

	// Derived: every list sent as null, which the contract allows, with the
	// other fields of the captured bodies.
	derivedTracerDashboardMetricsNullList    = `{"transactionsProcessed":5,"allowed":2,"fraudsBlocked":2,"manualReviews":1,"approvalRate":0.4,"fraudDetectionRate":0.4,"manualReviewRate":0.2,"amountSavedByAsset":null,"avgProcessingTimeMs":0.9721075999999998,"activeRules":0,"activeLimits":0,"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.966080194Z"}`
	derivedTracerDashboardVolumeNullList     = `{"points":null,"windowStart":"2026-11-25T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.967832247Z"}`
	derivedTracerDashboardTopRulesNullList   = `{"rules":null,"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.969941417Z"}`
	derivedTracerDashboardFraudTypesNullList = `{"types":null,"totalFlagged":3,"windowStart":"2026-11-02T19:54:00Z","windowEnd":"2026-12-02T19:54:00Z","updatedAt":"2026-12-02T19:53:00.971838878Z"}`
)

// wantTracerDashboardAssetAmount is the expected content of one
// TracerDashboardAssetAmount, with the amount as its decimal text.
type wantTracerDashboardAssetAmount struct {
	asset  string
	amount string
}

func TestTracerDashboardMetricsDecodes(t *testing.T) {
	tests := []struct {
		name                  string
		body                  string
		wantProcessed         int64
		wantAllowed           int64
		wantBlocked           int64
		wantReviews           int64
		wantApprovalRate      float64
		wantDetectionRate     float64
		wantReviewRate        float64
		wantAmountSaved       string // empty: AmountSaved must be nil
		wantAsset             string // empty: Asset must be nil
		wantByAsset           []wantTracerDashboardAssetAmount
		wantAvgProcessingTime float64
		wantActiveRules       int64
		wantActiveLimits      int64
	}{
		{
			name:          "tracer-metrics-padrao",
			body:          capturedTracerDashboardMetrics,
			wantProcessed: 5, wantAllowed: 2, wantBlocked: 2, wantReviews: 1,
			wantApprovalRate: 0.4, wantDetectionRate: 0.4, wantReviewRate: 0.2,
			wantByAsset:           []wantTracerDashboardAssetAmount{{"USD", "7000"}, {"BRL", "5000"}},
			wantAvgProcessingTime: 0.9721075999999998,
		},
		{
			name:          "tracer-metrics-ativo-unico",
			body:          derivedTracerDashboardMetricsSingleAsset,
			wantProcessed: 5, wantAllowed: 2, wantBlocked: 2, wantReviews: 1,
			wantApprovalRate: 0.4, wantDetectionRate: 0.4, wantReviewRate: 0.2,
			wantAmountSaved:       "1234567890123.00000001",
			wantAsset:             "BRL",
			wantByAsset:           []wantTracerDashboardAssetAmount{{"BRL", "1234567890123.00000001"}},
			wantAvgProcessingTime: 0.9721075999999998,
			wantActiveRules:       2,
			wantActiveLimits:      1,
		},
		{
			name:          "tracer-dashboard-valores-exatos",
			body:          derivedTracerDashboardMetricsExactValues,
			wantProcessed: 3000000000, wantAllowed: 2147483648, wantBlocked: 2147483649, wantReviews: 2147483650,
			wantApprovalRate: 0.25, wantDetectionRate: 0.5, wantReviewRate: 0.125,
			wantByAsset:           []wantTracerDashboardAssetAmount{{"BRL", "1234567890123.00000001"}},
			wantAvgProcessingTime: 12.4,
			wantActiveRules:       3000000001,
			wantActiveLimits:      3000000002,
		},
		{
			name:          "tracer-dashboard-lista-nula-aceita",
			body:          derivedTracerDashboardMetricsNullList,
			wantProcessed: 5, wantAllowed: 2, wantBlocked: 2, wantReviews: 1,
			wantApprovalRate: 0.4, wantDetectionRate: 0.4, wantReviewRate: 0.2,
			wantByAsset:           nil,
			wantAvgProcessingTime: 0.9721075999999998,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got TracerDashboardMetrics
			require.NoError(t, json.Unmarshal([]byte(tt.body), &got))

			assert.Equal(t, tt.wantProcessed, got.TransactionsProcessed)
			assert.Equal(t, tt.wantAllowed, got.Allowed)
			assert.Equal(t, tt.wantBlocked, got.FraudsBlocked)
			assert.Equal(t, tt.wantReviews, got.ManualReviews)
			// Rates are proportions delivered as served: 0.4 stays 0.4.
			assert.InDelta(t, tt.wantApprovalRate, got.ApprovalRate, 0)
			assert.InDelta(t, tt.wantDetectionRate, got.FraudDetectionRate, 0)
			assert.InDelta(t, tt.wantReviewRate, got.ManualReviewRate, 0)
			assert.InDelta(t, tt.wantAvgProcessingTime, got.AvgProcessingTimeMs, 0)
			assert.Equal(t, tt.wantActiveRules, got.ActiveRules)
			assert.Equal(t, tt.wantActiveLimits, got.ActiveLimits)

			if tt.wantAmountSaved == "" {
				assert.Nil(t, got.AmountSaved)
			} else {
				require.NotNil(t, got.AmountSaved)
				assert.True(t, decimal.RequireFromString(tt.wantAmountSaved).Equal(*got.AmountSaved),
					"amountSaved = %s, want %s", got.AmountSaved, tt.wantAmountSaved)
			}

			if tt.wantAsset == "" {
				assert.Nil(t, got.Asset)
			} else {
				require.NotNil(t, got.Asset)
				assert.Equal(t, tt.wantAsset, *got.Asset)
			}

			if tt.wantByAsset == nil {
				assert.Nil(t, got.AmountSavedByAsset)
			} else {
				require.Len(t, got.AmountSavedByAsset, len(tt.wantByAsset))

				for i, w := range tt.wantByAsset {
					assert.Equal(t, w.asset, got.AmountSavedByAsset[i].Asset)
					assert.True(t, decimal.RequireFromString(w.amount).Equal(got.AmountSavedByAsset[i].Amount),
						"amount = %s, want %s", got.AmountSavedByAsset[i].Amount, w.amount)
				}
			}

			assertDashboardInstant(t, "2026-11-02T19:54:00Z", got.WindowStart, "windowStart")
			assertDashboardInstant(t, "2026-12-02T19:54:00Z", got.WindowEnd, "windowEnd")
			assertDashboardInstant(t, "2026-12-02T19:53:00.966080194Z", got.UpdatedAt, "updatedAt")
		})
	}
}

func TestTracerDashboardVolumeDecodes(t *testing.T) {
	const (
		start7d   = "2026-11-25T19:54:00Z"
		end7d     = "2026-12-02T19:54:00Z"
		updated7d = "2026-12-02T19:53:00.967832247Z"
	)

	tests := []struct {
		name            string
		body            string
		wantPoints      []TracerDashboardVolumePoint // nil: Points must be nil
		wantWindowStart string
		wantWindowEnd   string
		wantUpdatedAt   string
	}{
		{
			name:            "tracer-volume-7d",
			body:            capturedTracerDashboardVolume,
			wantPoints:      []TracerDashboardVolumePoint{{Date: "2026-12-02", Volume: 5}},
			wantWindowStart: start7d, wantWindowEnd: end7d, wantUpdatedAt: updated7d,
		},
		{
			name:            "tracer-volume-janela-sem-dados",
			body:            capturedTracerDashboardVolumeNoData,
			wantPoints:      []TracerDashboardVolumePoint{},
			wantWindowStart: "2026-10-01T00:00:00Z", wantWindowEnd: "2026-10-04T00:00:00Z", wantUpdatedAt: "2026-12-02T19:53:00.975253799Z",
		},
		{
			name:            "tracer-dashboard-valores-exatos",
			body:            derivedTracerDashboardVolumeExactValues,
			wantPoints:      []TracerDashboardVolumePoint{{Date: "2026-12-02", Volume: 3000000000}},
			wantWindowStart: start7d, wantWindowEnd: end7d, wantUpdatedAt: updated7d,
		},
		{
			name:            "tracer-dashboard-lista-nula-aceita",
			body:            derivedTracerDashboardVolumeNullList,
			wantWindowStart: start7d, wantWindowEnd: end7d, wantUpdatedAt: updated7d,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got TracerDashboardVolume
			require.NoError(t, json.Unmarshal([]byte(tt.body), &got))

			if tt.wantPoints == nil {
				assert.Nil(t, got.Points)
			} else {
				// A served [] stays a non-nil empty slice.
				require.NotNil(t, got.Points)
				assert.Equal(t, tt.wantPoints, got.Points)
			}

			assertDashboardInstant(t, tt.wantWindowStart, got.WindowStart, "windowStart")
			assertDashboardInstant(t, tt.wantWindowEnd, got.WindowEnd, "windowEnd")
			assertDashboardInstant(t, tt.wantUpdatedAt, got.UpdatedAt, "updatedAt")
		})
	}
}

func TestTracerDashboardTopRulesDecodes(t *testing.T) {
	type wantRule struct {
		name          string
		matches       int64
		executions    int64
		detectionRate float64
		avgMs         float64
		productType   string // empty: ProductType must be nil
	}

	tests := []struct {
		name      string
		body      string
		wantRules []wantRule // nil: Rules must be nil
	}{
		{
			name: "tracer-top-rules-padrao",
			body: capturedTracerDashboardTopRules,
			wantRules: []wantRule{
				{name: "card11071-deny-high", matches: 2, executions: 5, detectionRate: 0.4, avgMs: 0.38262399999999996},
				{name: "card11071-review-mid", matches: 1, executions: 5, detectionRate: 0.2, avgMs: 0.393844},
			},
		},
		{
			name: "tracer-top-rules-com-tipo-de-produto",
			body: derivedTracerDashboardTopRulesProductType,
			wantRules: []wantRule{
				{name: "high-value-wire", matches: 3000000000, executions: 3000000001, detectionRate: 0.063, avgMs: 41.2, productType: "WIRE"},
			},
		},
		{
			name: "tracer-dashboard-lista-nula-aceita",
			body: derivedTracerDashboardTopRulesNullList,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got TracerDashboardTopRules
			require.NoError(t, json.Unmarshal([]byte(tt.body), &got))

			if tt.wantRules == nil {
				assert.Nil(t, got.Rules)
			} else {
				require.Len(t, got.Rules, len(tt.wantRules))

				for i, w := range tt.wantRules {
					r := got.Rules[i]
					assert.Equal(t, w.name, r.Name)
					assert.Equal(t, w.matches, r.Matches)
					assert.Equal(t, w.executions, r.Executions)
					assert.InDelta(t, w.detectionRate, r.DetectionRate, 0)
					assert.InDelta(t, w.avgMs, r.AvgProcessingMs, 0)

					if w.productType == "" {
						assert.Nil(t, r.ProductType)
					} else {
						require.NotNil(t, r.ProductType)
						assert.Equal(t, w.productType, *r.ProductType)
					}
				}
			}

			assertDashboardInstant(t, "2026-11-02T19:54:00Z", got.WindowStart, "windowStart")
			assertDashboardInstant(t, "2026-12-02T19:54:00Z", got.WindowEnd, "windowEnd")
			assertDashboardInstant(t, "2026-12-02T19:53:00.969941417Z", got.UpdatedAt, "updatedAt")
		})
	}
}

func TestTracerDashboardFraudTypesDecodes(t *testing.T) {
	tests := []struct {
		name             string
		body             string
		wantTypes        []TracerDashboardFraudType // nil: Types must be nil
		wantTotalFlagged int64
	}{
		{
			name: "tracer-fraud-types-padrao",
			body: capturedTracerDashboardFraudTypes,
			// percentage 1 is the whole of the flagged traffic, delivered as 1,
			// not 100 and not 0.01.
			wantTypes:        []TracerDashboardFraudType{{Type: "PIX", Count: 3, Percentage: 1, Total: 5}},
			wantTotalFlagged: 3,
		},
		{
			name: "tracer-dashboard-valores-exatos",
			body: derivedTracerDashboardFraudTypesExactValues,
			wantTypes: []TracerDashboardFraudType{
				{Type: "CARD", Count: 3000000000, Percentage: 0.75, Total: 3000000005},
				{Type: "OTHER", Count: 1000000000, Percentage: 0.25, Total: 1000000005},
			},
			wantTotalFlagged: 4000000000,
		},
		{
			name:             "tracer-dashboard-lista-nula-aceita",
			body:             derivedTracerDashboardFraudTypesNullList,
			wantTotalFlagged: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got TracerDashboardFraudTypes
			require.NoError(t, json.Unmarshal([]byte(tt.body), &got))

			if tt.wantTypes == nil {
				assert.Nil(t, got.Types)
			} else {
				assert.Equal(t, tt.wantTypes, got.Types)
			}

			assert.Equal(t, tt.wantTotalFlagged, got.TotalFlagged)
			assertDashboardInstant(t, "2026-11-02T19:54:00Z", got.WindowStart, "windowStart")
			assertDashboardInstant(t, "2026-12-02T19:54:00Z", got.WindowEnd, "windowEnd")
			assertDashboardInstant(t, "2026-12-02T19:53:00.971838878Z", got.UpdatedAt, "updatedAt")
		})
	}
}
