// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

const ledgersOrgID = "11111111-1111-1111-1111-111111111111"

// TestLedgersFacade_ListAndPaginate exercises the List/All trinaldo end-to-end
// over the generated client, chaining two org-scoped pages via next_cursor.
func TestLedgersFacade_ListAndPaginate(t *testing.T) {
	page1 := `{"items":[{"id":"44444444-4444-4444-4444-444444444444","name":"Ledger One"}],"limit":1,"next_cursor":"cursor-2"}`
	page2 := `{"items":[{"id":"55555555-5555-5555-5555-555555555555","name":"Ledger Two"}],"limit":1}`

	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if r.URL.Query().Get("page") == "2" {
			_, _ = w.Write([]byte(page2))
		} else {
			_, _ = w.Write([]byte(page1))
		}
	}))
	defer srv.Close()

	facade := newTestLedgersFacade(t, srv)

	first, err := facade.List(context.Background(), ledgersOrgID, models.LedgersListOpts{PageListOpts: models.PageListOpts{Limit: 1}})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if gotPath != "/v1/organizations/"+ledgersOrgID+"/ledgers" {
		t.Fatalf("path = %q, want org-scoped ledgers path", gotPath)
	}
	if len(first.Items) != 1 || first.Items[0].Name != "Ledger One" {
		t.Fatalf("List page 1 = %+v, want single Ledger One", first.Items)
	}
	if !first.Pagination.HasMore() {
		t.Fatalf("List page 1 must report HasMore via next_cursor")
	}

	all, err := CollectAll(facade.All(context.Background(), ledgersOrgID, models.LedgersListOpts{PageListOpts: models.PageListOpts{Limit: 1}}))
	if err != nil {
		t.Fatalf("CollectAll: %v", err)
	}
	if len(all) != 2 || all[0].Name != "Ledger One" || all[1].Name != "Ledger Two" {
		t.Fatalf("All = %+v, want [Ledger One, Ledger Two]", all)
	}
}

// TestLedgersFacade_CRUD round-trips Create/Get/Update/Delete over the generated
// client, asserting method, org-scoped path, and body, and normalizing into the
// public model without leaking generated types.
//
//nolint:revive // cognitive-complexity: five CRUD subtests, each with its own httptest server closure and assertions; the complexity is the subtest count, not branching logic. Matches the repo's per-test convention.
func TestLedgersFacade_CRUD(t *testing.T) {
	const id = "33333333-3333-3333-3333-333333333333"
	base := "/v1/organizations/" + ledgersOrgID + "/ledgers"

	t.Run("create", func(t *testing.T) {
		var m, p, ct, body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p, ct = r.Method, r.URL.Path, r.Header.Get("Content-Type")
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"` + id + `","name":"Treasury"}`))
		}))
		defer srv.Close()

		l, err := newTestLedgersFacade(t, srv).Create(context.Background(), ledgersOrgID, &models.CreateLedgerInput{Name: "Treasury"})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if m != http.MethodPost || p != base || ct != "application/json" {
			t.Fatalf("create req = %s %s (%s), want POST %s json", m, p, ct, base)
		}
		if !strings.Contains(body, `"name":"Treasury"`) {
			t.Fatalf("body = %q, want marshaled CreateLedgerInput", body)
		}
		if l.ID != id || l.Name != "Treasury" {
			t.Fatalf("Create returned %+v", l)
		}
	})

	t.Run("get", func(t *testing.T) {
		var m, p string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","name":"Treasury"}`))
		}))
		defer srv.Close()

		l, err := newTestLedgersFacade(t, srv).Get(context.Background(), ledgersOrgID, id)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if m != http.MethodGet || p != base+"/"+id {
			t.Fatalf("get req = %s %s, want GET %s/%s", m, p, base, id)
		}
		if l.ID != id {
			t.Fatalf("Get returned %+v", l)
		}
	})

	// Ledger body captured from a Midaz server that reports crossLedger, with
	// the ids and name swapped for this test's values and the balances retention
	// set to 30, so a dropped block cannot pass as the server's default 0.
	embedded := `{"id":"` + id + `","name":"Treasury","organizationId":"` + ledgersOrgID + `",` +
		`"status":{"code":"ACTIVE","description":null},` +
		`"createdAt":"2026-11-26T14:50:38.883178Z","updatedAt":"2026-11-26T14:50:38.943803Z","deletedAt":null,` +
		`"settings":{"accounting":{"validateAccountType":false,"validateRoutes":false,"requireHolder":false},` +
		`"tracer":{"mode":"off","failPosture":"closed","timeoutMs":250,"flow":"reserve"},` +
		`"overrides":{"allowFeeSkip":false,"allowTracerSkip":false,"allowHolderSkip":false},` +
		`"crossLedger":{"enabled":true},"balances":{"deletedRetentionDays":30}}}`

	embeddedGetters := []struct {
		name string
		get  func(t *testing.T, srv *httptest.Server) (*models.Ledger, error)
	}{
		{
			name: "v1",
			get: func(t *testing.T, srv *httptest.Server) (*models.Ledger, error) {
				t.Helper()

				return newTestLedgersFacade(t, srv).Get(context.Background(), ledgersOrgID, id)
			},
		},
		{
			name: "v2",
			get: func(t *testing.T, srv *httptest.Server) (*models.Ledger, error) {
				t.Helper()

				return newLedgersV2Facade(newTestLedgerClient(t, srv), true).Get(context.Background(), ledgersOrgID, id)
			},
		},
	}

	for _, g := range embeddedGetters {
		t.Run("get with embedded settings "+g.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(embedded))
			}))
			defer srv.Close()

			l, err := g.get(t, srv)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if l.Settings == nil {
				t.Fatalf("Get returned %+v, want embedded settings", l)
			}
			if l.Settings.CrossLedger == nil || !l.Settings.CrossLedger.Enabled {
				t.Fatalf("embedded crossLedger block = %+v, want enabled", l.Settings.CrossLedger)
			}
			if l.Settings.Balances == nil || l.Settings.Balances.DeletedRetentionDays != 30 {
				t.Fatalf("embedded balances block = %+v, want deletedRetentionDays 30", l.Settings.Balances)
			}
		})
	}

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

		l, err := newTestLedgersFacade(t, srv).Update(context.Background(), ledgersOrgID, id, &models.UpdateLedgerInput{Name: "Renamed"})
		if err != nil {
			t.Fatalf("Update: %v", err)
		}
		if m != http.MethodPatch || p != base+"/"+id {
			t.Fatalf("update req = %s %s, want PATCH %s/%s", m, p, base, id)
		}
		if !strings.Contains(body, `"name":"Renamed"`) {
			t.Fatalf("body = %q, want marshaled UpdateLedgerInput", body)
		}
		if l.Name != "Renamed" {
			t.Fatalf("Update returned %+v", l)
		}
	})

	t.Run("delete", func(t *testing.T) {
		var m, p string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()

		if err := newTestLedgersFacade(t, srv).Delete(context.Background(), ledgersOrgID, id); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if m != http.MethodDelete || p != base+"/"+id {
			t.Fatalf("delete req = %s %s, want DELETE %s/%s", m, p, base, id)
		}
	})
}

// TestLedgersFacade_ErrorDecodes asserts an RFC 9457 problem body decodes into
// *errors.Error with code, status, and request-ID, never leaking generated types.
func TestLedgersFacade_ErrorDecodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-led-503")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"code":"LEDGER-0178","title":"Service Unavailable","status":503}`))
	}))
	defer srv.Close()

	_, err := newTestLedgersFacade(t, srv).List(context.Background(), ledgersOrgID, models.LedgersListOpts{})
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "LEDGER-0178" || sdkErr.StatusCode != http.StatusServiceUnavailable || sdkErr.RequestID != "req-led-503" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestLedgersFacade_Filters guards the params/editor split: Name+Status map to
// generated query slots, IncludeDeleted is injected via a request editor
// (no param slot), and none clobber pagination.
func TestLedgersFacade_Filters(t *testing.T) {
	var q url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"limit":5}`))
	}))
	defer srv.Close()

	_, err := newTestLedgersFacade(t, srv).List(context.Background(), ledgersOrgID, models.LedgersListOpts{
		PageListOpts: models.PageListOpts{Limit: 5},
		Filters:      models.LedgersFilters{Name: "Treasury", Status: "ACTIVE", IncludeDeleted: true},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got := q.Get("name"); got != "Treasury" {
		t.Fatalf("name = %q, want Treasury", got)
	}
	if got := q.Get("status"); got != "ACTIVE" {
		t.Fatalf("status = %q, want ACTIVE", got)
	}
	if got := q.Get("include_deleted"); got != "true" {
		t.Fatalf("include_deleted = %q, want true (editor must inject it)", got)
	}
	if got := q.Get("limit"); got != "5" {
		t.Fatalf("limit = %q, want 5 (editor must preserve params)", got)
	}
}

// TestLedgersFacade_WriteReplaySafe is the money-path guard: after a 401 the
// auth round tripper must rewind and replay the JSON body (GetBody set by the
// concrete reader), so the replayed write is not empty.
func TestLedgersFacade_WriteReplaySafe(t *testing.T) {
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
		_, _ = w.Write([]byte(`{"id":"33333333-3333-3333-3333-333333333333","name":"Treasury"}`))
	}))
	defer srv.Close()

	_, err := newTestLedgersFacade(t, srv).Create(context.Background(), ledgersOrgID, &models.CreateLedgerInput{Name: "Treasury"})
	if err != nil {
		t.Fatalf("Create with one 401 refresh: %v", err)
	}
	if attempts < 2 {
		t.Fatalf("attempts = %d, want >= 2 (401 must trigger replay)", attempts)
	}
	if !strings.Contains(replayed, `"name":"Treasury"`) {
		t.Fatalf("replayed body = %q, want full JSON (non-rewindable body dropped it)", replayed)
	}
}

// TestLedgersFacade_Settings exercises the ledger settings surface end-to-end.
// GetSettings must expose every block the server reports (accounting including
// requireHolder, overrides, tracer, crossLedger, balances) on both /v1 and /v2;
// UpdateSettings must send the blocks the caller set on the PATCH body and
// normalize the response into the public model. A crossLedger-only or
// balances-only patch must go out as exactly that block on both /v1 and /v2,
// and an empty patch must not reach the server.
//
//nolint:revive // cognitive-complexity: multiple settings subtests, each with its own httptest server closure and assertions; the complexity is the subtest count, not branching logic. Matches the repo's per-test convention.
func TestLedgersFacade_Settings(t *testing.T) {
	const id = "33333333-3333-3333-3333-333333333333"
	path := "/v1/organizations/" + ledgersOrgID + "/ledgers/" + id + "/settings"

	full := `{"accounting":{"requireHolder":true,"validateAccountType":true,"validateRoutes":false},` +
		`"overrides":{"allowFeeSkip":true,"allowHolderSkip":false,"allowTracerSkip":true},` +
		`"tracer":{"failPosture":"strict","mode":"sync","timeoutMs":1500,"flow":"decide"},` +
		`"crossLedger":{"enabled":true},` +
		`"balances":{"deletedRetentionDays":30}}`

	facades := ledgerSettingsFacades(id)

	getters := []struct {
		name string
		path string
		get  func(t *testing.T, srv *httptest.Server) (*models.LedgerSettings, error)
	}{
		{
			name: "v1",
			path: path,
			get: func(t *testing.T, srv *httptest.Server) (*models.LedgerSettings, error) {
				t.Helper()

				return newTestLedgersFacade(t, srv).GetSettings(context.Background(), ledgersOrgID, id)
			},
		},
		{
			name: "v2",
			path: "/v2/organizations/" + ledgersOrgID + "/ledgers/" + id + "/settings",
			get: func(t *testing.T, srv *httptest.Server) (*models.LedgerSettings, error) {
				t.Helper()

				return newLedgersV2Facade(newTestLedgerClient(t, srv), true).GetSettings(context.Background(), ledgersOrgID, id)
			},
		},
	}

	for _, g := range getters {
		t.Run("get "+g.name, func(t *testing.T) {
			var m, p string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				m, p = r.Method, r.URL.Path
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(full))
			}))
			defer srv.Close()

			s, err := g.get(t, srv)
			if err != nil {
				t.Fatalf("GetSettings: %v", err)
			}
			if m != http.MethodGet || p != g.path {
				t.Fatalf("get req = %s %s, want GET %s", m, p, g.path)
			}
			if !s.Accounting.RequireHolder || !s.Accounting.ValidateAccountType || s.Accounting.ValidateRoutes {
				t.Fatalf("accounting block = %+v, want requireHolder+validateAccountType, not validateRoutes", s.Accounting)
			}
			if !s.Overrides.AllowFeeSkip || s.Overrides.AllowHolderSkip || !s.Overrides.AllowTracerSkip {
				t.Fatalf("overrides block = %+v, want fee+tracer skip, not holder skip", s.Overrides)
			}
			if s.Tracer.FailPosture != "strict" || s.Tracer.Mode != "sync" || s.Tracer.TimeoutMs != 1500 || s.Tracer.Flow != "decide" {
				t.Fatalf("tracer block = %+v, want strict/sync/1500/decide", s.Tracer)
			}
			if s.CrossLedger == nil || !s.CrossLedger.Enabled {
				t.Fatalf("crossLedger block = %+v, want enabled", s.CrossLedger)
			}
			if s.Balances == nil || s.Balances.DeletedRetentionDays != 30 {
				t.Fatalf("balances block = %+v, want deletedRetentionDays 30", s.Balances)
			}
		})
	}

	// A reported 0 must arrive as a present block, and a server older than
	// v4.5.0 that omits the key must leave the block nil, on both surfaces.
	withoutBalances := `{"accounting":{"requireHolder":true,"validateAccountType":true,"validateRoutes":false},` +
		`"overrides":{"allowFeeSkip":true,"allowHolderSkip":false,"allowTracerSkip":true},` +
		`"tracer":{"failPosture":"strict","mode":"sync","timeoutMs":1500},` +
		`"crossLedger":{"enabled":true}}`

	balancesReads := []struct {
		name string
		body string
		want *models.BalanceRetentionSettings
	}{
		{
			name: "zero retention reported",
			body: strings.TrimSuffix(withoutBalances, "}") + `,"balances":{"deletedRetentionDays":0}}`,
			want: &models.BalanceRetentionSettings{DeletedRetentionDays: 0},
		},
		{
			name: "balances absent",
			body: withoutBalances,
			want: nil,
		},
	}

	for _, g := range getters {
		for _, read := range balancesReads {
			t.Run("get "+read.name+" "+g.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(read.body))
				}))
				defer srv.Close()

				s, err := g.get(t, srv)
				if err != nil {
					t.Fatalf("GetSettings: %v", err)
				}
				if (s.Balances != nil) != (read.want != nil) {
					t.Fatalf("balances block = %+v, want %+v — nil only when the server did not report it", s.Balances, read.want)
				}
				if read.want != nil && s.Balances.DeletedRetentionDays != read.want.DeletedRetentionDays {
					t.Fatalf("balances.deletedRetentionDays = %d, want %d", s.Balances.DeletedRetentionDays, read.want.DeletedRetentionDays)
				}
				if !s.Accounting.RequireHolder || !s.Accounting.ValidateAccountType || s.Accounting.ValidateRoutes {
					t.Fatalf("accounting block = %+v, want requireHolder+validateAccountType, not validateRoutes", s.Accounting)
				}
				if !s.Overrides.AllowFeeSkip || s.Overrides.AllowHolderSkip || !s.Overrides.AllowTracerSkip {
					t.Fatalf("overrides block = %+v, want fee+tracer skip, not holder skip", s.Overrides)
				}
				if s.Tracer.FailPosture != "strict" || s.Tracer.Mode != "sync" || s.Tracer.TimeoutMs != 1500 {
					t.Fatalf("tracer block = %+v, want strict/sync/1500", s.Tracer)
				}
				if s.CrossLedger == nil || !s.CrossLedger.Enabled {
					t.Fatalf("crossLedger block = %+v, want enabled", s.CrossLedger)
				}
			})
		}
	}

	t.Run("update", func(t *testing.T) {
		var m, p, ct, body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p, ct = r.Method, r.URL.Path, r.Header.Get("Content-Type")
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(full))
		}))
		defer srv.Close()

		input := models.NewUpdateLedgerSettingsInput().
			WithRequireHolder(true).
			WithValidateAccountType(true).
			WithAllowFeeSkip(true).
			WithAllowTracerSkip(true).
			WithTracerMode("sync").
			WithTracerFailPosture("strict").
			WithTracerFlow("decide").
			WithTracerTimeoutMs(1500)

		s, err := newTestLedgersFacade(t, srv).UpdateSettings(context.Background(), ledgersOrgID, id, input)
		if err != nil {
			t.Fatalf("UpdateSettings: %v", err)
		}
		if m != http.MethodPatch || p != path || ct != "application/json" {
			t.Fatalf("update req = %s %s (%s), want PATCH %s json", m, p, ct, path)
		}
		if !strings.Contains(body, `"accounting"`) {
			t.Fatalf("body = %q, want accounting block", body)
		}
		if !strings.Contains(body, `"overrides"`) {
			t.Fatalf("body = %q, want overrides block", body)
		}
		if !strings.Contains(body, `"tracer":{"failPosture":"strict","mode":"sync","timeoutMs":1500,"flow":"decide"}`) {
			t.Fatalf("body = %q, want tracer block carrying flow", body)
		}
		if s.Tracer.Mode != "sync" || !s.Overrides.AllowFeeSkip {
			t.Fatalf("UpdateSettings returned %+v", s)
		}
	})

	for _, f := range facades {
		t.Run("update crossLedger only "+f.name, func(t *testing.T) {
			var m, p, ct, body string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				m, p, ct = r.Method, r.URL.Path, r.Header.Get("Content-Type")
				b, _ := io.ReadAll(r.Body)
				body = string(b)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(full))
			}))
			defer srv.Close()

			s, err := f.update(t, srv, models.NewUpdateLedgerSettingsInput().WithCrossLedgerEnabled(true))
			if err != nil {
				t.Fatalf("UpdateSettings: %v", err)
			}
			if m != http.MethodPatch || p != f.path || ct != "application/json" {
				t.Fatalf("update req = %s %s (%s), want PATCH %s json", m, p, ct, f.path)
			}
			if body != `{"crossLedger":{"enabled":true}}` {
				t.Fatalf("body = %q, want exactly the crossLedger block", body)
			}
			if s.CrossLedger == nil || !s.CrossLedger.Enabled {
				t.Fatalf("UpdateSettings crossLedger = %+v, want enabled", s.CrossLedger)
			}
		})

		t.Run("update balances only "+f.name, func(t *testing.T) {
			var m, p, ct, body string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				m, p, ct = r.Method, r.URL.Path, r.Header.Get("Content-Type")
				b, _ := io.ReadAll(r.Body)
				body = string(b)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(full))
			}))
			defer srv.Close()

			s, err := f.update(t, srv, models.NewUpdateLedgerSettingsInput().WithBalancesDeletedRetentionDays(30))
			if err != nil {
				t.Fatalf("UpdateSettings: %v", err)
			}
			if m != http.MethodPatch || p != f.path || ct != "application/json" {
				t.Fatalf("update req = %s %s (%s), want PATCH %s json", m, p, ct, f.path)
			}
			if body != `{"balances":{"deletedRetentionDays":30}}` {
				t.Fatalf("body = %q, want exactly the balances block", body)
			}
			if s.Balances == nil || s.Balances.DeletedRetentionDays != 30 {
				t.Fatalf("UpdateSettings balances = %+v, want deletedRetentionDays 30", s.Balances)
			}
			if s.CrossLedger == nil || !s.CrossLedger.Enabled || s.Tracer.Mode != "sync" || !s.Accounting.RequireHolder {
				t.Fatalf("UpdateSettings returned %+v, want the other blocks the server sent", s)
			}
		})

		t.Run("empty patch never reaches the server "+f.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				t.Error("server must not be hit on empty update payload")
				w.WriteHeader(http.StatusOK)
			}))
			defer srv.Close()

			s, err := f.update(t, srv, models.NewUpdateLedgerSettingsInput())
			if err == nil || !strings.Contains(err.Error(), "empty update payload not allowed") {
				t.Fatalf("UpdateSettings error = %v, want the empty update payload refusal", err)
			}
			if s != nil {
				t.Fatalf("UpdateSettings returned %+v, want nil", s)
			}
		})
	}
}

// TestLedgersFacade_UpdateSettingsServerRefusesCrossLedger covers a server that
// does not know the crossLedger block (older than v4.1.0). The SDK sends the
// field without checking the server version, so the refusal must reach the
// caller as an error carrying the server's status and code, with no settings.
func TestLedgersFacade_UpdateSettingsServerRefusesCrossLedger(t *testing.T) {
	const id = "33333333-3333-3333-3333-333333333333"

	// Refusal shape captured from a Midaz server for an unknown settings field;
	// the field name is adapted to crossLedger, since no pre-v4.1.0 server was
	// run to capture it verbatim.
	const refusal = `{"type":"https://errors.lerian.studio/v1/0147","title":"Unknown Settings Field","status":400,` +
		`"detail":"The settings contain an unknown field: 'crossLedger'. Only known settings fields are allowed.",` +
		`"code":"0147","entityType":"LedgerSettings"}`

	facades := ledgerSettingsFacades(id)

	for _, f := range facades {
		t.Run(f.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(refusal))
			}))
			defer srv.Close()

			s, err := f.update(t, srv, models.NewUpdateLedgerSettingsInput().WithCrossLedgerEnabled(true))
			if s != nil {
				t.Fatalf("UpdateSettings returned %+v, want nil on a refusal", s)
			}
			var sdkErr *sdkerrors.Error
			if !errors.As(err, &sdkErr) {
				t.Fatalf("error type = %T, want *errors.Error", err)
			}
			if sdkErr.APICode != "0147" || sdkErr.StatusCode != http.StatusBadRequest {
				t.Fatalf("decoded error = %+v, want status 400 and code 0147", sdkErr)
			}
			if !sdkerrors.IsValidationError(err) {
				t.Fatalf("IsValidationError = false, category = %q, want a validation error", sdkErr.Category)
			}
		})
	}
}

// TestLedgersFacade_UpdateSettingsServerRefusesBalances covers the two refusals
// of a balances retention patch: a value outside the range the server accepts
// (code 0176) and a server that does not know the balances block (older than
// v4.5.0, code 0147). The SDK sends the field without checking the range or the
// server version, so each refusal must reach the caller as an error carrying the
// server's status and code, with no settings.
//
//nolint:revive // cognitive-complexity: two refusal subtests per surface, each with its own httptest server closure and assertions; the complexity is the subtest count, not branching logic. Matches the repo's per-test convention.
func TestLedgersFacade_UpdateSettingsServerRefusesBalances(t *testing.T) {
	const id = "33333333-3333-3333-3333-333333333333"

	type refusal struct {
		contentType string
		body        string
	}

	// Out-of-range refusals captured verbatim from a local Midaz ledger (develop,
	// localhost:3002) for PATCH {"balances":{"deletedRetentionDays":3651}}. /v1
	// and /v2 answer with different shapes, so each surface is served its own.
	outOfRange := map[string]refusal{
		"v1": {
			contentType: "application/json",
			body: `{"title":"Invalid Settings Field Value","message":"The settings field 'balances.deletedRetentionDays' has an invalid value. ` +
				`Allowed values are: 0..3650 (whole days).","code":"0176"}`,
		},
		"v2": {
			contentType: "application/problem+json",
			body: `{"type":"https://errors.lerian.studio/v1/0176","title":"Invalid Settings Field Value","status":400,` +
				`"detail":"The settings field 'balances.deletedRetentionDays' has an invalid value. Allowed values are: 0..3650 (whole days).",` +
				`"code":"0176","entityType":"LedgerSettings"}`,
		},
	}

	// Refusal shape captured from a Midaz server for an unknown settings field;
	// the field name is adapted to balances, since no pre-v4.5.0 server was run
	// to capture it verbatim. The same adapted shape is deliberately served to
	// /v1 and /v2, as in the crossLedger refusal test.
	const unknownField = `{"type":"https://errors.lerian.studio/v1/0147","title":"Unknown Settings Field","status":400,` +
		`"detail":"The settings contain an unknown field: 'balances'. Only known settings fields are allowed.",` +
		`"code":"0147","entityType":"LedgerSettings"}`

	facades := ledgerSettingsFacades(id)

	for _, f := range facades {
		cases := []struct {
			name     string
			days     int64
			refusal  refusal
			wantCode string
			wantBody string
		}{
			{
				name:     "out of range",
				days:     3651,
				refusal:  outOfRange[f.name],
				wantCode: "0176",
				wantBody: `{"balances":{"deletedRetentionDays":3651}}`,
			},
			{
				name:     "server without the balances block",
				days:     30,
				refusal:  refusal{contentType: "application/problem+json", body: unknownField},
				wantCode: "0147",
				wantBody: `{"balances":{"deletedRetentionDays":30}}`,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name+" "+f.name, func(t *testing.T) {
				if tc.refusal.body == "" {
					t.Fatalf("no refusal body for surface %s", f.name)
				}

				var body string
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					b, _ := io.ReadAll(r.Body)
					body = string(b)
					w.Header().Set("Content-Type", tc.refusal.contentType)
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(tc.refusal.body))
				}))
				defer srv.Close()

				s, err := f.update(t, srv, models.NewUpdateLedgerSettingsInput().WithBalancesDeletedRetentionDays(tc.days))
				if s != nil {
					t.Fatalf("UpdateSettings returned %+v, want nil on a refusal", s)
				}
				if body != tc.wantBody {
					t.Fatalf("body = %q, want exactly %s", body, tc.wantBody)
				}
				var sdkErr *sdkerrors.Error
				if !errors.As(err, &sdkErr) {
					t.Fatalf("error type = %T, want *errors.Error", err)
				}
				if sdkErr.APICode != tc.wantCode || sdkErr.StatusCode != http.StatusBadRequest {
					t.Fatalf("decoded error = %+v, want status 400 and code %s", sdkErr, tc.wantCode)
				}
				if !sdkerrors.IsValidationError(err) {
					t.Fatalf("IsValidationError = false, category = %q, want a validation error", sdkErr.Category)
				}
			})
		}
	}
}

// ledgerSettingsFacade is one ledger settings update surface (/v1 or /v2): the
// settings path it must hit and a call that sends the given patch through it.
type ledgerSettingsFacade struct {
	name   string
	path   string
	update func(t *testing.T, srv *httptest.Server, input *models.UpdateLedgerSettingsInput) (*models.LedgerSettings, error)
}

// ledgerSettingsFacades returns the /v1 and /v2 settings update surfaces for
// ledger id, so a settings test can assert the same contract on both.
func ledgerSettingsFacades(id string) []ledgerSettingsFacade {
	return []ledgerSettingsFacade{
		{
			name: "v1",
			path: "/v1/organizations/" + ledgersOrgID + "/ledgers/" + id + "/settings",
			update: func(t *testing.T, srv *httptest.Server, input *models.UpdateLedgerSettingsInput) (*models.LedgerSettings, error) {
				t.Helper()

				return newTestLedgersFacade(t, srv).UpdateSettings(context.Background(), ledgersOrgID, id, input)
			},
		},
		{
			name: "v2",
			path: "/v2/organizations/" + ledgersOrgID + "/ledgers/" + id + "/settings",
			update: func(t *testing.T, srv *httptest.Server, input *models.UpdateLedgerSettingsInput) (*models.LedgerSettings, error) {
				t.Helper()

				return newLedgersV2Facade(newTestLedgerClient(t, srv), true).UpdateSettings(context.Background(), ledgersOrgID, id, input)
			},
		},
	}
}

// TestLedgersFacade_Count HEADs the org-scoped metrics/count endpoint and reads
// the total from X-Total-Count.
func TestLedgersFacade_Count(t *testing.T) {
	var gotMethod, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		w.Header().Set(HeaderTotalCount, "3")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	n, err := newTestLedgersFacade(t, srv).Count(context.Background(), ledgersOrgID)
	if err != nil {
		t.Fatalf("Count: %v", err)
	}
	if gotMethod != http.MethodHead {
		t.Fatalf("method = %s, want HEAD", gotMethod)
	}
	if want := "/v1/organizations/" + ledgersOrgID + "/ledgers/metrics/count"; gotPath != want {
		t.Fatalf("path = %q, want %q", gotPath, want)
	}
	if n != 3 {
		t.Fatalf("count = %d, want 3", n)
	}
}

// TestLedgersFacade_CountErrorEmptyBody proves the readCount error path maps a
// headers-only 403 (JSON content-type, empty body) to authorization, not
// internal.
func TestLedgersFacade_CountErrorEmptyBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	_, err := newTestLedgersFacade(t, srv).Count(context.Background(), ledgersOrgID)
	if err == nil {
		t.Fatal("expected error on 403 count")
	}
	if sdkerrors.IsInternalError(err) {
		t.Fatalf("403 empty-body count must not map to internal error, got: %v", err)
	}
	if !sdkerrors.IsAuthorizationError(err) {
		t.Fatalf("403 empty-body count must map to authorization error, got: %v", err)
	}
}

// TestLedgersFacade_CreateValidation proves Create runs input.Validate() before
// touching the wire: an empty input (missing name) must fail locally, so the
// server is never hit.
func TestLedgersFacade_CreateValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("server must not be hit on invalid input")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	if _, err := newTestLedgersFacade(t, srv).Create(context.Background(), ledgersOrgID, &models.CreateLedgerInput{}); err == nil {
		t.Fatal("expected validation error for empty input")
	}
}

func newTestLedgersFacade(t *testing.T, srv *httptest.Server) *ledgersFacade {
	t.Helper()
	return newLedgersFacade(newTestLedgerClient(t, srv), true)
}

// newTestLedgerClient builds a ledger plane client pointed at the test server
// with a static Bearer token. Shared by the Phase 2 facade tests.
func newTestLedgerClient(t *testing.T, srv *httptest.Server) *genledger.ClientWithResponses {
	t.Helper()

	planes, err := newPlaneClients(planeClientsConfig{
		// Ledger base is BARE: the spec carries the version in every path
		// ("/v1/organizations", "/v2/organizations"). Tracer keeps "/v1" because
		// its spec declares servers:[{url: "/v1"}] with unversioned paths.
		ledgerURL: srv.URL,
		tracerURL: srv.URL + "/v1",
		auth: authRoundTripperConfig{
			tokenProvider: func(context.Context) (string, error) { return "tok-1", nil },
		},
		httpClient:   srv.Client(),
		retryOptions: planeTestRetryOptions(),
	})
	if err != nil {
		t.Fatalf("newPlaneClients: %v", err)
	}

	return planes.Ledger
}
