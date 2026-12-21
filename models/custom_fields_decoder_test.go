// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/performance"
)

const (
	decoderBigInt     = "9007199254740993"
	decoderBigDecimal = "12345678901234567890.123456789"
)

const (
	holderBody     = `{"id":"00000000-0000-7000-8000-000000000001","name":"Ana","metadata":{"n":` + decoderBigInt + `},"customFields":{"a":` + decoderBigInt + `,"b":` + decoderBigDecimal + `,"z":0,"f":false,"s":""}}`
	instrumentBody = `{"id":"00000000-0000-7000-8000-000000000002","holderId":"00000000-0000-7000-8000-000000000001","metadata":{"n":` + decoderBigInt + `},"customFields":{"a":` + decoderBigInt + `,"b":` + decoderBigDecimal + `,"z":0,"f":false,"s":""}}`
)

func assertExactCustomFields(t *testing.T, got models.CustomFields) {
	t.Helper()

	assert.Equal(t, json.Number(decoderBigInt), got["a"])
	assert.Equal(t, json.Number(decoderBigDecimal), got["b"])
	assert.Equal(t, json.Number("0"), got["z"])
	assert.Equal(t, false, got["f"])
	assert.Empty(t, got["s"])
	assert.IsType(t, "", got["s"])
}

type decodeTarget struct {
	name     string
	body     string
	into     func() any
	metadata func(any) map[string]any
	fields   func(any) models.CustomFields
}

func decodeTargets() []decodeTarget {
	return []decodeTarget{
		{"holder", holderBody, func() any { return &models.Holder{} },
			func(v any) map[string]any { return v.(*models.Holder).Metadata },
			func(v any) models.CustomFields { return v.(*models.Holder).CustomFields }},
		{"instrument", instrumentBody, func() any { return &models.Instrument{} },
			func(v any) map[string]any { return v.(*models.Instrument).Metadata },
			func(v any) models.CustomFields { return v.(*models.Instrument).CustomFields }},
	}
}

// TestCallerDecoderOptionsSurvive proves Holder and Instrument add no decoder of
// their own: UseNumber of the caller keeps Metadata numbers as json.Number, as
// on develop, and DisallowUnknownFields still refuses unknown members.
func TestCallerDecoderOptionsSurvive(t *testing.T) {
	for _, tt := range decodeTargets() {
		t.Run(tt.name+"/UseNumber decoder keeps metadata numbers", func(t *testing.T) {
			into := tt.into()
			dec := json.NewDecoder(bytes.NewReader([]byte(tt.body)))
			dec.UseNumber()

			require.NoError(t, dec.Decode(into))
			assert.Equal(t, json.Number(decoderBigInt), tt.metadata(into)["n"])
			assertExactCustomFields(t, tt.fields(into))
		})

		t.Run(tt.name+"/performance.Unmarshal keeps metadata numbers", func(t *testing.T) {
			into := tt.into()

			require.NoError(t, performance.Unmarshal([]byte(tt.body), into))
			assert.Equal(t, json.Number(decoderBigInt), tt.metadata(into)["n"])
			assertExactCustomFields(t, tt.fields(into))
		})

		t.Run(tt.name+"/DisallowUnknownFields refuses an unknown member", func(t *testing.T) {
			dec := json.NewDecoder(bytes.NewReader([]byte(`{"notAMember":1}`)))
			dec.DisallowUnknownFields()

			require.Error(t, dec.Decode(tt.into()))
		})

		t.Run(tt.name+"/plain Unmarshal keeps customFields exact", func(t *testing.T) {
			into := tt.into()

			require.NoError(t, json.Unmarshal([]byte(tt.body), into))
			assertExactCustomFields(t, tt.fields(into))
		})
	}

	t.Run("inside ListResponse[Holder]", func(t *testing.T) {
		var page models.ListResponse[models.Holder]

		require.NoError(t, json.Unmarshal([]byte(`{"items":[`+holderBody+`]}`), &page))
		require.Len(t, page.Items, 1)
		assertExactCustomFields(t, page.Items[0].CustomFields)
	})

	t.Run("inside HolderAccountResponse.Instrument", func(t *testing.T) {
		var resp models.HolderAccountResponse

		require.NoError(t, json.Unmarshal([]byte(`{"account":{"id":"00000000-0000-7000-8000-000000000002"},"instrument":`+instrumentBody+`}`), &resp))
		require.NotNil(t, resp.Instrument)
		assertExactCustomFields(t, resp.Instrument.CustomFields)
	})
}

// TestCustomFieldsDecodeShapes covers null, empty and non-object forms.
func TestCustomFieldsDecodeShapes(t *testing.T) {
	var null, empty, absent models.Holder

	require.NoError(t, json.Unmarshal([]byte(`{"customFields":null}`), &null))
	assert.Nil(t, null.CustomFields)

	require.NoError(t, json.Unmarshal([]byte(`{"customFields":{}}`), &empty))
	assert.NotNil(t, empty.CustomFields)
	assert.Empty(t, empty.CustomFields)

	require.NoError(t, json.Unmarshal([]byte(`{}`), &absent))
	assert.Nil(t, absent.CustomFields)

	for _, body := range []string{`{"customFields":"SECRET-VALUE"}`, `{"customFields":[1]}`, `{"customFields":7}`} {
		var h models.Holder

		err := json.Unmarshal([]byte(body), &h)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "SECRET")
	}
}
