// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

// Every V2 write has the same two ways to be silently wrong, and neither shows
// up on a live server as anything but a puzzling result:
//
//   - the REQUEST loses a field on its way to the wire, so the resource the
//     ledger creates is not the resource the caller described; or
//   - the RESPONSE loses a field on its way back, so the caller books an id and
//     a status that read as zero values while err is nil.
//
// A row here states both ends: what the caller passed must appear in the body
// that left, and what the server answered must appear in the model that came
// back. Asserting only one end passes a facade that is broken at the other.

// v2WriteRow is one V2 write: the request it must produce and the response it
// must decode.
type v2WriteRow struct {
	name       string
	wantMethod string
	// wantBody are fragments of the marshalled input that must appear in the
	// request body. Empty for the bodiless writes (delete, commit).
	wantBody []string
	status   int
	response string
	// wantFields are the response fields the caller reads, by the name fire
	// returns them under. Empty for writes that return nothing.
	wantFields map[string]string
	fire       func(t *testing.T, srv *httptest.Server) (map[string]string, error)
}

// v2Writes is one row per write operation on the THIRTEEN dual-served V2
// facades. The nine V2-only facades have their own per-facade tests; this table
// is the dual-served half of the surface, not the whole of it.
//
// It is an enumeration, not a sample. Each of these methods reaches the wire
// through its own generated call and its own params struct, so a row that
// exists next door proves nothing about the one that does not.
//
// Three transaction writes are enumerated ELSEWHERE rather than missing, each
// because its own file pins the same request-and-decode pair against behaviour
// this table's fixed fixtures cannot express:
//
//   - V2.Transactions.CreateDirect and V2.Transactions.Revert are rows in
//     empty_success_body_test.go, which drives them against a 2xx carrying NO
//     body — the case that decides whether a caller gets a zero-valued
//     transaction with a nil error.
//   - V2.Transactions.Cancel is pinned by TestCancelStillSynthesizesOnAnEmptyBody
//     in the same file. Cancel is the one write allowed to synthesize a result
//     from the request, so its contract is the empty-body branch, not a decode of
//     a populated one.
//
// Adding a row here for any of the three would assert a plain populated decode
// that is not where their behaviour differs.
var v2Writes = []v2WriteRow{
	{
		name:       "V2.Organizations.Create",
		wantMethod: http.MethodPost,
		wantBody:   []string{`"legalName":"Acme"`, `"legalDocument":"doc-1"`},
		status:     http.StatusCreated,
		response:   `{"id":"org-1","legalName":"Acme","doingBusinessAs":"Acme Co"}`,
		wantFields: map[string]string{"id": "org-1", "legalName": "Acme"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			org, err := newOrganizationsV2Facade(newTestLedgerClient(t, srv), true).
				Create(context.Background(), &models.CreateOrganizationInput{LegalName: "Acme", LegalDocument: "doc-1"})
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": org.ID, "legalName": org.LegalName}, nil
		},
	},
	{
		name:       "V2.Organizations.Update",
		wantMethod: http.MethodPatch,
		wantBody:   []string{`"legalName":"Acme Renamed"`},
		status:     http.StatusOK,
		response:   `{"id":"org-1","legalName":"Acme Renamed"}`,
		wantFields: map[string]string{"id": "org-1", "legalName": "Acme Renamed"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			org, err := newOrganizationsV2Facade(newTestLedgerClient(t, srv), true).
				Update(context.Background(), v2UUIDA, &models.UpdateOrganizationInput{LegalName: "Acme Renamed"})
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": org.ID, "legalName": org.LegalName}, nil
		},
	},
	{
		name:       "V2.Organizations.Delete",
		wantMethod: http.MethodDelete,
		status:     http.StatusNoContent,
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return nil, newOrganizationsV2Facade(newTestLedgerClient(t, srv), true).
				Delete(context.Background(), v2UUIDA)
		},
	},
	{
		name:       "V2.Ledgers.Create",
		wantMethod: http.MethodPost,
		wantBody:   []string{`"name":"Treasury"`},
		status:     http.StatusCreated,
		response:   `{"id":"led-1","name":"Treasury","organizationId":"` + v2Org + `"}`,
		wantFields: map[string]string{"id": "led-1", "name": "Treasury"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			led, err := newLedgersV2Facade(newTestLedgerClient(t, srv), true).
				Create(context.Background(), v2Org, &models.CreateLedgerInput{Name: "Treasury"})
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": led.ID, "name": led.Name}, nil
		},
	},
	{
		name:       "V2.Ledgers.Update",
		wantMethod: http.MethodPatch,
		wantBody:   []string{`"name":"Renamed"`},
		status:     http.StatusOK,
		response:   `{"id":"led-1","name":"Renamed"}`,
		wantFields: map[string]string{"id": "led-1", "name": "Renamed"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			led, err := newLedgersV2Facade(newTestLedgerClient(t, srv), true).
				Update(context.Background(), v2Org, v2UUIDA, &models.UpdateLedgerInput{Name: "Renamed"})
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": led.ID, "name": led.Name}, nil
		},
	},
	{
		name:       "V2.Ledgers.Delete",
		wantMethod: http.MethodDelete,
		status:     http.StatusNoContent,
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return nil, newLedgersV2Facade(newTestLedgerClient(t, srv), true).
				Delete(context.Background(), v2Org, v2UUIDA)
		},
	},
	{
		name:       "V2.Ledgers.UpdateSettings",
		wantMethod: http.MethodPatch,
		wantBody:   []string{`"requireHolder":true`},
		status:     http.StatusOK,
		response:   `{"accounting":{"requireHolder":true,"validateRoutes":true},"overrides":{"allowFeeSkip":true}}`,
		wantFields: map[string]string{"requireHolder": "true", "allowFeeSkip": "true"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			settings, err := newLedgersV2Facade(newTestLedgerClient(t, srv), true).
				UpdateSettings(context.Background(), v2Org, v2UUIDA,
					models.NewUpdateLedgerSettingsInput().WithRequireHolder(true))
			if err != nil {
				return nil, err
			}

			return map[string]string{
				"requireHolder": boolText(settings.Accounting.RequireHolder),
				"allowFeeSkip":  boolText(settings.Overrides.AllowFeeSkip),
			}, nil
		},
	},
	{
		name:       "V2.Accounts.Create",
		wantMethod: http.MethodPost,
		wantBody:   []string{`"name":"Checking"`, `"assetCode":"USD"`, `"type":"deposit"`},
		status:     http.StatusCreated,
		response:   `{"id":"acc-1","name":"Checking","assetCode":"USD","alias":"@checking"}`,
		wantFields: map[string]string{"id": "acc-1", "assetCode": "USD", "alias": "@checking"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			acc, err := newAccountsV2Facade(newTestLedgerClient(t, srv), true).
				Create(context.Background(), v2Org, v2Ledger,
					&models.CreateAccountInput{Name: "Checking", AssetCode: "USD", Type: "deposit"})
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": acc.ID, "assetCode": acc.AssetCode, "alias": derefString(acc.Alias)}, nil
		},
	},
	{
		name:       "V2.Accounts.Update",
		wantMethod: http.MethodPatch,
		wantBody:   []string{`"name":"Renamed"`},
		status:     http.StatusOK,
		response:   `{"id":"acc-1","name":"Renamed","assetCode":"USD"}`,
		wantFields: map[string]string{"id": "acc-1", "name": "Renamed"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			acc, err := newAccountsV2Facade(newTestLedgerClient(t, srv), true).
				Update(context.Background(), v2Org, v2Ledger, v2UUIDA, &models.UpdateAccountInput{Name: "Renamed"})
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": acc.ID, "name": acc.Name}, nil
		},
	},
	{
		name:       "V2.Accounts.Delete",
		wantMethod: http.MethodDelete,
		status:     http.StatusNoContent,
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return nil, newAccountsV2Facade(newTestLedgerClient(t, srv), true).
				Delete(context.Background(), v2Org, v2Ledger, v2UUIDA)
		},
	},
	{
		name:       "V2.AccountTypes.Create",
		wantMethod: http.MethodPost,
		wantBody:   []string{`"name":"Cash"`, `"keyValue":"CASH"`},
		status:     http.StatusCreated,
		response:   `{"id":"` + v2UUIDA + `","name":"Cash","keyValue":"CASH"}`,
		wantFields: map[string]string{"id": v2UUIDA, "keyValue": "CASH"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			at, err := newAccountTypesV2Facade(newTestLedgerClient(t, srv), true).
				Create(context.Background(), v2Org, v2Ledger,
					&models.CreateAccountTypeInput{Name: "Cash", KeyValue: "CASH"})
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": at.ID.String(), "keyValue": at.KeyValue}, nil
		},
	},
	{
		name:       "V2.AccountTypes.Update",
		wantMethod: http.MethodPatch,
		wantBody:   []string{`"name":"Renamed"`},
		status:     http.StatusOK,
		response:   `{"id":"` + v2UUIDA + `","name":"Renamed","keyValue":"CASH"}`,
		wantFields: map[string]string{"id": v2UUIDA, "name": "Renamed"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			at, err := newAccountTypesV2Facade(newTestLedgerClient(t, srv), true).
				Update(context.Background(), v2Org, v2Ledger, v2UUIDA,
					models.NewUpdateAccountTypeInput().WithName("Renamed"))
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": at.ID.String(), "name": at.Name}, nil
		},
	},
	{
		name:       "V2.AccountTypes.Delete",
		wantMethod: http.MethodDelete,
		status:     http.StatusNoContent,
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return nil, newAccountTypesV2Facade(newTestLedgerClient(t, srv), true).
				Delete(context.Background(), v2Org, v2Ledger, v2UUIDA)
		},
	},
	{
		name:       "V2.Assets.Create",
		wantMethod: http.MethodPost,
		wantBody:   []string{`"name":"US Dollar"`, `"code":"USD"`, `"type":"currency"`},
		status:     http.StatusCreated,
		response:   `{"id":"ast-1","name":"US Dollar","code":"USD","type":"currency"}`,
		wantFields: map[string]string{"id": "ast-1", "code": "USD"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			asset, err := newAssetsV2Facade(newTestLedgerClient(t, srv), true).
				Create(context.Background(), v2Org, v2Ledger,
					&models.CreateAssetInput{Name: "US Dollar", Code: "USD", Type: "currency"})
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": asset.ID, "code": asset.Code}, nil
		},
	},
	{
		name:       "V2.Assets.Update",
		wantMethod: http.MethodPatch,
		wantBody:   []string{`"name":"Renamed"`},
		status:     http.StatusOK,
		response:   `{"id":"ast-1","name":"Renamed","code":"USD"}`,
		wantFields: map[string]string{"id": "ast-1", "name": "Renamed"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			asset, err := newAssetsV2Facade(newTestLedgerClient(t, srv), true).
				Update(context.Background(), v2Org, v2Ledger, v2UUIDA, &models.UpdateAssetInput{Name: "Renamed"})
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": asset.ID, "name": asset.Name}, nil
		},
	},
	{
		name:       "V2.Assets.Delete",
		wantMethod: http.MethodDelete,
		status:     http.StatusNoContent,
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return nil, newAssetsV2Facade(newTestLedgerClient(t, srv), true).
				Delete(context.Background(), v2Org, v2Ledger, v2UUIDA)
		},
	},
	{
		name:       "V2.Portfolios.Create",
		wantMethod: http.MethodPost,
		wantBody:   []string{`"name":"Alpha"`, `"entityId":"ent-1"`},
		status:     http.StatusCreated,
		response:   `{"id":"pf-1","name":"Alpha","entityId":"ent-1"}`,
		wantFields: map[string]string{"id": "pf-1", "name": "Alpha"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			pf, err := newPortfoliosV2Facade(newTestLedgerClient(t, srv), true).
				Create(context.Background(), v2Org, v2Ledger,
					&models.CreatePortfolioInput{Name: "Alpha", EntityID: "ent-1"})
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": pf.ID, "name": pf.Name}, nil
		},
	},
	{
		name:       "V2.Portfolios.Update",
		wantMethod: http.MethodPatch,
		wantBody:   []string{`"name":"Renamed"`},
		status:     http.StatusOK,
		response:   `{"id":"pf-1","name":"Renamed"}`,
		wantFields: map[string]string{"id": "pf-1", "name": "Renamed"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			pf, err := newPortfoliosV2Facade(newTestLedgerClient(t, srv), true).
				Update(context.Background(), v2Org, v2Ledger, v2UUIDA, &models.UpdatePortfolioInput{Name: "Renamed"})
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": pf.ID, "name": pf.Name}, nil
		},
	},
	{
		name:       "V2.Portfolios.Delete",
		wantMethod: http.MethodDelete,
		status:     http.StatusNoContent,
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return nil, newPortfoliosV2Facade(newTestLedgerClient(t, srv), true).
				Delete(context.Background(), v2Org, v2Ledger, v2UUIDA)
		},
	},
	{
		name:       "V2.Segments.Create",
		wantMethod: http.MethodPost,
		wantBody:   []string{`"name":"North"`},
		status:     http.StatusCreated,
		response:   `{"id":"sg-1","name":"North"}`,
		wantFields: map[string]string{"id": "sg-1", "name": "North"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			sg, err := newSegmentsV2Facade(newTestLedgerClient(t, srv), true).
				Create(context.Background(), v2Org, v2Ledger, &models.CreateSegmentInput{Name: "North"})
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": sg.ID, "name": sg.Name}, nil
		},
	},
	{
		name:       "V2.Segments.Update",
		wantMethod: http.MethodPatch,
		wantBody:   []string{`"name":"Renamed"`},
		status:     http.StatusOK,
		response:   `{"id":"sg-1","name":"Renamed"}`,
		wantFields: map[string]string{"id": "sg-1", "name": "Renamed"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			sg, err := newSegmentsV2Facade(newTestLedgerClient(t, srv), true).
				Update(context.Background(), v2Org, v2Ledger, v2UUIDA, &models.UpdateSegmentInput{Name: "Renamed"})
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": sg.ID, "name": sg.Name}, nil
		},
	},
	{
		name:       "V2.Segments.Delete",
		wantMethod: http.MethodDelete,
		status:     http.StatusNoContent,
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return nil, newSegmentsV2Facade(newTestLedgerClient(t, srv), true).
				Delete(context.Background(), v2Org, v2Ledger, v2UUIDA)
		},
	},
	{
		name:       "V2.OperationRoutes.Create",
		wantMethod: http.MethodPost,
		wantBody:   []string{`"title":"Cashin"`, `"operationType":"source"`},
		status:     http.StatusCreated,
		response:   `{"id":"` + v2UUIDA + `","title":"Cashin","operationType":"source","code":"EXT-001"}`,
		wantFields: map[string]string{"id": v2UUIDA, "title": "Cashin", "operationType": "source"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			route, err := newOperationRoutesV2Facade(newTestLedgerClient(t, srv), true).
				Create(context.Background(), v2Org, v2Ledger,
					models.NewCreateOperationRouteInput("Cashin", "cash-in route", "source"))
			if err != nil {
				return nil, err
			}

			return map[string]string{
				"id": route.ID.String(), "title": route.Title, "operationType": route.OperationType,
			}, nil
		},
	},
	{
		name:       "V2.OperationRoutes.Update",
		wantMethod: http.MethodPatch,
		wantBody:   []string{`"title":"Renamed"`},
		status:     http.StatusOK,
		response:   `{"id":"` + v2UUIDA + `","title":"Renamed","operationType":"source"}`,
		wantFields: map[string]string{"id": v2UUIDA, "title": "Renamed", "operationType": "source"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			route, err := newOperationRoutesV2Facade(newTestLedgerClient(t, srv), true).
				Update(context.Background(), v2Org, v2Ledger, v2UUIDA,
					models.NewUpdateOperationRouteInput().WithTitle("Renamed"))
			if err != nil {
				return nil, err
			}

			return map[string]string{
				"id": route.ID.String(), "title": route.Title, "operationType": route.OperationType,
			}, nil
		},
	},
	{
		name:       "V2.OperationRoutes.Delete",
		wantMethod: http.MethodDelete,
		status:     http.StatusNoContent,
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return nil, newOperationRoutesV2Facade(newTestLedgerClient(t, srv), true).
				Delete(context.Background(), v2Org, v2Ledger, v2UUIDA)
		},
	},
	{
		name:       "V2.TransactionRoutes.Create",
		wantMethod: http.MethodPost,
		wantBody:   []string{`"title":"Settlement"`, v2UUIDB},
		status:     http.StatusCreated,
		response:   `{"id":"` + v2UUIDA + `","title":"Settlement","description":"settlement route"}`,
		wantFields: map[string]string{"id": v2UUIDA, "title": "Settlement", "description": "settlement route"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			route, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).
				Create(context.Background(), v2Org, v2Ledger,
					models.NewCreateTransactionRouteInput("Settlement", "settlement route", []string{v2UUIDB}))
			if err != nil {
				return nil, err
			}

			return map[string]string{
				"id": route.ID.String(), "title": route.Title, "description": route.Description,
			}, nil
		},
	},
	{
		name:       "V2.TransactionRoutes.Update",
		wantMethod: http.MethodPatch,
		wantBody:   []string{`"title":"Renamed"`},
		status:     http.StatusOK,
		response:   `{"id":"` + v2UUIDA + `","title":"Renamed","description":"settlement route"}`,
		wantFields: map[string]string{"id": v2UUIDA, "title": "Renamed", "description": "settlement route"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			route, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).
				Update(context.Background(), v2Org, v2Ledger, v2UUIDA,
					models.NewUpdateTransactionRouteInput().WithTitle("Renamed"))
			if err != nil {
				return nil, err
			}

			return map[string]string{
				"id": route.ID.String(), "title": route.Title, "description": route.Description,
			}, nil
		},
	},
	{
		name:       "V2.TransactionRoutes.Delete",
		wantMethod: http.MethodDelete,
		status:     http.StatusNoContent,
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return nil, newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).
				Delete(context.Background(), v2Org, v2Ledger, v2UUIDA)
		},
	},
	{
		name:       "V2.Balances.CreateBalance",
		wantMethod: http.MethodPost,
		wantBody:   []string{`"key":"asset-freeze"`},
		status:     http.StatusCreated,
		response:   `{"id":"bal-1","key":"asset-freeze","assetCode":"USD","available":"0"}`,
		wantFields: map[string]string{"id": "bal-1", "key": "asset-freeze", "available": "0"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			bal, err := newBalancesV2Facade(newTestLedgerClient(t, srv), true).
				CreateBalance(context.Background(), v2Org, v2Ledger, v2Account,
					&models.CreateBalanceInput{Key: "asset-freeze"})
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": bal.ID, "key": bal.Key, "available": bal.Available.String()}, nil
		},
	},
	{
		name:       "V2.Balances.UpdateBalance",
		wantMethod: http.MethodPatch,
		wantBody:   []string{`"allowSending":false`},
		status:     http.StatusOK,
		response:   `{"id":"bal-1","assetCode":"USD","available":"12.25","allowSending":false}`,
		wantFields: map[string]string{"id": "bal-1", "available": "12.25", "allowSending": "false"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			allow := false

			bal, err := newBalancesV2Facade(newTestLedgerClient(t, srv), true).
				UpdateBalance(context.Background(), v2Org, v2Ledger, v2UUIDA,
					&models.UpdateBalanceInput{AllowSending: &allow})
			if err != nil {
				return nil, err
			}

			return map[string]string{
				"id": bal.ID, "available": bal.Available.String(), "allowSending": boolText(bal.AllowSending),
			}, nil
		},
	},
	{
		name:       "V2.Balances.DeleteBalance",
		wantMethod: http.MethodDelete,
		status:     http.StatusNoContent,
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return nil, newBalancesV2Facade(newTestLedgerClient(t, srv), true).
				DeleteBalance(context.Background(), v2Org, v2Ledger, v2UUIDA)
		},
	},
	{
		name:       "V2.MetadataIndexes.Create",
		wantMethod: http.MethodPost,
		wantBody:   []string{`"metadataKey":"customer_id"`, `"unique":true`},
		status:     http.StatusCreated,
		response:   `{"indexName":"idx_customer_id","entityName":"account","metadataKey":"customer_id","unique":true}`,
		wantFields: map[string]string{"indexName": "idx_customer_id", "metadataKey": "customer_id", "unique": "true"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			index, err := newMetadataIndexesV2Facade(newTestLedgerClient(t, srv), true).
				Create(context.Background(), "account",
					models.NewCreateMetadataIndexInput("customer_id").WithUnique(true))
			if err != nil {
				return nil, err
			}

			return map[string]string{
				"indexName": index.IndexName, "metadataKey": index.MetadataKey, "unique": boolText(index.Unique),
			}, nil
		},
	},
	{
		name:       "V2.MetadataIndexes.Delete",
		wantMethod: http.MethodDelete,
		status:     http.StatusNoContent,
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return nil, newMetadataIndexesV2Facade(newTestLedgerClient(t, srv), true).
				Delete(context.Background(), "account", "customer_id")
		},
	},
	{
		name:       "V2.Operations.UpdateTransactionOperation",
		wantMethod: http.MethodPatch,
		wantBody:   []string{`"description":"updated"`},
		status:     http.StatusOK,
		response:   `{"id":"op-1","description":"updated","amount":{"value":"25"}}`,
		wantFields: map[string]string{"id": "op-1", "description": "updated"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			op, err := newOperationsV2Facade(newTestLedgerClient(t, srv), true).
				UpdateTransactionOperation(context.Background(), v2Org, v2Ledger, v2UUIDA, v2UUIDB,
					&models.UpdateOperationInput{Description: "updated"})
			if err != nil {
				return nil, err
			}

			return map[string]string{"id": op.ID, "description": op.Description}, nil
		},
	},
	{
		name:       "V2.Transactions.CreateHold",
		wantMethod: http.MethodPost,
		wantBody:   []string{`"asset":"USD"`, `"@src"`, `"@dst"`},
		status:     http.StatusCreated,
		response:   `{"id":"tx-hold","amount":"100","assetCode":"USD","status":{"code":"PENDING"}}`,
		wantFields: map[string]string{"id": "tx-hold", "amount": "100", "status": "PENDING"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return v2TransactionFields(newTestTransactionsV2Facade(t, srv).
				CreateHold(context.Background(), v2Org, v2Ledger, sampleV2Input()))
		},
	},
	{
		name:       "V2.Transactions.CreateBlock",
		wantMethod: http.MethodPost,
		wantBody:   []string{`"asset":"USD"`, `"@src"`},
		status:     http.StatusCreated,
		response:   `{"id":"tx-block","amount":"100","assetCode":"USD","status":{"code":"APPROVED"}}`,
		wantFields: map[string]string{"id": "tx-block", "amount": "100", "status": "APPROVED"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return v2TransactionFields(newTestTransactionsV2Facade(t, srv).
				CreateBlock(context.Background(), v2Org, v2Ledger, sampleV2Input()))
		},
	},
	{
		name:       "V2.Transactions.CreateUnblock",
		wantMethod: http.MethodPost,
		wantBody:   []string{`"asset":"USD"`, `"@dst"`},
		status:     http.StatusCreated,
		response:   `{"id":"tx-unblock","amount":"100","assetCode":"USD","status":{"code":"APPROVED"}}`,
		wantFields: map[string]string{"id": "tx-unblock", "amount": "100", "status": "APPROVED"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return v2TransactionFields(newTestTransactionsV2Facade(t, srv).
				CreateUnblock(context.Background(), v2Org, v2Ledger, sampleV2Input()))
		},
	},
	{
		name:       "V2.Transactions.Update",
		wantMethod: http.MethodPatch,
		wantBody:   []string{`"description":"corrected"`},
		status:     http.StatusOK,
		response:   `{"id":"tx-1","amount":"100","assetCode":"USD","description":"corrected","status":{"code":"APPROVED"}}`,
		wantFields: map[string]string{"id": "tx-1", "amount": "100", "status": "APPROVED"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return v2TransactionFields(newTestTransactionsV2Facade(t, srv).
				Update(context.Background(), v2Org, v2Ledger, v2UUIDA,
					&models.UpdateTransactionV2Input{Description: "corrected"}))
		},
	},
	{
		name:       "V2.Transactions.Commit",
		wantMethod: http.MethodPost,
		status:     http.StatusCreated,
		response:   `{"id":"tx-1","amount":"100","assetCode":"USD","status":{"code":"APPROVED"}}`,
		wantFields: map[string]string{"id": "tx-1", "amount": "100", "status": "APPROVED"},
		fire: func(t *testing.T, srv *httptest.Server) (map[string]string, error) {
			t.Helper()

			return v2TransactionFields(newTestTransactionsV2Facade(t, srv).
				Commit(context.Background(), v2Org, v2Ledger, v2UUIDA))
		},
	},
}

// TestV2WriteSendsWhatTheCallerDescribed pins the request half: the method the
// ledger routes on, and the caller's own values inside the body that left.
//
// A write that reached the right URL with a body missing a field creates a
// resource the caller did not describe, and the 201 that comes back looks
// exactly like success.
func TestV2WriteSendsWhatTheCallerDescribed(t *testing.T) {
	for _, write := range v2Writes {
		t.Run(write.name, func(t *testing.T) {
			var (
				method string
				body   string
			)

			srv := writeCapturingServer(t, &method, &body, write.status, write.response)

			if _, err := write.fire(t, srv); err != nil {
				t.Fatalf("write: %v", err)
			}

			if method != write.wantMethod {
				t.Fatalf("method = %s, want %s", method, write.wantMethod)
			}

			for _, fragment := range write.wantBody {
				if !strings.Contains(body, fragment) {
					t.Fatalf("body = %q, want it to carry %s — the caller's value never left", body, fragment)
				}
			}
		})
	}
}

// TestV2WriteDecodesTheResourceTheServerReturned pins the response half.
//
// This is the failure that costs the most on a money path: a create whose 201
// body the facade dropped returns a zero-valued resource with a nil error, so
// the caller records an empty id against a transfer that really happened.
func TestV2WriteDecodesTheResourceTheServerReturned(t *testing.T) {
	for _, write := range v2Writes {
		if len(write.wantFields) == 0 {
			continue // delete: nothing comes back to decode.
		}

		t.Run(write.name, func(t *testing.T) {
			var method, body string

			srv := writeCapturingServer(t, &method, &body, write.status, write.response)

			got, err := write.fire(t, srv)
			if err != nil {
				t.Fatalf("write: %v", err)
			}

			for field, want := range write.wantFields {
				if got[field] != want {
					t.Fatalf("%s = %q, want %q — the server's answer did not reach the caller",
						field, got[field], want)
				}
			}
		})
	}
}

// TestV2OperationRouteWritesAccountingActions pins both ends of a V2 operation
// route write that carries block, unblock or crossLedger: the exact body that
// left, and every action of the route that came back.
func TestV2OperationRouteWritesAccountingActions(t *testing.T) {
	base := "/v2/organizations/" + v2Org + "/ledgers/" + v2Ledger + "/operation-routes"

	for _, sc := range operationRouteWriteScenarios() {
		t.Run(sc.name, func(t *testing.T) {
			var method, path, body string

			wantMethod, wantPath, status := http.MethodPost, base, http.StatusCreated
			if sc.update != nil {
				wantMethod, wantPath, status = http.MethodPatch, base+"/"+sc.wantID, http.StatusOK
			}

			srv := routeWriteServer(t, &method, &path, &body, "application/json", status, sc.response)
			facade := newOperationRoutesV2Facade(newTestLedgerClient(t, srv), true)

			var (
				route *models.OperationRoute
				err   error
			)

			if sc.update != nil {
				route, err = facade.Update(context.Background(), v2Org, v2Ledger, sc.wantID, sc.update)
			} else {
				route, err = facade.Create(context.Background(), v2Org, v2Ledger, sc.create)
			}

			if err != nil {
				t.Fatalf("write: %v", err)
			}

			if method != wantMethod || path != wantPath {
				t.Fatalf("write req = %s %s, want %s %s", method, path, wantMethod, wantPath)
			}

			if body != sc.wantBody {
				t.Fatalf("body = %q, want exactly %q", body, sc.wantBody)
			}

			assertOperationRouteActions(t, route, sc.wantID, sc.want)
		})
	}
}

// TestV2WriteStampsIdempotencyOnTheWire is the replay guard, asserted where it
// is actually observable: the header on the request.
//
// The gate is what a caller configures; the header is what protects them. With
// the gate on, a create the network retried must not settle twice — so the
// header has to be present and stable within the call. With the gate off, a key
// the caller supplied explicitly still has to win, because they asked for it.
func TestV2WriteStampsIdempotencyOnTheWire(t *testing.T) {
	t.Run("auto key with the gate on", func(t *testing.T) {
		srv, key := idempotencyCaptureServer()
		defer srv.Close()

		_, _ = newAccountsV2Facade(newTestLedgerClient(t, srv), true).
			Create(context.Background(), v2Org, v2Ledger,
				&models.CreateAccountInput{Name: "Checking", AssetCode: "USD", Type: "deposit"})

		if key() == "" {
			t.Fatal("gate on: no X-Idempotency reached the server, so a retried create can settle twice")
		}
	})

	t.Run("explicit key wins with the gate off", func(t *testing.T) {
		srv, key := idempotencyCaptureServer()
		defer srv.Close()

		ctx := sdkctx.WithIdempotencyKey(context.Background(), "caller-key")

		_, _ = newAccountsV2Facade(newTestLedgerClient(t, srv), false).
			Create(ctx, v2Org, v2Ledger,
				&models.CreateAccountInput{Name: "Checking", AssetCode: "USD", Type: "deposit"})

		if got := key(); got != "caller-key" {
			t.Fatalf("X-Idempotency = %q, want caller-key — the caller's own key was discarded", got)
		}
	})
}

// writeCapturingServer records the method and body of every request and answers
// each one with status and body.
func writeCapturingServer(t *testing.T, method, body *string, status int, response string) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*method = r.Method

		raw, _ := io.ReadAll(r.Body)
		*body = string(raw)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))

	t.Cleanup(srv.Close)

	return srv
}

// v2TransactionFields collapses the read/err/extract dance the five transaction
// rows repeat, and guards the nil dereference a failed write would cause.
//
// A nil transaction with a nil error is returned as an EMPTY field set rather
// than swallowed, because that pair is itself the defect these rows exist to
// catch: the caller's assertions then fail naming the field that never arrived,
// instead of the test panicking on a dereference and hiding which one it was.
func v2TransactionFields(tx *models.TransactionV2, err error) (map[string]string, error) {
	if err != nil {
		return nil, err
	}

	if tx == nil {
		return map[string]string{}, nil
	}

	return map[string]string{"id": tx.ID, "amount": tx.Amount, "status": tx.Status.Code}, nil
}

// boolText renders a bool the way the wantFields map spells it.
func boolText(v bool) string {
	if v {
		return "true"
	}

	return "false"
}

// derefString reads an optional string field without panicking when the server
// omitted it — which is itself the failure the assertion is looking for.
func derefString(v *string) string {
	if v == nil {
		return ""
	}

	return *v
}

// capturedCreateTransactionRouteRequestJSON and
// capturedClearOptionalRoutesRequestJSON are the bodies sent to a local Midaz
// ledger on 2026-12-02 by the captures tr-org-criacao-com-alias-e-opcional and
// tr-org-edicao-limpa-opcionais, which the server answered with 201 and 200.
// The SDK's key order differs from the capture's, so the create body is
// compared as JSON, not as bytes.
const (
	capturedCreateTransactionRouteRequestJSON = `{"title":"Pix out","description":"Pix out route","alias":"pix_out",` +
		`"operationRoutes":["01a23816-880d-7b1c-9b81-97ab3ad63228","01a23816-881e-7b9d-80c8-c9998d7fcf42"],` +
		`"optionalOperationRoutes":["01a23816-8833-7057-9388-76cc64f4bb0d"],"metadata":{"channel":"pix"}}`
	capturedClearOptionalRoutesRequestJSON = `{"title":"Pix out edited","optionalOperationRoutes":[]}`
)

// sameJSON reports whether two JSON documents decode to the same value.
func sameJSON(t *testing.T, got, want string) bool {
	t.Helper()

	var gotValue, wantValue any

	if err := json.Unmarshal([]byte(got), &gotValue); err != nil {
		t.Fatalf("decode %q: %v", got, err)
	}

	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatalf("decode %q: %v", want, err)
	}

	return reflect.DeepEqual(gotValue, wantValue)
}

// v2LedgerTransactionRoutesPath is the /v2 by-ledger transaction-route
// collection path of the shared fixture ids.
const v2LedgerTransactionRoutesPath = "/v2/organizations/" + v2Org + "/ledgers/" + v2Ledger + "/transaction-routes"

// TestV2TransactionRouteWritesAliasAndOptionalRoutes pins both ends of a /v2
// transaction-route write by ledger that carries alias and optional operation
// routes: the exact body that left, the same document the live ledger accepted,
// and the route that came back.
func TestV2TransactionRouteWritesAliasAndOptionalRoutes(t *testing.T) {
	t.Run("opcionais-na-criacao e alias-na-criacao", testV2TransactionRouteCreateWithAliasAndOptionalRoutes)

	t.Run("opcionais-limpas-na-edicao", testV2TransactionRouteUpdateClearsOptionalRoutes)

	t.Run("edicao-so-de-alias-aceita", testV2TransactionRouteUpdateOnlyAlias)
}

// testV2TransactionRouteCreateWithAliasAndOptionalRoutes is the "opcionais-na-criacao e alias-na-criacao" case of TestV2TransactionRouteWritesAliasAndOptionalRoutes.
func testV2TransactionRouteCreateWithAliasAndOptionalRoutes(t *testing.T) {
	const want = `{"title":"Pix out","description":"Pix out route","metadata":{"channel":"pix"},` +
		`"operationRoutes":["01a23816-880d-7b1c-9b81-97ab3ad63228","01a23816-881e-7b9d-80c8-c9998d7fcf42"],` +
		`"alias":"pix_out","optionalOperationRoutes":["01a23816-8833-7057-9388-76cc64f4bb0d"]}`

	var method, path, body string

	srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusCreated, capturedCreatedTransactionRouteJSON)

	input := models.NewCreateTransactionRouteInput("Pix out", "Pix out route",
		[]string{capturedSourceOperationRoute, capturedDestinationOpRoute}).
		WithMetadata(map[string]any{"channel": "pix"}).
		WithAlias("pix_out").
		WithOptionalOperationRoutes([]uuid.UUID{uuid.MustParse(capturedOptionalOpRoute)})

	route, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).Create(context.Background(), v2Org, v2Ledger, input)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if method != http.MethodPost || path != v2LedgerTransactionRoutesPath {
		t.Fatalf("create req = %s %s, want POST %s", method, path, v2LedgerTransactionRoutesPath)
	}

	if body != want {
		t.Fatalf("body = %q, want exactly %q", body, want)
	}

	if !sameJSON(t, body, capturedCreateTransactionRouteRequestJSON) {
		t.Fatalf("body = %q, want the document the ledger accepted: %q", body, capturedCreateTransactionRouteRequestJSON)
	}

	if route.Alias != "pix_out" || len(route.OptionalOperationRoutes) != 1 ||
		route.OptionalOperationRoutes[0].ID.String() != capturedOptionalOpRoute {
		t.Fatalf("Create returned alias %q and optional routes %+v, want pix_out and %s",
			route.Alias, route.OptionalOperationRoutes, capturedOptionalOpRoute)
	}
}

// testV2TransactionRouteUpdateClearsOptionalRoutes is the "opcionais-limpas-na-edicao" case of TestV2TransactionRouteWritesAliasAndOptionalRoutes.
func testV2TransactionRouteUpdateClearsOptionalRoutes(t *testing.T) {
	var method, path, body string

	srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusOK, capturedClearedTransactionRouteJSON)

	input := models.NewUpdateTransactionRouteInput().WithTitle("Pix out edited").WithOptionalOperationRoutes([]uuid.UUID{})

	route, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).
		Update(context.Background(), v2Org, v2Ledger, capturedTransactionRouteID, input)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	if method != http.MethodPatch || path != v2LedgerTransactionRoutesPath+"/"+capturedTransactionRouteID {
		t.Fatalf("update req = %s %s, want PATCH %s/%s", method, path, v2LedgerTransactionRoutesPath, capturedTransactionRouteID)
	}

	// The SDK sends the same bytes the live ledger accepted.
	if body != capturedClearOptionalRoutesRequestJSON {
		t.Fatalf("body = %q, want exactly %q", body, capturedClearOptionalRoutesRequestJSON)
	}

	if route.Title != "Pix out edited" || route.Alias != "pix_out" || len(route.OptionalOperationRoutes) != 0 {
		t.Fatalf("Update returned %+v, want the renamed route with no optional routes", route)
	}
}

// testV2TransactionRouteUpdateOnlyAlias is the "edicao-so-de-alias-aceita" case of TestV2TransactionRouteWritesAliasAndOptionalRoutes.
func testV2TransactionRouteUpdateOnlyAlias(t *testing.T) {
	var method, path, body string

	srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusOK, capturedClearedTransactionRouteJSON)

	if _, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).
		Update(context.Background(), v2Org, v2Ledger, capturedTransactionRouteID,
			models.NewUpdateTransactionRouteInput().WithAlias("pix_out")); err != nil {
		t.Fatalf("Update: %v", err)
	}

	if body != `{"alias":"pix_out"}` {
		t.Fatalf("body = %q, want exactly %q", body, `{"alias":"pix_out"}`)
	}
}

// The ids a local Midaz ledger served on 2026-12-04 to the link captures of
// the openspec change accept-transaction-route-link-object (capturas/): one
// organization, one ledger, three operation routes on the ledger and three on
// the organization, a route created on the ledger and one on the organization.
const (
	linkCapturedOrgID          = "01a24263-7450-7af9-b470-8b4531c17339"
	linkCapturedLedgerID       = "01a24263-7470-7348-9ea8-5e6300884316"
	linkCapturedRouteID        = "01a24263-74c8-7b87-b957-627bd681a186"
	linkCapturedOrgRouteID     = "01a24263-7512-7704-80b5-3c8df7488cbf"
	linkCapturedSourceRoute    = "01a24263-747b-76c9-8708-cd130f0b0f19"
	linkCapturedDestRoute      = "01a24263-7490-70e6-9bd5-b18e6c43ea73"
	linkCapturedFeeRoute       = "01a24263-749b-7992-a5e1-cd76ca7c6bb2"
	linkCapturedOrgSourceRoute = "01a24263-74a5-79f8-aa71-60a2371c62bc"
	linkCapturedOrgDestRoute   = "01a24263-74b3-7065-9fab-0fdcabb2f99b"
	linkCapturedOrgFeeRoute    = "01a24263-74be-77ea-8e97-3f61a1e4abdd"
)

// capturedLinkCreateRequestJSON is the body sent to
// POST /v2/organizations/{id}/ledgers/{id}/transaction-routes, byte for byte as
// the SDK serializes it, by the capture tr-ledger-create-links-corpo-sdk; the
// ledger answered 201 with capturedLinkCreatedRouteJSON.
const capturedLinkCreateRequestJSON = `{"title":"Pix out links sdk","description":"Pix out route with links","metadata":null,"operationRoutes":[` +
	`{"id":"01a24263-747b-76c9-8708-cd130f0b0f19","alias":"src"},` +
	`{"id":"01a24263-7490-70e6-9bd5-b18e6c43ea73"},` +
	`{"id":"01a24263-749b-7992-a5e1-cd76ca7c6bb2","alias":"fees","optional":true}]}`

// capturedLinkCreatedRouteJSON is the 201 body of that create: each link with
// the alias it was given, the id-only link without alias.
const capturedLinkCreatedRouteJSON = `{"id":"01a24268-cf3c-7924-a892-06a2de19067b","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Pix out links sdk","description":"Pix out route with links","createdAt":"2026-12-04T18:54:54.780597Z","updatedAt":"2026-12-04T18:54:54.780597Z","deletedAt":null,"operationRoutes":[` +
	`{"id":"01a24263-7490-70e6-9bd5-b18e6c43ea73","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link destination","description":"Link destination description","code":"LNK-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.888049Z","updatedAt":"2026-12-04T18:49:03.888049Z","deletedAt":null},` +
	`{"id":"01a24263-747b-76c9-8708-cd130f0b0f19","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link source","description":"Link source description","code":"LNK-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.867443Z","updatedAt":"2026-12-04T18:49:03.867443Z","deletedAt":null,"alias":"src"}],"optionalOperationRoutes":[` +
	`{"id":"01a24263-749b-7992-a5e1-cd76ca7c6bb2","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link optional fee","description":"Link optional fee description","code":"LNK-FEE-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.899625Z","updatedAt":"2026-12-04T18:49:03.899625Z","deletedAt":null,"alias":"fees"}]}`

// capturedLinkUpdateRequestJSON is the body sent to
// PATCH /v2/organizations/{id}/ledgers/{id}/transaction-routes/{id}, byte for
// byte as the SDK serializes it, by the capture
// tr-ledger-update-links-corpo-sdk; the ledger answered 200 with
// capturedLinkUpdatedRouteJSON. The source link, sent without alias, kept the
// alias it had, and the optional link, not sent, stayed linked.
const capturedLinkUpdateRequestJSON = `{"operationRoutes":[` +
	`{"id":"01a24263-747b-76c9-8708-cd130f0b0f19"},` +
	`{"id":"01a24263-7490-70e6-9bd5-b18e6c43ea73","alias":"dst"}]}`

// capturedLinkUpdatedRouteJSON is the 200 body of that update.
const capturedLinkUpdatedRouteJSON = `{"id":"01a24263-74c8-7b87-b957-627bd681a186","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Pix out links","description":"Pix out route with links","createdAt":"2026-12-04T18:49:03.94475Z","updatedAt":"2026-12-04T18:54:54.827565Z","deletedAt":null,"operationRoutes":[` +
	`{"id":"01a24263-7490-70e6-9bd5-b18e6c43ea73","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link destination","description":"Link destination description","code":"LNK-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.888049Z","updatedAt":"2026-12-04T18:49:03.888049Z","deletedAt":null,"alias":"dst"},` +
	`{"id":"01a24263-747b-76c9-8708-cd130f0b0f19","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link source","description":"Link source description","code":"LNK-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.867443Z","updatedAt":"2026-12-04T18:49:03.867443Z","deletedAt":null,"alias":"src"}],"optionalOperationRoutes":[` +
	`{"id":"01a24263-749b-7992-a5e1-cd76ca7c6bb2","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link optional fee","description":"Link optional fee description","code":"LNK-FEE-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.899625Z","updatedAt":"2026-12-04T18:49:03.899625Z","deletedAt":null,"alias":"fees"}]}`

// newCapturedLinksCreateInput is the create the link captures sent: a required
// link with alias "src", a required id-only link and an optional link with
// alias "fees".
func newCapturedLinksCreateInput(title, description, src, dst, fee string) *models.CreateTransactionRouteInput {
	return models.NewCreateTransactionRouteInput(title, description, nil).WithOperationRouteLinks([]models.TransactionRouteLink{
		{ID: uuid.MustParse(src), Alias: "src"},
		{ID: uuid.MustParse(dst)},
		{ID: uuid.MustParse(fee), Alias: "fees", Optional: true},
	})
}

// newCapturedLinksUpdateInput is the update the link captures sent: the source
// link without alias and the destination link with alias "dst".
func newCapturedLinksUpdateInput(src, dst string) *models.UpdateTransactionRouteInput {
	return models.NewUpdateTransactionRouteInput().WithOperationRouteLinks([]models.TransactionRouteLink{
		{ID: uuid.MustParse(src)},
		{ID: uuid.MustParse(dst), Alias: "dst"},
	})
}

// linkAliases maps the id of each link of route, required or optional, to its
// alias, prefixing the optional ones with "optional:".
func linkAliases(route *models.TransactionRoute) map[string]string {
	aliases := map[string]string{}

	if route == nil {
		return aliases
	}

	for _, link := range route.OperationRoutes {
		aliases[link.ID.String()] = link.Alias
	}

	for _, link := range route.OptionalOperationRoutes {
		aliases["optional:"+link.ID.String()] = link.Alias
	}

	return aliases
}

// assertLinkAliases checks the link aliases of route against want.
func assertLinkAliases(t *testing.T, route *models.TransactionRoute, want map[string]string) {
	t.Helper()

	if got := linkAliases(route); !reflect.DeepEqual(got, want) {
		t.Fatalf("link aliases = %v, want %v", got, want)
	}
}

// TestV2TransactionRouteWritesOperationRouteLinks pins both ends of a /v2
// transaction-route write by ledger: plain UUIDs, objects and a mixed object
// list leave as the caller described them, and the route that comes back
// carries the alias of each link.
func TestV2TransactionRouteWritesOperationRouteLinks(t *testing.T) {
	createdAliases := map[string]string{
		linkCapturedDestRoute: "", linkCapturedSourceRoute: "src", "optional:" + linkCapturedFeeRoute: "fees",
	}

	creates := []struct {
		name  string
		input *models.CreateTransactionRouteInput
		want  string
	}{
		{
			"create-links-ledger: mixed object list",
			newCapturedLinksCreateInput("Pix out links sdk", "Pix out route with links", linkCapturedSourceRoute, linkCapturedDestRoute, linkCapturedFeeRoute),
			capturedLinkCreateRequestJSON,
		},
		{
			"create-links-ledger: objects",
			models.NewCreateTransactionRouteInput("Pix out links sdk", "Pix out route with links", nil).
				WithOperationRouteLinks([]models.TransactionRouteLink{
					{ID: uuid.MustParse(linkCapturedSourceRoute), Alias: "src"},
					{ID: uuid.MustParse(linkCapturedDestRoute), Alias: "dst"},
				}),
			`{"title":"Pix out links sdk","description":"Pix out route with links","metadata":null,` +
				`"operationRoutes":[{"id":"` + linkCapturedSourceRoute + `","alias":"src"},{"id":"` + linkCapturedDestRoute + `","alias":"dst"}]}`,
		},
		{
			"create-links-ledger: plain UUIDs",
			models.NewCreateTransactionRouteInput("Pix out links sdk", "Pix out route with links", []string{linkCapturedSourceRoute, linkCapturedDestRoute}).
				WithOptionalOperationRoutes([]uuid.UUID{uuid.MustParse(linkCapturedFeeRoute)}),
			`{"title":"Pix out links sdk","description":"Pix out route with links","metadata":null,` +
				`"operationRoutes":["` + linkCapturedSourceRoute + `","` + linkCapturedDestRoute + `"],"optionalOperationRoutes":["` + linkCapturedFeeRoute + `"]}`,
		},
	}

	for _, tt := range creates {
		t.Run(tt.name, func(t *testing.T) {
			var method, path, body string

			srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusCreated, capturedLinkCreatedRouteJSON)

			route, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).Create(context.Background(), v2Org, v2Ledger, tt.input)
			if err != nil {
				t.Fatalf("Create: %v", err)
			}

			if method != http.MethodPost || path != v2LedgerTransactionRoutesPath {
				t.Fatalf("create req = %s %s, want POST %s", method, path, v2LedgerTransactionRoutesPath)
			}

			if body != tt.want {
				t.Fatalf("body = %q, want exactly %q", body, tt.want)
			}

			assertLinkAliases(t, route, createdAliases)
		})
	}

	t.Run("update-links-enviados", func(t *testing.T) {
		var method, path, body string

		srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusOK, capturedLinkUpdatedRouteJSON)

		route, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).
			Update(context.Background(), v2Org, v2Ledger, linkCapturedRouteID, newCapturedLinksUpdateInput(linkCapturedSourceRoute, linkCapturedDestRoute))
		if err != nil {
			t.Fatalf("Update: %v", err)
		}

		if method != http.MethodPatch || path != v2LedgerTransactionRoutesPath+"/"+linkCapturedRouteID {
			t.Fatalf("update req = %s %s, want PATCH %s/%s", method, path, v2LedgerTransactionRoutesPath, linkCapturedRouteID)
		}

		// The SDK sends the same bytes the live ledger accepted.
		if body != capturedLinkUpdateRequestJSON {
			t.Fatalf("body = %q, want exactly %q", body, capturedLinkUpdateRequestJSON)
		}

		assertLinkAliases(t, route, map[string]string{
			linkCapturedDestRoute: "dst", linkCapturedSourceRoute: "src", "optional:" + linkCapturedFeeRoute: "fees",
		})
	})
}

// linkWrite is the create or the update of one /v2 transaction-route facade.
// call sends it with OperationRouteLinks when withLinks is true, and otherwise
// the same write with plain UUIDs.
type linkWrite struct {
	name, method, path string
	call               func(ctx context.Context, client *genledger.ClientWithResponses, enableIdempotency bool, withLinks bool) error
}

// transactionRouteLinkWrites is the create and the update of the by-ledger and
// the by-organization /v2 transaction-route facades.
func transactionRouteLinkWrites() []linkWrite {
	createInput := func(withLinks bool) *models.CreateTransactionRouteInput {
		if withLinks {
			return newCapturedLinksCreateInput("Pix out links sdk", "Pix out route with links", linkCapturedSourceRoute, linkCapturedDestRoute, linkCapturedFeeRoute)
		}

		return models.NewCreateTransactionRouteInput("Pix out links sdk", "Pix out route with links", []string{linkCapturedSourceRoute, linkCapturedDestRoute}).
			WithOptionalOperationRoutes([]uuid.UUID{uuid.MustParse(linkCapturedFeeRoute)})
	}

	updateInput := func(withLinks bool) *models.UpdateTransactionRouteInput {
		if withLinks {
			return newCapturedLinksUpdateInput(linkCapturedSourceRoute, linkCapturedDestRoute)
		}

		routes := []uuid.UUID{uuid.MustParse(linkCapturedSourceRoute), uuid.MustParse(linkCapturedDestRoute)}

		return &models.UpdateTransactionRouteInput{OperationRoutes: &routes}
	}

	const orgPath = "/v2/organizations/" + v2Org + "/transaction-routes"

	return []linkWrite{
		{"V2.TransactionRoutes.Create", http.MethodPost, v2LedgerTransactionRoutesPath,
			func(ctx context.Context, client *genledger.ClientWithResponses, enable bool, withLinks bool) error {
				_, err := newTransactionRoutesV2Facade(client, enable).Create(ctx, v2Org, v2Ledger, createInput(withLinks))
				return err
			}},
		{"V2.TransactionRoutes.Update", http.MethodPatch, v2LedgerTransactionRoutesPath + "/" + linkCapturedRouteID,
			func(ctx context.Context, client *genledger.ClientWithResponses, enable bool, withLinks bool) error {
				_, err := newTransactionRoutesV2Facade(client, enable).Update(ctx, v2Org, v2Ledger, linkCapturedRouteID, updateInput(withLinks))
				return err
			}},
		{"V2.OrganizationTransactionRoutes.Create", http.MethodPost, orgPath,
			func(ctx context.Context, client *genledger.ClientWithResponses, enable bool, withLinks bool) error {
				_, err := newOrganizationTransactionRoutesV2Facade(client, enable).Create(ctx, v2Org, createInput(withLinks))
				return err
			}},
		{"V2.OrganizationTransactionRoutes.Update", http.MethodPatch, orgPath + "/" + linkCapturedRouteID,
			func(ctx context.Context, client *genledger.ClientWithResponses, enable bool, withLinks bool) error {
				_, err := newOrganizationTransactionRoutesV2Facade(client, enable).Update(ctx, v2Org, linkCapturedRouteID, updateInput(withLinks))
				return err
			}},
	}
}

// linkIdempotencyPolicy is one X-Idempotency configuration of a write and
// the header it must produce.
type linkIdempotencyPolicy struct {
	name   string
	ctx    context.Context
	enable bool
	keysOK func([]string) bool
	want   string
}

// linkIdempotencyPolicies is the default, the context key and the gate on.
func linkIdempotencyPolicies() []linkIdempotencyPolicy {
	return []linkIdempotencyPolicy{
		{"without a key by default", context.Background(), false, noIdempotencyKey, "the header absent"},
		{"with the context key", sdkctx.WithIdempotencyKey(context.Background(), "caller-key"), false, callerIdempotencyKey, "exactly caller-key"},
		{"with idempotency on", context.Background(), true, generatedIdempotencyKey, "one generated key"},
	}
}

// TestV2TransactionRouteLinks_Idempotency pins idempotencia-e-reenvio-inalterados:
// a /v2 transaction-route write with OperationRouteLinks sends or omits
// X-Idempotency, and is resent or not, exactly as the same write with plain
// UUIDs.
func TestV2TransactionRouteLinks_Idempotency(t *testing.T) {
	for _, policy := range linkIdempotencyPolicies() {
		for _, write := range transactionRouteLinkWrites() {
			checkLinkWriteHeaders(t, policy, write)
		}
	}

	// A 503 answered once: the retry layer resends a keyed write with the
	// same key and the same body, and does not resend a keyless one. The links
	// do not change either outcome.
	for _, policy := range linkIdempotencyPolicies() {
		for _, write := range transactionRouteLinkWrites() {
			t.Run("idempotencia-e-reenvio-inalterados/resend/"+policy.name+"/"+write.name, func(t *testing.T) {
				checkLinkWriteResend(t, policy, write)
			})
		}
	}
}

// checkLinkWriteHeaders runs write with plain UUIDs and with links under
// policy, each as its own subtest, and checks the X-Idempotency it sent.
func checkLinkWriteHeaders(t *testing.T, policy linkIdempotencyPolicy, write linkWrite) {
	t.Helper()

	for _, withLinks := range []bool{false, true} {
		name := "idempotencia-e-reenvio-inalterados/" + policy.name + "/" + write.name + "/plain UUIDs"
		if withLinks {
			name = "idempotencia-e-reenvio-inalterados/" + policy.name + "/" + write.name + "/links"
		}

		t.Run(name, func(t *testing.T) {
			checkOrgWriteKeys(t, capturedLinkCreatedRouteJSON, write.method, write.path, func(srv *httptest.Server) error {
				return write.call(policy.ctx, newTestLedgerClient(t, srv), policy.enable, withLinks)
			}, policy.keysOK, policy.want)
		})
	}
}

// sendLinkWriteAfter503 sends write through a retrying client against a server
// that answers the first request with 503, and returns every request it got.
func sendLinkWriteAfter503(t *testing.T, policy linkIdempotencyPolicy, write linkWrite, withLinks bool) []apRequest {
	t.Helper()

	var calls atomic.Int32

	rec, srv := newAPServerFunc(t, func(*http.Request) (int, string) {
		if calls.Add(1) == 1 {
			return http.StatusServiceUnavailable, ""
		}

		return http.StatusOK, capturedLinkCreatedRouteJSON
	})

	_ = write.call(policy.ctx, newRetryingTestLedgerClient(t, srv), policy.enable, withLinks)

	return rec.all()
}

// checkLinkWriteResend checks that write with links is resent after a 503
// exactly as with plain UUIDs: the same number of attempts, two with a key and
// one without, each with the first attempt's key and body.
func checkLinkWriteResend(t *testing.T, policy linkIdempotencyPolicy, write linkWrite) {
	t.Helper()

	plain, linked := sendLinkWriteAfter503(t, policy, write, false), sendLinkWriteAfter503(t, policy, write, true)

	if len(plain) != len(linked) {
		t.Fatalf("attempts = %d with links, %d with plain UUIDs, want the same", len(linked), len(plain))
	}

	keys := linked[0].header.Values(idempotencyHeader)
	if wantAttempts := map[bool]int{false: 1, true: 2}[!noIdempotencyKey(keys)]; len(linked) != wantAttempts {
		t.Fatalf("attempts = %d, want %d for keys %q", len(linked), wantAttempts, keys)
	}

	for i, req := range linked {
		if got := req.header.Values(idempotencyHeader); !reflect.DeepEqual(got, keys) || req.body != linked[0].body {
			t.Fatalf("attempt %d sent keys %q and body %q, want the first attempt's %q and %q",
				i, got, req.body, keys, linked[0].body)
		}
	}
}
