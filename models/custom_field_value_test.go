// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCustomFieldValue_Decode pins the per-key read (VAL01, DIS03): a plain
// json.Unmarshal keeps numbers exact, 0, false and "" are present values, and
// absent is a state, not an error.
func TestCustomFieldValue_Decode(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantState string
		want      any
	}{
		{"absent", `{"state":"absent"}`, CustomFieldValueStateAbsent, nil},
		{"string", `{"state":"present","value":"01234"}`, CustomFieldValueStatePresent, "01234"},
		{"empty string", `{"state":"present","value":""}`, CustomFieldValueStatePresent, ""},
		{"false", `{"state":"present","value":false}`, CustomFieldValueStatePresent, false},
		{"true", `{"state":"present","value":true}`, CustomFieldValueStatePresent, true},
		{"zero", `{"state":"present","value":0}`, CustomFieldValueStatePresent, json.Number("0")},
		{"big int", `{"state":"present","value":` + customFieldBigInt + `}`, CustomFieldValueStatePresent, json.Number(customFieldBigInt)},
		{"big decimal", `{"state":"present","value":` + customFieldBigDecimal + `}`, CustomFieldValueStatePresent, json.Number(customFieldBigDecimal)},
		{"scientific", `{"state":"present","value":1E+3}`, CustomFieldValueStatePresent, json.Number("1E+3")},
		{"date", `{"state":"present","value":"2024-02-29"}`, CustomFieldValueStatePresent, "2024-02-29"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got CustomFieldValue

			require.NoError(t, json.Unmarshal([]byte(tt.body), &got))
			assert.Equal(t, tt.wantState, got.State)
			assert.Equal(t, tt.want, got.Value)
			assert.Equal(t, tt.wantState == CustomFieldValueStatePresent, got.IsPresent())
		})
	}

	t.Run("present zero is distinct from absent", func(t *testing.T) {
		var present, absent CustomFieldValue

		require.NoError(t, json.Unmarshal([]byte(`{"state":"present","value":0}`), &present))
		require.NoError(t, json.Unmarshal([]byte(`{"state":"absent"}`), &absent))
		assert.NotEqual(t, present, absent)
		assert.True(t, present.IsPresent())
		assert.False(t, absent.IsPresent())
	})

	t.Run("invalid value is an error", func(t *testing.T) {
		var got CustomFieldValue

		require.Error(t, json.Unmarshal([]byte(`{"state":"present","value":tru}`), &got))
		assert.Error(t, json.Unmarshal([]byte(`[1]`), &got))
	})
}

// TestCustomFieldValue_Encode round-trips without losing a digit and keeps 0 and
// false on the wire.
func TestCustomFieldValue_Encode(t *testing.T) {
	tests := []struct {
		name  string
		value CustomFieldValue
		want  string
	}{
		{"absent", CustomFieldValue{State: CustomFieldValueStateAbsent}, `{"state":"absent"}`},
		{"zero", CustomFieldValue{State: CustomFieldValueStatePresent, Value: json.Number("0")}, `{"state":"present","value":0}`},
		{"false", CustomFieldValue{State: CustomFieldValueStatePresent, Value: false}, `{"state":"present","value":false}`},
		{"empty", CustomFieldValue{State: CustomFieldValueStatePresent, Value: ""}, `{"state":"present","value":""}`},
		{"big decimal", CustomFieldValue{State: CustomFieldValueStatePresent, Value: json.Number(customFieldBigDecimal)},
			`{"state":"present","value":` + customFieldBigDecimal + `}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := marshalString(t, tt.value)
			assert.Equal(t, tt.want, got)

			var back CustomFieldValue

			require.NoError(t, json.Unmarshal([]byte(got), &back))
			assert.Equal(t, tt.value, back)
		})
	}
}

// TestCustomFieldValueChange_Decode covers AUD02: before and after keep their
// numbers exact, are absent on first assignment and removal, and the other
// members decode as usual.
func TestCustomFieldValueChange_Decode(t *testing.T) {
	const head = `"id":"c1","definitionVersion":2,"actor":{"kind":"application","id":"plugin-x"},"at":"2024-02-29T12:00:00Z"`

	tests := []struct {
		name       string
		body       string
		wantOp     string
		wantBefore any
		wantAfter  any
	}{
		{"first assignment", `{` + head + `,"operation":"assign","after":"01234"}`, CustomFieldValueOperationAssign, nil, "01234"},
		{"replace exact numbers", `{` + head + `,"operation":"assign","before":` + customFieldBigInt + `,"after":` + customFieldBigDecimal + `}`,
			CustomFieldValueOperationAssign, json.Number(customFieldBigInt), json.Number(customFieldBigDecimal)},
		{"zero and false", `{` + head + `,"operation":"assign","before":0,"after":false}`, CustomFieldValueOperationAssign, json.Number("0"), false},
		{"removal", `{` + head + `,"operation":"remove","before":"x"}`, CustomFieldValueOperationRemove, "x", nil},
		{"removal of empty string", `{` + head + `,"operation":"remove","before":""}`, CustomFieldValueOperationRemove, "", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got CustomFieldValueChange

			require.NoError(t, json.Unmarshal([]byte(tt.body), &got))
			assert.Equal(t, "c1", got.ID)
			assert.Equal(t, tt.wantOp, got.Operation)
			assert.Equal(t, uint64(2), got.DefinitionVersion)
			assert.Equal(t, CustomFieldDefinitionParty{Kind: "application", ID: "plugin-x"}, got.Actor)
			assert.Equal(t, 2024, got.At.Year())
			assert.Equal(t, tt.wantBefore, got.Before)
			assert.Equal(t, tt.wantAfter, got.After)
		})
	}

	t.Run("page decodes with plain Unmarshal", func(t *testing.T) {
		var page ListResponse[CustomFieldValueChange]

		require.NoError(t, json.Unmarshal([]byte(`{"items":[{`+head+`,"operation":"assign","after":`+customFieldBigDecimal+`}]}`), &page))
		require.Len(t, page.Items, 1)
		assert.Equal(t, json.Number(customFieldBigDecimal), page.Items[0].After)
	})

	t.Run("invalid member is an error", func(t *testing.T) {
		var got CustomFieldValueChange

		assert.Error(t, json.Unmarshal([]byte(`{"before":tru}`), &got))
	})
}

func TestCustomFieldValueChange_Encode(t *testing.T) {
	out := marshalString(t, CustomFieldValueChange{
		ID: "c1", Operation: CustomFieldValueOperationAssign, DefinitionVersion: 1,
		Before: json.Number("0"), After: false,
	})

	assert.Contains(t, out, `"before":0`)
	assert.Contains(t, out, `"after":false`)
}

// TestCustomFieldUnmarshalNilReceivers keeps the new decoders from panicking.
func TestCustomFieldUnmarshalNilReceivers(t *testing.T) {
	var (
		fields CustomFields
		value  *CustomFieldValue
		change *CustomFieldValueChange
	)

	require.ErrorContains(t, (*CustomFields)(nil).UnmarshalJSON([]byte(`{}`)), "receiver cannot be nil")
	require.ErrorContains(t, value.UnmarshalJSON([]byte(`{"state":"absent"}`)), "receiver cannot be nil")
	require.ErrorContains(t, change.UnmarshalJSON([]byte(`{}`)), "receiver cannot be nil")
	require.NoError(t, fields.UnmarshalJSON([]byte(`{"a":1}`)))
	assert.Equal(t, CustomFields{"a": json.Number("1")}, fields)
}
