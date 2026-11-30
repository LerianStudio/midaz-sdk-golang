// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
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
	// POST fee-debts/collect {"accountAlias":"@debtor-1796077149","maxAmount":"1.00"}, 200
	fdCollectWithCapResponse = `{"collected":"1","transactionId":"01a22e8a-63c2-7d63-a90f-6eead7288ecc"}`
	// POST fee-debts/collect on an account without debts, 200
	fdCollectNothingResponse = `{"collected":"0"}`
	// POST fee-debts/collect, same key and another maxAmount, 409/0084
	fdErrKeyInUse = `{"type":"https://errors.lerian.studio/v1/0084","title":"Duplicate Idempotency Key","status":409,"detail":"The idempotency key co-chave-1796077149 is held by a request that is still processing or by a different request. To retry the same request, wait and retry with the same key. Use a new key only for a different request.","code":"0084","entityType":"CreateOrCheckTransactionIdempotency"}`
	// GET fee-debts/{id} of a debt that does not exist, 404/0007
	fdErrDebtNotFound = `{"type":"https://errors.lerian.studio/v1/0007","title":"Entity Not Found","status":404,"detail":"No entity was found for the given ID. Please make sure to use the correct ID for the entity you are trying to manage.","code":"0007","entityType":"FeeDebt"}`
	// POST fee-debts/collect for an account that does not exist, 404/0007
	fdErrAccountNotFound = `{"type":"https://errors.lerian.studio/v1/0007","title":"Entity Not Found","status":404,"detail":"No entity was found for the given ID. Please make sure to use the correct ID for the entity you are trying to manage.","code":"0007","entityType":"Balance"}`
	// GET fee-debts?status=nao_existe, 400/0082
	fdErrInvalidQuery = `{"type":"https://errors.lerian.studio/v1/0082","title":"Invalid Query Parameter","status":400,"detail":"One or more query parameters are in an incorrect format. Please check the following parameters 'status' and ensure they meet the required format before trying again.","code":"0082","entityType":"FeeDebt"}`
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

	for _, body := range []string{`{"items":null,"limit":10}`, `{"items":[],"limit":10}`} {
		t.Run("empty page "+body, func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusOK, body)

			list, err := newTestFeeDebtsFacade(t, srv, false).List(context.Background(), fdOrgID, fdLedgerID, models.FeeDebtsListOpts{})
			require.NoError(t, err)

			assert.NotNil(t, list.Items, "an empty page reads as an empty, non-nil slice")
			assert.Empty(t, list.Items)
			assert.Equal(t, 10, list.Pagination.Limit)
			assert.Nil(t, list.OpenTotal)
		})
	}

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

// fdCursorServer answers the first request (no cursor) with the captured first
// page and any request carrying a cursor with next, and records every request.
func fdCursorServer(t *testing.T, next string) (*apServer, *httptest.Server) {
	t.Helper()

	return newAPServerFunc(t, func(r *http.Request) (int, string) {
		if r.URL.Query().Get("cursor") == "" {
			return http.StatusOK, fdListFirstPage
		}

		return http.StatusOK, next
	})
}

func TestFeeDebtsFacade_Pages(t *testing.T) {
	t.Run("iteracao-de-dividas-encerra-no-cursor-vazio", func(t *testing.T) {
		rec, srv := fdCursorServer(t, fdListLastPage)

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
		rec, srv := fdCursorServer(t, fdListFirstPage)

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
		rec, srv := fdCursorServer(t, fdListLastPage)

		for page, err := range newTestFeeDebtsFacade(t, srv, false).Pages(context.Background(), fdOrgID, fdLedgerID, models.FeeDebtsListOpts{Limit: 1}) {
			require.NoError(t, err)
			require.Len(t, page.Items, 1)

			break
		}

		assert.Len(t, rec.all(), 1, "stopping on the first page makes no further request")
	})

	t.Run("pages carry the pagination of each response", func(t *testing.T) {
		_, srv := fdCursorServer(t, fdListLastPage)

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

			return http.StatusNotFound, fdErrDebtNotFound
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

const fdDebtorAlias = "@debtor-1796077149"

// newRetryingFeeDebtsFacade builds the facade over a ledger client whose retry
// engine is ENABLED, so a request that is retryable is retried.
func newRetryingFeeDebtsFacade(t *testing.T, srv *httptest.Server, enableIdempotency bool) *feeDebtsFacade {
	t.Helper()

	planes, err := newPlaneClients(planeClientsConfig{
		ledgerURL: srv.URL,
		tracerURL: srv.URL + "/v1",
		auth: authRoundTripperConfig{
			tokenProvider: func(context.Context) (string, error) { return "tok-1", nil },
		},
		httpClient:   srv.Client(),
		retryOptions: fastRetryOpts(),
	})
	require.NoError(t, err)

	return newV2Services(planes.Ledger, enableIdempotency).FeeDebts
}

func TestFeeDebtsFacade_Collect(t *testing.T) {
	t.Run("coleta-com-teto", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fdCollectWithCapResponse)

		got, err := newTestFeeDebtsFacade(t, srv, false).Collect(context.Background(), fdOrgID, fdLedgerID,
			models.NewCollectFeeDebtsInput(fdDebtorAlias).WithMaxAmount("1.00"))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPost, req.method)
		assert.Equal(t, fdCollectURL, req.path)
		assert.Empty(t, req.raw)
		assert.JSONEq(t, `{"accountAlias":"@debtor-1796077149","maxAmount":"1.00"}`, req.body)

		tx := "01a22e8a-63c2-7d63-a90f-6eead7288ecc"
		assert.Equal(t, &models.FeeDebtCollection{Collected: "1", TransactionID: &tx}, got)
	})

	t.Run("corpo-de-coleta-enviado", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fdCollectWithCapResponse)

		_, err := newTestFeeDebtsFacade(t, srv, false).Collect(context.Background(), fdOrgID, fdLedgerID,
			models.NewCollectFeeDebtsInput(fdDebtorAlias).WithIdempotencyKey("co-chave-1"))
		require.NoError(t, err)

		req := rec.only(t)
		assert.JSONEq(t, `{"accountAlias":"@debtor-1796077149"}`, req.body, "only the alias, and the key never in the body")
		assert.Equal(t, []string{"co-chave-1"}, req.header.Values("X-Idempotency"))
	})

	t.Run("coleta-sem-nada-a-coletar", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, fdCollectNothingResponse)

		got, err := newTestFeeDebtsFacade(t, srv, false).Collect(context.Background(), fdOrgID, fdLedgerID,
			models.NewCollectFeeDebtsInput("@noplan-1796077149"))
		require.NoError(t, err)

		assert.Equal(t, "0", got.Collected)
		assert.Nil(t, got.TransactionID, "a response without transactionId must decode as absent")
	})
}

func TestFeeDebtsFacade_CollectIdempotency(t *testing.T) {
	t.Run("coleta-sem-chave-por-padrao", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fdCollectWithCapResponse)

		_, err := newTestFeeDebtsFacade(t, srv, false).Collect(context.Background(), fdOrgID, fdLedgerID,
			models.NewCollectFeeDebtsInput(fdDebtorAlias))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Empty(t, req.header.Values("X-Idempotency"))
		assert.Empty(t, req.header.Values("X-TTL"))
	})

	t.Run("a TTL without a key sends neither header", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fdCollectWithCapResponse)

		_, err := newTestFeeDebtsFacade(t, srv, false).Collect(sdkctx.WithIdempotencyTTL(context.Background(), 600), fdOrgID, fdLedgerID,
			models.NewCollectFeeDebtsInput(fdDebtorAlias))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Empty(t, req.header.Values("X-Idempotency"))
		assert.Empty(t, req.header.Values("X-TTL"))
	})

	t.Run("coleta-com-chave-do-input", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fdCollectWithCapResponse)
		ctx := sdkctx.WithIdempotencyTTL(sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), 600)

		_, err := newTestFeeDebtsFacade(t, srv, true).Collect(ctx, fdOrgID, fdLedgerID,
			models.NewCollectFeeDebtsInput(fdDebtorAlias).WithIdempotencyKey("input-key"))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, []string{"input-key"}, req.header.Values("X-Idempotency"))
		assert.Equal(t, []string{"600"}, req.header.Values("X-TTL"))
	})

	t.Run("key from the context", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fdCollectWithCapResponse)

		_, err := newTestFeeDebtsFacade(t, srv, false).Collect(sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), fdOrgID, fdLedgerID,
			models.NewCollectFeeDebtsInput(fdDebtorAlias))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, []string{"ctx-key"}, req.header.Values("X-Idempotency"))
		assert.Empty(t, req.header.Values("X-TTL"))
	})

	t.Run("coleta-com-chave-gerada", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fdCollectWithCapResponse)
		facade := newTestFeeDebtsFacade(t, srv, true)

		for range 2 {
			_, err := facade.Collect(context.Background(), fdOrgID, fdLedgerID, models.NewCollectFeeDebtsInput(fdDebtorAlias))
			require.NoError(t, err)
		}

		got := rec.all()
		require.Len(t, got, 2)

		first, second := got[0].header.Get("X-Idempotency"), got[1].header.Get("X-Idempotency")
		assert.NotEmpty(t, first)
		assert.NotEmpty(t, second)
		assert.NotEqual(t, first, second, "a generated key is new on every call")
	})

	t.Run("generation suppressed by the context", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fdCollectWithCapResponse)

		_, err := newTestFeeDebtsFacade(t, srv, true).Collect(sdkctx.WithoutAutoIdempotency(context.Background()), fdOrgID, fdLedgerID,
			models.NewCollectFeeDebtsInput(fdDebtorAlias))
		require.NoError(t, err)

		assert.Empty(t, rec.only(t).header.Values("X-Idempotency"))
	})
}

func TestFeeDebtsFacade_CollectRetry(t *testing.T) {
	t.Run("control: a read is retried on 503", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusServiceUnavailable, "")

		_, err := newRetryingFeeDebtsFacade(t, srv, false).Get(context.Background(), fdOrgID, fdLedgerID, fdDebtID)
		require.Error(t, err)
		assert.Greater(t, len(rec.all()), 1, "the retry engine must be on, or the write rows prove nothing")
	})

	t.Run("coleta-sem-chave-nao-e-repetida", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusServiceUnavailable, "")

		got, err := newRetryingFeeDebtsFacade(t, srv, false).Collect(context.Background(), fdOrgID, fdLedgerID,
			models.NewCollectFeeDebtsInput(fdDebtorAlias))
		require.Error(t, err)
		assert.Nil(t, got)
		assert.Equal(t, http.StatusServiceUnavailable, sdkerrors.GetStatusCode(err))
		assert.Len(t, rec.all(), 1, "a keyless collection is sent exactly once")
	})

	for _, tc := range []struct {
		name string
		ctx  context.Context
		gate bool
		in   *models.CollectFeeDebtsInput
	}{
		{"coleta-com-chave-e-repetida", context.Background(), false, models.NewCollectFeeDebtsInput(fdDebtorAlias).WithIdempotencyKey("co-chave-1")},
		{"generated key is retried", context.Background(), true, models.NewCollectFeeDebtsInput(fdDebtorAlias)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32

			rec, srv := newAPServerFunc(t, func(*http.Request) (int, string) {
				if calls.Add(1) == 1 {
					return http.StatusServiceUnavailable, ""
				}

				return http.StatusOK, fdCollectWithCapResponse
			})

			got, err := newRetryingFeeDebtsFacade(t, srv, tc.gate).Collect(tc.ctx, fdOrgID, fdLedgerID, tc.in)
			require.NoError(t, err)
			assert.Equal(t, "1", got.Collected)

			reqs := rec.all()
			require.Len(t, reqs, 2)
			assert.NotEmpty(t, reqs[0].header.Get("X-Idempotency"))
			assert.Equal(t, reqs[0].header.Values("X-Idempotency"), reqs[1].header.Values("X-Idempotency"), "the retry carries the same key")
			assert.Equal(t, reqs[0].body, reqs[1].body, "the retry carries the same body")
		})
	}
}

func TestFeeDebtsFacade_CollectConflictRetryFollowsTheMark(t *testing.T) {
	// A 409/0084 is retried only under the key the SDK minted for this call: the
	// claim is then this call's own earlier attempt. Under a caller's key the
	// claim may be another request, so the conflict is passed on.
	tests := []struct {
		name      string
		gate      bool
		in        *models.CollectFeeDebtsInput
		wantCalls int
		wantErr   bool
	}{
		{"generated key retries its own claim", true, models.NewCollectFeeDebtsInput(fdDebtorAlias), 2, false},
		{"caller key passes the conflict on", false, models.NewCollectFeeDebtsInput(fdDebtorAlias).WithIdempotencyKey("co-chave-1"), 1, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls atomic.Int32

			rec, srv := newAPServerFunc(t, func(*http.Request) (int, string) {
				if calls.Add(1) == 1 {
					return http.StatusConflict, fdErrKeyInUse
				}

				return http.StatusOK, fdCollectWithCapResponse
			})

			got, err := newRetryingFeeDebtsFacade(t, srv, tt.gate).Collect(context.Background(), fdOrgID, fdLedgerID, tt.in)
			assert.Len(t, rec.all(), tt.wantCalls)

			if !tt.wantErr {
				require.NoError(t, err)
				assert.Equal(t, "1", got.Collected)

				return
			}

			require.Error(t, err)
			assert.Nil(t, got)

			var sdkErr *sdkerrors.Error
			require.ErrorAs(t, err, &sdkErr)
			assert.Equal(t, http.StatusConflict, sdkerrors.GetStatusCode(err))
			assert.Equal(t, "0084", sdkErr.APICode)
		})
	}
}

// fdOperation is one of the three facade operations, called with three path
// values in the order its path takes them.
type fdOperation struct {
	name   string
	params [3]string
	call   func(ctx context.Context, f *feeDebtsFacade, org, ledger, id string) (bool, error)
}

func fdOperations() []fdOperation {
	ledger := [3]string{"orgID", "ledgerID", ""}

	return []fdOperation{
		{"List", ledger, func(ctx context.Context, f *feeDebtsFacade, org, ledger, _ string) (bool, error) {
			got, err := f.List(ctx, org, ledger, models.FeeDebtsListOpts{})
			return got == nil, err
		}},
		{"Get", [3]string{"orgID", "ledgerID", "id"}, func(ctx context.Context, f *feeDebtsFacade, org, ledger, id string) (bool, error) {
			got, err := f.Get(ctx, org, ledger, id)
			return got == nil, err
		}},
		{"Collect", ledger, func(ctx context.Context, f *feeDebtsFacade, org, ledger, _ string) (bool, error) {
			got, err := f.Collect(ctx, org, ledger, models.NewCollectFeeDebtsInput(fdDebtorAlias))
			return got == nil, err
		}},
	}
}

func TestFeeDebtsFacade_PathIDRefusals(t *testing.T) {
	// identificador-invalido-em-fee-debts
	valid := [3]string{fdOrgID, fdLedgerID, fdDebtID}

	for _, op := range fdOperations() {
		for position, param := range op.params {
			if param == "" {
				continue
			}

			for _, bad := range []string{"", "..", "a/b", "a%2Fb", " " + valid[position]} {
				t.Run(op.name+"/"+param+"="+strconv.Quote(bad), func(t *testing.T) {
					rec, srv := newAPServer(t, http.StatusOK, fdGetResponse)

					values := valid
					values[position] = bad

					isNil, err := op.call(context.Background(), newTestFeeDebtsFacade(t, srv, true), values[0], values[1], values[2])
					require.Error(t, err)
					assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)
					assert.Contains(t, err.Error(), param)
					assert.True(t, isNil)
					assert.Empty(t, rec.all(), "a refused path id must never reach the server")
				})
			}
		}
	}
}

func TestFeeDebtsFacade_LocalRefusals(t *testing.T) {
	tests := []struct {
		name      string
		call      func(ctx context.Context, f *feeDebtsFacade) (bool, error)
		wantField string
	}{
		{"opcoes-de-dividas-invalidas: negative limit", func(ctx context.Context, f *feeDebtsFacade) (bool, error) { //nolint:misspell // Portuguese spec scenario name
			got, err := f.List(ctx, fdOrgID, fdLedgerID, models.FeeDebtsListOpts{Limit: -1})
			return got == nil, err
		}, "limit"},
		{"opcoes-de-dividas-invalidas: limit 101", func(ctx context.Context, f *feeDebtsFacade) (bool, error) { //nolint:misspell // Portuguese spec scenario name
			got, err := f.List(ctx, fdOrgID, fdLedgerID, models.FeeDebtsListOpts{Limit: models.MaxLimit + 1})
			return got == nil, err
		}, "limit"},
		{"opcoes-de-dividas-invalidas: balance key without alias", func(ctx context.Context, f *feeDebtsFacade) (bool, error) { //nolint:misspell // Portuguese spec scenario name
			got, err := f.List(ctx, fdOrgID, fdLedgerID, models.FeeDebtsListOpts{BalanceKey: "default"})
			return got == nil, err
		}, "balance key"},
		{"input-de-coleta-invalido-recusado: nil input", func(ctx context.Context, f *feeDebtsFacade) (bool, error) {
			got, err := f.Collect(ctx, fdOrgID, fdLedgerID, nil)
			return got == nil, err
		}, "input cannot be nil"},
		{"input-de-coleta-invalido-recusado: no alias", func(ctx context.Context, f *feeDebtsFacade) (bool, error) {
			got, err := f.Collect(ctx, fdOrgID, fdLedgerID, models.NewCollectFeeDebtsInput(""))
			return got == nil, err
		}, "accountAlias"},
		{"input-de-coleta-invalido-recusado: alias of 101 characters", func(ctx context.Context, f *feeDebtsFacade) (bool, error) {
			got, err := f.Collect(ctx, fdOrgID, fdLedgerID, models.NewCollectFeeDebtsInput("@"+strings.Repeat("a", 100)))
			return got == nil, err
		}, "accountAlias"},
		{"input-de-coleta-invalido-recusado: balance key of 101 characters", func(ctx context.Context, f *feeDebtsFacade) (bool, error) {
			got, err := f.Collect(ctx, fdOrgID, fdLedgerID, models.NewCollectFeeDebtsInput(fdDebtorAlias).WithBalanceKey(strings.Repeat("b", 101)))
			return got == nil, err
		}, "balanceKey"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, fdCollectWithCapResponse)

			var isNil bool

			var err error

			require.NotPanics(t, func() {
				isNil, err = tt.call(sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), newTestFeeDebtsFacade(t, srv, true))
			})
			require.Error(t, err)
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)
			assert.Contains(t, err.Error(), tt.wantField)
			assert.True(t, isNil)
			assert.Empty(t, rec.all(), "a locally refused call must never reach the server")
		})
	}
}

func TestFeeDebtsFacade_IteratorsRefuseInvalidOptions(t *testing.T) {
	rec, srv := newAPServer(t, http.StatusOK, fdListFirstPage)

	var errs int
	for _, err := range newTestFeeDebtsFacade(t, srv, false).All(context.Background(), fdOrgID, fdLedgerID, models.FeeDebtsListOpts{Limit: -1}) {
		require.Error(t, err)
		assert.True(t, sdkerrors.IsValidationError(err))

		errs++
	}

	assert.Equal(t, 1, errs)
	assert.Empty(t, rec.all())
}

func TestFeeDebtsFacade_ServerRefusalsKeepStatusAndCode(t *testing.T) {
	// recusa-do-servidor-em-fee-debts
	tests := []struct {
		name     string
		status   int
		body     string
		wantCode string
		call     func(ctx context.Context, f *feeDebtsFacade) (bool, error)
	}{
		{"debt not found", http.StatusNotFound, fdErrDebtNotFound, "0007", func(ctx context.Context, f *feeDebtsFacade) (bool, error) {
			got, err := f.Get(ctx, fdOrgID, fdLedgerID, fdDebtID)
			return got == nil, err
		}},
		{"account not found", http.StatusNotFound, fdErrAccountNotFound, "0007", func(ctx context.Context, f *feeDebtsFacade) (bool, error) {
			got, err := f.Collect(ctx, fdOrgID, fdLedgerID, models.NewCollectFeeDebtsInput(fdDebtorAlias))
			return got == nil, err
		}},
		{"invalid query parameter", http.StatusBadRequest, fdErrInvalidQuery, "0082", func(ctx context.Context, f *feeDebtsFacade) (bool, error) {
			got, err := f.List(ctx, fdOrgID, fdLedgerID, models.FeeDebtsListOpts{Status: "nao_existe"})
			return got == nil, err
		}},
		{"key in use by another request", http.StatusConflict, fdErrKeyInUse, "0084", func(ctx context.Context, f *feeDebtsFacade) (bool, error) {
			got, err := f.Collect(ctx, fdOrgID, fdLedgerID, models.NewCollectFeeDebtsInput(fdDebtorAlias).WithMaxAmount("0.50").WithIdempotencyKey("co-chave-1"))
			return got == nil, err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, tt.status, tt.body)

			isNil, err := tt.call(context.Background(), newTestFeeDebtsFacade(t, srv, false))
			require.Error(t, err)

			var sdkErr *sdkerrors.Error
			require.ErrorAs(t, err, &sdkErr)
			assert.Equal(t, tt.status, sdkerrors.GetStatusCode(err))
			assert.Equal(t, tt.wantCode, sdkErr.APICode)
			assert.True(t, isNil)
			assert.Len(t, rec.all(), 1)
		})
	}
}

func TestFeeDebtsFacade_ServerWithoutTheRoute(t *testing.T) {
	// servidor-sem-a-rota-de-fee-debts: inferred, not executed against an older
	// server; the SDK passes the 404 on.
	for _, op := range fdOperations() {
		t.Run(op.name, func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusNotFound, "")

			isNil, err := op.call(context.Background(), newTestFeeDebtsFacade(t, srv, false), fdOrgID, fdLedgerID, fdDebtID)
			require.Error(t, err)
			assert.Equal(t, http.StatusNotFound, sdkerrors.GetStatusCode(err))
			assert.True(t, isNil)
		})
	}
}

func TestFeeDebtsFacade_EmptySuccessBody(t *testing.T) {
	// corpo-vazio-em-fee-debts: a 2xx without the resource is an error with a
	// nil result, never a zero model or an empty page.
	for _, op := range fdOperations() {
		for _, body := range []string{"", "null", "{}"} {
			t.Run(op.name+"/"+strconv.Quote(body), func(t *testing.T) {
				_, srv := newAPServer(t, http.StatusOK, body)

				isNil, err := op.call(context.Background(), newTestFeeDebtsFacade(t, srv, false), fdOrgID, fdLedgerID, fdDebtID)
				require.Error(t, err)
				assert.True(t, sdkerrors.IsResponseDecodeError(err), "want a response-decode error, got %v", err)
				assert.True(t, isNil, "the result must be nil alongside the error")
			})
		}
	}

	for _, body := range []string{"[]", `"page"`, `{"items":{}}`} {
		t.Run("List refuses "+strconv.Quote(body), func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusOK, body)

			got, err := newTestFeeDebtsFacade(t, srv, false).List(context.Background(), fdOrgID, fdLedgerID, models.FeeDebtsListOpts{})
			require.Error(t, err)
			assert.True(t, sdkerrors.IsResponseDecodeError(err), "want a response-decode error, got %v", err)
			assert.Nil(t, got)
		})
	}
}
