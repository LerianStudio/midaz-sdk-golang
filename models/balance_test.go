package models

import (
	"encoding/json"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Response bodies of GET .../balances/metrics/totals.
const (
	// capturedBalanceTotalsV2 is the 200 body of the totais-v2 exchange served by
	// a local Midaz ledger on 2026-12-02 (two non-external balances with 100.25
	// and 50.25 on the default key).
	capturedBalanceTotalsV2 = `{"balanceKey":"default","assetCode":"BRL","available":"150.5","onHold":"0","count":2}`
	// Derived: the local ledger has no such values. Amounts past float64
	// precision and a count past int32, in the shape of capturedBalanceTotalsV2.
	derivedBalanceTotalsExactValues = `{"balanceKey":"default","assetCode":"BRL","available":"1234567890123.00000001","onHold":"0.00000002","count":3000000000}`
)

func TestBalanceTotalsDecodes(t *testing.T) {
	tests := []struct {
		name          string
		body          string
		wantAvailable string
		wantOnHold    string
		wantCount     int64
	}{
		{
			name:          "totais-v2",
			body:          capturedBalanceTotalsV2,
			wantAvailable: "150.5",
			wantOnHold:    "0",
			wantCount:     2,
		},
		{
			name:          "valores-exatos",
			body:          derivedBalanceTotalsExactValues,
			wantAvailable: "1234567890123.00000001",
			wantOnHold:    "0.00000002",
			wantCount:     3000000000,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var totals BalanceTotals
			require.NoError(t, json.Unmarshal([]byte(tt.body), &totals))

			assert.Equal(t, "default", totals.BalanceKey)
			assert.Equal(t, "BRL", totals.AssetCode)
			assert.True(t, decimal.RequireFromString(tt.wantAvailable).Equal(totals.Available),
				"available = %s, want %s", totals.Available, tt.wantAvailable)
			assert.True(t, decimal.RequireFromString(tt.wantOnHold).Equal(totals.OnHold),
				"onHold = %s, want %s", totals.OnHold, tt.wantOnHold)
			assert.Equal(t, tt.wantCount, totals.Count)
		})
	}
}

func TestBalanceDecodesMidazSettings(t *testing.T) {
	tests := []struct {
		name string
		body string
		want *BalanceSettings
	}{
		{
			name: "overdraft with limit",
			body: `{"id":"b1","available":"0","settings":{"balanceScope":"transactional","allowOverdraft":true,"overdraftLimitEnabled":true,"overdraftLimit":"1000.00"}}`,
			want: &BalanceSettings{BalanceScope: BalanceScopeTransactional, AllowOverdraft: true, OverdraftLimitEnabled: true, OverdraftLimit: ptrString("1000.00")},
		},
		{
			name: "overdraft off",
			body: `{"id":"b1","available":"0","settings":{"balanceScope":"internal","allowOverdraft":false,"overdraftLimitEnabled":false}}`,
			want: &BalanceSettings{BalanceScope: BalanceScopeInternal},
		},
		{
			name: "no settings",
			body: `{"id":"b1","available":"0"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var balance Balance
			require.NoError(t, json.Unmarshal([]byte(tt.body), &balance))
			assert.Equal(t, tt.want, balance.Settings)

			var history BalanceHistory
			require.NoError(t, json.Unmarshal([]byte(tt.body), &history))
			assert.Equal(t, tt.want, history.Settings)
		})
	}
}
