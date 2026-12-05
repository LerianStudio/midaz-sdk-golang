// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

const (
	reversalTxPath = "/v2/organizations/" + txOrgID + "/ledgers/" + txLedgerID + "/transactions/" + txID + "/reversal"
	reversalTxID   = "0199a700-0000-7000-8000-0000000000e1"
	idsAccountA    = "0199a700-0000-7000-8000-00000000000a"
	idsAccountB    = "0199a700-0000-7000-8000-00000000000b"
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

// TestAccountsList_IDsFilter pins the ids filter on both surfaces: one
// comma-separated query value, and iterators that send one request without a
// page number, which the server refuses together with ids.
func TestAccountsList_IDsFilter(t *testing.T) {
	opts := models.AccountsListOpts{Filters: models.AccountsFilters{IDs: []string{idsAccountA, idsAccountB}}}

	lists := []struct {
		name  string
		path  string
		pages func(*testing.T, *httptest.Server) ([]*models.ListResponse[models.Account], error)
	}{
		{"v1", "/v1/organizations/" + txOrgID + "/ledgers/" + txLedgerID + "/accounts", func(t *testing.T, srv *httptest.Server) ([]*models.ListResponse[models.Account], error) {
			t.Helper()
			return CollectAll(newTestAccountsFacade(t, srv).Pages(context.Background(), txOrgID, txLedgerID, opts))
		}},
		{"v2", "/v2/organizations/" + txOrgID + "/ledgers/" + txLedgerID + "/accounts", func(t *testing.T, srv *httptest.Server) ([]*models.ListResponse[models.Account], error) {
			t.Helper()
			return CollectAll(newTestAccountsV2Facade(t, srv, true).Pages(context.Background(), txOrgID, txLedgerID, opts))
		}},
	}

	for _, l := range lists {
		t.Run(l.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK,
				`{"items":[{"id":"`+idsAccountA+`"},{"id":"`+idsAccountB+`"}],"limit":2}`)

			pages, err := l.pages(t, srv)
			require.NoError(t, err)
			require.Len(t, pages, 1)
			assert.Len(t, pages[0].Items, 2)

			req := rec.only(t)
			assert.Equal(t, http.MethodGet, req.method)
			assert.Equal(t, l.path, req.path)
			assert.Equal(t, idsAccountA+","+idsAccountB, req.query.Get("ids"))
			assert.Empty(t, req.query.Get("page"))
			assert.Empty(t, req.query.Get("limit"))
		})
	}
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
		ids  func(*testing.T, *httptest.Server) ([]string, error)
	}{
		{"v1 transactions", func(t *testing.T, srv *httptest.Server) ([]string, error) {
			t.Helper()
			items, err := CollectAll(newTestTransactionsFacade(t, srv).All(ctx, txOrgID, txLedgerID, models.TransactionsListOpts{CursorListOpts: cursorOpts}))
			return idsOf(items, func(x models.Transaction) string { return x.ID }), err
		}},
		{"v2 transactions", func(t *testing.T, srv *httptest.Server) ([]string, error) {
			t.Helper()
			items, err := CollectAll(newTestTransactionsV2Facade(t, srv).All(ctx, txOrgID, txLedgerID, models.TransactionsListOpts{CursorListOpts: cursorOpts}))
			return idsOf(items, func(x models.TransactionV2) string { return x.ID }), err
		}},
		{"v1 operations", func(t *testing.T, srv *httptest.Server) ([]string, error) {
			t.Helper()
			items, err := CollectAll(newTestOperationsFacade(t, srv).ListOperationsAll(ctx, txOrgID, txLedgerID, txID, models.OperationsListOpts{CursorListOpts: cursorOpts}))
			return idsOf(items, func(x models.Operation) string { return x.ID }), err
		}},
		{"v1 account operations", func(t *testing.T, srv *httptest.Server) ([]string, error) {
			t.Helper()
			items, err := CollectAll(newTestAccountsFacade(t, srv).ListOperationsAll(ctx, txOrgID, txLedgerID, txID, models.AccountOperationsListOpts{CursorListOpts: cursorOpts}))
			return idsOf(items, func(x models.Operation) string { return x.ID }), err
		}},
		{"v2 operations", func(t *testing.T, srv *httptest.Server) ([]string, error) {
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
