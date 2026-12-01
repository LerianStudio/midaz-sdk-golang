// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestBillingPackage_ReadRoundTrip proves the read model mirrors the generated
// FeeBillingPackage and that every money-adjacent field (feeAmount, pricing-tier
// unitPrice, discount-tier percentage) rides the wire as a JSON string and
// survives unchanged. The value 0.333333333333333333 is unrepresentable in
// float64 and would visibly drift through a float hop.
func TestBillingPackage_ReadRoundTrip(t *testing.T) {
	const precise = "0.333333333333333333"
	wire := `{
		"id":"pkg-1","organizationId":"org-1","ledgerId":"led-1","label":"Vol",
		"type":"volume","enable":true,
		"eventFilter":{"transactionRoute":"route-1","status":"APPROVED"},
		"pricingModel":"tiered",
		"tiers":[{"minQuantity":0,"maxQuantity":100,"unitPrice":"` + precise + `"},{"minQuantity":101,"unitPrice":"2.00"}],
		"freeQuota":10,
		"discountTiers":[{"minQuantity":1000,"discountPercentage":"` + precise + `"}],
		"countMode":"perRoute","assetCode":"BRL",
		"debitAccountAlias":"@d","creditAccountAlias":"@c",
		"feeAmount":"` + precise + `",
		"maintenanceCreditAccount":"@m",
		"accountTarget":{"segmentId":"seg-1","portfolioId":"port-1","aliases":["a1","a2"]},
		"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T00:00:00Z"
	}`

	var bp BillingPackage
	if err := json.Unmarshal([]byte(wire), &bp); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	if bp.ID != "pkg-1" || bp.Label != "Vol" || bp.Type != "volume" {
		t.Fatalf("scalar fields = %+v", bp)
	}
	if bp.FeeAmount == nil || *bp.FeeAmount != precise {
		t.Fatalf("FeeAmount = %v, want %q (no float hop)", bp.FeeAmount, precise)
	}
	if bp.Tiers == nil || len(*bp.Tiers) != 2 {
		t.Fatalf("Tiers = %+v", bp.Tiers)
	}
	if (*bp.Tiers)[0].UnitPrice != precise {
		t.Fatalf("Tiers[0].UnitPrice = %q, want %q", (*bp.Tiers)[0].UnitPrice, precise)
	}
	if (*bp.Tiers)[0].MaxQuantity == nil || *(*bp.Tiers)[0].MaxQuantity != 100 {
		t.Fatalf("Tiers[0].MaxQuantity = %v, want 100", (*bp.Tiers)[0].MaxQuantity)
	}
	if bp.DiscountTiers == nil || (*bp.DiscountTiers)[0].DiscountPercentage != precise {
		t.Fatalf("DiscountTiers[0].DiscountPercentage = %+v, want %q", bp.DiscountTiers, precise)
	}
	if bp.EventFilter == nil || bp.EventFilter.TransactionRoute != "route-1" || bp.EventFilter.Status != "APPROVED" {
		t.Fatalf("EventFilter = %+v", bp.EventFilter)
	}
	if bp.AccountTarget == nil || bp.AccountTarget.SegmentID == nil || *bp.AccountTarget.SegmentID != "seg-1" {
		t.Fatalf("AccountTarget = %+v", bp.AccountTarget)
	}
	if bp.AccountTarget.Aliases == nil || len(*bp.AccountTarget.Aliases) != 2 {
		t.Fatalf("AccountTarget.Aliases = %+v", bp.AccountTarget)
	}
}

// TestCreateBillingPackageInput_VolumeWire proves the volume create input
// serializes byte-for-byte with the server DTO: money fields as strings,
// server-owned fields (id/organizationId/timestamps) absent, and — the midaz v4
// contract rail — NO ledgerId, which the server now rejects on a closed schema.
func TestCreateBillingPackageInput_VolumeWire(t *testing.T) {
	input := NewCreateVolumeBillingPackageInput("Vol", "BRL", "@d", "@c").
		WithEventFilter("route-1", "APPROVED").
		WithPricingModel("tiered").
		WithPricingTiers(
			BillingPricingTier{MinQuantity: 0, MaxQuantity: int64Ptr(100), UnitPrice: "1.50"},
			BillingPricingTier{MinQuantity: 101, UnitPrice: "2.00"},
		).
		WithEnable(true)

	got := requireNoLedgerIDOnWire(t, input)

	for _, want := range []string{
		`"label":"Vol"`, `"type":"volume"`,
		`"assetCode":"BRL"`, `"debitAccountAlias":"@d"`, `"creditAccountAlias":"@c"`,
		`"pricingModel":"tiered"`, `"unitPrice":"1.50"`, `"unitPrice":"2.00"`,
		`"transactionRoute":"route-1"`, `"status":"APPROVED"`, `"enable":true`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("wire = %s\nmissing %s", got, want)
		}
	}
	for _, bad := range []string{`"id":`, `"organizationId":`, `"createdAt":`, `"updatedAt":`, `"deletedAt":`, `"feeAmount":`} {
		if strings.Contains(got, bad) {
			t.Fatalf("wire = %s\nmust not contain %s", got, bad)
		}
	}
}

// TestCreateBillingPackageInput_MaintenanceWire proves the maintenance create
// input carries feeAmount as a string and the account target, and — the midaz v4
// contract rail — NO ledgerId, which the server now rejects on a closed schema.
func TestCreateBillingPackageInput_MaintenanceWire(t *testing.T) {
	const precise = "0.333333333333333333"
	input := NewCreateMaintenanceBillingPackageInput("Maint", "BRL", precise, "@m").
		WithAccountTarget(BillingAccountTarget{Aliases: strSlicePtr("a1", "a2")}).
		WithEnable(false)

	got := requireNoLedgerIDOnWire(t, input)

	if !strings.Contains(got, `"type":"maintenance"`) {
		t.Fatalf("wire = %s, want maintenance type", got)
	}
	if !strings.Contains(got, `"feeAmount":"`+precise+`"`) {
		t.Fatalf("wire = %s, feeAmount must be the exact string %q (no float hop)", got, precise)
	}
	if !strings.Contains(got, `"maintenanceCreditAccount":"@m"`) {
		t.Fatalf("wire = %s, want maintenanceCreditAccount", got)
	}
	if !strings.Contains(got, `"aliases":["a1","a2"]`) {
		t.Fatalf("wire = %s, want account target aliases", got)
	}
	if !strings.Contains(got, `"enable":false`) {
		t.Fatalf("wire = %s, enable=false must be emitted (required pointer)", got)
	}
}

// TestCreateBillingPackageInput_Validate enforces the SDK trust-boundary gate:
// required common fields, valid type, and type-discriminated required fields.
func TestCreateBillingPackageInput_Validate(t *testing.T) {
	tests := []struct {
		name    string
		input   *CreateBillingPackageInput
		wantErr bool
	}{
		{"nil", nil, true},
		{"empty", &CreateBillingPackageInput{}, true},
		{
			"volume-missing-tiers",
			NewCreateVolumeBillingPackageInput("V", "BRL", "@d", "@c").
				WithEventFilter("r", "APPROVED").WithPricingModel("tiered").WithEnable(true),
			true,
		},
		{
			"volume-ok",
			NewCreateVolumeBillingPackageInput("V", "BRL", "@d", "@c").
				WithEventFilter("r", "APPROVED").WithPricingModel("tiered").
				WithPricingTiers(BillingPricingTier{MinQuantity: 0, UnitPrice: "1.00"}).WithEnable(true),
			false,
		},
		{
			"maintenance-missing-feeamount",
			NewCreateMaintenanceBillingPackageInput("M", "BRL", "", "@m").
				WithAccountTarget(BillingAccountTarget{Aliases: strSlicePtr("a")}).WithEnable(true),
			true,
		},
		{
			"maintenance-ok",
			NewCreateMaintenanceBillingPackageInput("M", "BRL", "50.00", "@m").
				WithAccountTarget(BillingAccountTarget{Aliases: strSlicePtr("a")}).WithEnable(true),
			false,
		},
		{
			"enable-required",
			NewCreateVolumeBillingPackageInput("V", "BRL", "@d", "@c").
				WithEventFilter("r", "APPROVED").WithPricingModel("tiered").
				WithPricingTiers(BillingPricingTier{MinQuantity: 0, UnitPrice: "1.00"}),
			true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.input.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() err = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// TestUpdateBillingPackageInput_Wire proves PATCH omit-unset: only set fields
// serialize, matching the server BillingPackageUpdate DTO (label/description/enable).
func TestUpdateBillingPackageInput_Wire(t *testing.T) {
	b, err := json.Marshal(NewUpdateBillingPackageInput().WithEnable(false))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	got := string(b)
	if !strings.Contains(got, `"enable":false`) {
		t.Fatalf("wire = %s, want enable:false", got)
	}
	if strings.Contains(got, "label") || strings.Contains(got, "description") {
		t.Fatalf("wire = %s, unset fields must be omitted", got)
	}
}

// TestUpdateBillingPackageInput_Validate rejects an empty PATCH and a blank label.
func TestUpdateBillingPackageInput_Validate(t *testing.T) {
	if err := NewUpdateBillingPackageInput().Validate(); err == nil {
		t.Fatal("empty PATCH must fail validation")
	}
	if err := NewUpdateBillingPackageInput().WithLabel("   ").Validate(); err == nil {
		t.Fatal("blank label must fail validation")
	}
	if err := NewUpdateBillingPackageInput().WithLabel("New").Validate(); err != nil {
		t.Fatalf("valid label update: %v", err)
	}
}

func int64Ptr(v int64) *int64 { return &v }
func strSlicePtr(s ...string) *[]string {
	clone := append([]string(nil), s...)
	return &clone
}

// The literals below are request and response bodies captured from a local
// Midaz ledger (develop, contract of 4.6.0), in compact form with the server's
// key order for responses and the SDK's key order for requests.
const (
	// POST billing-packages, maintenance with deferrable true: request body
	capturedMaintenanceDeferrableRequest = `{"label":"MANUT-ADIAVEL-1796136801","type":"maintenance","enable":true,"assetCode":"BRL","feeAmount":"2.00","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]},"deferrable":true}`
	// POST billing-packages, maintenance with deferrable true: 201 body
	capturedMaintenanceDeferrableCreated = `{"id":"01a23218-9711-75fa-ac64-30567de4d601","organizationId":"01a23218-96bf-7b94-b29a-fd709be894dd","ledgerId":"01a23218-96ca-7715-b090-e036f095d240","label":"MANUT-ADIAVEL-1796136801","type":"maintenance","enable":true,"timezone":"UTC","assetCode":"BRL","feeAmount":"2","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]},"deferrable":true,"createdAt":"2026-12-01T14:53:22Z","updatedAt":"2026-12-01T14:53:22Z"}`
	// POST billing-packages, maintenance without deferrable: request body
	capturedMaintenancePlainRequest = `{"label":"MANUT-SEM-1796136801","type":"maintenance","enable":true,"assetCode":"BRL","feeAmount":"2.00","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]}}`
	// POST billing-packages, volume without deferrable: request body
	capturedVolumePlainRequest = `{"label":"VOL-SEM-1796136801","type":"volume","enable":true,"eventFilter":{"transactionRoute":"route-1796136801","status":"APPROVED"},"pricingModel":"tiered","tiers":[{"minQuantity":0,"unitPrice":"0.10"}],"assetCode":"BRL","debitAccountAlias":"@cust-1796136801","creditAccountAlias":"@fees-1796136801"}`
	// POST billing-packages, volume with deferrable false: request body (refused with 400/0053)
	capturedVolumeDeferrableFalseRequest = `{"label":"VOL-FALSE-1796136801","type":"volume","enable":true,"eventFilter":{"transactionRoute":"route-1796136801","status":"APPROVED"},"pricingModel":"tiered","tiers":[{"minQuantity":0,"unitPrice":"0.10"}],"assetCode":"BRL","debitAccountAlias":"@cust-1796136801","creditAccountAlias":"@fees-1796136801","deferrable":false}`
	// GET billing-packages/{id}, deferrable maintenance package, 200
	capturedMaintenanceDeferrableRead = `{"id":"01a23218-9711-75fa-ac64-30567de4d601","organizationId":"01a23218-96bf-7b94-b29a-fd709be894dd","ledgerId":"01a23218-96ca-7715-b090-e036f095d240","label":"MANUT-ADIAVEL-1796136801","type":"maintenance","enable":true,"timezone":"UTC","assetCode":"BRL","feeAmount":"2","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]},"deferrable":true,"createdAt":"2026-12-01T14:53:22Z","updatedAt":"2026-12-01T14:53:22Z"}`
	// GET billing-packages/{id}, maintenance package created without deferrable, 200
	capturedMaintenancePlainRead = `{"id":"01a23218-971d-742e-9caa-40e50f641cc3","organizationId":"01a23218-96bf-7b94-b29a-fd709be894dd","ledgerId":"01a23218-96ca-7715-b090-e036f095d240","label":"MANUT-SEM-1796136801","type":"maintenance","enable":true,"timezone":"UTC","assetCode":"BRL","feeAmount":"2","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]},"deferrable":false,"createdAt":"2026-12-01T14:53:22Z","updatedAt":"2026-12-01T14:53:22Z"}`
	// GET billing-packages/{id}, volume package, 200, without the deferrable key
	capturedVolumeRead = `{"id":"01a23218-9742-79aa-b560-74edeb0dc2d3","organizationId":"01a23218-96bf-7b94-b29a-fd709be894dd","ledgerId":"01a23218-96ca-7715-b090-e036f095d240","label":"VOL-SEM-1796136801","type":"volume","enable":true,"timezone":"UTC","eventFilter":{"transactionRoute":"route-1796136801","status":"APPROVED"},"pricingModel":"tiered","tiers":[{"minQuantity":0,"unitPrice":"0.1"}],"assetCode":"BRL","debitAccountAlias":"@cust-1796136801","creditAccountAlias":"@fees-1796136801","createdAt":"2026-12-01T14:53:22Z","updatedAt":"2026-12-01T14:53:22Z"}`
)

// capturedMaintenanceInput builds the maintenance create input of the captured
// exchanges, without deferrable.
func capturedMaintenanceInput(label string) *CreateBillingPackageInput {
	return NewCreateMaintenanceBillingPackageInput(label, "BRL", "2.00", "@fees-1796136801").
		WithAccountTarget(BillingAccountTarget{Aliases: strSlicePtr("@cust-1796136801")}).
		WithEnable(true)
}

// capturedVolumeInput builds the volume create input of the captured exchanges,
// without deferrable.
func capturedVolumeInput(label string) *CreateBillingPackageInput {
	return NewCreateVolumeBillingPackageInput(label, "BRL", "@cust-1796136801", "@fees-1796136801").
		WithEventFilter("route-1796136801", "APPROVED").
		WithPricingModel("tiered").
		WithPricingTiers(BillingPricingTier{MinQuantity: 0, UnitPrice: "0.10"}).
		WithEnable(true)
}

// marshalBillingInput marshals a create input and fails the test on error.
func marshalBillingInput(t *testing.T, input *CreateBillingPackageInput) string {
	t.Helper()

	b, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	return string(b)
}

// unmarshalBillingPackage decodes a billing-package body and fails the test on error.
func unmarshalBillingPackage(t *testing.T, body string) BillingPackage {
	t.Helper()

	var bp BillingPackage
	if err := json.Unmarshal([]byte(body), &bp); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	return bp
}

// TestBillingPackage_Deferrable pins the optional deferrable field of the
// billing-package models against the captured exchanges: the key is sent only
// when the caller sets it, and the read keeps absent distinct from false.
func TestBillingPackage_Deferrable(t *testing.T) {
	t.Run("pacote-de-manutencao-adiavel-criado", func(t *testing.T) {
		input := capturedMaintenanceInput("MANUT-ADIAVEL-1796136801").WithDeferrable(true)

		require.JSONEq(t, capturedMaintenanceDeferrableRequest, marshalBillingInput(t, input))

		bp := unmarshalBillingPackage(t, capturedMaintenanceDeferrableCreated)
		if bp.Deferrable == nil || !*bp.Deferrable {
			t.Fatalf("Deferrable = %v, want true", bp.Deferrable)
		}
	})

	t.Run("corpo-de-billing-package-sem-deferrable", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			input *CreateBillingPackageInput
			want  string
		}{
			{"maintenance", capturedMaintenanceInput("MANUT-SEM-1796136801"), capturedMaintenancePlainRequest},
			{"volume", capturedVolumeInput("VOL-SEM-1796136801"), capturedVolumePlainRequest},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got := marshalBillingInput(t, tc.input)
				require.JSONEq(t, tc.want, got)
				if strings.Contains(got, `"deferrable"`) {
					t.Fatalf("wire = %s, an unset deferrable must be omitted", got)
				}
			})
		}
	})

	t.Run("leitura-de-pacote-de-manutencao", func(t *testing.T) {
		deferrable := unmarshalBillingPackage(t, capturedMaintenanceDeferrableRead)
		if deferrable.Deferrable == nil || !*deferrable.Deferrable {
			t.Fatalf("deferrable package: Deferrable = %v, want true", deferrable.Deferrable)
		}

		plain := unmarshalBillingPackage(t, capturedMaintenancePlainRead)
		if plain.Deferrable == nil || *plain.Deferrable {
			t.Fatalf("plain package: Deferrable = %v, want present and false", plain.Deferrable)
		}
	})

	t.Run("leitura-de-pacote-de-volume-sem-deferrable", func(t *testing.T) {
		bp := unmarshalBillingPackage(t, capturedVolumeRead)
		if bp.Type != BillingPackageTypeVolume {
			t.Fatalf("Type = %q, want volume", bp.Type)
		}
		if bp.Deferrable != nil {
			t.Fatalf("Deferrable = %v, want nil (absent, not false)", *bp.Deferrable)
		}
	})

	t.Run("false is sent, not omitted", func(t *testing.T) {
		input := capturedVolumeInput("VOL-FALSE-1796136801").WithDeferrable(false)

		require.JSONEq(t, capturedVolumeDeferrableFalseRequest, marshalBillingInput(t, input))
	})

	t.Run("no local refusal on a volume package", func(t *testing.T) {
		if err := capturedVolumeInput("VOL-TRUE-1796136801").WithDeferrable(true).Validate(); err != nil {
			t.Fatalf("Validate() = %v, want nil: the server owns the volume refusal", err)
		}
	})

	t.Run("WithDeferrable on a nil receiver", func(t *testing.T) {
		var input *CreateBillingPackageInput
		if got := input.WithDeferrable(true); got != nil {
			t.Fatalf("WithDeferrable on nil = %+v, want nil", got)
		}
	})
}
