package models

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	// Vectors the server pins (holder_custom_fields_test.go): neither survives a float64.
	customFieldBigInt     = "9007199254740993"
	customFieldBigDecimal = "12345678901234567890.123456789"
)

func newTestCreateHolderInput() *CreateHolderInput {
	return NewCreateHolderInput(HolderTypeNaturalPerson, "Ana", "123")
}

func marshalString(t *testing.T, value any) string {
	t.Helper()

	out, err := json.Marshal(value)
	require.NoError(t, err)

	return string(out)
}

// TestCustomFieldsWriteValueTypes pins the per-key value rule on all five write
// DTOs (VAL01, VAL02 model side): string, bool and json.Number are accepted;
// zero values are values; everything else is refused, and the message names the
// key and the reason but never the value.
func TestCustomFieldsWriteValueTypes(t *testing.T) {
	type validator struct {
		name     string
		validate func(map[string]any) error
	}

	validators := []validator{
		{"create holder", func(m map[string]any) error { return newTestCreateHolderInput().WithCustomFields(m).Validate() }},
		{"update holder", func(m map[string]any) error { return NewUpdateHolderInput().WithCustomFields(m).Validate() }},
		{"create instrument", func(m map[string]any) error { return newTestCreateInstrumentInput().WithCustomFields(m).Validate() }},
		{"update instrument", func(m map[string]any) error { return newTestUpdateInstrumentInput().WithCustomFields(m).Validate() }},
		{"create holder account", func(m map[string]any) error {
			return NewCreateHolderAccountInput("BRL", "deposit").WithCustomFields(m).Validate()
		}},
	}

	type valueCase struct {
		name  string
		value any
		ok    bool
	}

	cases := []valueCase{
		{"string", "01234", true},
		{"empty string is a value", "", true},
		{"true", true, true},
		{"false is a value", false, true},
		{"json number", json.Number("42"), true},
		{"zero json number is a value", json.Number("0"), true},
		{"big int", json.Number(customFieldBigInt), true},
		{"big decimal", json.Number(customFieldBigDecimal), true},
		{"exponent", json.Number("-1.5E+10"), true},
		{"float64", 1.5, false},
		{"float32", float32(1.5), false},
		{"int", 7, false},
		{"int64", int64(7), false},
		{"uint", uint(7), false},
		{"map", map[string]any{"a": "b"}, false},
		{"slice", []string{"a"}, false},
		{"struct", struct{ A string }{A: "secret-value"}, false},
		{"empty json number", json.Number(""), false},
		{"json number that is text", json.Number("abc"), false},
		{"json number that is a literal", json.Number("true"), false},
		{"json number that is a string", json.Number(`"1"`), false},
		{"json number with trailing space", json.Number("12345678901 "), false},
		{"json number with leading space", json.Number(" 12345678901"), false},
		{"json number with trailing newline", json.Number("12345678901\n"), false},
	}

	for _, v := range validators {
		for _, tc := range cases {
			t.Run(v.name+"/"+tc.name, func(t *testing.T) {
				err := v.validate(map[string]any{"rg": tc.value})
				if tc.ok {
					require.NoError(t, err)

					return
				}

				require.Error(t, err)
				assert.Contains(t, err.Error(), "customFields.rg")
				assert.NotContains(t, err.Error(), "secret-value", "the value MUST NOT be echoed")
				assert.NotContains(t, err.Error(), "1.5", "the value MUST NOT be echoed")
				assert.NotContains(t, err.Error(), "12345678901", "the value MUST NOT be echoed")
			})
		}
	}
}

// TestCustomFieldsNilValueOnlyOnPatch pins that a nil value (remove the key) is
// refused on every create and accepted on the two PATCH inputs.
func TestCustomFieldsNilValueOnlyOnPatch(t *testing.T) {
	nilKey := map[string]any{"rg": nil}

	for name, err := range map[string]error{
		"create holder":         newTestCreateHolderInput().WithCustomFields(nilKey).Validate(),
		"create instrument":     newTestCreateInstrumentInput().WithCustomFields(nilKey).Validate(),
		"create holder account": NewCreateHolderAccountInput("BRL", "deposit").WithCustomFields(nilKey).Validate(),
	} {
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), "customFields.rg", name)
		assert.Contains(t, err.Error(), "null is not allowed on create", name)
	}

	require.NoError(t, NewUpdateHolderInput().WithCustomFields(nilKey).Validate())
	require.NoError(t, newTestUpdateInstrumentInput().WithCustomFields(nilKey).Validate())
}

// TestCustomFieldsKeyLimit mirrors the server's 100-key cap per write.
func TestCustomFieldsKeyLimit(t *testing.T) {
	build := func(n int) map[string]any {
		values := make(map[string]any, n)
		for i := range n {
			values[fmt.Sprintf("k%d", i)] = "v"
		}

		return values
	}

	require.NoError(t, newTestCreateHolderInput().WithCustomFields(build(100)).Validate())

	err := newTestCreateHolderInput().WithCustomFields(build(101)).Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "customFields must not have more than 100 keys")

	require.Error(t, NewUpdateHolderInput().WithCustomFields(build(101)).Validate())
	require.Error(t, newTestCreateInstrumentInput().WithCustomFields(build(101)).Validate())
	require.Error(t, newTestUpdateInstrumentInput().WithCustomFields(build(101)).Validate())
	require.Error(t, NewCreateHolderAccountInput("BRL", "deposit").WithCustomFields(build(101)).Validate())
}

// TestCustomFieldsWireKeepsExactNumbersAndZeroValues pins the write invariants
// (VAL01, precision): json.Number goes out as the same digits, never quoted or
// rounded, and 0, false and "" are on the wire.
func TestCustomFieldsWireKeepsExactNumbersAndZeroValues(t *testing.T) {
	values := map[string]any{
		"big":     json.Number(customFieldBigInt),
		"decimal": json.Number(customFieldBigDecimal),
		"zero":    json.Number("0"),
		"zeroExp": json.Number("0E+100"),
		"no":      false,
		"empty":   "",
		"text":    "01234",
	}

	const want = `"customFields":{"big":9007199254740993,"decimal":12345678901234567890.123456789,` +
		`"empty":"","no":false,"text":"01234","zero":0,"zeroExp":0E+100}`

	typ := HolderTypeNaturalPerson

	tests := []struct {
		name  string
		input any
	}{
		{"create holder", &CreateHolderInput{Type: &typ, Name: "Ana", Document: "1", CustomFields: values}},
		{"update holder", NewUpdateHolderInput().WithCustomFields(values)},
		{"create instrument", newTestCreateInstrumentInput().WithCustomFields(values)},
		{"update instrument", newTestUpdateInstrumentInput().WithCustomFields(values)},
		{"create holder account", NewCreateHolderAccountInput("BRL", "deposit").WithCustomFields(values)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Contains(t, marshalString(t, tt.input), want)
		})
	}
}

// TestUpdateCustomFieldsPresence pins the PATCH presence rules (VAL04, VAL05):
// omitted and empty preserve, a nil key becomes null for that key, and the
// member is never sent as a whole null.
func TestUpdateCustomFieldsPresence(t *testing.T) {
	t.Run("holder", func(t *testing.T) {
		assert.JSONEq(t, `{"name":"Ana"}`, marshalString(t, NewUpdateHolderInput().WithName("Ana")))
		assert.JSONEq(t, `{"name":"Ana"}`, marshalString(t, NewUpdateHolderInput().WithName("Ana").WithCustomFields(map[string]any{})))
		assert.JSONEq(t, `{"name":"Ana"}`, marshalString(t, NewUpdateHolderInput().WithName("Ana").WithCustomFields(nil)))
		assert.JSONEq(t, `{"customFields":{"rg":null}}`, marshalString(t, NewUpdateHolderInput().WithCustomFields(map[string]any{"rg": nil})))
		assert.JSONEq(t, `{"customFields":{"a":0,"b":false,"c":"","rg":null}}`, marshalString(t,
			NewUpdateHolderInput().WithCustomFields(map[string]any{"rg": nil, "a": json.Number("0"), "b": false, "c": ""})))
	})

	t.Run("instrument", func(t *testing.T) {
		const base = `{"bankingDetails":{},"metadata":{"k":"v"}}`

		assert.JSONEq(t, base, marshalString(t, newTestUpdateInstrumentInput()))
		assert.JSONEq(t, base, marshalString(t, newTestUpdateInstrumentInput().WithCustomFields(map[string]any{})))
		assert.JSONEq(t, `{"bankingDetails":{},"customFields":{"rg":null},"metadata":{"k":"v"}}`, marshalString(t, newTestUpdateInstrumentInput().WithCustomFields(map[string]any{"rg": nil})))
	})
}

// TestUpdateCustomFieldsHasChanges pins that an empty map is not a change but a
// non-empty one is.
func TestUpdateCustomFieldsHasChanges(t *testing.T) {
	require.EqualError(t, NewUpdateHolderInput().WithCustomFields(map[string]any{}).Validate(), "empty update payload not allowed")
	require.EqualError(t, NewUpdateHolderInput().WithCustomFields(nil).Validate(), "empty update payload not allowed")
	require.NoError(t, NewUpdateHolderInput().WithCustomFields(map[string]any{"rg": "1"}).Validate())

	require.EqualError(t, NewUpdateInstrumentInput().WithCustomFields(map[string]any{}).Validate(), "empty update payload not allowed")
	assert.True(t, NewUpdateInstrumentInput().WithCustomFields(map[string]any{"rg": "1"}).hasChanges())
}

// TestCustomFieldsRefusedInNullFields pins that the member as a whole cannot be
// cleared: {"customFields":null} is a 422 on the server.
func TestCustomFieldsRefusedInNullFields(t *testing.T) {
	holder := NewUpdateHolderInput().WithName("Ana").WithNullField("customFields")
	require.Error(t, holder.Validate())
	_, err := holder.MarshalJSON()
	require.Error(t, err)

	instrument := newTestUpdateInstrumentInput().WithNullField("customFields")
	require.Error(t, instrument.Validate())
	_, err = instrument.MarshalJSON()
	require.Error(t, err)

	// A nested attempt is refused too.
	require.Error(t, NewUpdateHolderInput().WithNullField("customFields.rg").Validate())
}

// TestUpdateInstrumentAcceptsCustomFieldsAlone pins that one custom field can
// change without resending bankingDetails or metadata, and that neither is sent.
func TestUpdateInstrumentAcceptsCustomFieldsAlone(t *testing.T) {
	input := NewUpdateInstrumentInput().WithCustomFields(map[string]any{"rg": "1", "old": nil})
	require.NoError(t, input.Validate())

	data, err := json.Marshal(input)
	require.NoError(t, err)
	assert.JSONEq(t, `{"customFields":{"rg":"1","old":null}}`, string(data))
}

// TestCustomFieldsEmptyIsOmittedFromTheWire pins that a nil or empty map never
// reaches the wire, including as null.
func TestCustomFieldsEmptyIsOmittedFromTheWire(t *testing.T) {
	for _, values := range []map[string]any{nil, {}} {
		inputs := []any{
			newTestCreateHolderInput().WithCustomFields(values),
			NewUpdateHolderInput().WithName("Ana").WithCustomFields(values),
			newTestCreateInstrumentInput().WithCustomFields(values),
			newTestUpdateInstrumentInput().WithCustomFields(values),
			NewCreateHolderAccountInput("BRL", "deposit").WithCustomFields(values),
		}

		for _, input := range inputs {
			assert.NotContains(t, marshalString(t, input), "customFields")
		}
	}
}

// TestCustomFieldsBuildersCopyTheMap pins that a later change to the caller's
// map does not change the payload.
func TestCustomFieldsBuildersCopyTheMap(t *testing.T) {
	values := map[string]any{"rg": "1"}
	input := newTestCreateHolderInput().WithCustomFields(values)
	values["rg"] = "2"

	assert.Equal(t, "1", input.CustomFields["rg"])
	assert.Nil(t, (*CreateHolderInput)(nil).WithCustomFields(values))
	assert.Nil(t, (*UpdateHolderInput)(nil).WithCustomFields(values))
	assert.Nil(t, (*CreateInstrumentInput)(nil).WithCustomFields(values))
	assert.Nil(t, (*UpdateInstrumentInput)(nil).WithCustomFields(values))
	assert.Nil(t, (*CreateHolderAccountInput)(nil).WithCustomFields(values))
}

// TestHolderAndInstrumentDecodeCustomFieldNumbersExactly pins the read
// invariant: a plain json.Unmarshal yields json.Number, so the vectors survive
// a round trip digit for digit.
func TestHolderAndInstrumentDecodeCustomFieldNumbersExactly(t *testing.T) {
	const fields = `"customFields":{"big":9007199254740993,"decimal":12345678901234567890.123456789,` +
		`"zero":0,"no":false,"empty":"","day":"2026-02-03","text":"01234","sci":1.5E+3}`

	holderBody := `{"id":"11111111-1111-1111-1111-111111111111","name":"Ana",` + fields +
		`,"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:05Z","deletedAt":null}`
	instrumentBody := `{"id":"11111111-1111-1111-1111-111111111111","holderId":"22222222-2222-2222-2222-222222222222",` + fields +
		`,"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:05Z","deletedAt":null}`

	want := CustomFields{
		"big":     json.Number(customFieldBigInt),
		"decimal": json.Number(customFieldBigDecimal),
		"zero":    json.Number("0"),
		"no":      false,
		"empty":   "",
		"day":     "2026-02-03",
		"text":    "01234",
		"sci":     json.Number("1.5E+3"),
	}

	var holder Holder
	require.NoError(t, json.Unmarshal([]byte(holderBody), &holder))
	assert.Equal(t, want, holder.CustomFields)
	assert.Contains(t, marshalString(t, holder), `"big":9007199254740993`)
	assert.Contains(t, marshalString(t, holder), `"decimal":12345678901234567890.123456789`)

	var instrument Instrument
	require.NoError(t, json.Unmarshal([]byte(instrumentBody), &instrument))
	assert.Equal(t, want, instrument.CustomFields)
	assert.Contains(t, marshalString(t, instrument), `"decimal":12345678901234567890.123456789`)

	t.Run("inside a list", func(t *testing.T) {
		var page ListResponse[Holder]
		require.NoError(t, json.Unmarshal([]byte(`{"items":[`+holderBody+`],"limit":10}`), &page))
		require.Len(t, page.Items, 1)
		assert.Equal(t, want, page.Items[0].CustomFields)
	})

	t.Run("inside the composite response", func(t *testing.T) {
		var resp HolderAccountResponse
		require.NoError(t, json.Unmarshal([]byte(`{"account":null,"instrument":`+instrumentBody+`}`), &resp))
		require.NotNil(t, resp.Instrument)
		assert.Equal(t, want, resp.Instrument.CustomFields)
	})
}

// TestHolderAndInstrumentDecodeCustomFieldsAbsentOrNull pins DIS07 on the read
// side and PRO08: a response without the member, with null or with {} decodes.
func TestHolderAndInstrumentDecodeCustomFieldsAbsentOrNull(t *testing.T) {
	for _, member := range []string{``, `,"customFields":null`, `,"customFields":{}`} {
		var holder Holder
		require.NoError(t, json.Unmarshal([]byte(`{"name":"Ana"`+member+`}`), &holder), member)
		assert.Empty(t, holder.CustomFields, member)

		var instrument Instrument
		require.NoError(t, json.Unmarshal([]byte(`{"holderId":"22222222-2222-2222-2222-222222222222"`+member+`}`), &instrument), member)
		assert.Empty(t, instrument.CustomFields, member)
	}

	var holder Holder

	err := json.Unmarshal([]byte(`{"customFields":"nope"}`), &holder)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "nope")

	err = json.Unmarshal([]byte(`{"customFields":[1]}`), &holder)
	require.Error(t, err)

	var instrument Instrument

	require.Error(t, json.Unmarshal([]byte(`{"customFields":true}`), &instrument))
}

// TestHolderUnmarshalKeepsOtherFieldsOnCustomFieldsDecode pins that the rest of
// the struct decodes with the member present (metadata stays float64: UseNumber
// applies to customFields only).
func TestHolderUnmarshalKeepsOtherFieldsOnCustomFieldsDecode(t *testing.T) {
	var holder Holder

	require.NoError(t, json.Unmarshal([]byte(`{"name":"Ana","metadata":{"n":1.5},"customFields":{"n":1.5},"deletedAt":null}`), &holder))

	require.NotNil(t, holder.Name)
	assert.Equal(t, "Ana", *holder.Name)
	assert.Equal(t, map[string]any{"n": 1.5}, holder.Metadata)
	assert.Equal(t, CustomFields{"n": json.Number("1.5")}, holder.CustomFields)
}

// TestCreateHolderAccountCustomFieldsWire pins that the wire of the
// composition carries customFields as the instrument-only member.
func TestCreateHolderAccountCustomFieldsWire(t *testing.T) {
	with := marshalString(t, NewCreateHolderAccountInput("BRL", "deposit").WithCustomFields(map[string]any{"ref": "abc"}))
	assert.True(t, strings.HasSuffix(with, `"metadata":null,"customFields":{"ref":"abc"}}`), with)
}
