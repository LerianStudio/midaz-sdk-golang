// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validEstimateSend() *SendInput {
	return &SendInput{
		Asset: "BRL",
		Value: "100.00",
		Source: &SourceInput{
			From: []FromToInput{{AccountAlias: "@source", Amount: AmountInput{Asset: "BRL", Value: "100.00"}}},
		},
		Distribute: &DistributeInput{
			To: []FromToInput{{AccountAlias: "@dest", Amount: AmountInput{Asset: "BRL", Value: "100.00"}}},
		},
	}
}

// TestFeeEstimateInput_Validate enforces the SDK trust-boundary gate: the required
// package ID and a valid send leg (the server rejects the same). The ledger is a
// path segment and is deliberately NOT validated here.
func TestFeeEstimateInput_Validate(t *testing.T) {
	tests := []struct {
		name    string
		input   *FeeEstimateInput
		wantErr bool
		wantKey string
	}{
		{"nil", nil, true, ""},
		{
			"ok",
			&FeeEstimateInput{PackageID: "pkg-1", Transaction: FeeEstimateTransactionInput{Send: validEstimateSend()}},
			false, "",
		},
		{
			"missing-packageId",
			&FeeEstimateInput{Transaction: FeeEstimateTransactionInput{Send: validEstimateSend()}},
			true, "packageId",
		},
		{
			"nil-send",
			&FeeEstimateInput{PackageID: "pkg-1"},
			true, "transaction.send",
		},
		{
			"invalid-send",
			&FeeEstimateInput{PackageID: "pkg-1", Transaction: FeeEstimateTransactionInput{Send: &SendInput{}}},
			true, "transaction.send",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.input.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantKey != "" && !strings.Contains(err.Error(), tt.wantKey) {
				t.Fatalf("Validate() err = %v, want key %q", err, tt.wantKey)
			}
		})
	}
}

// TestFeeEstimateInput_Wire carries two rails on the estimate write path:
//
//   - the midaz v4 contract rail: the body must carry NO ledgerId (the server
//     removed the field and rejects it on a closed schema);
//   - the money-string rail: a string send value must marshal as a JSON string,
//     never a bare number. A number on the wire would be a float hop that drifts on
//     values like 0.333333333333333333.
func TestFeeEstimateInput_Wire(t *testing.T) {
	const precise = "0.333333333333333333"
	send := validEstimateSend()
	send.Value = precise
	send.Source.From[0].Amount.Value = precise

	input := NewFeeEstimateInput("pkg-1", send)

	got := requireNoLedgerIDOnWire(t, input)

	if !strings.Contains(got, `"packageId":"pkg-1"`) {
		t.Fatalf("wire = %s, want packageId", got)
	}
	// Quoted string, not a bare number. `"value":0.333…` (no quote) would be the
	// float-hop bug this rail guards against.
	if !strings.Contains(got, `"value":"`+precise+`"`) {
		t.Fatalf("wire = %s, want send value as JSON string %q (no bare number)", got, precise)
	}
	if strings.Contains(got, `"value":`+precise) {
		t.Fatalf("wire = %s, send value must not be a bare number", got)
	}
}

// Estimate response bodies a local Midaz ledger (develop, contract of 4.6.0,
// auth off) served on 2026-12-01, compacted to one line with the server's key
// order, except the one marked as derived.
const (
	// capturedFeeEstimateWithFee is the 200 body of an estimate of 100 against
	// a package with a flat fee of 2.
	capturedFeeEstimateWithFee = `{"message":"Successfully estimated fee.","feesApplied":{"ledgerId":"01a232d4-9d4e-7285-bffa-c97c4a8b9d58","transaction":{"description":"captura 11066: estimate","metadata":{"packageAppliedID":"01a232d4-9e3c-717a-a36e-2bfcef9a3174","tarifa":"pacote"},"send":{"asset":"BRL","value":"102","source":{"from":[{"accountAlias":"@alice-1796149124","amount":{"asset":"BRL","value":"100","overdraftAmount":"0"},"chartOfAccounts":"","metadata":null},{"accountAlias":"@alice-1796149124","amount":{"asset":"BRL","value":"2","overdraftAmount":"0"},"chartOfAccounts":"","metadata":{"feeLeg":"true"}}]},"distribute":{"to":[{"accountAlias":"@bob-1796149124","amount":{"asset":"BRL","value":"100","overdraftAmount":"0"},"chartOfAccounts":"","metadata":null},{"accountAlias":"@fees-1796149124","amount":{"asset":"BRL","value":"2","overdraftAmount":"0"},"chartOfAccounts":"","metadata":{"feeLeg":"true","source":"@alice-1796149124"}}]}}}},"fees":{"items":[{"feeKey":"tarifaFixa","label":"Tarifa fixa","source":"package","assetCode":"BRL","amount":"2","deductible":false,"outcome":"charged","packageId":"01a232d4-9e3c-717a-a36e-2bfcef9a3174"}]}}`

	// capturedFeeEstimateOutOfBand is the 200 body of an estimate of 0.5
	// against a package whose minimumAmount is 1: no fee evaluated.
	capturedFeeEstimateOutOfBand = `{"message":"No fee or gratuity rules were found for the given parameters.","feesApplied":null,"fees":{"items":[]}}`

	// derivedFeeEstimateWithoutFeesKey is DERIVED from
	// capturedFeeEstimateWithFee: the fees key was removed, as a server that
	// predates the list would answer. Not captured.
	derivedFeeEstimateWithoutFeesKey = `{"message":"Successfully estimated fee.","feesApplied":{"ledgerId":"01a232d4-9d4e-7285-bffa-c97c4a8b9d58","transaction":{"description":"captura 11066: estimate","metadata":{"packageAppliedID":"01a232d4-9e3c-717a-a36e-2bfcef9a3174","tarifa":"pacote"},"send":{"asset":"BRL","value":"102","source":{"from":[{"accountAlias":"@alice-1796149124","amount":{"asset":"BRL","value":"100","overdraftAmount":"0"},"chartOfAccounts":"","metadata":null},{"accountAlias":"@alice-1796149124","amount":{"asset":"BRL","value":"2","overdraftAmount":"0"},"chartOfAccounts":"","metadata":{"feeLeg":"true"}}]},"distribute":{"to":[{"accountAlias":"@bob-1796149124","amount":{"asset":"BRL","value":"100","overdraftAmount":"0"},"chartOfAccounts":"","metadata":null},{"accountAlias":"@fees-1796149124","amount":{"asset":"BRL","value":"2","overdraftAmount":"0"},"chartOfAccounts":"","metadata":{"feeLeg":"true","source":"@alice-1796149124"}}]}}}}}`
)

// TestFeeEstimateResponse pins the decode of the estimate fee list: present
// with items, present and empty, and absent, with Message and FeesApplied
// decoding as before in each case. Expectations are written by hand.
func TestFeeEstimateResponse(t *testing.T) {
	decode := func(t *testing.T, body string) FeeEstimateResponse {
		t.Helper()

		var out FeeEstimateResponse
		require.NoError(t, json.Unmarshal([]byte(body), &out))

		return out
	}

	requireAppliedProjection := func(t *testing.T, out FeeEstimateResponse) {
		t.Helper()

		assert.Equal(t, "Successfully estimated fee.", out.Message)
		require.NotNil(t, out.FeesApplied)
		assert.Equal(t, "01a232d4-9d4e-7285-bffa-c97c4a8b9d58", out.FeesApplied.LedgerID)
		assert.Equal(t, "captura 11066: estimate", out.FeesApplied.Transaction.Description)
		require.NotNil(t, out.FeesApplied.Transaction.Send)
		assert.Equal(t, "102", out.FeesApplied.Transaction.Send.Value)
		require.Len(t, out.FeesApplied.Transaction.Send.Source.From, 2)
		assert.Equal(t, "2", out.FeesApplied.Transaction.Send.Source.From[1].Amount.Value)
		require.Len(t, out.FeesApplied.Transaction.Send.Distribute.To, 2)
		assert.Equal(t, "@fees-1796149124", out.FeesApplied.Transaction.Send.Distribute.To[1].AccountAlias)
	}

	t.Run("estimate-com-tarifa", func(t *testing.T) {
		out := decode(t, capturedFeeEstimateWithFee)

		requireAppliedProjection(t, out)
		require.Equal(t, &FeeEstimateFees{Items: []TransactionFeeItem{{
			FeeKey: "tarifaFixa", Label: "Tarifa fixa", Source: TransactionFeeSourcePackage,
			AssetCode: "BRL", Amount: "2", Outcome: TransactionFeeOutcomeCharged,
			PackageID: "01a232d4-9e3c-717a-a36e-2bfcef9a3174",
		}}}, out.Fees)
	})

	t.Run("estimate-sem-a-chave (derived fixture)", func(t *testing.T) {
		out := decode(t, derivedFeeEstimateWithoutFeesKey)

		requireAppliedProjection(t, out)
		assert.Nil(t, out.Fees)
	})

	// The captured legs carry "chartOfAccounts":"". The lido body is DERIVED
	// from it in the shape the server produces: the fee engine copies the
	// caller's legs and builds the fee legs without a chart of accounts, so
	// only the two caller legs (no metadata) get a value, "1000" on the source
	// and "2000" on the destination, in that order in the body.
	const callerLeg = `"chartOfAccounts":"","metadata":null`

	require.Equal(t, 4, strings.Count(capturedFeeEstimateWithFee, `"chartOfAccounts":""`))
	require.Equal(t, 2, strings.Count(capturedFeeEstimateWithFee, callerLeg))

	derivedChartOfAccounts := strings.Replace(capturedFeeEstimateWithFee, callerLeg, `"chartOfAccounts":"1000","metadata":null`, 1)
	derivedChartOfAccounts = strings.Replace(derivedChartOfAccounts, callerLeg, `"chartOfAccounts":"2000","metadata":null`, 1)

	chartOfAccounts := []struct {
		name string
		body string
		want []string // source[0], source[1] (fee), destination[0], destination[1] (fee)
	}{
		{
			name: "estimativa-plano-de-contas-lido (derived fixture)",
			body: derivedChartOfAccounts,
			want: []string{"1000", "", "2000", ""},
		},
		{
			name: "estimativa-plano-de-contas-vazio",
			body: capturedFeeEstimateWithFee,
			want: []string{"", "", "", ""},
		},
	}

	for _, tt := range chartOfAccounts {
		t.Run(tt.name, func(t *testing.T) {
			out := decode(t, tt.body)

			requireAppliedProjection(t, out)

			send := out.FeesApplied.Transaction.Send
			wantLegs := []struct {
				leg            FeeAdjustedFromTo
				alias, value   string
				feeLegMetadata bool
			}{
				{send.Source.From[0], "@alice-1796149124", "100", false},
				{send.Source.From[1], "@alice-1796149124", "2", true},
				{send.Distribute.To[0], "@bob-1796149124", "100", false},
				{send.Distribute.To[1], "@fees-1796149124", "2", true},
			}

			for i, w := range wantLegs {
				assert.Equal(t, tt.want[i], w.leg.ChartOfAccounts, "leg %d chartOfAccounts", i)
				assert.Equal(t, w.alias, w.leg.AccountAlias, "leg %d accountAlias", i)
				assert.Equal(t, w.value, w.leg.Amount.Value, "leg %d amount", i)

				if w.feeLegMetadata {
					assert.Equal(t, "true", w.leg.Metadata["feeLeg"], "leg %d metadata", i)
				} else {
					assert.Nil(t, w.leg.Metadata, "leg %d metadata", i)
				}
			}
		})
	}

	t.Run("estimate with no fee evaluated: list present and empty", func(t *testing.T) {
		out := decode(t, capturedFeeEstimateOutOfBand)

		assert.Equal(t, "No fee or gratuity rules were found for the given parameters.", out.Message)
		assert.Nil(t, out.FeesApplied)
		require.NotNil(t, out.Fees)
		require.NotNil(t, out.Fees.Items)
		assert.Empty(t, out.Fees.Items)
	})

	t.Run("serialization: nil Fees omits the key, an empty list is emitted", func(t *testing.T) {
		without, err := json.Marshal(FeeEstimateResponse{Message: "No fee or gratuity rules were found."})
		require.NoError(t, err)
		require.JSONEq(t, `{"message":"No fee or gratuity rules were found.","feesApplied":null}`, string(without))

		empty, err := json.Marshal(FeeEstimateResponse{
			Message: "No fee or gratuity rules were found.",
			Fees:    &FeeEstimateFees{Items: []TransactionFeeItem{}},
		})
		require.NoError(t, err)
		require.JSONEq(t,
			`{"message":"No fee or gratuity rules were found.","feesApplied":null,"fees":{"items":[]}}`, string(empty))
	})
}
