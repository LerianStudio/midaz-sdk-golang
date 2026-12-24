package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testInstrumentLedgerID  = "99999999-9999-9999-9999-999999999999"
	testInstrumentAccountID = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
)

// newTestCreateInstrumentInput builds a payload carrying all four properties the
// server contract requires, which is the baseline every instrument test in this
// package varies from.
func newTestCreateInstrumentInput() *CreateInstrumentInput {
	return NewCreateInstrumentInput(testInstrumentLedgerID, testInstrumentAccountID).
		WithBankingDetails(&BankingDetails{}).
		WithMetadata(map[string]any{"k": "v"})
}

// TestCreateInstrumentInputValidate pins the create contract's four required
// properties, one missing property per case.
func TestCreateInstrumentInputValidate(t *testing.T) {
	tests := []struct {
		name    string
		input   *CreateInstrumentInput
		wantErr string
	}{
		{name: "nil", input: nil, wantErr: "input cannot be nil"},
		{
			name:    "ledger required",
			input:   NewCreateInstrumentInput("", testInstrumentAccountID).WithBankingDetails(&BankingDetails{}).WithMetadata(map[string]any{}),
			wantErr: "ledgerId is required",
		},
		{
			name:    "account required",
			input:   NewCreateInstrumentInput(testInstrumentLedgerID, "").WithBankingDetails(&BankingDetails{}).WithMetadata(map[string]any{}),
			wantErr: "accountId is required",
		},
		{
			name:    "ledger must be a uuid",
			input:   NewCreateInstrumentInput("not-a-uuid", testInstrumentAccountID).WithBankingDetails(&BankingDetails{}).WithMetadata(map[string]any{}),
			wantErr: "ledgerId must be a UUID",
		},
		{
			name:    "account must be a uuid",
			input:   NewCreateInstrumentInput(testInstrumentLedgerID, "not-a-uuid").WithBankingDetails(&BankingDetails{}).WithMetadata(map[string]any{}),
			wantErr: "accountId must be a UUID",
		},
		{
			name:    "banking details required",
			input:   NewCreateInstrumentInput(testInstrumentLedgerID, testInstrumentAccountID).WithMetadata(map[string]any{}),
			wantErr: "bankingDetails is required",
		},
		{
			name:    "metadata required",
			input:   NewCreateInstrumentInput(testInstrumentLedgerID, testInstrumentAccountID).WithBankingDetails(&BankingDetails{}),
			wantErr: "metadata is required",
		},
		{name: "valid", input: newTestCreateInstrumentInput(), wantErr: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.input.Validate()
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}

			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

// TestCreateInstrumentInputMarshalsOnlyContractFields is the anti-regression
// guard on the wire body: the endpoint declares additionalProperties: false, so
// a convenience field added here is not ignored — it fails the request. The
// required four are always emitted; the optional two are omitted when unset.
func TestCreateInstrumentInputMarshalsOnlyContractFields(t *testing.T) {
	data, err := json.Marshal(newTestCreateInstrumentInput())
	require.NoError(t, err)

	assert.JSONEq(t, `{
		"ledgerId":"`+testInstrumentLedgerID+`",
		"accountId":"`+testInstrumentAccountID+`",
		"bankingDetails":{},
		"metadata":{"k":"v"}
	}`, string(data))

	var emitted map[string]any
	require.NoError(t, json.Unmarshal(data, &emitted))

	for _, phantom := range []string{"type", "document"} {
		assert.NotContains(t, emitted, phantom,
			"the create endpoint has no slot for %q; emitting it fails the whole request", phantom)
	}
}

func TestCreateInstrumentInputBuildersNilSafe(t *testing.T) {
	var input *CreateInstrumentInput
	require.Nil(t, input.WithMetadata(map[string]any{"k": "v"}))
	require.Nil(t, input.WithBankingDetails(&BankingDetails{}))
	require.Nil(t, input.WithRegulatoryFields(&RegulatoryFields{}))
	require.Nil(t, input.WithRelatedParties(nil))
}

// newTestUpdateInstrumentInput builds a PATCH body with bankingDetails and
// metadata, the pair most update tests start from.
func newTestUpdateInstrumentInput() *UpdateInstrumentInput {
	return NewUpdateInstrumentInput().
		WithBankingDetails(&BankingDetails{}).
		WithMetadata(map[string]any{"k": "v"})
}

// TestUpdateInstrumentInputMarshalsOnlyContractFields is the anti-regression
// guard on the PATCH body. The endpoint declares additionalProperties: false,
// so an extra property fails the whole request; a property that is not set
// stays out.
func TestUpdateInstrumentInputMarshalsOnlyContractFields(t *testing.T) {
	data, err := json.Marshal(newTestUpdateInstrumentInput())
	require.NoError(t, err)

	assert.JSONEq(t, `{"bankingDetails":{},"metadata":{"k":"v"}}`, string(data))

	var emitted map[string]any
	require.NoError(t, json.Unmarshal(data, &emitted))

	assert.NotContains(t, emitted, "document",
		"the update endpoint has no document slot; emitting it fails the whole request")
	assert.NotContains(t, emitted, "regulatoryFields")
	assert.NotContains(t, emitted, "relatedParties")
}

// TestUpdateInstrumentInputAcceptsPartialBodies pins the PATCH contract: no
// property is required, so a body with one property is valid and reaches the
// wire with that property alone. An absent property MUST NOT be sent as null:
// the server clears bankingDetails on a null.
func TestUpdateInstrumentInputAcceptsPartialBodies(t *testing.T) {
	tests := []struct {
		name     string
		input    *UpdateInstrumentInput
		wantWire string
	}{
		{
			name:     "metadata alone",
			input:    NewUpdateInstrumentInput().WithMetadata(map[string]any{"k": "v"}),
			wantWire: `{"metadata":{"k":"v"}}`,
		},
		{
			name:     "banking details alone",
			input:    NewUpdateInstrumentInput().WithBankingDetails(&BankingDetails{}),
			wantWire: `{"bankingDetails":{}}`,
		},
		{
			name:     "regulatory fields alone",
			input:    NewUpdateInstrumentInput().WithRegulatoryFields(&RegulatoryFields{}),
			wantWire: `{"regulatoryFields":{}}`,
		},
		{
			name:     "custom fields alone",
			input:    NewUpdateInstrumentInput().WithCustomFields(map[string]any{"channel": "app"}),
			wantWire: `{"customFields":{"channel":"app"}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, tt.input.Validate())

			data, err := json.Marshal(tt.input)
			require.NoError(t, err)
			assert.JSONEq(t, tt.wantWire, string(data))
		})
	}

	t.Run("banking details and metadata together", func(t *testing.T) {
		require.NoError(t, newTestUpdateInstrumentInput().Validate())
	})

	t.Run("a null field alone", func(t *testing.T) {
		input := NewUpdateInstrumentInput().WithNullField("regulatoryFields")
		require.NoError(t, input.Validate())

		data, err := json.Marshal(input)
		require.NoError(t, err)
		assert.JSONEq(t, `{"regulatoryFields":null}`, string(data))
	})

	t.Run("an empty body is still refused", func(t *testing.T) {
		require.ErrorContains(t, NewUpdateInstrumentInput().Validate(), "empty update payload not allowed")
	})

	t.Run("metadata is still validated when present", func(t *testing.T) {
		nested := map[string]any{"k": map[string]any{"nested": "v"}}
		require.ErrorContains(t, NewUpdateInstrumentInput().WithMetadata(nested).Validate(), "metadata invalid")
	})
}

// TestUpdateInstrumentInputValueMarshalOmitsUnsetProperties covers the caller
// who marshals the struct by value: the pointer-receiver MarshalJSON does not
// run there, so the struct tags alone MUST keep an unset property off the wire.
// The server clears bankingDetails on a null.
func TestUpdateInstrumentInputValueMarshalOmitsUnsetProperties(t *testing.T) {
	input := NewUpdateInstrumentInput().WithCustomFields(map[string]any{"channel": "app"})

	data, err := json.Marshal(*input)
	require.NoError(t, err)
	assert.JSONEq(t, `{"customFields":{"channel":"app"}}`, string(data))
}

// TestUpdateInstrumentInputNullFields covers RFC 7396 field-clearing: only
// regulatoryFields and relatedParties can be cleared through NullFields, and a
// caller clearing bankingDetails or metadata is told so rather than being
// handed the generic unsupported-field message.
func TestUpdateInstrumentInputNullFields(t *testing.T) {
	clearable := []string{"regulatoryFields", "relatedParties"}
	for _, field := range clearable {
		t.Run("clears "+field, func(t *testing.T) {
			input := newTestUpdateInstrumentInput().WithNullField(field)
			require.NoError(t, input.Validate())

			data, err := json.Marshal(input)
			require.NoError(t, err)
			assert.Contains(t, string(data), `"`+field+`":null`)
		})
	}

	for _, field := range []string{"metadata", "bankingDetails"} {
		t.Run("refuses to clear "+field, func(t *testing.T) {
			// Set on a fresh payload so the set-and-cleared conflict is not what
			// refuses it: this must fail on the clear rule alone.
			input := NewUpdateInstrumentInput().WithNullField(field)
			require.ErrorContains(t, input.Validate(), "cannot be cleared through NullFields")

			// MarshalJSON refuses too, so a caller skipping Validate cannot put
			// a null on either property.
			_, err := json.Marshal(input)
			require.ErrorContains(t, err, "unsupported null field")
		})
	}

	t.Run("refuses a property the contract does not have", func(t *testing.T) {
		input := newTestUpdateInstrumentInput().WithNullField("document")
		require.ErrorContains(t, input.Validate(), `unsupported null field "document"`)
	})

	t.Run("refuses set and cleared in the same request", func(t *testing.T) {
		input := newTestUpdateInstrumentInput().
			WithRegulatoryFields(&RegulatoryFields{}).
			WithNullField("regulatoryFields")
		require.ErrorContains(t, input.Validate(), "cannot be set and cleared in the same request")
	})
}

func TestUpdateInstrumentInputEmptyPayloadRejected(t *testing.T) {
	require.ErrorContains(t, NewUpdateInstrumentInput().Validate(), "empty update payload")
}

func TestUpdateInstrumentInputNilPtrMarshalsNull(t *testing.T) {
	var input *UpdateInstrumentInput
	data, err := json.Marshal(input)
	require.NoError(t, err)
	assert.JSONEq(t, `null`, string(data))
}

func TestUpdateInstrumentInputNilSafe(t *testing.T) {
	var input *UpdateInstrumentInput
	require.Error(t, input.Validate())
	require.Nil(t, input.WithMetadata(map[string]any{"k": "v"}))
}

func TestInstrumentUnmarshalUsesSharedTypes(t *testing.T) {
	raw := `{
		"id":"11111111-1111-1111-1111-111111111111",
		"holderId":"22222222-2222-2222-2222-222222222222",
		"type":"CHECKING",
		"document":"DOC-1",
		"bankingDetails":{"iban":"BR123"},
		"regulatoryFields":{"participantDocument":"PD-1"},
		"relatedParties":[{"document":"D","name":"N","role":"PRIMARY_HOLDER","startDate":"2026-01-01"}],
		"createdAt":"2026-01-01T00:00:00Z",
		"updatedAt":"2026-01-01T00:00:00Z",
		"deletedAt":null
	}`

	var instrument Instrument
	require.NoError(t, json.Unmarshal([]byte(raw), &instrument))

	require.NotNil(t, instrument.Type)
	assert.Equal(t, "CHECKING", *instrument.Type)
	require.NotNil(t, instrument.BankingDetails)
	require.NotNil(t, instrument.BankingDetails.IBAN)
	assert.Equal(t, "BR123", *instrument.BankingDetails.IBAN)
	require.NotNil(t, instrument.RegulatoryFields)
	require.NotNil(t, instrument.RelatedParties)
	require.Len(t, *instrument.RelatedParties, 1)
	assert.Nil(t, instrument.DeletedAt)
}

// TestInstrumentsListOptsToQueryParams pins the query map the instruments opts
// render. Each new filter appears only when set and is rendered as written; with
// none of them set the map is exactly the one rendered before they existed.
func TestInstrumentsListOptsToQueryParams(t *testing.T) {
	// Cursor renders via CursorQueryParams. Dates are NOT exercised here: this is a
	// NoDates endpoint (see TestHoldersInstrumentsListOpts_RejectDates), so a valid
	// opts never carries StartDate/EndDate.
	base := CursorListOpts{Cursor: "c-1"}

	tests := []struct {
		name    string
		filters InstrumentFilters
		want    map[string]string
	}{
		{
			name:    "instr-filtros-ausentes-preservado: existing filters only",
			filters: InstrumentFilters{Document: "DOC-1", IncludeDeleted: true},
			want:    map[string]string{"cursor": "c-1", "document": "DOC-1", "include_deleted": "true"},
		},
		{
			// Type is deprecated and refused by Validate; the renderer never emits it.
			name:    "type is never rendered",
			filters: InstrumentFilters{Type: "CHECKING", IncludeDeleted: true},
			want:    map[string]string{"cursor": "c-1", "include_deleted": "true"},
		},
		{
			name:    "banking details account",
			filters: InstrumentFilters{BankingDetailsAccount: "111111"},
			want:    map[string]string{"cursor": "c-1", "banking_details_account": "111111"},
		},
		{
			name:    "banking details branch keeps leading zeros",
			filters: InstrumentFilters{BankingDetailsBranch: "0002"},
			want:    map[string]string{"cursor": "c-1", "banking_details_branch": "0002"},
		},
		{
			name:    "banking details IBAN",
			filters: InstrumentFilters{BankingDetailsIBAN: "BR1800360305000010009795493C1"},
			want:    map[string]string{"cursor": "c-1", "banking_details_iban": "BR1800360305000010009795493C1"},
		},
		{
			name:    "regulatory participant document",
			filters: InstrumentFilters{RegulatoryFieldsParticipantDocument: "22222222000122"},
			want:    map[string]string{"cursor": "c-1", "regulatory_fields_participant_document": "22222222000122"},
		},
		{
			name:    "related party document keeps its formatting",
			filters: InstrumentFilters{RelatedPartyDocument: "913.150.260-15"},
			want:    map[string]string{"cursor": "c-1", "related_party_document": "913.150.260-15"},
		},
		{
			name:    "related party role",
			filters: InstrumentFilters{RelatedPartyRole: RelatedPartyRoleLegalRepresentative},
			want:    map[string]string{"cursor": "c-1", "related_party_role": "LEGAL_REPRESENTATIVE"},
		},
		{
			name: "all filters together",
			filters: InstrumentFilters{
				Document: "DOC-1", IncludeDeleted: true,
				BankingDetailsAccount: "111111", BankingDetailsBranch: "0002", BankingDetailsIBAN: "BR18",
				RegulatoryFieldsParticipantDocument: "22222222000122",
				RelatedPartyDocument:                "91315026015",
				RelatedPartyRole:                    RelatedPartyRolePrimaryHolder,
			},
			want: map[string]string{
				"cursor": "c-1", "document": "DOC-1", "include_deleted": "true",
				"banking_details_account": "111111", "banking_details_branch": "0002", "banking_details_iban": "BR18",
				"regulatory_fields_participant_document": "22222222000122",
				"related_party_document":                 "91315026015",
				"related_party_role":                     "PRIMARY_HOLDER",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, InstrumentsListOpts{CursorListOpts: base, Filters: tt.filters}.ToQueryParams())
		})
	}
}
