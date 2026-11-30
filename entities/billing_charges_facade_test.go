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
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// Identifiers of the captured exchanges below.
const (
	bcOrgID       = "01a22e8a-5bdf-7f09-ba81-3805d490fe3c"
	bcLedgerID    = "01a22e8a-5bed-7103-84d4-e2ef6e701c11"
	bcPackageID   = "01a22e8a-5d40-72b9-ac68-04830ab16073"
	bcChargeID    = "025b26df-e508-5289-a6b4-57f1f93e322d"
	bcTxID        = "01a22e8a-5f3d-765f-a3cd-8f8b3f246bc7"
	bcLedgerURL   = "/v2/organizations/" + bcOrgID + "/ledgers/" + bcLedgerID
	bcChargeURL   = bcLedgerURL + "/billing/charge"
	bcChargesURL  = bcLedgerURL + "/billing/charges"
	bcCancelURL   = bcChargesURL + "/" + bcChargeID + "/cancel"
	bcBatchCursor = "eyJpZCI6ImNoYXJnZTowMWEyMmU4YS01ZDQwLTcyYjktYWM2OC0wNDgzMGFiMTYwNzM6MDFhMjJlOGEtNWMyZS03M2ZjLTllYWYtZWY1MDU5NWM0MTEwIiwiZGlyZWN0aW9uIjoibmV4dCJ9"
	bcListCursor  = "eyJpZCI6Il9pZDowMjViMjZkZi1lNTA4LTUyODktYTZiNC01N2YxZjkzZTMyMmQiLCJkaXJlY3Rpb24iOiJuZXh0In0="
)

// The literals below are request and response bodies captured from a local
// Midaz ledger (develop, contract of 4.6.0), in compact form with the server's
// key order. Tests compare against them; none is produced by the SDK's own
// marshal.
const (
	// POST billing/charge with package A and limit 1, 200: one posted account, more remain
	bcFirstBatchRequest  = `{"period":"2026-11","billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","limit":1}`
	bcFirstBatchResponse = `{"period":"2026-11","items":[{"billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountAlias":"@cust-1796077149","status":"posted","transactionId":"01a22e8a-5f3d-765f-a3cd-8f8b3f246bc7","amount":"2","assetCode":"BRL"}],"hasMore":true,"nextCursor":"eyJpZCI6ImNoYXJnZTowMWEyMmU4YS01ZDQwLTcyYjktYWM2OC0wNDgzMGFiMTYwNzM6MDFhMjJlOGEtNWMyZS03M2ZjLTllYWYtZWY1MDU5NWM0MTEwIiwiZGlyZWN0aW9uIjoibmV4dCJ9"}`
	// POST billing/charge with the cursor of the first batch, 200: a refused account, none remains
	bcNextBatchRequest  = `{"period":"2026-11","billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","limit":1,"cursor":"eyJpZCI6ImNoYXJnZTowMWEyMmU4YS01ZDQwLTcyYjktYWM2OC0wNDgzMGFiMTYwNzM6MDFhMjJlOGEtNWMyZS03M2ZjLTllYWYtZWY1MDU5NWM0MTEwIiwiZGlyZWN0aW9uIjoibmV4dCJ9"}`
	bcNextBatchResponse = `{"period":"2026-11","items":[{"billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c7f-7772-a25c-e1f160e27a85","accountAlias":"@broke-1796077149","status":"refused","amount":"2","assetCode":"BRL","code":"0018"}],"hasMore":false}`
	// POST billing/charge of package A again, 200: the posted account answers replayed
	bcReplayedResponse = `{"period":"2026-11","items":[{"billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountAlias":"@cust-1796077149","status":"replayed","transactionId":"01a22e8a-5f3d-765f-a3cd-8f8b3f246bc7","amount":"2","assetCode":"BRL"},{"billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c7f-7772-a25c-e1f160e27a85","accountAlias":"@broke-1796077149","status":"refused","amount":"2","assetCode":"BRL","code":"0018"}],"hasMore":false}`
	// POST billing/charge of every package, 200: replayed, refused with code, and posted without a transaction
	bcAllPackagesResponse = `{"period":"2026-11","items":[{"billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountAlias":"@cust-1796077149","status":"replayed","transactionId":"01a22e8a-5f3d-765f-a3cd-8f8b3f246bc7","amount":"2","assetCode":"BRL"},{"billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c7f-7772-a25c-e1f160e27a85","accountAlias":"@broke-1796077149","status":"refused","amount":"2","assetCode":"BRL","code":"0018"},{"billingPackageId":"01a22e8a-5d4e-7506-98db-234c08ee7725","accountId":"01a22e8a-5c9b-7a41-b79a-4b812183376f","accountAlias":"@poor2-1796077149","status":"posted","amount":"4","assetCode":"BRL"}],"hasMore":false}`
	// GET billing/charges?period=2026-11&limit=1&billingPackageId=..., 200: first page with next_cursor
	bcListFirstPage = `{"items":[{"id":"025b26df-e508-5289-a6b4-57f1f93e322d","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountAlias":"@cust-1796077149","period":"2026-11","status":"posted","transactionId":"01a22e8a-5f3d-765f-a3cd-8f8b3f246bc7","amount":"2","assetCode":"BRL","createdAt":"2026-11-30T22:19:10.01Z","updatedAt":"2026-11-30T22:19:10.031Z"}],"limit":1,"next_cursor":"eyJpZCI6Il9pZDowMjViMjZkZi1lNTA4LTUyODktYTZiNC01N2YxZjkzZTMyMmQiLCJkaXJlY3Rpb24iOiJuZXh0In0="}`
	// GET billing/charges with that cursor, 200: last page without next_cursor
	bcListLastPage = `{"items":[{"id":"6259dbf5-6eb6-5eac-807a-073700aeffe2","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c7f-7772-a25c-e1f160e27a85","accountAlias":"@broke-1796077149","period":"2026-11","status":"refused","amount":"2","assetCode":"BRL","code":"0018","createdAt":"2026-11-30T22:19:10.041Z","updatedAt":"2026-11-30T22:19:10.282Z"}],"limit":1,"prev_cursor":"eyJpZCI6Il9pZDo2MjU5ZGJmNS02ZWI2LTVlYWMtODA3YS0wNzM3MDBhZWZmZTIiLCJkaXJlY3Rpb24iOiJwcmV2In0="}`
	// POST billing/charges/{id}/cancel of a charge with a transaction, 200
	bcCancelResponse = `{"id":"025b26df-e508-5289-a6b4-57f1f93e322d","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","billingPackageId":"01a22e8a-5d40-72b9-ac68-04830ab16073","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountAlias":"@cust-1796077149","period":"2026-11","status":"canceled","transactionId":"01a22e8a-5f3d-765f-a3cd-8f8b3f246bc7","amount":"2","assetCode":"BRL","createdAt":"2026-11-30T22:19:10.01Z","updatedAt":"2026-11-30T22:19:10.364Z","canceledAt":"2026-11-30T22:19:10.364Z"}`
	// 400/0082, future period
	bcErrFuturePeriod = `{"type":"https://errors.lerian.studio/v1/0082","title":"Invalid Query Parameter","status":400,"detail":"One or more query parameters are in an incorrect format. Please check the following parameters 'period' and ensure they meet the required format before trying again.","code":"0082","entityType":"BillingCharge"}`
	// 404/0007, billing charge not found
	bcErrChargeNotFound = `{"type":"https://errors.lerian.studio/v1/0007","title":"Entity Not Found","status":404,"detail":"No entity was found for the given ID. Please make sure to use the correct ID for the entity you are trying to manage.","code":"0007","entityType":"BillingCharge"}`
	// 409/0586, cancel of a refused charge
	bcErrNotPosted = `{"type":"https://errors.lerian.studio/v1/0586","title":"Billing Charge Not Posted","status":409,"detail":"The billing charge is not posted: it was refused, or a call is still posting it, so there is nothing to cancel. Nothing was changed.","code":"0586","entityType":"BillingCharge"}`
)

func newTestBillingChargesFacade(t *testing.T, srv *httptest.Server, enableIdempotency bool) *billingChargesFacade {
	t.Helper()

	return newV2Services(newTestLedgerClient(t, srv), enableIdempotency).BillingCharges
}

func TestBillingChargesFacade_List(t *testing.T) {
	t.Run("listagem-de-cobrancas-de-billing", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, bcListFirstPage)

		page, err := newTestBillingChargesFacade(t, srv, false).List(context.Background(), bcOrgID, bcLedgerID, models.BillingChargesListOpts{
			Period:           "2026-11",
			Limit:            1,
			BillingPackageID: bcPackageID,
		})
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodGet, req.method)
		assert.Equal(t, bcChargesURL, req.path)
		assert.Equal(t, url.Values{"period": {"2026-11"}, "limit": {"1"}, "billingPackageId": {bcPackageID}}, req.query)

		require.Len(t, page.Items, 1)
		assert.Equal(t, bcChargeID, page.Items[0].ID)
		assert.Equal(t, models.BillingChargeStatusPosted, page.Items[0].Status)
		require.NotNil(t, page.Items[0].TransactionID)
		assert.Equal(t, bcTxID, *page.Items[0].TransactionID)
		assert.Equal(t, bcListCursor, page.Pagination.NextCursor)
		assert.Equal(t, 1, page.Pagination.Limit)
	})

	t.Run("only the period", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, bcListLastPage)

		_, err := newTestBillingChargesFacade(t, srv, false).List(context.Background(), bcOrgID, bcLedgerID, models.BillingChargesListOpts{Period: "2026-11"})
		require.NoError(t, err)

		assert.Equal(t, "period=2026-11", rec.only(t).raw)
	})

	t.Run("listagem-de-billing-sem-periodo-recusada", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, bcListFirstPage)

		page, err := newTestBillingChargesFacade(t, srv, false).List(context.Background(), bcOrgID, bcLedgerID, models.BillingChargesListOpts{Limit: 1})
		require.Error(t, err)
		assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)
		assert.Contains(t, err.Error(), "period")
		assert.Nil(t, page)
		assert.Empty(t, rec.all(), "a locally refused listing must never reach the server")
	})
}

// bcCursorServer answers the first request (no cursor) with first and any
// request carrying a cursor with next, and records every request.
func bcCursorServer(t *testing.T, first, next string) (*apServer, *httptest.Server) {
	t.Helper()

	return newAPServerFunc(t, func(r *http.Request) (int, string) {
		if r.URL.Query().Get("cursor") == "" {
			return http.StatusOK, first
		}

		return http.StatusOK, next
	})
}

func TestBillingChargesFacade_Pages(t *testing.T) {
	opts := models.BillingChargesListOpts{Period: "2026-11", Limit: 1, BillingPackageID: bcPackageID}

	t.Run("iteracao-de-billing-encerra-no-cursor-vazio", func(t *testing.T) {
		rec, srv := bcCursorServer(t, bcListFirstPage, bcListLastPage)

		var ids []string
		for charge, err := range newTestBillingChargesFacade(t, srv, false).All(context.Background(), bcOrgID, bcLedgerID, opts) {
			require.NoError(t, err)

			ids = append(ids, charge.ID)
		}

		assert.Equal(t, []string{bcChargeID, "6259dbf5-6eb6-5eac-807a-073700aeffe2"}, ids)

		got := rec.all()
		require.Len(t, got, 2)
		assert.Empty(t, got[0].query.Get("cursor"))
		assert.Equal(t, url.Values{"period": {"2026-11"}, "limit": {"1"}, "billingPackageId": {bcPackageID}, "cursor": {bcListCursor}}, got[1].query)
	})

	t.Run("iteracao-de-billing-encerra-no-cursor-repetido", func(t *testing.T) {
		// The second page echoes the cursor it was sent as its next_cursor.
		rec, srv := bcCursorServer(t, bcListFirstPage, bcListFirstPage)

		pages := 0
		for _, err := range newTestBillingChargesFacade(t, srv, false).Pages(context.Background(), bcOrgID, bcLedgerID, opts) {
			require.NoError(t, err)

			pages++
		}

		assert.Equal(t, 2, pages)
		assert.Len(t, rec.all(), 2, "a repeated cursor ends the iteration instead of requesting the same page forever")
	})

	t.Run("iteracao-de-billing-interrompida", func(t *testing.T) {
		rec, srv := bcCursorServer(t, bcListFirstPage, bcListLastPage)

		for page, err := range newTestBillingChargesFacade(t, srv, false).Pages(context.Background(), bcOrgID, bcLedgerID, opts) {
			require.NoError(t, err)
			require.Len(t, page.Items, 1)

			break
		}

		assert.Len(t, rec.all(), 1, "stopping on the first page makes no further request")
	})

	t.Run("iterators refuse a missing period", func(t *testing.T) {
		rec, srv := bcCursorServer(t, bcListFirstPage, bcListLastPage)

		var errs int
		for _, err := range newTestBillingChargesFacade(t, srv, false).All(context.Background(), bcOrgID, bcLedgerID, models.BillingChargesListOpts{}) {
			require.Error(t, err)
			assert.True(t, sdkerrors.IsValidationError(err))

			errs++
		}

		assert.Equal(t, 1, errs)
		assert.Empty(t, rec.all())
	})
}
