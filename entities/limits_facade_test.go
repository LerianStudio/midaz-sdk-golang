// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/gentracer"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/shopspring/decimal"
)

const (
	limitID       = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	moneyPrecise  = "100.333333333333333333" // 18 fractional digits — float64 canary
	limitScopeTxn = "PIX"
)

// limitJSON is a canonical server limit body: camelCase, limitId identity,
// maxAmount as a quoted decimal string.
func limitJSON(id, status, maxAmount string) string {
	return `{"limitId":"` + id + `","name":"daily-cap","limitType":"DAILY",` +
		`"maxAmount":"` + maxAmount + `","asset":"USD","status":"` + status + `",` +
		`"scopes":[{"transactionType":"` + limitScopeTxn + `"}],` +
		`"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"}`
}

func newCreateLimit() *models.CreateLimitInput {
	return models.NewCreateLimitInput("daily-cap", models.LimitTypeDaily,
		decimal.RequireFromString(moneyPrecise), "USD").
		WithScope(models.Scope{TransactionType: strPtr(limitScopeTxn)})
}

// TestLimitsFacade_Create201Money is the combined 201 + MONEY-PATH guard. The
// server returns 201 and the generated CreateLimitResp parser is status-exact, so
// the facade must gate on any 2xx rather than on one status; and the
// high-precision maxAmount must survive marshal → wire → decode with no loss.
func TestLimitsFacade_Create201Money(t *testing.T) {
	var method, path, reqBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		reqBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated) // 201, not 200
		_, _ = w.Write([]byte(limitJSON(limitID, "DRAFT", moneyPrecise)))
	}))
	defer srv.Close()

	lim, err := newTestLimitsFacade(t, srv).Create(context.Background(), newCreateLimit())
	if err != nil {
		t.Fatalf("Create @201: %v", err)
	}
	if method != http.MethodPost || path != "/v1/limits" {
		t.Fatalf("create req = %s %s, want POST /v1/limits", method, path)
	}
	// Marshal leg: the exact quoted string reached the wire.
	if !strings.Contains(reqBody, `"maxAmount":"`+moneyPrecise+`"`) {
		t.Fatalf("create body = %s, want maxAmount quoted string %q", reqBody, moneyPrecise)
	}
	// Decode leg: 201 decoded into a Limit with the money intact.
	if lim == nil || lim.ID != limitID {
		t.Fatalf("Create @201 returned %+v, want a decoded limit with ID %s", lim, limitID)
	}
	if !lim.MaxAmount.Equal(decimal.RequireFromString(moneyPrecise)) {
		t.Fatalf("MaxAmount = %s, want %s (money must round-trip with no loss)", lim.MaxAmount, moneyPrecise)
	}
}

// TestLimitsFacade_UpdateOmitsImmutable proves the PATCH omit-unset body reaches
// the server as PATCH and never carries the immutable limitType/asset keys.
func TestLimitsFacade_UpdateOmitsImmutable(t *testing.T) {
	var method, path, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(limitJSON(limitID, "DRAFT", "500")))
	}))
	defer srv.Close()

	_, err := newTestLimitsFacade(t, srv).Update(context.Background(), limitID,
		models.NewUpdateLimitInput().WithMaxAmount(decimal.RequireFromString("500")))
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if method != http.MethodPatch || path != "/v1/limits/"+limitID {
		t.Fatalf("update req = %s %s, want PATCH /v1/limits/%s", method, path, limitID)
	}
	if strings.Contains(body, "limitType") || strings.Contains(body, "asset") {
		t.Fatalf("update body = %q, must NOT contain immutable limitType/asset", body)
	}
	if !strings.Contains(body, `"maxAmount"`) {
		t.Fatalf("update body = %q, want the set maxAmount field", body)
	}
}

// TestLimitsFacade_ListFlatEnvelope is the load-bearing envelope red. The tracer
// serializes lists as the FLAT {limits:[...],nextCursor} envelope, not
// {items,pagination}. A straight json.Unmarshal into models.ListResponse[Limit]
// reads Items from the "items" key only and yields EMPTY Items.
func TestLimitsFacade_ListFlatEnvelope(t *testing.T) {
	body := `{"limits":[` + limitJSON(limitID, "ACTIVE", "100") + `],"hasMore":false,"nextCursor":""}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	page, err := newTestLimitsFacade(t, srv).List(context.Background(), models.LimitsListOpts{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("List Items = %d, want 1 (flat {limits:[...]} envelope must map to Items)", len(page.Items))
	}
	if page.Items[0].ID != limitID || page.Items[0].Status != "ACTIVE" {
		t.Fatalf("List Items[0] = %+v", page.Items[0])
	}
}

// TestLimitsFacade_PagesCursorStop chains two cursor pages and stops on an empty
// nextCursor, asserting the cursor advances and exactly two requests are made.
func TestLimitsFacade_PagesCursorStop(t *testing.T) {
	page1 := `{"limits":[` + limitJSON("11111111-1111-1111-1111-111111111111", "ACTIVE", "100") + `],"hasMore":true,"nextCursor":"c2"}`
	page2 := `{"limits":[` + limitJSON("22222222-2222-2222-2222-222222222222", "ACTIVE", "200") + `],"hasMore":false,"nextCursor":""}`

	var cursors []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cursors = append(cursors, r.URL.Query().Get("cursor"))
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("cursor") == "c2" {
			_, _ = w.Write([]byte(page2))
		} else {
			_, _ = w.Write([]byte(page1))
		}
	}))
	defer srv.Close()

	all, err := CollectAll(newTestLimitsFacade(t, srv).ListAll(context.Background(), models.LimitsListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1},
	}))
	if err != nil {
		t.Fatalf("CollectAll: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("collected %d limits, want 2", len(all))
	}
	if len(cursors) != 2 || cursors[0] != "" || cursors[1] != "c2" {
		t.Fatalf("cursor chain = %v, want ['' 'c2'] and exactly 2 requests", cursors)
	}
}

// TestLimitsFacade_PagesCtxCancel proves a cancelled context terminates iteration
// with the context error before any request.
func TestLimitsFacade_PagesCtxCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"limits":[],"nextCursor":""}`))
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := CollectAll(newTestLimitsFacade(t, srv).ListAll(ctx, models.LimitsListOpts{}))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// TestLimitsFacade_Delete204 proves delete succeeds on a 204 no-body response
// with nothing to decode.
func TestLimitsFacade_Delete204(t *testing.T) {
	var method, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	if err := newTestLimitsFacade(t, srv).Delete(context.Background(), limitID); err != nil {
		t.Fatalf("Delete @204: %v", err)
	}
	if method != http.MethodDelete || path != "/v1/limits/"+limitID {
		t.Fatalf("delete req = %s %s, want DELETE /v1/limits/%s", method, path, limitID)
	}
}

// TestLimitsFacade_Lifecycle proves each body-less state transition POSTs the
// right path and decodes the 200 limit body.
func TestLimitsFacade_Lifecycle(t *testing.T) {
	tests := []struct {
		name     string
		call     func(f *limitsFacade) (*models.Limit, error)
		wantPath string
		status   string
	}{
		{"activate", func(f *limitsFacade) (*models.Limit, error) { return f.Activate(context.Background(), limitID) }, "/v1/limits/" + limitID + "/activate", "ACTIVE"},
		{"deactivate", func(f *limitsFacade) (*models.Limit, error) { return f.Deactivate(context.Background(), limitID) }, "/v1/limits/" + limitID + "/deactivate", "INACTIVE"},
		{"draft", func(f *limitsFacade) (*models.Limit, error) { return f.Draft(context.Background(), limitID) }, "/v1/limits/" + limitID + "/draft", "DRAFT"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var method, path string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				method, path = r.Method, r.URL.Path
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(limitJSON(limitID, tt.status, "100")))
			}))
			defer srv.Close()

			lim, err := tt.call(newTestLimitsFacade(t, srv))
			if err != nil {
				t.Fatalf("%s: %v", tt.name, err)
			}
			if method != http.MethodPost || path != tt.wantPath {
				t.Fatalf("%s req = %s %s, want POST %s", tt.name, method, path, tt.wantPath)
			}
			if lim == nil || lim.Status != tt.status {
				t.Fatalf("%s returned %+v, want status %s", tt.name, lim, tt.status)
			}
		})
	}
}

// TestLimitsFacade_GetUsage proves the usage snapshot decodes with decimal money
// fields and a float display ratio.
func TestLimitsFacade_GetUsage(t *testing.T) {
	var method, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"limitId":"` + limitID + `","currentUsage":"` + moneyPrecise + `",` +
			`"limitAmount":"200.5","utilizationPercent":50.04,"nearLimit":true}`))
	}))
	defer srv.Close()

	snap, err := newTestLimitsFacade(t, srv).GetUsage(context.Background(), limitID)
	if err != nil {
		t.Fatalf("GetUsage: %v", err)
	}
	if method != http.MethodGet || path != "/v1/limits/"+limitID+"/usage" {
		t.Fatalf("usage req = %s %s, want GET /v1/limits/%s/usage", method, path, limitID)
	}
	if !snap.CurrentUsage.Equal(decimal.RequireFromString(moneyPrecise)) {
		t.Fatalf("CurrentUsage = %s, want %s (decimal money)", snap.CurrentUsage, moneyPrecise)
	}
	if snap.UtilizationPercent != 50.04 || !snap.NearLimit {
		t.Fatalf("snapshot = %+v", snap)
	}
}

// TestLimitsFacade_GetAccountUsage proves the account id rides as ?accountId=, an
// empty one is refused before the wire, and receivedFunds decodes inside a block
// (amounts) and outside it (empty block key, zero amounts).
func TestLimitsFacade_GetAccountUsage(t *testing.T) {
	const accountID = "cccccccc-cccc-cccc-cccc-cccccccccccc"

	var calls int
	var path, query string
	body := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		path, query = r.URL.Path, r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	f := newTestLimitsFacade(t, srv)
	head := `{"limitId":"` + limitID + `","currentUsage":"0","limitAmount":"0","utilizationPercent":0,"nearLimit":false,"receivedFunds":`

	body = head + `{"blockKey":"2027-03-05T20:00","openingBalance":"3000.00","credited":"10000.00","paid":"9000.00","paidToRegistered":"0.00","used":"6000.00"}}`
	snap, err := f.GetAccountUsage(context.Background(), limitID, accountID)
	if err != nil {
		t.Fatalf("GetAccountUsage: %v", err)
	}
	if path != "/v1/limits/"+limitID+"/usage" || query != "accountId="+accountID {
		t.Fatalf("req = %s ?%s, want usage path with accountId", path, query)
	}
	rf := snap.ReceivedFunds
	if rf == nil || rf.BlockKey != "2027-03-05T20:00" || !rf.Used.Equal(decimal.RequireFromString("6000")) || !rf.Credited.Equal(decimal.RequireFromString("10000")) {
		t.Fatalf("receivedFunds inside the block = %+v", rf)
	}

	body = head + `{"blockKey":"","openingBalance":"0","credited":"0","paid":"0","paidToRegistered":"0","used":"0"}}`
	snap, err = f.GetAccountUsage(context.Background(), limitID, accountID)
	if err != nil {
		t.Fatalf("GetAccountUsage outside the block: %v", err)
	}
	if rf = snap.ReceivedFunds; rf == nil || rf.BlockKey != "" || !rf.Used.IsZero() {
		t.Fatalf("receivedFunds outside the block = %+v", rf)
	}

	before := calls
	if _, err := f.GetAccountUsage(context.Background(), limitID, ""); err == nil || calls != before {
		t.Fatalf("empty accountID: err = %v, wire calls = %d, want an error and no call", err, calls-before)
	}
}

// TestLimitsFacade_Error maps a non-2xx problem+json into *errors.Error with the
// server request-ID threaded through.
func TestLimitsFacade_Error(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-limit-422")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"code":"TRACER-0042","title":"Invalid","status":422}`))
	}))
	defer srv.Close()

	_, err := newTestLimitsFacade(t, srv).Get(context.Background(), limitID)
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "TRACER-0042" || sdkErr.RequestID != "req-limit-422" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestLimitsFacade_ListError maps a non-2xx problem+json from the LIST endpoint
// into *errors.Error with the APICode and server request-ID extracted. This
// exercises List's own DecodeProblemJSON branch — distinct from the decodeOne
// path Get uses in TestLimitsFacade_Error.
func TestLimitsFacade_ListError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-limit-list-422")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"code":"TRACER-0044","title":"Invalid","status":422}`))
	}))
	defer srv.Close()

	_, err := newTestLimitsFacade(t, srv).List(context.Background(), models.LimitsListOpts{})
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "TRACER-0044" || sdkErr.RequestID != "req-limit-list-422" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestLimitsFacade_ListMalformedBody proves a 200 whose body is not valid JSON
// for the flat {limits:[...]} envelope surfaces as a typed response-decode error
// rather than an empty page or a panic.
//
// The class is a RESPONSE DECODE error, not an internal one: the server
// answered and the SDK could not read the answer, which is a different fact
// from "the SDK is broken" and is what a caller needs in order to decide
// whether to reconcile.
func TestLimitsFacade_ListMalformedBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"limits": not-valid-json`))
	}))
	defer srv.Close()

	_, err := newTestLimitsFacade(t, srv).List(context.Background(), models.LimitsListOpts{})
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.Code != sdkerrors.CodeResponseDecode {
		t.Fatalf("error code = %q, want %q (malformed body must be a response-decode error)", sdkErr.Code, sdkerrors.CodeResponseDecode)
	}
}

// TestLimitsFacade_ValidateBeforeWire proves bad input is rejected before any
// round trip (no server contact).
func TestLimitsFacade_ValidateBeforeWire(t *testing.T) {
	var hit bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hit = true
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	f := newTestLimitsFacade(t, srv)

	// Missing scopes (limits require 1-100).
	if _, err := f.Create(context.Background(),
		models.NewCreateLimitInput("cap", models.LimitTypeDaily, decimal.RequireFromString("100"), "USD")); err == nil {
		t.Fatalf("missing scopes should be rejected before the wire")
	}
	// Zero max amount.
	if _, err := f.Create(context.Background(),
		models.NewCreateLimitInput("cap", models.LimitTypeDaily, decimal.Zero, "USD").
			WithScope(models.Scope{TransactionType: strPtr(limitScopeTxn)})); err == nil {
		t.Fatalf("zero max amount should be rejected before the wire")
	}
	if hit {
		t.Fatalf("validation failures must not contact the server")
	}
}

func newTestLimitsFacade(t *testing.T, srv *httptest.Server) *limitsFacade {
	t.Helper()
	return newLimitsFacade(newTestTracerClient(t, srv), true)
}

// TestLimitsFacade_ScopeSchemeResetTimeWire pins the limit bodies on the wire:
// without Scheme they are byte for byte the develop bodies, with Scheme the
// scope carries it, and no update body carries resetTime. It also proves Get
// and List read scheme and resetTime back from the server, and leave resetTime
// nil when the server does not send it.
//
//nolint:revive // cognitive-complexity: four body cases and two read cases, each Get plus List with its own server; the complexity is the table, not branching logic. Matches the repo's per-test convention.
func TestLimitsFacade_ScopeSchemeResetTimeWire(t *testing.T) {
	const (
		createBefore = `{"name":"daily-cap","limitType":"DAILY","maxAmount":"` + moneyPrecise + `","asset":"BRL","scopes":[` + wireScopeBefore + `],` +
			`"activeTimeStart":"08:00","activeTimeEnd":"20:00"}`
		updateBefore = `{"maxAmount":"500","scopes":[` + wireScopeBefore + `]}`
	)

	srv, body := bodyRecorder(t, limitJSON(limitID, "DRAFT", moneyPrecise))
	f := newTestLimitsFacade(t, srv)
	ted := "TED"

	create := func(scope models.Scope) func() error {
		return func() error {
			_, err := f.Create(context.Background(), models.NewCreateLimitInput("daily-cap", models.LimitTypeDaily,
				decimal.RequireFromString(moneyPrecise), "BRL").WithScope(scope).WithActiveTimeWindow("08:00", "20:00"))
			return err
		}
	}
	update := func(scope models.Scope) func() error {
		return func() error {
			_, err := f.Update(context.Background(), limitID, models.NewUpdateLimitInput().
				WithMaxAmount(decimal.RequireFromString("500")).WithScopes([]models.Scope{scope}))
			return err
		}
	}

	tests := []struct {
		name string
		call func() error
		want string
	}{
		{"create without scheme", create(wireFullScope(nil)), createBefore},
		{"update without scheme", update(wireFullScope(nil)), updateBefore},
		{"create with scheme", create(wireFullScope(&ted)), strings.Replace(createBefore, wireScopeBefore, wireScopeWithSchemeTED(), 1)},
		{"update with scheme", update(wireFullScope(&ted)), strings.Replace(updateBefore, wireScopeBefore, wireScopeWithSchemeTED(), 1)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); err != nil {
				t.Fatalf("call: %v", err)
			}
			if !bytes.Equal(*body, []byte(tt.want)) {
				t.Fatalf("request body:\n got %s\nwant %s", *body, tt.want)
			}
			if bytes.Contains(*body, []byte("resetTime")) {
				t.Fatalf("request body must not carry resetTime: %s", *body)
			}
		})
	}

	withFields := strings.Replace(limitJSON(limitID, "ACTIVE", moneyPrecise),
		`"scopes":[{"transactionType":"`+limitScopeTxn+`"}],`,
		`"scopes":[{"scheme":"TED","transactionType":"`+limitScopeTxn+`"}],"resetTime":"09:30",`, 1)

	reads := []struct {
		name          string
		body          string
		wantScheme    bool
		wantResetTime *string
	}{
		{"4.6.0 limit", withFields, true, strPtr("09:30")},
		{"pre-4.6.0 limit", limitJSON(limitID, "ACTIVE", moneyPrecise), false, nil},
	}

	for _, rd := range reads {
		t.Run(rd.name, func(t *testing.T) {
			getSrv, _ := bodyRecorder(t, rd.body)
			listSrv, _ := bodyRecorder(t, `{"limits":[`+rd.body+`],"nextCursor":""}`)

			lim, err := newTestLimitsFacade(t, getSrv).Get(context.Background(), limitID)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			page, err := newTestLimitsFacade(t, listSrv).List(context.Background(), models.LimitsListOpts{})
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			if len(page.Items) != 1 {
				t.Fatalf("List Items = %d, want 1", len(page.Items))
			}

			for name, l := range map[string]models.Limit{"Get": *lim, "List": page.Items[0]} {
				if l.ID != limitID || l.Status != "ACTIVE" || !l.MaxAmount.Equal(decimal.RequireFromString(moneyPrecise)) || len(l.Scopes) != 1 {
					t.Fatalf("%s existing fields = %+v", name, l)
				}
				if gotScheme := l.Scopes[0].Scheme; rd.wantScheme != (gotScheme != nil && *gotScheme == "TED") {
					t.Fatalf("%s scope scheme = %v, want TED: %v", name, gotScheme, rd.wantScheme)
				}
				switch {
				case rd.wantResetTime == nil && l.ResetTime != nil:
					t.Fatalf("%s ResetTime = %q, want nil", name, *l.ResetTime)
				case rd.wantResetTime != nil && (l.ResetTime == nil || *l.ResetTime != *rd.wantResetTime):
					t.Fatalf("%s ResetTime = %v, want %q", name, l.ResetTime, *rd.wantResetTime)
				}
			}
		})
	}
}

// limitsQueryAllBefore is the query develop sent for limitsOptsAll, recorded
// from the wire before the scheme filter existed.
const limitsQueryAllBefore = `name=cap&status=ACTIVE&limit_type=DAILY&account_id=aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa` +
	`&segment_id=11111111-2222-3333-4444-555555555555&portfolio_id=66666666-7777-8888-9999-000000000000` +
	`&merchant_id=ffffffff-ffff-ffff-ffff-ffffffffffff&transaction_type=PIX&sub_type=INSTANT` +
	`&limit=25&cursor=cur-1&sort_by=name&sort_order=desc`

// limitsOptsAll sets every limits list option that existed before scheme.
func limitsOptsAll() models.LimitsListOpts {
	return models.LimitsListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 25, Cursor: "cur-1", SortDirection: models.SortDescending},
		SortBy:         "name",
		Filters: models.LimitsFilters{
			Name: "cap", Status: "ACTIVE", LimitType: "DAILY", AccountID: valAccountID, SegmentID: valSegmentID,
			PortfolioID: valPortfolioX, MerchantID: valMatchedID, TransactionType: "PIX", SubType: "INSTANT",
		},
	}
}

// TestLimitsFacade_ListParamMapping proves the scheme filter reaches the wire
// verbatim only when set, that the query without it is the one develop sent,
// and that the server's 400 for a bad scheme is classified.
func TestLimitsFacade_ListParamMapping(t *testing.T) {
	list := func(opts models.LimitsListOpts) func(*httptest.Server) error {
		return func(srv *httptest.Server) error {
			_, err := newTestLimitsFacade(t, srv).List(context.Background(), opts)
			return err
		}
	}

	withScheme := func(scheme string) models.LimitsListOpts {
		opts := limitsOptsAll()
		opts.Filters.Scheme = scheme

		return opts
	}

	runListQueryCases(t, `{"limits":[],"nextCursor":""}`, []listQueryCase{
		{name: "no filter is unchanged", call: list(models.LimitsListOpts{}), want: ""},
		{name: "existing filters are unchanged", call: list(limitsOptsAll()), want: limitsQueryAllBefore},
		{name: "scheme alone, verbatim", call: list(models.LimitsListOpts{Filters: models.LimitsFilters{Scheme: "pix"}}), want: "scheme=pix"},
		{name: "scheme with the existing filters", call: list(withScheme("PIX")), wantValues: withQueryParam(t, limitsQueryAllBefore, "scheme", "PIX")},
	})

	t.Run("server refuses the scheme", func(t *testing.T) {
		assertSchemeRefusedByServer(t, func(c *gentracer.ClientWithResponses) error {
			_, err := newLimitsFacade(c, true).List(context.Background(), models.LimitsListOpts{Filters: models.LimitsFilters{Scheme: "P I X"}})
			return err
		})
	})
}

// receivedFundsLimitJSON is a RECEIVED_FUNDS limit as the server sends it: no
// scopes, a zero maxAmount, a time zone and the block with precise caps.
func receivedFundsLimitJSON(caps string) string {
	return `{"limitId":"` + limitID + `","name":"rf","limitType":"RECEIVED_FUNDS","maxAmount":"0",` +
		`"asset":"BRL","status":"DRAFT","timeZone":"America/Sao_Paulo",` +
		`"receivedFunds":` + receivedFundsBlockJSON(caps) + `,` +
		`"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"}`
}

func receivedFundsBlockJSON(caps string) string {
	return `{"offHoursStart":"20:00","offHoursEnd":"06:00","includeCarnival":false,"includeCorpusChristi":true,` +
		`"caps":{"naturalPerson":"` + caps + `","soleProprietor":"2000","legalPerson":"3000"}}`
}

func receivedFundsConfig(caps string) models.ReceivedFundsConfig {
	return models.ReceivedFundsConfig{
		OffHoursStart:        "20:00",
		OffHoursEnd:          "06:00",
		IncludeCorpusChristi: true,
		Caps: models.ReceivedFundsCaps{
			NaturalPerson:  decimal.RequireFromString(caps),
			SoleProprietor: decimal.RequireFromString("2000"),
			LegalPerson:    decimal.RequireFromString("3000"),
		},
	}
}

func requireReceivedFundsCaps(t *testing.T, cfg *models.ReceivedFundsConfig, want string) {
	t.Helper()

	if cfg == nil {
		t.Fatalf("ReceivedFunds = nil, want the block")
	}

	if !cfg.Caps.NaturalPerson.Equal(decimal.RequireFromString(want)) || cfg.OffHoursStart != "20:00" || cfg.OffHoursEnd != "06:00" ||
		cfg.IncludeCarnival || !cfg.IncludeCorpusChristi || cfg.Caps.NoHolder != nil {
		t.Fatalf("ReceivedFunds = %+v, want caps.naturalPerson %s and the sent block", cfg, want)
	}
}

// TestLimitsFacade_ReceivedFundsCreateWire pins the RECEIVED_FUNDS create body
// through the public facade.
func TestLimitsFacade_ReceivedFundsCreateWire(t *testing.T) {
	ctx := context.Background()
	var method, path string
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(receivedFundsLimitJSON(moneyPrecise)))
	}))
	defer srv.Close()

	lim, err := newTestLimitsFacade(t, srv).Create(ctx, models.NewCreateLimitInput("rf", models.LimitTypeReceivedFunds,
		decimal.Zero, "BRL").WithReceivedFunds("America/Sao_Paulo", receivedFundsConfig(moneyPrecise)))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if method != http.MethodPost || path != "/v1/limits" {
		t.Fatalf("request = %s %s, want POST /v1/limits", method, path)
	}

	var sent map[string]any
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatalf("body: %v", err)
	}

	if sent["maxAmount"] != "0" || sent["timeZone"] != "America/Sao_Paulo" {
		t.Fatalf("body maxAmount/timeZone = %v/%v: %s", sent["maxAmount"], sent["timeZone"], body)
	}

	if _, ok := sent["scopes"]; ok {
		t.Fatalf("body must carry no scopes key: %s", body)
	}

	rf, _ := sent["receivedFunds"].(map[string]any)
	if inc, ok := rf["includeCarnival"].(bool); !ok || inc {
		t.Fatalf("receivedFunds.includeCarnival must be present and false: %s", body)
	}

	requireReceivedFundsCaps(t, lim.ReceivedFunds, moneyPrecise)

	if lim.TimeZone != "America/Sao_Paulo" {
		t.Fatalf("TimeZone = %q", lim.TimeZone)
	}
}

// TestLimitsFacade_ReceivedFundsDraftUpdateWire pins the draft PATCH of the block.
func TestLimitsFacade_ReceivedFundsDraftUpdateWire(t *testing.T) {
	ctx := context.Background()
	var method, path, query string
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.Path, r.URL.RawQuery
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(receivedFundsLimitJSON("1500")))
	}))
	defer srv.Close()

	cfg := receivedFundsConfig("1500")
	if _, err := newTestLimitsFacade(t, srv).Update(ctx, limitID, models.NewUpdateLimitInput().WithReceivedFunds(cfg).AsDraft()); err != nil {
		t.Fatalf("Update: %v", err)
	}

	if method != http.MethodPatch || path != "/v1/limits/"+limitID || !strings.Contains(query, "draft=true") {
		t.Fatalf("request = %s %s?%s, want PATCH with draft=true", method, path, query)
	}

	var sent map[string]json.RawMessage
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatalf("body: %v", err)
	}

	if _, ok := sent["receivedFunds"]; !ok || len(sent) != 1 {
		t.Fatalf("body must carry only receivedFunds: %s", body)
	}
}

const subjectAccountID = "cccccccc-cccc-cccc-cccc-cccccccccccc"

// subjectsServer records the last request and answers status/body.
func subjectsServer(t *testing.T, status int, body string) (*httptest.Server, *recordedSubjectReq) {
	t.Helper()

	rec := &recordedSubjectReq{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		rec.method, rec.path, rec.query, rec.body, rec.key = r.Method, r.URL.Path, r.URL.RawQuery, string(raw), r.Header.Get("X-Idempotency")
		rec.calls++
		if body != "" {
			ct := "application/json"
			if status >= 400 {
				ct = "application/problem+json"
			}
			w.Header().Set("Content-Type", ct)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	return srv, rec
}

type recordedSubjectReq struct {
	method, path, query, body, key string
	calls                          int
}

// TestLimitsFacade_ListSubjects proves the filters ride as query, a null
// subjects array reads as empty, ListSubjectsAll follows the cursor, and no
// branch or account number is part of the model.
func TestLimitsFacade_ListSubjects(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("cursor") == "" {
			_, _ = w.Write([]byte(`{"subjects":[{"id":"s1","limitId":"` + limitID + `","subjectKind":"ACCOUNT","subjectId":"` + subjectAccountID +
				`","state":"ACTIVE","origin":"BANK","createdBy":"user:x","uncapped":false,"maxAmount":"10.50","destinationKey":"` + strings.Repeat("a", 64) +
				`","effectiveFrom":"2027-01-01T00:00:00Z","createdAt":"2026-12-30T00:00:00Z","reviewDueAt":"2027-02-01T00:00:00Z"}],"nextCursor":"c2","hasMore":true}`))
			return
		}
		_, _ = w.Write([]byte(`{"subjects":[{"id":"s2","limitId":"` + limitID + `","subjectKind":"ACCOUNT","subjectId":"` + subjectAccountID +
			`","state":"ACTIVE","origin":"BANK","createdBy":"user:x","uncapped":true,"effectiveFrom":"2027-01-01T00:00:00Z","createdAt":"2026-12-30T00:00:00Z"}],"hasMore":false}`))
	}))
	defer srv.Close()

	f := newTestLimitsFacade(t, srv)
	opts := models.LimitSubjectsListOpts{AccountID: subjectAccountID, ReviewDue: true, Limit: 1}

	var ids []string
	for s, err := range f.ListSubjectsAll(context.Background(), limitID, opts) {
		if err != nil {
			t.Fatalf("ListSubjectsAll: %v", err)
		}
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, ",") != "s1,s2" {
		t.Fatalf("ids = %v, want s1,s2", ids)
	}
	if len(queries) != 2 || queries[0] != "accountId="+subjectAccountID+"&reviewDue=true&limit=1" || !strings.Contains(queries[1], "cursor=c2") {
		t.Fatalf("queries = %v", queries)
	}

	srv2, rec := subjectsServer(t, http.StatusOK, `{"subjects":null,"hasMore":false}`)
	page, err := newTestLimitsFacade(t, srv2).ListSubjects(context.Background(), limitID, models.LimitSubjectsListOpts{})
	if err != nil || page.Subjects == nil || len(page.Subjects) != 0 || rec.path != "/v1/limits/"+limitID+"/subjects" || rec.query != "" {
		t.Fatalf("empty page = %+v err=%v req=%+v", page, err, rec)
	}

	if _, err := newTestLimitsFacade(t, srv2).ListSubjects(context.Background(), "", opts); err == nil || rec.calls != 1 {
		t.Fatalf("empty limit id: err=%v calls=%d, want a local refusal", err, rec.calls)
	}
}

// TestLimitsFacade_PutSubject proves the body shape (destination, opt-in {} and
// cap), that no idempotency key is sent even with the client gate on, the empty
// id refusals, and that a server 0617 maps to IsLimitSubjectEffectiveTooSoon.
func TestLimitsFacade_PutSubject(t *testing.T) {
	const line = `{"id":"s1","limitId":"` + limitID + `","subjectKind":"ACCOUNT","subjectId":"` + subjectAccountID +
		`","state":"ACTIVE","origin":"BANK","createdBy":"user:x","uncapped":false,"effectiveFrom":"2027-01-01T00:00:00Z","createdAt":"2026-12-30T00:00:00Z"}`

	srv, rec := subjectsServer(t, http.StatusOK, line)
	f := newTestLimitsFacade(t, srv)
	ctx := context.Background()

	cases := []struct {
		name string
		in   models.LimitSubjectInput
		want string
	}{
		{"opt-in", models.LimitSubjectInput{}, `{}`},
		{"cap", models.LimitSubjectInput{MaxAmount: ptrDecimal("100.25"), Justification: "j", ReviewDueAt: ptrTime("2027-03-01T00:00:00Z")},
			`{"maxAmount":"100.25","justification":"j","reviewDueAt":"2027-03-01T00:00:00Z"}`},
		{"destination", models.LimitSubjectInput{Destination: &models.LimitSubjectDestination{Institution: "001", Branch: "0", AccountNumber: "123", AccountType: "CACC"}},
			`{"destination":{"institution":"001","branch":"0","accountNumber":"123","accountType":"CACC"}}`},
		{"midaz destination", models.LimitSubjectInput{DestinationAccountID: "dddddddd-dddd-dddd-dddd-dddddddddddd"}, `{"destinationAccountId":"dddddddd-dddd-dddd-dddd-dddddddddddd"}`},
	}
	for _, tc := range cases {
		got, err := f.PutSubject(ctx, limitID, subjectAccountID, tc.in)
		if err != nil || got.ID != "s1" {
			t.Fatalf("%s: got=%+v err=%v", tc.name, got, err)
		}
		if rec.method != http.MethodPut || rec.path != "/v1/limits/"+limitID+"/subjects/ACCOUNT/"+subjectAccountID || rec.body != tc.want || rec.key != "" {
			t.Fatalf("%s: req = %+v, want body %s and no key", tc.name, rec, tc.want)
		}
	}

	before := rec.calls
	if _, err := f.PutSubject(ctx, "", subjectAccountID, models.LimitSubjectInput{}); err == nil {
		t.Fatal("empty limit id accepted")
	}
	if _, err := f.PutSubject(ctx, limitID, "", models.LimitSubjectInput{}); err == nil || rec.calls != before {
		t.Fatalf("empty account id: err=%v, wire calls=%d", err, rec.calls-before)
	}

	srv2, _ := subjectsServer(t, http.StatusBadRequest, `{"code":"0617","title":"Bad","status":400}`)
	_, err := newTestLimitsFacade(t, srv2).PutSubject(ctx, limitID, subjectAccountID, models.LimitSubjectInput{})
	if !sdkerrors.IsLimitSubjectEffectiveTooSoon(err) {
		t.Fatalf("0617 err = %v, want IsLimitSubjectEffectiveTooSoon", err)
	}
}

// TestLimitsFacade_DeleteSubject proves destinationKey rides only when given,
// 204 is success, no key header is sent and the empty ids are refused locally.
func TestLimitsFacade_DeleteSubject(t *testing.T) {
	srv, rec := subjectsServer(t, http.StatusNoContent, "")
	f := newTestLimitsFacade(t, srv)
	ctx := context.Background()
	path := "/v1/limits/" + limitID + "/subjects/ACCOUNT/" + subjectAccountID
	key := strings.Repeat("b", 64)

	if err := f.DeleteSubject(ctx, limitID, subjectAccountID, ""); err != nil || rec.method != http.MethodDelete || rec.path != path || rec.query != "" || rec.key != "" {
		t.Fatalf("without key: err=%v req=%+v", err, rec)
	}
	if err := f.DeleteSubject(ctx, limitID, subjectAccountID, key); err != nil || rec.query != "destinationKey="+key {
		t.Fatalf("with key: err=%v req=%+v", err, rec)
	}

	before := rec.calls
	if f.DeleteSubject(ctx, "", subjectAccountID, "") == nil || f.DeleteSubject(ctx, limitID, "", "") == nil || rec.calls != before {
		t.Fatalf("empty ids must be refused before the wire (calls %d)", rec.calls-before)
	}
}

func ptrDecimal(s string) *decimal.Decimal { d := decimal.RequireFromString(s); return &d }

func ptrTime(s string) *time.Time {
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &v
}
