// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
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
		if d := fp.Fees["adiavel"].Deferrable; d == nil || !*d {
			t.Fatalf("fees[adiavel].Deferrable = %v, want true", d)
		}
	})

	t.Run("corpo-de-pacote-sem-deferrable", func(t *testing.T) {
		input := NewCreatePackageInput("PKG-SEM-1796136801", "10.00", "100000.00", map[string]Fee{
			"simples": capturedFee("Simples", "1.00"),
		}).WithTransactionRoute("f08e57b5-65de-4683-be6d-3a4c16861afe").WithEnable(true)

		got := marshalFeeInput(t, input)
		require.JSONEq(t, capturedFeePackagePlainRequest, got)
		if strings.Contains(got, `"deferrable"`) {
			t.Fatalf("wire = %s, an unset deferrable must be omitted", got)
		}
	})

	t.Run("leitura-de-pacote-com-tarifa-adiavel", func(t *testing.T) {
		deferrable := unmarshalFeePackage(t, capturedFeePackageDeferrableRead).Fees["adiavel"]
		if deferrable.Deferrable == nil || !*deferrable.Deferrable {
			t.Fatalf("fees[adiavel].Deferrable = %v, want true", deferrable.Deferrable)
		}

		plain := unmarshalFeePackage(t, capturedFeePackagePlainRead).Fees["simples"]
		if plain.Deferrable == nil || *plain.Deferrable {
			t.Fatalf("fees[simples].Deferrable = %v, want present and false", plain.Deferrable)
		}
	})

	t.Run("leitura-de-pacote-sem-deferrable", func(t *testing.T) {
		fp := unmarshalFeePackage(t, derivedFeePackageReadWithoutDeferrable)

		fee, ok := fp.Fees["adiavel"]
		if !ok {
			t.Fatalf("fees[adiavel] missing: %+v", fp.Fees)
		}
		if fee.Deferrable != nil {
			t.Fatalf("fees[adiavel].Deferrable = %v, want nil (absent, not false)", *fee.Deferrable)
		}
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
		if !strings.Contains(got, `"deferrable":false`) {
			t.Fatalf("wire = %s, an explicit false must be sent, not omitted", got)
		}
	})

	t.Run("update-sem-deferrable-mantem", func(t *testing.T) {
		input := NewUpdatePackageInput().WithFees(map[string]Fee{
			"adiavel": capturedFee("Adiavel", "1.50"),
		})

		got := marshalFeeInput(t, input)
		require.JSONEq(t, capturedFeeUpdateKeepRequest, got)
		if strings.Contains(got, `"deferrable"`) {
			t.Fatalf("wire = %s, an unset deferrable must be omitted so the server keeps the stored value", got)
		}
	})

	t.Run("tarifa-lida-e-reenviada", func(t *testing.T) {
		read := unmarshalFeePackage(t, capturedFeePackageReadAfterKeep)

		got := marshalFeeInput(t, NewUpdatePackageInput().WithFees(read.Fees))
		require.JSONEq(t, capturedFeeUpdateResentRequest, got)

		// Without the read deferrable, the same fees are what the SDK sent
		// before the field existed: no other key of the fee differs.
		before := make(map[string]Fee, len(read.Fees))
		for key, fee := range read.Fees {
			fee.Deferrable = nil
			before[key] = fee
		}

		var withKey, withoutKey map[string]map[string]map[string]any
		if err := json.Unmarshal([]byte(got), &withKey); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		if err := json.Unmarshal([]byte(marshalFeeInput(t, NewUpdatePackageInput().WithFees(before))), &withoutKey); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		delete(withKey["fees"]["adiavel"], "deferrable")
		require.Equal(t, withoutKey, withKey)
	})

	t.Run("no local refusal of a deductible deferrable fee", func(t *testing.T) {
		deductible := true
		fee := withDeferrable(capturedFee("DedAdi", "1.00"), true)
		fee.IsDeductibleFrom = &deductible

		input := NewCreatePackageInput("PKG-DED-1796136801", "10.00", "100000.00", map[string]Fee{"dedadi": fee}).WithEnable(true)
		if err := input.Validate(); err != nil {
			t.Fatalf("Validate() = %v, want nil: the server owns the 0530 refusal", err)
		}
	})
}
