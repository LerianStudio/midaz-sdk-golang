// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

const (
	reversalTxPath = "/v2/organizations/" + txOrgID + "/ledgers/" + txLedgerID + "/transactions/" + txID + "/reversal"
	revertTxPath   = "/v2/organizations/" + txOrgID + "/ledgers/" + txLedgerID + "/transactions/" + txID + "/revert"
	revertedBody   = `{"id":"` + reversalTxID + `","parentTransactionId":"` + txID + `","status":{"code":"APPROVED"}}`
	revertExcID    = "01a23397-ddde-727a-b2ff-91f3e34e4782"
	reversalTxID   = "0199a700-0000-7000-8000-0000000000e1"
	idsAccountA    = "0199a700-0000-7000-8000-00000000000a"
	idsAccountB    = "0199a700-0000-7000-8000-00000000000b"
	idsHolderA     = "0199a700-0000-7000-8000-0000000000a1"
	idsHolderB     = "0199a700-0000-7000-8000-0000000000b2"
)

// TestTransactionsV2_GetReversal pins the reversal read: the route, both
// answers, the refused path id and the server refusal passed on.
func TestTransactionsV2_GetReversal(t *testing.T) {
	tests := []struct {
		name string
		body string
		want models.TransactionReversal
	}{
		{"reverted", `{"reverted":true,"reversalTransactionId":"` + reversalTxID + `"}`,
			models.TransactionReversal{Reverted: true, ReversalTransactionID: reversalTxID}},
		{"not reverted", `{"reverted":false}`, models.TransactionReversal{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, tt.body)

			got, err := newTestTransactionsV2Facade(t, srv).GetReversal(context.Background(), txOrgID, txLedgerID, txID)
			require.NoError(t, err)

			req := rec.only(t)
			assert.Equal(t, http.MethodGet, req.method)
			assert.Equal(t, reversalTxPath, req.path)
			assert.Empty(t, req.raw)
			assert.Equal(t, tt.want, *got)
		})
	}

	t.Run("empty transaction id is refused before the wire", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, `{"reverted":false}`)

		got, err := newTestTransactionsV2Facade(t, srv).GetReversal(context.Background(), txOrgID, txLedgerID, "")
		require.Error(t, err)
		assert.Nil(t, got)
		assert.True(t, sdkerrors.IsValidationError(err))
		assert.Empty(t, rec.all())
	})

	t.Run("server refusal comes back as the API error", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusNotFound, `{"code":"0007","title":"Entity Not Found","message":"not found"}`)

		got, err := newTestTransactionsV2Facade(t, srv).GetReversal(context.Background(), txOrgID, txLedgerID, txID)
		require.Error(t, err)
		assert.Nil(t, got)
		assert.Equal(t, http.StatusNotFound, sdkerrors.GetStatusCode(err))
	})
}

// TestTransactionsV2_RevertWithInput pins the revert body on the wire: only the
// filled fields, no body for an empty input, the local refusals that send
// nothing, and the server refusal of the exception passed on with its code.
func TestTransactionsV2_RevertWithInput(t *testing.T) {
	tests := []struct {
		name     string
		input    *models.RevertTransactionV2Input
		wantBody string // empty means no body at all
	}{
		{"revert-input-ambos-os-campos",
			&models.RevertTransactionV2Input{Description: "estorno", AccountBlockExceptionID: revertExcID},
			`{"accountBlockExceptionId":"` + revertExcID + `","description":"estorno"}`},
		{"revert-input-so-excecao",
			&models.RevertTransactionV2Input{AccountBlockExceptionID: revertExcID},
			`{"accountBlockExceptionId":"` + revertExcID + `"}`},
		{"revert-input-so-descricao",
			&models.RevertTransactionV2Input{Description: "estorno"},
			`{"description":"estorno"}`},
		{"revert-input-vazio-sem-corpo", &models.RevertTransactionV2Input{}, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusCreated, revertedBody)

			got, err := newTestTransactionsV2Facade(t, srv).RevertWithInput(context.Background(), txOrgID, txLedgerID, txID, tt.input)
			require.NoError(t, err)
			assert.Equal(t, reversalTxID, got.ID)
			assert.Equal(t, txID, got.ParentTransactionID)

			req := rec.only(t)
			assert.Equal(t, http.MethodPost, req.method)
			assert.Equal(t, revertTxPath, req.path)

			if tt.wantBody == "" {
				assert.Empty(t, req.body)
				return
			}

			assert.JSONEq(t, tt.wantBody, req.body)
		})
	}

	t.Run("revert-input-so-descricao: same bytes as RevertWithDescription", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, revertedBody)
		f := newTestTransactionsV2Facade(t, srv)

		_, err := f.RevertWithInput(context.Background(), txOrgID, txLedgerID, txID, &models.RevertTransactionV2Input{Description: "estorno"})
		require.NoError(t, err)
		_, err = f.RevertWithDescription(context.Background(), txOrgID, txLedgerID, txID, "estorno")
		require.NoError(t, err)

		reqs := rec.all()
		require.Len(t, reqs, 2)
		assert.Equal(t, reqs[1].body, reqs[0].body)
		assert.Equal(t, reqs[1].header.Get("Content-Type"), reqs[0].header.Get("Content-Type"))
	})

	t.Run("revert-input-vazio-sem-corpo: same request as Revert", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, revertedBody)
		f := newTestTransactionsV2Facade(t, srv)

		_, err := f.RevertWithInput(context.Background(), txOrgID, txLedgerID, txID, &models.RevertTransactionV2Input{})
		require.NoError(t, err)
		_, err = f.Revert(context.Background(), txOrgID, txLedgerID, txID)
		require.NoError(t, err)

		reqs := rec.all()
		require.Len(t, reqs, 2)
		assert.Empty(t, reqs[0].body)
		assert.Equal(t, reqs[1].header.Get("Content-Type"), reqs[0].header.Get("Content-Type"))
		assert.Equal(t, reqs[1].header.Get("Content-Length"), reqs[0].header.Get("Content-Length"))
	})

	refusals := []struct {
		name      string
		input     *models.RevertTransactionV2Input
		wantField string
	}{
		{"revert-input-nil-recusado", nil, ""},
		{"revert-input-uuid-invalido", &models.RevertTransactionV2Input{AccountBlockExceptionID: "nope"}, "accountBlockExceptionId"},
	}

	for _, tt := range refusals {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusCreated, revertedBody)

			got, err := newTestTransactionsV2Facade(t, srv).RevertWithInput(context.Background(), txOrgID, txLedgerID, txID, tt.input)
			require.Error(t, err)
			assert.Nil(t, got)
			assert.True(t, sdkerrors.IsValidationError(err))
			assert.Empty(t, rec.all())

			if tt.wantField != "" {
				assert.Contains(t, err.Error(), tt.wantField)
			}
		})
	}

	t.Run("revert-input-path-vazio", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, revertedBody)
		f := newTestTransactionsV2Facade(t, srv)

		got, err := f.RevertWithInput(context.Background(), txOrgID, txLedgerID, "", &models.RevertTransactionV2Input{Description: "estorno"})
		require.Error(t, err)
		assert.Nil(t, got)

		_, plainErr := f.Revert(context.Background(), txOrgID, txLedgerID, "")
		require.Error(t, plainErr)

		var withInput, plain *sdkerrors.Error
		require.ErrorAs(t, err, &withInput)
		require.ErrorAs(t, plainErr, &plain)
		assert.Equal(t, plain.Category, withInput.Category)
		assert.Equal(t, plain.Code, withInput.Code)
		assert.Equal(t, plain.Message, withInput.Message)
		assert.Equal(t, "V2.Transactions.RevertWithInput", withInput.Operation)
		assert.Empty(t, rec.all())
	})

	t.Run("revert-excecao-inexistente", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusUnprocessableEntity, capturedV2Refusal0508ExceptionInvalidJSON)

		got, err := newTestTransactionsV2Facade(t, srv).RevertWithInput(context.Background(), txOrgID, txLedgerID, txID,
			&models.RevertTransactionV2Input{AccountBlockExceptionID: revertExcID})
		require.Error(t, err)
		assert.Nil(t, got)

		var sdkErr *sdkerrors.Error
		require.ErrorAs(t, err, &sdkErr)
		assert.Equal(t, http.StatusUnprocessableEntity, sdkErr.StatusCode)
		assert.Equal(t, "0508", sdkErr.APICode)
		assert.Len(t, rec.all(), 1)
	})
}

// TestAccountsListByIDs pins the ids read on both surfaces: one request with
// the IDs comma-separated and no page or limit, which the server refuses beside
// ids, and a local refusal of an empty list.
func TestAccountsListByIDs(t *testing.T) {
	ids := []string{idsAccountA, idsAccountB}
	base := "/organizations/" + txOrgID + "/ledgers/" + txLedgerID + "/accounts"

	lists := []struct {
		name string
		path string
		call func(*testing.T, *httptest.Server, []string) (*models.ListResponse[models.Account], error)
	}{
		{"v1", "/v1" + base, func(t *testing.T, srv *httptest.Server, ids []string) (*models.ListResponse[models.Account], error) {
			t.Helper()
			return newTestAccountsFacade(t, srv).ListByIDs(context.Background(), txOrgID, txLedgerID, ids)
		}},
		{"v2", "/v2" + base, func(t *testing.T, srv *httptest.Server, ids []string) (*models.ListResponse[models.Account], error) {
			t.Helper()
			return newTestAccountsV2Facade(t, srv, true).ListByIDs(context.Background(), txOrgID, txLedgerID, ids)
		}},
	}

	for _, l := range lists {
		t.Run(l.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK,
				`{"items":[{"id":"`+idsAccountA+`"},{"id":"`+idsAccountB+`"}],"limit":2}`)

			page, err := l.call(t, srv, ids)
			require.NoError(t, err)
			assert.Len(t, page.Items, 2)

			req := rec.only(t)
			assert.Equal(t, http.MethodGet, req.method)
			assert.Equal(t, l.path, req.path)
			assert.Equal(t, idsAccountA+","+idsAccountB, req.query.Get("ids"))
			assert.Len(t, req.query, 1)
		})

		t.Run(l.name+" empty", func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, `{"items":[]}`)

			_, err := l.call(t, srv, nil)
			require.Error(t, err)
			assert.True(t, sdkerrors.IsValidationError(err))
			assert.Empty(t, rec.all())
		})
	}
}

// TestHoldersListByIDs pins the holder read by IDs: one request with only ids,
// comma-separated as given, the server's order and repetition passed through,
// the local refusals of 0 and 101 IDs and of an empty orgID, and the server
// refusal of a malformed ID classified with its code.
func TestHoldersListByIDs(t *testing.T) {
	path := "/v2/organizations/" + txOrgID + "/holders"
	listBody := func(ids ...string) string {
		items := make([]string, 0, len(ids))
		for _, id := range ids {
			items = append(items, `{"id":"`+id+`"}`)
		}

		return `{"items":[` + strings.Join(items, ",") + `],"limit":` + fmt.Sprint(len(ids)) + `}`
	}
	holderIDs := func(page *models.ListResponse[models.Holder]) []string {
		return idsOf(page.Items, func(h models.Holder) string {
			if h.ID == nil {
				return ""
			}

			return h.ID.String()
		})
	}

	t.Run("holders-by-ids-envio", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, listBody(idsHolderA, idsHolderB))

		page, err := newTestHoldersFacade(t, srv).ListByIDs(context.Background(), txOrgID, []string{idsHolderA, idsHolderB})
		require.NoError(t, err)
		assert.Equal(t, []string{idsHolderA, idsHolderB}, holderIDs(page))

		req := rec.only(t)
		assert.Equal(t, http.MethodGet, req.method)
		assert.Equal(t, path, req.path)
		assert.Equal(t, idsHolderA+","+idsHolderB, req.query.Get("ids"))
		assert.Len(t, req.query, 1, "only ids: no page, limit, cursor, sort_order or filter")
	})

	t.Run("holders-by-ids-um", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, listBody(idsHolderA))

		page, err := newTestHoldersFacade(t, srv).ListByIDs(context.Background(), txOrgID, []string{idsHolderA})
		require.NoError(t, err)
		assert.Equal(t, []string{idsHolderA}, holderIDs(page))

		req := rec.only(t)
		assert.Equal(t, idsHolderA, req.query.Get("ids"))
		assert.Len(t, req.query, 1, "only ids")
	})

	t.Run("holders-by-ids-ordem-do-servidor", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, listBody(idsHolderB, idsHolderA))

		page, err := newTestHoldersFacade(t, srv).ListByIDs(context.Background(), txOrgID, []string{idsHolderA, idsHolderB})
		require.NoError(t, err)
		assert.Equal(t, []string{idsHolderB, idsHolderA}, holderIDs(page), "the response order, not the requested one")
		assert.Equal(t, idsHolderA+","+idsHolderB, rec.only(t).query.Get("ids"))
	})

	t.Run("holders-by-ids-repetido", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, listBody(idsHolderA))

		page, err := newTestHoldersFacade(t, srv).ListByIDs(context.Background(), txOrgID, []string{idsHolderA, idsHolderA})
		require.NoError(t, err)
		assert.Equal(t, []string{idsHolderA}, holderIDs(page), "what the server answered")
		assert.Equal(t, idsHolderA+","+idsHolderA, rec.only(t).query.Get("ids"), "sent as given, not deduplicated")
	})

	t.Run("holders-by-ids-100", func(t *testing.T) {
		ids := make([]string, 100)
		for i := range ids {
			ids[i] = fmt.Sprintf("0199a700-0000-7000-8000-%012d", i)
		}

		rec, srv := newAPServer(t, http.StatusOK, listBody(ids...))

		page, err := newTestHoldersFacade(t, srv).ListByIDs(context.Background(), txOrgID, ids)
		require.NoError(t, err)
		assert.Len(t, page.Items, 100)
		assert.Equal(t, strings.Join(ids, ","), rec.only(t).query.Get("ids"))
	})

	refusals := []struct {
		name  string
		orgID string
		ids   []string
	}{
		{"holders-by-ids-vazio: nil", txOrgID, nil},
		{"holders-by-ids-vazio: empty", txOrgID, []string{}},
		{"holders-by-ids-101", txOrgID, make([]string, 101)},
		{"empty orgID", "", []string{idsHolderA}},
	}

	for _, tt := range refusals {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, listBody())

			page, err := newTestHoldersFacade(t, srv).ListByIDs(context.Background(), tt.orgID, tt.ids)
			require.Error(t, err)
			assert.Nil(t, page)
			assert.True(t, sdkerrors.IsValidationError(err))
			assert.Empty(t, rec.all())
		})
	}

	t.Run("holders-by-ids-formato-invalido", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusBadRequest,
			`{"type":"https://errors.lerian.studio/v1/0082","title":"Invalid Query Parameter","status":400,"detail":"One or more query parameters are in an incorrect format.","code":"0082"}`)

		page, err := newTestHoldersFacade(t, srv).ListByIDs(context.Background(), txOrgID, []string{"nope"})
		require.Error(t, err)
		assert.Nil(t, page)

		var sdkErr *sdkerrors.Error
		require.ErrorAs(t, err, &sdkErr)
		assert.Equal(t, http.StatusBadRequest, sdkErr.StatusCode)
		assert.Equal(t, "0082", sdkErr.APICode)
		assert.Equal(t, sdkerrors.CategoryValidation, sdkErr.Category)
	})

	t.Run("holders-list-legado: List sends no ids", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, listBody(idsHolderA))

		_, err := newTestHoldersFacade(t, srv).List(context.Background(), txOrgID, models.HoldersListOpts{})
		require.NoError(t, err)
		assert.False(t, rec.only(t).query.Has("ids"))
	})
}

// TestArchivedDayPartialPages pins that every transaction and account-operation
// list keeps iterating while a cursor is present, including over an empty page
// that carries one: a page that reaches archived days may answer fewer than
// limit rows, even none.
func TestArchivedDayPartialPages(t *testing.T) {
	ctx := context.Background()
	cursorOpts := models.CursorListOpts{Limit: 2}

	paths := []struct {
		name string
		path string
		ids  func(*testing.T, *httptest.Server) ([]string, error)
	}{
		{"v1 transactions", "/v1/organizations/" + txOrgID + "/ledgers/" + txLedgerID + "/transactions", func(t *testing.T, srv *httptest.Server) ([]string, error) {
			t.Helper()
			items, err := CollectAll(newTestTransactionsFacade(t, srv).All(ctx, txOrgID, txLedgerID, models.TransactionsListOpts{CursorListOpts: cursorOpts}))
			return idsOf(items, func(x models.Transaction) string { return x.ID }), err
		}},
		{"v2 transactions", "/v2/organizations/" + txOrgID + "/ledgers/" + txLedgerID + "/transactions", func(t *testing.T, srv *httptest.Server) ([]string, error) {
			t.Helper()
			items, err := CollectAll(newTestTransactionsV2Facade(t, srv).All(ctx, txOrgID, txLedgerID, models.TransactionsListOpts{CursorListOpts: cursorOpts}))
			return idsOf(items, func(x models.TransactionV2) string { return x.ID }), err
		}},
		{"v1 operations", "/v1/organizations/" + txOrgID + "/ledgers/" + txLedgerID + "/accounts/" + txID + "/operations", func(t *testing.T, srv *httptest.Server) ([]string, error) {
			t.Helper()
			items, err := CollectAll(newTestOperationsFacade(t, srv).ListOperationsAll(ctx, txOrgID, txLedgerID, txID, models.OperationsListOpts{CursorListOpts: cursorOpts}))
			return idsOf(items, func(x models.Operation) string { return x.ID }), err
		}},
		{"v1 account operations", "/v1/organizations/" + txOrgID + "/ledgers/" + txLedgerID + "/accounts/" + txID + "/operations", func(t *testing.T, srv *httptest.Server) ([]string, error) {
			t.Helper()
			items, err := CollectAll(newTestAccountsFacade(t, srv).ListOperationsAll(ctx, txOrgID, txLedgerID, txID, models.AccountOperationsListOpts{CursorListOpts: cursorOpts}))
			return idsOf(items, func(x models.Operation) string { return x.ID }), err
		}},
		{"v2 operations", "/v2/organizations/" + txOrgID + "/ledgers/" + txLedgerID + "/accounts/" + txID + "/operations", func(t *testing.T, srv *httptest.Server) ([]string, error) {
			t.Helper()
			items, err := CollectAll(newOperationsV2Facade(newTestLedgerClient(t, srv), true).ListOperationsAll(ctx, txOrgID, txLedgerID, txID, models.OperationsListOpts{CursorListOpts: cursorOpts}))
			return idsOf(items, func(x models.Operation) string { return x.ID }), err
		}},
	}

	for _, p := range paths {
		t.Run(p.name, func(t *testing.T) {
			rec, srv := newAPServerFunc(t, func(r *http.Request) (int, string) {
				if r.URL.Query().Get("cursor") == "" {
					return http.StatusOK, `{"items":[],"limit":2,"next_cursor":"c1"}`
				}

				return http.StatusOK, `{"items":[{"id":"x1"},{"id":"x2"}],"limit":2}`
			})

			ids, err := p.ids(t, srv)
			require.NoError(t, err)
			assert.Equal(t, []string{"x1", "x2"}, ids)

			reqs := rec.all()
			require.Len(t, reqs, 2)
			assert.Equal(t, p.path, reqs[0].path)
			assert.Empty(t, reqs[0].query.Get("cursor"))
			assert.Equal(t, "c1", reqs[1].query.Get("cursor"))
		})
	}
}

func idsOf[T any](items []T, id func(T) string) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, id(it))
	}

	return out
}
