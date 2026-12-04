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
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

const (
	transactionRoutesOrgID    = "11111111-1111-1111-1111-111111111111"
	transactionRoutesLedgerID = "22222222-2222-2222-2222-222222222222"
)

func transactionRoutesBase() string {
	return "/v1/organizations/" + transactionRoutesOrgID + "/ledgers/" + transactionRoutesLedgerID + "/transaction-routes"
}

// TestTransactionRoutesFacade_ListAndPaginate exercises the cursor List/Pages/All
// trinaldo end-to-end, chaining two cursor pages then stopping on an empty
// next_cursor. A HasMore()-based stop would loop forever on the second
// (terminal) page; this asserts the cursor-pure stop.
func TestTransactionRoutesFacade_ListAndPaginate(t *testing.T) {
	page1 := `{"items":[{"id":"33333333-3333-3333-3333-333333333333","title":"Settlement"}],"limit":1,"next_cursor":"c2"}`
	page2 := `{"items":[{"id":"44444444-4444-4444-4444-444444444444","title":"Refund"}],"limit":1}`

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

	facade := newTestTransactionRoutesFacade(t, srv)

	all, err := CollectAll(facade.All(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, models.TransactionRoutesListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1},
	}))
	if err != nil {
		t.Fatalf("CollectAll: %v", err)
	}
	if len(all) != 2 || all[0].Title != "Settlement" || all[1].Title != "Refund" {
		t.Fatalf("All = %+v", all)
	}
	if len(seenCursors) != 2 || seenCursors[0] != "" || seenCursors[1] != "c2" {
		t.Fatalf("cursor chain = %v, want ['' 'c2'] and exactly 2 requests", seenCursors)
	}
}

// TestTransactionRoutesFacade_CRUD round-trips Create/Get/Update/Delete over the
// generated client on the org+ledger-scoped path, asserting verb+path+body match
// the legacy transactionRoutesEntity wire. The create subtest is the money-path
// assert: operationRoutes must serialize as a flat array of UUID strings, not
// objects (mirroring the legacy json.Marshal of []uuid.UUID).
//
//nolint:revive // cognitive-complexity: four CRUD subtests, each with its own httptest server closure and assertions; matches the repo's per-test convention.
func TestTransactionRoutesFacade_CRUD(t *testing.T) {
	const id = "55555555-5555-5555-5555-555555555555"
	const opRoute1 = "66666666-6666-6666-6666-666666666666"
	const opRoute2 = "77777777-7777-7777-7777-777777777777"

	t.Run("create", func(t *testing.T) {
		var m, p, body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"` + id + `","title":"Settlement"}`))
		}))
		defer srv.Close()

		route, err := newTestTransactionRoutesFacade(t, srv).Create(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID,
			models.NewCreateTransactionRouteInput("Settlement", "settlement route", []string{opRoute1, opRoute2}))
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if m != http.MethodPost || p != transactionRoutesBase() {
			t.Fatalf("create req = %s %s, want POST %s", m, p, transactionRoutesBase())
		}
		if !strings.Contains(body, `"title":"Settlement"`) {
			t.Fatalf("body = %q, want marshaled CreateTransactionRouteInput", body)
		}

		// Money-path wire assert: operationRoutes must be a flat array of UUID
		// strings on the wire (["<uuid>","<uuid>"]), NEVER an array of objects.
		// Decode the sent body and compare against the legacy []uuid.UUID shape.
		var sent struct {
			OperationRoutes []string `json:"operationRoutes"`
		}
		if err := json.Unmarshal([]byte(body), &sent); err != nil {
			t.Fatalf("sent body not decodable as UUID array: %v (body=%q)", err, body)
		}
		if len(sent.OperationRoutes) != 2 || sent.OperationRoutes[0] != opRoute1 || sent.OperationRoutes[1] != opRoute2 {
			t.Fatalf("operationRoutes = %v, want flat UUID array [%s %s]", sent.OperationRoutes, opRoute1, opRoute2)
		}
		if strings.Contains(body, `"operationRoutes":[{`) {
			t.Fatalf("operationRoutes serialized as objects, want flat UUID array: %q", body)
		}
		if route.ID.String() != id || route.Title != "Settlement" {
			t.Fatalf("Create returned %+v", route)
		}
	})

	t.Run("get", func(t *testing.T) {
		var m, p string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","title":"Settlement"}`))
		}))
		defer srv.Close()

		route, err := newTestTransactionRoutesFacade(t, srv).Get(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, id)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if m != http.MethodGet || p != transactionRoutesBase()+"/"+id {
			t.Fatalf("get req = %s %s", m, p)
		}
		if route.ID.String() != id {
			t.Fatalf("Get returned %+v", route)
		}
	})

	t.Run("update", func(t *testing.T) {
		var m, p, body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","title":"Renamed"}`))
		}))
		defer srv.Close()

		route, err := newTestTransactionRoutesFacade(t, srv).Update(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, id,
			models.NewUpdateTransactionRouteInput().WithTitle("Renamed"))
		if err != nil {
			t.Fatalf("Update: %v", err)
		}
		if m != http.MethodPatch || p != transactionRoutesBase()+"/"+id {
			t.Fatalf("update req = %s %s", m, p)
		}
		if !strings.Contains(body, `"title":"Renamed"`) {
			t.Fatalf("body = %q, want marshaled UpdateTransactionRouteInput", body)
		}
		if route.Title != "Renamed" {
			t.Fatalf("Update returned %+v", route)
		}
	})

	t.Run("delete", func(t *testing.T) {
		var m, p string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()

		if err := newTestTransactionRoutesFacade(t, srv).Delete(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, id); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if m != http.MethodDelete || p != transactionRoutesBase()+"/"+id {
			t.Fatalf("delete req = %s %s", m, p)
		}
	})
}

// TestTransactionRoutesFacade_GetDeliversEmbeddedOperationRouteActions asserts
// that the operation routes embedded in a transaction route reach the caller
// with the accounting actions the server sent, block included.
func TestTransactionRoutesFacade_GetDeliversEmbeddedOperationRouteActions(t *testing.T) {
	const id = "55555555-5555-5555-5555-555555555555"
	const secondRouteID = "66666666-6666-6666-6666-666666666666"

	// The second embedded route is derived, not captured from a server: it
	// carries rubric codes of its own, distinct per action and side from the
	// first route's, so an entry that crossed between the two items fails.
	secondRoute := `{"id":"` + secondRouteID + `","title":"probe E","operationType":"destination",` +
		`"accountingEntries":{"direct":{"debit":{"code":"1101","description":"second direct debit"},"credit":{"code":"2101","description":"second direct credit"}},` +
		`"block":{"debit":{"code":"1103","description":"second block debit"},"credit":{"code":"2103","description":"second block credit"}}},` +
		operationRouteEnvelopeTail
	wantSecondRoute := map[string]*operationRouteRubrics{
		"direct":      {"1101", "second direct debit", "2101", "second direct credit"},
		"hold":        nil,
		"commit":      nil,
		"cancel":      nil,
		"revert":      nil,
		"overdraft":   nil,
		"block":       {"1103", "second block debit", "2103", "second block credit"},
		"unblock":     nil,
		"crossLedger": nil,
	}
	body := `{"id":"` + id + `","title":"Settlement","operationRoutes":[` + operationRouteBlockWithoutUnblockJSON + `,` + secondRoute + `]}`

	var m, p string

	srv := readCapturingServer(t, &m, &p, body)

	route, err := newTestTransactionRoutesFacade(t, srv).Get(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if m != http.MethodGet || p != transactionRoutesBase()+"/"+id {
		t.Fatalf("get req = %s %s", m, p)
	}
	if route == nil || len(route.OperationRoutes) != 2 {
		t.Fatalf("Get returned %+v, want the two embedded operation routes the server sent", route)
	}

	assertOperationRouteActions(t, &route.OperationRoutes[0], v2UUIDA, wantBlockWithoutUnblockActions)
	assertOperationRouteActions(t, &route.OperationRoutes[1], secondRouteID, wantSecondRoute)
}

// TestTransactionRoutesFacade_Filters is the per-resource differentiator. The
// cursor/sort/date fields map to generated param slots; name, status, and
// operation_route_id have no slot and must be injected via request editors,
// mirroring the legacy ToQueryParams wire keys.
func TestTransactionRoutesFacade_Filters(t *testing.T) {
	var q url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"limit":7}`))
	}))
	defer srv.Close()

	_, err := newTestTransactionRoutesFacade(t, srv).List(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, models.TransactionRoutesListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 7, SortDirection: models.SortAscending},
		Filters:        models.TransactionRoutesFilters{Name: "Settlement", Status: "ACTIVE", OperationRouteID: "66666666-6666-6666-6666-666666666666"},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got := q.Get("limit"); got != "7" {
		t.Fatalf("limit = %q, want 7 (param slot)", got)
	}
	if got := q.Get("sort_order"); got != "asc" {
		t.Fatalf("sort_order = %q, want asc (param slot)", got)
	}
	if got := q.Get("name"); got != "Settlement" {
		t.Fatalf("name = %q, want Settlement (editor must inject it)", got)
	}
	if got := q.Get("status"); got != "ACTIVE" {
		t.Fatalf("status = %q, want ACTIVE (editor must inject it)", got)
	}
	if got := q.Get("operation_route_id"); got != "66666666-6666-6666-6666-666666666666" {
		t.Fatalf("operation_route_id = %q, want the UUID (editor must inject it)", got)
	}
}

// TestTransactionRoutesFacade_ErrorDecodes asserts RFC 9457 decode with request-ID.
func TestTransactionRoutesFacade_ErrorDecodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-tr-422")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"code":"LEDGER-0009","title":"Invalid","status":422}`))
	}))
	defer srv.Close()

	_, err := newTestTransactionRoutesFacade(t, srv).Create(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID,
		models.NewCreateTransactionRouteInput("Settlement", "settlement route", []string{"66666666-6666-6666-6666-666666666666"}))
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "LEDGER-0009" || sdkErr.RequestID != "req-tr-422" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestTransactionRoutesFacade_WriteReplaySafe is the money-path 401-replay guard:
// the write body must survive the auth round tripper's post-401 replay, and the
// operationRoutes UUID array must be intact on the replayed request.
func TestTransactionRoutesFacade_WriteReplaySafe(t *testing.T) {
	const opRoute = "66666666-6666-6666-6666-666666666666"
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
		_, _ = w.Write([]byte(`{"id":"55555555-5555-5555-5555-555555555555","title":"Settlement"}`))
	}))
	defer srv.Close()

	_, err := newTestTransactionRoutesFacade(t, srv).Create(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID,
		models.NewCreateTransactionRouteInput("Settlement", "settlement route", []string{opRoute}))
	if err != nil {
		t.Fatalf("Create with one 401 refresh: %v", err)
	}
	if attempts < 2 {
		t.Fatalf("attempts = %d, want >= 2", attempts)
	}
	if !strings.Contains(replayed, `"title":"Settlement"`) || !strings.Contains(replayed, `"`+opRoute+`"`) {
		t.Fatalf("replayed body = %q, want full JSON with UUID array intact", replayed)
	}
}

func newTestTransactionRoutesFacade(t *testing.T, srv *httptest.Server) *transactionRoutesFacade {
	t.Helper()
	return newTransactionRoutesFacade(newTestLedgerClient(t, srv), true)
}

// unreachedServerBody is what the server of a zero-request test answers, with
// 500: a request that wrongly reaches it fails the call as well as the count.
const unreachedServerBody = `{"title":"this request must not reach the server"}`

// assertRefusedOnV1 checks one /v1 refusal of a /v2-only transaction-route
// item: a validation error naming the item and the /v2 method, and a literal
// zero requests on the server.
func assertRefusedOnV1(t *testing.T, err error, requests *atomic.Int32, item, v2Method string) {
	t.Helper()

	if err == nil {
		t.Fatalf("the /v1 facade must refuse %s, not send or drop it", item)
	}

	if !sdkerrors.IsValidationError(err) {
		t.Fatalf("want a validation error, got %v", err)
	}

	for _, want := range []string{item, v2Method} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("the refusal must name %s, got %v", want, err)
		}
	}

	if got := requests.Load(); got != 0 {
		t.Fatalf("requests = %d, want 0", got)
	}
}

// TestTransactionRoutesFacade_V1RefusesTheAliasFilter pins that the /v1 list,
// and the two iterators built on it, refuse the alias filter before any
// request: the /v1 server ignores it and returns every route.
func TestTransactionRoutesFacade_V1RefusesTheAliasFilter(t *testing.T) {
	opts := models.TransactionRoutesListOpts{Filters: models.TransactionRoutesFilters{Alias: "pix_out"}}

	calls := []struct {
		name string
		call func(f *transactionRoutesFacade) error
	}{
		{"List", func(f *transactionRoutesFacade) error {
			_, err := f.List(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, opts)
			return err
		}},
		{"Pages", func(f *transactionRoutesFacade) error {
			return firstSeqError(f.Pages(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, opts))
		}},
		{"All", func(f *transactionRoutesFacade) error {
			return firstSeqError(f.All(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, opts))
		}},
	}

	for _, tt := range calls {
		t.Run("v1-filtro-alias-recusado/"+tt.name, func(t *testing.T) {
			var requests atomic.Int32

			err := tt.call(newTestTransactionRoutesFacade(t, countingServer(t, &requests, http.StatusInternalServerError, unreachedServerBody)))
			assertRefusedOnV1(t, err, &requests, "Alias", "V2.TransactionRoutes.List")
		})
	}
}

// TestTransactionRoutesFacade_V1RefusesV2OnlyBodyFields pins that /v1 Create
// and Update refuse alias and optionalOperationRoutes before any request: the
// /v1 server rejects both fields with code 0053. Update refuses the empty
// optional list too, because it would be sent as [].
func TestTransactionRoutesFacade_V1RefusesV2OnlyBodyFields(t *testing.T) {
	const id = "55555555-5555-5555-5555-555555555555"

	optional := []uuid.UUID{uuid.MustParse("77777777-7777-7777-7777-777777777777")}

	newCreate := func() *models.CreateTransactionRouteInput {
		return models.NewCreateTransactionRouteInput("Settlement", "settlement route", []string{"66666666-6666-6666-6666-666666666666"})
	}

	calls := []struct {
		name     string
		item     string
		v2Method string
		call     func(f *transactionRoutesFacade) error
	}{
		{"v1-alias-no-corpo-recusado/Create", "alias", "V2.TransactionRoutes.Create", func(f *transactionRoutesFacade) error {
			_, err := f.Create(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, newCreate().WithAlias("pix_out"))
			return err
		}},
		// A malformed alias gets the /v2 answer, not the alias format rule.
		{"v1-alias-no-corpo-recusado/Create with a malformed alias", "alias", "V2.TransactionRoutes.Create", func(f *transactionRoutesFacade) error {
			_, err := f.Create(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, newCreate().WithAlias("pix out"))
			return err
		}},
		{"v1-alias-no-corpo-recusado/Update", "alias", "V2.TransactionRoutes.Update", func(f *transactionRoutesFacade) error {
			_, err := f.Update(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, id,
				models.NewUpdateTransactionRouteInput().WithAlias("pix_out"))
			return err
		}},
		{"v1-opcionais-no-corpo-recusadas/Create", "optionalOperationRoutes", "V2.TransactionRoutes.Create", func(f *transactionRoutesFacade) error {
			_, err := f.Create(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, newCreate().WithOptionalOperationRoutes(optional))
			return err
		}},
		{"v1-opcionais-no-corpo-recusadas/Update", "optionalOperationRoutes", "V2.TransactionRoutes.Update", func(f *transactionRoutesFacade) error {
			_, err := f.Update(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, id,
				models.NewUpdateTransactionRouteInput().WithOptionalOperationRoutes(optional))
			return err
		}},
		{"v1-opcionais-no-corpo-recusadas/Update with the empty list", "optionalOperationRoutes", "V2.TransactionRoutes.Update", func(f *transactionRoutesFacade) error {
			_, err := f.Update(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, id,
				models.NewUpdateTransactionRouteInput().WithTitle("Renamed").WithOptionalOperationRoutes([]uuid.UUID{}))
			return err
		}},
	}

	for _, tt := range calls {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32

			err := tt.call(newTestTransactionRoutesFacade(t, countingServer(t, &requests, http.StatusInternalServerError, unreachedServerBody)))
			assertRefusedOnV1(t, err, &requests, tt.item, tt.v2Method)
		})
	}
}

// TestTransactionRoutesFacade_V1RefusesOperationRouteLinks pins that /v1 Create
// and Update refuse OperationRouteLinks before any request: the /v1 server
// rejects objects in operationRoutes with code 0094. Update refuses the empty
// list too, because it would be sent as [].
func TestTransactionRoutesFacade_V1RefusesOperationRouteLinks(t *testing.T) {
	const id = "55555555-5555-5555-5555-555555555555"

	links := []models.TransactionRouteLink{
		{ID: uuid.MustParse("66666666-6666-6666-6666-666666666666"), Alias: "src"},
		{ID: uuid.MustParse("77777777-7777-7777-7777-777777777777"), Alias: "fees", Optional: true},
	}
	malformed := []models.TransactionRouteLink{{ID: uuid.MustParse("66666666-6666-6666-6666-666666666666"), Alias: "a b"}}

	calls := []struct {
		name     string
		v2Method string
		call     func(f *transactionRoutesFacade) error
	}{
		{"v1-create-com-links-recusado", "V2.TransactionRoutes.Create", func(f *transactionRoutesFacade) error {
			_, err := f.Create(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID,
				models.NewCreateTransactionRouteInput("Settlement", "settlement route", nil).WithOperationRouteLinks(links))
			return err
		}},
		{"v1-update-com-links-recusado", "V2.TransactionRoutes.Update", func(f *transactionRoutesFacade) error {
			_, err := f.Update(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, id,
				models.NewUpdateTransactionRouteInput().WithOperationRouteLinks(links))
			return err
		}},
		{"v1-update-com-links-recusado/the empty list", "V2.TransactionRoutes.Update", func(f *transactionRoutesFacade) error {
			_, err := f.Update(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, id,
				models.NewUpdateTransactionRouteInput().WithTitle("Renamed").WithOperationRouteLinks([]models.TransactionRouteLink{}))
			return err
		}},
		// A malformed link alias gets the /v2 answer, not the alias format rule.
		{"v1-recusa-antes-da-regra-de-alias/Create", "V2.TransactionRoutes.Create", func(f *transactionRoutesFacade) error {
			_, err := f.Create(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID,
				models.NewCreateTransactionRouteInput("Settlement", "settlement route", nil).WithOperationRouteLinks(malformed))
			return err
		}},
		{"v1-recusa-antes-da-regra-de-alias/Update", "V2.TransactionRoutes.Update", func(f *transactionRoutesFacade) error {
			_, err := f.Update(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, id,
				models.NewUpdateTransactionRouteInput().WithOperationRouteLinks(malformed))
			return err
		}},
	}

	for _, tt := range calls {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32

			err := tt.call(newTestTransactionRoutesFacade(t, countingServer(t, &requests, http.StatusInternalServerError, unreachedServerBody)))
			assertRefusedOnV1(t, err, &requests, "OperationRouteLinks", tt.v2Method)

			if strings.Contains(err.Error(), "operationRoutes[0].alias") || strings.Contains(err.Error(), "must not be a UUID") {
				t.Fatalf("err = %v, want the /v2 refusal, not the alias format rule", err)
			}
		})
	}
}

// TestTransactionRoutesFacade_V1CreateSendsAnEmptyOptionalList pins that /v1
// Create refuses only a non-empty optional list: an empty one is omitted from
// the body, so the request goes out as before.
func TestTransactionRoutesFacade_V1CreateSendsAnEmptyOptionalList(t *testing.T) {
	var method, path, body string

	srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusOK,
		`{"id":"55555555-5555-5555-5555-555555555555","title":"Settlement"}`)

	_, err := newTestTransactionRoutesFacade(t, srv).Create(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID,
		models.NewCreateTransactionRouteInput("Settlement", "settlement route", []string{"66666666-6666-6666-6666-666666666666"}).
			WithOptionalOperationRoutes([]uuid.UUID{}))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	const want = `{"title":"Settlement","description":"settlement route","metadata":null,"operationRoutes":["66666666-6666-6666-6666-666666666666"]}`
	if method != http.MethodPost || path != transactionRoutesBase() || body != want {
		t.Fatalf("create req = %s %s %q, want POST %s %q", method, path, body, transactionRoutesBase(), want)
	}
}

// TestTransactionRoutesFacade_V1CreateSendsAnEmptyLinkList pins that /v1
// Create refuses only a non-empty OperationRouteLinks: an empty, non-nil list
// beside OperationRoutes is not sent, so the request goes out as before.
func TestTransactionRoutesFacade_V1CreateSendsAnEmptyLinkList(t *testing.T) {
	var method, path, body string

	srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusOK,
		`{"id":"55555555-5555-5555-5555-555555555555","title":"Settlement"}`)

	input := models.NewCreateTransactionRouteInput("Settlement", "settlement route", []string{"66666666-6666-6666-6666-666666666666"})
	input.OperationRouteLinks = []models.TransactionRouteLink{}

	if _, err := newTestTransactionRoutesFacade(t, srv).Create(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, input); err != nil {
		t.Fatalf("Create: %v", err)
	}

	const want = `{"title":"Settlement","description":"settlement route","metadata":null,"operationRoutes":["66666666-6666-6666-6666-666666666666"]}`
	if method != http.MethodPost || path != transactionRoutesBase() || body != want {
		t.Fatalf("create req = %s %s %q, want POST %s %q", method, path, body, transactionRoutesBase(), want)
	}
}

// TestTransactionRoutesFacade_V1NilInputKeepsTheCurrentError pins that the new
// refusals do not intercept a nil input: Create and Update still return the
// input validation error, with no request.
func TestTransactionRoutesFacade_V1NilInputKeepsTheCurrentError(t *testing.T) {
	calls := []struct {
		name string
		call func(f *transactionRoutesFacade) error
	}{
		{"Create", func(f *transactionRoutesFacade) error {
			_, err := f.Create(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, nil)
			return err
		}},
		{"Update", func(f *transactionRoutesFacade) error {
			_, err := f.Update(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID,
				"55555555-5555-5555-5555-555555555555", nil)
			return err
		}},
	}

	for _, tt := range calls {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32

			err := tt.call(newTestTransactionRoutesFacade(t, countingServer(t, &requests, http.StatusInternalServerError, unreachedServerBody)))
			if err == nil || !sdkerrors.IsValidationError(err) || !strings.Contains(err.Error(), "input cannot be nil") {
				t.Fatalf("err = %v, want the input validation error", err)
			}

			if got := requests.Load(); got != 0 {
				t.Fatalf("requests = %d, want 0", got)
			}
		})
	}
}

// unchangedWriteRequest is what unchangedWriteServer records of a write.
type unchangedWriteRequest struct {
	method, path, rawQuery, body string
	idempotencyKeys              []string
}

// unchangedWriteRouteID is the route id every unchangedWriteServer answer
// carries and every by-ID write of the body tests targets.
const unchangedWriteRouteID = "55555555-5555-5555-5555-555555555555"

// unchangedWriteServer records the method, path, raw query, body and
// X-Idempotency values of every request and answers each one with 200 and the
// route unchangedWriteRouteID.
func unchangedWriteServer(t *testing.T, got *unchangedWriteRequest) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)

		*got = unchangedWriteRequest{
			method:          r.Method,
			path:            r.URL.Path,
			rawQuery:        r.URL.RawQuery,
			body:            string(raw),
			idempotencyKeys: r.Header.Values(idempotencyHeader),
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":"` + unchangedWriteRouteID + `"}`))
	}))

	t.Cleanup(srv.Close)

	return srv
}

// assertUnchangedWrite checks the write unchangedWriteServer recorded: method,
// path, an empty query, the exact body, and no X-Idempotency under the default
// configuration.
func assertUnchangedWrite(t *testing.T, got unchangedWriteRequest, method, path, body string) {
	t.Helper()

	if got.method != method || got.path != path {
		t.Fatalf("req = %s %s, want %s %s", got.method, got.path, method, path)
	}

	if got.rawQuery != "" {
		t.Fatalf("query = %q, want none", got.rawQuery)
	}

	if got.body != body {
		t.Fatalf("body = %q, want exactly %q", got.body, body)
	}

	if len(got.idempotencyKeys) != 0 {
		t.Fatalf("X-Idempotency = %q, want the header absent under the default configuration", got.idempotencyKeys)
	}
}

// transactionRouteWriter is the create and update of the /v1 and the /v2
// by-ledger transaction-route facades.
type transactionRouteWriter interface {
	Create(ctx context.Context, orgID, ledgerID string, input *models.CreateTransactionRouteInput) (*models.TransactionRoute, error)
	Update(ctx context.Context, orgID, ledgerID, id string, input *models.UpdateTransactionRouteInput) (*models.TransactionRoute, error)
}

// unchangedWriteSurface is one by-ledger transaction-route facade and its
// collection path.
type unchangedWriteSurface struct {
	name           string
	collectionPath string
	facade         func(srv *httptest.Server) transactionRouteWriter
}

// unchangedWriteSurfaces is the /v1 and the /v2 by-ledger facades, each built
// with enableIdempotency false, the client default.
func unchangedWriteSurfaces(t *testing.T) []unchangedWriteSurface {
	t.Helper()

	return []unchangedWriteSurface{
		{
			"V1",
			"/v1/organizations/11111111-1111-1111-1111-111111111111/ledgers/22222222-2222-2222-2222-222222222222/transaction-routes",
			func(srv *httptest.Server) transactionRouteWriter {
				return newTransactionRoutesFacade(newTestLedgerClient(t, srv), false)
			},
		},
		{
			"V2",
			"/v2/organizations/11111111-1111-1111-1111-111111111111/ledgers/22222222-2222-2222-2222-222222222222/transaction-routes",
			func(srv *httptest.Server) transactionRouteWriter {
				return newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), false)
			},
		},
	}
}

// TestTransactionRoutesFacade_BodyUnchangedWithoutNewFields pins that, without
// alias and optional routes, /v1 and /v2-by-ledger Create and Update send the
// request they sent before: method, path, an empty query, the body, and no
// X-Idempotency under the default configuration. The literals are what
// origin/develop sends for the same inputs.
func TestTransactionRoutesFacade_BodyUnchangedWithoutNewFields(t *testing.T) {
	const (
		id         = unchangedWriteRouteID
		opRoute1   = "66666666-6666-6666-6666-666666666666"
		opRoute2   = "77777777-7777-7777-7777-777777777777"
		wantCreate = `{"title":"Settlement","description":"settlement route","metadata":{"channel":"pix"},` +
			`"operationRoutes":["66666666-6666-6666-6666-666666666666","77777777-7777-7777-7777-777777777777"]}`
		wantUpdate = `{"title":"Renamed","description":"renamed route","metadata":{"channel":"pix"},` +
			`"operationRoutes":["77777777-7777-7777-7777-777777777777"]}`
	)

	surfaces := unchangedWriteSurfaces(t)

	for _, surface := range surfaces {
		t.Run("corpo-de-criacao-inalterado/"+surface.name, func(t *testing.T) {
			var got unchangedWriteRequest

			srv := unchangedWriteServer(t, &got)

			_, err := surface.facade(srv).Create(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID,
				models.NewCreateTransactionRouteInput("Settlement", "settlement route", []string{opRoute1, opRoute2}).
					WithMetadata(map[string]any{"channel": "pix"}))
			if err != nil {
				t.Fatalf("Create: %v", err)
			}

			assertUnchangedWrite(t, got, http.MethodPost, surface.collectionPath, wantCreate)
		})

		t.Run("corpo-de-edicao-inalterado/"+surface.name, func(t *testing.T) {
			var got unchangedWriteRequest

			srv := unchangedWriteServer(t, &got)

			routes := []uuid.UUID{uuid.MustParse(opRoute2)}

			_, err := surface.facade(srv).Update(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, id,
				&models.UpdateTransactionRouteInput{
					Title:           "Renamed",
					Description:     "renamed route",
					Metadata:        map[string]any{"channel": "pix"},
					OperationRoutes: &routes,
				})
			if err != nil {
				t.Fatalf("Update: %v", err)
			}

			assertUnchangedWrite(t, got, http.MethodPatch, surface.collectionPath+"/"+id, wantUpdate)
		})
	}

	// corpo-create-uuid-inalterado and corpo-update-uuid-inalterado: the rows of
	// uuidOnlyCreateBodies and uuidOnlyUpdateBodies, sent through the facades.
	// /v1 refuses the route alias and the optional routes, so those rows run on
	// /v2 only.
	for _, surface := range surfaces {
		runUUIDOnlyCreateBodies(t, surface)
		runUUIDOnlyUpdateBodies(t, surface)
	}
}

// runUUIDOnlyCreateBodies sends each row of uuidOnlyCreateBodies the surface
// accepts and checks the request against the row's literal.
func runUUIDOnlyCreateBodies(t *testing.T, surface unchangedWriteSurface) {
	t.Helper()

	for _, row := range uuidOnlyCreateBodies() {
		if row.v2Only && surface.name == "V1" {
			continue
		}

		t.Run("corpo-create-uuid-inalterado/"+row.name+"/"+surface.name, func(t *testing.T) {
			var got unchangedWriteRequest

			srv := unchangedWriteServer(t, &got)

			if _, err := surface.facade(srv).Create(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, row.input()); err != nil {
				t.Fatalf("Create: %v", err)
			}

			assertUnchangedWrite(t, got, http.MethodPost, surface.collectionPath, row.want)
		})
	}
}

// runUUIDOnlyUpdateBodies is the update counterpart of runUUIDOnlyCreateBodies.
func runUUIDOnlyUpdateBodies(t *testing.T, surface unchangedWriteSurface) {
	t.Helper()

	for _, row := range uuidOnlyUpdateBodies() {
		if row.v2Only && surface.name == "V1" {
			continue
		}

		t.Run("corpo-update-uuid-inalterado/"+row.name+"/"+surface.name, func(t *testing.T) {
			var got unchangedWriteRequest

			srv := unchangedWriteServer(t, &got)

			if _, err := surface.facade(srv).Update(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID,
				unchangedWriteRouteID, row.input()); err != nil {
				t.Fatalf("Update: %v", err)
			}

			assertUnchangedWrite(t, got, http.MethodPatch, surface.collectionPath+"/"+unchangedWriteRouteID, row.want)
		})
	}
}

// The fixed operation route ids of capturas/antes-corpos.txt (openspec change
// accept-transaction-route-link-object).
const (
	uuidOnlySourceRoute   = "01a23816-880d-7b1c-9b81-97ab3ad63228"
	uuidOnlyDestRoute     = "01a23816-881e-7b9d-80c8-c9998d7fcf42"
	uuidOnlyOptionalRoute = "01a23816-8833-7057-9388-76cc64f4bb0d"
)

// uuidOnlyCreateBody is one create input that does not use
// OperationRouteLinks, and the body origin/develop serialized for it.
type uuidOnlyCreateBody struct {
	name   string
	v2Only bool
	input  func() *models.CreateTransactionRouteInput
	want   string
}

// uuidOnlyUpdateBody is the update counterpart of uuidOnlyCreateBody.
type uuidOnlyUpdateBody struct {
	name   string
	v2Only bool
	input  func() *models.UpdateTransactionRouteInput
	want   string
}

// uuidOnlyCreateBodies is the create inputs of capturas/antes-corpos.txt with
// the body origin/develop serialized for each. v2Only marks the rows /v1
// refuses.
func uuidOnlyCreateBodies() []uuidOnlyCreateBody {
	const (
		src = uuidOnlySourceRoute
		dst = uuidOnlyDestRoute
		opt = uuidOnlyOptionalRoute
	)

	return []uuidOnlyCreateBody{
		{"minimal", false, func() *models.CreateTransactionRouteInput {
			return models.NewCreateTransactionRouteInput("Pix out", "", []string{src, dst})
		}, `{"title":"Pix out","metadata":null,"operationRoutes":["` + src + `","` + dst + `"]}`},
		{"nil metadata", false, func() *models.CreateTransactionRouteInput {
			return models.NewCreateTransactionRouteInput("Pix out", "Pix out route", []string{src, dst}).WithMetadata(nil)
		}, `{"title":"Pix out","description":"Pix out route","metadata":null,"operationRoutes":["` + src + `","` + dst + `"]}`},
		{"route alias", true, func() *models.CreateTransactionRouteInput {
			return models.NewCreateTransactionRouteInput("Pix out", "Pix out route", []string{src, dst}).WithAlias("pix_out")
		}, `{"title":"Pix out","description":"Pix out route","metadata":null,"operationRoutes":["` + src + `","` + dst + `"],"alias":"pix_out"}`},
		{"optional operation routes", true, func() *models.CreateTransactionRouteInput {
			return models.NewCreateTransactionRouteInput("Pix out", "Pix out route", []string{src, dst}).
				WithOptionalOperationRoutes([]uuid.UUID{uuid.MustParse(opt)})
		}, `{"title":"Pix out","description":"Pix out route","metadata":null,"operationRoutes":["` + src + `","` + dst + `"],` +
			`"optionalOperationRoutes":["` + opt + `"]}`},
	}
}

// uuidOnlyUpdateBodies is the update inputs of capturas/antes-corpos.txt with
// the body origin/develop serialized for each. v2Only marks the rows /v1
// refuses.
func uuidOnlyUpdateBodies() []uuidOnlyUpdateBody {
	const (
		src = uuidOnlySourceRoute
		dst = uuidOnlyDestRoute
		opt = uuidOnlyOptionalRoute
	)

	return []uuidOnlyUpdateBody{
		{"title only", false, func() *models.UpdateTransactionRouteInput {
			return models.NewUpdateTransactionRouteInput().WithTitle("Pix out edited")
		}, `{"title":"Pix out edited"}`},
		{"operation routes", false, func() *models.UpdateTransactionRouteInput {
			routes := []uuid.UUID{uuid.MustParse(src), uuid.MustParse(dst)}
			return &models.UpdateTransactionRouteInput{OperationRoutes: &routes}
		}, `{"operationRoutes":["` + src + `","` + dst + `"]}`},
		{"empty operation routes", false, func() *models.UpdateTransactionRouteInput {
			return &models.UpdateTransactionRouteInput{OperationRoutes: &[]uuid.UUID{}}
		}, `{"operationRoutes":[]}`},
		{"optional operation routes", true, func() *models.UpdateTransactionRouteInput {
			return models.NewUpdateTransactionRouteInput().WithOptionalOperationRoutes([]uuid.UUID{uuid.MustParse(opt)})
		}, `{"optionalOperationRoutes":["` + opt + `"]}`},
	}
}

// capturedV1LinkedTransactionRouteJSON is the response body of
// GET /v1/organizations/{id}/ledgers/{id}/transaction-routes/{id} for a route
// created on /v2 with links "src", without alias and optional "fees" (capture
// tr-v1-get-sem-alias of the openspec change
// accept-transaction-route-link-object, capturas/). /v1 serves no link alias
// and lists the optional link among operationRoutes.
const capturedV1LinkedTransactionRouteJSON = `{"id":"01a24263-74c8-7b87-b957-627bd681a186","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Pix out links","description":"Pix out route with links","operationRoutes":[` +
	`{"id":"01a24263-747b-76c9-8708-cd130f0b0f19","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link source","description":"Link source description","code":"LNK-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.867443Z","updatedAt":"2026-12-04T18:49:03.867443Z","deletedAt":null},` +
	`{"id":"01a24263-7490-70e6-9bd5-b18e6c43ea73","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link destination","description":"Link destination description","code":"LNK-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.888049Z","updatedAt":"2026-12-04T18:49:03.888049Z","deletedAt":null},` +
	`{"id":"01a24263-749b-7992-a5e1-cd76ca7c6bb2","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link optional fee","description":"Link optional fee description","code":"LNK-FEE-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.899625Z","updatedAt":"2026-12-04T18:49:03.899625Z","deletedAt":null}],"createdAt":"2026-12-04T18:49:03.94475Z","updatedAt":"2026-12-04T18:49:03.94475Z","deletedAt":null}`

// TestTransactionRoutesFacade_V1GetLeavesLinkAliasEmpty pins
// leitura-v1-sem-alias: a /v1 read of a route whose links have aliases on
// /v2 decodes with every link alias empty and no error.
func TestTransactionRoutesFacade_V1GetLeavesLinkAliasEmpty(t *testing.T) {
	const id = "01a24263-74c8-7b87-b957-627bd681a186"

	var m, p string

	srv := readCapturingServer(t, &m, &p, capturedV1LinkedTransactionRouteJSON)

	route, err := newTestTransactionRoutesFacade(t, srv).Get(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	if m != http.MethodGet || p != transactionRoutesBase()+"/"+id {
		t.Fatalf("get req = %s %s", m, p)
	}

	wantCodes := []string{"LNK-SRC-001", "LNK-DST-001", "LNK-FEE-001"}
	if route == nil || len(route.OperationRoutes) != len(wantCodes) {
		t.Fatalf("Get returned %+v, want the three links the server sent", route)
	}

	for i, link := range route.OperationRoutes {
		if link.Code != wantCodes[i] {
			t.Fatalf("operationRoutes[%d].Code = %q, want %q", i, link.Code, wantCodes[i])
		}

		if link.Alias != "" {
			t.Fatalf("operationRoutes[%d].Alias = %q, want empty on /v1", i, link.Alias)
		}
	}

	if route.Alias != "" || len(route.OptionalOperationRoutes) != 0 {
		t.Fatalf("route alias = %q, optional = %d, want both empty on /v1", route.Alias, len(route.OptionalOperationRoutes))
	}
}

// TestTransactionRoutesFacade_V1RefusalsRunAfterTheEarlierChecks pins the
// order of the /v1 refusals: a bad path id on Create and Update, and opts the
// list refuses, are answered with the error they get today, not with the
// "use /v2" refusal, and no request is sent. Each row compares the error with
// the one the same call returns without the alias.
func TestTransactionRoutesFacade_V1RefusalsRunAfterTheEarlierChecks(t *testing.T) {
	const id = "55555555-5555-5555-5555-555555555555"

	newCreate := func() *models.CreateTransactionRouteInput {
		return models.NewCreateTransactionRouteInput("Settlement", "settlement route", []string{"66666666-6666-6666-6666-666666666666"})
	}

	overLimit := models.TransactionRoutesListOpts{CursorListOpts: models.CursorListOpts{Limit: models.MaxLimit + 1}}

	calls := []struct {
		name      string
		withAlias func(f *transactionRoutesFacade) error
		without   func(f *transactionRoutesFacade) error
	}{
		{
			"Create with an empty orgID",
			func(f *transactionRoutesFacade) error {
				_, err := f.Create(context.Background(), "", transactionRoutesLedgerID, newCreate().WithAlias("pix_out"))
				return err
			},
			func(f *transactionRoutesFacade) error {
				_, err := f.Create(context.Background(), "", transactionRoutesLedgerID, newCreate())
				return err
			},
		},
		{
			"Create with an empty ledgerID",
			func(f *transactionRoutesFacade) error {
				_, err := f.Create(context.Background(), transactionRoutesOrgID, "", newCreate().WithAlias("pix_out"))
				return err
			},
			func(f *transactionRoutesFacade) error {
				_, err := f.Create(context.Background(), transactionRoutesOrgID, "", newCreate())
				return err
			},
		},
		{
			"Update with an empty orgID",
			func(f *transactionRoutesFacade) error {
				_, err := f.Update(context.Background(), "", transactionRoutesLedgerID, id, models.NewUpdateTransactionRouteInput().WithAlias("pix_out"))
				return err
			},
			func(f *transactionRoutesFacade) error {
				_, err := f.Update(context.Background(), "", transactionRoutesLedgerID, id, models.NewUpdateTransactionRouteInput().WithTitle("Renamed"))
				return err
			},
		},
		{
			"Update with an empty ledgerID",
			func(f *transactionRoutesFacade) error {
				_, err := f.Update(context.Background(), transactionRoutesOrgID, "", id, models.NewUpdateTransactionRouteInput().WithAlias("pix_out"))
				return err
			},
			func(f *transactionRoutesFacade) error {
				_, err := f.Update(context.Background(), transactionRoutesOrgID, "", id, models.NewUpdateTransactionRouteInput().WithTitle("Renamed"))
				return err
			},
		},
		{
			"List with a limit over the maximum",
			func(f *transactionRoutesFacade) error {
				opts := overLimit
				opts.Filters.Alias = "pix_out"

				_, err := f.List(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, opts)

				return err
			},
			func(f *transactionRoutesFacade) error {
				_, err := f.List(context.Background(), transactionRoutesOrgID, transactionRoutesLedgerID, overLimit)
				return err
			},
		},
	}

	for _, tt := range calls {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32

			facade := newTestTransactionRoutesFacade(t, countingServer(t, &requests, http.StatusInternalServerError, unreachedServerBody))

			want := tt.without(facade)
			if want == nil {
				t.Fatal("the call without alias must fail too, or the row proves nothing")
			}

			err := tt.withAlias(facade)
			if err == nil || err.Error() != want.Error() {
				t.Fatalf("err = %v, want the earlier check's error %v", err, want)
			}

			if strings.Contains(err.Error(), "V2.TransactionRoutes") {
				t.Fatalf("err = %v, want the earlier check, not the /v2 refusal", err)
			}

			if got := requests.Load(); got != 0 {
				t.Fatalf("requests = %d, want 0", got)
			}
		})
	}
}
