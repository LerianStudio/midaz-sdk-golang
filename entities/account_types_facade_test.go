// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"errors"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

const (
	accountTypesOrgID    = "11111111-1111-1111-1111-111111111111"
	accountTypesLedgerID = "22222222-2222-2222-2222-222222222222"
)

func accountTypesBase() string {
	return "/v1/organizations/" + accountTypesOrgID + "/ledgers/" + accountTypesLedgerID + "/account-types"
}

// TestAccountTypesFacade_ListAndPaginate is
// account-types-v1-all-entrega-todas-as-paginas: All on the /v1 facade, against
// a fake server that paginates by cursor and ignores page as the real one does,
// returns the three account types in exactly two requests on the /v1 path, the
// second carrying the first page's next_cursor. The shared cursor scenarios for
// /v1 and /v2 live in TestAccountTypesFacade_PaginateByCursor.
func TestAccountTypesFacade_ListAndPaginate(t *testing.T) {
	var (
		queries []url.Values
		paths   []string
	)

	srv := httptest.NewServer(accountTypesCursorHandler(t, &queries, &paths))
	defer srv.Close()

	all, err := CollectAll(newTestAccountTypesFacade(t, srv).All(context.Background(), accountTypesOrgID, accountTypesLedgerID,
		models.AccountTypesListOpts{PageListOpts: models.PageListOpts{Limit: 2}}))
	if err != nil {
		t.Fatalf("CollectAll: %v", err)
	}

	if len(all) != 3 || all[0].KeyValue != "CASH" || all[1].KeyValue != "AR" || all[2].KeyValue != "AP" {
		t.Fatalf("All = %+v", all)
	}

	if len(queries) != 2 {
		t.Fatalf("requests = %d, want exactly 2 (queries %v)", len(queries), queries)
	}

	assertExactQuery(t, queries[0], map[string]string{"limit": "2"})
	assertExactQuery(t, queries[1], map[string]string{"limit": "2", "cursor": accountTypesNextAfter})

	for i, p := range paths {
		if p != accountTypesBase() {
			t.Fatalf("request %d path = %q, want %q", i+1, p, accountTypesBase())
		}
	}
}

// TestAccountTypesFacade_CRUD round-trips Create/Get/Update/Delete over the
// generated client on the org+ledger-scoped path. Get also asserts the
// uuid.UUID response fields decode straight into the public model.
//
//nolint:revive // cognitive-complexity: four CRUD subtests, each with its own httptest server closure and assertions; the complexity is the subtest count, not branching logic. Matches the repo's per-test convention.
func TestAccountTypesFacade_CRUD(t *testing.T) {
	const id = "55555555-5555-5555-5555-555555555555"

	t.Run("create", func(t *testing.T) {
		var m, p, body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"` + id + `","name":"Cash","keyValue":"CASH","defaultDirection":"debit"}`))
		}))
		defer srv.Close()

		at, err := newTestAccountTypesFacade(t, srv).Create(context.Background(), accountTypesOrgID, accountTypesLedgerID,
			models.NewCreateAccountTypeInput("Cash", "CASH").WithDefaultDirection("debit"))
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if m != http.MethodPost || p != accountTypesBase() {
			t.Fatalf("create req = %s %s, want POST %s", m, p, accountTypesBase())
		}
		if !strings.Contains(body, `"keyValue":"CASH"`) || !strings.Contains(body, `"name":"Cash"`) || !strings.Contains(body, `"defaultDirection":"debit"`) {
			t.Fatalf("body = %q, want marshaled CreateAccountTypeInput", body)
		}
		if at.ID.String() != id || at.KeyValue != "CASH" || at.DefaultDirection != "debit" {
			t.Fatalf("Create returned %+v", at)
		}
	})

	t.Run("get", func(t *testing.T) {
		var m, p string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","name":"Cash","keyValue":"CASH","defaultDirection":"debit"}`))
		}))
		defer srv.Close()

		at, err := newTestAccountTypesFacade(t, srv).Get(context.Background(), accountTypesOrgID, accountTypesLedgerID, id)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if m != http.MethodGet || p != accountTypesBase()+"/"+id {
			t.Fatalf("get req = %s %s", m, p)
		}
		if at.ID.String() != id || at.DefaultDirection != "debit" {
			t.Fatalf("Get returned %+v", at)
		}
	})

	t.Run("update", func(t *testing.T) {
		var m, p, body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","name":"Renamed","keyValue":"CASH"}`))
		}))
		defer srv.Close()

		at, err := newTestAccountTypesFacade(t, srv).Update(context.Background(), accountTypesOrgID, accountTypesLedgerID, id, models.NewUpdateAccountTypeInput().WithName("Renamed"))
		if err != nil {
			t.Fatalf("Update: %v", err)
		}
		if m != http.MethodPatch || p != accountTypesBase()+"/"+id {
			t.Fatalf("update req = %s %s", m, p)
		}
		if !strings.Contains(body, `"name":"Renamed"`) {
			t.Fatalf("body = %q, want marshaled UpdateAccountTypeInput", body)
		}
		if at.Name != "Renamed" {
			t.Fatalf("Update returned %+v", at)
		}
	})

	t.Run("delete", func(t *testing.T) {
		var m, p string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()

		if err := newTestAccountTypesFacade(t, srv).Delete(context.Background(), accountTypesOrgID, accountTypesLedgerID, id); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if m != http.MethodDelete || p != accountTypesBase()+"/"+id {
			t.Fatalf("delete req = %s %s", m, p)
		}
	})
}

// TestAccountTypesFacade_ErrorDecodes asserts RFC 9457 decode with request-ID.
func TestAccountTypesFacade_ErrorDecodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-at-422")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"code":"LEDGER-0009","title":"Invalid","status":422}`))
	}))
	defer srv.Close()

	_, err := newTestAccountTypesFacade(t, srv).Create(context.Background(), accountTypesOrgID, accountTypesLedgerID, &models.CreateAccountTypeInput{
		Name: "Cash", KeyValue: "CASH",
	})
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "LEDGER-0009" || sdkErr.RequestID != "req-at-422" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestAccountTypesFacade_Filters is the per-resource differentiator. KeyValue
// maps to a generated param slot; name and include_deleted have no slot and
// must be injected via request editors. A regression that drops any filter
// surfaces here.
func TestAccountTypesFacade_Filters(t *testing.T) {
	var q url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"limit":7}`))
	}))
	defer srv.Close()

	_, err := newTestAccountTypesFacade(t, srv).List(context.Background(), accountTypesOrgID, accountTypesLedgerID, models.AccountTypesListOpts{
		PageListOpts: models.PageListOpts{Limit: 7},
		Filters:      models.AccountTypesFilters{Name: "Cash", KeyValue: "CASH", IncludeDeleted: true},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got := q.Get("key_value"); got != "CASH" {
		t.Fatalf("key_value = %q, want CASH (param slot)", got)
	}
	if got := q.Get("name"); got != "Cash" {
		t.Fatalf("name = %q, want Cash (editor must inject it)", got)
	}
	if got := q.Get("include_deleted"); got != "true" {
		t.Fatalf("include_deleted = %q, want true (editor must inject it)", got)
	}
	if got := q.Get("limit"); got != "7" {
		t.Fatalf("limit = %q, want 7 (editor must preserve params)", got)
	}
}

// TestAccountTypesFacade_WriteReplaySafe is the money-path 401-replay guard:
// the write body must survive the auth round tripper's post-401 replay.
func TestAccountTypesFacade_WriteReplaySafe(t *testing.T) {
	var attempts int
	var replayed string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"LEDGER-0001","title":"Unauthorized","status":401}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		replayed = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"55555555-5555-5555-5555-555555555555","name":"Cash","keyValue":"CASH"}`))
	}))
	defer srv.Close()

	_, err := newTestAccountTypesFacade(t, srv).Create(context.Background(), accountTypesOrgID, accountTypesLedgerID, &models.CreateAccountTypeInput{
		Name: "Cash", KeyValue: "CASH",
	})
	if err != nil {
		t.Fatalf("Create with one 401 refresh: %v", err)
	}
	if attempts < 2 {
		t.Fatalf("attempts = %d, want >= 2", attempts)
	}
	if !strings.Contains(replayed, `"keyValue":"CASH"`) {
		t.Fatalf("replayed body = %q, want full JSON", replayed)
	}
}

func newTestAccountTypesFacade(t *testing.T, srv *httptest.Server) *accountTypesFacade {
	t.Helper()
	return newAccountTypesFacade(newTestLedgerClient(t, srv), true)
}

// accountTypesVersion is one of the two account-types facades (/v1 and /v2),
// erased to the three methods the pagination tests drive, so every cursor
// scenario runs against both.
type accountTypesVersion struct {
	name  string
	path  string
	list  func(srv *httptest.Server, ctx context.Context, opts models.AccountTypesListOpts) (*models.ListResponse[models.AccountType], error)
	pages func(srv *httptest.Server, ctx context.Context, opts models.AccountTypesListOpts) iter.Seq2[*models.ListResponse[models.AccountType], error]
	all   func(srv *httptest.Server, ctx context.Context, opts models.AccountTypesListOpts) iter.Seq2[models.AccountType, error]
}

func accountTypesVersions(t *testing.T) []accountTypesVersion {
	t.Helper()

	v1 := func(srv *httptest.Server) *accountTypesFacade { return newTestAccountTypesFacade(t, srv) }
	v2 := func(srv *httptest.Server) *accountTypesV2Facade {
		return newAccountTypesV2Facade(newTestLedgerClient(t, srv), true)
	}

	return []accountTypesVersion{
		{
			name: "v1",
			path: accountTypesBase(),
			list: func(srv *httptest.Server, ctx context.Context, opts models.AccountTypesListOpts) (*models.ListResponse[models.AccountType], error) {
				return v1(srv).List(ctx, accountTypesOrgID, accountTypesLedgerID, opts)
			},
			pages: func(srv *httptest.Server, ctx context.Context, opts models.AccountTypesListOpts) iter.Seq2[*models.ListResponse[models.AccountType], error] {
				return v1(srv).Pages(ctx, accountTypesOrgID, accountTypesLedgerID, opts)
			},
			all: func(srv *httptest.Server, ctx context.Context, opts models.AccountTypesListOpts) iter.Seq2[models.AccountType, error] {
				return v1(srv).All(ctx, accountTypesOrgID, accountTypesLedgerID, opts)
			},
		},
		{
			name: "v2",
			path: "/v2/organizations/" + accountTypesOrgID + "/ledgers/" + accountTypesLedgerID + "/account-types",
			list: func(srv *httptest.Server, ctx context.Context, opts models.AccountTypesListOpts) (*models.ListResponse[models.AccountType], error) {
				return v2(srv).List(ctx, accountTypesOrgID, accountTypesLedgerID, opts)
			},
			pages: func(srv *httptest.Server, ctx context.Context, opts models.AccountTypesListOpts) iter.Seq2[*models.ListResponse[models.AccountType], error] {
				return v2(srv).Pages(ctx, accountTypesOrgID, accountTypesLedgerID, opts)
			},
			all: func(srv *httptest.Server, ctx context.Context, opts models.AccountTypesListOpts) iter.Seq2[models.AccountType, error] {
				return v2(srv).All(ctx, accountTypesOrgID, accountTypesLedgerID, opts)
			},
		},
	}
}

// TestAccountTypesFacade_ListQuery pins what List puts on the wire, on /v1 and
// /v2:
//   - account-types-v1-list-envia-cursor / account-types-v2-list-envia-cursor:
//     Cursor is sent as cursor through the generated slot;
//   - page-em-account-types-continua-enviado: Page 2 is still sent as page=2,
//     as before, although the server ignores it;
//   - list-sem-campos-novos-preserva-a-query: with Cursor unset the query is
//     exactly the one sent before the field existed, with no cursor key.
func TestAccountTypesFacade_ListQuery(t *testing.T) {
	cases := []struct {
		name string
		opts models.AccountTypesListOpts
		want map[string]string
	}{
		{
			name: "list-envia-cursor",
			opts: models.AccountTypesListOpts{PageListOpts: models.PageListOpts{Limit: 2}, Cursor: "c-1"},
			want: map[string]string{"limit": "2", "cursor": "c-1"},
		},
		{
			name: "page-em-account-types-continua-enviado",
			opts: models.AccountTypesListOpts{PageListOpts: models.PageListOpts{Limit: 2, Page: 2}},
			want: map[string]string{"limit": "2", "page": "2"},
		},
		{
			name: "list-sem-campos-novos-preserva-a-query",
			opts: models.AccountTypesListOpts{
				PageListOpts: models.PageListOpts{Limit: 2, SortDirection: models.SortAscending},
				Filters:      models.AccountTypesFilters{Name: "Cash", KeyValue: "CASH"},
			},
			want: map[string]string{"limit": "2", "sort_order": "asc", "name": "Cash", "key_value": "CASH"},
		},
	}

	for _, v := range accountTypesVersions(t) {
		for _, tc := range cases {
			t.Run(v.name+"/"+tc.name, func(t *testing.T) {
				var (
					q    url.Values
					path string
				)

				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					q, path = r.URL.Query(), r.URL.Path
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"items":[],"limit":2,"page":1}`))
				}))
				defer srv.Close()

				if _, err := v.list(srv, context.Background(), tc.opts); err != nil {
					t.Fatalf("List: %v", err)
				}

				if path != v.path {
					t.Fatalf("path = %q, want %q", path, v.path)
				}

				assertExactQuery(t, q, tc.want)
			})
		}
	}
}

// Three account types split into pages of two, the way the server answers the
// account-types list: by cursor, ignoring page.
const (
	accountTypesPage1     = `[{"id":"33333333-3333-3333-3333-333333333333","keyValue":"CASH"},{"id":"44444444-4444-4444-4444-444444444444","keyValue":"AR"}]`
	accountTypesPage2     = `[{"id":"55555555-5555-5555-5555-555555555555","keyValue":"AP"}]`
	accountTypesNextAfter = "c2"
)

// accountTypesCursorHandler answers like the real account-types list: with no
// cursor it returns the first page and next_cursor, whatever page was asked
// for (page is ignored, only echoed back in the envelope); with that cursor it
// returns the last page and no next_cursor; any other cursor is a 400. It
// records the query and path of every request and refuses past four requests,
// so an iterator that never stops fails fast instead of hanging.
func accountTypesCursorHandler(t *testing.T, queries *[]url.Values, paths *[]string) http.Handler {
	t.Helper()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*queries = append(*queries, r.URL.Query())
		*paths = append(*paths, r.URL.Path)

		if len(*queries) > 4 {
			t.Errorf("infinite loop: iterator did not terminate, queries=%v", *queries)
			http.Error(w, "too many requests", http.StatusInternalServerError)

			return
		}

		page := r.URL.Query().Get("page")
		if page == "" {
			page = "1"
		}

		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Query().Get("cursor") {
		case "":
			_, _ = w.Write([]byte(`{"items":` + accountTypesPage1 + `,"limit":2,"page":` + page + `,"next_cursor":"` + accountTypesNextAfter + `"}`))
		case accountTypesNextAfter:
			_, _ = w.Write([]byte(`{"items":` + accountTypesPage2 + `,"limit":2,"page":` + page + `,"prev_cursor":"p1"}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":"0099","title":"Bad Request","message":"unknown cursor"}`))
		}
	})
}

// TestAccountTypesFacade_PaginateByCursor drives Pages/All against a fake
// server that paginates account types by cursor and ignores page, as the real
// one does. The iterator must follow next_cursor and stop when it is absent,
// and must no longer force page=1 (D6): page reaches the wire only when the
// caller set it, and then on every request.
//
//nolint:revive // cognitive-complexity: four subtests run over the /v1 and /v2 version table, each with its own httptest server closure and assertions; the complexity is the subtest count, not branching logic. Matches the repo's per-test convention.
func TestAccountTypesFacade_PaginateByCursor(t *testing.T) {
	for _, v := range accountTypesVersions(t) {
		t.Run(v.name+"/all-entrega-todas-as-paginas", func(t *testing.T) {
			var (
				queries []url.Values
				paths   []string
			)

			srv := httptest.NewServer(accountTypesCursorHandler(t, &queries, &paths))
			defer srv.Close()

			all, err := CollectAll(v.all(srv, context.Background(), models.AccountTypesListOpts{PageListOpts: models.PageListOpts{Limit: 2}}))
			if err != nil {
				t.Fatalf("CollectAll: %v", err)
			}

			var keys []string
			for _, at := range all {
				keys = append(keys, at.KeyValue)
			}

			if strings.Join(keys, ",") != "CASH,AR,AP" {
				t.Fatalf("All keys = %v, want [CASH AR AP]", keys)
			}

			if len(queries) != 2 {
				t.Fatalf("requests = %d, want exactly 2 (queries %v)", len(queries), queries)
			}

			assertExactQuery(t, queries[0], map[string]string{"limit": "2"})
			assertExactQuery(t, queries[1], map[string]string{"limit": "2", "cursor": accountTypesNextAfter})

			for i, p := range paths {
				if p != v.path {
					t.Fatalf("request %d path = %q, want %q", i+1, p, v.path)
				}
			}
		})

		t.Run(v.name+"/pages-retoma-do-cursor", func(t *testing.T) {
			var (
				queries []url.Values
				paths   []string
			)

			srv := httptest.NewServer(accountTypesCursorHandler(t, &queries, &paths))
			defer srv.Close()

			var pages int
			for page, err := range v.pages(srv, context.Background(), models.AccountTypesListOpts{
				PageListOpts: models.PageListOpts{Limit: 2},
				Cursor:       accountTypesNextAfter,
			}) {
				if err != nil {
					t.Fatalf("Pages: %v", err)
				}

				pages++

				if len(page.Items) != 1 || page.Items[0].KeyValue != "AP" {
					t.Fatalf("page %d = %+v, want only AP", pages, page.Items)
				}
			}

			if pages != 1 || len(queries) != 1 {
				t.Fatalf("pages = %d, requests = %d, want 1 and 1", pages, len(queries))
			}

			assertExactQuery(t, queries[0], map[string]string{"limit": "2", "cursor": accountTypesNextAfter})
		})

		t.Run(v.name+"/mantem-filtros-entre-paginas", func(t *testing.T) {
			var (
				queries []url.Values
				paths   []string
			)

			srv := httptest.NewServer(accountTypesCursorHandler(t, &queries, &paths))
			defer srv.Close()

			if err := drainSeq(v.all(srv, context.Background(), models.AccountTypesListOpts{
				PageListOpts: models.PageListOpts{Limit: 2},
				Filters:      models.AccountTypesFilters{Name: "Cash"},
			})); err != nil {
				t.Fatalf("All: %v", err)
			}

			if len(queries) != 2 {
				t.Fatalf("requests = %d, want 2 (queries %v)", len(queries), queries)
			}

			assertExactQuery(t, queries[0], map[string]string{"limit": "2", "name": "Cash"})
			assertExactQuery(t, queries[1], map[string]string{"limit": "2", "name": "Cash", "cursor": accountTypesNextAfter})
		})

		t.Run(v.name+"/page-do-chamador-mantido-enquanto-o-cursor-avanca", func(t *testing.T) {
			var (
				queries []url.Values
				paths   []string
			)

			srv := httptest.NewServer(accountTypesCursorHandler(t, &queries, &paths))
			defer srv.Close()

			all, err := CollectAll(v.all(srv, context.Background(), models.AccountTypesListOpts{PageListOpts: models.PageListOpts{Limit: 2, Page: 2}}))
			if err != nil {
				t.Fatalf("CollectAll: %v", err)
			}

			if len(all) != 3 || len(queries) != 2 {
				t.Fatalf("items = %d, requests = %d, want 3 and 2", len(all), len(queries))
			}

			assertExactQuery(t, queries[0], map[string]string{"limit": "2", "page": "2"})
			assertExactQuery(t, queries[1], map[string]string{"limit": "2", "page": "2", "cursor": accountTypesNextAfter})
		})
	}
}

// TestAccountTypesFacade_IteratorStops pins how the /v1 and /v2 account-type
// iterators end other than on the last page:
//   - erro-no-meio-da-iteracao-encerra: page 1 is answered, the request with its
//     next_cursor fails; All yields the page-1 items, then the error List itself
//     returns for that cursor, unaltered, and no third request is made;
//   - contexto-cancelado-encerra-sem-requisicao: an already-cancelled context
//     yields context.Canceled once and no request reaches the server;
//   - consumidor-que-para-nao-gera-requisicao-extra: a consumer that stops after
//     the first page (which carries a next_cursor) leaves exactly one request.
//
//nolint:revive // cognitive-complexity: three subtests run over the /v1 and /v2 version table, each with its own httptest server closure and assertions; the complexity is the subtest count, not branching logic. Matches the repo's per-test convention.
func TestAccountTypesFacade_IteratorStops(t *testing.T) {
	opts := models.AccountTypesListOpts{PageListOpts: models.PageListOpts{Limit: 2}}

	for _, v := range accountTypesVersions(t) {
		t.Run(v.name+"/erro-no-meio-da-iteracao-encerra", func(t *testing.T) {
			var (
				queries []url.Values
				paths   []string
			)

			pages := accountTypesCursorHandler(t, &queries, &paths)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("cursor") == accountTypesNextAfter {
					queries = append(queries, r.URL.Query())
					w.Header().Set("Content-Type", "application/problem+json")
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = w.Write([]byte(`{"code":"LEDGER-0046","title":"Internal Server Error","status":500}`))

					return
				}

				pages.ServeHTTP(w, r)
			}))
			defer srv.Close()

			var (
				keys    []string
				iterErr error
			)

			for at, err := range v.all(srv, context.Background(), opts) {
				if err != nil {
					iterErr = err
					continue
				}

				keys = append(keys, at.KeyValue)
			}

			if strings.Join(keys, ",") != "CASH,AR" {
				t.Fatalf("items before the error = %v, want [CASH AR]", keys)
			}

			if len(queries) != 2 {
				t.Fatalf("requests = %d, want exactly 2 (no request after the error)", len(queries))
			}

			failing := opts
			failing.Cursor = accountTypesNextAfter

			_, listErr := v.list(srv, context.Background(), failing)

			assertSameListError(t, iterErr, listErr)
		})

		t.Run(v.name+"/contexto-cancelado-encerra-sem-requisicao", func(t *testing.T) {
			var (
				queries []url.Values
				paths   []string
			)

			srv := httptest.NewServer(accountTypesCursorHandler(t, &queries, &paths))
			defer srv.Close()

			ctx, cancel := context.WithCancel(context.Background())
			cancel()

			var (
				iterations int
				yielded    error
			)

			for _, err := range v.pages(srv, ctx, opts) {
				iterations++
				yielded = err
			}

			if iterations != 1 || !errors.Is(yielded, context.Canceled) {
				t.Fatalf("iterations = %d, yielded = %v, want exactly one context.Canceled", iterations, yielded)
			}

			if len(queries) != 0 {
				t.Fatalf("server requests = %d, want 0 (cancelled ctx must short-circuit before the wire)", len(queries))
			}
		})

		t.Run(v.name+"/consumidor-que-para-nao-gera-requisicao-extra", func(t *testing.T) {
			var (
				queries []url.Values
				paths   []string
			)

			srv := httptest.NewServer(accountTypesCursorHandler(t, &queries, &paths))
			defer srv.Close()

			var pages int
			for page, err := range v.pages(srv, context.Background(), opts) {
				if err != nil {
					t.Fatalf("unexpected err on first page: %v", err)
				}

				if page == nil || page.Pagination.NextCursor == "" {
					t.Fatalf("first page = %+v, want one that carries a next_cursor", page)
				}

				pages++

				break // yield false -> iterator must return without following next_cursor
			}

			if pages != 1 || len(queries) != 1 {
				t.Fatalf("pages = %d, requests = %d, want 1 and 1", pages, len(queries))
			}
		})
	}
}
