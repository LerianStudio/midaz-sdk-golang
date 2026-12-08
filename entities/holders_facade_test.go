// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

const holdersFacadeOrgID = "11111111-1111-1111-1111-111111111111"

func holdersFacadeBase() string {
	return "/v2/organizations/" + holdersFacadeOrgID + "/holders"
}

// Three holders split into pages of two, the way the server answers holders:
// by page number, with no next_cursor and no total.
const (
	holdersPage1 = `[{"id":"33333333-3333-3333-3333-333333333333","name":"Alice"},{"id":"44444444-4444-4444-4444-444444444444","name":"Bob"}]`
	holdersPage2 = `[{"id":"55555555-5555-5555-5555-555555555555","name":"Carol"}]`
)

// TestHoldersFacade_ListAndPaginate drives Pages/All against a fake server that
// paginates holders by page number, as the real one does: the iterator must
// send page=1, 2, ... and stop on the first short page, since the server never
// returns next_cursor.
//
//nolint:revive // cognitive-complexity: four subtests, each with its own page-numbered httptest server and assertions; the complexity is the subtest count, not branching logic. Matches the repo's per-test convention.
func TestHoldersFacade_ListAndPaginate(t *testing.T) {
	t.Run("holders-all-entrega-todas-as-paginas", func(t *testing.T) {
		srv, queries := pageNumberServer(t, holdersPage1, holdersPage2)

		all, err := CollectAll(newTestHoldersFacade(t, srv).All(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{
			CursorListOpts: models.CursorListOpts{Limit: 2},
		}))
		if err != nil {
			t.Fatalf("CollectAll: %v", err)
		}

		names := make([]string, 0, len(all))
		for _, h := range all {
			if h.Name == nil {
				t.Fatalf("holder without name: %+v", h)
			}

			names = append(names, *h.Name)
		}

		if !reflect.DeepEqual(names, []string{"Alice", "Bob", "Carol"}) {
			t.Fatalf("All names = %v, want [Alice Bob Carol] in server order", names)
		}

		if len(*queries) != 2 {
			t.Fatalf("requests = %d, want exactly 2 (queries %v)", len(*queries), *queries)
		}

		assertExactQuery(t, (*queries)[0], map[string]string{"limit": "2", "page": "1"})
		assertExactQuery(t, (*queries)[1], map[string]string{"limit": "2", "page": "2"})
	})

	t.Run("holders-pages-comeca-na-pagina-informada", func(t *testing.T) {
		srv, queries := pageNumberServer(t, holdersPage1, holdersPage2)

		var pages int
		for page, err := range newTestHoldersFacade(t, srv).Pages(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{
			CursorListOpts: models.CursorListOpts{Limit: 2},
			Page:           2,
		}) {
			if err != nil {
				t.Fatalf("Pages: %v", err)
			}

			pages++

			if len(page.Items) != 1 || page.Items[0].Name == nil || *page.Items[0].Name != "Carol" {
				t.Fatalf("page %d = %+v, want only Carol", pages, page.Items)
			}
		}

		if pages != 1 || len(*queries) != 1 {
			t.Fatalf("pages = %d, requests = %d, want 1 and 1", pages, len(*queries))
		}

		assertExactQuery(t, (*queries)[0], map[string]string{"limit": "2", "page": "2"})
	})

	t.Run("listagem-por-pagina-vazia-entrega-uma-pagina", func(t *testing.T) {
		srv, queries := pageNumberServer(t)

		var pages int
		for page, err := range newTestHoldersFacade(t, srv).Pages(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{
			CursorListOpts: models.CursorListOpts{Limit: 2},
		}) {
			if err != nil {
				t.Fatalf("Pages: %v", err)
			}

			pages++

			if page == nil || len(page.Items) != 0 {
				t.Fatalf("page = %+v, want an empty page", page)
			}
		}

		if pages != 1 || len(*queries) != 1 {
			t.Fatalf("pages = %d, requests = %d, want 1 and 1", pages, len(*queries))
		}
	})

	t.Run("listagem-por-pagina-mantem-filtros-entre-paginas", func(t *testing.T) {
		srv, queries := pageNumberServer(t, holdersPage1, holdersPage2)

		if err := drainSeq(newTestHoldersFacade(t, srv).All(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{
			CursorListOpts: models.CursorListOpts{Limit: 2},
			Filters:        models.HoldersFilters{Document: "123"},
		})); err != nil {
			t.Fatalf("All: %v", err)
		}

		if len(*queries) != 2 {
			t.Fatalf("requests = %d, want 2 (queries %v)", len(*queries), *queries)
		}

		for i, q := range *queries {
			assertExactQuery(t, q, map[string]string{"limit": "2", "document": "123", "page": strconv.Itoa(i + 1)})
		}
	})
}

// TestHoldersFacade_ListSeedsCursorRejectsDates locks two properties that must
// survive the move to page-number iteration:
//   - cursor-em-holders-e-instruments-continua-enviado: opts.Cursor still
//     reaches the wire as the cursor query param, as before (the server paginates
//     this route by page and does not use it, but the request is unchanged);
//   - datas-continuam-recusadas-em-holders-e-instruments: the holders list
//     endpoint has no start_date/end_date slot, so a set StartDate or EndDate is
//     a validation error from Validate and no request reaches the server.
func TestHoldersFacade_ListSeedsCursorRejectsDates(t *testing.T) {
	var (
		q        url.Values
		requests int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		q = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"limit":1}`))
	}))
	defer srv.Close()

	facade := newTestHoldersFacade(t, srv)

	// Cursor still reaches the wire; no dates set, so Validate passes.
	_, err := facade.List(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1, Cursor: "seed-cursor"},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got := q.Get("cursor"); got != "seed-cursor" {
		t.Fatalf("cursor = %q, want seed-cursor (opts.Cursor must still reach the wire)", got)
	}
	if q.Has("start_date") || q.Has("end_date") {
		t.Fatalf("date params leaked to the wire: start_date=%q end_date=%q (holders endpoint has no date slot)", q.Get("start_date"), q.Get("end_date"))
	}

	// A set date is rejected by Validate (NoDates) before any request — a
	// silently-ignored date filter would be worse than a loud error.
	for _, dates := range []models.CursorListOpts{
		{Limit: 1, StartDate: "2026-01-01"},
		{Limit: 1, EndDate: "2026-01-31"},
	} {
		before := requests

		_, err = facade.List(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{CursorListOpts: dates})
		if !sdkerrors.IsValidationError(err) {
			t.Fatalf("List with start=%q end=%q: err = %v, want a validation error", dates.StartDate, dates.EndDate, err)
		}
		if requests != before {
			t.Fatalf("List with start=%q end=%q reached the server", dates.StartDate, dates.EndDate)
		}
	}
}

// TestHoldersFacade_ListSendsPage pins the Page field on the wire. The server
// paginates holders by page number, so Page travels in the generated page slot:
//   - holders-list-envia-page: Page 2 with Limit 2 sends page=2 and limit=2 and
//     the page the server returns is decoded;
//   - list-sem-campos-novos-preserva-a-query: with Page unset the query is
//     exactly the one sent before the field existed, with no page key;
//   - page-negativo-recusado-antes-do-envio: Page -1 is a validation error and
//     no request reaches the server.
func TestHoldersFacade_ListSendsPage(t *testing.T) {
	var (
		q        url.Values
		requests int
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		q = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{"id":"55555555-5555-5555-5555-555555555555","name":"Carol"}],"limit":2,"page":2}`))
	}))
	defer srv.Close()

	facade := newTestHoldersFacade(t, srv)

	t.Run("holders-list-envia-page", func(t *testing.T) {
		page, err := facade.List(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{
			CursorListOpts: models.CursorListOpts{Limit: 2},
			Page:           2,
		})
		if err != nil {
			t.Fatalf("List: %v", err)
		}

		assertExactQuery(t, q, map[string]string{"limit": "2", "page": "2"})

		if len(page.Items) != 1 || page.Items[0].Name == nil || *page.Items[0].Name != "Carol" || page.Pagination.Page != 2 {
			t.Fatalf("decoded page = %+v (pagination %+v)", page.Items, page.Pagination)
		}
	})

	t.Run("list-sem-campos-novos-preserva-a-query", func(t *testing.T) {
		_, err := facade.List(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{
			CursorListOpts: models.CursorListOpts{Limit: 2, Cursor: "seed-cursor", SortDirection: models.SortAscending},
			Filters:        models.HoldersFilters{Document: "123"},
		})
		if err != nil {
			t.Fatalf("List: %v", err)
		}

		assertExactQuery(t, q, map[string]string{
			"limit": "2", "cursor": "seed-cursor", "sort_order": "asc", "document": "123",
		})
	})

	t.Run("page-negativo-recusado-antes-do-envio", func(t *testing.T) {
		before := requests

		_, err := facade.List(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{Page: -1})
		if !sdkerrors.IsValidationError(err) {
			t.Fatalf("List with Page -1: err = %v, want a validation error", err)
		}

		if requests != before {
			t.Fatalf("server requests = %d, want %d (a negative page must not reach the wire)", requests, before)
		}
	})
}

// TestHoldersFacade_CRUD round-trips Create/Get/Update/Delete over the generated
// client on the org-in-path ledger-plane route.
//
//nolint:revive // cognitive-complexity: four CRUD subtests, each with its own httptest server closure and assertions; matches the repo's per-test convention.
func TestHoldersFacade_CRUD(t *testing.T) {
	const id = "55555555-5555-5555-5555-555555555555"

	t.Run("create", func(t *testing.T) {
		var m, p, body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"` + id + `","name":"Alice","document":"123"}`))
		}))
		defer srv.Close()

		holder, err := newTestHoldersFacade(t, srv).Create(context.Background(), holdersFacadeOrgID,
			models.NewCreateHolderInput(models.HolderTypeNaturalPerson, "Alice", "123"))
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if m != http.MethodPost || p != holdersFacadeBase() {
			t.Fatalf("create req = %s %s, want POST %s", m, p, holdersFacadeBase())
		}
		if !strings.Contains(body, `"name":"Alice"`) || !strings.Contains(body, `"document":"123"`) {
			t.Fatalf("body = %q, want marshaled CreateHolderInput", body)
		}
		// A holder without monetary amounts sends the same body as before: no new keys.
		var sent map[string]any
		if err := json.Unmarshal([]byte(body), &sent); err != nil {
			t.Fatalf("body = %q is not a JSON object: %v", body, err)
		}
		if want := map[string]any{"type": models.HolderTypeNaturalPerson, "name": "Alice", "document": "123"}; !reflect.DeepEqual(sent, want) {
			t.Fatalf("body = %q, want exactly %v", body, want)
		}
		if holder.ID.String() != id || holder.Name == nil || *holder.Name != "Alice" {
			t.Fatalf("Create returned %+v", holder)
		}
	})

	t.Run("get", func(t *testing.T) {
		var m, p string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","name":"Alice"}`))
		}))
		defer srv.Close()

		holder, err := newTestHoldersFacade(t, srv).Get(context.Background(), holdersFacadeOrgID, id)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if m != http.MethodGet || p != holdersFacadeBase()+"/"+id {
			t.Fatalf("get req = %s %s", m, p)
		}
		if holder.ID.String() != id {
			t.Fatalf("Get returned %+v", holder)
		}
	})

	t.Run("update", func(t *testing.T) {
		var m, p, body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","name":"Renamed"}`))
		}))
		defer srv.Close()

		holder, err := newTestHoldersFacade(t, srv).Update(context.Background(), holdersFacadeOrgID, id,
			models.NewUpdateHolderInput().WithName("Renamed"))
		if err != nil {
			t.Fatalf("Update: %v", err)
		}
		if m != http.MethodPatch || p != holdersFacadeBase()+"/"+id {
			t.Fatalf("update req = %s %s", m, p)
		}
		if !strings.Contains(body, `"name":"Renamed"`) {
			t.Fatalf("body = %q, want marshaled UpdateHolderInput", body)
		}
		if holder.Name == nil || *holder.Name != "Renamed" {
			t.Fatalf("Update returned %+v", holder)
		}
	})

	t.Run("delete", func(t *testing.T) {
		var m, p string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()

		if err := newTestHoldersFacade(t, srv).Delete(context.Background(), holdersFacadeOrgID, id); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if m != http.MethodDelete || p != holdersFacadeBase()+"/"+id {
			t.Fatalf("delete req = %s %s", m, p)
		}
	})
}

// TestHoldersFacade_MonetaryAmountScale proves the holder writes send each monetary
// value with the scale its decimal carries, trailing zeros included, and that a value
// read from the server is sent back unchanged.
//
//nolint:revive // cognitive-complexity: two subtests, each with its own httptest server closure and assertions; matches the repo's per-test convention.
func TestHoldersFacade_MonetaryAmountScale(t *testing.T) {
	const id = "55555555-5555-5555-5555-555555555555"

	// holderFiguresBody is the part of a holder body that carries its monetary amounts.
	// Value is decoded as any so a JSON number (float64) never equals the expected text.
	type holderFiguresBody struct {
		NaturalPerson struct {
			MonthlyGrossIncome struct {
				Value any `json:"value"`
			} `json:"monthlyGrossIncome"`
		} `json:"naturalPerson"`
		LegalPerson struct {
			AnnualGrossRevenue struct {
				Value any `json:"value"`
			} `json:"annualGrossRevenue"`
			TotalAssets struct {
				Value any `json:"value"`
			} `json:"totalAssets"`
		} `json:"legalPerson"`
	}

	figure := func(value string) *models.MonetaryAmount {
		amount := decimal.RequireFromString(value)
		return &models.MonetaryAmount{Value: &amount, Currency: "BRL", ReferenceDate: "2026-06-30"}
	}

	t.Run("create sends declared scale", func(t *testing.T) {
		var bodies []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			bodies = append(bodies, string(b))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"` + id + `"}`))
		}))
		defer srv.Close()

		facade := newTestHoldersFacade(t, srv)

		if _, err := facade.Create(context.Background(), holdersFacadeOrgID,
			models.NewCreateHolderInput(models.HolderTypeNaturalPerson, "Alice", "123").
				WithNaturalPerson(&models.NaturalPerson{MonthlyGrossIncome: figure("1500.10")})); err != nil {
			t.Fatalf("Create natural person: %v", err)
		}
		if _, err := facade.Create(context.Background(), holdersFacadeOrgID,
			models.NewCreateHolderInput(models.HolderTypeLegalPerson, "Acme SA", "456").
				WithLegalPerson(&models.LegalPerson{AnnualGrossRevenue: figure("250000.50"), TotalAssets: figure("98765.4321")})); err != nil {
			t.Fatalf("Create legal person: %v", err)
		}
		if len(bodies) != 2 {
			t.Fatalf("requests = %d, want 2", len(bodies))
		}

		var natural, legal holderFiguresBody
		if err := json.Unmarshal([]byte(bodies[0]), &natural); err != nil {
			t.Fatalf("natural person body = %q: %v", bodies[0], err)
		}
		if err := json.Unmarshal([]byte(bodies[1]), &legal); err != nil {
			t.Fatalf("legal person body = %q: %v", bodies[1], err)
		}
		if got := natural.NaturalPerson.MonthlyGrossIncome.Value; got != "1500.10" {
			t.Fatalf("naturalPerson.monthlyGrossIncome.value = %#v, want the string \"1500.10\" (body %q)", got, bodies[0])
		}
		if got := legal.LegalPerson.AnnualGrossRevenue.Value; got != "250000.50" {
			t.Fatalf("legalPerson.annualGrossRevenue.value = %#v, want the string \"250000.50\" (body %q)", got, bodies[1])
		}
		if got := legal.LegalPerson.TotalAssets.Value; got != "98765.4321" {
			t.Fatalf("legalPerson.totalAssets.value = %#v, want the string \"98765.4321\" (body %q)", got, bodies[1])
		}
	})

	t.Run("update-com-valor-lido-preserva-o-texto", func(t *testing.T) {
		const stored = `{"id":"` + id + `","name":"Alice","naturalPerson":{"monthlyGrossIncome":{"value":"1500.10","currency":"BRL","referenceDate":"2026-06-30"}}}`

		var m, body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPatch {
				m = r.Method
				b, _ := io.ReadAll(r.Body)
				body = string(b)
			}
			_, _ = w.Write([]byte(stored))
		}))
		defer srv.Close()

		facade := newTestHoldersFacade(t, srv)

		holder, err := facade.Get(context.Background(), holdersFacadeOrgID, id)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if holder.NaturalPerson == nil {
			t.Fatalf("Get returned %+v, want a natural person", holder)
		}
		if _, err := facade.Update(context.Background(), holdersFacadeOrgID, id,
			models.NewUpdateHolderInput().WithNaturalPerson(holder.NaturalPerson)); err != nil {
			t.Fatalf("Update: %v", err)
		}
		if m != http.MethodPatch {
			t.Fatalf("update method = %q, want PATCH", m)
		}

		var sent holderFiguresBody
		if err := json.Unmarshal([]byte(body), &sent); err != nil {
			t.Fatalf("update body = %q: %v", body, err)
		}
		if got := sent.NaturalPerson.MonthlyGrossIncome.Value; got != "1500.10" {
			t.Fatalf("naturalPerson.monthlyGrossIncome.value = %#v, want the string \"1500.10\" read from the server (body %q)", got, body)
		}
	})
}

// ignoredHolderFilterCases are the HoldersFilters fields the ledger does not
// apply, plus the whitespace spelling, each with the field names the refusal
// must carry.
var ignoredHolderFilterCases = []struct {
	name string
	set  func(*models.HoldersFilters)
	want []string
}{
	{"name", func(f *models.HoldersFilters) { f.Name = "Ana" }, []string{"Filters.Name"}},          //nolint:staticcheck // SA1019: this row proves the deprecated filter is refused locally.
	{"status", func(f *models.HoldersFilters) { f.Status = "ACTIVE" }, []string{"Filters.Status"}}, //nolint:staticcheck // SA1019: this row proves the deprecated filter is refused locally.
	{"name and status", func(f *models.HoldersFilters) {
		f.Name = "Ana"      //nolint:staticcheck // SA1019: this row proves both deprecated filters are refused in one error.
		f.Status = "ACTIVE" //nolint:staticcheck // SA1019: this row proves both deprecated filters are refused in one error.
	}, []string{"Filters.Name", "Filters.Status"}},
	{"whitespace-only name", func(f *models.HoldersFilters) { f.Name = "   " }, []string{"Filters.Name"}},       //nolint:staticcheck // SA1019: this row proves a whitespace-only value is still refused.
	{"whitespace-only status", func(f *models.HoldersFilters) { f.Status = "   " }, []string{"Filters.Status"}}, //nolint:staticcheck // SA1019: this row proves a whitespace-only value is still refused.
}

// TestHoldersFacade_ListRefusesIgnoredFilters proves List refuses Filters.Name
// and Filters.Status with a validation error before any request leaves the SDK:
// the ledger ignores both and would answer with every holder.
func TestHoldersFacade_ListRefusesIgnoredFilters(t *testing.T) {
	for _, tc := range ignoredHolderFilterCases {
		t.Run(tc.name, func(t *testing.T) {
			srv, requests, _ := countingListServer(t)

			var opts models.HoldersListOpts
			tc.set(&opts.Filters)

			page, err := newTestHoldersFacade(t, srv).List(context.Background(), holdersFacadeOrgID, opts)
			assertListRefused(t, page, err, requests, tc.want...)
		})
	}
}

// TestHoldersFacade_IteratorsRefuseIgnoredFilters proves Pages and All inherit
// the refusal from List: the first iteration yields the same error List returns,
// the iteration ends there, and no request is sent.
func TestHoldersFacade_IteratorsRefuseIgnoredFilters(t *testing.T) {
	opts := models.HoldersListOpts{
		Filters: models.HoldersFilters{Name: "Ana"}, //nolint:staticcheck // SA1019: this test proves the deprecated filter is refused by the iterators.
	}

	srv, requests, _ := countingListServer(t)
	facade := newTestHoldersFacade(t, srv)

	_, listErr := facade.List(context.Background(), holdersFacadeOrgID, opts)
	if listErr == nil {
		t.Fatal("List: want the refusal, got nil")
	}

	t.Run("Pages", func(t *testing.T) {
		assertIteratorRefusedOnce(t, "Pages", facade.Pages(context.Background(), holdersFacadeOrgID, opts), listErr,
			func(page *models.ListResponse[models.Holder]) bool { return page != nil })
	})

	t.Run("All", func(t *testing.T) {
		assertIteratorRefusedOnce(t, "All", facade.All(context.Background(), holdersFacadeOrgID, opts), listErr, nil)
	})

	if n := requests.Load(); n != 0 {
		t.Fatalf("no request may leave the SDK on a refused filter, server saw %d", n)
	}
}

// TestHoldersFacade_Filters asserts the filters the holders list honors keep
// reaching the wire unchanged: native param slots (limit, page, sort_order,
// document, external_id, include_deleted) and the editor-injected cursor. name
// and status are never sent.
func TestHoldersFacade_Filters(t *testing.T) {
	srv, requests, lastQuery := countingListServer(t)

	_, err := newTestHoldersFacade(t, srv).List(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 7, SortDirection: models.SortAscending, Cursor: "c-7"},
		Page:           3,
		Filters: models.HoldersFilters{
			Document:       "123",
			ExternalID:     "ext-1",
			IncludeDeleted: true,
		},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	if n := requests.Load(); n != 1 {
		t.Fatalf("server saw %d requests, want 1", n)
	}

	q := lastQuery()

	want := map[string]string{
		"limit":           "7",
		"page":            "3",
		"sort_order":      "asc",
		"document":        "123",
		"external_id":     "ext-1",
		"include_deleted": "true",
		"cursor":          "c-7",
	}
	for key, value := range want {
		if got := q.Get(key); got != value {
			t.Fatalf("%s = %q, want %q", key, got, value)
		}
	}

	if q.Has("name") || q.Has("status") {
		t.Fatalf("name/status reached the wire: name=%q status=%q (the ledger does not apply them)", q.Get("name"), q.Get("status"))
	}

	if len(q) != len(want) {
		t.Fatalf("query = %v, want exactly the keys %v", q, want)
	}
}

// TestHoldersFacade_ListNoFilters proves an empty HoldersListOpts still lists
// without error and sends no query parameter at all.
func TestHoldersFacade_ListNoFilters(t *testing.T) {
	srv, requests, lastQuery := countingListServer(t)

	if _, err := newTestHoldersFacade(t, srv).List(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{}); err != nil {
		t.Fatalf("List: %v", err)
	}

	if n := requests.Load(); n != 1 {
		t.Fatalf("server saw %d requests, want 1", n)
	}

	if q := lastQuery(); len(q) != 0 {
		t.Fatalf("query = %v, want no parameter for empty opts", q)
	}
}

// TestHoldersFacade_IncludeDeletedAndHardDelete asserts the context-driven query
// flags: include_deleted=true on Get when the context is tagged, and
// hard_delete=true on Delete when the context is tagged.
func TestHoldersFacade_IncludeDeletedAndHardDelete(t *testing.T) {
	const id = "55555555-5555-5555-5555-555555555555"

	t.Run("get include_deleted", func(t *testing.T) {
		var q url.Values
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			q = r.URL.Query()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","name":"Alice"}`))
		}))
		defer srv.Close()

		ctx := sdkctx.WithIncludeDeleted(context.Background(), true)
		if _, err := newTestHoldersFacade(t, srv).Get(ctx, holdersFacadeOrgID, id); err != nil {
			t.Fatalf("Get: %v", err)
		}
		if got := q.Get("include_deleted"); got != "true" {
			t.Fatalf("include_deleted = %q, want true", got)
		}
	})

	t.Run("delete hard_delete", func(t *testing.T) {
		var q url.Values
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			q = r.URL.Query()
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()

		ctx := sdkctx.WithHardDelete(context.Background(), true)
		if err := newTestHoldersFacade(t, srv).Delete(ctx, holdersFacadeOrgID, id); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if got := q.Get("hard_delete"); got != "true" {
			t.Fatalf("hard_delete = %q, want true", got)
		}
	})
}

// TestHoldersFacade_ErrorDecodes asserts RFC 9457 decode with request-ID
// correlation and that a non-2xx surfaces as *errors.Error.
func TestHoldersFacade_ErrorDecodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-hd-422")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"code":"LEDGER-0009","title":"Invalid","status":422}`))
	}))
	defer srv.Close()

	_, err := newTestHoldersFacade(t, srv).Create(context.Background(), holdersFacadeOrgID,
		models.NewCreateHolderInput(models.HolderTypeNaturalPerson, "Alice", "123"))
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "LEDGER-0009" || sdkErr.RequestID != "req-hd-422" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestHoldersFacade_WriteReplaySafe is the 401-replay guard: the write body must
// survive the auth round tripper's post-401 replay (rewindable *bytes.Reader).
func TestHoldersFacade_WriteReplaySafe(t *testing.T) {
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
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"55555555-5555-5555-5555-555555555555","name":"Alice"}`))
	}))
	defer srv.Close()

	_, err := newTestHoldersFacade(t, srv).Create(context.Background(), holdersFacadeOrgID,
		models.NewCreateHolderInput(models.HolderTypeNaturalPerson, "Alice", "123"))
	if err != nil {
		t.Fatalf("Create with one 401 refresh: %v", err)
	}
	if attempts < 2 {
		t.Fatalf("attempts = %d, want >= 2", attempts)
	}
	if !strings.Contains(replayed, `"name":"Alice"`) {
		t.Fatalf("replayed body = %q, want full JSON", replayed)
	}
}

// TestHoldersFacade_ListPagesContextCanceled is
// contexto-cancelado-encerra-sem-requisicao: an already-cancelled context makes
// Pages (pageSeq) yield context.Canceled and stop before touching the wire — no
// request reaches the server.
func TestHoldersFacade_ListPagesContextCanceled(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"limit":1,"page":1}`))
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var yielded error
	var pages int
	for _, err := range newTestHoldersFacade(t, srv).Pages(ctx, holdersFacadeOrgID, models.HoldersListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1},
	}) {
		pages++
		yielded = err
	}

	if pages != 1 {
		t.Fatalf("iterations = %d, want exactly 1 (the ctx.Err() yield)", pages)
	}
	if !errors.Is(yielded, context.Canceled) {
		t.Fatalf("yielded err = %v, want context.Canceled", yielded)
	}
	if requests != 0 {
		t.Fatalf("server requests = %d, want 0 (cancelled ctx must short-circuit before the wire)", requests)
	}
}

// TestHoldersFacade_ListPagesConsumerStops is
// consumidor-que-para-nao-gera-requisicao-extra: a consumer that returns false
// after the first page must stop the iterator immediately. The first page is
// full (as many items as the limit, with a page number), so a regression
// ignoring yield's return would fetch page 2 — asserted absent by counting
// server requests.
func TestHoldersFacade_ListPagesConsumerStops(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		// A full page by page number: the iterator would fetch page 2 if the
		// consumer did not stop it.
		_, _ = w.Write([]byte(`{"items":[{"id":"33333333-3333-3333-3333-333333333333","name":"Alice"}],"limit":1,"page":1}`))
	}))
	defer srv.Close()

	var pages int
	for page, err := range newTestHoldersFacade(t, srv).Pages(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1},
	}) {
		if err != nil {
			t.Fatalf("unexpected err on first page: %v", err)
		}
		if page == nil || len(page.Items) != 1 {
			t.Fatalf("first page = %+v", page)
		}
		pages++
		break // yield false -> iterator must return without fetching page 2
	}

	if pages != 1 {
		t.Fatalf("consumed pages = %d, want 1", pages)
	}
	if requests != 1 {
		t.Fatalf("server requests = %d, want exactly 1 (consumer stop must not leak a second fetch)", requests)
	}
}

// TestHoldersFacade_AllErrorOnSecondPage is erro-no-meio-da-iteracao-encerra:
// the server answers page 1 and fails page 2. All yields the page-1 holders,
// then the error List itself returns for that page (same category and status),
// and stops without a third request.
func TestHoldersFacade_AllErrorOnSecondPage(t *testing.T) {
	var queries []url.Values

	pages := pageNumberHandler(t, &queries, holdersPage1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			queries = append(queries, r.URL.Query())
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"code":"LEDGER-0046","title":"Internal Server Error","status":500}`))

			return
		}

		pages.ServeHTTP(w, r)
	}))
	defer srv.Close()

	facade := newTestHoldersFacade(t, srv)
	opts := models.HoldersListOpts{CursorListOpts: models.CursorListOpts{Limit: 2}}

	var (
		names   []string
		iterErr error
	)

	for h, err := range facade.All(context.Background(), holdersFacadeOrgID, opts) {
		if err != nil {
			iterErr = err
			continue
		}

		if h.Name == nil {
			t.Fatalf("holder without name: %+v", h)
		}

		names = append(names, *h.Name)
	}

	if !reflect.DeepEqual(names, []string{"Alice", "Bob"}) {
		t.Fatalf("items before the error = %v, want [Alice Bob]", names)
	}

	if len(queries) != 2 {
		t.Fatalf("requests = %d, want exactly 2 (no request after the error)", len(queries))
	}

	opts.Page = 2

	_, listErr := facade.List(context.Background(), holdersFacadeOrgID, opts)

	assertSameListError(t, iterErr, listErr)
}

// assertSameListError checks an iterator surfaced the error List itself
// returns for the failing page, unaltered: an SDK error with the same category,
// status and message.
func assertSameListError(t *testing.T, iterErr, listErr error) {
	t.Helper()

	var gotErr, wantErr *sdkerrors.Error
	if !errors.As(iterErr, &gotErr) || !errors.As(listErr, &wantErr) {
		t.Fatalf("iterator err = %v (%T), List err = %v (%T), want both *errors.Error", iterErr, iterErr, listErr, listErr)
	}

	if gotErr.Category != wantErr.Category || sdkerrors.GetErrorStatusCode(iterErr) != sdkerrors.GetErrorStatusCode(listErr) {
		t.Fatalf("iterator err = %s/%d, want List's %s/%d", gotErr.Category, sdkerrors.GetErrorStatusCode(iterErr),
			wantErr.Category, sdkerrors.GetErrorStatusCode(listErr))
	}

	if iterErr.Error() != listErr.Error() {
		t.Fatalf("iterator err = %q, want List's %q unaltered", iterErr.Error(), listErr.Error())
	}
}

// TestHoldersFacade_CreateValidation proves Create runs input.Validate() before
// touching the wire: an empty input (missing type/name/document) must fail
// locally, so the server is never hit.
func TestHoldersFacade_CreateValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("server must not be hit on invalid input")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if _, err := newTestHoldersFacade(t, srv).Create(context.Background(), holdersFacadeOrgID, &models.CreateHolderInput{}); err == nil {
		t.Fatal("expected validation error for empty input")
	}
}

func newTestHoldersFacade(t *testing.T, srv *httptest.Server) *holdersFacade {
	t.Helper()
	return newHoldersFacade(newTestLedgerClient(t, srv), true)
}
