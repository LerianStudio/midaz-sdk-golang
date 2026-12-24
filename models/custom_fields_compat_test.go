package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These tests use only API that exists without customFields. The wire literals
// were captured from the code before customFields was added, so they prove the
// bytes sent by a caller that does not set customFields did not change (DIS07).

func TestWireWithoutCustomFieldsIsUnchanged(t *testing.T) {
	holderType := HolderTypeNaturalPerson

	tests := []struct {
		name  string
		input any
		want  string
	}{
		{
			name:  "create holder",
			input: &CreateHolderInput{Type: &holderType, Name: "Ana", Document: "123"},
			want:  `{"type":"NATURAL_PERSON","name":"Ana","document":"123"}`,
		},
		{
			name:  "update holder",
			input: NewUpdateHolderInput().WithName("Ana").WithNullField("contact"),
			want:  `{"contact":null,"name":"Ana"}`,
		},
		{
			name: "create instrument",
			input: NewCreateInstrumentInput(testInstrumentLedgerID, testInstrumentAccountID).
				WithBankingDetails(&BankingDetails{}).WithMetadata(map[string]any{"k": "v"}),
			want: `{"ledgerId":"99999999-9999-9999-9999-999999999999","accountId":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","bankingDetails":{},"metadata":{"k":"v"}}`,
		},
		{
			name: "update instrument",
			input: NewUpdateInstrumentInput().WithBankingDetails(&BankingDetails{}).
				WithMetadata(map[string]any{"k": "v"}).WithNullField("relatedParties"),
			want: `{"bankingDetails":{},"metadata":{"k":"v"},"relatedParties":null}`,
		},
		{
			name:  "create holder account",
			input: NewCreateHolderAccountInput("BRL", "deposit").WithName("Main").WithMetadata(map[string]any{"k": "v"}),
			want:  `{"name":"Main","parentAccountId":null,"entityId":null,"assetCode":"BRL","portfolioId":null,"segmentId":null,"status":{"code":"","description":null},"alias":null,"type":"deposit","blocked":null,"metadata":{"k":"v"}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(tt.input)
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(got))
		})
	}
}

func TestHolderDecodeWithoutCustomFieldsIsUnchanged(t *testing.T) {
	const body = `{"id":"11111111-1111-1111-1111-111111111111","name":"Ana","document":null,` +
		`"naturalPerson":{"monthlyGrossIncome":{"value":"1500.10","currency":"BRL"}},` +
		`"metadata":{"n":1.5},"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:05Z",` +
		`"deletedAt":null,"unknown":{"a":1}}`

	var holder Holder
	require.NoError(t, json.Unmarshal([]byte(body), &holder))

	require.NotNil(t, holder.ID)
	assert.Equal(t, "11111111-1111-1111-1111-111111111111", holder.ID.String())
	require.NotNil(t, holder.Name)
	assert.Equal(t, "Ana", *holder.Name)
	assert.Nil(t, holder.Document)
	assert.Nil(t, holder.DeletedAt)
	assert.Equal(t, 2026, holder.CreatedAt.Year())
	assert.Equal(t, map[string]any{"n": 1.5}, holder.Metadata, "metadata keeps decoding numbers as float64")
	require.NotNil(t, holder.NaturalPerson)
	require.NotNil(t, holder.NaturalPerson.MonthlyGrossIncome)
	assert.Equal(t, "1500.1", holder.NaturalPerson.MonthlyGrossIncome.Value.String())
	assert.Equal(t, "BRL", holder.NaturalPerson.MonthlyGrossIncome.Currency)

	out, err := json.Marshal(holder)
	require.NoError(t, err)
	assert.JSONEq(t, `{"id":"11111111-1111-1111-1111-111111111111","name":"Ana",`+
		`"naturalPerson":{"monthlyGrossIncome":{"value":"1500.10","currency":"BRL","referenceDate":""}},`+
		`"metadata":{"n":1.5},"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:05Z","deletedAt":null}`, string(out))
}

func TestInstrumentDecodeWithoutCustomFieldsIsUnchanged(t *testing.T) {
	const body = `{"id":"11111111-1111-1111-1111-111111111111","holderId":"22222222-2222-2222-2222-222222222222",` +
		`"accountId":null,"ledgerId":null,"bankingDetails":{"branch":"0001"},"metadata":{"n":2.5},` +
		`"relatedParties":null,"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:05Z","deletedAt":null,"extra":true}`

	var instrument Instrument
	require.NoError(t, json.Unmarshal([]byte(body), &instrument))

	assert.Equal(t, "22222222-2222-2222-2222-222222222222", instrument.HolderID.String())
	assert.Nil(t, instrument.AccountID)
	assert.Nil(t, instrument.RelatedParties)
	require.NotNil(t, instrument.BankingDetails)
	assert.Equal(t, "0001", *instrument.BankingDetails.Branch)
	assert.Equal(t, map[string]any{"n": 2.5}, instrument.Metadata)
}
