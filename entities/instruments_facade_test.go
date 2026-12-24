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

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

const (
	instrumentsFacadeOrgID     = "11111111-1111-1111-1111-111111111111"
	instrumentsFacadeHolderID  = "22222222-2222-2222-2222-222222222222"
	instrumentsFacadeLedgerID  = "99999999-9999-9999-9999-999999999999"
	instrumentsFacadeAccountID = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
)

// validCreateInstrumentInput builds the minimum body the server contract
// accepts: all four required properties, nothing else. Every write test in the
// package builds its instrument payload here, so a model that stops satisfying
// the contract fails them all at once instead of one at a time.
func validCreateInstrumentInput() *models.CreateInstrumentInput {
	branch := "0001"

	return models.NewCreateInstrumentInput(instrumentsFacadeLedgerID, instrumentsFacadeAccountID).
		WithBankingDetails(&models.BankingDetails{Branch: &branch}).
		WithMetadata(map[string]any{"k": "v"})
}

// validUpdateInstrumentInput builds a PATCH body with bankingDetails and
// metadata, the pair most update tests start from. The contract requires
// neither.
func validUpdateInstrumentInput() *models.UpdateInstrumentInput {
	return models.NewUpdateInstrumentInput().
		WithBankingDetails(&models.BankingDetails{}).
		WithMetadata(map[string]any{"k": "v"})
}

// rejectUnknownInstrumentFields mirrors the create endpoint's
// additionalProperties: false. The create stub used to accept any body, which is
// what let a model carrying two properties the server has no slot for pass this
// suite and fail on the first live call.
func rejectUnknownInstrumentFields(body []byte) (string, bool) {
	return checkInstrumentBody(body,
		[]string{"ledgerId", "accountId", "bankingDetails", "metadata", "regulatoryFields", "relatedParties"},
		[]string{"ledgerId", "accountId", "bankingDetails", "metadata"})
}

// rejectUnknownInstrumentUpdateFields is the same mirror for the UPDATE
// endpoint, whose contract is a different set: no identifiers (they are not
// writable), and no required property on a PATCH.
func rejectUnknownInstrumentUpdateFields(body []byte) (string, bool) {
	return checkInstrumentBody(body,
		[]string{"bankingDetails", "customFields", "metadata", "regulatoryFields", "relatedParties"},
		nil)
}

// checkInstrumentBody answers what the server answers: is every property one the
// endpoint declares, and is every required property present. A null counts as
// present — clearing an optional property is a legitimate PATCH.
func checkInstrumentBody(body []byte, allowed, required []string) (string, bool) {
	declared := map[string]bool{}
	for _, field := range allowed {
		declared[field] = true
	}

	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(body, &decoded); err != nil {
		return "malformed JSON body", false
	}

	for field := range decoded {
		if !declared[field] {
			return "unknown field " + field, false
		}
	}

	for _, field := range required {
		if _, ok := decoded[field]; !ok {
			return "missing required field " + field, false
		}
	}

	return "", true
}

// TestRejectUnknownInstrumentFields proves the create stub's gate actually
// refuses. Once the model can no longer produce a rejected body, nothing in the
// public surface can exercise the rejection branch — and a gate whose refusal
// path is never taken is indistinguishable from the permissive stub that let the
// two phantom properties ship. So it is exercised directly, on the two bodies
// the old model produced and on the one it never could.
func TestRejectUnknownInstrumentFields(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"contract-shaped", `{"ledgerId":"l","accountId":"a","bankingDetails":{},"metadata":{}}`, true},
		{"phantom type", `{"ledgerId":"l","accountId":"a","bankingDetails":{},"metadata":{},"type":"CHECKING"}`, false},
		{"phantom document", `{"ledgerId":"l","accountId":"a","bankingDetails":{},"metadata":{},"document":"DOC-1"}`, false},
		{"missing identifiers", `{"type":"CHECKING","document":"DOC-1"}`, false},
		{"missing bankingDetails", `{"ledgerId":"l","accountId":"a","metadata":{}}`, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reason, ok := rejectUnknownInstrumentFields([]byte(tc.body))
			if ok != tc.want {
				t.Fatalf("accepted = %t, want %t (reason %q)", ok, tc.want, reason)
			}
		})
	}

	// The update contract is a DIFFERENT set: no identifiers, no required
	// property, and clearing regulatoryFields or relatedParties is legitimate.
	updateCases := []struct {
		name string
		body string
		want bool
	}{
		{"contract-shaped", `{"bankingDetails":{},"metadata":{}}`, true},
		{"clears an optional property", `{"bankingDetails":{},"metadata":{},"regulatoryFields":null}`, true},
		{"phantom document", `{"bankingDetails":{},"metadata":{},"document":"DOC-9"}`, false},
		{"identifiers are not writable", `{"bankingDetails":{},"metadata":{},"ledgerId":"l"}`, false},
		{"banking details alone", `{"bankingDetails":{}}`, true},
		{"metadata alone", `{"metadata":{}}`, true},
		{"custom fields alone", `{"customFields":{"channel":"app"}}`, true},
	}

	for _, tc := range updateCases {
		t.Run("update/"+tc.name, func(t *testing.T) {
			reason, ok := rejectUnknownInstrumentUpdateFields([]byte(tc.body))
			if ok != tc.want {
				t.Fatalf("accepted = %t, want %t (reason %q)", ok, tc.want, reason)
			}
		})
	}
}

// instrumentsListBase is the org-scoped list endpoint. The generated
// ListInstruments hits /organizations/{org}/instruments and scopes to a holder
// via the holder_id query param, NOT a holder-in-path segment.
func instrumentsListBase() string {
	return "/v2/organizations/" + instrumentsFacadeOrgID + "/instruments"
}

// instrumentsHolderBase is the holder-scoped write/read-by-id endpoint.
func instrumentsHolderBase() string {
	return "/v2/organizations/" + instrumentsFacadeOrgID + "/holders/" + instrumentsFacadeHolderID + "/instruments"
}

// Three instruments of one holder split into pages of two, the way the server
// answers instruments: by page number, with no next_cursor and no total.
const (
	instrumentsPage1 = `[{"id":"33333333-3333-3333-3333-333333333333","holderId":"` + instrumentsFacadeHolderID + `","type":"CHECKING"},` +
		`{"id":"44444444-4444-4444-4444-444444444444","holderId":"` + instrumentsFacadeHolderID + `","type":"SAVINGS"}]`
	instrumentsPage2 = `[{"id":"55555555-5555-5555-5555-555555555555","holderId":"` + instrumentsFacadeHolderID + `","type":"PAYMENT"}]`
)

// TestInstrumentsFacade_ListAndPaginate is instruments-all-entrega-todas-as-paginas:
// ListAll against a fake server that paginates by page number, as the real one
// does, returns the three instruments in exactly two requests (page=1, page=2),
// each on the org-scoped list path and each carrying the same holder_id.
func TestInstrumentsFacade_ListAndPaginate(t *testing.T) {
	var (
		paths   []string
		queries []url.Values
	)

	pages := pageNumberHandler(t, &queries, instrumentsPage1, instrumentsPage2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		pages.ServeHTTP(w, r)
	}))
	defer srv.Close()

	all, err := CollectAll(newTestInstrumentsFacade(t, srv).ListAll(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, models.InstrumentsListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 2},
	}))
	if err != nil {
		t.Fatalf("CollectAll: %v", err)
	}

	types := make([]string, 0, len(all))
	for _, in := range all {
		if in.Type == nil {
			t.Fatalf("instrument without type: %+v", in)
		}

		types = append(types, *in.Type)
	}

	if strings.Join(types, ",") != "CHECKING,SAVINGS,PAYMENT" {
		t.Fatalf("ListAll types = %v, want [CHECKING SAVINGS PAYMENT] in server order", types)
	}

	if len(queries) != 2 {
		t.Fatalf("requests = %d, want exactly 2 (queries %v)", len(queries), queries)
	}

	assertExactQuery(t, queries[0], map[string]string{"holder_id": instrumentsFacadeHolderID, "limit": "2", "page": "1"})
	assertExactQuery(t, queries[1], map[string]string{"holder_id": instrumentsFacadeHolderID, "limit": "2", "page": "2"})

	for i, p := range paths {
		if p != instrumentsListBase() {
			t.Fatalf("request %d path = %q, want %q (org-scoped list)", i, p, instrumentsListBase())
		}
	}
}

// TestInstrumentsFacade_ListSeedsCursorRejectsDates locks two properties that
// must survive the move to page-number iteration:
//   - cursor-em-holders-e-instruments-continua-enviado: opts.Cursor still
//     reaches the wire as the cursor query param, next to holder_id, as before
//     (the server paginates this route by page and does not use it, but the
//     request is unchanged);
//   - datas-continuam-recusadas-em-holders-e-instruments: the instruments list
//     endpoint has no start_date/end_date slot, so a set StartDate or EndDate is
//     a validation error from Validate and no request reaches the server.
func TestInstrumentsFacade_ListSeedsCursorRejectsDates(t *testing.T) {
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

	facade := newTestInstrumentsFacade(t, srv)

	// Cursor still reaches the wire; no dates set, so Validate passes.
	_, err := facade.List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, models.InstrumentsListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1, Cursor: "seed-cursor"},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got := q.Get("cursor"); got != "seed-cursor" {
		t.Fatalf("cursor = %q, want seed-cursor (opts.Cursor must still reach the wire)", got)
	}
	if got := q.Get("holder_id"); got != instrumentsFacadeHolderID {
		t.Fatalf("holder_id = %q, want %q (must ride along on the same request)", got, instrumentsFacadeHolderID)
	}
	if q.Has("start_date") || q.Has("end_date") {
		t.Fatalf("date params leaked to the wire: start_date=%q end_date=%q (instruments endpoint has no date slot)", q.Get("start_date"), q.Get("end_date"))
	}

	// A set date is rejected by Validate (NoDates) before any request.
	for _, dates := range []models.CursorListOpts{
		{Limit: 1, StartDate: "2026-01-01"},
		{Limit: 1, EndDate: "2026-01-31"},
	} {
		before := requests

		_, err = facade.List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, models.InstrumentsListOpts{CursorListOpts: dates})
		if !sdkerrors.IsValidationError(err) {
			t.Fatalf("List with start=%q end=%q: err = %v, want a validation error", dates.StartDate, dates.EndDate, err)
		}
		if requests != before {
			t.Fatalf("List with start=%q end=%q reached the server", dates.StartDate, dates.EndDate)
		}
	}
}

// TestInstrumentsFacade_ListSendsPage pins the Page field on the wire. The
// server paginates instruments by page number, so Page travels in the generated
// page slot next to holder_id:
//   - instruments-list-envia-page: Page 2 sends page=2;
//   - list-sem-campos-novos-preserva-a-query: with Page unset the query is
//     exactly the one sent before the field existed, with no page key;
//   - page-negativo-recusado-antes-do-envio: Page -1 is a validation error and
//     no request reaches the server.
func TestInstrumentsFacade_ListSendsPage(t *testing.T) {
	var (
		q        url.Values
		requests int
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		q = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{"id":"55555555-5555-5555-5555-555555555555","holderId":"` + instrumentsFacadeHolderID + `","type":"CHECKING"}],"limit":2,"page":2}`))
	}))
	defer srv.Close()

	facade := newTestInstrumentsFacade(t, srv)

	t.Run("instruments-list-envia-page", func(t *testing.T) {
		page, err := facade.List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, models.InstrumentsListOpts{
			CursorListOpts: models.CursorListOpts{Limit: 2},
			Page:           2,
		})
		if err != nil {
			t.Fatalf("List: %v", err)
		}

		assertExactQuery(t, q, map[string]string{"holder_id": instrumentsFacadeHolderID, "limit": "2", "page": "2"})

		if len(page.Items) != 1 || page.Pagination.Page != 2 {
			t.Fatalf("decoded page = %+v (pagination %+v)", page.Items, page.Pagination)
		}
	})

	t.Run("list-sem-campos-novos-preserva-a-query", func(t *testing.T) {
		_, err := facade.List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, models.InstrumentsListOpts{
			CursorListOpts: models.CursorListOpts{Limit: 2, Cursor: "seed-cursor", SortDirection: models.SortAscending},
		})
		if err != nil {
			t.Fatalf("List: %v", err)
		}

		assertExactQuery(t, q, map[string]string{
			"holder_id": instrumentsFacadeHolderID, "limit": "2", "cursor": "seed-cursor", "sort_order": "asc",
		})
	})

	t.Run("page-negativo-recusado-antes-do-envio", func(t *testing.T) {
		before := requests

		_, err := facade.List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, models.InstrumentsListOpts{Page: -1})
		if !sdkerrors.IsValidationError(err) {
			t.Fatalf("List with Page -1: err = %v, want a validation error", err)
		}

		if requests != before {
			t.Fatalf("server requests = %d, want %d (a negative page must not reach the wire)", requests, before)
		}
	})
}

// TestInstrumentsFacade_CRUD round-trips Create/Get/Update/Delete over the
// generated client on the holder-in-path ledger-plane route.
//
//nolint:revive // cognitive-complexity: four CRUD subtests, each with its own httptest server closure and assertions; matches the repo's per-test convention.
func TestInstrumentsFacade_CRUD(t *testing.T) {
	const id = "55555555-5555-5555-5555-555555555555"

	// The create stub REJECTS a body the real endpoint would reject —
	// additionalProperties: false plus the four required properties — so the
	// exact marshalled body is what this asserts, not a substring of it.
	t.Run("create", func(t *testing.T) {
		var m, p, body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			b, _ := io.ReadAll(r.Body)
			body = string(b)

			if reason, ok := rejectUnknownInstrumentFields(b); !ok {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"code":"LEDGER-0009","title":"` + reason + `","status":422}`))

				return
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"` + id + `","holderId":"` + instrumentsFacadeHolderID + `","type":"CHECKING"}`))
		}))
		defer srv.Close()

		inst, err := newTestInstrumentsFacade(t, srv).Create(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID,
			validCreateInstrumentInput())
		if err != nil {
			t.Fatalf("Create: %v (body = %q)", err, body)
		}
		if m != http.MethodPost || p != instrumentsHolderBase() {
			t.Fatalf("create req = %s %s, want POST %s", m, p, instrumentsHolderBase())
		}
		wantBody := `{"ledgerId":"` + instrumentsFacadeLedgerID + `","accountId":"` + instrumentsFacadeAccountID +
			`","bankingDetails":{"branch":"0001"},"metadata":{"k":"v"}}`
		if body != wantBody {
			t.Fatalf("body = %q, want exactly %q", body, wantBody)
		}
		if inst.ID == nil || inst.ID.String() != id || inst.Type == nil || *inst.Type != "CHECKING" {
			t.Fatalf("Create returned %+v", inst)
		}
	})

	t.Run("get", func(t *testing.T) {
		var m, p string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","holderId":"` + instrumentsFacadeHolderID + `","type":"CHECKING"}`))
		}))
		defer srv.Close()

		inst, err := newTestInstrumentsFacade(t, srv).Get(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, id)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if m != http.MethodGet || p != instrumentsHolderBase()+"/"+id {
			t.Fatalf("get req = %s %s", m, p)
		}
		if inst.ID == nil || inst.ID.String() != id {
			t.Fatalf("Get returned %+v", inst)
		}
	})

	// The update stub is strict for the same reason the create stub is: its
	// contract is additionalProperties: false over five properties, none of
	// them required on a PATCH. The old permissive stub is what let the phantom
	// `document` property survive on the update surface as well.
	t.Run("update", func(t *testing.T) {
		var m, p, body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			b, _ := io.ReadAll(r.Body)
			body = string(b)

			if reason, ok := rejectUnknownInstrumentUpdateFields(b); !ok {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"code":"LEDGER-0009","title":"` + reason + `","status":422}`))

				return
			}

			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","holderId":"` + instrumentsFacadeHolderID + `","type":"CHECKING","document":"DOC-9"}`))
		}))
		defer srv.Close()

		inst, err := newTestInstrumentsFacade(t, srv).Update(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, id,
			validUpdateInstrumentInput())
		if err != nil {
			t.Fatalf("Update: %v (body = %q)", err, body)
		}
		if m != http.MethodPatch || p != instrumentsHolderBase()+"/"+id {
			t.Fatalf("update req = %s %s", m, p)
		}
		if body != `{"bankingDetails":{},"metadata":{"k":"v"}}` {
			t.Fatalf("body = %q, want exactly the two properties set", body)
		}
		// The response still carries document — the RESPONSE schema declares it.
		// Only the two write payloads never had a slot for it.
		if inst.Document == nil || *inst.Document != "DOC-9" {
			t.Fatalf("Update returned %+v", inst)
		}
	})

	t.Run("delete", func(t *testing.T) {
		var m, p string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()

		if err := newTestInstrumentsFacade(t, srv).Delete(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, id); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if m != http.MethodDelete || p != instrumentsHolderBase()+"/"+id {
			t.Fatalf("delete req = %s %s", m, p)
		}
	})
}

// TestInstrumentsFacade_DeleteHardDelete asserts the context-driven hard_delete
// query flag on Delete when the context is tagged.
func TestInstrumentsFacade_DeleteHardDelete(t *testing.T) {
	const id = "55555555-5555-5555-5555-555555555555"
	var q url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	ctx := sdkctx.WithHardDelete(context.Background(), true)
	if err := newTestInstrumentsFacade(t, srv).Delete(ctx, instrumentsFacadeOrgID, instrumentsFacadeHolderID, id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if got := q.Get("hard_delete"); got != "true" {
		t.Fatalf("hard_delete = %q, want true", got)
	}
}

// TestInstrumentsFacade_DeleteRelatedParty round-trips the nested
// related-parties delete on the holder-in-path route.
func TestInstrumentsFacade_DeleteRelatedParty(t *testing.T) {
	const (
		instrumentID   = "55555555-5555-5555-5555-555555555555"
		relatedPartyID = "66666666-6666-6666-6666-666666666666"
	)
	var m, p string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m, p = r.Method, r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	err := newTestInstrumentsFacade(t, srv).DeleteRelatedParty(context.Background(),
		instrumentsFacadeOrgID, instrumentsFacadeHolderID, instrumentID, relatedPartyID)
	if err != nil {
		t.Fatalf("DeleteRelatedParty: %v", err)
	}
	want := instrumentsHolderBase() + "/" + instrumentID + "/related-parties/" + relatedPartyID
	if m != http.MethodDelete || p != want {
		t.Fatalf("delete related-party req = %s %s, want DELETE %s", m, p, want)
	}
}

// TestInstrumentsFacade_ListAccountsByHolderRefusesUnsendableOpts pins the
// refusal on the opts fields the holder-accounts route cannot express.
//
// The method takes AccountsListOpts because it answers with models.Account, but
// only Limit, Page and SortDirection have a wire slot
// (contas-por-holder-recusa-filtros-nao-declarados). Every other field used to
// be accepted and dropped, so a caller setting Filters.Status="ACTIVE" got the
// unnarrowed page with a nil error and read it as the narrowed one. The
// assertion is that NOTHING WAS SENT: an error alone would also come back from
// a server that rejected the request.
func TestInstrumentsFacade_ListAccountsByHolderRefusesUnsendableOpts(t *testing.T) {
	refused := []struct {
		name  string
		opts  models.AccountsListOpts
		named string
	}{
		{"a start date", models.AccountsListOpts{PageListOpts: models.PageListOpts{StartDate: "2026-01-01"}}, "StartDate"},
		{"an end date", models.AccountsListOpts{PageListOpts: models.PageListOpts{EndDate: "2026-01-31"}}, "EndDate"},
		{"a status filter", models.AccountsListOpts{Filters: models.AccountsFilters{Status: "ACTIVE"}}, "Filters.Status"},
		{"an alias filter", models.AccountsListOpts{Filters: models.AccountsFilters{Alias: "@checking"}}, "Filters.Alias"},
		{"a boolean filter", models.AccountsListOpts{Filters: models.AccountsFilters{Blocked: true}}, "Filters.Blocked"},
	}

	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			var requests int

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests++

				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"items":[],"limit":10}`))
			}))
			defer srv.Close()

			_, err := newTestInstrumentsFacade(t, srv).ListAccountsByHolder(context.Background(),
				instrumentsFacadeOrgID, instrumentsFacadeLedgerID, instrumentsFacadeHolderID, tt.opts)
			if err == nil {
				t.Fatalf("%s must be refused rather than dropped", tt.named)
			}

			if !sdkerrors.IsValidationError(err) {
				t.Fatalf("err = %v, want a validation error the caller can act on", err)
			}

			if !strings.Contains(err.Error(), tt.named) {
				t.Fatalf("err = %v, want the refusal to name %s", err, tt.named)
			}

			if requests != 0 {
				t.Fatalf("issued %d requests; an unsendable filter must be refused before the wire", requests)
			}
		})
	}

	// The fields that DO reach the wire are still accepted, so the refusal did not
	// become a blanket rejection of opts.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"limit":5}`))
	}))
	defer srv.Close()

	if _, err := newTestInstrumentsFacade(t, srv).ListAccountsByHolder(context.Background(),
		instrumentsFacadeOrgID, instrumentsFacadeLedgerID, instrumentsFacadeHolderID,
		models.AccountsListOpts{PageListOpts: models.PageListOpts{Limit: 5, SortDirection: models.SortDescending}}); err != nil {
		t.Fatalf("Limit and SortDirection have wire slots and must be accepted: %v", err)
	}
}

// TestInstrumentsFacade_ListAccountsByHolderSendsPage pins Page on the
// holder-accounts route, which the server paginates by page number:
//   - contas-por-holder-list-envia-page: Page 2 is accepted (no validation
//     error) and sent as page=2 through the generated slot, next to ledger_id;
//   - list-sem-campos-novos-preserva-a-query: with Page unset the query is
//     exactly the one sent before, with no page key.
func TestInstrumentsFacade_ListAccountsByHolderSendsPage(t *testing.T) {
	var q url.Values

	srv := queryCapturingServer(t, &q, `{"items":[{"id":"77777777-7777-7777-7777-777777777777","name":"Checking","assetCode":"USD"}],"limit":2,"page":2}`)
	facade := newTestInstrumentsFacade(t, srv)

	t.Run("contas-por-holder-list-envia-page", func(t *testing.T) {
		page, err := facade.ListAccountsByHolder(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeLedgerID, instrumentsFacadeHolderID,
			models.AccountsListOpts{PageListOpts: models.PageListOpts{Limit: 2, Page: 2}})
		if err != nil {
			t.Fatalf("ListAccountsByHolder with Page 2: %v", err)
		}

		assertExactQuery(t, q, map[string]string{"ledger_id": instrumentsFacadeLedgerID, "limit": "2", "page": "2"})

		if len(page.Items) != 1 || page.Pagination.Page != 2 {
			t.Fatalf("decoded page = %+v (pagination %+v)", page.Items, page.Pagination)
		}
	})

	t.Run("list-sem-campos-novos-preserva-a-query", func(t *testing.T) {
		if _, err := facade.ListAccountsByHolder(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeLedgerID, instrumentsFacadeHolderID,
			models.AccountsListOpts{PageListOpts: models.PageListOpts{Limit: 2, SortDirection: models.SortDescending}}); err != nil {
			t.Fatalf("ListAccountsByHolder: %v", err)
		}

		assertExactQuery(t, q, map[string]string{"ledger_id": instrumentsFacadeLedgerID, "limit": "2", "sort_order": "desc"})
	})
}

// Three accounts of one holder split into pages of two, the way the server
// answers the holder-accounts route: by page number, with no next_cursor and no
// total.
const (
	holderAccountsPage1 = `[{"id":"77777777-7777-7777-7777-777777777777","name":"Checking","assetCode":"USD"},` +
		`{"id":"88888888-8888-8888-8888-888888888888","name":"Savings","assetCode":"USD"}]`
	holderAccountsPage2 = `[{"id":"99999999-9999-9999-9999-999999999990","name":"Payroll","assetCode":"USD"}]`
)

// holderAccountsPath is the holder-in-path accounts endpoint.
func holderAccountsPath() string {
	return "/v2/organizations/" + instrumentsFacadeOrgID + "/holders/" + instrumentsFacadeHolderID + "/accounts"
}

// TestInstrumentsFacade_ListAccountsByHolder is
// contas-por-holder-all-entrega-todas-as-paginas: ListAccountsByHolderAll
// against a fake server that paginates by page number, as the real one does,
// returns the three accounts in exactly two requests (page=1, page=2) on the
// holder-in-path route.
//
// It also pins ledger_id onto the wire. The server treats the parameter as
// OPTIONAL — it narrows an otherwise org-wide listing — so a request that omits
// it succeeds and answers with every account the holder owns across every ledger.
// A silently widened result set is exactly what a caller cannot detect, so the
// assertions refuse any request that left without it, or with it twice.
func TestInstrumentsFacade_ListAccountsByHolder(t *testing.T) {
	var (
		paths   []string
		queries []url.Values
	)

	pages := pageNumberHandler(t, &queries, holderAccountsPage1, holderAccountsPage2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		pages.ServeHTTP(w, r)
	}))
	defer srv.Close()

	facade := newTestInstrumentsFacade(t, srv)

	opts := models.AccountsListOpts{PageListOpts: models.PageListOpts{Limit: 2, SortDirection: models.SortDescending}}
	before := opts

	all, err := CollectAll(facade.ListAccountsByHolderAll(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeLedgerID, instrumentsFacadeHolderID, opts))
	if err != nil {
		t.Fatalf("CollectAll: %v", err)
	}

	if !reflect.DeepEqual(opts, before) {
		t.Fatalf("caller opts mutated by the iterator: %+v, want %+v", opts, before)
	}

	names := make([]string, 0, len(all))
	for _, a := range all {
		names = append(names, a.Name)
	}

	if strings.Join(names, ",") != "Checking,Savings,Payroll" {
		t.Fatalf("All names = %v, want [Checking Savings Payroll] in server order", names)
	}

	if len(queries) != 2 {
		t.Fatalf("requests = %d, want exactly 2 (queries %v)", len(queries), queries)
	}

	// EVERY request carries ledger_id exactly once: the narrowing is per-request,
	// so a later page without it silently widens to the whole organization, and a
	// duplicate would mean a second injection path grew back.
	for i, q := range queries {
		if lid := q["ledger_id"]; len(lid) != 1 || lid[0] != instrumentsFacadeLedgerID {
			t.Fatalf("request %d ledger_id = %v, want exactly [%q]", i+1, lid, instrumentsFacadeLedgerID)
		}

		assertExactQuery(t, q, map[string]string{
			"ledger_id": instrumentsFacadeLedgerID, "limit": "2", "sort_order": "desc", "page": strconv.Itoa(i + 1),
		})
	}

	for i, p := range paths {
		if p != holderAccountsPath() {
			t.Fatalf("request %d path = %q, want %q", i+1, p, holderAccountsPath())
		}
	}

	// An empty ledger is refused locally rather than sent: the server would accept
	// the unnarrowed request and answer with every ledger's accounts.
	if _, err := facade.ListAccountsByHolder(context.Background(), instrumentsFacadeOrgID, "", instrumentsFacadeHolderID, models.AccountsListOpts{}); err == nil {
		t.Fatal("ListAccountsByHolder with an empty ledger: want a validation error, got nil")
	}
}

// TestInstrumentsFacade_ListAccountsByHolderPagesStartsAtPage pins that the
// holder-accounts iterator starts at the caller's Page: with Page 2 the first
// request carries page=2. Page 2 of the fake server is full and page 3 is
// short, so the walk is exactly page=2, page=3.
func TestInstrumentsFacade_ListAccountsByHolderPagesStartsAtPage(t *testing.T) {
	srv, queries := pageNumberServer(t, holderAccountsPage1, holderAccountsPage1, holderAccountsPage2)

	var pages int
	for _, err := range newTestInstrumentsFacade(t, srv).ListAccountsByHolderPages(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeLedgerID, instrumentsFacadeHolderID,
		models.AccountsListOpts{PageListOpts: models.PageListOpts{Limit: 2, Page: 2}}) {
		if err != nil {
			t.Fatalf("Pages: %v", err)
		}

		pages++
	}

	if pages != 2 || len(*queries) != 2 {
		t.Fatalf("pages = %d, requests = %d, want 2 and 2 (page=2, then the short page=3)", pages, len(*queries))
	}

	for i, q := range *queries {
		assertExactQuery(t, q, map[string]string{"ledger_id": instrumentsFacadeLedgerID, "limit": "2", "page": strconv.Itoa(i + 2)})
	}
}

// TestInstrumentsFacade_ListAccountsByHolderRefusesNegativePage pins that
// opts.Validate runs on the holder-accounts route: Page -1 is a validation
// error and no request reaches the server.
func TestInstrumentsFacade_ListAccountsByHolderRefusesNegativePage(t *testing.T) {
	srv, queries := pageNumberServer(t, holderAccountsPage1)

	_, err := newTestInstrumentsFacade(t, srv).ListAccountsByHolder(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeLedgerID, instrumentsFacadeHolderID,
		models.AccountsListOpts{PageListOpts: models.PageListOpts{Page: -1}})
	if !sdkerrors.IsValidationError(err) {
		t.Fatalf("ListAccountsByHolder with Page -1: err = %v, want a validation error", err)
	}

	if len(*queries) != 0 {
		t.Fatalf("server requests = %d, want 0 (a negative page must not reach the wire)", len(*queries))
	}
}

// TestInstrumentsFacade_ListAccountsByHolderAllErrorOnSecondPage is
// erro-no-meio-da-iteracao-encerra on the holder-accounts iterator: page 1 is
// answered, page 2 fails. ListAccountsByHolderAll yields the page-1 accounts,
// then the error ListAccountsByHolder itself returns for that page, and stops
// without a third request.
func TestInstrumentsFacade_ListAccountsByHolderAllErrorOnSecondPage(t *testing.T) {
	var queries []url.Values

	pages := pageNumberHandler(t, &queries, holderAccountsPage1)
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

	facade := newTestInstrumentsFacade(t, srv)
	opts := models.AccountsListOpts{PageListOpts: models.PageListOpts{Limit: 2}}

	var (
		names   []string
		iterErr error
	)

	for a, err := range facade.ListAccountsByHolderAll(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeLedgerID, instrumentsFacadeHolderID, opts) {
		if err != nil {
			iterErr = err
			continue
		}

		names = append(names, a.Name)
	}

	if strings.Join(names, ",") != "Checking,Savings" {
		t.Fatalf("items before the error = %v, want [Checking Savings]", names)
	}

	if len(queries) != 2 {
		t.Fatalf("requests = %d, want exactly 2 (no request after the error)", len(queries))
	}

	opts.Page = 2

	_, listErr := facade.ListAccountsByHolder(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeLedgerID, instrumentsFacadeHolderID, opts)

	assertSameListError(t, iterErr, listErr)
}

// TestInstrumentsFacade_ListAccountsByHolderPagesContextCanceled is
// contexto-cancelado-encerra-sem-requisicao on the holder-accounts iterator: an
// already-cancelled context yields context.Canceled once and no request
// reaches the server.
func TestInstrumentsFacade_ListAccountsByHolderPagesContextCanceled(t *testing.T) {
	srv, queries := pageNumberServer(t, holderAccountsPage1, holderAccountsPage2)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var (
		iterations int
		yielded    error
	)

	for _, err := range newTestInstrumentsFacade(t, srv).ListAccountsByHolderPages(ctx, instrumentsFacadeOrgID, instrumentsFacadeLedgerID, instrumentsFacadeHolderID, models.AccountsListOpts{
		PageListOpts: models.PageListOpts{Limit: 2},
	}) {
		iterations++
		yielded = err
	}

	if iterations != 1 || !errors.Is(yielded, context.Canceled) {
		t.Fatalf("iterations = %d, yielded = %v, want exactly one context.Canceled", iterations, yielded)
	}

	if len(*queries) != 0 {
		t.Fatalf("server requests = %d, want 0 (cancelled ctx must short-circuit before the wire)", len(*queries))
	}
}

// TestInstrumentsFacade_Filters is instr-filtros-validos-preservados: the
// filters the instruments list honors keep reaching the wire unchanged — native
// param slots (limit, page, sort_order, document, include_deleted and the six
// banking details, regulatory and related party filters), the always-injected
// holder_id and the editor-injected cursor. type is never sent.
func TestInstrumentsFacade_Filters(t *testing.T) {
	srv, requests, lastQuery := countingListServer(t)

	_, err := newTestInstrumentsFacade(t, srv).List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, models.InstrumentsListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 7, SortDirection: models.SortAscending, Cursor: "c-7"},
		Page:           3,
		Filters: models.InstrumentFilters{
			Document:                            "DOC-1",
			IncludeDeleted:                      true,
			BankingDetailsAccount:               "111111",
			BankingDetailsBranch:                "0002",
			BankingDetailsIBAN:                  "BR1800360305000010009795493C1",
			RegulatoryFieldsParticipantDocument: "22222222000122",
			RelatedPartyDocument:                "91315026015",
			RelatedPartyRole:                    models.RelatedPartyRoleLegalRepresentative,
		},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	if n := requests.Load(); n != 1 {
		t.Fatalf("server saw %d requests, want 1", n)
	}

	q := lastQuery()
	if q.Has("type") {
		t.Fatalf("type reached the wire: %q (the ledger does not apply it)", q.Get("type"))
	}

	assertExactQuery(t, q, map[string]string{
		"holder_id":                              instrumentsFacadeHolderID,
		"limit":                                  "7",
		"page":                                   "3",
		"sort_order":                             "asc",
		"cursor":                                 "c-7",
		"document":                               "DOC-1",
		"include_deleted":                        "true",
		"banking_details_account":                "111111",
		"banking_details_branch":                 "0002",
		"banking_details_iban":                   "BR1800360305000010009795493C1",
		"regulatory_fields_participant_document": "22222222000122",
		"related_party_document":                 "91315026015",
		"related_party_role":                     "LEGAL_REPRESENTATIVE",
	})
}

// ignoredInstrumentTypeCases are the spellings of Filters.Type the refusal must
// catch, the whitespace-only one included.
var ignoredInstrumentTypeCases = []struct {
	name  string
	value string
}{
	{"type", "CHECKING"},
	{"whitespace-only type", "   "},
}

// TestInstrumentsFacade_ListRefusesTypeFilter proves List refuses Filters.Type
// with a validation error before any request leaves the SDK: the ledger ignores
// it, so it would add no narrowing.
func TestInstrumentsFacade_ListRefusesTypeFilter(t *testing.T) {
	for _, tc := range ignoredInstrumentTypeCases {
		t.Run(tc.name, func(t *testing.T) {
			srv, requests, _ := countingListServer(t)

			var opts models.InstrumentsListOpts
			opts.Filters.Type = tc.value //nolint:staticcheck // SA1019: this test proves the deprecated filter is refused locally.

			page, err := newTestInstrumentsFacade(t, srv).List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, opts)
			assertListRefused(t, page, err, requests, "Filters.Type")
		})
	}
}

// TestInstrumentsFacade_IteratorsRefuseTypeFilter proves ListPages and ListAll
// inherit the refusal from List: the first iteration yields the same error List
// returns, the iteration ends there, and no request is sent.
func TestInstrumentsFacade_IteratorsRefuseTypeFilter(t *testing.T) {
	opts := models.InstrumentsListOpts{
		Filters: models.InstrumentFilters{Type: "CHECKING"}, //nolint:staticcheck // SA1019: this test proves the deprecated filter is refused by the iterators.
	}

	srv, requests, _ := countingListServer(t)
	facade := newTestInstrumentsFacade(t, srv)

	_, listErr := facade.List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, opts)
	if listErr == nil {
		t.Fatal("List: want the refusal, got nil")
	}

	t.Run("ListPages", func(t *testing.T) {
		assertIteratorRefusedOnce(t, "ListPages",
			facade.ListPages(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, opts), listErr,
			func(page *models.ListResponse[models.Instrument]) bool { return page != nil })
	})

	t.Run("ListAll", func(t *testing.T) {
		assertIteratorRefusedOnce(t, "ListAll",
			facade.ListAll(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, opts), listErr, nil)
	})

	if n := requests.Load(); n != 0 {
		t.Fatalf("no request may leave the SDK on a refused filter, server saw %d", n)
	}
}

// TestInstrumentsFacade_ErrorDecodes asserts RFC 9457 decode with request-ID
// correlation and that a non-2xx surfaces as *errors.Error.
func TestInstrumentsFacade_ErrorDecodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-inst-422")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"code":"LEDGER-0009","title":"Invalid","status":422}`))
	}))
	defer srv.Close()

	_, err := newTestInstrumentsFacade(t, srv).Create(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID,
		validCreateInstrumentInput())
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "LEDGER-0009" || sdkErr.RequestID != "req-inst-422" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestInstrumentsFacade_WriteReplaySafe is the 401-replay guard: the write body
// must survive the auth round tripper's post-401 replay (rewindable
// *bytes.Reader).
func TestInstrumentsFacade_WriteReplaySafe(t *testing.T) {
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
		_, _ = w.Write([]byte(`{"id":"55555555-5555-5555-5555-555555555555","holderId":"` + instrumentsFacadeHolderID + `","type":"CHECKING"}`))
	}))
	defer srv.Close()

	_, err := newTestInstrumentsFacade(t, srv).Create(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID,
		validCreateInstrumentInput())
	if err != nil {
		t.Fatalf("Create with one 401 refresh: %v", err)
	}
	if attempts < 2 {
		t.Fatalf("attempts = %d, want >= 2", attempts)
	}
	if !strings.Contains(replayed, `"accountId":"`+instrumentsFacadeAccountID+`"`) {
		t.Fatalf("replayed body = %q, want full JSON", replayed)
	}
}

// TestInstrumentsFacade_ListPagesConsumerStops is
// consumidor-que-para-nao-gera-requisicao-extra on the org-scoped instruments
// list iterator: a consumer returning false after the first page stops the
// iterator immediately. The first page is full (as many items as the limit,
// with a page number), so a regression ignoring yield's return would leak a
// fetch of page 2 — asserted absent by counting server requests.
func TestInstrumentsFacade_ListPagesConsumerStops(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{"id":"33333333-3333-3333-3333-333333333333","holderId":"` + instrumentsFacadeHolderID + `","type":"CHECKING"}],"limit":1,"page":1}`))
	}))
	defer srv.Close()

	var pages int
	for page, err := range newTestInstrumentsFacade(t, srv).ListPages(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, models.InstrumentsListOpts{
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

// TestInstrumentsFacade_ListAccountsByHolderPagesConsumerStops is
// consumidor-que-para-nao-gera-requisicao-extra on the holder-accounts
// iterator: the first page is full, so a regression ignoring yield's return
// would fetch page 2; a consumer returning false after the first page must
// leave exactly one request.
func TestInstrumentsFacade_ListAccountsByHolderPagesConsumerStops(t *testing.T) {
	srv, queries := pageNumberServer(t, holderAccountsPage1, holderAccountsPage2)

	var pages int
	for page, err := range newTestInstrumentsFacade(t, srv).ListAccountsByHolderPages(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeLedgerID, instrumentsFacadeHolderID, models.AccountsListOpts{
		PageListOpts: models.PageListOpts{Limit: 2},
	}) {
		if err != nil {
			t.Fatalf("unexpected err on first page: %v", err)
		}
		if page == nil || len(page.Items) != 2 {
			t.Fatalf("first page = %+v", page)
		}
		pages++
		break // yield false -> iterator must return without fetching page 2
	}

	if pages != 1 {
		t.Fatalf("consumed pages = %d, want 1", pages)
	}
	if len(*queries) != 1 {
		t.Fatalf("server requests = %d, want exactly 1 (consumer stop must not leak a second fetch)", len(*queries))
	}
}

// TestInstrumentsFacade_UpdateNullFieldThroughWire locks the end-to-end
// PATCH-null contract: WithNullField("regulatoryFields") must marshal through
// UpdateInstrumentInput.MarshalJSON and writeJSON as an explicit
// "regulatoryFields":null on the wire — the RFC 7396 field-clear signal. A
// regression dropping the field (omitempty) instead of emitting null would be
// caught here.
//
// The field under test used to be `document`, which the endpoint has no slot
// for: the clear could never have worked. Only regulatoryFields and
// relatedParties are clearable through NullFields; the model refuses to null
// bankingDetails or metadata.
func TestInstrumentsFacade_UpdateNullFieldThroughWire(t *testing.T) {
	const id = "55555555-5555-5555-5555-555555555555"
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)

		if reason, ok := rejectUnknownInstrumentUpdateFields(b); !ok {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"code":"LEDGER-0009","title":"` + reason + `","status":422}`))

			return
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"` + id + `","holderId":"` + instrumentsFacadeHolderID + `","type":"CHECKING"}`))
	}))
	defer srv.Close()

	_, err := newTestInstrumentsFacade(t, srv).Update(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, id,
		validUpdateInstrumentInput().WithNullField("regulatoryFields"))
	if err != nil {
		t.Fatalf("Update with null field: %v (body = %q)", err, body)
	}
	if !strings.Contains(body, `"regulatoryFields":null`) {
		t.Fatalf("body = %q, want explicit \"regulatoryFields\":null on the wire", body)
	}
}

func newTestInstrumentsFacade(t *testing.T, srv *httptest.Server) *instrumentsFacade {
	t.Helper()
	return newInstrumentsFacade(newTestLedgerClient(t, srv), true)
}

// TestInstrumentsFacade_ListNewFilters pins the six banking-details, regulatory
// and related-party filters on the wire: each one set reaches the query as
// written, next to holder_id, and nothing else is added.
func TestInstrumentsFacade_ListNewFilters(t *testing.T) {
	tests := []struct {
		name    string
		filters models.InstrumentFilters
		want    map[string]string
	}{
		{
			name:    "instr-filtro-banking-account",
			filters: models.InstrumentFilters{BankingDetailsAccount: "111111"},
			want:    map[string]string{"banking_details_account": "111111"},
		},
		{
			name:    "instr-filtro-banking-branch",
			filters: models.InstrumentFilters{BankingDetailsBranch: "0002"},
			want:    map[string]string{"banking_details_branch": "0002"},
		},
		{
			name:    "instr-filtro-banking-iban",
			filters: models.InstrumentFilters{BankingDetailsIBAN: "BR1800360305000010009795493C1"},
			want:    map[string]string{"banking_details_iban": "BR1800360305000010009795493C1"},
		},
		{
			name:    "instr-filtro-participant-document",
			filters: models.InstrumentFilters{RegulatoryFieldsParticipantDocument: "22222222000122"},
			want:    map[string]string{"regulatory_fields_participant_document": "22222222000122"},
		},
		{
			name:    "instr-filtro-related-party-document",
			filters: models.InstrumentFilters{RelatedPartyDocument: "91315026015"},
			want:    map[string]string{"related_party_document": "91315026015"},
		},
		{
			name:    "instr-filtro-role-valido",
			filters: models.InstrumentFilters{RelatedPartyRole: models.RelatedPartyRoleLegalRepresentative},
			want:    map[string]string{"related_party_role": "LEGAL_REPRESENTATIVE"},
		},
		{
			name: "instr-filtros-combinados",
			filters: models.InstrumentFilters{
				BankingDetailsAccount: "111111",
				RelatedPartyRole:      models.RelatedPartyRoleLegalRepresentative,
				Document:              "DOC-1",
			},
			want: map[string]string{
				"banking_details_account": "111111",
				"related_party_role":      "LEGAL_REPRESENTATIVE",
				"document":                "DOC-1",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var q url.Values

			srv := queryCapturingServer(t, &q, `{"items":[],"limit":10}`)

			if _, err := newTestInstrumentsFacade(t, srv).List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID,
				models.InstrumentsListOpts{Filters: tt.filters}); err != nil {
				t.Fatalf("List: %v", err)
			}

			want := map[string]string{"holder_id": instrumentsFacadeHolderID}
			for key, value := range tt.want {
				want[key] = value
			}

			assertExactQuery(t, q, want)
		})
	}
}

// TestInstrumentsFacade_ListWithoutNewFiltersUnchanged is
// instr-filtros-ausentes-preservado: with only the filters that existed before
// and are still honored (document, include_deleted), the query is exactly the
// one sent before the six new filters existed. Type, the third of those, is now
// refused (see TestInstrumentsFacade_ListRefusesTypeFilter).
func TestInstrumentsFacade_ListWithoutNewFiltersUnchanged(t *testing.T) {
	var q url.Values

	srv := queryCapturingServer(t, &q, `{"items":[],"limit":7}`)

	_, err := newTestInstrumentsFacade(t, srv).List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, models.InstrumentsListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 7, SortDirection: models.SortAscending},
		Filters:        models.InstrumentFilters{Document: "DOC-1", IncludeDeleted: true},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	assertExactQuery(t, q, map[string]string{
		"holder_id": instrumentsFacadeHolderID,
		"limit":     "7", "sort_order": "asc",
		"document": "DOC-1", "include_deleted": "true",
	})
}

// TestInstrumentsFacade_ListIteratorsKeepNewFilters is
// instr-filtros-iterador-mantem: both iterators send the same filter on every
// page, next to the page number the iterator advanced to.
func TestInstrumentsFacade_ListIteratorsKeepNewFilters(t *testing.T) {
	iterators := []struct {
		name string
		walk func(facade *instrumentsFacade, opts models.InstrumentsListOpts) error
	}{
		{
			name: "instr-filtros-iterador-mantem: pages",
			walk: func(facade *instrumentsFacade, opts models.InstrumentsListOpts) error {
				return drainSeq(facade.ListPages(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, opts))
			},
		},
		{
			name: "instr-filtros-iterador-mantem: items",
			walk: func(facade *instrumentsFacade, opts models.InstrumentsListOpts) error {
				return drainSeq(facade.ListAll(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, opts))
			},
		},
	}

	opts := models.InstrumentsListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 2},
		Filters:        models.InstrumentFilters{BankingDetailsAccount: "111111"},
	}

	for _, it := range iterators {
		t.Run(it.name, func(t *testing.T) {
			srv, queries := pageNumberServer(t, instrumentsPage1, instrumentsPage2)

			if err := it.walk(newTestInstrumentsFacade(t, srv), opts); err != nil {
				t.Fatalf("iterate: %v", err)
			}

			if len(*queries) != 2 {
				t.Fatalf("requests = %d, want 2 (queries %v)", len(*queries), *queries)
			}

			for i, q := range *queries {
				assertExactQuery(t, q, map[string]string{
					"holder_id": instrumentsFacadeHolderID, "limit": "2",
					"banking_details_account": "111111", "page": strconv.Itoa(i + 1),
				})
			}
		})
	}
}

// TestInstrumentsFacade_ListPagesContextCanceled is
// contexto-cancelado-encerra-sem-requisicao on the instruments iterator: an
// already-cancelled context yields context.Canceled once and no request
// reaches the server.
func TestInstrumentsFacade_ListPagesContextCanceled(t *testing.T) {
	srv, queries := pageNumberServer(t, instrumentsPage1, instrumentsPage2)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var (
		iterations int
		yielded    error
	)

	for _, err := range newTestInstrumentsFacade(t, srv).ListPages(ctx, instrumentsFacadeOrgID, instrumentsFacadeHolderID, models.InstrumentsListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 2},
	}) {
		iterations++
		yielded = err
	}

	if iterations != 1 || !errors.Is(yielded, context.Canceled) {
		t.Fatalf("iterations = %d, yielded = %v, want exactly one context.Canceled", iterations, yielded)
	}

	if len(*queries) != 0 {
		t.Fatalf("server requests = %d, want 0 (cancelled ctx must short-circuit before the wire)", len(*queries))
	}
}

// TestInstrumentsFacade_ListAllErrorOnSecondPage is
// erro-no-meio-da-iteracao-encerra on the instruments iterator: page 1 is
// answered, page 2 fails. ListAll yields the page-1 instruments, then the error
// List itself returns for that page, and stops without a third request.
func TestInstrumentsFacade_ListAllErrorOnSecondPage(t *testing.T) {
	var queries []url.Values

	pages := pageNumberHandler(t, &queries, instrumentsPage1)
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

	facade := newTestInstrumentsFacade(t, srv)
	opts := models.InstrumentsListOpts{CursorListOpts: models.CursorListOpts{Limit: 2}}

	var (
		types   []string
		iterErr error
	)

	for in, err := range facade.ListAll(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, opts) {
		if err != nil {
			iterErr = err
			continue
		}

		if in.Type == nil {
			t.Fatalf("instrument without type: %+v", in)
		}

		types = append(types, *in.Type)
	}

	if strings.Join(types, ",") != "CHECKING,SAVINGS" {
		t.Fatalf("items before the error = %v, want [CHECKING SAVINGS]", types)
	}

	if len(queries) != 2 {
		t.Fatalf("requests = %d, want exactly 2 (no request after the error)", len(queries))
	}

	opts.Page = 2

	_, listErr := facade.List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, opts)

	assertSameListError(t, iterErr, listErr)
}

// TestInstrumentsFacade_ListRefusesUnknownRelatedPartyRole proves a role
// outside the three known ones, including a lowercase spelling of a known one,
// is refused locally as a validation error before any request leaves.
func TestInstrumentsFacade_ListRefusesUnknownRelatedPartyRole(t *testing.T) {
	tests := []struct {
		name string
		role string
	}{
		{"instr-filtro-role-desconhecido-recusado", "BOGUS"},
		{"instr-filtro-role-minusculo-recusado", "legal_representative"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				t.Error("server must not be hit on an unknown related-party role")
				w.WriteHeader(http.StatusOK)
			}))
			defer srv.Close()

			_, err := newTestInstrumentsFacade(t, srv).List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID,
				models.InstrumentsListOpts{Filters: models.InstrumentFilters{RelatedPartyRole: tt.role}})
			if err == nil || !sdkerrors.IsValidationError(err) {
				t.Fatalf("List with role %q = %v, want a validation error", tt.role, err)
			}
		})
	}
}

// TestInstrumentsFacade_UpdateCustomFieldsAloneThroughWire pins the partial
// PATCH: one custom field changes with no other property in the body. A null
// for bankingDetails here would clear it on the server.
func TestInstrumentsFacade_UpdateCustomFieldsAloneThroughWire(t *testing.T) {
	const id = "66666666-6666-6666-6666-666666666666"

	var body string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)

		if reason, ok := rejectUnknownInstrumentUpdateFields(b); !ok {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"code":"LEDGER-0009","title":"` + reason + `","status":422}`))

			return
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"` + id + `","holderId":"` + instrumentsFacadeHolderID + `","type":"CHECKING"}`))
	}))
	defer srv.Close()

	_, err := newTestInstrumentsFacade(t, srv).Update(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, id,
		models.NewUpdateInstrumentInput().WithCustomFields(map[string]any{"channel": "app"}))
	if err != nil {
		t.Fatalf("Update: %v (body = %q)", err, body)
	}

	if body != `{"customFields":{"channel":"app"}}` {
		t.Fatalf("body = %q, want the custom field alone", body)
	}
}
