// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// piiRegex and piiSample are fixtures that must never show up in an error or a
// String().
const (
	piiRegex  = `^SECRET-REGEX-[0-9]{3}$`
	piiSample = "SECRET-SAMPLE-123"
)

// TestCreateCustomFieldDefinitionInput_Wire pins the create body (DEF01): the
// four required members, booleans always written, pattern and options only when
// set, and never an owner.
func TestCreateCustomFieldDefinitionInput_Wire(t *testing.T) {
	tests := []struct {
		name  string
		input *CreateCustomFieldDefinitionInput
		want  string
	}{
		{
			"minimal",
			NewCreateCustomFieldDefinitionInput("holder", "rg", "RG", "string"),
			`{"entity":"holder","key":"rg","label":"RG","type":"string","required":false,"sensitive":false}`,
		},
		{
			"sensitive required with pattern",
			NewCreateCustomFieldDefinitionInput("holder", "rg", "RG", "string").
				WithRequired(true).WithSensitive(true).WithPattern("^[0-9]{5}$"),
			`{"entity":"holder","key":"rg","label":"RG","type":"string","required":true,"sensitive":true,"pattern":"^[0-9]{5}$"}`,
		},
		{
			"enum with options",
			NewCreateCustomFieldDefinitionInput("instrument", "categoria", "Categoria", "enum").WithOptions("A", "B"),
			`{"entity":"instrument","key":"categoria","label":"Categoria","type":"enum","required":false,"sensitive":false,"options":["A","B"]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, tt.input.Validate())
			assert.JSONEq(t, tt.want, marshalString(t, tt.input))
			assert.NotContains(t, marshalString(t, tt.input), "owner")
		})
	}
}

func TestCreateCustomFieldDefinitionInput_Validate(t *testing.T) {
	valid := func() *CreateCustomFieldDefinitionInput {
		return NewCreateCustomFieldDefinitionInput("holder", "rg", "RG", "string")
	}

	tests := []struct {
		name    string
		mutate  func(*CreateCustomFieldDefinitionInput)
		wantErr string
	}{
		{"valid", func(*CreateCustomFieldDefinitionInput) {}, ""},
		{"no entity", func(i *CreateCustomFieldDefinitionInput) { i.Entity = "" }, "entity"},
		{"unknown entity", func(i *CreateCustomFieldDefinitionInput) { i.Entity = "account" }, "entity"},
		{"no key", func(i *CreateCustomFieldDefinitionInput) { i.Key = "" }, "key"},
		{"no label", func(i *CreateCustomFieldDefinitionInput) { i.Label = "" }, "label"},
		{"no type", func(i *CreateCustomFieldDefinitionInput) { i.Type = "" }, "type"},
		{"unknown type", func(i *CreateCustomFieldDefinitionInput) { i.Type = "decimal" }, "type"},
		{"server owned key syntax is not mirrored", func(i *CreateCustomFieldDefinitionInput) { i.Key = "1 bad key!" }, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := valid()
			tt.mutate(input)

			err := input.Validate()
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}

	var nilInput *CreateCustomFieldDefinitionInput
	require.Error(t, nilInput.Validate())
	assert.Nil(t, nilInput.WithRequired(true))
}

// TestCreateCustomFieldDefinitionInput_NoPatternEcho covers the PII rule.
func TestCreateCustomFieldDefinitionInput_NoPatternEcho(t *testing.T) {
	input := NewCreateCustomFieldDefinitionInput("account", "rg", "RG", "string").WithPattern(piiRegex)

	err := input.Validate()
	require.Error(t, err)
	assert.NotContains(t, err.Error(), piiRegex)
	assert.NotContains(t, fmt.Sprint(input), piiRegex)
	assert.NotContains(t, fmt.Sprintf("%v %+v %s", *input, input, input), "SECRET")
}

// TestUpdateCustomFieldDefinitionInput_Wire pins the PATCH body: only the set
// members, false is a value, "" and [] remove, never null (DEF03, DEF05, DEF06,
// DEF07, DEF12, PRO03).
func TestUpdateCustomFieldDefinitionInput_Wire(t *testing.T) {
	tests := []struct {
		name  string
		input *UpdateCustomFieldDefinitionInput
		want  string
	}{
		{"label", NewUpdateCustomFieldDefinitionInput(3).WithLabel("Registro Geral"),
			`{"expectedVersion":3,"label":"Registro Geral"}`},
		{"required false", NewUpdateCustomFieldDefinitionInput(1).WithRequired(false),
			`{"expectedVersion":1,"required":false}`},
		{"sensitive false", NewUpdateCustomFieldDefinitionInput(1).WithSensitive(false),
			`{"expectedVersion":1,"sensitive":false}`},
		{"sensitive true", NewUpdateCustomFieldDefinitionInput(1).WithSensitive(true),
			`{"expectedVersion":1,"sensitive":true}`},
		{"state", NewUpdateCustomFieldDefinitionInput(2).WithState(CustomFieldStateReadOnly),
			`{"expectedVersion":2,"state":"read_only"}`},
		{"pattern", NewUpdateCustomFieldDefinitionInput(2).WithPattern("^[0-9]{5}$"),
			`{"expectedVersion":2,"pattern":"^[0-9]{5}$"}`},
		{"remove pattern", NewUpdateCustomFieldDefinitionInput(2).RemovePattern(),
			`{"expectedVersion":2,"pattern":""}`},
		{"options", NewUpdateCustomFieldDefinitionInput(2).WithOptions("A"),
			`{"expectedVersion":2,"options":["A"]}`},
		{"remove options", NewUpdateCustomFieldDefinitionInput(2).RemoveOptions(),
			`{"expectedVersion":2,"options":[]}`},
		{"with options none", NewUpdateCustomFieldDefinitionInput(2).WithOptions(),
			`{"expectedVersion":2,"options":[]}`},
		{"nil pointee options", &UpdateCustomFieldDefinitionInput{ExpectedVersion: 2, Options: new([]string)},
			`{"expectedVersion":2,"options":[]}`},
		{"everything", NewUpdateCustomFieldDefinitionInput(9).WithLabel("L").WithRequired(true).
			WithSensitive(false).WithState(CustomFieldStateWritable).WithPattern("p").WithOptions("A", "B"),
			`{"expectedVersion":9,"label":"L","required":true,"sensitive":false,"state":"writable","pattern":"p","options":["A","B"]}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, tt.input.Validate())

			got := marshalString(t, tt.input)
			assert.JSONEq(t, tt.want, got)
			assert.NotContains(t, got, "null")

			byValue := marshalString(t, *tt.input)
			assert.JSONEq(t, tt.want, byValue)
		})
	}
}

func TestUpdateCustomFieldDefinitionInput_Validate(t *testing.T) {
	bad := "archived"

	tests := []struct {
		name    string
		input   *UpdateCustomFieldDefinitionInput
		wantErr string
	}{
		{"valid", NewUpdateCustomFieldDefinitionInput(1).WithLabel("x"), ""},
		{"zero version", NewUpdateCustomFieldDefinitionInput(0).WithLabel("x"), "expectedVersion"},
		{"no change", NewUpdateCustomFieldDefinitionInput(1), "empty update payload"},
		{"zero version and no change", NewUpdateCustomFieldDefinitionInput(0), "empty update payload"},
		{"bad state", &UpdateCustomFieldDefinitionInput{ExpectedVersion: 1, State: &bad}, "state"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.input.Validate()
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}

	var nilInput *UpdateCustomFieldDefinitionInput
	require.Error(t, nilInput.Validate())
	assert.Nil(t, nilInput.WithLabel("x"))
	assert.Nil(t, nilInput.RemoveOptions())
}

func TestUpdateCustomFieldDefinitionInput_NoEcho(t *testing.T) {
	input := NewUpdateCustomFieldDefinitionInput(0).WithPattern(piiRegex)
	assert.NotContains(t, fmt.Sprintf("%v %+v", input, *input), "SECRET")

	input = NewUpdateCustomFieldDefinitionInput(0).WithPattern(piiRegex).WithState("bogus")
	err := input.Validate()
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "SECRET")
}

// TestValidateCustomFieldRuleInput covers the preview (VAL03, VAL12): sample is
// always on the wire, 0, false and "" are samples.
func TestValidateCustomFieldRuleInput(t *testing.T) {
	tests := []struct {
		name  string
		input *ValidateCustomFieldRuleInput
		want  string
	}{
		{"string sample", NewValidateCustomFieldRuleInput("holder", "string", json.RawMessage(`"01234"`)).WithPattern("^[0-9]{5}$"),
			`{"entity":"holder","type":"string","required":false,"pattern":"^[0-9]{5}$","sample":"01234"}`},
		{"zero sample", NewValidateCustomFieldRuleInput("holder", "number", json.RawMessage(`0`)),
			`{"entity":"holder","type":"number","required":false,"sample":0}`},
		{"false sample", NewValidateCustomFieldRuleInput("instrument", "boolean", json.RawMessage(`false`)).WithRequired(true),
			`{"entity":"instrument","type":"boolean","required":true,"sample":false}`},
		{"empty string sample", NewValidateCustomFieldRuleInput("holder", "string", json.RawMessage(`""`)),
			`{"entity":"holder","type":"string","required":false,"sample":""}`},
		{"enum options", NewValidateCustomFieldRuleInput("holder", "enum", json.RawMessage(`"A"`)).WithOptions("A", "B"),
			`{"entity":"holder","type":"enum","required":false,"options":["A","B"],"sample":"A"}`},
		{"exact number value", NewValidateCustomFieldRuleInput("holder", "number", nil).WithSampleValue(json.Number(customFieldBigDecimal)),
			`{"entity":"holder","type":"number","required":false,"sample":` + customFieldBigDecimal + `}`},
		{"bool value", NewValidateCustomFieldRuleInput("holder", "boolean", nil).WithSampleValue(false),
			`{"entity":"holder","type":"boolean","required":false,"sample":false}`},
		{"string value", NewValidateCustomFieldRuleInput("holder", "string", nil).WithSampleValue(""),
			`{"entity":"holder","type":"string","required":false,"sample":""}`},
		{"null sample", NewValidateCustomFieldRuleInput("holder", "string", nil).WithSampleValue(nil),
			`{"entity":"holder","type":"string","required":false,"sample":null}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, tt.input.Validate())
			assert.Equal(t, tt.want, marshalString(t, tt.input))
		})
	}
}

func TestValidateCustomFieldRuleInput_Validate(t *testing.T) {
	tests := []struct {
		name    string
		input   *ValidateCustomFieldRuleInput
		wantErr string
	}{
		{"no entity", NewValidateCustomFieldRuleInput("", "string", json.RawMessage(`"a"`)), "entity"},
		{"bad entity", NewValidateCustomFieldRuleInput("x", "string", json.RawMessage(`"a"`)), "entity"},
		{"no type", NewValidateCustomFieldRuleInput("holder", "", json.RawMessage(`"a"`)), "type"},
		{"bad type", NewValidateCustomFieldRuleInput("holder", "x", json.RawMessage(`"a"`)), "type"},
		{"no sample", NewValidateCustomFieldRuleInput("holder", "string", nil), "sample"},
		{"empty sample", NewValidateCustomFieldRuleInput("holder", "string", json.RawMessage{}), "sample"},
		{"invalid json sample", NewValidateCustomFieldRuleInput("holder", "string", json.RawMessage(piiSample)), "sample"},
		{"float sample value", NewValidateCustomFieldRuleInput("holder", "number", nil).WithSampleValue(1.5), "sample"},
		{"int sample value", NewValidateCustomFieldRuleInput("holder", "number", nil).WithSampleValue(7), "sample"},
		{"bad number sample value", NewValidateCustomFieldRuleInput("holder", "number", nil).WithSampleValue(json.Number(piiSample)), "sample"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.input.Validate()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
			assert.NotContains(t, err.Error(), "SECRET")
		})
	}

	var nilInput *ValidateCustomFieldRuleInput
	require.Error(t, nilInput.Validate())
	assert.Nil(t, nilInput.WithSample(nil))
	assert.Nil(t, nilInput.WithSampleValue("x"))
	assert.Nil(t, nilInput.WithRequired(true))
	assert.Nil(t, nilInput.WithPattern("x"))
	assert.Nil(t, nilInput.WithOptions("x"))
}

// TestValidateCustomFieldRuleInput_NoEcho keeps the sample and the regex out of
// every rendering.
func TestValidateCustomFieldRuleInput_NoEcho(t *testing.T) {
	input := NewValidateCustomFieldRuleInput("holder", "string", json.RawMessage(`"`+piiSample+`"`)).WithPattern(piiRegex)

	for _, rendered := range []string{
		fmt.Sprint(input), fmt.Sprintf("%v", *input), fmt.Sprintf("%+v", input), input.String(),
	} {
		assert.NotContains(t, rendered, "SECRET")
	}
}

func TestCustomFieldRuleValidation_Decode(t *testing.T) {
	for _, matches := range []bool{true, false} {
		var out CustomFieldRuleValidation

		require.NoError(t, json.Unmarshal([]byte(fmt.Sprintf(`{"matches":%t}`, matches)), &out))
		assert.Equal(t, matches, out.Matches)
	}
}

// TestCustomFieldDefinition_Decode covers the response (DEF01, PRO04): the
// version is the expected version to send back, and sensitivityLocked absent is
// nil, not false.
func TestCustomFieldDefinition_Decode(t *testing.T) {
	var managed CustomFieldDefinition

	require.NoError(t, json.Unmarshal([]byte(`{
		"id":"d1","organizationId":"o1","entity":"holder","key":"rg","label":"RG","type":"string",
		"required":true,"sensitive":true,"pattern":"^[0-9]+$","options":["A"],"state":"read_only",
		"version":18446744073709551615,"owner":{"kind":"application","id":"plugin-x"},"sensitivityLocked":false}`), &managed))

	assert.Equal(t, "d1", managed.ID)
	assert.Equal(t, "o1", managed.OrganizationID)
	assert.Equal(t, CustomFieldEntityHolder, managed.Entity)
	assert.True(t, managed.Required)
	assert.True(t, managed.Sensitive)
	assert.Equal(t, "^[0-9]+$", managed.Pattern)
	assert.Equal(t, []string{"A"}, managed.Options)
	assert.Equal(t, CustomFieldStateReadOnly, managed.State)
	assert.Equal(t, uint64(18446744073709551615), managed.Version)
	assert.Equal(t, CustomFieldDefinitionParty{Kind: CustomFieldPartyKindApplication, ID: "plugin-x"}, managed.Owner)
	require.NotNil(t, managed.SensitivityLocked)
	assert.False(t, *managed.SensitivityLocked)

	var reader CustomFieldDefinition

	require.NoError(t, json.Unmarshal([]byte(`{"id":"d1","state":"writable","version":1}`), &reader))
	assert.Nil(t, reader.SensitivityLocked)
	assert.Empty(t, reader.Pattern)
	assert.Nil(t, reader.Options)
}

// TestCustomFieldDefinitionRevision_Decode covers AUD01.
func TestCustomFieldDefinitionRevision_Decode(t *testing.T) {
	var rev CustomFieldDefinitionRevision

	require.NoError(t, json.Unmarshal([]byte(`{
		"definitionId":"d1","version":2,"operation":"reactivated","label":"RG","required":true,"sensitive":false,
		"state":"writable","author":{"kind":"person","id":"sub-1"},"revisedAt":"2024-02-29T12:00:00Z"}`), &rev))

	assert.Equal(t, "d1", rev.DefinitionID)
	assert.Equal(t, uint64(2), rev.Version)
	assert.Equal(t, CustomFieldRevisionOperationReactivated, rev.Operation)
	assert.True(t, rev.Required)
	assert.False(t, rev.Sensitive)
	assert.Empty(t, rev.Pattern)
	assert.Equal(t, CustomFieldPartyKindPerson, rev.Author.Kind)
	assert.Equal(t, 2024, rev.RevisedAt.Year())
	assert.Equal(t, "2024-02-29T12:00:00Z", rev.RevisedAt.UTC().Format("2006-01-02T15:04:05Z07:00"))
}

// TestCustomFieldListOpts covers the list options (DIS01): the definitions list
// emits entity, limit and cursor only; the three histories emit limit and
// cursor only.
func TestCustomFieldListOpts(t *testing.T) {
	t.Run("definitions", func(t *testing.T) {
		tests := []struct {
			name    string
			opts    CustomFieldDefinitionsListOpts
			want    map[string]string
			wantErr string
		}{
			{"entity only", CustomFieldDefinitionsListOpts{Entity: "holder"}, map[string]string{"entity": "holder"}, ""},
			{"all", CustomFieldDefinitionsListOpts{Entity: "instrument", Limit: 100, Cursor: "abc"},
				map[string]string{"entity": "instrument", "limit": "100", "cursor": "abc"}, ""},
			{"no entity", CustomFieldDefinitionsListOpts{}, nil, "entity is required"},
			{"bad entity", CustomFieldDefinitionsListOpts{Entity: "account"}, nil, "entity must be"},
			{"negative limit", CustomFieldDefinitionsListOpts{Entity: "holder", Limit: -1}, nil, "limit"},
			{"limit too high", CustomFieldDefinitionsListOpts{Entity: "holder", Limit: MaxLimit + 1}, nil, "limit"},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				err := tt.opts.Validate()
				if tt.wantErr != "" {
					require.Error(t, err)
					assert.Contains(t, err.Error(), tt.wantErr)

					return
				}

				require.NoError(t, err)
				assert.Equal(t, tt.want, tt.opts.ToQueryParams())
			})
		}
	})

	histories := []struct {
		name     string
		validate func(limit int) error
		params   func(limit int, cursor string) map[string]string
	}{
		{"revisions",
			func(limit int) error { return CustomFieldDefinitionRevisionsListOpts{Limit: limit}.Validate() },
			func(limit int, cursor string) map[string]string {
				return CustomFieldDefinitionRevisionsListOpts{Limit: limit, Cursor: cursor}.ToQueryParams()
			}},
		{"value changes",
			func(limit int) error { return CustomFieldValueChangesListOpts{Limit: limit}.Validate() },
			func(limit int, cursor string) map[string]string {
				return CustomFieldValueChangesListOpts{Limit: limit, Cursor: cursor}.ToQueryParams()
			}},
	}

	for _, h := range histories {
		t.Run(h.name, func(t *testing.T) {
			assert.Empty(t, h.params(0, ""))
			assert.Equal(t, map[string]string{"limit": "5", "cursor": "c"}, h.params(5, "c"))
			require.NoError(t, h.validate(0))
			require.NoError(t, h.validate(MaxLimit))
			require.Error(t, h.validate(-1))
			assert.Error(t, h.validate(MaxLimit+1))
		})
	}
}

// TestCustomFieldBuildersCopyTheCallerSlices: changing the slice after the
// builder ran MUST NOT change the body.
func TestCustomFieldBuildersCopyTheCallerSlices(t *testing.T) {
	options := []string{"A", "B"}
	sample := json.RawMessage(`"x1"`)

	create := NewCreateCustomFieldDefinitionInput("holder", "k", "K", "enum").WithOptions(options...)
	update := NewUpdateCustomFieldDefinitionInput(1).WithOptions(options...)
	preview := NewValidateCustomFieldRuleInput("holder", "enum", nil).WithOptions(options...).WithSample(sample)

	fromConstructor := json.RawMessage(`"c1"`)
	ctor := NewValidateCustomFieldRuleInput("holder", "string", fromConstructor)

	options[0] = "Z"
	sample[1] = 'y'
	fromConstructor[1] = 'y'

	assert.Contains(t, marshalString(t, create), `"options":["A","B"]`)
	assert.JSONEq(t, `{"expectedVersion":1,"options":["A","B"]}`, marshalString(t, update))
	assert.Contains(t, marshalString(t, preview), `"options":["A","B"]`)
	assert.Contains(t, marshalString(t, preview), `"sample":"x1"`)
	assert.Contains(t, marshalString(t, ctor), `"sample":"c1"`)
	assert.Nil(t, NewValidateCustomFieldRuleInput("holder", "string", nil).Sample)
}

// TestValidateCustomFieldRuleInput_SampleSupersedesProblem: a Sample assigned on
// the exported field after a refused WithSampleValue clears the stored problem.
func TestValidateCustomFieldRuleInput_SampleSupersedesProblem(t *testing.T) {
	input := NewValidateCustomFieldRuleInput("holder", "number", nil).WithSampleValue(1.5)
	require.Error(t, input.Validate())

	input.Sample = json.RawMessage(`0`)
	require.NoError(t, input.Validate())
	assert.Contains(t, marshalString(t, input), `"sample":0`)

	input = NewValidateCustomFieldRuleInput("holder", "number", nil).WithSampleValue(1.5)
	input.Sample = json.RawMessage(`not json`)
	require.ErrorContains(t, input.Validate(), "must be valid JSON")
}
