// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// The literals below are response bodies captured from a local Midaz ledger
// (develop, contract of 4.6.0), copied in compact form with the server's key
// order.

// capturedFeeChargePaid is the 201 body of a charge of one EXTRATO unit with a
// description, on an account with a plan and balance: one charged item and one
// fee transaction.
const capturedFeeChargePaid = `{"id":"f8d8977c-0a30-50ba-84c7-81b06522a8fa","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountPlanId":"01a22e8a-5d16-750e-aae9-da07e0c7b89e","accountPlanVersion":1,"description":"Tarifas de servico de novembro","items":[{"serviceCode":"EXTRATO","feeKey":"extrato","outcome":"charged","unit":1,"freeQuota":0,"amount":"3","status":"APPROVED"}],"totalAmount":"3","assetCode":"BRL","feeTransactionIds":["01a22e8a-5db7-7462-a6f1-bf2b178332d9"],"status":"APPROVED","period":"2026-11","createdAt":"2026-11-30T22:19:09.613Z"}`

// capturedFeeChargeQuota is the 201 body of a charge of two TALAO units on a
// fee with a free quota of 1: one quota item and one charged item.
const capturedFeeChargeQuota = `{"id":"3dba98f1-0293-56d5-9cbd-950b0c32fce6","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountPlanId":"01a22e8a-5d16-750e-aae9-da07e0c7b89e","accountPlanVersion":1,"items":[{"serviceCode":"TALAO","feeKey":"talao","outcome":"quota","unit":1,"freeQuota":1,"amount":"0","status":"APPROVED"},{"serviceCode":"TALAO","feeKey":"talao","outcome":"charged","unit":2,"freeQuota":1,"amount":"2","status":"APPROVED"}],"totalAmount":"2","assetCode":"BRL","feeTransactionIds":["01a22e8a-5e1f-75df-a182-661ed5073b00"],"status":"APPROVED","period":"2026-11","createdAt":"2026-11-30T22:19:09.715Z"}`

// capturedFeeChargeWithMetadata is the 201 body of a charge sent with metadata.
const capturedFeeChargeWithMetadata = `{"id":"b703af7f-434a-5334-9a04-0ea955959aa3","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountPlanId":"01a22e8a-5d16-750e-aae9-da07e0c7b89e","accountPlanVersion":1,"metadata":{"canal":"app"},"items":[{"serviceCode":"EXTRATO","feeKey":"extrato","outcome":"charged","unit":2,"freeQuota":0,"amount":"3","status":"APPROVED"}],"totalAmount":"3","assetCode":"BRL","feeTransactionIds":["01a22e8a-5e57-759d-96ca-2ac29f9d038c"],"status":"APPROVED","period":"2026-11","createdAt":"2026-11-30T22:19:09.768Z"}`

// capturedFeeChargeDeferred is the 201 body of a charge of a deferrable fee on
// an account holding nothing: the whole fee became a fee debt, so the charge is
// DEFERRED and posted no fee transaction.
const capturedFeeChargeDeferred = `{"id":"3d8933f6-af56-5aa2-9843-d36f6bf02f49","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c4b-78c3-b1ac-95c6d6647de2","accountPlanId":"01a22e8a-5d16-750e-aae9-da07e0c7b89e","accountPlanVersion":1,"items":[{"serviceCode":"SEGUNDA_VIA","feeKey":"segundaVia","outcome":"charged","unit":1,"freeQuota":0,"amount":"5","status":"DEFERRED"}],"totalAmount":"5","assetCode":"BRL","feeTransactionIds":[],"status":"DEFERRED","period":"2026-11","createdAt":"2026-11-30T22:19:09.823Z"}`

// capturedFeeChargeWithoutPlan is the 201 body of a charge on an account
// without a plan: accountPlanId is null and the item is not covered.
const capturedFeeChargeWithoutPlan = `{"id":"846b948d-6481-538f-824f-ec02c9d206c3","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c64-7798-bfd5-5feeac818c22","accountPlanId":null,"accountPlanVersion":0,"items":[{"serviceCode":"EXTRATO","feeKey":"","outcome":"not_covered","unit":0,"freeQuota":0,"amount":"0","status":"APPROVED"}],"totalAmount":"0","assetCode":"BRL","feeTransactionIds":[],"status":"APPROVED","period":"2026-11","createdAt":"2026-11-30T22:19:09.887Z"}`

// capturedFeeChargeCanceled is the 200 body of a read of the paid charge after
// it was canceled: it carries canceledAt.
const capturedFeeChargeCanceled = `{"id":"f8d8977c-0a30-50ba-84c7-81b06522a8fa","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountPlanId":"01a22e8a-5d16-750e-aae9-da07e0c7b89e","accountPlanVersion":1,"description":"Tarifas de servico de novembro","items":[{"serviceCode":"EXTRATO","feeKey":"extrato","outcome":"charged","unit":1,"freeQuota":0,"amount":"3","status":"APPROVED"}],"totalAmount":"3","assetCode":"BRL","feeTransactionIds":["01a22e8a-5db7-7462-a6f1-bf2b178332d9"],"status":"APPROVED","period":"2026-11","createdAt":"2026-11-30T22:19:09.613Z","canceledAt":"2026-11-30T22:19:09.981Z"}`

func TestFeeCharge_DecodesCaptured(t *testing.T) {
	t.Run("cobranca-paga", func(t *testing.T) {
		charge := decodeCaptured[FeeCharge](t, capturedFeeChargePaid)

		assert.Equal(t, FeeCharge{
			ID:                 "f8d8977c-0a30-50ba-84c7-81b06522a8fa",
			OrganizationID:     "01a22e8a-5bdf-7f09-ba81-3805d490fe3c",
			LedgerID:           "01a22e8a-5bed-7103-84d4-e2ef6e701c11",
			AccountID:          "01a22e8a-5c2e-73fc-9eaf-ef50595c4110",
			AccountPlanID:      "01a22e8a-5d16-750e-aae9-da07e0c7b89e",
			AccountPlanVersion: 1,
			Description:        "Tarifas de servico de novembro",
			Items: []FeeChargeItem{{
				ServiceCode: "EXTRATO",
				FeeKey:      "extrato",
				Outcome:     FeeChargeItemOutcomeCharged,
				Unit:        1,
				FreeQuota:   0,
				Amount:      "3",
				Status:      FeeChargeStatusApproved,
			}},
			TotalAmount:       "3",
			AssetCode:         "BRL",
			FeeTransactionIDs: []string{"01a22e8a-5db7-7462-a6f1-bf2b178332d9"},
			Status:            FeeChargeStatusApproved,
			Period:            "2026-11",
			CreatedAt:         mustTime(t, "2026-11-30T22:19:09.613Z"),
		}, charge)
	})

	t.Run("item-quota", func(t *testing.T) {
		charge := decodeCaptured[FeeCharge](t, capturedFeeChargeQuota)

		require.Len(t, charge.Items, 2)
		assert.Equal(t, FeeChargeItem{
			ServiceCode: "TALAO",
			FeeKey:      "talao",
			Outcome:     FeeChargeItemOutcomeQuota,
			Unit:        1,
			FreeQuota:   1,
			Amount:      "0",
			Status:      FeeChargeStatusApproved,
		}, charge.Items[0])
		assert.Equal(t, FeeChargeItemOutcomeCharged, charge.Items[1].Outcome)
		assert.Equal(t, 2, charge.Items[1].Unit)
		assert.Equal(t, "2", charge.Items[1].Amount)
		assert.Equal(t, "2", charge.TotalAmount)
		assert.Empty(t, charge.Description, "a missing description key decodes as empty")
		assert.Nil(t, charge.Metadata, "a missing metadata key decodes as nil")
	})

	t.Run("metadata-devolvida", func(t *testing.T) {
		charge := decodeCaptured[FeeCharge](t, capturedFeeChargeWithMetadata)

		assert.Equal(t, map[string]any{"canal": "app"}, charge.Metadata)
	})

	t.Run("cobranca-sem-transacao", func(t *testing.T) {
		charge := decodeCaptured[FeeCharge](t, capturedFeeChargeDeferred)

		assert.NotNil(t, charge.FeeTransactionIDs)
		assert.Empty(t, charge.FeeTransactionIDs)
		assert.Equal(t, FeeChargeStatusDeferred, charge.Status)
		require.Len(t, charge.Items, 1)
		assert.Equal(t, FeeChargeStatusDeferred, charge.Items[0].Status)
		assert.Equal(t, FeeChargeItemOutcomeCharged, charge.Items[0].Outcome)
		assert.Equal(t, "5", charge.TotalAmount)
	})

	t.Run("conta-sem-plano", func(t *testing.T) {
		charge := decodeCaptured[FeeCharge](t, capturedFeeChargeWithoutPlan)

		assert.Empty(t, charge.AccountPlanID, "a null accountPlanId decodes as empty")
		assert.Equal(t, 0, charge.AccountPlanVersion)
		assert.Equal(t, "0", charge.TotalAmount)
		assert.Empty(t, charge.FeeTransactionIDs)
		assert.Equal(t, FeeChargeStatusApproved, charge.Status)
		assert.Equal(t, []FeeChargeItem{{
			ServiceCode: "EXTRATO",
			Outcome:     FeeChargeItemOutcomeNotCovered,
			Amount:      "0",
			Status:      FeeChargeStatusApproved,
		}}, charge.Items)
	})

	t.Run("cobranca-cancelada-traz-a-data", func(t *testing.T) {
		charge := decodeCaptured[FeeCharge](t, capturedFeeChargeCanceled)

		require.NotNil(t, charge.CanceledAt)
		assert.Equal(t, mustTime(t, "2026-11-30T22:19:09.981Z"), *charge.CanceledAt)
		assert.Equal(t, mustTime(t, "2026-11-30T22:19:09.613Z"), charge.CreatedAt)
	})

	t.Run("cobranca-ativa-sem-data-de-cancelamento", func(t *testing.T) {
		charge := decodeCaptured[FeeCharge](t, capturedFeeChargePaid)

		assert.Nil(t, charge.CanceledAt, "a missing canceledAt key is absent, not a zero time")
	})
}

func TestFeeCharge_DecodesUnknownStatusAndOutcome(t *testing.T) {
	charge := decodeCaptured[FeeCharge](t,
		`{"status":"HELD","items":[{"outcome":"waived","status":"HELD"}]}`)

	assert.Equal(t, FeeChargeStatus("HELD"), charge.Status)
	require.Len(t, charge.Items, 1)
	assert.Equal(t, FeeChargeItemOutcome("waived"), charge.Items[0].Outcome)
	assert.Equal(t, FeeChargeStatus("HELD"), charge.Items[0].Status)
}

func TestChargeServiceFeesInput_Validate(t *testing.T) {
	tooMany := make([]string, maxFeeChargeServiceCodes+1)
	for i := range tooMany {
		tooMany[i] = "EXTRATO"
	}

	// input-de-cobranca-invalido-recusado
	tests := []struct {
		name      string
		input     *ChargeServiceFeesInput
		wantField string
	}{
		{"no service codes", NewChargeServiceFeesInput(), "serviceCodes"},
		{"empty service codes", &ChargeServiceFeesInput{ServiceCodes: []string{}}, "serviceCodes"},
		{"101 service codes", NewChargeServiceFeesInput(tooMany...), "serviceCodes"},
		{"description of 257 characters", NewChargeServiceFeesInput("EXTRATO").WithDescription(strings.Repeat("a", 257)), "description"},
		{"description of 257 multibyte characters", NewChargeServiceFeesInput("EXTRATO").WithDescription(strings.Repeat("ç", 257)), "description"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.input.Validate()
			require.Error(t, err)
			assert.Equal(t, []string{tt.wantField}, accountPlanFieldErrors(t, err))
		})
	}
}

func TestChargeServiceFeesInput_ValidateRejectsNil(t *testing.T) {
	var input *ChargeServiceFeesInput

	require.EqualError(t, input.Validate(), "input cannot be nil")
}

func TestChargeServiceFeesInput_ValidateAccepts(t *testing.T) {
	hundred := make([]string, maxFeeChargeServiceCodes)
	for i := range hundred {
		hundred[i] = "EXTRATO"
	}

	tests := []struct {
		name  string
		input *ChargeServiceFeesInput
	}{
		{"one service code", NewChargeServiceFeesInput("EXTRATO")},
		{"repeated service codes", NewChargeServiceFeesInput("TALAO", "TALAO")},
		{"100 service codes", NewChargeServiceFeesInput(hundred...)},
		{"description of 256 characters", NewChargeServiceFeesInput("EXTRATO").WithDescription(strings.Repeat("a", 256))},
		{"description of 256 multibyte characters", NewChargeServiceFeesInput("EXTRATO").WithDescription(strings.Repeat("ç", 256))},
		{"every optional field", NewChargeServiceFeesInput("EXTRATO").WithDescription("d").WithMetadata(map[string]any{"canal": "app"}).WithIdempotencyKey("key")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NoError(t, tt.input.Validate())
		})
	}
}

func TestChargeServiceFeesInput_BuildersOnNil(t *testing.T) {
	var input *ChargeServiceFeesInput

	assert.Nil(t, input.WithDescription("d"))
	assert.Nil(t, input.WithMetadata(map[string]any{"canal": "app"}))
	assert.Nil(t, input.WithIdempotencyKey("key"))
}

func TestChargeServiceFeesInput_BuildersCopyArguments(t *testing.T) {
	codes := []string{"EXTRATO"}
	metadata := map[string]any{"canal": "app"}

	input := NewChargeServiceFeesInput(codes...).WithMetadata(metadata)
	codes[0] = "TALAO"
	metadata["canal"] = "web"

	assert.Equal(t, []string{"EXTRATO"}, input.ServiceCodes)
	assert.Equal(t, map[string]any{"canal": "app"}, input.Metadata)
}

func TestChargeServiceFeesInput_JSON(t *testing.T) {
	t.Run("corpo-de-cobranca-enviado", func(t *testing.T) {
		input := NewChargeServiceFeesInput("EXTRATO").WithIdempotencyKey("fc-pago-1")

		body, err := json.Marshal(input)
		require.NoError(t, err)

		assert.JSONEq(t, `{"serviceCodes":["EXTRATO"]}`, string(body))
	})

	t.Run("matches the captured request with description", func(t *testing.T) {
		input := NewChargeServiceFeesInput("EXTRATO").
			WithDescription("Tarifas de servico de novembro").
			WithIdempotencyKey("fc-pago-1")

		body, err := json.Marshal(input)
		require.NoError(t, err)

		assert.JSONEq(t, `{"serviceCodes":["EXTRATO"],"description":"Tarifas de servico de novembro"}`, string(body))
	})

	t.Run("matches the captured request with metadata", func(t *testing.T) {
		input := NewChargeServiceFeesInput("EXTRATO").WithMetadata(map[string]any{"canal": "app"})

		body, err := json.Marshal(input)
		require.NoError(t, err)

		assert.JSONEq(t, `{"serviceCodes":["EXTRATO"],"metadata":{"canal":"app"}}`, string(body))
	})

	t.Run("repeated codes are sent once per unit", func(t *testing.T) {
		body, err := json.Marshal(NewChargeServiceFeesInput("TALAO", "TALAO"))
		require.NoError(t, err)

		assert.JSONEq(t, `{"serviceCodes":["TALAO","TALAO"]}`, string(body))
	})
}

func TestFeeChargesListOpts_Validate(t *testing.T) {
	//nolint:misspell // Portuguese spec scenario name: opcoes-de-listagem-invalidas.
	// Month 13 and limit 101 are refused.
	tests := []struct {
		name    string
		opts    FeeChargesListOpts
		wantErr string
	}{
		{"zero value", FeeChargesListOpts{}, ""},
		{"limit at max", FeeChargesListOpts{PageListOpts: PageListOpts{Limit: MaxLimit}}, ""},
		{"valid period", FeeChargesListOpts{Period: "2026-11"}, ""},
		{"limit, page and period", FeeChargesListOpts{PageListOpts: PageListOpts{Limit: 2, Page: 2}, Period: "2026-11"}, ""},
		{"limit 101", FeeChargesListOpts{PageListOpts: PageListOpts{Limit: 101}}, "limit exceeds maximum"},
		{"negative limit", FeeChargesListOpts{PageListOpts: PageListOpts{Limit: -1}}, "limit must be non-negative"},
		{"negative page", FeeChargesListOpts{PageListOpts: PageListOpts{Page: -1}}, "page must be non-negative"},
		{"month 13", FeeChargesListOpts{Period: "2026-13"}, "period must be YYYY-MM"},
		{"one-digit month", FeeChargesListOpts{Period: "2026-1"}, "period must be YYYY-MM"},
		{"full date", FeeChargesListOpts{Period: "2026-11-01"}, "period must be YYYY-MM"},
		{"month 00", FeeChargesListOpts{Period: "2026-00"}, "period must be YYYY-MM"},
		{"leading space", FeeChargesListOpts{Period: " 2026-11"}, "period must be YYYY-MM"},
		{"trailing space", FeeChargesListOpts{Period: "2026-11 "}, "period must be YYYY-MM"},
		{"garbage", FeeChargesListOpts{Period: "xx"}, "period must be YYYY-MM"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.opts.Validate()
			if tt.wantErr == "" {
				require.NoError(t, err)

				return
			}

			require.Error(t, err)
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestFeeChargesListOpts_ToQueryParams(t *testing.T) {
	tests := []struct {
		name string
		opts FeeChargesListOpts
		want map[string]string
	}{
		{"without options", FeeChargesListOpts{}, map[string]string{}},
		{
			"limit, page and period",
			FeeChargesListOpts{PageListOpts: PageListOpts{Limit: 2, Page: 2}, Period: "2026-11"},
			map[string]string{"limit": "2", "page": "2", "period": "2026-11"},
		},
		{
			"only the documented keys",
			FeeChargesListOpts{PageListOpts: PageListOpts{
				Limit:         10,
				Page:          1,
				SortDirection: SortDescending,
				StartDate:     "2026-01-01",
				EndDate:       "2026-01-31",
			}},
			map[string]string{"limit": "10", "page": "1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.opts.ToQueryParams())
		})
	}
}
