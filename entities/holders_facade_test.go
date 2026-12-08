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
	"strings"
	"sync"
	"sync/atomic"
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

// TestHoldersFacade_ListAndPaginate exercises cursor List/Pages/All end-to-end
// over the generated ledger-plane client: two cursor pages chained by echoing
// next_cursor, stopping on the terminal page's empty cursor. A HasMore()-based
// stop would loop forever on a full terminal page carrying no cursor.
func TestHoldersFacade_ListAndPaginate(t *testing.T) {
	page1 := `{"items":[{"id":"33333333-3333-3333-3333-333333333333","name":"Alice"}],"limit":1,"next_cursor":"c2"}`
	page2 := `{"items":[{"id":"44444444-4444-4444-4444-444444444444","name":"Bob"}],"limit":1}`

	var seenCursors []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenCursors = append(seenCursors, r.URL.Query().Get("cursor"))
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("cursor") == "c2" {
			_, _ = w.Write([]byte(page2))
		} else {
			_, _ = w.Write([]byte(page1))
		}
	}))
	defer srv.Close()

	facade := newTestHoldersFacade(t, srv)

	all, err := CollectAll(facade.All(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1},
	}))
	if err != nil {
		t.Fatalf("CollectAll: %v", err)
	}
	if len(all) != 2 || all[0].Name == nil || *all[0].Name != "Alice" || all[1].Name == nil || *all[1].Name != "Bob" {
		t.Fatalf("All = %+v", all)
	}
	if len(seenCursors) != 2 || seenCursors[0] != "" || seenCursors[1] != "c2" {
		t.Fatalf("cursor chain = %v, want ['' 'c2'] and exactly 2 requests", seenCursors)
	}
}

// TestHoldersFacade_ListSeedsCursorRejectsDates locks two properties of the
// cursor migration: opts.Cursor seeds the first request (the mid-stream resume
// knob the page-based opts could not express), and the NoDates guard holds — the
// holders list endpoint has no start_date/end_date slot, so a set date is
// rejected by Validate before any request rather than shipped as a
// silently-ignored filter, and no date param ever reaches the wire.
func TestHoldersFacade_ListSeedsCursorRejectsDates(t *testing.T) {
	var q url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"limit":1}`))
	}))
	defer srv.Close()

	facade := newTestHoldersFacade(t, srv)

	// Cursor seeds the first request; no dates set, so Validate passes.
	_, err := facade.List(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1, Cursor: "seed-cursor"},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got := q.Get("cursor"); got != "seed-cursor" {
		t.Fatalf("cursor = %q, want seed-cursor (opts.Cursor must seed the first request)", got)
	}
	if q.Has("start_date") || q.Has("end_date") {
		t.Fatalf("date params leaked to the wire: start_date=%q end_date=%q (holders endpoint has no date slot)", q.Get("start_date"), q.Get("end_date"))
	}

	// A set date is rejected by Validate (NoDates) before any request — a
	// silently-ignored date filter would be worse than a loud error.
	_, err = facade.List(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1, StartDate: "2026-01-01"},
	})
	if err == nil {
		t.Fatal("List with StartDate: want a validation error (date filtering unsupported), got nil")
	}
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

// holdersCountingServer answers every holders list request with an empty
// terminal page, counting the requests and keeping the query of the last one.
// The counter is atomic and the query mutex-guarded because the handler runs on
// the server's goroutines.
func holdersCountingServer(t *testing.T) (srv *httptest.Server, requests *atomic.Int32, lastQuery func() url.Values) {
	t.Helper()

	requests = &atomic.Int32{}

	var (
		mu sync.Mutex
		q  url.Values
	)

	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)

		mu.Lock()
		q = r.URL.Query()
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"limit":7}`))
	}))

	t.Cleanup(srv.Close)

	lastQuery = func() url.Values {
		mu.Lock()
		defer mu.Unlock()

		return q
	}

	return srv, requests, lastQuery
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
			srv, requests, _ := holdersCountingServer(t)

			var opts models.HoldersListOpts
			tc.set(&opts.Filters)

			page, err := newTestHoldersFacade(t, srv).List(context.Background(), holdersFacadeOrgID, opts)
			if err == nil {
				t.Fatal("a filter the ledger ignores must be refused, not sent and ignored")
			}

			if page != nil {
				t.Fatalf("a refused list must return no page, got %+v", page)
			}

			if !sdkerrors.IsValidationError(err) {
				t.Fatalf("want a validation error, got %v", err)
			}

			for _, field := range tc.want {
				if !strings.Contains(err.Error(), field) {
					t.Fatalf("the refusal must name %s so the caller knows what to remove, got %v", field, err)
				}
			}

			if n := requests.Load(); n != 0 {
				t.Fatalf("the request must not leave the SDK, server saw %d", n)
			}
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

	srv, requests, _ := holdersCountingServer(t)
	facade := newTestHoldersFacade(t, srv)

	_, listErr := facade.List(context.Background(), holdersFacadeOrgID, opts)
	if listErr == nil {
		t.Fatal("List: want the refusal, got nil")
	}

	t.Run("Pages", func(t *testing.T) {
		var iterations int

		for page, err := range facade.Pages(context.Background(), holdersFacadeOrgID, opts) {
			iterations++

			if page != nil {
				t.Fatalf("Pages yielded a page alongside the refusal: %+v", page)
			}

			if err == nil || err.Error() != listErr.Error() {
				t.Fatalf("Pages error = %v, want the List error %v", err, listErr)
			}
		}

		if iterations != 1 {
			t.Fatalf("Pages iterated %d times, want exactly 1 (the refusal ends the iteration)", iterations)
		}
	})

	t.Run("All", func(t *testing.T) {
		var iterations int

		for _, err := range facade.All(context.Background(), holdersFacadeOrgID, opts) {
			iterations++

			if err == nil || err.Error() != listErr.Error() {
				t.Fatalf("All error = %v, want the List error %v", err, listErr)
			}
		}

		if iterations != 1 {
			t.Fatalf("All iterated %d times, want exactly 1 (the refusal ends the iteration)", iterations)
		}
	})

	if n := requests.Load(); n != 0 {
		t.Fatalf("no request may leave the SDK on a refused filter, server saw %d", n)
	}
}

// TestHoldersFacade_Filters asserts the filters the holders list honors keep
// reaching the wire unchanged: native param slots (limit, sort_order, document,
// external_id, include_deleted) and the editor-injected cursor. name and status
// are never sent.
func TestHoldersFacade_Filters(t *testing.T) {
	srv, requests, lastQuery := holdersCountingServer(t)

	_, err := newTestHoldersFacade(t, srv).List(context.Background(), holdersFacadeOrgID, models.HoldersListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 7, SortDirection: models.SortAscending, Cursor: "c-7"},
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
	srv, requests, lastQuery := holdersCountingServer(t)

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

// TestHoldersFacade_ListPagesContextCanceled covers the ctx.Err() escape hatch
// (holders_facade.go ~L96-99): an already-cancelled context makes ListPages
// yield context.Canceled and stop before touching the wire — no request reaches
// the server.
func TestHoldersFacade_ListPagesContextCanceled(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"limit":1}`))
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

// TestHoldersFacade_ListPagesConsumerStops covers the `if !yield(page,nil)
// { return }` branch (holders_facade.go ~L107): a consumer that returns false
// after the first page must stop the iterator immediately. The first page
// carries a next_cursor, so a regression ignoring yield's return would fetch a
// second page — asserted absent by counting server requests.
func TestHoldersFacade_ListPagesConsumerStops(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		// Non-empty next_cursor: the iterator would fetch again if the consumer
		// did not stop it.
		_, _ = w.Write([]byte(`{"items":[{"id":"33333333-3333-3333-3333-333333333333","name":"Alice"}],"limit":1,"next_cursor":"c2"}`))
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
