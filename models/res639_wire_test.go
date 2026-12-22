// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCounterpartyWire pins the counterparty block on the /v2 create body and on
// a batch item: absent when nil, and each field only when set.
func TestCounterpartyWire(t *testing.T) {
	t.Run("nil is absent on create and batch item", func(t *testing.T) {
		in := validV2Input()

		for name, v := range map[string]any{
			"create": in,
			"batch":  TransactionBatchItemV2{Action: TransactionBatchActionDirect, Order: 1, CreateTransactionV2Input: in},
		} {
			body, err := json.Marshal(v)
			require.NoError(t, err)

			var wire map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(body, &wire))
			assert.NotContains(t, wire, "counterparty", name)
		}
	})

	t.Run("set reaches the wire", func(t *testing.T) {
		in := validV2Input()
		in.Counterparty = &Counterparty{
			Kind: CounterpartyKindExternalAccount, Institution: "00000000", Branch: "0001",
			AccountNumber: "123456", AccountType: "CACC",
		}

		for name, v := range map[string]any{
			"create": in,
			"batch":  TransactionBatchItemV2{Action: TransactionBatchActionHold, Order: 1, CreateTransactionV2Input: in},
		} {
			body, err := json.Marshal(v)
			require.NoError(t, err)

			var wire map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(body, &wire))
			assert.JSONEq(t,
				`{"kind":"EXTERNAL_ACCOUNT","institution":"00000000","branch":"0001","accountNumber":"123456","accountType":"CACC"}`,
				string(wire["counterparty"]), name)
		}
	})

	t.Run("bill sends only the kind", func(t *testing.T) {
		in := validV2Input()
		in.Counterparty = &Counterparty{Kind: CounterpartyKindBill}

		body, err := json.Marshal(in)
		require.NoError(t, err)

		var wire map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(body, &wire))
		assert.JSONEq(t, `{"kind":"BILL"}`, string(wire["counterparty"]))
	})
}

// TestLegalPersonSoleProprietorWire pins absent, false and true on create and
// update, and the read of the stored value.
func TestLegalPersonSoleProprietorWire(t *testing.T) {
	yes, no := true, false

	absent, err := json.Marshal(&LegalPerson{})
	require.NoError(t, err)
	assert.JSONEq(t, `{}`, string(absent))

	falseBody, err := json.Marshal(NewUpdateHolderInput().WithLegalPerson(&LegalPerson{SoleProprietor: &no}))
	require.NoError(t, err)
	assert.Contains(t, string(falseBody), `"soleProprietor":false`)

	trueBody, err := json.Marshal(NewCreateHolderInput(HolderTypeLegalPerson, "Acme", "12345678000199").
		WithLegalPerson(&LegalPerson{SoleProprietor: &yes}))
	require.NoError(t, err)
	assert.Contains(t, string(trueBody), `"soleProprietor":true`)

	var read LegalPerson
	require.NoError(t, json.Unmarshal([]byte(`{"soleProprietor":true}`), &read))
	require.NotNil(t, read.SoleProprietor)
	assert.True(t, *read.SoleProprietor)

	var none LegalPerson
	require.NoError(t, json.Unmarshal([]byte(`{"tradeName":"x"}`), &none))
	assert.Nil(t, none.SoleProprietor)
}

// TestLimit_OvernightWindowWithoutResetTimeRead pins the read-only warning: set
// when the server sends it, false and absent from the wire otherwise.
func TestLimit_OvernightWindowWithoutResetTimeRead(t *testing.T) {
	var warned, plain Limit
	require.NoError(t, json.Unmarshal([]byte(`{"limitId":"l","overnightWindowWithoutResetTime":true}`), &warned))
	require.NoError(t, json.Unmarshal([]byte(`{"limitId":"l"}`), &plain))

	assert.True(t, warned.OvernightWindowWithoutResetTime)
	assert.False(t, plain.OvernightWindowWithoutResetTime)

	out, err := json.Marshal(plain)
	require.NoError(t, err)
	assert.NotContains(t, string(out), "overnightWindowWithoutResetTime")
}

const receivedFundsLimitJSON = `{"limitId":"l","limitType":"RECEIVED_FUNDS","maxAmount":"0","scopes":null,
"timeZone":"America/Sao_Paulo","receivedFunds":{"offHoursStart":"20:00","offHoursEnd":"06:00",
"includeCarnival":false,"includeCorpusChristi":true,
"caps":{"naturalPerson":"100.333333333333333333","soleProprietor":"200","legalPerson":"300"},
"mandatoryFrom":"2027-01-01T00:00:00-03:00"}}`

// TestLimit_ReceivedFundsRead pins the RECEIVED_FUNDS block as the server sends it.
func TestLimit_ReceivedFundsRead(t *testing.T) {
	t.Run("minimal block", func(t *testing.T) {
		var l Limit
		require.NoError(t, json.Unmarshal([]byte(receivedFundsLimitJSON), &l))

		assert.Equal(t, LimitTypeReceivedFunds, l.LimitType)
		assert.Equal(t, "America/Sao_Paulo", l.TimeZone)
		require.NotNil(t, l.ReceivedFunds)
		rf := l.ReceivedFunds
		assert.Equal(t, "20:00", rf.OffHoursStart)
		assert.Equal(t, "06:00", rf.OffHoursEnd)
		assert.True(t, rf.IncludeCorpusChristi)
		assert.Equal(t, "100.333333333333333333", rf.Caps.NaturalPerson.String())
		assert.Nil(t, rf.Caps.NoHolder)
		assert.Nil(t, rf.ExtraHolidays)
		require.NotNil(t, rf.MandatoryFrom)
		assert.True(t, rf.MandatoryFrom.Equal(time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)))
	})

	t.Run("zero noHolder and holidays", func(t *testing.T) {
		raw := strings.Replace(receivedFundsLimitJSON, `"legalPerson":"300"`, `"legalPerson":"300","noHolder":"0"`, 1)
		raw = strings.Replace(raw, `"includeCarnival"`, `"extraHolidays":["2027-01-25"],"includeCarnival"`, 1)
		var l Limit
		require.NoError(t, json.Unmarshal([]byte(raw), &l))

		require.NotNil(t, l.ReceivedFunds.Caps.NoHolder)
		assert.True(t, l.ReceivedFunds.Caps.NoHolder.IsZero())
		assert.Equal(t, []string{"2027-01-25"}, l.ReceivedFunds.ExtraHolidays)
	})

	t.Run("daily limit has neither", func(t *testing.T) {
		var l Limit
		require.NoError(t, json.Unmarshal([]byte(`{"limitId":"l","limitType":"DAILY","maxAmount":"10"}`), &l))
		assert.Empty(t, l.TimeZone)
		assert.Nil(t, l.ReceivedFunds)
		assert.Equal(t, "10", l.MaxAmount.String())
	})
}

// TestLimitVersion_ReceivedFundsRead pins the block on a version, with no time zone.
func TestLimitVersion_ReceivedFundsRead(t *testing.T) {
	var with, without LimitVersion
	require.NoError(t, json.Unmarshal([]byte(`{"limitId":"l","version":1,"receivedFunds":{"offHoursStart":"20:00","offHoursEnd":"06:00","includeCarnival":false,"includeCorpusChristi":false,"caps":{"naturalPerson":"1","soleProprietor":"2","legalPerson":"3"}}}`), &with))
	require.NoError(t, json.Unmarshal([]byte(`{"limitId":"l","version":2}`), &without))

	require.NotNil(t, with.ReceivedFunds)
	assert.Equal(t, "3", with.ReceivedFunds.Caps.LegalPerson.String())
	assert.Nil(t, without.ReceivedFunds)
}

func validReceivedFundsConfig() ReceivedFundsConfig {
	return ReceivedFundsConfig{
		OffHoursStart: "20:00",
		OffHoursEnd:   "06:00",
		Caps: ReceivedFundsCaps{
			NaturalPerson:  decimal.RequireFromString("7000"),
			SoleProprietor: decimal.RequireFromString("7000"),
			LegalPerson:    decimal.RequireFromString("30000"),
		},
	}
}

func validReceivedFundsCreate() *CreateLimitInput {
	return NewCreateLimitInput("rf-639", LimitTypeReceivedFunds, decimal.Zero, "BRL").
		WithReceivedFunds("America/Sao_Paulo", validReceivedFundsConfig())
}

const receivedFundsCreateBody = `{"name":"rf-639","limitType":"RECEIVED_FUNDS","maxAmount":"0","asset":"BRL","timeZone":"America/Sao_Paulo","receivedFunds":{"offHoursStart":"20:00","offHoursEnd":"06:00","includeCarnival":false,"includeCorpusChristi":false,"caps":{"naturalPerson":"7000","soleProprietor":"7000","legalPerson":"30000"}}}`

func TestCreateLimitInput_ReceivedFundsWire(t *testing.T) {
	t.Run("minimal body has no scopes and both booleans", func(t *testing.T) {
		in := validReceivedFundsCreate()
		require.NoError(t, in.Validate())

		body, err := json.Marshal(in)
		require.NoError(t, err)
		assert.JSONEq(t, receivedFundsCreateBody, string(body))
	})

	t.Run("optional fields reach the wire", func(t *testing.T) {
		cfg := validReceivedFundsConfig()
		zero := decimal.Zero
		from := time.Date(2027, 3, 1, 0, 0, 0, 0, time.FixedZone("", -3*3600))
		cfg.Caps.NoHolder = &zero
		cfg.ExtraHolidays = []string{"2027-01-25"}
		cfg.MandatoryFrom = &from

		body, err := json.Marshal(NewCreateLimitInput("rf", LimitTypeReceivedFunds, decimal.Zero, "BRL").
			WithReceivedFunds("America/Sao_Paulo", cfg))
		require.NoError(t, err)
		assert.Contains(t, string(body), `"noHolder":"0"`)
		assert.Contains(t, string(body), `"extraHolidays":["2027-01-25"]`)
		assert.Contains(t, string(body), `"mandatoryFrom":"2027-03-01T00:00:00-03:00"`)

		cfg.ExtraHolidays = []string{}
		body, err = json.Marshal(NewCreateLimitInput("rf", LimitTypeReceivedFunds, decimal.Zero, "BRL").
			WithReceivedFunds("America/Sao_Paulo", cfg))
		require.NoError(t, err)
		assert.NotContains(t, string(body), "extraHolidays")
	})
}

func TestUpdateLimitInput_ReceivedFundsWire(t *testing.T) {
	cfg := validReceivedFundsConfig()
	in := (&UpdateLimitInput{}).WithReceivedFunds(cfg)
	require.NoError(t, in.Validate())

	body, err := json.Marshal(in)
	require.NoError(t, err)

	var wire map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &wire))
	require.Len(t, wire, 1)
	assert.NotContains(t, wire, "timeZone")

	want, err := json.Marshal(cfg)
	require.NoError(t, err)
	assert.JSONEq(t, string(want), string(wire["receivedFunds"]))
}

func TestCreateLimitInput_ValidateReceivedFunds(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*CreateLimitInput)
		field  string
	}{
		{"valid without scope", func(*CreateLimitInput) {}, ""},
		{"valid with a SubType scope", func(in *CreateLimitInput) { in.Scopes = []Scope{{SubType: ptr("pix")}} }, ""},
		{"non-zero max amount", func(in *CreateLimitInput) { in.MaxAmount = decimal.NewFromInt(100) }, "maxAmount"},
		{"negative max amount", func(in *CreateLimitInput) { in.MaxAmount = decimal.NewFromInt(-5) }, "maxAmount"},
		{"blank time zone", func(in *CreateLimitInput) { in.TimeZone = "  " }, "timeZone"},
		{"missing block", func(in *CreateLimitInput) { in.ReceivedFunds = nil }, "receivedFunds"},
		{"too many scopes", func(in *CreateLimitInput) { in.Scopes = make([]Scope, 101) }, "scopes"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := validReceivedFundsCreate()
			tc.mutate(in)

			err := in.Validate()
			if tc.field == "" {
				require.NoError(t, err)
				return
			}

			var fe *validation.FieldErrors
			require.ErrorAs(t, err, &fe)
			assert.Equal(t, 1, fe.Len())
			assert.ErrorContains(t, err, tc.field)
		})
	}
}

// TestUsageSnapshot_ReceivedFundsRead pins the per-account block on a usage snapshot.
func TestUsageSnapshot_ReceivedFundsRead(t *testing.T) {
	t.Run("inside the block", func(t *testing.T) {
		raw := `{"limitId":"l","currentUsage":"1","limitAmount":"2","utilizationPercent":50,"nearLimit":false,` +
			`"receivedFunds":{"blockKey":"2027-03-05T20:00","openingBalance":"10.5","credited":"1.000000000000000001",` +
			`"paid":"3","paidToRegistered":"2","used":"1"}}`
		var s UsageSnapshot
		require.NoError(t, json.Unmarshal([]byte(raw), &s))

		require.NotNil(t, s.ReceivedFunds)
		rf := s.ReceivedFunds
		assert.Equal(t, "2027-03-05T20:00", rf.BlockKey)
		assert.Equal(t, "10.5", rf.OpeningBalance.String())
		assert.Equal(t, "1.000000000000000001", rf.Credited.String())
		assert.Equal(t, "3", rf.Paid.String())
		assert.Equal(t, "2", rf.PaidToRegistered.String())
		assert.Equal(t, "1", rf.Used.String())
	})

	t.Run("outside the block", func(t *testing.T) {
		raw := `{"limitId":"l","currentUsage":"0","limitAmount":"0","utilizationPercent":0,"nearLimit":false,` +
			`"receivedFunds":{"blockKey":"","openingBalance":"0","credited":"0","paid":"0","paidToRegistered":"0","used":"0"}}`
		var s UsageSnapshot
		require.NoError(t, json.Unmarshal([]byte(raw), &s))

		require.NotNil(t, s.ReceivedFunds)
		assert.Empty(t, s.ReceivedFunds.BlockKey)
		assert.True(t, s.ReceivedFunds.Used.IsZero())
		assert.True(t, s.LimitAmount.IsZero())
	})
}

// TestLimitUsageDetail_ReceivedFundsRead pins the block a reserve stored on its record.
func TestLimitUsageDetail_ReceivedFundsRead(t *testing.T) {
	raw := `{"limitId":"l","limitAmount":"0","currentUsage":"0","attemptedAmount":"5","exceeded":false,` +
		`"period":"RECEIVED_FUNDS","scope":"x","receivedFunds":{"blockKey":"2027-03-05T20:00","accounts":[` +
		`{"accountId":"a1","used":"1.000000000000000001","cap":"100"},{"accountId":"a2","used":"2","cap":"300"}]}}`
	var d LimitUsageDetail
	require.NoError(t, json.Unmarshal([]byte(raw), &d))

	require.NotNil(t, d.ReceivedFunds)
	assert.Equal(t, "2027-03-05T20:00", d.ReceivedFunds.BlockKey)
	require.Len(t, d.ReceivedFunds.Accounts, 2)
	assert.Equal(t, "a1", d.ReceivedFunds.Accounts[0].AccountID)
	assert.Equal(t, "1.000000000000000001", d.ReceivedFunds.Accounts[0].Used.String())
	assert.Equal(t, "300", d.ReceivedFunds.Accounts[1].Cap.String())
}

const receivedFundsExcludedScopes = `[{"scheme":"PIX-CAUTELAR","transactionType":"PIX-CAUTELAR"},{"subType":"devolucao"}]`

// TestReceivedFunds_ExcludedScopesWire pins the exclusion list on read, create and PATCH.
func TestReceivedFunds_ExcludedScopesWire(t *testing.T) {
	t.Run("limit and version read", func(t *testing.T) {
		raw := strings.Replace(receivedFundsLimitJSON, `"includeCarnival"`, `"excludedScopes":`+receivedFundsExcludedScopes+`,"includeCarnival"`, 1)
		var l Limit
		require.NoError(t, json.Unmarshal([]byte(raw), &l))
		require.Len(t, l.ReceivedFunds.ExcludedScopes, 2)
		assert.Equal(t, "PIX-CAUTELAR", *l.ReceivedFunds.ExcludedScopes[0].Scheme)
		assert.Equal(t, "PIX-CAUTELAR", *l.ReceivedFunds.ExcludedScopes[0].TransactionType)
		assert.Equal(t, "devolucao", *l.ReceivedFunds.ExcludedScopes[1].SubType)

		var v LimitVersion
		require.NoError(t, json.Unmarshal([]byte(`{"limitId":"l","version":1,"receivedFunds":{"offHoursStart":"20:00","offHoursEnd":"06:00","includeCarnival":false,"includeCorpusChristi":false,"excludedScopes":[{"subType":"devolucao"}],"caps":{"naturalPerson":"1","soleProprietor":"2","legalPerson":"3"}}}`), &v))
		require.Len(t, v.ReceivedFunds.ExcludedScopes, 1)
		assert.Equal(t, "devolucao", *v.ReceivedFunds.ExcludedScopes[0].SubType)
	})

	t.Run("create carries the list", func(t *testing.T) {
		cfg := validReceivedFundsConfig()
		cfg.ExcludedScopes = []Scope{{Scheme: ptr("PIX-CAUTELAR")}}
		in := NewCreateLimitInput("rf-639", LimitTypeReceivedFunds, decimal.Zero, "BRL").
			WithReceivedFunds("America/Sao_Paulo", cfg)
		require.NoError(t, in.Validate())

		body, err := json.Marshal(in)
		require.NoError(t, err)
		assert.Contains(t, string(body), `"excludedScopes":[{"scheme":"PIX-CAUTELAR"}]`)
	})

	t.Run("patch replaces the block with the list", func(t *testing.T) {
		cfg := validReceivedFundsConfig()
		cfg.ExcludedScopes = []Scope{{Scheme: ptr("PIX-CAUTELAR")}, {SubType: ptr("devolucao")}}
		body, err := json.Marshal((&UpdateLimitInput{}).WithReceivedFunds(cfg))
		require.NoError(t, err)

		var wire struct {
			ReceivedFunds struct {
				ExcludedScopes []Scope `json:"excludedScopes"`
			} `json:"receivedFunds"`
		}
		require.NoError(t, json.Unmarshal(body, &wire))
		require.Len(t, wire.ReceivedFunds.ExcludedScopes, 2)
		assert.Equal(t, "devolucao", *wire.ReceivedFunds.ExcludedScopes[1].SubType)
	})
}
