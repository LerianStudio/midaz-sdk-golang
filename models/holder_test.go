package models

import (
	"encoding/json"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The field names are Midaz's /v2 holder contract; a rename on either side breaks this test.
func TestHolderFinancialFiguresWireNames(t *testing.T) {
	income := decimal.RequireFromString("12500.50")
	revenue := decimal.RequireFromString("4800000")
	assets := decimal.RequireFromString("0")

	person := NewCreateHolderInput(HolderTypeNaturalPerson, "Jane Doe", "12345678900").
		WithNaturalPerson(&NaturalPerson{MonthlyGrossIncome: &MonetaryAmount{Value: &income, Currency: "BRL", ReferenceDate: "2026-06-30"}})
	company := NewCreateHolderInput(HolderTypeLegalPerson, "Acme SA", "12345678000199").
		WithLegalPerson(&LegalPerson{
			AnnualGrossRevenue: &MonetaryAmount{Value: &revenue, Currency: "BRL", ReferenceDate: "2025-12-31"},
			TotalAssets:        &MonetaryAmount{Value: &assets, Currency: "USD", ReferenceDate: "2025-12-31"},
		})

	for _, tt := range []struct {
		input *CreateHolderInput
		want  string
	}{
		{input: person, want: `{
			"type":"NATURAL_PERSON","name":"Jane Doe","document":"12345678900",
			"naturalPerson":{"monthlyGrossIncome":{"value":"12500.50","currency":"BRL","referenceDate":"2026-06-30"}}
		}`},
		{input: company, want: `{
			"type":"LEGAL_PERSON","name":"Acme SA","document":"12345678000199",
			"legalPerson":{
				"annualGrossRevenue":{"value":"4800000","currency":"BRL","referenceDate":"2025-12-31"},
				"totalAssets":{"value":"0","currency":"USD","referenceDate":"2025-12-31"}
			}
		}`},
	} {
		require.NoError(t, tt.input.Validate())

		data, err := json.Marshal(tt.input)
		require.NoError(t, err)
		assert.JSONEq(t, tt.want, string(data))

		var holder Holder
		require.NoError(t, json.Unmarshal(data, &holder))

		sent, err := json.Marshal([]any{tt.input.NaturalPerson, tt.input.LegalPerson})
		require.NoError(t, err)
		read, err := json.Marshal([]any{holder.NaturalPerson, holder.LegalPerson})
		require.NoError(t, err)
		assert.JSONEq(t, string(sent), string(read), "a Holder read back must carry the same figures")
	}
}

func TestHolderFinancialFiguresValidation(t *testing.T) {
	dec := decimal.RequireFromString

	tests := []struct {
		name      string
		figure    MonetaryAmount
		wantField string
	}{
		{name: "well formed", figure: MonetaryAmount{Value: ptr(dec("10")), Currency: "BRL", ReferenceDate: "2026-06-30"}},
		{name: "largest bounded value", figure: MonetaryAmount{Value: ptr(dec("99999999999999999999.9999999999")), Currency: "BRL", ReferenceDate: "2026-06-30"}},
		{name: "missing value", figure: MonetaryAmount{Currency: "BRL", ReferenceDate: "2026-06-30"}, wantField: ".value"},
		{name: "negative value", figure: MonetaryAmount{Value: ptr(dec("-0.01")), Currency: "BRL", ReferenceDate: "2026-06-30"}, wantField: ".value"},
		{name: "21 integer digits", figure: MonetaryAmount{Value: ptr(decimal.New(1, 20)), Currency: "BRL", ReferenceDate: "2026-06-30"}, wantField: ".value"},
		{name: "11 fraction digits", figure: MonetaryAmount{Value: ptr(dec("1.12345678901")), Currency: "BRL", ReferenceDate: "2026-06-30"}, wantField: ".value"},
		{name: "huge exponent", figure: MonetaryAmount{Value: ptr(decimal.New(1, 1000000)), Currency: "BRL", ReferenceDate: "2026-06-30"}, wantField: ".value"},
		{name: "lowercase currency", figure: MonetaryAmount{Value: ptr(dec("10")), Currency: "brl", ReferenceDate: "2026-06-30"}, wantField: ".currency"},
		{name: "currency not in ISO 4217", figure: MonetaryAmount{Value: ptr(dec("10")), Currency: "ZZZ", ReferenceDate: "2026-06-30"}, wantField: ".currency"},
		{name: "missing currency", figure: MonetaryAmount{Value: ptr(dec("10")), ReferenceDate: "2026-06-30"}, wantField: ".currency"},
		{name: "impossible date", figure: MonetaryAmount{Value: ptr(dec("10")), Currency: "BRL", ReferenceDate: "2026-02-30"}, wantField: ".referenceDate"},
		{name: "RFC3339 date", figure: MonetaryAmount{Value: ptr(dec("10")), Currency: "BRL", ReferenceDate: "2026-06-30T00:00:00Z"}, wantField: ".referenceDate"},
	}

	paths := map[string]func(*MonetaryAmount) (*CreateHolderInput, *UpdateHolderInput){
		"naturalPerson.monthlyGrossIncome": func(f *MonetaryAmount) (*CreateHolderInput, *UpdateHolderInput) {
			np := &NaturalPerson{MonthlyGrossIncome: f}
			return NewCreateHolderInput(HolderTypeNaturalPerson, "Jane Doe", "12345678900").WithNaturalPerson(np), NewUpdateHolderInput().WithNaturalPerson(np)
		},
		"legalPerson.annualGrossRevenue": func(f *MonetaryAmount) (*CreateHolderInput, *UpdateHolderInput) {
			lp := &LegalPerson{AnnualGrossRevenue: f}
			return NewCreateHolderInput(HolderTypeLegalPerson, "Acme SA", "12345678000199").WithLegalPerson(lp), NewUpdateHolderInput().WithLegalPerson(lp)
		},
		"legalPerson.totalAssets": func(f *MonetaryAmount) (*CreateHolderInput, *UpdateHolderInput) {
			lp := &LegalPerson{TotalAssets: f}
			return NewCreateHolderInput(HolderTypeLegalPerson, "Acme SA", "12345678000199").WithLegalPerson(lp), NewUpdateHolderInput().WithLegalPerson(lp)
		},
	}

	for path, inputs := range paths {
		for _, tt := range tests {
			t.Run(path+"/"+tt.name, func(t *testing.T) {
				figure := tt.figure
				create, update := inputs(&figure)

				for _, err := range []error{create.Validate(), update.Validate()} {
					if tt.wantField == "" {
						require.NoError(t, err)
						continue
					}

					require.Error(t, err)
					assert.Contains(t, err.Error(), path+tt.wantField)
				}
			})
		}
	}
}

func TestUpdateHolderInputRemovesOneFigure(t *testing.T) {
	input := NewUpdateHolderInput().
		WithNaturalPerson(&NaturalPerson{MotherName: ptr("Maria Doe")}).
		WithNullFields("naturalPerson.monthlyGrossIncome", "legalPerson.totalAssets")
	require.NoError(t, input.Validate())

	data, err := json.Marshal(input)
	require.NoError(t, err)
	assert.JSONEq(t, `{
		"naturalPerson":{"motherName":"Maria Doe","monthlyGrossIncome":null},
		"legalPerson":{"totalAssets":null}
	}`, string(data))

	assets := decimal.RequireFromString("10")
	conflict := NewUpdateHolderInput().
		WithLegalPerson(&LegalPerson{TotalAssets: &MonetaryAmount{Value: &assets, Currency: "BRL", ReferenceDate: "2026-06-30"}}).
		WithNullField("legalPerson.totalAssets")
	require.ErrorContains(t, conflict.Validate(), "cannot be set and cleared")

	_, err = json.Marshal(conflict)
	require.ErrorContains(t, err, "cannot be set and cleared")
}

// MonetaryAmount sends the scale its decimal carries: as many fraction digits as the
// negative exponent says, none when the exponent is zero or positive.
func TestMonetaryAmountMarshalJSONKeepsDecimalScale(t *testing.T) {
	dec := decimal.RequireFromString

	tests := []struct {
		name  string
		value *decimal.Decimal
		want  string
	}{
		{name: "create-envia-zeros-a-direita", value: ptr(dec("1500.10")), want: `"1500.10"`},
		{name: "inteiro-sai-sem-casas/text", value: ptr(dec("1500")), want: `"1500"`},
		{name: "inteiro-sai-sem-casas/integer", value: ptr(decimal.NewFromInt(1500)), want: `"1500"`},
		{name: "fracao-sem-zeros-sai-igual/text", value: ptr(dec("1500.1")), want: `"1500.1"`},
		{name: "fracao-sem-zeros-sai-igual/float", value: ptr(decimal.NewFromFloat(1500.10)), want: `"1500.1"`},
		{name: "expoente-positivo-sai-como-inteiro", value: ptr(decimal.New(15, 2)), want: `"1500"`},
		{name: "expoente-positivo-sai-como-inteiro/20 digits", value: ptr(decimal.New(1, 19)), want: `"10000000000000000000"`},
		{name: "inteiro-arredondado-para-duas-casas", value: ptr(decimal.NewFromInt(1500).Round(2)), want: `"1500.00"`},
		{name: "produto-mantem-a-escala-dos-fatores", value: ptr(dec("750.05").Mul(decimal.NewFromInt(2))), want: `"1500.10"`},
		{name: "zero with two places", value: ptr(dec("0.00")), want: `"0.00"`},
		{name: "largest accepted value", value: ptr(dec("99999999999999999999.9999999999")), want: `"99999999999999999999.9999999999"`},
		{name: "nil value", value: nil, want: `null`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			amount := MonetaryAmount{Value: tt.value, Currency: "BRL", ReferenceDate: "2026-06-30"}
			want := `{"value":` + tt.want + `,"currency":"BRL","referenceDate":"2026-06-30"}`

			byValue, err := json.Marshal(amount)
			require.NoError(t, err)
			assert.Equal(t, want, string(byValue))

			byPointer, err := json.Marshal(&amount)
			require.NoError(t, err)
			assert.Equal(t, want, string(byPointer), "a pointer must marshal like the value")
		})
	}
}

func TestMonetaryAmountMarshalJSONHonorsUnquotedDecimals(t *testing.T) {
	decimal.MarshalJSONWithoutQuotes = true
	t.Cleanup(func() { decimal.MarshalJSONWithoutQuotes = false })

	amount := MonetaryAmount{Value: ptr(decimal.RequireFromString("1500.10")), Currency: "BRL", ReferenceDate: "2026-06-30"}

	data, err := json.Marshal(amount)
	require.NoError(t, err)
	//nolint:testifylint // the number's text is under test; JSONEq compares numbers by value and would accept the trimmed 1500.1.
	assert.Equal(t, `{"value":1500.10,"currency":"BRL","referenceDate":"2026-06-30"}`, string(data))
}

func TestHolderInputsSendDeclaredScale(t *testing.T) {
	dec := decimal.RequireFromString
	figure := func(value, currency string) *MonetaryAmount {
		return &MonetaryAmount{Value: ptr(dec(value)), Currency: currency, ReferenceDate: "2026-06-30"}
	}

	tests := []struct {
		name  string
		input any
		want  string
	}{
		{
			name: "create-envia-zeros-a-direita",
			input: NewCreateHolderInput(HolderTypeNaturalPerson, "Jane Doe", "12345678900").
				WithNaturalPerson(&NaturalPerson{MonthlyGrossIncome: figure("1500.10", "BRL")}),
			want: `{
				"type":"NATURAL_PERSON","name":"Jane Doe","document":"12345678900",
				"naturalPerson":{"monthlyGrossIncome":{"value":"1500.10","currency":"BRL","referenceDate":"2026-06-30"}}
			}`,
		},
		{
			name: "create-pessoa-juridica-envia-escala-de-cada-campo",
			input: NewCreateHolderInput(HolderTypeLegalPerson, "Acme SA", "12345678000199").
				WithLegalPerson(&LegalPerson{
					AnnualGrossRevenue: figure("250000.50", "BRL"),
					TotalAssets:        figure("98765.4321", "USD"),
				}),
			want: `{
				"type":"LEGAL_PERSON","name":"Acme SA","document":"12345678000199",
				"legalPerson":{
					"annualGrossRevenue":{"value":"250000.50","currency":"BRL","referenceDate":"2026-06-30"},
					"totalAssets":{"value":"98765.4321","currency":"USD","referenceDate":"2026-06-30"}
				}
			}`,
		},
		{
			name:  "update-envia-zeros-a-direita",
			input: NewUpdateHolderInput().WithNaturalPerson(&NaturalPerson{MonthlyGrossIncome: figure("2000.00", "BRL")}),
			want:  `{"naturalPerson":{"monthlyGrossIncome":{"value":"2000.00","currency":"BRL","referenceDate":"2026-06-30"}}}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.input)
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, string(data), "value MUST be a JSON string with the declared scale")
		})
	}
}

func TestHolderReadBackKeepsReceivedScale(t *testing.T) {
	response := `{
		"naturalPerson":{"monthlyGrossIncome":{"value":"1500.10","currency":"BRL","referenceDate":"2026-06-30"}},
		"legalPerson":{"totalAssets":{"value":"98765.4300","currency":"USD","referenceDate":"2025-12-31"}}
	}`

	var holder Holder
	require.NoError(t, json.Unmarshal([]byte(response), &holder))

	t.Run("valor-lido-em-memoria-nao-muda", func(t *testing.T) {
		income := holder.NaturalPerson.MonthlyGrossIncome.Value
		require.NotNil(t, income)
		assert.True(t, income.Equal(decimal.RequireFromString("1500.10")))
		assert.Equal(t, int32(-2), income.Exponent())
		assert.Equal(t, "1500.1", income.String())

		assets := holder.LegalPerson.TotalAssets.Value
		require.NotNil(t, assets)
		assert.Equal(t, int32(-4), assets.Exponent())
		assert.Equal(t, "98765.43", assets.String())
	})

	t.Run("update-com-valor-lido-preserva-o-texto", func(t *testing.T) {
		data, err := json.Marshal(NewUpdateHolderInput().WithNaturalPerson(holder.NaturalPerson))
		require.NoError(t, err)
		assert.JSONEq(t, `{"naturalPerson":{"monthlyGrossIncome":{"value":"1500.10","currency":"BRL","referenceDate":"2026-06-30"}}}`, string(data))
	})

	t.Run("holder-lido-serializa-com-a-escala-recebida", func(t *testing.T) {
		data, err := json.Marshal(holder.LegalPerson)
		require.NoError(t, err)
		assert.JSONEq(t, `{"totalAssets":{"value":"98765.4300","currency":"USD","referenceDate":"2025-12-31"}}`, string(data))
	})
}

func ptr[T any](value T) *T {
	return &value
}

func TestUpdateHolderInputClearsSoleProprietor(t *testing.T) {
	input := NewUpdateHolderInput().WithNullField("legalPerson.soleProprietor")
	require.NoError(t, input.Validate())

	data, err := json.Marshal(input)
	require.NoError(t, err)
	assert.JSONEq(t, `{"legalPerson":{"soleProprietor":null}}`, string(data))

	yes := true
	conflict := NewUpdateHolderInput().
		WithLegalPerson(&LegalPerson{SoleProprietor: &yes}).
		WithNullField("legalPerson.soleProprietor")
	require.ErrorContains(t, conflict.Validate(), "cannot be set and cleared")
}
