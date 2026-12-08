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

// validUpdateInstrumentInput builds the minimum PATCH body the contract
// accepts. Both properties are required on the update too — that is the
// server's choice, mirrored rather than editorialised.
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
// writable), and metadata plus bankingDetails required on a PATCH.
func rejectUnknownInstrumentUpdateFields(body []byte) (string, bool) {
	return checkInstrumentBody(body,
		[]string{"bankingDetails", "metadata", "regulatoryFields", "relatedParties"},
		[]string{"bankingDetails", "metadata"})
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

	// The update contract is a DIFFERENT set: no identifiers, two required
	// properties, and clearing an optional one is legitimate.
	updateCases := []struct {
		name string
		body string
		want bool
	}{
		{"contract-shaped", `{"bankingDetails":{},"metadata":{}}`, true},
		{"clears an optional property", `{"bankingDetails":{},"metadata":{},"regulatoryFields":null}`, true},
		{"phantom document", `{"bankingDetails":{},"metadata":{},"document":"DOC-9"}`, false},
		{"identifiers are not writable", `{"bankingDetails":{},"metadata":{},"ledgerId":"l"}`, false},
		{"missing metadata", `{"bankingDetails":{}}`, false},
		{"missing bankingDetails", `{"metadata":{}}`, false},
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

// TestInstrumentsFacade_ListAndPaginate exercises cursor List/ListPages/ListAll
// over the generated org-scoped list endpoint: two cursor pages chained by
// echoing next_cursor, stopping on the terminal page's empty cursor. A
// HasMore()-based stop would loop forever on a full terminal page carrying no
// cursor. Every request must carry holder_id (the list is org-scoped and the
// holder is a query filter, not a path segment).
func TestInstrumentsFacade_ListAndPaginate(t *testing.T) {
	page1 := `{"items":[{"id":"33333333-3333-3333-3333-333333333333","holderId":"` + instrumentsFacadeHolderID + `","type":"CHECKING"}],"limit":1,"next_cursor":"c2"}`
	page2 := `{"items":[{"id":"44444444-4444-4444-4444-444444444444","holderId":"` + instrumentsFacadeHolderID + `","type":"SAVINGS"}],"limit":1}`

	var seenCursors, seenHolderIDs, seenPaths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenCursors = append(seenCursors, r.URL.Query().Get("cursor"))
		seenHolderIDs = append(seenHolderIDs, r.URL.Query().Get("holder_id"))
		seenPaths = append(seenPaths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("cursor") == "c2" {
			_, _ = w.Write([]byte(page2))
		} else {
			_, _ = w.Write([]byte(page1))
		}
	}))
	defer srv.Close()

	facade := newTestInstrumentsFacade(t, srv)

	all, err := CollectAll(facade.ListAll(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, models.InstrumentsListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1},
	}))
	if err != nil {
		t.Fatalf("CollectAll: %v", err)
	}
	if len(all) != 2 || all[0].Type == nil || *all[0].Type != "CHECKING" || all[1].Type == nil || *all[1].Type != "SAVINGS" {
		t.Fatalf("All = %+v", all)
	}
	if len(seenCursors) != 2 || seenCursors[0] != "" || seenCursors[1] != "c2" {
		t.Fatalf("cursor chain = %v, want ['' 'c2'] and exactly 2 requests", seenCursors)
	}
	for i, hid := range seenHolderIDs {
		if hid != instrumentsFacadeHolderID {
			t.Fatalf("request %d holder_id = %q, want %q", i, hid, instrumentsFacadeHolderID)
		}
	}
	for i, p := range seenPaths {
		if p != instrumentsListBase() {
			t.Fatalf("request %d path = %q, want %q (org-scoped list)", i, p, instrumentsListBase())
		}
	}
}

// TestInstrumentsFacade_ListSeedsCursorAndDates locks the two knobs the cursor
// migration restored. Before the migration InstrumentsListOpts embedded
// PageListOpts and the facade always seeded the cursor with "", so a
// caller-supplied cursor was ignored (no way to resume a mid-stream page) and
// StartDate/EndDate never reached the wire. Now opts.Cursor seeds the first
// request and start_date/end_date are injected as query params (the generated
// ListInstrumentsParams has no slot for any of the three). holder_id must still
// ride along on the same request.
func TestInstrumentsFacade_ListSeedsCursorRejectsDates(t *testing.T) {
	var q url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"limit":1}`))
	}))
	defer srv.Close()

	facade := newTestInstrumentsFacade(t, srv)

	// Cursor seeds the first request; no dates set, so Validate passes.
	_, err := facade.List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, models.InstrumentsListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1, Cursor: "seed-cursor"},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got := q.Get("cursor"); got != "seed-cursor" {
		t.Fatalf("cursor = %q, want seed-cursor (opts.Cursor must seed the first request)", got)
	}
	if got := q.Get("holder_id"); got != instrumentsFacadeHolderID {
		t.Fatalf("holder_id = %q, want %q (must ride along on the seeded request)", got, instrumentsFacadeHolderID)
	}
	if q.Has("start_date") || q.Has("end_date") {
		t.Fatalf("date params leaked to the wire: start_date=%q end_date=%q (instruments endpoint has no date slot)", q.Get("start_date"), q.Get("end_date"))
	}

	// A set date is rejected by Validate (NoDates) before any request.
	_, err = facade.List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, models.InstrumentsListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1, StartDate: "2026-01-01"},
	})
	if err == nil {
		t.Fatal("List with StartDate: want a validation error (date filtering unsupported), got nil")
	}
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
	// contract is additionalProperties: false over four properties, two of them
	// required even on a PATCH. The old permissive stub is what let the phantom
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
			t.Fatalf("body = %q, want exactly the two required properties", body)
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
// only Limit and SortDirection have a wire slot and the route advances by cursor
// rather than by Page. Every other field used to be accepted and dropped, so a
// caller setting Page=3 or Filters.Status="ACTIVE" got the unnarrowed first page
// with a nil error and read it as the narrowed one. The assertion is that
// NOTHING WAS SENT: an error alone would also come back from a server that
// rejected the request.
func TestInstrumentsFacade_ListAccountsByHolderRefusesUnsendableOpts(t *testing.T) {
	refused := []struct {
		name  string
		opts  models.AccountsListOpts
		named string
	}{
		{"a page number", models.AccountsListOpts{PageListOpts: models.PageListOpts{Page: 3}}, "Page"},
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

// TestInstrumentsFacade_ListAccountsByHolder exercises cursor pagination over the
// holder-in-path accounts endpoint, chaining next_cursor and stopping on the
// terminal empty cursor, returning models.Account.
//
// It also pins ledger_id onto the wire. The server treats the parameter as
// OPTIONAL — it narrows an otherwise org-wide listing — so a request that omits
// it succeeds and answers with every account the holder owns across every ledger.
// A silently widened result set is exactly what a caller cannot detect, so the
// stub records the parameter on every request instead of rejecting its absence,
// and the assertions below refuse a page that arrived without it.
func TestInstrumentsFacade_ListAccountsByHolder(t *testing.T) {
	acctID1 := "77777777-7777-7777-7777-777777777777"
	acctID2 := "88888888-8888-8888-8888-888888888888"
	page1 := `{"items":[{"id":"` + acctID1 + `","name":"Checking","assetCode":"USD"}],"limit":1,"next_cursor":"a2"}`
	page2 := `{"items":[{"id":"` + acctID2 + `","name":"Savings","assetCode":"USD"}],"limit":1}`

	var seenCursors, seenPaths []string

	var seenLedgerIDs [][]string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenCursors = append(seenCursors, r.URL.Query().Get("cursor"))
		seenPaths = append(seenPaths, r.URL.Path)
		seenLedgerIDs = append(seenLedgerIDs, r.URL.Query()["ledger_id"])

		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("cursor") == "a2" {
			_, _ = w.Write([]byte(page2))
		} else {
			_, _ = w.Write([]byte(page1))
		}
	}))
	defer srv.Close()

	facade := newTestInstrumentsFacade(t, srv)

	// First page directly.
	first, err := facade.ListAccountsByHolder(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeLedgerID, instrumentsFacadeHolderID, models.AccountsListOpts{
		PageListOpts: models.PageListOpts{Limit: 1},
	})
	if err != nil {
		t.Fatalf("ListAccountsByHolder: %v", err)
	}
	if len(first.Items) != 1 || first.Items[0].ID != acctID1 {
		t.Fatalf("first page = %+v", first.Items)
	}

	all, err := CollectAll(facade.ListAccountsByHolderAll(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeLedgerID, instrumentsFacadeHolderID, models.AccountsListOpts{
		PageListOpts: models.PageListOpts{Limit: 1},
	}))
	if err != nil {
		t.Fatalf("CollectAll: %v", err)
	}
	if len(all) != 2 || all[0].ID != acctID1 || all[1].ID != acctID2 {
		t.Fatalf("All = %+v", all)
	}
	wantPath := "/v2/organizations/" + instrumentsFacadeOrgID + "/holders/" + instrumentsFacadeHolderID + "/accounts"
	for i, p := range seenPaths {
		if p != wantPath {
			t.Fatalf("request %d path = %q, want %q", i, p, wantPath)
		}
	}
	// EVERY request carries it exactly once, including the ones the cursor loop
	// issues: the narrowing is per-request, so a later page without it silently
	// widens to the whole organization. Exactly once, because the parameter has a
	// single source now — the generated query slot — and a duplicate would mean a
	// second injection path grew back.
	for i, lid := range seenLedgerIDs {
		if len(lid) != 1 || lid[0] != instrumentsFacadeLedgerID {
			t.Fatalf("request %d ledger_id = %v, want exactly [%q] (every page must be narrowed to the ledger)", i, lid, instrumentsFacadeLedgerID)
		}
	}
	// seenCursors: [""] from the direct first call, then ["", "a2"] from ListAll.
	if seenCursors[len(seenCursors)-2] != "" || seenCursors[len(seenCursors)-1] != "a2" {
		t.Fatalf("ListAll cursor chain tail = %v, want ['' 'a2']", seenCursors)
	}

	// An empty ledger is refused locally rather than sent: the server would accept
	// the unnarrowed request and answer with every ledger's accounts.
	if _, err := facade.ListAccountsByHolder(context.Background(), instrumentsFacadeOrgID, "", instrumentsFacadeHolderID, models.AccountsListOpts{}); err == nil {
		t.Fatal("ListAccountsByHolder with an empty ledger: want a validation error, got nil")
	}
}

// TestInstrumentsFacade_Filters is instr-filtros-validos-preservados: the
// filters the instruments list honors keep reaching the wire unchanged — native
// param slots (limit, sort_order, document, include_deleted and the six banking
// details, regulatory and related party filters), the always-injected holder_id
// and the editor-injected cursor. type is never sent.
func TestInstrumentsFacade_Filters(t *testing.T) {
	srv, requests, lastQuery := countingListServer(t)

	_, err := newTestInstrumentsFacade(t, srv).List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, models.InstrumentsListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 7, SortDirection: models.SortAscending, Cursor: "c-7"},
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
// it and would answer with every instrument of the holder.
func TestInstrumentsFacade_ListRefusesTypeFilter(t *testing.T) {
	for _, tc := range ignoredInstrumentTypeCases {
		t.Run(tc.name, func(t *testing.T) {
			srv, requests, _ := countingListServer(t)

			var opts models.InstrumentsListOpts
			opts.Filters.Type = tc.value //nolint:staticcheck // SA1019: this test proves the deprecated filter is refused locally.

			page, err := newTestInstrumentsFacade(t, srv).List(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, opts)
			if err == nil {
				t.Fatal("a filter the ledger ignores must be refused, not sent and ignored")
			}

			if page != nil {
				t.Fatalf("a refused list must return no page, got %+v", page)
			}

			if !sdkerrors.IsValidationError(err) {
				t.Fatalf("want a validation error, got %v", err)
			}

			if !strings.Contains(err.Error(), "Filters.Type") {
				t.Fatalf("the refusal must name Filters.Type so the caller knows what to remove, got %v", err)
			}

			if n := requests.Load(); n != 0 {
				t.Fatalf("the request must not leave the SDK, server saw %d", n)
			}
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
		var iterations int

		for page, err := range facade.ListPages(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, opts) {
			iterations++

			if page != nil {
				t.Fatalf("ListPages yielded a page alongside the refusal: %+v", page)
			}

			if err == nil || err.Error() != listErr.Error() {
				t.Fatalf("ListPages error = %v, want the List error %v", err, listErr)
			}
		}

		if iterations != 1 {
			t.Fatalf("ListPages iterated %d times, want exactly 1 (the refusal ends the iteration)", iterations)
		}
	})

	t.Run("ListAll", func(t *testing.T) {
		var iterations int

		for _, err := range facade.ListAll(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeHolderID, opts) {
			iterations++

			if err == nil || err.Error() != listErr.Error() {
				t.Fatalf("ListAll error = %v, want the List error %v", err, listErr)
			}
		}

		if iterations != 1 {
			t.Fatalf("ListAll iterated %d times, want exactly 1 (the refusal ends the iteration)", iterations)
		}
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

// TestInstrumentsFacade_ListPagesConsumerStops covers the `if !yield(page,nil)
// { return }` branch (instruments_facade.go ~L111) on the org-scoped instruments
// list iterator: a consumer returning false after the first page stops the
// iterator immediately. The first page carries a next_cursor, so a regression
// ignoring yield's return would leak a second fetch — asserted absent by
// counting server requests.
func TestInstrumentsFacade_ListPagesConsumerStops(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{"id":"33333333-3333-3333-3333-333333333333","holderId":"` + instrumentsFacadeHolderID + `","type":"CHECKING"}],"limit":1,"next_cursor":"c2"}`))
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

// TestInstrumentsFacade_ListAccountsByHolderPagesConsumerStops covers the same
// `if !yield(page,nil) { return }` branch (instruments_facade.go ~L281) on the
// holder-in-path accounts iterator: a consumer returning false after the first
// page stops it before the second next_cursor-driven fetch.
func TestInstrumentsFacade_ListAccountsByHolderPagesConsumerStops(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{"id":"77777777-7777-7777-7777-777777777777","name":"Checking","assetCode":"USD"}],"limit":1,"next_cursor":"a2"}`))
	}))
	defer srv.Close()

	var pages int
	for page, err := range newTestInstrumentsFacade(t, srv).ListAccountsByHolderPages(context.Background(), instrumentsFacadeOrgID, instrumentsFacadeLedgerID, instrumentsFacadeHolderID, models.AccountsListOpts{
		PageListOpts: models.PageListOpts{Limit: 1},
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

// TestInstrumentsFacade_UpdateNullFieldThroughWire locks the end-to-end
// PATCH-null contract: WithNullField("regulatoryFields") must marshal through
// UpdateInstrumentInput.MarshalJSON and writeJSON as an explicit
// "regulatoryFields":null on the wire — the RFC 7396 field-clear signal. A
// regression dropping the field (omitempty) instead of emitting null would be
// caught here.
//
// The field under test used to be `document`, which the endpoint has no slot
// for: the clear could never have worked. Only the two OPTIONAL properties are
// clearable now — nulling a required one is refused by the model, which the
// strict stub below would otherwise 422.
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
// page, next to the cursor the previous page returned.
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
		CursorListOpts: models.CursorListOpts{Limit: 1},
		Filters:        models.InstrumentFilters{BankingDetailsAccount: "111111"},
	}

	for _, it := range iterators {
		t.Run(it.name, func(t *testing.T) {
			srv, queries := twoPageServer(t,
				`{"items":[{"id":"33333333-3333-3333-3333-333333333333","holderId":"`+instrumentsFacadeHolderID+`"}],"limit":1,"next_cursor":"c2"}`,
				`{"items":[{"id":"44444444-4444-4444-4444-444444444444","holderId":"`+instrumentsFacadeHolderID+`"}],"limit":1}`,
				"c2")

			if err := it.walk(newTestInstrumentsFacade(t, srv), opts); err != nil {
				t.Fatalf("iterate: %v", err)
			}

			assertEveryPageCarries(t, *queries, "banking_details_account", "111111", "c2")
		})
	}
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
