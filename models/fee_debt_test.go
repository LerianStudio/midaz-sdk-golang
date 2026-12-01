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
// order, except the two marked as derived.

// capturedFeeDebtListWithOpenTotal is the 200 body of a listing narrowed to one
// account with status=open, origin_type=fee_charge and limit=1: it carries
// openTotal "5".
const capturedFeeDebtListWithOpenTotal = `{"items":[{"id":"01a22e8a-5e8a-75b1-b53b-05c737e4249a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","origin":{"type":"fee_charge","id":"3d8933f6-af56-5aa2-9843-d36f6bf02f49"},"assetCode":"BRL","seq":1,"openedAmount":"5","remaining":"5","entries":[{"kind":"opened","transactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","postingRef":"from:0:debit","amount":"5","appliedAt":"2026-11-30T22:19:09.855Z"}],"openedAt":"2026-11-30T22:19:09.855Z","createdAt":"2026-11-30T22:19:09.855Z","updatedAt":"2026-11-30T22:19:09.855Z"}],"limit":1,"openTotal":"5"}`

// capturedFeeDebtListWithoutOptions is the 200 body of a listing without
// options: no openTotal key. Its second debt was canceled with its billing
// charge.
const capturedFeeDebtListWithoutOptions = `{"items":[{"id":"01a22e8a-5e8a-75b1-b53b-05c737e4249a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","origin":{"type":"fee_charge","id":"3d8933f6-af56-5aa2-9843-d36f6bf02f49"},"assetCode":"BRL","seq":1,"openedAmount":"5","remaining":"5","entries":[{"kind":"opened","transactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","postingRef":"from:0:debit","amount":"5","appliedAt":"2026-11-30T22:19:09.855Z"}],"openedAt":"2026-11-30T22:19:09.855Z","createdAt":"2026-11-30T22:19:09.855Z","updatedAt":"2026-11-30T22:19:09.855Z"},{"id":"01a22e8a-5fee-7211-932e-544ce4e19b2a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor2-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5fee-7211-932e-544ce4e19b2a","origin":{"type":"billing_charge","id":"f391abb3-f71c-5024-884b-19231ba2ef92"},"assetCode":"BRL","seq":1,"openedAmount":"4","remaining":"0","entries":[{"kind":"opened","transactionId":"01a22e8a-5fee-7211-932e-544ce4e19b2a","postingRef":"from:0:debit","amount":"4","appliedAt":"2026-11-30T22:19:10.207Z"},{"kind":"canceled","transactionId":"01a22e8a-60b5-76b6-8a5e-7e3580429c79","amount":"4","appliedAt":"2026-11-30T22:19:10.403Z"}],"openedAt":"2026-11-30T22:19:10.207Z","createdAt":"2026-11-30T22:19:10.207Z","updatedAt":"2026-11-30T22:19:10.403Z"}],"limit":10}`

// capturedFeeDebtListFirstPage is the 200 body of a listing with limit=1: the
// first page carries next_cursor.
const capturedFeeDebtListFirstPage = `{"items":[{"id":"01a22e8a-5e8a-75b1-b53b-05c737e4249a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","origin":{"type":"fee_charge","id":"3d8933f6-af56-5aa2-9843-d36f6bf02f49"},"assetCode":"BRL","seq":1,"openedAmount":"5","remaining":"5","entries":[{"kind":"opened","transactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","postingRef":"from:0:debit","amount":"5","appliedAt":"2026-11-30T22:19:09.855Z"}],"openedAt":"2026-11-30T22:19:09.855Z","createdAt":"2026-11-30T22:19:09.855Z","updatedAt":"2026-11-30T22:19:09.855Z"}],"limit":1,"next_cursor":"eyJpZCI6Il9pZDowMWEyMmU4YS01ZThhLTc1YjEtYjUzYi0wNWM3MzdlNDI0OWE6ZnJvbTowOmRlYml0IiwiZGlyZWN0aW9uIjoibmV4dCJ9"}`

// capturedFeeDebtListLastPage is the 200 body of the page fetched with that
// next_cursor: it carries prev_cursor and no next_cursor.
const capturedFeeDebtListLastPage = `{"items":[{"id":"01a22e8a-5fee-7211-932e-544ce4e19b2a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor2-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5fee-7211-932e-544ce4e19b2a","origin":{"type":"billing_charge","id":"f391abb3-f71c-5024-884b-19231ba2ef92"},"assetCode":"BRL","seq":1,"openedAmount":"4","remaining":"0","entries":[{"kind":"opened","transactionId":"01a22e8a-5fee-7211-932e-544ce4e19b2a","postingRef":"from:0:debit","amount":"4","appliedAt":"2026-11-30T22:19:10.207Z"},{"kind":"canceled","transactionId":"01a22e8a-60b5-76b6-8a5e-7e3580429c79","amount":"4","appliedAt":"2026-11-30T22:19:10.403Z"}],"openedAt":"2026-11-30T22:19:10.207Z","createdAt":"2026-11-30T22:19:10.207Z","updatedAt":"2026-11-30T22:19:10.403Z"}],"limit":1,"prev_cursor":"eyJpZCI6Il9pZDowMWEyMmU4YS01ZmVlLTcyMTEtOTMyZS01NDRjZTRlMTliMmE6ZnJvbTowOmRlYml0IiwiZGlyZWN0aW9uIjoicHJldiJ9"}`

// capturedFeeDebtListZeroOpenTotal is the 200 body of a listing narrowed to an
// account that owes nothing: no items and openTotal "0".
const capturedFeeDebtListZeroOpenTotal = `{"items":[],"limit":10,"openTotal":"0"}`

// capturedFeeDebtRead is the 200 body of a read of an open debt of origin
// fee_charge; its id holds colons.
const capturedFeeDebtRead = `{"id":"01a22e8a-5e8a-75b1-b53b-05c737e4249a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","origin":{"type":"fee_charge","id":"3d8933f6-af56-5aa2-9843-d36f6bf02f49"},"assetCode":"BRL","seq":1,"openedAmount":"5","remaining":"5","entries":[{"kind":"opened","transactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","postingRef":"from:0:debit","amount":"5","appliedAt":"2026-11-30T22:19:09.855Z"}],"openedAt":"2026-11-30T22:19:09.855Z","createdAt":"2026-11-30T22:19:09.855Z","updatedAt":"2026-11-30T22:19:09.855Z"}`

// capturedFeeDebtSettledByCollection is the 200 body of a read of a debt after
// three collections: three settled entries with postingRef "collect".
const capturedFeeDebtSettledByCollection = `{"id":"01a22e8a-6254-79c4-a544-371c4f7f40e5:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@debtor-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-6254-79c4-a544-371c4f7f40e5","origin":{"type":"fee_charge","id":"91c582ec-6cc7-5ac9-8157-0a6353fe4fec"},"assetCode":"BRL","seq":1,"openedAmount":"5","remaining":"2","entries":[{"kind":"opened","transactionId":"01a22e8a-6254-79c4-a544-371c4f7f40e5","postingRef":"from:0:debit","amount":"5","appliedAt":"2026-11-30T22:19:10.83Z"},{"kind":"settled","transactionId":"01a22e8a-63c2-7d63-a90f-6eead7288ecc","postingRef":"collect","amount":"1","appliedAt":"2026-11-30T22:19:11.179Z"},{"kind":"settled","transactionId":"01a22e8a-63dd-72b5-a003-1da439e5cd45","postingRef":"collect","amount":"1","appliedAt":"2026-11-30T22:19:11.201Z"},{"kind":"settled","transactionId":"01a22e8a-63f3-76b8-9995-df8aaad48da7","postingRef":"collect","amount":"1","appliedAt":"2026-11-30T22:19:11.226Z"}],"openedAt":"2026-11-30T22:19:10.83Z","createdAt":"2026-11-30T22:19:10.83Z","updatedAt":"2026-11-30T22:19:11.226Z"}`

// capturedFeeDebtCanceled is the 200 body of a read of a debt canceled with its
// billing charge: the canceled entry carries no postingRef key.
const capturedFeeDebtCanceled = `{"id":"01a22e8a-5fee-7211-932e-544ce4e19b2a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor2-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5fee-7211-932e-544ce4e19b2a","origin":{"type":"billing_charge","id":"f391abb3-f71c-5024-884b-19231ba2ef92"},"assetCode":"BRL","seq":1,"openedAmount":"4","remaining":"0","entries":[{"kind":"opened","transactionId":"01a22e8a-5fee-7211-932e-544ce4e19b2a","postingRef":"from:0:debit","amount":"4","appliedAt":"2026-11-30T22:19:10.207Z"},{"kind":"canceled","transactionId":"01a22e8a-60b5-76b6-8a5e-7e3580429c79","amount":"4","appliedAt":"2026-11-30T22:19:10.403Z"}],"openedAt":"2026-11-30T22:19:10.207Z","createdAt":"2026-11-30T22:19:10.207Z","updatedAt":"2026-11-30T22:19:10.403Z"}`

// capturedFeeDebtSettledByCredit is the 200 body of a read of a debt settled by
// a /v2 credit: the settled entry carries postingRef "to:0:credit:collect".
const capturedFeeDebtSettledByCredit = `{"id":"01a22e8a-5e8a-75b1-b53b-05c737e4249a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","origin":{"type":"fee_charge","id":"3d8933f6-af56-5aa2-9843-d36f6bf02f49"},"assetCode":"BRL","seq":1,"openedAmount":"5","remaining":"0","entries":[{"kind":"opened","transactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","postingRef":"from:0:debit","amount":"5","appliedAt":"2026-11-30T22:19:09.855Z"},{"kind":"settled","transactionId":"01a22e8a-651c-708d-895f-fa96b8c0ff42","postingRef":"to:0:credit:collect","amount":"5","appliedAt":"2026-11-30T22:19:11.548Z"}],"openedAt":"2026-11-30T22:19:09.855Z","createdAt":"2026-11-30T22:19:09.855Z","updatedAt":"2026-11-30T22:19:11.548Z"}`

// capturedFeeDebtCollectionWithCap is the 200 body of a collection with
// maxAmount 1.00.
const capturedFeeDebtCollectionWithCap = `{"collected":"1","transactionId":"01a22e8a-63c2-7d63-a90f-6eead7288ecc"}`

// capturedFeeDebtCollectionNothing is the 200 body of a collection on an
// account without debts: collected "0" and no transactionId key.
const capturedFeeDebtCollectionNothing = `{"collected":"0"}`

// derivedFeeDebtWithoutOrigin is DERIVED from capturedFeeDebtRead: the origin
// key was removed and feePackageId set to a synthetic id. The local server
// writes origin on every new debt, so a debt without it could not be captured.
const derivedFeeDebtWithoutOrigin = `{"id":"01a22e8a-5e8a-75b1-b53b-05c737e4249a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","assetCode":"BRL","seq":1,"openedAmount":"5","remaining":"5","entries":[{"kind":"opened","transactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","postingRef":"from:0:debit","amount":"5","appliedAt":"2026-11-30T22:19:09.855Z"}],"openedAt":"2026-11-30T22:19:09.855Z","createdAt":"2026-11-30T22:19:09.855Z","updatedAt":"2026-11-30T22:19:09.855Z","feePackageId":"00000000-0000-0000-0000-0000000000fe"}`

// derivedFeeDebtSettledWithoutPostingRef is DERIVED from
// capturedFeeDebtSettledByCollection: the postingRef key was removed from the
// settled entries. The local server always writes postingRef on a settled
// entry; only the canceled entry of capturedFeeDebtCanceled lacks it.
const derivedFeeDebtSettledWithoutPostingRef = `{"id":"01a22e8a-6254-79c4-a544-371c4f7f40e5:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@debtor-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-6254-79c4-a544-371c4f7f40e5","origin":{"type":"fee_charge","id":"91c582ec-6cc7-5ac9-8157-0a6353fe4fec"},"assetCode":"BRL","seq":1,"openedAmount":"5","remaining":"2","entries":[{"kind":"opened","transactionId":"01a22e8a-6254-79c4-a544-371c4f7f40e5","postingRef":"from:0:debit","amount":"5","appliedAt":"2026-11-30T22:19:10.83Z"},{"kind":"settled","transactionId":"01a22e8a-63c2-7d63-a90f-6eead7288ecc","amount":"1","appliedAt":"2026-11-30T22:19:11.179Z"},{"kind":"settled","transactionId":"01a22e8a-63dd-72b5-a003-1da439e5cd45","amount":"1","appliedAt":"2026-11-30T22:19:11.201Z"},{"kind":"settled","transactionId":"01a22e8a-63f3-76b8-9995-df8aaad48da7","amount":"1","appliedAt":"2026-11-30T22:19:11.226Z"}],"openedAt":"2026-11-30T22:19:10.83Z","createdAt":"2026-11-30T22:19:10.83Z","updatedAt":"2026-11-30T22:19:11.226Z"}`

const capturedFeeDebtID = "01a22e8a-5e8a-75b1-b53b-05c737e4249a:from:0:debit"

func TestFeeDebtList_DecodesCaptured(t *testing.T) {
	t.Run("total-em-aberto-da-conta", func(t *testing.T) {
		list := decodeCaptured[FeeDebtList](t, capturedFeeDebtListWithOpenTotal)

		require.NotNil(t, list.OpenTotal)
		assert.Equal(t, "5", *list.OpenTotal)
		require.Len(t, list.Items, 1)
		assert.Equal(t, capturedFeeDebtID, list.Items[0].ID)
		assert.Equal(t, 1, list.Pagination.Limit)
		assert.Empty(t, list.Pagination.NextCursor)
	})

	t.Run("listagem-sem-total-em-aberto", func(t *testing.T) {
		list := decodeCaptured[FeeDebtList](t, capturedFeeDebtListWithoutOptions)

		assert.Nil(t, list.OpenTotal, "a missing openTotal key is absent, not zero")
		require.Len(t, list.Items, 2)
		assert.Equal(t, 10, list.Pagination.Limit)
	})

	t.Run("null total is absent", func(t *testing.T) {
		list := decodeCaptured[FeeDebtList](t, `{"items":[],"limit":10,"openTotal":null}`)

		assert.Nil(t, list.OpenTotal, "an openTotal null is absent, not a pointer to an empty string")
	})

	t.Run("total zero is present, not absent", func(t *testing.T) {
		list := decodeCaptured[FeeDebtList](t, capturedFeeDebtListZeroOpenTotal)

		require.NotNil(t, list.OpenTotal)
		assert.Equal(t, "0", *list.OpenTotal)
		assert.NotNil(t, list.Items)
		assert.Empty(t, list.Items)
	})

	t.Run("first page carries next_cursor", func(t *testing.T) {
		list := decodeCaptured[FeeDebtList](t, capturedFeeDebtListFirstPage)

		assert.Equal(t, 1, list.Pagination.Limit)
		assert.Equal(t, "eyJpZCI6Il9pZDowMWEyMmU4YS01ZThhLTc1YjEtYjUzYi0wNWM3MzdlNDI0OWE6ZnJvbTowOmRlYml0IiwiZGlyZWN0aW9uIjoibmV4dCJ9", list.Pagination.NextCursor)
		assert.Empty(t, list.Pagination.PrevCursor)
		assert.Nil(t, list.OpenTotal)
		require.Len(t, list.Items, 1)
	})

	t.Run("last page carries only prev_cursor", func(t *testing.T) {
		list := decodeCaptured[FeeDebtList](t, capturedFeeDebtListLastPage)

		assert.Empty(t, list.Pagination.NextCursor)
		assert.Equal(t, "eyJpZCI6Il9pZDowMWEyMmU4YS01ZmVlLTcyMTEtOTMyZS01NDRjZTRlMTliMmE6ZnJvbTowOmRlYml0IiwiZGlyZWN0aW9uIjoicHJldiJ9", list.Pagination.PrevCursor)
		require.Len(t, list.Items, 1)
		assert.Equal(t, "01a22e8a-5fee-7211-932e-544ce4e19b2a:from:0:debit", list.Items[0].ID)
	})

	t.Run("divida-sem-origem", func(t *testing.T) {
		// The body is derived from a real capture: see derivedFeeDebtWithoutOrigin.
		var page map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(capturedFeeDebtListWithOpenTotal), &page))
		page["items"] = json.RawMessage("[" + derivedFeeDebtWithoutOrigin + "]")
		body, err := json.Marshal(page)
		require.NoError(t, err)

		list := decodeCaptured[FeeDebtList](t, string(body))

		require.Len(t, list.Items, 1)
		assert.Nil(t, list.Items[0].Origin, "a missing origin key is absent, not a zero origin")
		assert.Equal(t, "00000000-0000-0000-0000-0000000000fe", list.Items[0].FeePackageID)
	})
}

func TestFeeDebtList_DecodesLikeListResponse(t *testing.T) {
	for _, body := range []string{`null`, `{}`, `{"items":null}`} {
		t.Run(body, func(t *testing.T) {
			var page ListResponse[FeeDebt]
			require.NoError(t, json.Unmarshal([]byte(body), &page))

			var list FeeDebtList
			require.NoError(t, json.Unmarshal([]byte(body), &list))

			assert.Equal(t, page, list.ListResponse)
			assert.Nil(t, list.OpenTotal)
		})
	}

	for _, body := range []string{`[]`, `"items"`, `{"items":{}}`, `{"openTotal":5}`} {
		t.Run("refuses "+body, func(t *testing.T) {
			var list FeeDebtList
			assert.Error(t, json.Unmarshal([]byte(body), &list))
		})
	}
}

func TestFeeDebtList_UnmarshalRejectsNilReceiver(t *testing.T) {
	var list *FeeDebtList

	require.EqualError(t, list.UnmarshalJSON([]byte(`{}`)), "fee debt list receiver cannot be nil")
}

func TestFeeDebtList_MarshalKeepsOpenTotal(t *testing.T) {
	list := decodeCaptured[FeeDebtList](t, capturedFeeDebtListWithOpenTotal)

	body, err := json.Marshal(list)
	require.NoError(t, err)

	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &fields))
	assert.JSONEq(t, `"5"`, string(fields["openTotal"]))

	again := decodeCaptured[FeeDebtList](t, string(body))
	assert.Equal(t, list.OpenTotal, again.OpenTotal)
	assert.Equal(t, list.Items, again.Items)
	assert.Equal(t, list.Pagination.Limit, again.Pagination.Limit)

	withoutTotal := decodeCaptured[FeeDebtList](t, capturedFeeDebtListWithoutOptions)
	body, err = json.Marshal(withoutTotal)
	require.NoError(t, err)
	assert.NotContains(t, string(body), "openTotal")
}

// derivedLegacyFeeDebtWithoutOrigin is DERIVED from capturedFeeDebtRead: the
// origin key was removed and no feePackageId added. It is the shape the
// contract describes for origin in api/ledger.openapi.yaml: "Absent on a debt
// recorded before the ledger kept the origin that carries no feePackageId;
// such a debt with a feePackageId reads as of origin fee_package."
const derivedLegacyFeeDebtWithoutOrigin = `{"id":"01a22e8a-5e8a-75b1-b53b-05c737e4249a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","assetCode":"BRL","seq":1,"openedAmount":"5","remaining":"5","entries":[{"kind":"opened","transactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","postingRef":"from:0:debit","amount":"5","appliedAt":"2026-11-30T22:19:09.855Z"}],"openedAt":"2026-11-30T22:19:09.855Z","createdAt":"2026-11-30T22:19:09.855Z","updatedAt":"2026-11-30T22:19:09.855Z"}`

func TestFeeDebt_DecodesCaptured(t *testing.T) {
	t.Run("leitura-de-divida", func(t *testing.T) {
		debt := decodeCaptured[FeeDebt](t, capturedFeeDebtRead)

		appliedAt := mustTime(t, "2026-11-30T22:19:09.855Z")
		assert.Equal(t, FeeDebt{
			ID:                  capturedFeeDebtID,
			OrganizationID:      "01a22e8a-5bdf-7f09-ba81-3805d490fe3c",
			LedgerID:            "01a22e8a-5bed-7103-84d4-e2ef6e701c11",
			DebtorBalance:       "@poor-1796077149#default",
			CreditBalance:       "@fees-1796077149#default",
			OriginTransactionID: "01a22e8a-5e8a-75b1-b53b-05c737e4249a",
			Origin: &FeeDebtOrigin{
				Type: FeeDebtOriginTypeFeeCharge,
				ID:   "3d8933f6-af56-5aa2-9843-d36f6bf02f49",
			},
			AssetCode:    "BRL",
			Seq:          1,
			OpenedAmount: "5",
			Remaining:    "5",
			Entries: []FeeDebtEntry{{
				Kind:          FeeDebtEntryKindOpened,
				TransactionID: "01a22e8a-5e8a-75b1-b53b-05c737e4249a",
				PostingRef:    "from:0:debit",
				Amount:        "5",
				AppliedAt:     appliedAt,
			}},
			OpenedAt:  &appliedAt,
			CreatedAt: appliedAt,
			UpdatedAt: appliedAt,
		}, debt)
		assert.Empty(t, debt.FeePackageID, "a missing feePackageId key decodes as empty")
	})

	t.Run("settled entries of a collection", func(t *testing.T) {
		debt := decodeCaptured[FeeDebt](t, capturedFeeDebtSettledByCollection)

		assert.Equal(t, "2", debt.Remaining)
		require.Len(t, debt.Entries, 4)
		for _, entry := range debt.Entries[1:] {
			assert.Equal(t, FeeDebtEntryKindSettled, entry.Kind)
			assert.Equal(t, "collect", entry.PostingRef)
			assert.Equal(t, "1", entry.Amount)
		}
	})

	t.Run("settled entry of a credit", func(t *testing.T) {
		debt := decodeCaptured[FeeDebt](t, capturedFeeDebtSettledByCredit)

		assert.Equal(t, "0", debt.Remaining)
		require.Len(t, debt.Entries, 2)
		assert.Equal(t, FeeDebtEntryKindSettled, debt.Entries[1].Kind)
		assert.Equal(t, "to:0:credit:collect", debt.Entries[1].PostingRef)
	})

	t.Run("lancamento-sem-referencia", func(t *testing.T) {
		// The body is derived from a real capture: see
		// derivedFeeDebtSettledWithoutPostingRef.
		debt := decodeCaptured[FeeDebt](t, derivedFeeDebtSettledWithoutPostingRef)

		require.Len(t, debt.Entries, 4)
		assert.Equal(t, "from:0:debit", debt.Entries[0].PostingRef)
		for _, entry := range debt.Entries[1:] {
			assert.Equal(t, FeeDebtEntryKindSettled, entry.Kind)
			assert.Empty(t, entry.PostingRef, "a missing postingRef key decodes as empty")
		}
	})

	t.Run("canceled entry without postingRef", func(t *testing.T) {
		debt := decodeCaptured[FeeDebt](t, capturedFeeDebtCanceled)

		assert.Equal(t, "0", debt.Remaining)
		require.NotNil(t, debt.Origin)
		assert.Equal(t, FeeDebtOriginTypeBillingCharge, debt.Origin.Type)
		require.Len(t, debt.Entries, 2)
		assert.Equal(t, FeeDebtEntry{
			Kind:          FeeDebtEntryKindCanceled,
			TransactionID: "01a22e8a-60b5-76b6-8a5e-7e3580429c79",
			Amount:        "4",
			AppliedAt:     mustTime(t, "2026-11-30T22:19:10.403Z"),
		}, debt.Entries[1])
	})

	t.Run("divida-sem-origem", func(t *testing.T) {
		// The body is derived from a real capture: see derivedFeeDebtWithoutOrigin.
		debt := decodeCaptured[FeeDebt](t, derivedFeeDebtWithoutOrigin)

		assert.Nil(t, debt.Origin)
		assert.Equal(t, "00000000-0000-0000-0000-0000000000fe", debt.FeePackageID)
	})

	t.Run("legacy debt without origin nor feePackageId", func(t *testing.T) {
		// The body is derived from a real capture, in the shape the contract
		// describes: see derivedLegacyFeeDebtWithoutOrigin.
		debt := decodeCaptured[FeeDebt](t, derivedLegacyFeeDebtWithoutOrigin)

		assert.Nil(t, debt.Origin)
		assert.Empty(t, debt.FeePackageID)
		assert.Equal(t, capturedFeeDebtID, debt.ID)
		assert.Equal(t, "5", debt.Remaining)
	})

	t.Run("missing openedAt is absent", func(t *testing.T) {
		debt := decodeCaptured[FeeDebt](t, `{"id":"x:from:0:debit"}`)

		assert.Nil(t, debt.OpenedAt)
	})
}

func TestFeeDebt_DecodesUnknownKindAndOrigin(t *testing.T) {
	debt := decodeCaptured[FeeDebt](t,
		`{"origin":{"type":"loan_package","id":"p"},"entries":[{"kind":"written_off"}]}`)

	require.NotNil(t, debt.Origin)
	assert.Equal(t, FeeDebtOriginType("loan_package"), debt.Origin.Type)
	require.Len(t, debt.Entries, 1)
	assert.Equal(t, FeeDebtEntryKind("written_off"), debt.Entries[0].Kind)
}

func TestFeeDebtCollection_DecodesCaptured(t *testing.T) {
	t.Run("coleta-com-teto", func(t *testing.T) {
		collection := decodeCaptured[FeeDebtCollection](t, capturedFeeDebtCollectionWithCap)

		tx := "01a22e8a-63c2-7d63-a90f-6eead7288ecc"
		assert.Equal(t, FeeDebtCollection{Collected: "1", TransactionID: &tx}, collection)
	})

	t.Run("coleta-sem-nada-a-coletar", func(t *testing.T) {
		collection := decodeCaptured[FeeDebtCollection](t, capturedFeeDebtCollectionNothing)

		assert.Equal(t, "0", collection.Collected)
		assert.Nil(t, collection.TransactionID, "a missing transactionId is absent, not a pointer to an empty string")
	})
}

func TestFeeDebtsListOpts_Validate(t *testing.T) {
	//nolint:misspell // Portuguese spec scenario name: opcoes-de-dividas-invalidas.
	// A negative limit, a limit above the maximum and a balance key without an
	// account alias are refused.
	tests := []struct {
		name    string
		opts    FeeDebtsListOpts
		wantErr string
	}{
		{"zero value", FeeDebtsListOpts{}, ""},
		{"limit at max", FeeDebtsListOpts{Limit: MaxLimit}, ""},
		{"balance key with alias", FeeDebtsListOpts{AccountAlias: "@poor", BalanceKey: "default"}, ""},
		{"unknown status passed through", FeeDebtsListOpts{Status: "written_off"}, ""},
		{"unknown origin type passed through", FeeDebtsListOpts{OriginType: "loan_package"}, ""},
		{"negative limit", FeeDebtsListOpts{Limit: -1}, "limit must be non-negative"},
		{"limit 101", FeeDebtsListOpts{Limit: 101}, "limit exceeds maximum"},
		{"balance key without alias", FeeDebtsListOpts{BalanceKey: "default"}, "balance key requires an account alias"},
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

func TestFeeDebtsListOpts_ToQueryParams(t *testing.T) {
	tests := []struct {
		name string
		opts FeeDebtsListOpts
		want map[string]string
	}{
		{"listagem-de-dividas-sem-opcoes", FeeDebtsListOpts{}, map[string]string{}},
		{
			"listagem-de-dividas",
			FeeDebtsListOpts{AccountAlias: "@poor-1796077149", Status: FeeDebtStatusOpen, OriginType: FeeDebtOriginTypeFeeCharge, Limit: 1},
			map[string]string{"account_alias": "@poor-1796077149", "status": "open", "origin_type": "fee_charge", "limit": "1"},
		},
		{
			"filtro-desconhecido-repassado",
			FeeDebtsListOpts{OriginType: "loan_package"},
			map[string]string{"origin_type": "loan_package"},
		},
		{
			"balance key and cursor",
			FeeDebtsListOpts{AccountAlias: "@poor", BalanceKey: "savings", Cursor: "eyJpZCI6Il9pZCJ9"},
			map[string]string{"account_alias": "@poor", "balance_key": "savings", "cursor": "eyJpZCI6Il9pZCJ9"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.opts.ToQueryParams())
		})
	}
}

func TestCollectFeeDebtsInput_Validate(t *testing.T) {
	// input-de-coleta-invalido-recusado
	tests := []struct {
		name      string
		input     *CollectFeeDebtsInput
		wantField string
	}{
		{"no alias", NewCollectFeeDebtsInput(""), "accountAlias"},
		{"blank alias", NewCollectFeeDebtsInput("  "), "accountAlias"},
		{"alias of 101 characters", NewCollectFeeDebtsInput("@" + strings.Repeat("a", 100)), "accountAlias"},
		{"alias of 101 multibyte characters", NewCollectFeeDebtsInput(strings.Repeat("ç", 101)), "accountAlias"},
		{"balance key of 101 characters", NewCollectFeeDebtsInput("@debtor").WithBalanceKey(strings.Repeat("b", 101)), "balanceKey"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.input.Validate()
			require.Error(t, err)
			assert.Equal(t, []string{tt.wantField}, accountPlanFieldErrors(t, err))
		})
	}
}

func TestCollectFeeDebtsInput_ValidateRejectsNil(t *testing.T) {
	var input *CollectFeeDebtsInput

	require.EqualError(t, input.Validate(), "input cannot be nil")
}

func TestCollectFeeDebtsInput_ValidateAccepts(t *testing.T) {
	tests := []struct {
		name  string
		input *CollectFeeDebtsInput
	}{
		{"only alias", NewCollectFeeDebtsInput("@debtor")},
		{"alias of 100 characters", NewCollectFeeDebtsInput("@" + strings.Repeat("a", 99))},
		{"alias of 100 multibyte characters", NewCollectFeeDebtsInput(strings.Repeat("ç", 100))},
		{"balance key of 100 characters", NewCollectFeeDebtsInput("@debtor").WithBalanceKey(strings.Repeat("b", 100))},
		{"max amount format left to the server", NewCollectFeeDebtsInput("@debtor").WithMaxAmount("abc")},
		{"every optional field", NewCollectFeeDebtsInput("@debtor").WithBalanceKey("default").WithMaxAmount("1.00").WithIdempotencyKey("key")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NoError(t, tt.input.Validate())
		})
	}
}

func TestCollectFeeDebtsInput_BuildersOnNil(t *testing.T) {
	var input *CollectFeeDebtsInput

	assert.Nil(t, input.WithBalanceKey("default"))
	assert.Nil(t, input.WithMaxAmount("1.00"))
	assert.Nil(t, input.WithIdempotencyKey("key"))
}

func TestCollectFeeDebtsInput_JSON(t *testing.T) {
	tests := []struct {
		name  string
		input *CollectFeeDebtsInput
		want  string
	}{
		{
			"corpo-de-coleta-enviado",
			NewCollectFeeDebtsInput("@debtor-1796077149").WithIdempotencyKey("co-chave-1796077149"),
			`{"accountAlias":"@debtor-1796077149"}`,
		},
		{
			"coleta-com-teto",
			NewCollectFeeDebtsInput("@debtor-1796077149").WithMaxAmount("1.00"),
			`{"accountAlias":"@debtor-1796077149","maxAmount":"1.00"}`,
		},
		{
			"with balance key",
			NewCollectFeeDebtsInput("@debtor").WithBalanceKey("savings").WithMaxAmount("1.00").WithIdempotencyKey("key"),
			`{"accountAlias":"@debtor","balanceKey":"savings","maxAmount":"1.00"}`,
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
