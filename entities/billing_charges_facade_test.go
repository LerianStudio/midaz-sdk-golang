// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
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

// newRetryingBillingChargesFacade builds the facade over a ledger client whose
// retry engine is ENABLED, so a request that is retryable is retried. The
// client gate is on, which must not matter to these keyless writes.
func newRetryingBillingChargesFacade(t *testing.T, srv *httptest.Server) *billingChargesFacade {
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

	return newV2Services(planes.Ledger, true).BillingCharges
}

func TestBillingChargesFacade_Charge(t *testing.T) {
	t.Run("primeiro-lote-com-contas-restantes", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, bcFirstBatchResponse)

		result, err := newTestBillingChargesFacade(t, srv, false).Charge(context.Background(), bcOrgID, bcLedgerID,
			models.NewChargeBillingInput("2026-11").WithBillingPackageID(bcPackageID).WithLimit(1))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPost, req.method)
		assert.Equal(t, bcChargeURL, req.path)
		assert.Empty(t, req.raw)
		assert.Equal(t, bcFirstBatchRequest, req.body)

		assert.Equal(t, "2026-11", result.Period)
		assert.True(t, result.HasMore)
		assert.Equal(t, bcBatchCursor, result.NextCursor)
		require.Len(t, result.Items, 1)
		assert.Equal(t, models.BillingChargeItemStatusPosted, result.Items[0].Status)
		require.NotNil(t, result.Items[0].TransactionID)
		assert.Equal(t, bcTxID, *result.Items[0].TransactionID)
	})

	t.Run("lote-seguinte-com-cursor", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, bcNextBatchResponse)

		result, err := newTestBillingChargesFacade(t, srv, false).Charge(context.Background(), bcOrgID, bcLedgerID,
			models.NewChargeBillingInput("2026-11").WithBillingPackageID(bcPackageID).WithLimit(1).WithCursor(bcBatchCursor))
		require.NoError(t, err)

		assert.Equal(t, bcNextBatchRequest, rec.only(t).body)
		assert.False(t, result.HasMore)
		assert.Empty(t, result.NextCursor)
		require.Len(t, result.Items, 1)
		assert.Equal(t, models.BillingChargeItemStatusRefused, result.Items[0].Status)
	})

	t.Run("corpo-de-cobranca-de-billing-enviado", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, bcAllPackagesResponse)

		_, err := newTestBillingChargesFacade(t, srv, false).Charge(context.Background(), bcOrgID, bcLedgerID,
			models.NewChargeBillingInput("2026-11"))
		require.NoError(t, err)

		assert.Equal(t, `{"period":"2026-11"}`, rec.only(t).body)
	})

	t.Run("conta-ja-cobrada-volta-replayed", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, bcReplayedResponse)

		result, err := newTestBillingChargesFacade(t, srv, false).Charge(context.Background(), bcOrgID, bcLedgerID,
			models.NewChargeBillingInput("2026-11").WithBillingPackageID(bcPackageID))
		require.NoError(t, err)

		require.Len(t, result.Items, 2)
		assert.Equal(t, models.BillingChargeItemStatusReplayed, result.Items[0].Status)
		require.NotNil(t, result.Items[0].TransactionID)
		assert.Equal(t, bcTxID, *result.Items[0].TransactionID)
	})

	t.Run("item-sem-transacao", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, bcAllPackagesResponse)

		result, err := newTestBillingChargesFacade(t, srv, false).Charge(context.Background(), bcOrgID, bcLedgerID,
			models.NewChargeBillingInput("2026-11"))
		require.NoError(t, err)

		require.Len(t, result.Items, 3)
		assert.Equal(t, models.BillingChargeItemStatusRefused, result.Items[1].Status)
		assert.Equal(t, "0018", result.Items[1].Code)
		assert.Nil(t, result.Items[1].TransactionID)
		assert.Equal(t, models.BillingChargeItemStatusPosted, result.Items[2].Status)
		assert.Nil(t, result.Items[2].TransactionID, "a posted item without transactionId is absent, not a pointer to an empty string")
	})
}

// bcWrite is one of the two billing charge writes, with the 200 body the
// server answers it with on success.
type bcWrite struct {
	name string
	body string
	call func(ctx context.Context, f *billingChargesFacade) error
}

func bcWrites() []bcWrite {
	return []bcWrite{
		{"Charge", bcFirstBatchResponse, func(ctx context.Context, f *billingChargesFacade) error {
			_, err := f.Charge(ctx, bcOrgID, bcLedgerID, models.NewChargeBillingInput("2026-11").WithLimit(1))
			return err
		}},
		{"Cancel", bcCancelResponse, func(ctx context.Context, f *billingChargesFacade) error {
			_, err := f.Cancel(ctx, bcOrgID, bcLedgerID, bcChargeID)
			return err
		}},
	}
}

func TestBillingChargesFacade_WritesSendNoIdempotencyKey(t *testing.T) {
	configs := []struct {
		name string
		ctx  context.Context
		gate bool
	}{
		{"billing-sem-chave-por-padrao", context.Background(), false},
		{"billing-sem-chave-com-a-opcao-ligada", sdkctx.WithIdempotencyTTL(sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), 600), true},
	}

	for _, cfg := range configs {
		for _, write := range bcWrites() {
			t.Run(cfg.name+"/"+write.name, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusOK, write.body)

				require.NoError(t, write.call(cfg.ctx, newTestBillingChargesFacade(t, srv, cfg.gate)))

				req := rec.only(t)
				assert.Empty(t, req.header.Values("X-Idempotency"), "billing charge writes never send X-Idempotency")
				assert.Empty(t, req.header.Values("X-TTL"))
			})
		}
	}
}

func TestBillingChargesFacade_WriteRetryIsNotAttempted(t *testing.T) {
	t.Run("control: a read is retried on 503", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusServiceUnavailable, "")

		_, err := newRetryingBillingChargesFacade(t, srv).List(context.Background(), bcOrgID, bcLedgerID, models.BillingChargesListOpts{Period: "2026-11"})
		require.Error(t, err)
		assert.Greater(t, len(rec.all()), 1, "the retry engine must be on, or the write rows prove nothing")
	})

	for _, write := range bcWrites() {
		t.Run("escrita-de-billing-nao-e-repetida/"+write.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusServiceUnavailable, "")

			err := write.call(sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), newRetryingBillingChargesFacade(t, srv))
			require.Error(t, err)
			assert.Equal(t, http.StatusServiceUnavailable, sdkerrors.GetStatusCode(err))
			assert.Len(t, rec.all(), 1, "a keyless billing charge write is sent exactly once")
		})
	}
}

func TestBillingChargesFacade_Cancel(t *testing.T) {
	t.Run("cancelamento-de-cobranca-de-billing", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, bcCancelResponse)

		charge, err := newTestBillingChargesFacade(t, srv, false).Cancel(context.Background(), bcOrgID, bcLedgerID, bcChargeID)
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPost, req.method)
		assert.Equal(t, bcCancelURL, req.path)
		assert.Empty(t, req.raw)
		assert.Empty(t, req.body, "the cancel carries no body")

		assert.Equal(t, bcChargeID, charge.ID)
		assert.Equal(t, models.BillingChargeStatusCanceled, charge.Status)
		require.NotNil(t, charge.CanceledAt)
		assert.Equal(t, "2026-11-30T22:19:10.364Z", charge.CanceledAt.Format("2006-01-02T15:04:05.000Z"))
		require.NotNil(t, charge.TransactionID)
		assert.Equal(t, bcTxID, *charge.TransactionID)
	})
}

// bcOperation is one of the three facade operations, called with three path
// values in the order its path takes them.
type bcOperation struct {
	name   string
	params [3]string
	call   func(ctx context.Context, f *billingChargesFacade, org, ledger, id string) (bool, error)
}

func bcOperations() []bcOperation {
	ledger := [3]string{"orgID", "ledgerID", ""}

	return []bcOperation{
		{"Charge", ledger, func(ctx context.Context, f *billingChargesFacade, org, ledger, _ string) (bool, error) {
			got, err := f.Charge(ctx, org, ledger, models.NewChargeBillingInput("2026-11"))
			return got == nil, err
		}},
		{"List", ledger, func(ctx context.Context, f *billingChargesFacade, org, ledger, _ string) (bool, error) {
			got, err := f.List(ctx, org, ledger, models.BillingChargesListOpts{Period: "2026-11"})
			return got == nil, err
		}},
		{"Cancel", [3]string{"orgID", "ledgerID", "id"}, func(ctx context.Context, f *billingChargesFacade, org, ledger, id string) (bool, error) {
			got, err := f.Cancel(ctx, org, ledger, id)
			return got == nil, err
		}},
	}
}

func TestBillingChargesFacade_PathIDRefusals(t *testing.T) {
	// identificador-invalido-em-billing-charges
	valid := [3]string{bcOrgID, bcLedgerID, bcChargeID}

	for _, op := range bcOperations() {
		for position, param := range op.params {
			if param == "" {
				continue
			}

			for _, bad := range []string{"", "..", "a/b", "a%2Fb", " " + valid[position]} {
				t.Run(op.name+"/"+param+"="+strconv.Quote(bad), func(t *testing.T) {
					rec, srv := newAPServer(t, http.StatusOK, bcCancelResponse)

					values := valid
					values[position] = bad

					isNil, err := op.call(context.Background(), newTestBillingChargesFacade(t, srv, true), values[0], values[1], values[2])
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

func TestBillingChargesFacade_LocalRefusals(t *testing.T) {
	// input-de-billing-invalido-recusado
	tests := []struct {
		name      string
		input     *models.ChargeBillingInput
		wantField string
	}{
		{"nil input", nil, "input cannot be nil"},
		{"no period", models.NewChargeBillingInput(""), "period"},
		{"period not YYYY-MM", models.NewChargeBillingInput("2026-13"), "period"},
		{"negative limit", models.NewChargeBillingInput("2026-11").WithLimit(-1), "limit"},
		{"limit 501", models.NewChargeBillingInput("2026-11").WithLimit(501), "limit"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, bcFirstBatchResponse)

			var got *models.BillingChargeResult

			var err error

			require.NotPanics(t, func() {
				got, err = newTestBillingChargesFacade(t, srv, true).Charge(context.Background(), bcOrgID, bcLedgerID, tt.input)
			})
			require.Error(t, err)
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)
			assert.Contains(t, err.Error(), tt.wantField)
			assert.Nil(t, got)
			assert.Empty(t, rec.all(), "a locally refused call must never reach the server")
		})
	}

	for _, tc := range []struct {
		name string
		opts models.BillingChargesListOpts
	}{
		{"list period not YYYY-MM", models.BillingChargesListOpts{Period: "2026-13"}},
		{"list limit 101", models.BillingChargesListOpts{Period: "2026-11", Limit: 101}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, bcListFirstPage)

			page, err := newTestBillingChargesFacade(t, srv, false).List(context.Background(), bcOrgID, bcLedgerID, tc.opts)
			require.Error(t, err)
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)
			assert.Nil(t, page)
			assert.Empty(t, rec.all())
		})
	}
}

func TestBillingChargesFacade_ServerRefusalsKeepStatusAndCode(t *testing.T) {
	// recusa-do-servidor-em-billing-charges
	tests := []struct {
		name     string
		status   int
		body     string
		wantCode string
		call     func(ctx context.Context, f *billingChargesFacade) (bool, error)
	}{
		{"future period", http.StatusBadRequest, bcErrFuturePeriod, "0082", func(ctx context.Context, f *billingChargesFacade) (bool, error) {
			got, err := f.Charge(ctx, bcOrgID, bcLedgerID, models.NewChargeBillingInput("2026-12"))
			return got == nil, err
		}},
		{"charge not found", http.StatusNotFound, bcErrChargeNotFound, "0007", func(ctx context.Context, f *billingChargesFacade) (bool, error) {
			got, err := f.Cancel(ctx, bcOrgID, bcLedgerID, bcChargeID)
			return got == nil, err
		}},
		{"charge not posted", http.StatusConflict, bcErrNotPosted, "0586", func(ctx context.Context, f *billingChargesFacade) (bool, error) {
			got, err := f.Cancel(ctx, bcOrgID, bcLedgerID, bcChargeID)
			return got == nil, err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, tt.status, tt.body)

			isNil, err := tt.call(context.Background(), newTestBillingChargesFacade(t, srv, false))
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

func TestBillingChargesFacade_ServerWithoutTheRoute(t *testing.T) {
	// servidor-sem-a-rota-de-billing-charges: inferred, not executed against an
	// older server; the SDK passes the 404 on.
	for _, op := range bcOperations() {
		t.Run(op.name, func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusNotFound, "")

			isNil, err := op.call(context.Background(), newTestBillingChargesFacade(t, srv, false), bcOrgID, bcLedgerID, bcChargeID)
			require.Error(t, err)
			assert.Equal(t, http.StatusNotFound, sdkerrors.GetStatusCode(err))
			assert.True(t, isNil)
		})
	}
}

func TestBillingChargesFacade_EmptySuccessBody(t *testing.T) {
	// corpo-vazio-em-billing-charges: a 2xx without the result is an error with
	// a nil result, never a zero model; the listing is refused the same way.
	for _, op := range bcOperations() {
		for _, body := range []string{"", "null", "{}"} {
			t.Run(op.name+"/"+strconv.Quote(body), func(t *testing.T) {
				_, srv := newAPServer(t, http.StatusOK, body)

				isNil, err := op.call(context.Background(), newTestBillingChargesFacade(t, srv, false), bcOrgID, bcLedgerID, bcChargeID)
				require.Error(t, err)
				assert.True(t, sdkerrors.IsResponseDecodeError(err), "want a response-decode error, got %v", err)
				assert.True(t, isNil, "the result must be nil alongside the error")
			})
		}
	}
}

// bcCountingTransportError fails every request with err, like
// transportErrorRoundTripper, and counts the attempts that reached it.
type bcCountingTransportError struct {
	err      error
	attempts *atomic.Int32
}

func (r bcCountingTransportError) RoundTrip(*http.Request) (*http.Response, error) {
	r.attempts.Add(1)

	return nil, r.err
}

// newBillingChargesOverFailingTransport builds the real plane chain (retry RT
// -> auth RT -> generated client) with the retry engine ENABLED over a
// transport that resets every connection.
func newBillingChargesOverFailingTransport(t *testing.T, attempts *atomic.Int32) *billingChargesFacade {
	t.Helper()

	planes, err := newPlaneClients(planeClientsConfig{
		ledgerURL: "http://ledger.test",
		tracerURL: "http://tracer.test/v1",
		auth: authRoundTripperConfig{
			tokenProvider: func(context.Context) (string, error) { return "tok-1", nil },
		},
		httpClient:   &http.Client{Transport: bcCountingTransportError{err: syscall.ECONNRESET, attempts: attempts}},
		retryOptions: fastRetryOpts(),
	})
	require.NoError(t, err)

	return newV2Services(planes.Ledger, true).BillingCharges
}

func TestBillingChargesFacade_TransportFailureIsNotRetried(t *testing.T) {
	t.Run("control: a read is retried on a reset connection", func(t *testing.T) {
		var attempts atomic.Int32

		_, err := newBillingChargesOverFailingTransport(t, &attempts).List(context.Background(), bcOrgID, bcLedgerID,
			models.BillingChargesListOpts{Period: "2026-11"})
		require.Error(t, err)
		assert.Greater(t, attempts.Load(), int32(1), "the retry engine must retry this failure, or the write rows prove nothing")
	})

	for _, write := range bcWrites() {
		t.Run("escrita-de-billing-nao-e-repetida/transport/"+write.name, func(t *testing.T) {
			var attempts atomic.Int32

			err := write.call(sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), newBillingChargesOverFailingTransport(t, &attempts))
			require.Error(t, err)
			assert.Equal(t, int32(1), attempts.Load(), "a keyless billing charge write reaches the transport exactly once")
		})
	}
}
