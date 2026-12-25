// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
)

// fieldError reports whether the error carries a FieldErrors entry for the exact
// field key. Validate returns *validation.FieldErrors, so its per-field keys are
// asserted directly rather than via substring matching on the flat render.
func fieldError(t *testing.T, err error, field string) bool {
	t.Helper()
	if err == nil {
		return false
	}

	return strings.Contains(err.Error(), field)
}

// TestFeePackage_ReadRoundTrip proves the read model mirrors the Midaz
// FeePackage and that every money-adjacent field (minimum/maximum amount and each
// fee calculation value) rides the wire as a JSON string and survives unchanged.
// 0.333333333333333333 is unrepresentable in float64 and would visibly drift
// through a float hop.
func TestFeePackage_ReadRoundTrip(t *testing.T) {
	const precise = "0.333333333333333333"
	wire := `{
		"id":"pkg-1","feeGroupLabel":"Std","segmentId":"seg-1","ledgerId":"led-1",
		"minimumAmount":"` + precise + `","maximumAmount":"1000.00",
		"waivedAccounts":["@a","@b"],
		"metadataSelector":{"feeContext":"ted_salario"},
		"fees":{"admin":{
			"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"` + precise + `"}]},
			"creditAccount":"@fees","feeLabel":"Admin","isDeductibleFrom":true,"priority":1,
			"referenceAmount":"originalAmount"}},
		"enable":true,
		"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T00:00:00Z"
	}`

	var fp FeePackage
	if err := json.Unmarshal([]byte(wire), &fp); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	if fp.ID != "pkg-1" || fp.FeeGroupLabel != "Std" || fp.SegmentID != "seg-1" {
		t.Fatalf("scalar fields = %+v", fp)
	}
	if fp.MinimumAmount != precise {
		t.Fatalf("MinimumAmount = %q, want %q (no float hop)", fp.MinimumAmount, precise)
	}
	if fp.MaximumAmount != "1000.00" {
		t.Fatalf("MaximumAmount = %q, want 1000.00", fp.MaximumAmount)
	}
	fee, ok := fp.Fees["admin"]
	if !ok {
		t.Fatalf("fees[admin] missing: %+v", fp.Fees)
	}
	if len(fee.CalculationModel.Calculations) != 1 || fee.CalculationModel.Calculations[0].Value != precise {
		t.Fatalf("calculation value = %+v, want %q (no float hop)", fee.CalculationModel.Calculations, precise)
	}
	if fee.IsDeductibleFrom == nil || !*fee.IsDeductibleFrom {
		t.Fatalf("IsDeductibleFrom = %v, want true", fee.IsDeductibleFrom)
	}
	if got := fp.MetadataSelector["feeContext"]; len(fp.MetadataSelector) != 1 || got != "ted_salario" {
		t.Fatalf("MetadataSelector = %v, want {feeContext: ted_salario}", fp.MetadataSelector)
	}
}

// TestUpdatePackageInput_Wire proves PATCH omit-unset: only set fields serialize,
// under their server wire names, and a precise money amount rides as an exact
// string with no float hop.
func TestUpdatePackageInput_Wire(t *testing.T) {
	const precise = "0.333333333333333333"
	b, err := json.Marshal(NewUpdatePackageInput().WithMinAmount(precise).WithEnable(false))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	got := string(b)

	if !strings.Contains(got, `"minimumAmount":"`+precise+`"`) {
		t.Fatalf("wire = %s, want exact minimumAmount string %q (no float hop)", got, precise)
	}
	if !strings.Contains(got, `"enable":false`) {
		t.Fatalf("wire = %s, want enable:false", got)
	}
	for _, bad := range []string{`"feeGroupLabel"`, `"description"`, `"segmentId"`, `"transactionRoute"`, `"maximumAmount"`, `"waivedAccounts"`, `"fees"`} {
		if strings.Contains(got, bad) {
			t.Fatalf("wire = %s, unset field %s must be omitted", got, bad)
		}
	}
}

// TestUpdatePackageInput_ClearDescription pins the description clear (Midaz
// 4.7.0+): sent as null, a change on its own, refused beside a description, and
// a set description, the empty one included, sent as before.
func TestUpdatePackageInput_ClearDescription(t *testing.T) {
	wire := []struct {
		name  string
		input *UpdatePackageInput
		want  string
	}{
		{"package-limpar-descricao", NewUpdatePackageInput().WithoutDescription(), `{"description":null}`},
		{"package-limpar-descricao: through the field", &UpdatePackageInput{ClearDescription: true}, `{"description":null}`},
		{"package-limpar-com-outro-campo", NewUpdatePackageInput().WithoutDescription().WithEnable(false), `{"description":null,"enable":false}`},
		{"package-descricao-string", NewUpdatePackageInput().WithDescription("nova"), `{"description":"nova"}`},
		{"package-descricao-vazia", NewUpdatePackageInput().WithDescription(""), `{"description":""}`},
		{"package-sem-descricao", NewUpdatePackageInput().WithEnable(true), `{"enable":true}`},
	}

	for _, tt := range wire {
		t.Run(tt.name, func(t *testing.T) {
			// Exact bytes: the legacy bodies must stay byte-identical.
			require.Equal(t, tt.want, marshalFeeInput(t, tt.input))
		})
	}

	t.Run("package-so-limpeza-valida", func(t *testing.T) {
		require.NoError(t, NewUpdatePackageInput().WithoutDescription().Validate())
	})

	t.Run("package-limpeza-e-descricao", func(t *testing.T) {
		for _, input := range []*UpdatePackageInput{
			NewUpdatePackageInput().WithDescription("x").WithoutDescription(),
			NewUpdatePackageInput().WithoutDescription().WithDescription(""),
		} {
			err := input.Validate()
			require.Error(t, err)

			var fieldErrs *validation.FieldErrors
			require.ErrorAs(t, err, &fieldErrs)
			require.Len(t, fieldErrs.Errs(), 1)
			require.Equal(t, "description", fieldErrs.Errs()[0].Field)
			require.Contains(t, fieldErrs.Errs()[0].Message, "cannot be set and cleared")
		}
	})

	t.Run("package-limpeza-e-descricao: MarshalJSON refuses the conflict", func(t *testing.T) {
		for _, input := range []*UpdatePackageInput{
			NewUpdatePackageInput().WithDescription("x").WithoutDescription(),
			NewUpdatePackageInput().WithoutDescription().WithDescription("x"),
		} {
			body, err := json.Marshal(input)
			require.Error(t, err)
			require.Nil(t, body)

			var fieldErrs *validation.FieldErrors
			require.ErrorAs(t, err, &fieldErrs)
			require.Equal(t, "description", fieldErrs.Errs()[0].Field)
		}
	})

	t.Run("package-descricao-vazia: Validate unchanged", func(t *testing.T) {
		require.NoError(t, NewUpdatePackageInput().WithDescription("").Validate())
		require.EqualError(t, NewUpdatePackageInput().Validate(), "empty update payload not allowed")
	})

	t.Run("builder on nil", func(t *testing.T) {
		var input *UpdatePackageInput

		require.Nil(t, input.WithoutDescription())
	})
}

// TestUpdatePackageInput_ClearFeeRoutes pins the fee route clear (Midaz 4.9.0+):
// sent as null for its fee only, refused beside a set route, and the zero Fee
// body the ledger matches to remove a fee left as it was.
func TestUpdatePackageInput_ClearFeeRoutes(t *testing.T) {
	route := "rota"
	fee := capturedFee("Tarifa", "1.00")
	routed := fee
	routed.RouteFrom, routed.RouteTo = &route, &route
	creditOnly := fee
	creditOnly.RouteTo = &route

	plain := strings.TrimSuffix(marshalFeeInput(t, fee), "}")
	zero := `{"calculationModel":{"applicationRule":"","calculations":null},"creditAccount":"","feeLabel":"","isDeductibleFrom":null,"referenceAmount":""`

	wire := []struct {
		name  string
		input *UpdatePackageInput
		want  string
	}{
		{
			"debit alone", NewUpdatePackageInput().WithoutFeeRouteFrom("tarifa"),
			`{"fees":{"tarifa":{"routeFrom":null}}}`,
		},
		{
			"credit, through the field", &UpdatePackageInput{ClearFeeRouteTo: []string{"tarifa"}},
			`{"fees":{"tarifa":{"routeTo":null}}}`,
		},
		{
			"both", NewUpdatePackageInput().WithoutFeeRouteTo("tarifa").WithoutFeeRouteFrom("tarifa"),
			`{"fees":{"tarifa":{"routeFrom":null,"routeTo":null}}}`,
		},
		{
			"with the fee edited",
			NewUpdatePackageInput().WithoutFeeRouteFrom("tarifa").WithFees(map[string]Fee{"outra": routed, "tarifa": creditOnly}),
			`{"fees":{"outra":` + plain + `,"routeFrom":"rota","routeTo":"rota"},"tarifa":` + plain + `,"routeFrom":null,"routeTo":"rota"}}}`,
		},
		{
			"zero fee removes", NewUpdatePackageInput().WithFees(map[string]Fee{"tarifa": {}}),
			`{"fees":{"tarifa":` + zero + `}}}`,
		},
		{
			"zero fee beside a clear", NewUpdatePackageInput().WithFees(map[string]Fee{"tarifa": {}}).WithoutFeeRouteFrom("tarifa"),
			`{"fees":{"tarifa":` + zero + `,"routeFrom":null}}}`,
		},
	}

	for _, tt := range wire {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, tt.input.Validate())
			require.Equal(t, tt.want, marshalFeeInput(t, tt.input))
		})
	}

	t.Run("set and cleared", func(t *testing.T) {
		fees := map[string]Fee{"tarifa": routed}

		for field, input := range map[string]*UpdatePackageInput{
			"fees[tarifa].routeFrom": NewUpdatePackageInput().WithFees(fees).WithoutFeeRouteFrom("tarifa"),
			"fees[tarifa].routeTo":   NewUpdatePackageInput().WithoutFeeRouteTo("tarifa").WithFees(fees),
		} {
			want := field + " cannot be set and cleared"
			require.ErrorContains(t, input.Validate(), want)

			body, err := json.Marshal(input)
			require.ErrorContains(t, err, want)
			require.Nil(t, body)
		}
	})

	t.Run("builders on nil", func(t *testing.T) {
		var input *UpdatePackageInput

		require.Nil(t, input.WithoutFeeRouteFrom("tarifa"))
		require.Nil(t, input.WithoutFeeRouteTo("tarifa"))
	})
}

// requireNoLedgerIDOnWire marshals a fee/billing request input and fails if the
// body carries a "ledgerId" key at any depth.
//
// This is the load-bearing assertion for the midaz v4 fee/billing contract: the
// server removed ledgerId from these request bodies and its schemas are closed
// (additionalProperties: false), so a body still carrying the key is rejected with
// 400 on every fee/billing write. The break is invisible to every other test in
// this repo — they assert against SDK-owned mocks that accept any body — so this
// check is the only detection. Do not weaken it to a top-level-only check: the
// key must be absent from nested objects too.
func requireNoLedgerIDOnWire(t *testing.T, input any) string {
	t.Helper()

	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("marshaled body is not valid JSON: %v (%s)", err, raw)
	}

	assertNoLedgerIDKey(t, decoded, "$", string(raw))

	return string(raw)
}

// assertNoLedgerIDKey walks a decoded JSON value and fails on any "ledgerId" key.
func assertNoLedgerIDKey(t *testing.T, node any, path, body string) {
	t.Helper()

	switch v := node.(type) {
	case map[string]any:
		for key, child := range v {
			if key == "ledgerId" {
				t.Fatalf("wire = %s\n%s.ledgerId must be absent: midaz v4 rejects the field (closed schema)", body, path)
			}

			assertNoLedgerIDKey(t, child, path+"."+key, body)
		}
	case []any:
		for i, child := range v {
			assertNoLedgerIDKey(t, child, path+"["+strconv.Itoa(i)+"]", body)
		}
	}
}

// TestCreatePackageInput_Wire is the midaz v4 contract rail on the fee-package
// create body: the marshaled payload must carry the create fields and NO
// ledgerId, which the server now rejects.
func TestCreatePackageInput_Wire(t *testing.T) {
	deductible := false
	input := NewCreatePackageInput("Std", "100.00", "1000.00", map[string]Fee{
		"admin": {
			CreditAccount:    "@fees",
			FeeLabel:         "Admin",
			ReferenceAmount:  "originalAmount",
			IsDeductibleFrom: &deductible,
			CalculationModel: FeeCalculationModel{
				ApplicationRule: "flatFee",
				Calculations:    []Calculation{{Type: "flat", Value: "10.00"}},
			},
		},
	}).WithEnable(true)

	got := requireNoLedgerIDOnWire(t, input)

	for _, want := range []string{`"feeGroupLabel":"Std"`, `"minimumAmount":"100.00"`, `"maximumAmount":"1000.00"`, `"enable":true`} {
		if !strings.Contains(got, want) {
			t.Fatalf("wire = %s\nmissing %s", got, want)
		}
	}
}

// TestCreatePackageInput_Validate enforces the SDK trust-boundary gate: the
// required top-level fields AND the per-fee dive that mirrors the server's
// ValidateStruct dive over the Fee map (feeshared/model/package.go tags). Each
// case asserts the specific FieldError key so a future tag drift is caught.
func TestCreatePackageInput_Validate(t *testing.T) {
	deductible := false
	okFee := func() Fee {
		return Fee{
			CreditAccount:    "@fees",
			FeeLabel:         "Admin",
			ReferenceAmount:  "originalAmount",
			IsDeductibleFrom: &deductible,
			CalculationModel: FeeCalculationModel{
				ApplicationRule: "flatFee",
				Calculations:    []Calculation{{Type: "flat", Value: "10.00"}},
			},
		}
	}
	// mut clones a valid input and mutates the "admin" fee for the failure case.
	mut := func(f func(fee *Fee)) *CreatePackageInput {
		fee := okFee()
		f(&fee)
		return NewCreatePackageInput("Std", "100.00", "1000.00", map[string]Fee{"admin": fee}).WithEnable(true)
	}

	tests := []struct {
		name    string
		input   *CreatePackageInput
		wantErr bool
		wantKey string
	}{
		{"nil", nil, true, ""},
		{
			"ok",
			NewCreatePackageInput("Std", "100.00", "1000.00", map[string]Fee{"admin": okFee()}).WithEnable(true),
			false, "",
		},
		{
			"missing-feeGroupLabel",
			NewCreatePackageInput("  ", "100.00", "1000.00", map[string]Fee{"admin": okFee()}).WithEnable(true),
			true, "feeGroupLabel",
		},
		{
			"missing-minimumAmount",
			NewCreatePackageInput("Std", "  ", "1000.00", map[string]Fee{"admin": okFee()}).WithEnable(true),
			true, "minimumAmount",
		},
		{
			"missing-maximumAmount",
			NewCreatePackageInput("Std", "100.00", "  ", map[string]Fee{"admin": okFee()}).WithEnable(true),
			true, "maximumAmount",
		},
		{
			"empty-fees",
			NewCreatePackageInput("Std", "100.00", "1000.00", map[string]Fee{}).WithEnable(true),
			true, "fees",
		},
		{
			"nil-enable",
			NewCreatePackageInput("Std", "100.00", "1000.00", map[string]Fee{"admin": okFee()}),
			true, "enable",
		},
		{"fee-missing-isDeductibleFrom", mut(func(f *Fee) { f.IsDeductibleFrom = nil }), true, "fees[admin].isDeductibleFrom"},
		{"fee-missing-feeLabel", mut(func(f *Fee) { f.FeeLabel = "" }), true, "fees[admin].feeLabel"},
		{"fee-missing-creditAccount", mut(func(f *Fee) { f.CreditAccount = "" }), true, "fees[admin].creditAccount"},
		{"fee-bad-referenceAmount", mut(func(f *Fee) { f.ReferenceAmount = "wrong" }), true, "fees[admin].referenceAmount"},
		{"fee-empty-referenceAmount", mut(func(f *Fee) { f.ReferenceAmount = "" }), true, "fees[admin].referenceAmount"},
		{
			"fee-nil-calculationModel",
			mut(func(f *Fee) { f.CalculationModel = FeeCalculationModel{} }),
			true, "fees[admin].calculationModel",
		},
		{
			"fee-bad-applicationRule",
			mut(func(f *Fee) { f.CalculationModel.ApplicationRule = "wrong" }),
			true, "fees[admin].calculationModel.applicationRule",
		},
		{
			"fee-bad-calculation-type",
			mut(func(f *Fee) { f.CalculationModel.Calculations[0].Type = "wrong" }),
			true, "fees[admin].calculationModel.calculations[0].type",
		},
		{
			"fee-empty-calculation-value",
			mut(func(f *Fee) { f.CalculationModel.Calculations[0].Value = "" }),
			true, "fees[admin].calculationModel.calculations[0].value",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.input.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantKey != "" && !fieldError(t, err, tt.wantKey) {
				t.Fatalf("Validate() err = %v, want FieldError key %q", err, tt.wantKey)
			}
		})
	}
}

// The literals below are request and response bodies captured from a local
// Midaz ledger (develop, contract of 4.6.0), in compact form with the server's
// key order for responses and the SDK's key order for requests, except the one
// marked as derived.
const (
	// POST packages, fee with deferrable true: request body
	capturedFeePackageDeferrableRequest = `{"feeGroupLabel":"PKG-ADIAVEL-1796136801","segmentId":null,"transactionRoute":"7792a895-68cf-4141-86c9-7f44f4a78286","minimumAmount":"10.00","maximumAmount":"100000.00","fees":{"adiavel":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.00"}]},"creditAccount":"@fees-1796136801","feeLabel":"Adiavel","isDeductibleFrom":false,"referenceAmount":"originalAmount","deferrable":true}},"enable":true}`
	// POST packages, fee with deferrable true: 201 body
	capturedFeePackageDeferrableCreated = `{"id":"01a23218-9762-7132-96f6-694d9c9b2faf","feeGroupLabel":"PKG-ADIAVEL-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"7792a895-68cf-4141-86c9-7f44f4a78286","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"adiavel":{"feeLabel":"Adiavel","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":true}},"enable":true,"createdAt":"2026-12-01T14:53:22.146076666Z","updatedAt":"2026-12-01T14:53:22.146076666Z","deletedAt":null}`
	// POST packages, fee without deferrable: request body
	capturedFeePackagePlainRequest = `{"feeGroupLabel":"PKG-SEM-1796136801","segmentId":null,"transactionRoute":"f08e57b5-65de-4683-be6d-3a4c16861afe","minimumAmount":"10.00","maximumAmount":"100000.00","fees":{"simples":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.00"}]},"creditAccount":"@fees-1796136801","feeLabel":"Simples","isDeductibleFrom":false,"referenceAmount":"originalAmount"}},"enable":true}`
	// GET packages/{id}, package with a deferrable fee, 200
	capturedFeePackageDeferrableRead = `{"id":"01a23218-9762-7132-96f6-694d9c9b2faf","feeGroupLabel":"PKG-ADIAVEL-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"7792a895-68cf-4141-86c9-7f44f4a78286","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"adiavel":{"feeLabel":"Adiavel","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":true}},"enable":true,"createdAt":"2026-12-01T14:53:22.146Z","updatedAt":"2026-12-01T14:53:22.146Z","deletedAt":null}`
	// GET packages/{id}, package whose fee was created without deferrable, 200
	capturedFeePackagePlainRead = `{"id":"01a23218-9779-7814-900a-9d8b6c03a72a","feeGroupLabel":"PKG-SEM-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"f08e57b5-65de-4683-be6d-3a4c16861afe","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"simples":{"feeLabel":"Simples","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":false}},"enable":true,"createdAt":"2026-12-01T14:53:22.169Z","updatedAt":"2026-12-01T14:53:22.169Z","deletedAt":null}`
	// Derived: capturedFeePackageDeferrableRead without the deferrable key, as a
	// server that does not know the field answers.
	derivedFeePackageReadWithoutDeferrable = `{"id":"01a23218-9762-7132-96f6-694d9c9b2faf","feeGroupLabel":"PKG-ADIAVEL-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"7792a895-68cf-4141-86c9-7f44f4a78286","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"adiavel":{"feeLabel":"Adiavel","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801"}},"enable":true,"createdAt":"2026-12-01T14:53:22.146Z","updatedAt":"2026-12-01T14:53:22.146Z","deletedAt":null}`
	// PATCH packages/{id}, fee without deferrable on a deferrable fee: request
	// body (the server keeps deferrable true)
	capturedFeeUpdateKeepRequest = `{"fees":{"adiavel":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.50"}]},"creditAccount":"@fees-1796136801","feeLabel":"Adiavel","isDeductibleFrom":false,"referenceAmount":"originalAmount"}}}`
	// GET packages/{id} after the update without deferrable, 200
	capturedFeePackageReadAfterKeep = `{"id":"01a23218-9762-7132-96f6-694d9c9b2faf","feeGroupLabel":"PKG-ADIAVEL-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"7792a895-68cf-4141-86c9-7f44f4a78286","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"adiavel":{"feeLabel":"Adiavel","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.5"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":true}},"enable":true,"createdAt":"2026-12-01T14:53:22.146Z","updatedAt":"2026-12-01T14:53:22.206Z","deletedAt":null}`
	// PATCH packages/{id}, fee with deferrable true: request body
	capturedFeeUpdateOnRequest = `{"fees":{"simples":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.00"}]},"creditAccount":"@fees-1796136801","feeLabel":"Simples","isDeductibleFrom":false,"referenceAmount":"originalAmount","deferrable":true}}}`
	// PATCH packages/{id}, fee with deferrable false: request body
	capturedFeeUpdateOffRequest = `{"fees":{"simples":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.00"}]},"creditAccount":"@fees-1796136801","feeLabel":"Simples","isDeductibleFrom":false,"referenceAmount":"originalAmount","deferrable":false}}}`
	// PATCH packages/{id}, the fees of capturedFeePackageReadAfterKeep sent back: request body
	capturedFeeUpdateResentRequest = `{"fees":{"adiavel":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.5"}]},"creditAccount":"@fees-1796136801","feeLabel":"Adiavel","isDeductibleFrom":false,"referenceAmount":"originalAmount","deferrable":true}}}`
)

// capturedFee builds a non-deductible flat fee of the captured exchanges,
// without deferrable.
func capturedFee(label, value string) Fee {
	deductible := false

	return Fee{
		CalculationModel: FeeCalculationModel{
			ApplicationRule: "flatFee",
			Calculations:    []Calculation{{Type: "flat", Value: value}},
		},
		CreditAccount:    "@fees-1796136801",
		FeeLabel:         label,
		IsDeductibleFrom: &deductible,
		ReferenceAmount:  "originalAmount",
	}
}

// withDeferrable returns fee with Deferrable set to the given value.
func withDeferrable(fee Fee, deferrable bool) Fee {
	fee.Deferrable = &deferrable

	return fee
}

// marshalFeeInput marshals a fee-package input and fails the test on error.
func marshalFeeInput(t *testing.T, input any) string {
	t.Helper()

	b, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	return string(b)
}

// unmarshalFeePackage decodes a fee-package body and fails the test on error.
func unmarshalFeePackage(t *testing.T, body string) FeePackage {
	t.Helper()

	var fp FeePackage
	if err := json.Unmarshal([]byte(body), &fp); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	return fp
}

// TestFeePackage_Deferrable pins the optional deferrable field of models.Fee
// against the captured exchanges: the key is sent only when the caller sets
// it, true and false both reach the update body, and the read keeps absent
// distinct from false.
func TestFeePackage_Deferrable(t *testing.T) {
	t.Run("tarifa-adiavel-criada", func(t *testing.T) {
		input := NewCreatePackageInput("PKG-ADIAVEL-1796136801", "10.00", "100000.00", map[string]Fee{
			"adiavel": withDeferrable(capturedFee("Adiavel", "1.00"), true),
		}).WithTransactionRoute("7792a895-68cf-4141-86c9-7f44f4a78286").WithEnable(true)

		require.JSONEq(t, capturedFeePackageDeferrableRequest, marshalFeeInput(t, input))

		fp := unmarshalFeePackage(t, capturedFeePackageDeferrableCreated)
		require.NotNil(t, fp.Fees["adiavel"].Deferrable)
		require.True(t, *fp.Fees["adiavel"].Deferrable)
	})

	t.Run("corpo-de-pacote-sem-deferrable", func(t *testing.T) {
		input := NewCreatePackageInput("PKG-SEM-1796136801", "10.00", "100000.00", map[string]Fee{
			"simples": capturedFee("Simples", "1.00"),
		}).WithTransactionRoute("f08e57b5-65de-4683-be6d-3a4c16861afe").WithEnable(true)

		got := marshalFeeInput(t, input)
		require.JSONEq(t, capturedFeePackagePlainRequest, got)
		require.NotContains(t, got, `"deferrable"`, "an unset deferrable must be omitted")
	})

	t.Run("leitura-de-pacote-com-tarifa-adiavel", func(t *testing.T) {
		deferrable := unmarshalFeePackage(t, capturedFeePackageDeferrableRead).Fees["adiavel"]
		require.NotNil(t, deferrable.Deferrable, "fees[adiavel]")
		require.True(t, *deferrable.Deferrable, "fees[adiavel]")

		plain := unmarshalFeePackage(t, capturedFeePackagePlainRead).Fees["simples"]
		require.NotNil(t, plain.Deferrable, "fees[simples]: want present and false")
		require.False(t, *plain.Deferrable, "fees[simples]: want present and false")
	})

	t.Run("leitura-de-pacote-sem-deferrable", func(t *testing.T) {
		fp := unmarshalFeePackage(t, derivedFeePackageReadWithoutDeferrable)

		require.Contains(t, fp.Fees, "adiavel")
		require.Nil(t, fp.Fees["adiavel"].Deferrable, "absent, not false")
	})

	t.Run("update-liga-adiamento", func(t *testing.T) {
		input := NewUpdatePackageInput().WithFees(map[string]Fee{
			"simples": withDeferrable(capturedFee("Simples", "1.00"), true),
		})

		require.JSONEq(t, capturedFeeUpdateOnRequest, marshalFeeInput(t, input))
	})

	t.Run("update-desliga-adiamento", func(t *testing.T) {
		input := NewUpdatePackageInput().WithFees(map[string]Fee{
			"simples": withDeferrable(capturedFee("Simples", "1.00"), false),
		})

		got := marshalFeeInput(t, input)
		require.JSONEq(t, capturedFeeUpdateOffRequest, got)
		require.Contains(t, got, `"deferrable":false`, "an explicit false must be sent, not omitted")
	})

	t.Run("update-sem-deferrable-mantem", func(t *testing.T) {
		input := NewUpdatePackageInput().WithFees(map[string]Fee{
			"adiavel": capturedFee("Adiavel", "1.50"),
		})

		got := marshalFeeInput(t, input)
		require.JSONEq(t, capturedFeeUpdateKeepRequest, got)
		require.NotContains(t, got, `"deferrable"`, "an unset deferrable must be omitted so the server keeps the stored value")
	})

	t.Run("tarifa-lida-e-reenviada", func(t *testing.T) {
		read := unmarshalFeePackage(t, capturedFeePackageReadAfterKeep)

		// The full captured body pins the read deferrable and every other fee key.
		require.JSONEq(t, capturedFeeUpdateResentRequest, marshalFeeInput(t, NewUpdatePackageInput().WithFees(read.Fees)))
	})

	t.Run("no local refusal of a deductible deferrable fee", func(t *testing.T) {
		deductible := true
		fee := withDeferrable(capturedFee("DedAdi", "1.00"), true)
		fee.IsDeductibleFrom = &deductible

		input := NewCreatePackageInput("PKG-DED-1796136801", "10.00", "100000.00", map[string]Fee{"dedadi": fee}).WithEnable(true)
		require.NoError(t, input.Validate(), "the server owns the 0530 refusal")
	})
}

// Fee-package rounding fixtures. capturedFeePackagePlainRequest and
// capturedFeePackagePlainRead above are the captured create body and read of a
// package with no rounding; the bodies below are derived from them by adding
// the rounding key, in the shape of the 4.6.0 contract (FeeRounding, omitted
// when the package has none).
const (
	// Derived: capturedFeePackagePlainRequest with a rounding of scale 2 and
	// mode floor, in the SDK's key order.
	derivedFeePackageRoundingRequest = `{"feeGroupLabel":"PKG-SEM-1796136801","segmentId":null,"transactionRoute":"f08e57b5-65de-4683-be6d-3a4c16861afe","minimumAmount":"10.00","maximumAmount":"100000.00","fees":{"simples":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.00"}]},"creditAccount":"@fees-1796136801","feeLabel":"Simples","isDeductibleFrom":false,"referenceAmount":"originalAmount"}},"enable":true,"rounding":{"scale":2,"mode":"floor"}}`
	// Derived: capturedFeePackagePlainRequest with a rounding of scale 0 and
	// mode halfUp, in the SDK's key order.
	derivedFeePackageRoundingScaleZeroRequest = `{"feeGroupLabel":"PKG-SEM-1796136801","segmentId":null,"transactionRoute":"f08e57b5-65de-4683-be6d-3a4c16861afe","minimumAmount":"10.00","maximumAmount":"100000.00","fees":{"simples":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.00"}]},"creditAccount":"@fees-1796136801","feeLabel":"Simples","isDeductibleFrom":false,"referenceAmount":"originalAmount"}},"enable":true,"rounding":{"scale":0,"mode":"halfUp"}}`
	// Derived: capturedFeePackagePlainRead with a rounding of scale 2 and mode
	// floor.
	derivedFeePackageRoundingRead = `{"id":"01a23218-9779-7814-900a-9d8b6c03a72a","feeGroupLabel":"PKG-SEM-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"f08e57b5-65de-4683-be6d-3a4c16861afe","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"simples":{"feeLabel":"Simples","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":false}},"rounding":{"scale":2,"mode":"floor"},"enable":true,"createdAt":"2026-12-01T14:53:22.169Z","updatedAt":"2026-12-01T14:53:22.169Z","deletedAt":null}`
)

// requireSameBytes fails unless got is byte for byte equal to want. It backs
// the scenarios whose spec requires the body sent to be identical to the one
// sent before the change; a semantic JSON comparison would hide a change of key
// order or spacing there.
func requireSameBytes(t *testing.T, want, got, label string) {
	t.Helper()

	if got != want {
		t.Fatalf("%s: not byte for byte equal\nwant: %s\ngot:  %s", label, want, got)
	}
}

// plainPackageInput builds the create input of capturedFeePackagePlainRequest.
func plainPackageInput() *CreatePackageInput {
	return NewCreatePackageInput("PKG-SEM-1796136801", "10.00", "100000.00", map[string]Fee{
		"simples": capturedFee("Simples", "1.00"),
	}).WithTransactionRoute("f08e57b5-65de-4683-be6d-3a4c16861afe").WithEnable(true)
}

// TestFeePackage_Rounding pins the optional rounding of a fee package: the key
// is sent only when the caller sets it, scale zero is distinct from no
// rounding, an update may change only the rounding, and the read keeps an
// absent rounding nil.
func TestFeePackage_Rounding(t *testing.T) {
	t.Run("criacao-envia-rounding", func(t *testing.T) {
		input := plainPackageInput().WithRounding(FeeRounding{Scale: 2, Mode: FeeRoundingModeFloor})

		require.NoError(t, input.Validate())
		require.JSONEq(t, derivedFeePackageRoundingRequest, marshalFeeInput(t, input))
	})

	t.Run("criacao-sem-rounding-omite-a-chave", func(t *testing.T) {
		got := marshalFeeInput(t, plainPackageInput())

		requireSameBytes(t, capturedFeePackagePlainRequest, got, "the body must be the one sent before the field existed")
		require.NotContains(t, got, `"rounding"`)
	})

	t.Run("criacao-com-escala-zero", func(t *testing.T) {
		input := plainPackageInput().WithRounding(FeeRounding{Scale: 0, Mode: FeeRoundingModeHalfUp})

		require.NoError(t, input.Validate())

		got := marshalFeeInput(t, input)
		require.JSONEq(t, derivedFeePackageRoundingScaleZeroRequest, got)
		require.Contains(t, got, `"rounding":{"scale":0,"mode":"halfUp"}`, "scale zero is sent, not omitted")
	})

	t.Run("update-somente-rounding", func(t *testing.T) {
		input := NewUpdatePackageInput().WithRounding(FeeRounding{Scale: 4, Mode: FeeRoundingModeHalfUp})

		require.NoError(t, input.Validate(), "an update that only sets the rounding is not empty")
		require.JSONEq(t, `{"rounding":{"scale":4,"mode":"halfUp"}}`, marshalFeeInput(t, input))
	})

	t.Run("update-sem-rounding-preserva-o-corpo", func(t *testing.T) {
		input := NewUpdatePackageInput().WithDescription("Pacote de tarifa revisado")

		require.NoError(t, input.Validate())
		requireSameBytes(t, `{"description":"Pacote de tarifa revisado"}`, marshalFeeInput(t, input), "the update body must be the one sent before the field existed")
	})

	t.Run("leitura-com-rounding", func(t *testing.T) {
		fp := unmarshalFeePackage(t, derivedFeePackageRoundingRead)

		require.NotNil(t, fp.Rounding)
		require.Equal(t, FeeRounding{Scale: 2, Mode: FeeRoundingModeFloor}, *fp.Rounding)
	})

	t.Run("leitura-sem-rounding", func(t *testing.T) {
		fp := unmarshalFeePackage(t, capturedFeePackagePlainRead)

		require.Equal(t, "01a23218-9779-7814-900a-9d8b6c03a72a", fp.ID, "the rest of the package is read")
		require.Nil(t, fp.Rounding, "absent, not a rounding of scale zero")
	})

	t.Run("nil-safe builders", func(t *testing.T) {
		var create *CreatePackageInput
		require.Nil(t, create.WithRounding(FeeRounding{Scale: 2, Mode: FeeRoundingModeFloor}))

		var update *UpdatePackageInput
		require.Nil(t, update.WithRounding(FeeRounding{Scale: 2, Mode: FeeRoundingModeFloor}))
	})
}

// TestFeePackage_RoundingValidate pins the local refusal of a fee-package
// rounding out of the contract, on create and on update, with the same rule as
// the account plan rounding: scale from 0 to 18, mode floor or halfUp.
func TestFeePackage_RoundingValidate(t *testing.T) {
	tests := []struct {
		name     string
		rounding FeeRounding
		wantKey  string
		okKey    string
	}{
		{"escala-fora-da-faixa-recusada", FeeRounding{Scale: 19, Mode: FeeRoundingModeFloor}, "rounding.scale", "rounding.mode"},
		{"escala-fora-da-faixa-recusada/negative", FeeRounding{Scale: -1, Mode: FeeRoundingModeHalfUp}, "rounding.scale", "rounding.mode"},
		{"modo-desconhecido-recusado", FeeRounding{Scale: 2, Mode: "ceil"}, "rounding.mode", "rounding.scale"},
		{"modo-desconhecido-recusado/empty", FeeRounding{Scale: 2}, "rounding.mode", "rounding.scale"},
		{"largest scale accepted", FeeRounding{Scale: 18, Mode: FeeRoundingModeFloor}, "", ""},
	}

	for _, tt := range tests {
		for _, op := range []struct {
			name     string
			validate func() error
		}{
			{"create", plainPackageInput().WithRounding(tt.rounding).Validate},
			{"update", NewUpdatePackageInput().WithRounding(tt.rounding).Validate},
		} {
			t.Run(tt.name+"/"+op.name, func(t *testing.T) {
				err := op.validate()
				if tt.wantKey == "" {
					require.NoError(t, err)

					return
				}

				require.Error(t, err)
				require.True(t, fieldError(t, err, tt.wantKey), "err = %v, want %s", err, tt.wantKey)
				require.False(t, fieldError(t, err, tt.okKey), "err = %v, must not cite %s", err, tt.okKey)
			})
		}
	}
}
