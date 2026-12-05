// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/config"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

const (
	compositionFacadeOrgID    = "11111111-1111-1111-1111-111111111111"
	compositionFacadeLedgerID = "22222222-2222-2222-2222-222222222222"
	compositionFacadeHolderID = "33333333-3333-3333-3333-333333333333"
)

func compositionFacadePath() string {
	return "/v2/organizations/" + compositionFacadeOrgID +
		"/ledgers/" + compositionFacadeLedgerID +
		"/holders/" + compositionFacadeHolderID + "/accounts"
}

func compositionInput() *models.CreateHolderAccountInput {
	return &models.CreateHolderAccountInput{
		Name:      "Ops Cash",
		AssetCode: "USD",
		Type:      "deposit",
	}
}

// TestCompositionFacade_CreateHolderAccount_FullSuccess is verification (a): a
// real HTTP 201 with both account and instrument populated must decode into the
// composite response — NOT be misclassified as an error the way a JSON200-gated
// ...WithResponse parser would (the Phase 2 success-gate defect: a 201 falls to
// the default branch). The wire route is asserted org+ledger+holder-in-path.
func TestCompositionFacade_CreateHolderAccount_FullSuccess(t *testing.T) {
	var method, path, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{
			"account":{"id":"44444444-4444-4444-4444-444444444444","name":"Ops Cash","assetCode":"USD"},
			"instrument":{"id":"55555555-5555-5555-5555-555555555555","holderId":"` + compositionFacadeHolderID + `"}
		}`))
	}))
	defer srv.Close()

	resp, err := newTestCompositionFacade(t, srv).CreateHolderAccount(
		context.Background(), compositionFacadeOrgID, compositionFacadeLedgerID, compositionFacadeHolderID, compositionInput())
	if err != nil {
		t.Fatalf("CreateHolderAccount (201 full success): %v", err)
	}

	if method != http.MethodPost || path != compositionFacadePath() {
		t.Fatalf("req = %s %s, want POST %s", method, path, compositionFacadePath())
	}
	if !strings.Contains(body, `"name":"Ops Cash"`) || !strings.Contains(body, `"assetCode":"USD"`) {
		t.Fatalf("body = %q, want marshaled CreateHolderAccountInput", body)
	}
	if resp.Account == nil || resp.Account.ID != "44444444-4444-4444-4444-444444444444" {
		t.Fatalf("Account = %+v, want populated", resp.Account)
	}
	if resp.Instrument == nil || resp.Instrument.ID == nil {
		t.Fatalf("Instrument = %+v, want populated", resp.Instrument)
	}
	if resp.InstrumentError != nil {
		t.Fatalf("InstrumentError = %+v, want nil on full success", resp.InstrumentError)
	}
}

// TestCompositionFacade_CreateHolderAccount_PartialFailure is verification (b),
// the correctness crown jewel: the server persists the account, fails the
// instrument, and STILL returns HTTP 201 with {account, instrument:null,
// instrumentError:{status:FAILED,reason:...}}. This MUST be a Go SUCCESS —
// (resp, nil) with Account!=nil, Instrument==nil, InstrumentError populated. It
// must NEVER become a Go error: there is no rollback, the account is real.
func TestCompositionFacade_CreateHolderAccount_PartialFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{
			"account":{"id":"44444444-4444-4444-4444-444444444444","name":"Ops Cash","assetCode":"USD"},
			"instrument":null,
			"instrumentError":{"status":"FAILED","reason":"INSTRUMENT-0007"}
		}`))
	}))
	defer srv.Close()

	resp, err := newTestCompositionFacade(t, srv).CreateHolderAccount(
		context.Background(), compositionFacadeOrgID, compositionFacadeLedgerID, compositionFacadeHolderID, compositionInput())
	if err != nil {
		t.Fatalf("partial-failure must be a Go success, got err: %v", err)
	}
	if resp.Account == nil || resp.Account.ID != "44444444-4444-4444-4444-444444444444" {
		t.Fatalf("Account = %+v, want persisted account", resp.Account)
	}
	if resp.Instrument != nil {
		t.Fatalf("Instrument = %+v, want nil (instrument write failed)", resp.Instrument)
	}
	if resp.InstrumentError == nil {
		t.Fatalf("InstrumentError = nil, want populated failure block")
	}
	if resp.InstrumentError.Status != "FAILED" || resp.InstrumentError.Reason != "INSTRUMENT-0007" {
		t.Fatalf("InstrumentError = %+v, want {FAILED, INSTRUMENT-0007}", resp.InstrumentError)
	}
}

// TestCompositionFacade_CreateHolderAccount_Success200 locks the OTHER half of
// the success gate: the server returns HTTP 200 (not 201) with a populated
// {account, instrument} body. isSuccess(2xx) must accept it exactly like 201.
// A regression narrowing the gate to 201-only (or re-adopting the JSON200-vs-
// default parser) would still pass every 201 test — this is the only test that
// catches it.
func TestCompositionFacade_CreateHolderAccount_Success200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"account":{"id":"44444444-4444-4444-4444-444444444444","name":"Ops Cash","assetCode":"USD"},
			"instrument":{"id":"55555555-5555-5555-5555-555555555555","holderId":"` + compositionFacadeHolderID + `"}
		}`))
	}))
	defer srv.Close()

	resp, err := newTestCompositionFacade(t, srv).CreateHolderAccount(
		context.Background(), compositionFacadeOrgID, compositionFacadeLedgerID, compositionFacadeHolderID, compositionInput())
	if err != nil {
		t.Fatalf("CreateHolderAccount (200 full success): %v", err)
	}
	if resp.Account == nil || resp.Account.ID != "44444444-4444-4444-4444-444444444444" {
		t.Fatalf("Account = %+v, want populated on 200", resp.Account)
	}
	if resp.Instrument == nil || resp.Instrument.ID == nil {
		t.Fatalf("Instrument = %+v, want populated on 200", resp.Instrument)
	}
	if resp.InstrumentError != nil {
		t.Fatalf("InstrumentError = %+v, want nil on full success", resp.InstrumentError)
	}
}

// TestCompositionFacade_CreateHolderAccount_AccountOnly is the account-only
// success path: no instrument was requested, so the server returns 201 with
// {account, instrument:null} and NO instrumentError. This is distinct from the
// partial-failure path (null + instrumentError): a null instrument with no
// error means "none requested", NOT "instrument failed". A future change that
// mistreats null-instrument-no-error as a partial failure must be caught here.
func TestCompositionFacade_CreateHolderAccount_AccountOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{
			"account":{"id":"44444444-4444-4444-4444-444444444444","name":"Ops Cash","assetCode":"USD"},
			"instrument":null
		}`))
	}))
	defer srv.Close()

	resp, err := newTestCompositionFacade(t, srv).CreateHolderAccount(
		context.Background(), compositionFacadeOrgID, compositionFacadeLedgerID, compositionFacadeHolderID, compositionInput())
	if err != nil {
		t.Fatalf("account-only creation must be a Go success, got err: %v", err)
	}
	if resp.Account == nil || resp.Account.ID != "44444444-4444-4444-4444-444444444444" {
		t.Fatalf("Account = %+v, want persisted account", resp.Account)
	}
	if resp.Instrument != nil {
		t.Fatalf("Instrument = %+v, want nil (none requested)", resp.Instrument)
	}
	if resp.InstrumentError != nil {
		t.Fatalf("InstrumentError = %+v, want nil (no instrument failed — none was requested)", resp.InstrumentError)
	}
}

// TestCompositionFacade_CreateHolderAccount_Error is verification (c): a
// transport-level non-2xx surfaces as *errors.Error with RFC 9457 decode and
// X-Request-ID correlation.
func TestCompositionFacade_CreateHolderAccount_Error(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-comp-422")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"code":"LEDGER-0009","title":"Invalid","status":422}`))
	}))
	defer srv.Close()

	_, err := newTestCompositionFacade(t, srv).CreateHolderAccount(
		context.Background(), compositionFacadeOrgID, compositionFacadeLedgerID, compositionFacadeHolderID, compositionInput())

	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "LEDGER-0009" || sdkErr.RequestID != "req-comp-422" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestCompositionFacade_CreateHolderAccount_Validation asserts input.Validate()
// runs at the boundary: a missing assetCode never reaches the wire.
func TestCompositionFacade_CreateHolderAccount_Validation(t *testing.T) {
	var reached bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	_, err := newTestCompositionFacade(t, srv).CreateHolderAccount(
		context.Background(), compositionFacadeOrgID, compositionFacadeLedgerID, compositionFacadeHolderID,
		&models.CreateHolderAccountInput{Type: "deposit"})
	if err == nil {
		t.Fatalf("want validation error for missing assetCode, got nil")
	}
	if reached {
		t.Fatalf("request reached the server; validation must reject before the wire")
	}
}

// TestCompositionFacade_CreateHolderAccount_ReplaySafe is the 401-replay guard:
// the write body must survive the auth round tripper's post-401 replay
// (rewindable *bytes.Reader), since the facade stamps idempotency through
// request editors, not the generated params.
func TestCompositionFacade_CreateHolderAccount_ReplaySafe(t *testing.T) {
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
		_, _ = w.Write([]byte(`{"account":{"id":"44444444-4444-4444-4444-444444444444","name":"Ops Cash"}}`))
	}))
	defer srv.Close()

	_, err := newTestCompositionFacade(t, srv).CreateHolderAccount(
		context.Background(), compositionFacadeOrgID, compositionFacadeLedgerID, compositionFacadeHolderID, compositionInput())
	if err != nil {
		t.Fatalf("CreateHolderAccount with one 401 refresh: %v", err)
	}
	if attempts < 2 {
		t.Fatalf("attempts = %d, want >= 2", attempts)
	}
	if !strings.Contains(replayed, `"name":"Ops Cash"`) {
		t.Fatalf("replayed body = %q, want full JSON", replayed)
	}
}

func newTestCompositionFacade(t *testing.T, srv *httptest.Server) *compositionFacade {
	t.Helper()
	return newCompositionFacade(newTestLedgerClient(t, srv), true)
}

// compositionCreatedAccountJSON is the 201 body the idempotency tests answer
// with: the account the server committed for the request.
const compositionCreatedAccountJSON = `{"account":{"id":"44444444-4444-4444-4444-444444444444","name":"Ops Cash","assetCode":"USD"}}`

// newDefaultIdempotencyCompositionFacade builds the facade with the client's
// default idempotency setting (config.DefaultEnableIdempotency, automatic key
// generation off), so any X-Idempotency on the wire comes from the context.
func newDefaultIdempotencyCompositionFacade(t *testing.T, srv *httptest.Server) *compositionFacade {
	t.Helper()

	if config.DefaultEnableIdempotency {
		t.Fatal("these tests assume automatic idempotency keys are off by default")
	}

	return newCompositionFacade(newTestLedgerClient(t, srv), config.DefaultEnableIdempotency)
}

// TestCompositionFacade_CreateHolderAccount_IdempotencyHeaders pins the headers
// a holder-account create sends: the context key as X-Idempotency, the context
// TTL as X-TTL in seconds, and neither when the context carries no key.
// Absence is asserted on the header map, not through an empty Get.
func TestCompositionFacade_CreateHolderAccount_IdempotencyHeaders(t *testing.T) {
	tests := []struct {
		name    string
		ctx     func() context.Context
		wantKey []string
		wantTTL []string
	}{
		{
			name: "holder-acct-chave-e-ttl",
			ctx: func() context.Context {
				return sdkctx.WithIdempotencyTTL(sdkctx.WithIdempotencyKey(context.Background(), "k-1"), 120)
			},
			wantKey: []string{"k-1"},
			wantTTL: []string{"120"},
		},
		{
			name: "holder-acct-chave-sem-ttl",
			ctx: func() context.Context {
				return sdkctx.WithIdempotencyKey(context.Background(), "k-1")
			},
			wantKey: []string{"k-1"},
		},
		{
			name:    "holder-acct-sem-chave-preservado",
			ctx:     context.Background,
			wantKey: nil,
			wantTTL: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var headers http.Header

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				headers = r.Header.Clone()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(compositionCreatedAccountJSON))
			}))
			defer srv.Close()

			if _, err := newDefaultIdempotencyCompositionFacade(t, srv).CreateHolderAccount(
				tt.ctx(), compositionFacadeOrgID, compositionFacadeLedgerID, compositionFacadeHolderID, compositionInput()); err != nil {
				t.Fatalf("CreateHolderAccount: %v", err)
			}

			assertHeaderValues(t, headers, "X-Idempotency", tt.wantKey)
			assertHeaderValues(t, headers, "X-TTL", tt.wantTTL)
		})
	}
}

// TestCompositionFacade_CreateHolderAccount_IdempotentReplay is
// holder-acct-replay: a server that answers the same key with the same 201
// hands the caller the same account twice, without error, and both requests
// carry that key.
func TestCompositionFacade_CreateHolderAccount_IdempotentReplay(t *testing.T) {
	var keys []string

	answered := map[string]string{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-Idempotency")
		keys = append(keys, key)

		w.Header().Set("Content-Type", "application/json")

		body, replayed := answered[key]
		if replayed {
			w.Header().Set("X-Idempotency-Replayed", "true")
		} else {
			body = compositionCreatedAccountJSON
			answered[key] = body
		}

		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	facade := newDefaultIdempotencyCompositionFacade(t, srv)
	ctx := sdkctx.WithIdempotencyTTL(sdkctx.WithIdempotencyKey(context.Background(), "k-1"), 120)

	var accountIDs []string

	for call := 1; call <= 2; call++ {
		resp, err := facade.CreateHolderAccount(ctx, compositionFacadeOrgID, compositionFacadeLedgerID, compositionFacadeHolderID, compositionInput())
		if err != nil {
			t.Fatalf("call %d: CreateHolderAccount = %v, want the account without error", call, err)
		}

		if resp.Account == nil {
			t.Fatalf("call %d: Account = nil, want the created account", call)
		}

		accountIDs = append(accountIDs, resp.Account.ID)
	}

	if accountIDs[0] != "44444444-4444-4444-4444-444444444444" || accountIDs[1] != accountIDs[0] {
		t.Fatalf("account ids = %v, want the same account on both calls", accountIDs)
	}

	if len(keys) != 2 || keys[0] != "k-1" || keys[1] != "k-1" {
		t.Fatalf("X-Idempotency per request = %v, want [k-1 k-1]", keys)
	}
}

// assertHeaderValues checks every value sent for a header; a nil want means the
// header MUST NOT be present at all.
func assertHeaderValues(t *testing.T, headers http.Header, name string, want []string) {
	t.Helper()

	got := headers.Values(name)
	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", name, got, want)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
	}
}
