// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const revertExceptionUUID = "01a23397-ddde-727a-b2ff-91f3e34e4782"

// TestRevertTransactionV2Input_Validate pins the local refusals of the revert
// input: nil and a malformed exception ID. An empty input is the plain revert
// and is valid.
func TestRevertTransactionV2Input_Validate(t *testing.T) {
	tests := []struct {
		name      string
		input     *RevertTransactionV2Input
		wantField string // empty means Validate must accept the input
		wantRule  string
	}{
		{name: "revert-input-vazio-sem-corpo", input: &RevertTransactionV2Input{}},
		{name: "revert-input-so-descricao", input: &RevertTransactionV2Input{Description: "estorno"}},
		{name: "revert-input-so-excecao", input: &RevertTransactionV2Input{AccountBlockExceptionID: revertExceptionUUID}},
		{
			name:  "revert-input-ambos-os-campos",
			input: &RevertTransactionV2Input{Description: "estorno", AccountBlockExceptionID: revertExceptionUUID},
		},
		{
			name:      "revert-input-uuid-invalido",
			input:     &RevertTransactionV2Input{AccountBlockExceptionID: "nope"},
			wantField: "accountBlockExceptionId", wantRule: "must be a valid UUID",
		},
		{
			name:      "revert-input-uuid-invalido: with a description",
			input:     &RevertTransactionV2Input{Description: "estorno", AccountBlockExceptionID: "nope"},
			wantField: "accountBlockExceptionId", wantRule: "must be a valid UUID",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertSingleFieldError(t, tt.input.Validate(), tt.wantField, tt.wantRule)
		})
	}

	t.Run("revert-input-nil-recusado", func(t *testing.T) {
		var input *RevertTransactionV2Input

		err := input.Validate()
		require.Error(t, err)
		assert.Equal(t, "input cannot be nil", err.Error())
	})
}

// TestRevertTransactionV2Input_JSON pins the keys on the wire: only the filled
// fields, as description and accountBlockExceptionId.
func TestRevertTransactionV2Input_JSON(t *testing.T) {
	tests := []struct {
		name  string
		input RevertTransactionV2Input
		want  string
	}{
		{"revert-input-vazio-sem-corpo", RevertTransactionV2Input{}, `{}`},
		{"revert-input-so-descricao", RevertTransactionV2Input{Description: "estorno"}, `{"description":"estorno"}`},
		{"revert-input-so-excecao", RevertTransactionV2Input{AccountBlockExceptionID: revertExceptionUUID},
			`{"accountBlockExceptionId":"` + revertExceptionUUID + `"}`},
		{"revert-input-ambos-os-campos",
			RevertTransactionV2Input{Description: "estorno", AccountBlockExceptionID: revertExceptionUUID},
			`{"description":"estorno","accountBlockExceptionId":"` + revertExceptionUUID + `"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw, err := json.Marshal(tt.input)
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, string(raw))
		})
	}
}
