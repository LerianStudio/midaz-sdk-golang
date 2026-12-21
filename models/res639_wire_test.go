// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"testing"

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

	t.Run("kind constants match the contract", func(t *testing.T) {
		assert.Equal(t, "EXTERNAL_ACCOUNT", string(CounterpartyKindExternalAccount))
		assert.Equal(t, "INTERNAL_ACCOUNT", string(CounterpartyKindInternalAccount))
		assert.Equal(t, "BILL", string(CounterpartyKindBill))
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
