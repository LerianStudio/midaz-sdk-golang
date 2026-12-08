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

// balanceExistingFields is a balance response carrying every field the SDK
// read before overdraftUsed and position, with the closing brace left out so
// the read fields can be appended.
const balanceExistingFields = `{"id":"b1","organizationId":"o1","ledgerId":"l1","accountId":"a1","alias":"@person1","key":"default","assetCode":"BRL","available":"950","onHold":"100","version":3,"accountType":"deposit","direction":"credit","allowSending":true,"allowReceiving":true,"settings":{"balanceScope":"transactional","allowOverdraft":true,"overdraftLimitEnabled":true,"overdraftLimit":"500"},"createdAt":"2026-12-01T10:00:00Z","updatedAt":"2026-12-02T10:00:00Z","deletedAt":null,"metadata":{"k":"v"}`

// wantBalancePosition is the expected position block of a decoded balance;
// a nil overdraftLimitAvailable expects the field to stay nil.
type wantBalancePosition struct {
	available               string
	onHold                  string
	overdraftLimitAvailable *string
}

func TestBalanceDecodesOverdraftAndPosition(t *testing.T) {
	tests := []struct {
		name              string
		body              string
		wantAvailable     string
		wantOnHold        string
		wantOverdraftUsed string
		wantPosition      *wantBalancePosition
	}{
		{
			name:              "saldo-overdraft-usado-lido",
			body:              `{"id":"b1","available":"950","onHold":"100","overdraftUsed":"37.50"}`,
			wantAvailable:     "950",
			wantOnHold:        "100",
			wantOverdraftUsed: "37.50",
		},
		// The non-zero history values below pin the decode, as the spec
		// states them; today's Midaz point-in-time reads serve overdraftUsed
		// "0" and a zero limit (see historico-no-formato-do-ponto-no-tempo).
		{
			name:              "historico-overdraft-usado-lido",
			body:              `{"id":"bh1","available":"40","onHold":"5","version":7,"overdraftUsed":"12"}`,
			wantAvailable:     "40",
			wantOnHold:        "5",
			wantOverdraftUsed: "12",
		},
		{
			name:              "saldo-sem-overdraft-usado-na-resposta",
			body:              `{"id":"b1","available":"950","onHold":"100"}`,
			wantAvailable:     "950",
			wantOnHold:        "100",
			wantOverdraftUsed: "0",
		},
		{
			name:              "posicao-com-limite-lida",
			body:              `{"id":"b1","available":"1050","onHold":"100","overdraftUsed":"0","position":{"available":"950","onHold":"100","overdraftLimitAvailable":"500"}}`,
			wantAvailable:     "1050",
			wantOnHold:        "100",
			wantOverdraftUsed: "0",
			wantPosition:      &wantBalancePosition{available: "950", onHold: "100", overdraftLimitAvailable: ptrString("500")},
		},
		{
			name:              "posicao-disponivel-negativo",
			body:              `{"id":"b1","available":"0","onHold":"0","overdraftUsed":"37.50","position":{"available":"-37.50","onHold":"0","overdraftLimitAvailable":"62.50"}}`,
			wantAvailable:     "0",
			wantOnHold:        "0",
			wantOverdraftUsed: "37.50",
			wantPosition:      &wantBalancePosition{available: "-37.50", onHold: "0", overdraftLimitAvailable: ptrString("62.50")},
		},
		{
			name:              "posicao-sem-limite-restante",
			body:              `{"id":"b1","available":"0","onHold":"20","overdraftUsed":"250","position":{"available":"-250","onHold":"20"}}`,
			wantAvailable:     "0",
			wantOnHold:        "20",
			wantOverdraftUsed: "250",
			wantPosition:      &wantBalancePosition{available: "-250", onHold: "20"},
		},
		{
			name:              "posicao-limite-restante-zero",
			body:              `{"id":"b1","available":"0","onHold":"0","overdraftUsed":"100","position":{"available":"-100","onHold":"0","overdraftLimitAvailable":"0"}}`,
			wantAvailable:     "0",
			wantOnHold:        "0",
			wantOverdraftUsed: "100",
			wantPosition:      &wantBalancePosition{available: "-100", onHold: "0", overdraftLimitAvailable: ptrString("0")},
		},
		{
			name:              "saldo-sem-posicao-na-resposta",
			body:              `{"id":"b1","available":"950","onHold":"100","overdraftUsed":"0"}`,
			wantAvailable:     "950",
			wantOnHold:        "100",
			wantOverdraftUsed: "0",
		},
		{
			name:              "historico-posicao-lida",
			body:              `{"id":"bh1","available":"40","onHold":"5","version":7,"overdraftUsed":"12","position":{"available":"28","onHold":"5","overdraftLimitAvailable":"88"}}`,
			wantAvailable:     "40",
			wantOnHold:        "5",
			wantOverdraftUsed: "12",
			wantPosition:      &wantBalancePosition{available: "28", onHold: "5", overdraftLimitAvailable: ptrString("88")},
		},
		{
			// The shape the Midaz point-in-time reads produce: the overdraft
			// in use is not reconstructed and no settings are restored, so
			// the limit is a non-nil zero.
			name:              "historico-no-formato-do-ponto-no-tempo",
			body:              `{"id":"bh1","available":"40","onHold":"5","version":7,"overdraftUsed":"0","position":{"available":"40","onHold":"5","overdraftLimitAvailable":"0"}}`,
			wantAvailable:     "40",
			wantOnHold:        "5",
			wantOverdraftUsed: "0",
			wantPosition:      &wantBalancePosition{available: "40", onHold: "5", overdraftLimitAvailable: ptrString("0")},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var balance Balance
			require.NoError(t, json.Unmarshal([]byte(tt.body), &balance))
			assertBalanceReadFields(t, tt.wantAvailable, tt.wantOnHold, tt.wantOverdraftUsed, tt.wantPosition,
				balance.Available, balance.OnHold, balance.OverdraftUsed, balance.Position)

			var history BalanceHistory
			require.NoError(t, json.Unmarshal([]byte(tt.body), &history))
			assertBalanceReadFields(t, tt.wantAvailable, tt.wantOnHold, tt.wantOverdraftUsed, tt.wantPosition,
				history.Available, history.OnHold, history.OverdraftUsed, history.Position)
		})
	}
}

// assertBalanceReadFields checks the amounts, the overdraft in use and the
// position block shared by Balance and BalanceHistory, comparing decimals by
// value.
func assertBalanceReadFields(t *testing.T, wantAvailable, wantOnHold, wantOverdraftUsed string, wantPosition *wantBalancePosition,
	available, onHold, overdraftUsed decimal.Decimal, position *BalancePosition,
) {
	t.Helper()

	assert.True(t, decimal.RequireFromString(wantAvailable).Equal(available),
		"available = %s, want %s", available, wantAvailable)
	assert.True(t, decimal.RequireFromString(wantOnHold).Equal(onHold),
		"onHold = %s, want %s", onHold, wantOnHold)
	assert.True(t, decimal.RequireFromString(wantOverdraftUsed).Equal(overdraftUsed),
		"overdraftUsed = %s, want %s", overdraftUsed, wantOverdraftUsed)

	if wantPosition == nil {
		assert.Nil(t, position)

		return
	}

	require.NotNil(t, position)
	assert.True(t, decimal.RequireFromString(wantPosition.available).Equal(position.Available),
		"position.available = %s, want %s", position.Available, wantPosition.available)
	assert.True(t, decimal.RequireFromString(wantPosition.onHold).Equal(position.OnHold),
		"position.onHold = %s, want %s", position.OnHold, wantPosition.onHold)

	if wantPosition.overdraftLimitAvailable == nil {
		assert.Nil(t, position.OverdraftLimitAvailable)

		return
	}

	require.NotNil(t, position.OverdraftLimitAvailable)
	assert.True(t, decimal.RequireFromString(*wantPosition.overdraftLimitAvailable).Equal(*position.OverdraftLimitAvailable),
		"position.overdraftLimitAvailable = %s, want %s", position.OverdraftLimitAvailable, *wantPosition.overdraftLimitAvailable)
}

func TestBalanceReencodesReadFields(t *testing.T) {
	tests := []struct {
		name              string
		readFields        string
		wantOverdraftUsed string
		wantPosition      string
	}{
		{
			name:              "posicao-com-limite",
			readFields:        `,"overdraftUsed":"37.50","position":{"available":"-37.50","onHold":"10","overdraftLimitAvailable":"62.50"}`,
			wantOverdraftUsed: `"37.5"`,
			wantPosition:      `{"available":"-37.5","onHold":"10","overdraftLimitAvailable":"62.5"}`,
		},
		{
			name:              "posicao-sem-limite-restante",
			readFields:        `,"overdraftUsed":"250","position":{"available":"-250","onHold":"20"}`,
			wantOverdraftUsed: `"250"`,
			wantPosition:      `{"available":"-250","onHold":"20"}`,
		},
		{
			name:              "saldo-sem-posicao-na-resposta",
			readFields:        ``,
			wantOverdraftUsed: `"0"`,
		},
	}

	reencoders := []struct {
		name   string
		encode func(body []byte) ([]byte, error)
	}{
		{
			name: "Balance",
			encode: func(body []byte) ([]byte, error) {
				var balance Balance
				if err := json.Unmarshal(body, &balance); err != nil {
					return nil, err
				}

				return json.Marshal(balance)
			},
		},
		{
			name: "BalanceHistory",
			encode: func(body []byte) ([]byte, error) {
				var history BalanceHistory
				if err := json.Unmarshal(body, &history); err != nil {
					return nil, err
				}

				return json.Marshal(history)
			},
		},
	}

	for _, tt := range tests {
		for _, re := range reencoders {
			t.Run(tt.name+"/"+re.name, func(t *testing.T) {
				out, err := re.encode([]byte(balanceExistingFields + tt.readFields + "}"))
				require.NoError(t, err)

				var keys map[string]json.RawMessage
				require.NoError(t, json.Unmarshal(out, &keys))

				assert.JSONEq(t, tt.wantOverdraftUsed, string(keys["overdraftUsed"]))

				position, hasPosition := keys["position"]
				if tt.wantPosition == "" {
					assert.False(t, hasPosition, "position emitted for a response without it: %s", position)
				} else {
					require.True(t, hasPosition, "position not emitted: %s", out)
					assert.JSONEq(t, tt.wantPosition, string(position))
				}

				// preservacao-campos-existentes: with the read fields set
				// aside, every other field comes out as the response sent it.
				delete(keys, "overdraftUsed")
				delete(keys, "position")

				existing, err := json.Marshal(keys)
				require.NoError(t, err)
				assert.JSONEq(t, balanceExistingFields+"}", string(existing))
			})
		}
	}
}
