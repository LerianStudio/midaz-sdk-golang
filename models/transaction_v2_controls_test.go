// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestV2GenericControlsWire pins that each generic control reaches the wire
// only when set, so an older Midaz never receives a field the caller left out.
func TestV2GenericControlsWire(t *testing.T) {
	t.Run("unset sends none of the controls", func(t *testing.T) {
		in := validV2Input()
		in.Skip = &TransactionV2Skip{Fees: true}

		body, err := json.Marshal(TransactionBatchItemV2{Action: TransactionBatchActionHold, Order: 1, CreateTransactionV2Input: in})
		require.NoError(t, err)

		var wire map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(body, &wire))

		for _, key := range []string{"restricted", "releaseSettlesDebt", "capToBatchCredit"} {
			assert.NotContains(t, wire, key)
		}

		assert.JSONEq(t, `{"fees":true}`, string(wire["skip"]), "debtSettlement must stay out of a skip that did not set it")
	})

	t.Run("set sends each control", func(t *testing.T) {
		in := validV2Input()
		in.Skip = &TransactionV2Skip{DebtSettlement: true}
		in.Restricted = true
		in.ReleaseSettlesDebt = true

		body, err := json.Marshal(TransactionBatchItemV2{
			Action: TransactionBatchActionHold, Order: 1, CapToBatchCredit: true, CreateTransactionV2Input: in,
		})
		require.NoError(t, err)

		var wire map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(body, &wire))

		assert.JSONEq(t, `{"debtSettlement":true}`, string(wire["skip"]))
		assert.JSONEq(t, `true`, string(wire["restricted"]))
		assert.JSONEq(t, `true`, string(wire["releaseSettlesDebt"]))
		assert.JSONEq(t, `true`, string(wire["capToBatchCredit"]))
	})

	t.Run("a single create never carries the batch-only field", func(t *testing.T) {
		body, err := json.Marshal(validV2Input())
		require.NoError(t, err)
		assert.NotContains(t, string(body), "capToBatchCredit")
	})
}

// TestTransactionV2_DecodesGenericControlReads pins the two read fields, and
// that an older server's body without them reads as not skipped and no label.
func TestTransactionV2_DecodesGenericControlReads(t *testing.T) {
	tx := decodeTransactionV2(t, `{"id":"a","debtSettlementSkipped":true,"restricted":true}`)
	assert.True(t, tx.DebtSettlementSkipped)
	require.NotNil(t, tx.Restricted)
	assert.True(t, *tx.Restricted)

	old := decodeTransactionV2(t, `{"id":"a"}`)
	assert.False(t, old.DebtSettlementSkipped)
	assert.Nil(t, old.Restricted)
}

// TestUpdateLedgerSettingsInput_AllowDebtSettlementSkip pins the override flag:
// sent only when set, and counted as a change on its own.
func TestUpdateLedgerSettingsInput_AllowDebtSettlementSkip(t *testing.T) {
	body, err := json.Marshal(NewUpdateLedgerSettingsInput().WithAllowDebtSettlementSkip(true))
	require.NoError(t, err)
	assert.JSONEq(t, `{"overrides":{"allowDebtSettlementSkip":true}}`, string(body))

	assert.True(t, (&UpdateLedgerSettingsOverridesInput{AllowDebtSettlementSkip: new(bool)}).hasChanges())
	assert.False(t, (&UpdateLedgerSettingsOverridesInput{}).hasChanges())
}
