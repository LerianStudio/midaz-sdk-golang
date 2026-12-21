// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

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
