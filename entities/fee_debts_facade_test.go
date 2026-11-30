// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
)

// Identifiers of the captured exchanges below.
const (
	fdOrgID      = "01a22e8a-5bdf-7f09-ba81-3805d490fe3c"
	fdLedgerID   = "01a22e8a-5bed-7103-84d4-e2ef6e701c11"
	fdDebtID     = "01a22e8a-5e8a-75b1-b53b-05c737e4249a:from:0:debit"
	fdLedgerURL  = "/v2/organizations/" + fdOrgID + "/ledgers/" + fdLedgerID
	fdDebtsURL   = fdLedgerURL + "/fee-debts"
	fdDebtURL    = fdDebtsURL + "/" + fdDebtID
	fdCollectURL = fdDebtsURL + "/collect"
	fdAlias      = "@poor-1796077149"
	fdCursor1    = "eyJpZCI6Il9pZDowMWEyMmU4YS01ZThhLTc1YjEtYjUzYi0wNWM3MzdlNDI0OWE6ZnJvbTowOmRlYml0IiwiZGlyZWN0aW9uIjoibmV4dCJ9"
)

// The literals below are response bodies captured from a local Midaz ledger
// (develop, contract of 4.6.0), in compact form with the server's key order.
// Tests compare against them; none is produced by the SDK's own marshal.
const (
	// GET fee-debts?account_alias=...&status=open&origin_type=fee_charge&limit=1, 200, with openTotal
	fdListWithOpenTotal = `{"items":[{"id":"01a22e8a-5e8a-75b1-b53b-05c737e4249a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","origin":{"type":"fee_charge","id":"3d8933f6-af56-5aa2-9843-d36f6bf02f49"},"assetCode":"BRL","seq":1,"openedAmount":"5","remaining":"5","entries":[{"kind":"opened","transactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","postingRef":"from:0:debit","amount":"5","appliedAt":"2026-11-30T22:19:09.855Z"}],"openedAt":"2026-11-30T22:19:09.855Z","createdAt":"2026-11-30T22:19:09.855Z","updatedAt":"2026-11-30T22:19:09.855Z"}],"limit":1,"openTotal":"5"}`
	// GET fee-debts, 200, without openTotal
	fdListWithoutOptions = `{"items":[{"id":"01a22e8a-5e8a-75b1-b53b-05c737e4249a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","origin":{"type":"fee_charge","id":"3d8933f6-af56-5aa2-9843-d36f6bf02f49"},"assetCode":"BRL","seq":1,"openedAmount":"5","remaining":"5","entries":[{"kind":"opened","transactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","postingRef":"from:0:debit","amount":"5","appliedAt":"2026-11-30T22:19:09.855Z"}],"openedAt":"2026-11-30T22:19:09.855Z","createdAt":"2026-11-30T22:19:09.855Z","updatedAt":"2026-11-30T22:19:09.855Z"},{"id":"01a22e8a-5fee-7211-932e-544ce4e19b2a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor2-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5fee-7211-932e-544ce4e19b2a","origin":{"type":"billing_charge","id":"f391abb3-f71c-5024-884b-19231ba2ef92"},"assetCode":"BRL","seq":1,"openedAmount":"4","remaining":"0","entries":[{"kind":"opened","transactionId":"01a22e8a-5fee-7211-932e-544ce4e19b2a","postingRef":"from:0:debit","amount":"4","appliedAt":"2026-11-30T22:19:10.207Z"},{"kind":"canceled","transactionId":"01a22e8a-60b5-76b6-8a5e-7e3580429c79","amount":"4","appliedAt":"2026-11-30T22:19:10.403Z"}],"openedAt":"2026-11-30T22:19:10.207Z","createdAt":"2026-11-30T22:19:10.207Z","updatedAt":"2026-11-30T22:19:10.403Z"}],"limit":10}`
	// GET fee-debts?limit=1, 200, first page with next_cursor
	fdListFirstPage = `{"items":[{"id":"01a22e8a-5e8a-75b1-b53b-05c737e4249a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","origin":{"type":"fee_charge","id":"3d8933f6-af56-5aa2-9843-d36f6bf02f49"},"assetCode":"BRL","seq":1,"openedAmount":"5","remaining":"5","entries":[{"kind":"opened","transactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","postingRef":"from:0:debit","amount":"5","appliedAt":"2026-11-30T22:19:09.855Z"}],"openedAt":"2026-11-30T22:19:09.855Z","createdAt":"2026-11-30T22:19:09.855Z","updatedAt":"2026-11-30T22:19:09.855Z"}],"limit":1,"next_cursor":"eyJpZCI6Il9pZDowMWEyMmU4YS01ZThhLTc1YjEtYjUzYi0wNWM3MzdlNDI0OWE6ZnJvbTowOmRlYml0IiwiZGlyZWN0aW9uIjoibmV4dCJ9"}`
	// GET fee-debts?limit=1&cursor=..., 200, last page without next_cursor
	fdListLastPage = `{"items":[{"id":"01a22e8a-5fee-7211-932e-544ce4e19b2a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor2-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5fee-7211-932e-544ce4e19b2a","origin":{"type":"billing_charge","id":"f391abb3-f71c-5024-884b-19231ba2ef92"},"assetCode":"BRL","seq":1,"openedAmount":"4","remaining":"0","entries":[{"kind":"opened","transactionId":"01a22e8a-5fee-7211-932e-544ce4e19b2a","postingRef":"from:0:debit","amount":"4","appliedAt":"2026-11-30T22:19:10.207Z"},{"kind":"canceled","transactionId":"01a22e8a-60b5-76b6-8a5e-7e3580429c79","amount":"4","appliedAt":"2026-11-30T22:19:10.403Z"}],"openedAt":"2026-11-30T22:19:10.207Z","createdAt":"2026-11-30T22:19:10.207Z","updatedAt":"2026-11-30T22:19:10.403Z"}],"limit":1,"prev_cursor":"eyJpZCI6Il9pZDowMWEyMmU4YS01ZmVlLTcyMTEtOTMyZS01NDRjZTRlMTliMmE6ZnJvbTowOmRlYml0IiwiZGlyZWN0aW9uIjoicHJldiJ9"}`
	// GET fee-debts/{id}, 200
	fdGetResponse = `{"id":"01a22e8a-5e8a-75b1-b53b-05c737e4249a:from:0:debit","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","debtorBalance":"@poor-1796077149#default","creditBalance":"@fees-1796077149#default","originTransactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","origin":{"type":"fee_charge","id":"3d8933f6-af56-5aa2-9843-d36f6bf02f49"},"assetCode":"BRL","seq":1,"openedAmount":"5","remaining":"5","entries":[{"kind":"opened","transactionId":"01a22e8a-5e8a-75b1-b53b-05c737e4249a","postingRef":"from:0:debit","amount":"5","appliedAt":"2026-11-30T22:19:09.855Z"}],"openedAt":"2026-11-30T22:19:09.855Z","createdAt":"2026-11-30T22:19:09.855Z","updatedAt":"2026-11-30T22:19:09.855Z"}`
)

func newTestFeeDebtsFacade(t *testing.T, srv *httptest.Server, enableIdempotency bool) *feeDebtsFacade {
	t.Helper()

	return newV2Services(newTestLedgerClient(t, srv), enableIdempotency).FeeDebts
}

func TestFeeDebtsFacade_List(t *testing.T) {
	t.Run("listagem-de-dividas", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fdListWithOpenTotal)

		list, err := newTestFeeDebtsFacade(t, srv, false).List(context.Background(), fdOrgID, fdLedgerID, models.FeeDebtsListOpts{
			AccountAlias: fdAlias,
			Status:       models.FeeDebtStatusOpen,
			OriginType:   models.FeeDebtOriginTypeFeeCharge,
			Limit:        1,
		})
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodGet, req.method)
		assert.Equal(t, fdDebtsURL, req.path)
		assert.Equal(t, url.Values{
			"account_alias": {fdAlias},
			"status":        {"open"},
			"origin_type":   {"fee_charge"},
			"limit":         {"1"},
		}, req.query)

		require.Len(t, list.Items, 1)
		debt := list.Items[0]
		assert.Equal(t, fdDebtID, debt.ID)
		assert.Equal(t, "@poor-1796077149#default", debt.DebtorBalance)
		assert.Equal(t, "@fees-1796077149#default", debt.CreditBalance)
		require.NotNil(t, debt.Origin)
		assert.Equal(t, models.FeeDebtOrigin{Type: models.FeeDebtOriginTypeFeeCharge, ID: "3d8933f6-af56-5aa2-9843-d36f6bf02f49"}, *debt.Origin)
		assert.Equal(t, "5", debt.OpenedAmount)
		assert.Equal(t, "5", debt.Remaining)
		require.Len(t, debt.Entries, 1)
		assert.Equal(t, models.FeeDebtEntryKindOpened, debt.Entries[0].Kind)
		assert.Equal(t, 1, list.Pagination.Limit)
	})

	t.Run("total-em-aberto-da-conta", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, fdListWithOpenTotal)

		list, err := newTestFeeDebtsFacade(t, srv, false).List(context.Background(), fdOrgID, fdLedgerID, models.FeeDebtsListOpts{AccountAlias: fdAlias})
		require.NoError(t, err)

		require.NotNil(t, list.OpenTotal)
		assert.Equal(t, "5", *list.OpenTotal)
		assert.Len(t, list.Items, 1)
	})

	t.Run("listagem-sem-total-em-aberto", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, fdListWithoutOptions)

		list, err := newTestFeeDebtsFacade(t, srv, false).List(context.Background(), fdOrgID, fdLedgerID, models.FeeDebtsListOpts{})
		require.NoError(t, err)

		assert.Nil(t, list.OpenTotal, "a response without openTotal must decode as absent, not zero")
		assert.Len(t, list.Items, 2)
	})

	t.Run("listagem-de-dividas-sem-opcoes", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fdListWithoutOptions)

		_, err := newTestFeeDebtsFacade(t, srv, false).List(context.Background(), fdOrgID, fdLedgerID, models.FeeDebtsListOpts{})
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, fdDebtsURL, req.path)
		assert.Empty(t, req.raw, "no options must send no query string")
	})

	t.Run("filtro-desconhecido-repassado", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fdListWithoutOptions)

		_, err := newTestFeeDebtsFacade(t, srv, false).List(context.Background(), fdOrgID, fdLedgerID, models.FeeDebtsListOpts{
			Status:     "written_off",
			OriginType: "loan_package",
		})
		require.NoError(t, err)

		assert.Equal(t, url.Values{"status": {"written_off"}, "origin_type": {"loan_package"}}, rec.only(t).query)
	})

	t.Run("balance key and cursor", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fdListLastPage)

		_, err := newTestFeeDebtsFacade(t, srv, false).List(context.Background(), fdOrgID, fdLedgerID, models.FeeDebtsListOpts{
			AccountAlias: fdAlias,
			BalanceKey:   "default",
			Cursor:       fdCursor1,
		})
		require.NoError(t, err)

		assert.Equal(t, url.Values{"account_alias": {fdAlias}, "balance_key": {"default"}, "cursor": {fdCursor1}}, rec.only(t).query)
	})
}

func TestFeeDebtsFacade_Get(t *testing.T) {
	t.Run("leitura-de-divida", func(t *testing.T) {
		var requestURI string

		rec, srv := newAPServerFunc(t, func(r *http.Request) (int, string) {
			requestURI = r.RequestURI

			return http.StatusOK, fdGetResponse
		})

		debt, err := newTestFeeDebtsFacade(t, srv, false).Get(context.Background(), fdOrgID, fdLedgerID, fdDebtID)
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodGet, req.method)
		assert.Equal(t, fdDebtURL, req.path)
		assert.Equal(t, fdDebtURL, requestURI, "the id travels raw, its colons not percent-encoded, as the server returned it")
		assert.Empty(t, req.raw)

		assert.Equal(t, fdDebtID, debt.ID)
		require.NotNil(t, debt.Origin)
		assert.Equal(t, models.FeeDebtOriginTypeFeeCharge, debt.Origin.Type)
		assert.Equal(t, "5", debt.Remaining)
		require.Len(t, debt.Entries, 1)
		assert.Equal(t, "from:0:debit", debt.Entries[0].PostingRef)
	})
}

// fdCursorServer answers the first request (no cursor) with first and any
// request carrying a cursor with next, and records every request.
func fdCursorServer(t *testing.T, first, next string) (*apServer, *httptest.Server) {
	t.Helper()

	return newAPServerFunc(t, func(r *http.Request) (int, string) {
		if r.URL.Query().Get("cursor") == "" {
			return http.StatusOK, first
		}

		return http.StatusOK, next
	})
}

func TestFeeDebtsFacade_Pages(t *testing.T) {
	t.Run("iteracao-de-dividas-encerra-no-cursor-vazio", func(t *testing.T) {
		rec, srv := fdCursorServer(t, fdListFirstPage, fdListLastPage)

		var ids []string
		for debt, err := range newTestFeeDebtsFacade(t, srv, false).All(context.Background(), fdOrgID, fdLedgerID, models.FeeDebtsListOpts{Limit: 1}) {
			require.NoError(t, err)

			ids = append(ids, debt.ID)
		}

		assert.Equal(t, []string{fdDebtID, "01a22e8a-5fee-7211-932e-544ce4e19b2a:from:0:debit"}, ids)

		got := rec.all()
		require.Len(t, got, 2)
		assert.Equal(t, url.Values{"limit": {"1"}}, got[0].query)
		assert.Equal(t, url.Values{"limit": {"1"}, "cursor": {fdCursor1}}, got[1].query)
	})

	t.Run("iteracao-de-dividas-encerra-no-cursor-repetido", func(t *testing.T) {
		// The second page echoes the cursor it was sent as its next_cursor.
		rec, srv := fdCursorServer(t, fdListFirstPage, fdListFirstPage)

		pages := 0
		for page, err := range newTestFeeDebtsFacade(t, srv, false).Pages(context.Background(), fdOrgID, fdLedgerID, models.FeeDebtsListOpts{Limit: 1}) {
			require.NoError(t, err)
			require.NotNil(t, page)

			pages++
		}

		assert.Equal(t, 2, pages)
		assert.Len(t, rec.all(), 2, "a repeated cursor ends the iteration instead of requesting the same page forever")
	})

	t.Run("iteracao-de-dividas-interrompida", func(t *testing.T) {
		rec, srv := fdCursorServer(t, fdListFirstPage, fdListLastPage)

		for page, err := range newTestFeeDebtsFacade(t, srv, false).Pages(context.Background(), fdOrgID, fdLedgerID, models.FeeDebtsListOpts{Limit: 1}) {
			require.NoError(t, err)
			require.Len(t, page.Items, 1)

			break
		}

		assert.Len(t, rec.all(), 1, "stopping on the first page makes no further request")
	})

	t.Run("pages carry the pagination of each response", func(t *testing.T) {
		_, srv := fdCursorServer(t, fdListFirstPage, fdListLastPage)

		var cursors []string
		for page, err := range newTestFeeDebtsFacade(t, srv, false).Pages(context.Background(), fdOrgID, fdLedgerID, models.FeeDebtsListOpts{Limit: 1}) {
			require.NoError(t, err)

			cursors = append(cursors, page.Pagination.NextCursor)
		}

		assert.Equal(t, []string{fdCursor1, ""}, cursors)
	})

	t.Run("an error ends the iteration once", func(t *testing.T) {
		rec, srv := newAPServerFunc(t, func(r *http.Request) (int, string) {
			if r.URL.Query().Get("cursor") == "" {
				return http.StatusOK, fdListFirstPage
			}

			return http.StatusNotFound, apErrPlanNotFound
		})

		var errs int
		for _, err := range newTestFeeDebtsFacade(t, srv, false).All(context.Background(), fdOrgID, fdLedgerID, models.FeeDebtsListOpts{Limit: 1}) {
			if err != nil {
				errs++
			}
		}

		assert.Equal(t, 1, errs)
		assert.Len(t, rec.all(), 2)
	})
}
