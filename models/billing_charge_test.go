// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// The literals below are response bodies captured from a local Midaz ledger
// (develop, contract of 4.6.0), copied in compact form with the server's key
// order.

// capturedBillingFirstBatch is the 200 body of a charge of package A for
// 2026-11 with limit 1: the first account posted with its fee transaction, and
// accounts remain.
const capturedBillingFirstBatch = `{"period":"2026-11","items":[{"billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountAlias":"@cust-1796077149","status":"posted","transactionId":"01a22e8a-5f3d-765f-a3cd-8f8b3f246bc7","amount":"2","assetCode":"BRL"}],"hasMore":true,"nextCursor":"eyJpZCI6ImNoYXJnZTowMWEyMmU4YS01ZDQwLTcyYjktYWM2OC0wNDgzMGFiMTYwNzM6MDFhMjJlOGEtNWMyZS03M2ZjLTllYWYtZWY1MDU5NWM0MTEwIiwiZGlyZWN0aW9uIjoibmV4dCJ9"}`

// capturedBillingNextBatch is the 200 body of the call that sent the cursor of
// the first batch: the last account was refused for insufficient funds (0018),
// and no account remains.
const capturedBillingNextBatch = `{"period":"2026-11","items":[{"billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c7f-7772-a25c-e1f160e27a85","accountAlias":"@broke-1796077149","status":"refused","amount":"2","assetCode":"BRL","code":"0018"}],"hasMore":false}`

// capturedBillingReplayed is the 200 body of a second charge of package A for
// the same period: the posted account answers replayed with its transaction,
// and the refused one is tried again.
const capturedBillingReplayed = `{"period":"2026-11","items":[{"billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountAlias":"@cust-1796077149","status":"replayed","transactionId":"01a22e8a-5f3d-765f-a3cd-8f8b3f246bc7","amount":"2","assetCode":"BRL"},{"billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c7f-7772-a25c-e1f160e27a85","accountAlias":"@broke-1796077149","status":"refused","amount":"2","assetCode":"BRL","code":"0018"}],"hasMore":false}`

// capturedBillingAllPackages is the 200 body of a charge of every package for
// the period: a replayed item, a refused item with its code, and an item of a
// deferrable package posted without a fee transaction because the account held
// nothing.
const capturedBillingAllPackages = `{"period":"2026-11","items":[{"billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountAlias":"@cust-1796077149","status":"replayed","transactionId":"01a22e8a-5f3d-765f-a3cd-8f8b3f246bc7","amount":"2","assetCode":"BRL"},{"billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c7f-7772-a25c-e1f160e27a85","accountAlias":"@broke-1796077149","status":"refused","amount":"2","assetCode":"BRL","code":"0018"},{"billingPackageId":"01a22e8a-5d4e-7506-98db-234c08ee7725","accountId":"01a22e8a-5c9b-7a41-b79a-4b812183376f","accountAlias":"@poor2-1796077149","status":"posted","amount":"4","assetCode":"BRL"}],"hasMore":false}`

// capturedBillingCanceled is the 200 body of the cancel of a posted charge with
// a fee transaction.
const capturedBillingCanceled = `{"id":"025b26df-e508-5289-a6b4-57f1f93e322d","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountAlias":"@cust-1796077149","period":"2026-11","status":"canceled","transactionId":"01a22e8a-5f3d-765f-a3cd-8f8b3f246bc7","amount":"2","assetCode":"BRL","createdAt":"2026-11-30T22:19:10.01Z","updatedAt":"2026-11-30T22:19:10.364Z","canceledAt":"2026-11-30T22:19:10.364Z"}`

// capturedBillingCanceledWithoutTransaction is the 200 body of the cancel of a
// charge of a deferrable package that posted no fee transaction.
const capturedBillingCanceledWithoutTransaction = `{"id":"f391abb3-f71c-5024-884b-19231ba2ef92","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","billingPackageId":"01a22e8a-5d4e-7506-98db-234c08ee7725","accountId":"01a22e8a-5c9b-7a41-b79a-4b812183376f","accountAlias":"@poor2-1796077149","period":"2026-11","status":"canceled","amount":"4","assetCode":"BRL","createdAt":"2026-11-30T22:19:10.188Z","updatedAt":"2026-11-30T22:19:10.424Z","canceledAt":"2026-11-30T22:19:10.424Z"}`

// capturedBillingListFirstPage is the 200 body of a listing with period,
// limit=1 and billingPackageId: the first page carries next_cursor and no
// prev_cursor.
const capturedBillingListFirstPage = `{"items":[{"id":"025b26df-e508-5289-a6b4-57f1f93e322d","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountAlias":"@cust-1796077149","period":"2026-11","status":"posted","transactionId":"01a22e8a-5f3d-765f-a3cd-8f8b3f246bc7","amount":"2","assetCode":"BRL","createdAt":"2026-11-30T22:19:10.01Z","updatedAt":"2026-11-30T22:19:10.031Z"}],"limit":1,"next_cursor":"eyJpZCI6Il9pZDowMjViMjZkZi1lNTA4LTUyODktYTZiNC01N2YxZjkzZTMyMmQiLCJkaXJlY3Rpb24iOiJuZXh0In0="}`

// capturedBillingListLastPage is the 200 body of the page fetched with that
// next_cursor: the last page carries prev_cursor and no next_cursor.
const capturedBillingListLastPage = `{"items":[{"id":"6259dbf5-6eb6-5eac-807a-073700aeffe2","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c7f-7772-a25c-e1f160e27a85","accountAlias":"@broke-1796077149","period":"2026-11","status":"refused","amount":"2","assetCode":"BRL","code":"0018","createdAt":"2026-11-30T22:19:10.041Z","updatedAt":"2026-11-30T22:19:10.282Z"}],"limit":1,"prev_cursor":"eyJpZCI6Il9pZDo2MjU5ZGJmNS02ZWI2LTVlYWMtODA3YS0wNzM3MDBhZWZmZTIiLCJkaXJlY3Rpb24iOiJwcmV2In0="}`

const (
	capturedBillingPackageA = "01a22e8a-5d40-72b9-ac68-04830ab16073"
	capturedBillingPackageB = "01a22e8a-5d4e-7506-98db-234c08ee7725"
	capturedBillingTx       = "01a22e8a-5f3d-765f-a3cd-8f8b3f246bc7"

	// capturedBillingFirstCursor is the nextCursor of capturedBillingFirstBatch.
	capturedBillingFirstCursor = "eyJpZCI6ImNoYXJnZTowMWEyMmU4YS01ZDQwLTcyYjktYWM2OC0wNDgzMGFiMTYwNzM6MDFhMjJlOGEtNWMyZS03M2ZjLTllYWYtZWY1MDU5NWM0MTEwIiwiZGlyZWN0aW9uIjoibmV4dCJ9"
)

func TestBillingChargeResult_DecodesCaptured(t *testing.T) {
	t.Run("primeiro-lote-com-contas-restantes", func(t *testing.T) {
		result := decodeCaptured[BillingChargeResult](t, capturedBillingFirstBatch)

		tx := capturedBillingTx
		assert.Equal(t, BillingChargeResult{
			Period: "2026-11",
			Items: []BillingChargeItem{{
				BillingPackageID: capturedBillingPackageA,
				AccountID:        "01a22e8a-5c2e-73fc-9eaf-ef50595c4110",
				AccountAlias:     "@cust-1796077149",
				Status:           BillingChargeItemStatusPosted,
				TransactionID:    &tx,
				Amount:           "2",
				AssetCode:        "BRL",
			}},
			HasMore:    true,
			NextCursor: capturedBillingFirstCursor,
		}, result)
	})

	t.Run("lote-seguinte-com-cursor", func(t *testing.T) {
		result := decodeCaptured[BillingChargeResult](t, capturedBillingNextBatch)

		assert.False(t, result.HasMore)
		assert.Empty(t, result.NextCursor, "a missing nextCursor key decodes as empty")
		require.Len(t, result.Items, 1)
		assert.Equal(t, BillingChargeItemStatusRefused, result.Items[0].Status)
		assert.Equal(t, "0018", result.Items[0].Code)
		assert.Nil(t, result.Items[0].TransactionID)
	})

	t.Run("conta-ja-cobrada-volta-replayed", func(t *testing.T) {
		result := decodeCaptured[BillingChargeResult](t, capturedBillingReplayed)

		require.Len(t, result.Items, 2)
		assert.Equal(t, BillingChargeItemStatusReplayed, result.Items[0].Status)
		require.NotNil(t, result.Items[0].TransactionID)
		assert.Equal(t, capturedBillingTx, *result.Items[0].TransactionID)
		assert.Empty(t, result.Items[0].Code)
		assert.Equal(t, BillingChargeItemStatusRefused, result.Items[1].Status)
	})

	t.Run("item-sem-transacao", func(t *testing.T) {
		result := decodeCaptured[BillingChargeResult](t, capturedBillingAllPackages)

		require.Len(t, result.Items, 3)

		refused := result.Items[1]
		assert.Equal(t, BillingChargeItemStatusRefused, refused.Status)
		assert.Equal(t, "0018", refused.Code)
		assert.Nil(t, refused.TransactionID)

		posted := result.Items[2]
		assert.Equal(t, BillingChargeItemStatusPosted, posted.Status)
		assert.Equal(t, capturedBillingPackageB, posted.BillingPackageID)
		assert.Equal(t, "4", posted.Amount)
		assert.Nil(t, posted.TransactionID, "a missing transactionId is absent, not a pointer to an empty string")
		assert.Empty(t, posted.Code)
	})
}

func TestBillingCharge_DecodesCaptured(t *testing.T) {
	t.Run("cancelamento-de-cobranca-de-billing", func(t *testing.T) {
		charge := decodeCaptured[BillingCharge](t, capturedBillingCanceled)

		tx := capturedBillingTx
		canceledAt := mustTime(t, "2026-11-30T22:19:10.364Z")
		assert.Equal(t, BillingCharge{
			ID:               "025b26df-e508-5289-a6b4-57f1f93e322d",
			OrganizationID:   "01a22e8a-5bdf-7f09-ba81-3805d490fe3c",
			LedgerID:         "01a22e8a-5bed-7103-84d4-e2ef6e701c11",
			BillingPackageID: capturedBillingPackageA,
			AccountID:        "01a22e8a-5c2e-73fc-9eaf-ef50595c4110",
			AccountAlias:     "@cust-1796077149",
			Period:           "2026-11",
			Status:           BillingChargeStatusCanceled,
			TransactionID:    &tx,
			Amount:           "2",
			AssetCode:        "BRL",
			CreatedAt:        mustTime(t, "2026-11-30T22:19:10.01Z"),
			UpdatedAt:        canceledAt,
			CanceledAt:       &canceledAt,
		}, charge)
	})

	t.Run("cancelamento sem transacao", func(t *testing.T) {
		charge := decodeCaptured[BillingCharge](t, capturedBillingCanceledWithoutTransaction)

		assert.Equal(t, BillingChargeStatusCanceled, charge.Status)
		assert.Nil(t, charge.TransactionID, "a missing transactionId is absent, not a pointer to an empty string")
		require.NotNil(t, charge.CanceledAt)
		assert.Equal(t, mustTime(t, "2026-11-30T22:19:10.424Z"), *charge.CanceledAt)
	})
}

func TestBillingCharge_DecodesCapturedListPages(t *testing.T) {
	t.Run("first page carries next_cursor", func(t *testing.T) {
		page := decodeCaptured[ListResponse[BillingCharge]](t, capturedBillingListFirstPage)

		assert.Equal(t, 1, page.Pagination.Limit)
		assert.Equal(t, "eyJpZCI6Il9pZDowMjViMjZkZi1lNTA4LTUyODktYTZiNC01N2YxZjkzZTMyMmQiLCJkaXJlY3Rpb24iOiJuZXh0In0=", page.Pagination.NextCursor)
		assert.Empty(t, page.Pagination.PrevCursor)
		require.Len(t, page.Items, 1)
		assert.Equal(t, BillingChargeStatusPosted, page.Items[0].Status)
		require.NotNil(t, page.Items[0].TransactionID)
		assert.Equal(t, capturedBillingTx, *page.Items[0].TransactionID)
		assert.Nil(t, page.Items[0].CanceledAt, "a missing canceledAt key is absent, not a zero time")
	})

	t.Run("last page carries only prev_cursor", func(t *testing.T) {
		page := decodeCaptured[ListResponse[BillingCharge]](t, capturedBillingListLastPage)

		assert.Empty(t, page.Pagination.NextCursor)
		assert.Equal(t, "eyJpZCI6Il9pZDo2MjU5ZGJmNS02ZWI2LTVlYWMtODA3YS0wNzM3MDBhZWZmZTIiLCJkaXJlY3Rpb24iOiJwcmV2In0=", page.Pagination.PrevCursor)
		require.Len(t, page.Items, 1)
		assert.Equal(t, BillingChargeStatusRefused, page.Items[0].Status)
		assert.Equal(t, "0018", page.Items[0].Code)
		assert.Nil(t, page.Items[0].TransactionID)
	})
}

func TestBillingCharge_DecodesUnknownStatus(t *testing.T) {
	charge := decodeCaptured[BillingCharge](t, `{"status":"held"}`)
	assert.Equal(t, BillingChargeStatus("held"), charge.Status)

	result := decodeCaptured[BillingChargeResult](t, `{"items":[{"status":"queued"}]}`)
	require.Len(t, result.Items, 1)
	assert.Equal(t, BillingChargeItemStatus("queued"), result.Items[0].Status)
}

func TestChargeBillingInput_Validate(t *testing.T) {
	// input-de-billing-invalido-recusado
	tests := []struct {
		name      string
		input     *ChargeBillingInput
		wantField string
	}{
		{"no period", NewChargeBillingInput(""), "period"},
		{"month 13", NewChargeBillingInput("2026-13"), "period"},
		{"month 00", NewChargeBillingInput("2026-00"), "period"},
		{"one-digit month", NewChargeBillingInput("2026-1"), "period"},
		{"leading space", NewChargeBillingInput(" 2026-11"), "period"},
		{"trailing space", NewChargeBillingInput("2026-11 "), "period"},
		{"full date", NewChargeBillingInput("2026-11-01"), "period"},
		{"negative limit", NewChargeBillingInput("2026-11").WithLimit(-1), "limit"},
		{"limit 501", NewChargeBillingInput("2026-11").WithLimit(501), "limit"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.input.Validate()
			require.Error(t, err)
			assert.Equal(t, []string{tt.wantField}, accountPlanFieldErrors(t, err))
		})
	}
}

func TestChargeBillingInput_ValidateRejectsNil(t *testing.T) {
	var input *ChargeBillingInput

	require.EqualError(t, input.Validate(), "input cannot be nil")
}

func TestChargeBillingInput_ValidateAccepts(t *testing.T) {
	tests := []struct {
		name  string
		input *ChargeBillingInput
	}{
		{"only period", NewChargeBillingInput("2026-11")},
		{"limit 1", NewChargeBillingInput("2026-11").WithLimit(1)},
		{"limit 500", NewChargeBillingInput("2026-11").WithLimit(500)},
		{"future period left to the server", NewChargeBillingInput("2099-01")},
		{"package id format left to the server", NewChargeBillingInput("2026-11").WithBillingPackageID("not-a-uuid")},
		{"every optional field", NewChargeBillingInput("2026-11").WithBillingPackageID(capturedBillingPackageA).WithLimit(1).WithCursor(capturedBillingFirstCursor)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NoError(t, tt.input.Validate())
		})
	}
}

func TestChargeBillingInput_BuildersOnNil(t *testing.T) {
	var input *ChargeBillingInput

	assert.Nil(t, input.WithBillingPackageID("p"))
	assert.Nil(t, input.WithLimit(1))
	assert.Nil(t, input.WithCursor("c"))
}

func TestChargeBillingInput_JSON(t *testing.T) {
	tests := []struct {
		name  string
		input *ChargeBillingInput
		want  string
	}{
		{
			"corpo-de-cobranca-de-billing-enviado",
			NewChargeBillingInput("2026-11"),
			`{"period":"2026-11"}`,
		},
		{
			"limit zero is omitted",
			NewChargeBillingInput("2026-11").WithLimit(0),
			`{"period":"2026-11"}`,
		},
		{
			"matches the captured request with the package",
			NewChargeBillingInput("2026-11").WithBillingPackageID(capturedBillingPackageA),
			`{"period":"2026-11","billingPackageId":"` + capturedBillingPackageA + `"}`,
		},
		{
			"matches the captured first batch request",
			NewChargeBillingInput("2026-11").WithBillingPackageID(capturedBillingPackageA).WithLimit(1),
			`{"period":"2026-11","billingPackageId":"` + capturedBillingPackageA + `","limit":1}`,
		},
		{
			"lote-seguinte-com-cursor",
			NewChargeBillingInput("2026-11").WithBillingPackageID(capturedBillingPackageA).WithLimit(1).WithCursor(capturedBillingFirstCursor),
			`{"period":"2026-11","billingPackageId":"` + capturedBillingPackageA + `","limit":1,"cursor":"` + capturedBillingFirstCursor + `"}`,
		},
		{
			"limit and cursor without package",
			NewChargeBillingInput("2026-11").WithLimit(1).WithCursor("c"),
			`{"period":"2026-11","limit":1,"cursor":"c"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, err := json.Marshal(tt.input)
			require.NoError(t, err)

			assert.JSONEq(t, tt.want, string(body))
		})
	}
}

func TestBillingChargesListOpts_Validate(t *testing.T) {
	tests := []struct {
		name    string
		opts    BillingChargesListOpts
		wantErr string
	}{
		{"only period", BillingChargesListOpts{Period: "2026-11"}, ""},
		{"limit at max", BillingChargesListOpts{Period: "2026-11", Limit: MaxLimit}, ""},
		{"every option", BillingChargesListOpts{Period: "2026-11", BillingPackageID: capturedBillingPackageA, Limit: 1, Cursor: "c"}, ""},
		{"listagem-de-billing-sem-periodo-recusada", BillingChargesListOpts{}, "period is required"},
		{"no period with other options", BillingChargesListOpts{BillingPackageID: capturedBillingPackageA, Limit: 1}, "period is required"},
		{"month 13", BillingChargesListOpts{Period: "2026-13"}, "period must be YYYY-MM"},
		{"month 00", BillingChargesListOpts{Period: "2026-00"}, "period must be YYYY-MM"},
		{"one-digit month", BillingChargesListOpts{Period: "2026-1"}, "period must be YYYY-MM"},
		{"leading space", BillingChargesListOpts{Period: " 2026-11"}, "period must be YYYY-MM"},
		{"trailing space", BillingChargesListOpts{Period: "2026-11 "}, "period must be YYYY-MM"},
		{"full date", BillingChargesListOpts{Period: "2026-11-01"}, "period must be YYYY-MM"},
		{"limit 101", BillingChargesListOpts{Period: "2026-11", Limit: 101}, "limit exceeds maximum"},
		{"negative limit", BillingChargesListOpts{Period: "2026-11", Limit: -1}, "limit must be non-negative"},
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

func TestBillingChargesListOpts_ToQueryParams(t *testing.T) {
	tests := []struct {
		name string
		opts BillingChargesListOpts
		want map[string]string
	}{
		{"without options", BillingChargesListOpts{}, map[string]string{}},
		{"only period", BillingChargesListOpts{Period: "2026-11"}, map[string]string{"period": "2026-11"}},
		{
			"listagem-de-cobrancas-de-billing",
			BillingChargesListOpts{Period: "2026-11", Limit: 1, BillingPackageID: capturedBillingPackageA},
			map[string]string{"period": "2026-11", "limit": "1", "billingPackageId": capturedBillingPackageA},
		},
		{
			"package id alone",
			BillingChargesListOpts{BillingPackageID: capturedBillingPackageA},
			map[string]string{"billingPackageId": capturedBillingPackageA},
		},
		{"limit zero is not sent", BillingChargesListOpts{Period: "2026-11", Limit: 0}, map[string]string{"period": "2026-11"}},
		{"negative limit is not sent", BillingChargesListOpts{Period: "2026-11", Limit: -1}, map[string]string{"period": "2026-11"}},
		{
			"with cursor",
			BillingChargesListOpts{Period: "2026-11", Limit: 1, Cursor: "eyJpZCI6Il9pZCJ9"},
			map[string]string{"period": "2026-11", "limit": "1", "cursor": "eyJpZCI6Il9pZCJ9"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.opts.ToQueryParams())
		})
	}
}
