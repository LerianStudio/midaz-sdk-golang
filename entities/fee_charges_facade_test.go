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
	fcOrgID      = "01a22e8a-5bdf-7f09-ba81-3805d490fe3c"
	fcLedgerID   = "01a22e8a-5bed-7103-84d4-e2ef6e701c11"
	fcAccountID  = "01a22e8a-5c2e-73fc-9eaf-ef50595c4110"
	fcChargeID   = "f8d8977c-0a30-50ba-84c7-81b06522a8fa"
	fcChargesURL = "/v2/organizations/" + fcOrgID + "/ledgers/" + fcLedgerID + "/accounts/" + fcAccountID + "/fee-charges"
	fcChargeURL  = fcChargesURL + "/" + fcChargeID
	fcCancelURL  = fcChargeURL + "/cancel"
)

// The literals below are request and response bodies captured from a local
// Midaz ledger (develop, contract of 4.6.0), in compact form with the server's
// key order. Tests compare against them; none is produced by the SDK's own
// marshal.
const (
	// charge request with description, 201
	fcChargePaidRequest  = `{"serviceCodes":["EXTRATO"],"description":"Tarifas de servico de novembro"}`
	fcChargePaidResponse = `{"id":"f8d8977c-0a30-50ba-84c7-81b06522a8fa","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountPlanId":"01a22e8a-5d16-750e-aae9-da07e0c7b89e","accountPlanVersion":1,"description":"Tarifas de servico de novembro","items":[{"serviceCode":"EXTRATO","feeKey":"extrato","outcome":"charged","unit":1,"freeQuota":0,"amount":"3","status":"APPROVED"}],"totalAmount":"3","assetCode":"BRL","feeTransactionIds":["01a22e8a-5db7-7462-a6f1-bf2b178332d9"],"status":"APPROVED","period":"2026-11","createdAt":"2026-11-30T22:19:09.613Z"}`
	// charge on an account holding nothing for a deferrable fee, 201: DEFERRED, no fee transaction
	fcChargeDeferredResponse = `{"id":"3d8933f6-af56-5aa2-9843-d36f6bf02f49","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c4b-78c3-b1ac-95c6d6647de2","accountPlanId":"01a22e8a-5d16-750e-aae9-da07e0c7b89e","accountPlanVersion":1,"items":[{"serviceCode":"SEGUNDA_VIA","feeKey":"segundaVia","outcome":"charged","unit":1,"freeQuota":0,"amount":"5","status":"DEFERRED"}],"totalAmount":"5","assetCode":"BRL","feeTransactionIds":[],"status":"DEFERRED","period":"2026-11","createdAt":"2026-11-30T22:19:09.823Z"}`
	// charge on an account without a plan, 201: accountPlanId null, item not_covered
	fcChargeWithoutPlanResponse = `{"id":"846b948d-6481-538f-824f-ec02c9d206c3","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c64-7798-bfd5-5feeac818c22","accountPlanId":null,"accountPlanVersion":0,"items":[{"serviceCode":"EXTRATO","feeKey":"","outcome":"not_covered","unit":0,"freeQuota":0,"amount":"0","status":"APPROVED"}],"totalAmount":"0","assetCode":"BRL","feeTransactionIds":[],"status":"APPROVED","period":"2026-11","createdAt":"2026-11-30T22:19:09.887Z"}`
	// charge of two TALAO units under a free quota of 1, 201: one quota item
	fcChargeQuotaResponse = `{"id":"3dba98f1-0293-56d5-9cbd-950b0c32fce6","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountPlanId":"01a22e8a-5d16-750e-aae9-da07e0c7b89e","accountPlanVersion":1,"items":[{"serviceCode":"TALAO","feeKey":"talao","outcome":"quota","unit":1,"freeQuota":1,"amount":"0","status":"APPROVED"},{"serviceCode":"TALAO","feeKey":"talao","outcome":"charged","unit":2,"freeQuota":1,"amount":"2","status":"APPROVED"}],"totalAmount":"2","assetCode":"BRL","feeTransactionIds":["01a22e8a-5e1f-75df-a182-661ed5073b00"],"status":"APPROVED","period":"2026-11","createdAt":"2026-11-30T22:19:09.715Z"}`
	// GET fee-charges?limit=2&page=1&period=2026-11, 200: a full page
	fcListPage1Response = `{"items":[{"id":"b703af7f-434a-5334-9a04-0ea955959aa3","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountPlanId":"01a22e8a-5d16-750e-aae9-da07e0c7b89e","accountPlanVersion":1,"metadata":{"canal":"app"},"items":[{"serviceCode":"EXTRATO","feeKey":"extrato","outcome":"charged","unit":2,"freeQuota":0,"amount":"3","status":"APPROVED"}],"totalAmount":"3","assetCode":"BRL","feeTransactionIds":["01a22e8a-5e57-759d-96ca-2ac29f9d038c"],"status":"APPROVED","period":"2026-11","createdAt":"2026-11-30T22:19:09.768Z"},{"id":"3dba98f1-0293-56d5-9cbd-950b0c32fce6","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountPlanId":"01a22e8a-5d16-750e-aae9-da07e0c7b89e","accountPlanVersion":1,"items":[{"serviceCode":"TALAO","feeKey":"talao","outcome":"quota","unit":1,"freeQuota":1,"amount":"0","status":"APPROVED"},{"serviceCode":"TALAO","feeKey":"talao","outcome":"charged","unit":2,"freeQuota":1,"amount":"2","status":"APPROVED"}],"totalAmount":"2","assetCode":"BRL","feeTransactionIds":["01a22e8a-5e1f-75df-a182-661ed5073b00"],"status":"APPROVED","period":"2026-11","createdAt":"2026-11-30T22:19:09.715Z"}],"limit":2,"page":1}`
	// GET fee-charges?limit=2&page=2&period=2026-11, 200: the short page
	fcListPage2Response = `{"items":[{"id":"f8d8977c-0a30-50ba-84c7-81b06522a8fa","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountPlanId":"01a22e8a-5d16-750e-aae9-da07e0c7b89e","accountPlanVersion":1,"description":"Tarifas de servico de novembro","items":[{"serviceCode":"EXTRATO","feeKey":"extrato","outcome":"charged","unit":1,"freeQuota":0,"amount":"3","status":"APPROVED"}],"totalAmount":"3","assetCode":"BRL","feeTransactionIds":["01a22e8a-5db7-7462-a6f1-bf2b178332d9"],"status":"APPROVED","period":"2026-11","createdAt":"2026-11-30T22:19:09.613Z"}],"limit":2,"page":2}`
	// GET fee-charges/{id} of an active charge, 200: no canceledAt
	fcGetResponse = `{"id":"f8d8977c-0a30-50ba-84c7-81b06522a8fa","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountPlanId":"01a22e8a-5d16-750e-aae9-da07e0c7b89e","accountPlanVersion":1,"description":"Tarifas de servico de novembro","items":[{"serviceCode":"EXTRATO","feeKey":"extrato","outcome":"charged","unit":1,"freeQuota":0,"amount":"3","status":"APPROVED"}],"totalAmount":"3","assetCode":"BRL","feeTransactionIds":["01a22e8a-5db7-7462-a6f1-bf2b178332d9"],"status":"APPROVED","period":"2026-11","createdAt":"2026-11-30T22:19:09.613Z"}`
	// GET fee-charges/{id} after the cancel, 200: canceledAt
	fcGetCanceledResponse = `{"id":"f8d8977c-0a30-50ba-84c7-81b06522a8fa","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountPlanId":"01a22e8a-5d16-750e-aae9-da07e0c7b89e","accountPlanVersion":1,"description":"Tarifas de servico de novembro","items":[{"serviceCode":"EXTRATO","feeKey":"extrato","outcome":"charged","unit":1,"freeQuota":0,"amount":"3","status":"APPROVED"}],"totalAmount":"3","assetCode":"BRL","feeTransactionIds":["01a22e8a-5db7-7462-a6f1-bf2b178332d9"],"status":"APPROVED","period":"2026-11","createdAt":"2026-11-30T22:19:09.613Z","canceledAt":"2026-11-30T22:19:09.981Z"}`
	// POST fee-charges/{id}/cancel, 200
	fcCancelResponse = `{"id":"f8d8977c-0a30-50ba-84c7-81b06522a8fa","organizationId":"01a22e8a-5bdf-7f09-ba81-3805d490fe3c","ledgerId":"01a22e8a-5bed-7103-84d4-e2ef6e701c11","accountId":"01a22e8a-5c2e-73fc-9eaf-ef50595c4110","accountPlanId":"01a22e8a-5d16-750e-aae9-da07e0c7b89e","accountPlanVersion":1,"description":"Tarifas de servico de novembro","items":[{"serviceCode":"EXTRATO","feeKey":"extrato","outcome":"charged","unit":1,"freeQuota":0,"amount":"3","status":"APPROVED"}],"totalAmount":"3","assetCode":"BRL","feeTransactionIds":["01a22e8a-5db7-7462-a6f1-bf2b178332d9"],"status":"APPROVED","period":"2026-11","createdAt":"2026-11-30T22:19:09.613Z","canceledAt":"2026-11-30T22:19:09.981Z"}`
	// 422/0549, unknown service code
	fcErrUnknownServiceCode = `{"type":"https://errors.lerian.studio/v1/0549","title":"Service Code Unknown Error","status":422,"detail":"At least one service code is not declared by any account plan fee of the ledger. Nothing was charged; please check the service codes and try again.","code":"0549","entityType":"FeeCharge"}`
	// 409/0084, same key with another body
	fcErrKeyInUse = `{"type":"https://errors.lerian.studio/v1/0084","title":"Duplicate Idempotency Key","status":409,"detail":"The idempotency key fc-pago-1796077149 is held by a request that is still processing or by a different request. To retry the same request, wait and retry with the same key. Use a new key only for a different request.","code":"0084","entityType":"FeeCharge"}`
	// 400/0053, unknown field
	fcErrUnknownField = `{"type":"https://errors.lerian.studio/v1/0053","title":"Unexpected Fields in the Request","status":400,"detail":"The request body contains more fields than expected. Please send only the allowed fields as per the documentation. The unexpected fields are listed in the fields object.","errors":[{"message":"unexpected field","location":"foo","value":"bar"}],"code":"0053"}`
	// 404/0007, charge not found
	fcErrChargeNotFound = `{"type":"https://errors.lerian.studio/v1/0007","title":"Entity Not Found","status":404,"detail":"No entity was found for the given ID. Please make sure to use the correct ID for the entity you are trying to manage.","code":"0007","entityType":"FeeCharge"}`
)

func newTestFeeChargesFacade(t *testing.T, srv *httptest.Server, enableIdempotency bool) *feeChargesFacade {
	t.Helper()

	return newV2Services(newTestLedgerClient(t, srv), enableIdempotency).FeeCharges
}

func TestFeeChargesFacade_List(t *testing.T) {
	t.Run("listagem-de-cobrancas", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fcListPage2Response)

		page, err := newTestFeeChargesFacade(t, srv, false).List(context.Background(), fcOrgID, fcLedgerID, fcAccountID, models.FeeChargesListOpts{
			PageListOpts: models.PageListOpts{Limit: 2, Page: 2},
			Period:       "2026-11",
		})
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodGet, req.method)
		assert.Equal(t, fcChargesURL, req.path)
		assert.Equal(t, url.Values{"limit": {"2"}, "page": {"2"}, "period": {"2026-11"}}, req.query)

		require.Len(t, page.Items, 1)
		assert.Equal(t, fcChargeID, page.Items[0].ID)
		assert.Equal(t, "Tarifas de servico de novembro", page.Items[0].Description)
		assert.Equal(t, 2, page.Pagination.Limit)
		assert.Equal(t, 2, page.Pagination.Page)
		assert.Zero(t, page.Pagination.Total, "the listing carries no total")
	})

	t.Run("listagem-de-cobrancas-sem-opcoes", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fcListPage1Response)

		_, err := newTestFeeChargesFacade(t, srv, false).List(context.Background(), fcOrgID, fcLedgerID, fcAccountID, models.FeeChargesListOpts{})
		require.NoError(t, err)

		assert.Empty(t, rec.only(t).raw, "no options must send no query string")
	})

	t.Run("undocumented options are not sent", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fcListPage1Response)

		_, err := newTestFeeChargesFacade(t, srv, false).List(context.Background(), fcOrgID, fcLedgerID, fcAccountID, models.FeeChargesListOpts{
			PageListOpts: models.PageListOpts{SortDirection: models.SortDescending, StartDate: "2026-01-01", EndDate: "2026-01-31"},
		})
		require.NoError(t, err)

		assert.Empty(t, rec.only(t).raw)
	})
}

func TestFeeChargesFacade_Get(t *testing.T) {
	t.Run("leitura-de-cobranca", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fcGetResponse)

		charge, err := newTestFeeChargesFacade(t, srv, false).Get(context.Background(), fcOrgID, fcLedgerID, fcAccountID, fcChargeID)
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodGet, req.method)
		assert.Equal(t, fcChargeURL, req.path)
		assert.Empty(t, req.raw)

		assert.Equal(t, fcChargeID, charge.ID)
		assert.Equal(t, fcAccountID, charge.AccountID)
		assert.Equal(t, "3", charge.TotalAmount)
		assert.Equal(t, models.FeeChargeStatusApproved, charge.Status)
		assert.Equal(t, "2026-11", charge.Period)
		require.Len(t, charge.Items, 1)
		assert.Equal(t, models.FeeChargeItemOutcomeCharged, charge.Items[0].Outcome)
		assert.Equal(t, []string{"01a22e8a-5db7-7462-a6f1-bf2b178332d9"}, charge.FeeTransactionIDs)
	})

	t.Run("cobranca-cancelada-traz-a-data", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, fcGetCanceledResponse)

		charge, err := newTestFeeChargesFacade(t, srv, false).Get(context.Background(), fcOrgID, fcLedgerID, fcAccountID, fcChargeID)
		require.NoError(t, err)

		require.NotNil(t, charge.CanceledAt)
		assert.Equal(t, "2026-11-30T22:19:09.981Z", charge.CanceledAt.Format("2006-01-02T15:04:05.000Z"))
	})

	t.Run("cobranca-ativa-sem-data-de-cancelamento", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, fcGetResponse)

		charge, err := newTestFeeChargesFacade(t, srv, false).Get(context.Background(), fcOrgID, fcLedgerID, fcAccountID, fcChargeID)
		require.NoError(t, err)

		assert.Nil(t, charge.CanceledAt, "a response without canceledAt must decode as absent, not a zero time")
	})
}

func TestFeeChargesFacade_Pages(t *testing.T) {
	pageServer := func(t *testing.T) (*apServer, *httptest.Server) {
		t.Helper()

		return newAPServerFunc(t, func(r *http.Request) (int, string) {
			if r.URL.Query().Get("page") == "2" {
				return http.StatusOK, fcListPage2Response
			}

			return http.StatusOK, fcListPage1Response
		})
	}

	t.Run("iteracao-de-cobrancas-encerra-na-pagina-curta", func(t *testing.T) {
		rec, srv := pageServer(t)

		var ids []string
		for charge, err := range newTestFeeChargesFacade(t, srv, false).All(context.Background(), fcOrgID, fcLedgerID, fcAccountID, models.FeeChargesListOpts{
			PageListOpts: models.PageListOpts{Limit: 2},
		}) {
			require.NoError(t, err)

			ids = append(ids, charge.ID)
		}

		assert.Len(t, ids, 3)
		assert.Equal(t, fcChargeID, ids[2])

		got := rec.all()
		require.Len(t, got, 2)
		assert.Equal(t, url.Values{"limit": {"2"}, "page": {"1"}}, got[0].query)
		assert.Equal(t, url.Values{"limit": {"2"}, "page": {"2"}}, got[1].query)
	})

	t.Run("iteracao-de-cobrancas-interrompida", func(t *testing.T) {
		rec, srv := pageServer(t)

		for page, err := range newTestFeeChargesFacade(t, srv, false).Pages(context.Background(), fcOrgID, fcLedgerID, fcAccountID, models.FeeChargesListOpts{
			PageListOpts: models.PageListOpts{Limit: 2},
		}) {
			require.NoError(t, err)
			require.Len(t, page.Items, 2)

			break
		}

		assert.Len(t, rec.all(), 1, "stopping on the first page makes no further request")
	})

	t.Run("an exact multiple of the limit ends on an empty page", func(t *testing.T) {
		// Page 2 reuses the captured full page 1 with its page number changed,
		// and page 3 is the empty page the server answers past the last charge.
		page2 := strings.Replace(fcListPage1Response, `"page":1`, `"page":2`, 1)
		require.NotEqual(t, fcListPage1Response, page2)

		rec, srv := newAPServerFunc(t, func(r *http.Request) (int, string) {
			switch r.URL.Query().Get("page") {
			case "1":
				return http.StatusOK, fcListPage1Response
			case "2":
				return http.StatusOK, page2
			default:
				return http.StatusOK, `{"items":[],"limit":2,"page":3}`
			}
		})

		items := 0
		for _, err := range newTestFeeChargesFacade(t, srv, false).All(context.Background(), fcOrgID, fcLedgerID, fcAccountID, models.FeeChargesListOpts{
			PageListOpts: models.PageListOpts{Limit: 2},
		}) {
			require.NoError(t, err)

			items++
		}

		assert.Equal(t, 4, items, "every item of the two full pages is delivered")

		got := rec.all()
		require.Len(t, got, 3)
		assert.Equal(t, "3", got[2].query.Get("page"))
	})

	t.Run("stops when the server echoes no limit", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, `{"items":[`+fcGetResponse+`],"page":1}`)

		pages := 0
		for _, err := range newTestFeeChargesFacade(t, srv, false).Pages(context.Background(), fcOrgID, fcLedgerID, fcAccountID, models.FeeChargesListOpts{}) {
			require.NoError(t, err)

			pages++
		}

		assert.Equal(t, 1, pages)
		assert.Len(t, rec.all(), 1)
	})

	t.Run("starts at the caller page", func(t *testing.T) {
		rec, srv := pageServer(t)

		for _, err := range newTestFeeChargesFacade(t, srv, false).Pages(context.Background(), fcOrgID, fcLedgerID, fcAccountID, models.FeeChargesListOpts{
			PageListOpts: models.PageListOpts{Limit: 2, Page: 2},
		}) {
			require.NoError(t, err)
		}

		got := rec.all()
		require.Len(t, got, 1)
		assert.Equal(t, strconv.Itoa(2), got[0].query.Get("page"))
	})
}

// newRetryingFeeChargesFacade builds the facade over a ledger client whose
// retry engine is ENABLED, so a request that is retryable is retried.
func newRetryingFeeChargesFacade(t *testing.T, srv *httptest.Server, enableIdempotency bool) *feeChargesFacade {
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

	return newV2Services(planes.Ledger, enableIdempotency).FeeCharges
}

func TestFeeChargesFacade_Charge(t *testing.T) {
	t.Run("cobranca-paga", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, fcChargePaidResponse)

		charge, err := newTestFeeChargesFacade(t, srv, false).Charge(context.Background(), fcOrgID, fcLedgerID, fcAccountID,
			models.NewChargeServiceFeesInput("EXTRATO").
				WithDescription("Tarifas de servico de novembro").
				WithIdempotencyKey("fc-pago-1796077149"))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPost, req.method)
		assert.Equal(t, fcChargesURL, req.path)
		assert.Empty(t, req.raw)
		assert.JSONEq(t, fcChargePaidRequest, req.body)
		assert.Equal(t, []string{"fc-pago-1796077149"}, req.header.Values("X-Idempotency"))
		assert.Empty(t, req.header.Values("X-TTL"))

		assert.Equal(t, fcChargeID, charge.ID)
		require.Len(t, charge.Items, 1)
		assert.Equal(t, models.FeeChargeItemOutcomeCharged, charge.Items[0].Outcome)
		assert.Equal(t, "3", charge.TotalAmount)
		assert.Equal(t, "2026-11", charge.Period)
		assert.Equal(t, []string{"01a22e8a-5db7-7462-a6f1-bf2b178332d9"}, charge.FeeTransactionIDs)
		assert.Nil(t, charge.CanceledAt)
	})

	t.Run("corpo-de-cobranca-enviado", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, fcChargePaidResponse)

		_, err := newTestFeeChargesFacade(t, srv, false).Charge(context.Background(), fcOrgID, fcLedgerID, fcAccountID,
			models.NewChargeServiceFeesInput("EXTRATO").WithIdempotencyKey("fc-1"))
		require.NoError(t, err)

		assert.JSONEq(t, `{"serviceCodes":["EXTRATO"]}`, rec.only(t).body, "only the codes, and the key never in the body")
	})

	t.Run("cobranca-sem-transacao", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusCreated, fcChargeDeferredResponse)

		charge, err := newTestFeeChargesFacade(t, srv, false).Charge(context.Background(), fcOrgID, fcLedgerID, fcAccountID,
			models.NewChargeServiceFeesInput("SEGUNDA_VIA").WithIdempotencyKey("fc-2"))
		require.NoError(t, err)

		assert.NotNil(t, charge.FeeTransactionIDs)
		assert.Empty(t, charge.FeeTransactionIDs)
		assert.Equal(t, models.FeeChargeStatusDeferred, charge.Status)
	})

	t.Run("conta-sem-plano", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusCreated, fcChargeWithoutPlanResponse)

		charge, err := newTestFeeChargesFacade(t, srv, false).Charge(context.Background(), fcOrgID, fcLedgerID, fcAccountID,
			models.NewChargeServiceFeesInput("EXTRATO").WithIdempotencyKey("fc-3"))
		require.NoError(t, err)

		assert.Empty(t, charge.AccountPlanID)
		assert.Equal(t, "0", charge.TotalAmount)
		require.Len(t, charge.Items, 1)
		assert.Equal(t, models.FeeChargeItemOutcomeNotCovered, charge.Items[0].Outcome)
	})

	t.Run("item quota", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, fcChargeQuotaResponse)

		charge, err := newTestFeeChargesFacade(t, srv, false).Charge(context.Background(), fcOrgID, fcLedgerID, fcAccountID,
			models.NewChargeServiceFeesInput("TALAO", "TALAO").WithIdempotencyKey("fc-4"))
		require.NoError(t, err)

		assert.JSONEq(t, `{"serviceCodes":["TALAO","TALAO"]}`, rec.only(t).body)
		require.Len(t, charge.Items, 2)
		assert.Equal(t, models.FeeChargeItemOutcomeQuota, charge.Items[0].Outcome)
		assert.Equal(t, models.FeeChargeItemOutcomeCharged, charge.Items[1].Outcome)
	})
}

func TestFeeChargesFacade_ChargeIdempotency(t *testing.T) {
	charge := func(t *testing.T, ctx context.Context, gate bool, input *models.ChargeServiceFeesInput) (*apServer, *models.FeeCharge, error) {
		t.Helper()

		rec, srv := newAPServer(t, http.StatusCreated, fcChargePaidResponse)
		got, err := newTestFeeChargesFacade(t, srv, gate).Charge(ctx, fcOrgID, fcLedgerID, fcAccountID, input)

		return rec, got, err
	}

	t.Run("chave-do-input", func(t *testing.T) {
		rec, _, err := charge(t, sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), false,
			models.NewChargeServiceFeesInput("EXTRATO").WithIdempotencyKey("input-key"))
		require.NoError(t, err)

		assert.Equal(t, []string{"input-key"}, rec.only(t).header.Values("X-Idempotency"))
	})

	t.Run("chave-do-contexto", func(t *testing.T) {
		rec, _, err := charge(t, sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), false,
			models.NewChargeServiceFeesInput("EXTRATO"))
		require.NoError(t, err)

		assert.Equal(t, []string{"ctx-key"}, rec.only(t).header.Values("X-Idempotency"))
	})

	t.Run("chave-gerada-com-a-opcao-ligada", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, fcChargePaidResponse)
		facade := newTestFeeChargesFacade(t, srv, true)

		for range 2 {
			_, err := facade.Charge(context.Background(), fcOrgID, fcLedgerID, fcAccountID, models.NewChargeServiceFeesInput("EXTRATO"))
			require.NoError(t, err)
		}

		got := rec.all()
		require.Len(t, got, 2)

		first, second := got[0].header.Get("X-Idempotency"), got[1].header.Get("X-Idempotency")
		assert.NotEmpty(t, first)
		assert.NotEmpty(t, second)
		assert.NotEqual(t, first, second, "a generated key is new on every call")
	})

	t.Run("X-TTL is never sent", func(t *testing.T) {
		ctx := sdkctx.WithIdempotencyTTL(sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), 600)

		rec, _, err := charge(t, ctx, true, models.NewChargeServiceFeesInput("EXTRATO"))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, []string{"ctx-key"}, req.header.Values("X-Idempotency"))
		assert.Empty(t, req.header.Values("X-TTL"), "the server reads no X-TTL on this route")
	})

	// A blank key, from the input or the context, refuses the charge like a
	// missing one: it is not sent, and it does not fall through to the next
	// source.
	for _, tc := range []struct {
		name  string
		ctx   context.Context
		gate  bool
		input *models.ChargeServiceFeesInput
	}{
		{"cobranca-sem-chave-recusada", context.Background(), false, models.NewChargeServiceFeesInput("EXTRATO")},
		{"generation suppressed by the context", sdkctx.WithoutAutoIdempotency(context.Background()), true, models.NewChargeServiceFeesInput("EXTRATO")},
		{"blank input key beside a context key", sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), false,
			models.NewChargeServiceFeesInput("EXTRATO").WithIdempotencyKey("  ")},
		{"blank input key with generation on", sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), true,
			models.NewChargeServiceFeesInput("EXTRATO").WithIdempotencyKey("  ")},
		{"blank context key", sdkctx.WithIdempotencyKey(context.Background(), "  "), false, models.NewChargeServiceFeesInput("EXTRATO")},
		{"blank context key with generation on", sdkctx.WithIdempotencyKey(context.Background(), "  "), true, models.NewChargeServiceFeesInput("EXTRATO")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec, got, err := charge(t, tc.ctx, tc.gate, tc.input)
			require.Error(t, err)
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)

			for _, want := range []string{
				"IdempotencyKey is required",
				"ChargeServiceFeesInput.IdempotencyKey",
				"WithIdempotencyKey",
				"sdkctx.WithIdempotencyKey",
				"midaz.WithIdempotency(true)",
			} {
				assert.Contains(t, err.Error(), want)
			}

			assert.Nil(t, got)
			assert.Empty(t, rec.all(), "a charge without a key must never reach the server")
		})
	}
}

func TestFeeChargesFacade_ChargeRefusalOrder(t *testing.T) {
	// Path ids are checked first, then the input, then the key.
	tests := []struct {
		name    string
		account string
		input   *models.ChargeServiceFeesInput
		want    string
	}{
		{"path id before input", "", nil, "missing required parameter: accountID"},
		{"nil input before key", fcAccountID, nil, "input cannot be nil"},
		{"input before key", fcAccountID, models.NewChargeServiceFeesInput(), "serviceCodes"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusCreated, fcChargePaidResponse)

			var err error

			require.NotPanics(t, func() {
				_, err = newTestFeeChargesFacade(t, srv, false).Charge(context.Background(), fcOrgID, fcLedgerID, tt.account, tt.input)
			})
			require.Error(t, err)
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)
			assert.Contains(t, err.Error(), tt.want)
			assert.NotContains(t, err.Error(), "IdempotencyKey")
			assert.Empty(t, rec.all())
		})
	}
}

func TestFeeChargesFacade_ChargeRetry(t *testing.T) {
	t.Run("cobranca-repetida-com-a-mesma-chave", func(t *testing.T) {
		var calls atomic.Int32

		rec, srv := newAPServerFunc(t, func(*http.Request) (int, string) {
			if calls.Add(1) == 1 {
				return http.StatusServiceUnavailable, ""
			}

			return http.StatusCreated, fcChargePaidResponse
		})

		charge, err := newRetryingFeeChargesFacade(t, srv, false).Charge(context.Background(), fcOrgID, fcLedgerID, fcAccountID,
			models.NewChargeServiceFeesInput("EXTRATO").WithDescription("Tarifas de servico de novembro").WithIdempotencyKey("fc-pago-1796077149"))
		require.NoError(t, err)
		assert.Equal(t, fcChargeID, charge.ID)

		got := rec.all()
		require.Len(t, got, 2)

		for _, req := range got {
			assert.Equal(t, []string{"fc-pago-1796077149"}, req.header.Values("X-Idempotency"))
			assert.JSONEq(t, fcChargePaidRequest, req.body)
		}
	})

	t.Run("a generated key is retried with the same key and body", func(t *testing.T) {
		var calls atomic.Int32

		rec, srv := newAPServerFunc(t, func(*http.Request) (int, string) {
			if calls.Add(1) == 1 {
				return http.StatusServiceUnavailable, ""
			}

			return http.StatusCreated, fcChargePaidResponse
		})

		charge, err := newRetryingFeeChargesFacade(t, srv, true).Charge(context.Background(), fcOrgID, fcLedgerID, fcAccountID,
			models.NewChargeServiceFeesInput("EXTRATO").WithDescription("Tarifas de servico de novembro"))
		require.NoError(t, err)
		assert.Equal(t, fcChargeID, charge.ID)

		got := rec.all()
		require.Len(t, got, 2)
		assert.NotEmpty(t, got[0].header.Get("X-Idempotency"))
		assert.Equal(t, got[0].header.Values("X-Idempotency"), got[1].header.Values("X-Idempotency"))
		assert.JSONEq(t, fcChargePaidRequest, got[0].body)
		assert.Equal(t, got[0].body, got[1].body)
	})

	t.Run("a generated key retries its own 409/0084", func(t *testing.T) {
		var calls atomic.Int32

		rec, srv := newAPServerFunc(t, func(*http.Request) (int, string) {
			if calls.Add(1) == 1 {
				return http.StatusConflict, fcErrKeyInUse
			}

			return http.StatusCreated, fcChargePaidResponse
		})

		_, err := newRetryingFeeChargesFacade(t, srv, true).Charge(context.Background(), fcOrgID, fcLedgerID, fcAccountID,
			models.NewChargeServiceFeesInput("EXTRATO"))
		require.NoError(t, err)

		got := rec.all()
		require.Len(t, got, 2)
		assert.Equal(t, got[0].header.Values("X-Idempotency"), got[1].header.Values("X-Idempotency"))
	})

	t.Run("a caller key passes 409/0084 on", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusConflict, fcErrKeyInUse)

		got, err := newRetryingFeeChargesFacade(t, srv, false).Charge(context.Background(), fcOrgID, fcLedgerID, fcAccountID,
			models.NewChargeServiceFeesInput("EXTRATO").WithIdempotencyKey("fc-1"))
		require.Error(t, err)
		assert.Nil(t, got)

		var sdkErr *sdkerrors.Error
		require.ErrorAs(t, err, &sdkErr)
		assert.Equal(t, "0084", sdkErr.APICode)
		assert.Len(t, rec.all(), 1)
	})
}

func TestFeeChargesFacade_Cancel(t *testing.T) {
	t.Run("cancelamento-de-cobranca", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fcCancelResponse)

		charge, err := newTestFeeChargesFacade(t, srv, false).Cancel(context.Background(), fcOrgID, fcLedgerID, fcAccountID, fcChargeID)
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPost, req.method)
		assert.Equal(t, fcCancelURL, req.path)
		assert.Empty(t, req.raw)
		assert.Empty(t, req.body, "the cancel carries no body")

		assert.Equal(t, fcChargeID, charge.ID)
		require.NotNil(t, charge.CanceledAt)
		assert.Equal(t, "2026-11-30T22:19:09.981Z", charge.CanceledAt.Format("2006-01-02T15:04:05.000Z"))
	})

	for _, tc := range []struct {
		name string
		ctx  context.Context
		gate bool
	}{
		{"without key by default", context.Background(), false},
		{"cancelamento-de-cobranca-sem-chave", sdkctx.WithIdempotencyTTL(sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), 600), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, fcCancelResponse)

			_, err := newTestFeeChargesFacade(t, srv, tc.gate).Cancel(tc.ctx, fcOrgID, fcLedgerID, fcAccountID, fcChargeID)
			require.NoError(t, err)

			req := rec.only(t)
			assert.Empty(t, req.header.Values("X-Idempotency"), "a fee charge cancel never sends X-Idempotency")
			assert.Empty(t, req.header.Values("X-TTL"))
		})
	}
}

func TestFeeChargesFacade_CancelRetry(t *testing.T) {
	t.Run("control: a read is retried on 503", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusServiceUnavailable, "")

		_, err := newRetryingFeeChargesFacade(t, srv, true).Get(context.Background(), fcOrgID, fcLedgerID, fcAccountID, fcChargeID)
		require.Error(t, err)
		assert.Greater(t, len(rec.all()), 1, "the retry engine must be on, or the cancel row proves nothing")
	})

	t.Run("cancelamento-de-cobranca-nao-e-repetido", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusServiceUnavailable, "")

		got, err := newRetryingFeeChargesFacade(t, srv, true).Cancel(sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"),
			fcOrgID, fcLedgerID, fcAccountID, fcChargeID)
		require.Error(t, err)
		assert.Nil(t, got)
		assert.Equal(t, http.StatusServiceUnavailable, sdkerrors.GetStatusCode(err))
		assert.Len(t, rec.all(), 1, "a keyless fee charge cancel is sent exactly once")
	})
}

// fcOperation is one of the four facade operations, called with four path
// values in the order its path takes them.
type fcOperation struct {
	name   string
	params [4]string
	call   func(ctx context.Context, f *feeChargesFacade, org, ledger, account, id string) (bool, error)
}

func fcOperations() []fcOperation {
	account := [4]string{"orgID", "ledgerID", "accountID", ""}
	charge := [4]string{"orgID", "ledgerID", "accountID", "id"}

	return []fcOperation{
		{"Charge", account, func(ctx context.Context, f *feeChargesFacade, org, ledger, accountID, _ string) (bool, error) {
			got, err := f.Charge(ctx, org, ledger, accountID, models.NewChargeServiceFeesInput("EXTRATO").WithIdempotencyKey("fc-1"))
			return got == nil, err
		}},
		{"List", account, func(ctx context.Context, f *feeChargesFacade, org, ledger, accountID, _ string) (bool, error) {
			got, err := f.List(ctx, org, ledger, accountID, models.FeeChargesListOpts{})
			return got == nil, err
		}},
		{"Get", charge, func(ctx context.Context, f *feeChargesFacade, org, ledger, accountID, id string) (bool, error) {
			got, err := f.Get(ctx, org, ledger, accountID, id)
			return got == nil, err
		}},
		{"Cancel", charge, func(ctx context.Context, f *feeChargesFacade, org, ledger, accountID, id string) (bool, error) {
			got, err := f.Cancel(ctx, org, ledger, accountID, id)
			return got == nil, err
		}},
	}
}

func TestFeeChargesFacade_PathIDRefusals(t *testing.T) {
	// identificador-invalido-em-fee-charges
	valid := [4]string{fcOrgID, fcLedgerID, fcAccountID, fcChargeID}

	for _, op := range fcOperations() {
		for position, param := range op.params {
			if param == "" {
				continue
			}

			for _, bad := range []string{"", "..", "a/b", "a%2Fb", " " + valid[position]} {
				t.Run(op.name+"/"+param+"="+strconv.Quote(bad), func(t *testing.T) {
					rec, srv := newAPServer(t, http.StatusOK, fcGetResponse)

					values := valid
					values[position] = bad

					isNil, err := op.call(context.Background(), newTestFeeChargesFacade(t, srv, true), values[0], values[1], values[2], values[3])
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

func TestFeeChargesFacade_LocalRefusals(t *testing.T) {
	tooMany := make([]string, 101)
	for i := range tooMany {
		tooMany[i] = "EXTRATO"
	}

	tests := []struct {
		name      string
		call      func(ctx context.Context, f *feeChargesFacade) (bool, error)
		wantField string
	}{
		{"input-de-cobranca-invalido-recusado: nil input", func(ctx context.Context, f *feeChargesFacade) (bool, error) {
			got, err := f.Charge(ctx, fcOrgID, fcLedgerID, fcAccountID, nil)
			return got == nil, err
		}, "input cannot be nil"},
		{"input-de-cobranca-invalido-recusado: no service codes", func(ctx context.Context, f *feeChargesFacade) (bool, error) {
			got, err := f.Charge(ctx, fcOrgID, fcLedgerID, fcAccountID, models.NewChargeServiceFeesInput())
			return got == nil, err
		}, "serviceCodes"},
		{"input-de-cobranca-invalido-recusado: 101 service codes", func(ctx context.Context, f *feeChargesFacade) (bool, error) {
			got, err := f.Charge(ctx, fcOrgID, fcLedgerID, fcAccountID, models.NewChargeServiceFeesInput(tooMany...))
			return got == nil, err
		}, "serviceCodes"},
		{"input-de-cobranca-invalido-recusado: description of 257 characters", func(ctx context.Context, f *feeChargesFacade) (bool, error) {
			got, err := f.Charge(ctx, fcOrgID, fcLedgerID, fcAccountID, models.NewChargeServiceFeesInput("EXTRATO").WithDescription(strings.Repeat("a", 257)))
			return got == nil, err
		}, "description"},
		{"opcoes-de-listagem-invalidas: period 2026-13", func(ctx context.Context, f *feeChargesFacade) (bool, error) { //nolint:misspell // Portuguese spec scenario name
			got, err := f.List(ctx, fcOrgID, fcLedgerID, fcAccountID, models.FeeChargesListOpts{Period: "2026-13"})
			return got == nil, err
		}, "period"},
		{"opcoes-de-listagem-invalidas: limit 101", func(ctx context.Context, f *feeChargesFacade) (bool, error) { //nolint:misspell // Portuguese spec scenario name
			got, err := f.List(ctx, fcOrgID, fcLedgerID, fcAccountID, models.FeeChargesListOpts{PageListOpts: models.PageListOpts{Limit: 101}})
			return got == nil, err
		}, "limit"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusCreated, fcChargePaidResponse)

			var isNil bool

			var err error

			require.NotPanics(t, func() {
				isNil, err = tt.call(sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), newTestFeeChargesFacade(t, srv, true))
			})
			require.Error(t, err)
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)
			assert.Contains(t, err.Error(), tt.wantField)
			assert.True(t, isNil)
			assert.Empty(t, rec.all(), "a locally refused call must never reach the server")
		})
	}
}

func TestFeeChargesFacade_IteratorsRefuseInvalidOptions(t *testing.T) {
	rec, srv := newAPServer(t, http.StatusOK, fcListPage1Response)

	var errs int
	for _, err := range newTestFeeChargesFacade(t, srv, false).All(context.Background(), fcOrgID, fcLedgerID, fcAccountID, models.FeeChargesListOpts{Period: "2026-13"}) {
		require.Error(t, err)
		assert.True(t, sdkerrors.IsValidationError(err))

		errs++
	}

	assert.Equal(t, 1, errs)
	assert.Empty(t, rec.all())
}

func TestFeeChargesFacade_ServerRefusalsKeepStatusAndCode(t *testing.T) {
	// recusa-do-servidor-em-fee-charges
	chargeCall := func(ctx context.Context, f *feeChargesFacade) (bool, error) {
		got, err := f.Charge(ctx, fcOrgID, fcLedgerID, fcAccountID, models.NewChargeServiceFeesInput("EXTRATO").WithIdempotencyKey("fc-1"))
		return got == nil, err
	}

	tests := []struct {
		name     string
		status   int
		body     string
		wantCode string
		call     func(ctx context.Context, f *feeChargesFacade) (bool, error)
	}{
		{"unknown service code", http.StatusUnprocessableEntity, fcErrUnknownServiceCode, "0549", chargeCall},
		{"key in use by another request", http.StatusConflict, fcErrKeyInUse, "0084", chargeCall},
		{"unknown field", http.StatusBadRequest, fcErrUnknownField, "0053", chargeCall},
		{"charge not found on read", http.StatusNotFound, fcErrChargeNotFound, "0007", func(ctx context.Context, f *feeChargesFacade) (bool, error) {
			got, err := f.Get(ctx, fcOrgID, fcLedgerID, fcAccountID, fcChargeID)
			return got == nil, err
		}},
		{"charge not found on cancel", http.StatusNotFound, fcErrChargeNotFound, "0007", func(ctx context.Context, f *feeChargesFacade) (bool, error) {
			got, err := f.Cancel(ctx, fcOrgID, fcLedgerID, fcAccountID, fcChargeID)
			return got == nil, err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, tt.status, tt.body)

			isNil, err := tt.call(context.Background(), newTestFeeChargesFacade(t, srv, false))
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

func TestFeeChargesFacade_ServerWithoutTheRoute(t *testing.T) {
	// servidor-sem-a-rota-de-fee-charges: inferred, not executed against an
	// older server; the SDK passes the 404 on.
	for _, op := range fcOperations() {
		t.Run(op.name, func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusNotFound, "")

			isNil, err := op.call(context.Background(), newTestFeeChargesFacade(t, srv, false), fcOrgID, fcLedgerID, fcAccountID, fcChargeID)
			require.Error(t, err)
			assert.Equal(t, http.StatusNotFound, sdkerrors.GetStatusCode(err))
			assert.True(t, isNil)
		})
	}
}

func TestFeeChargesFacade_EmptySuccessBody(t *testing.T) {
	// corpo-vazio-em-fee-charges: a 2xx without the charge is an error with a
	// nil result, never a zero model; the listing is refused the same way.
	for _, op := range fcOperations() {
		for _, body := range []string{"", "null", "{}"} {
			t.Run(op.name+"/"+strconv.Quote(body), func(t *testing.T) {
				_, srv := newAPServer(t, http.StatusOK, body)

				isNil, err := op.call(context.Background(), newTestFeeChargesFacade(t, srv, false), fcOrgID, fcLedgerID, fcAccountID, fcChargeID)
				require.Error(t, err)
				assert.True(t, sdkerrors.IsResponseDecodeError(err), "want a response-decode error, got %v", err)
				assert.True(t, isNil, "the result must be nil alongside the error")
			})
		}
	}
}
