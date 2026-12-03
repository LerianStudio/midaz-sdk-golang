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
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

const (
	billingCalcOrgID    = "11111111-1111-1111-1111-111111111111"
	billingCalcLedgerID = "22222222-2222-2222-2222-222222222222"
)

func billingCalcBase() string {
	return "/v2/organizations/" + billingCalcOrgID + "/ledgers/" + billingCalcLedgerID + "/billing/calculate"
}

func billingCalcInput() *models.BillingCalculateInput {
	return &models.BillingCalculateInput{
		Period: "2026-01",
		Type:   "volume",
	}
}

// TestBillingCalculateFacade_Calculate is the money-adjacent happy path: a 2xx
// compound response must decode both results and summary, and every net-amount
// (result + summary TotalNetAmount) must ride the wire as a string with no float
// hop. 0.333333333333333333 is unrepresentable in float64 and would drift.
func TestBillingCalculateFacade_Calculate(t *testing.T) {
	const precise = "0.333333333333333333"
	resp := `{"results":[{` +
		`"billingPackageId":"pkg-1","billingPackageLabel":"Monthly Volume Billing","billingType":"volume",` +
		`"period":"2026-01","totalAccounts":500,"totalCharged":480,"totalSkipped":20,` +
		`"totalNetAmount":"` + precise + `",` +
		`"transactionPayload":{"metadata":{"unitPrice":"0.10"}}}],` +
		`"summary":{"totalResults":1,"totalVolume":1,"totalMaintenance":0,"totalNetAmount":"` + precise + `"}}`

	var m, p, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m, p = r.Method, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(resp))
	}))
	defer srv.Close()

	out, err := newTestBillingCalculateFacade(t, srv).CalculateBilling(context.Background(), billingCalcOrgID, billingCalcLedgerID, billingCalcInput())
	if err != nil {
		t.Fatalf("CalculateBilling: %v", err)
	}
	if m != http.MethodPost || p != billingCalcBase() {
		t.Fatalf("req = %s %s, want POST %s", m, p, billingCalcBase())
	}
	if !strings.Contains(body, `"period":"2026-01"`) || !strings.Contains(body, `"type":"volume"`) {
		t.Fatalf("body = %q, want period + type", body)
	}
	requireNoLedgerIDInRequestBody(t, body)
	if len(out.Results) != 1 {
		t.Fatalf("Results len = %d, want 1", len(out.Results))
	}
	r0 := out.Results[0]
	if r0.BillingPackageID != "pkg-1" || r0.BillingType != "volume" || r0.Period != "2026-01" {
		t.Fatalf("result = %+v", r0)
	}
	if r0.TotalAccounts != 500 || r0.TotalCharged != 480 || r0.TotalSkipped != 20 {
		t.Fatalf("result counts = %+v", r0)
	}
	// Money third rail: string, exact, no float hop.
	if r0.TotalNetAmount != precise {
		t.Fatalf("result TotalNetAmount = %q, want %q (no float hop)", r0.TotalNetAmount, precise)
	}
	if out.Summary.TotalNetAmount != precise {
		t.Fatalf("summary TotalNetAmount = %q, want %q (no float hop)", out.Summary.TotalNetAmount, precise)
	}
	if out.Summary.TotalResults != 1 || out.Summary.TotalVolume != 1 || out.Summary.TotalMaintenance != 0 {
		t.Fatalf("summary = %+v", out.Summary)
	}
	// TransactionPayload survives as raw JSON.
	var payload map[string]any
	if err := json.Unmarshal(r0.TransactionPayload, &payload); err != nil {
		t.Fatalf("TransactionPayload unmarshal: %v", err)
	}
	if _, ok := payload["metadata"]; !ok {
		t.Fatalf("TransactionPayload = %s, want metadata key", r0.TransactionPayload)
	}
}

// TestBillingCalculateFacade_Empty covers a 2xx with no matching packages: a
// null results array is a success, not an error.
func TestBillingCalculateFacade_Empty(t *testing.T) {
	resp := `{"results":null,"summary":{"totalResults":0,"totalVolume":0,"totalMaintenance":0,"totalNetAmount":"0"}}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(resp))
	}))
	defer srv.Close()

	out, err := newTestBillingCalculateFacade(t, srv).CalculateBilling(context.Background(), billingCalcOrgID, billingCalcLedgerID, billingCalcInput())
	if err != nil {
		t.Fatalf("CalculateBilling empty must NOT error: %v", err)
	}
	if len(out.Results) != 0 {
		t.Fatalf("Results = %+v, want empty", out.Results)
	}
	if out.Summary.TotalResults != 0 || out.Summary.TotalNetAmount != "0" {
		t.Fatalf("summary = %+v", out.Summary)
	}
}

// TestBillingCalculateFacade_EmptyTypeOmitted proves the both-types calculation
// path is reached correctly: with Type="" the marshaled body must OMIT the "type"
// key (json:"type,omitempty"), so the server calculates both volume and
// maintenance packages instead of an empty-string type filter matching nothing.
func TestBillingCalculateFacade_EmptyTypeOmitted(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":null,"summary":{"totalResults":0,"totalVolume":0,"totalMaintenance":0,"totalNetAmount":"0"}}`))
	}))
	defer srv.Close()

	_, err := newTestBillingCalculateFacade(t, srv).CalculateBilling(context.Background(), billingCalcOrgID, billingCalcLedgerID,
		models.NewBillingCalculateInput("2026-01"))
	if err != nil {
		t.Fatalf("CalculateBilling: %v", err)
	}
	if !strings.Contains(body, `"period":"2026-01"`) {
		t.Fatalf("body = %q, want period", body)
	}
	if strings.Contains(body, `"type"`) {
		t.Fatalf("body = %q, empty Type must omit the type key (both-types calculation)", body)
	}
	requireNoLedgerIDInRequestBody(t, body)
}

// TestBillingCalculateFacade_ErrorDecodes asserts a non-2xx maps to *errors.Error
// with RFC 9457 fields + request-ID correlation.
func TestBillingCalculateFacade_ErrorDecodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-calc-422")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"code":"LEDGER-0088","title":"Unprocessable","status":422}`))
	}))
	defer srv.Close()

	_, err := newTestBillingCalculateFacade(t, srv).CalculateBilling(context.Background(), billingCalcOrgID, billingCalcLedgerID, billingCalcInput())
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "LEDGER-0088" || sdkErr.RequestID != "req-calc-422" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestBillingCalculateFacade_WriteReplaySafe is the 401-replay guard: the request
// body must survive a token-refresh replay intact (rewindable writeJSON body).
func TestBillingCalculateFacade_WriteReplaySafe(t *testing.T) {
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
		_, _ = w.Write([]byte(`{"results":null,"summary":{"totalResults":0,"totalVolume":0,"totalMaintenance":0,"totalNetAmount":"0"}}`))
	}))
	defer srv.Close()

	_, err := newTestBillingCalculateFacade(t, srv).CalculateBilling(context.Background(), billingCalcOrgID, billingCalcLedgerID, billingCalcInput())
	if err != nil {
		t.Fatalf("CalculateBilling with one 401 refresh: %v", err)
	}
	if attempts < 2 {
		t.Fatalf("attempts = %d, want >= 2", attempts)
	}
	if !strings.Contains(replayed, `"period":"2026-01"`) {
		t.Fatalf("replayed body = %q, want full JSON", replayed)
	}
	// The replayed body must satisfy the same contract as the first attempt.
	requireNoLedgerIDInRequestBody(t, replayed)
}

// TestBillingCalculateFacade_Validation rejects bad input before any request leaves.
func TestBillingCalculateFacade_Validation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		t.Fatal("no request should reach the server on validation failure")
	}))
	defer srv.Close()

	facade := newTestBillingCalculateFacade(t, srv)

	// Missing period.
	if _, err := facade.CalculateBilling(context.Background(), billingCalcOrgID, billingCalcLedgerID, &models.BillingCalculateInput{}); err == nil {
		t.Fatal("CalculateBilling with empty period must fail validation")
	}
	// An unknown billing type never reaches the wire.
	if _, err := facade.CalculateBilling(context.Background(), billingCalcOrgID, billingCalcLedgerID,
		models.NewBillingCalculateInput("2026-01").WithType("bogus")); err == nil {
		t.Fatal("CalculateBilling with an invalid type must fail validation")
	}
}

// TestBillingCalculateFacade_LedgerIsPathOnly is the midaz v4 contract rail on the
// billing calculation: the ledger scopes the request through the URL alone and the
// body must carry NO ledgerId. The SDK used to fill that key from the addressed
// ledger; midaz v4 removed the field and closed the schema
// (additionalProperties: false), so still sending it is a 400 and no period can be
// billed at all.
func TestBillingCalculateFacade_LedgerIsPathOnly(t *testing.T) {
	var gotPath, body string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":null,"summary":{"totalResults":0}}`))
	}))
	defer srv.Close()

	if _, err := newTestBillingCalculateFacade(t, srv).CalculateBilling(context.Background(), billingCalcOrgID, billingCalcLedgerID,
		models.NewBillingCalculateInput("2026-01")); err != nil {
		t.Fatalf("CalculateBilling: %v", err)
	}

	if gotPath != billingCalcBase() {
		t.Fatalf("path = %q, want %q (the ledger scopes the request through the URL)", gotPath, billingCalcBase())
	}

	requireNoLedgerIDInRequestBody(t, body)
}

func newTestBillingCalculateFacade(t *testing.T, srv *httptest.Server) *billingCalculateFacade {
	t.Helper()
	return newBillingCalculateFacade(newTestLedgerClient(t, srv))
}

// Billing-calculate timezone exchanges, derived from the 4.6.0 contract
// (FeeBillingCalculationResult.timezone).
const (
	// Derived: a billing/calculate 200 body whose result carries a timezone.
	bctWithTimezone = `{"results":[{"billingPackageId":"01a23218-9742-79aa-b560-74edeb0dc2d3","billingPackageLabel":"VOL-SP-1796136801","billingType":"volume","period":"2026-11","timezone":"America/Sao_Paulo","totalAccounts":2,"totalCharged":1,"totalSkipped":1,"totalNetAmount":"0.3","transactionPayload":null}],"summary":{"totalResults":1,"totalVolume":1,"totalMaintenance":0,"totalNetAmount":"0.3"}}`
	// Derived: bctWithTimezone without the timezone key.
	bctWithoutTimezone = `{"results":[{"billingPackageId":"01a23218-9742-79aa-b560-74edeb0dc2d3","billingPackageLabel":"VOL-SP-1796136801","billingType":"volume","period":"2026-11","totalAccounts":2,"totalCharged":1,"totalSkipped":1,"totalNetAmount":"0.3","transactionPayload":null}],"summary":{"totalResults":1,"totalVolume":1,"totalMaintenance":0,"totalNetAmount":"0.3"}}`
)

// TestBillingCalculateFacade_Timezone pins, over the wire, the timezone of each
// billing calculation result: returned when the server sends it, empty when it
// does not, with the request body unchanged.
func TestBillingCalculateFacade_Timezone(t *testing.T) {
	calculate := func(t *testing.T, response string) *models.BillingCalculateResponse {
		t.Helper()

		rec, srv := newAPServer(t, http.StatusOK, response)

		out, err := newTestBillingCalculateFacade(t, srv).CalculateBilling(context.Background(), billingCalcOrgID, billingCalcLedgerID,
			models.NewBillingCalculateInput("2026-11").WithType(models.BillingPackageTypeVolume))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPost, req.method)
		assert.Equal(t, billingCalcBase(), req.path)
		assert.JSONEq(t, `{"period":"2026-11","type":"volume"}`, req.body)
		require.Len(t, out.Results, 1)

		return out
	}

	t.Run("calculo-devolve-timezone", func(t *testing.T) {
		assert.Equal(t, "America/Sao_Paulo", calculate(t, bctWithTimezone).Results[0].Timezone)
	})

	t.Run("calculo-sem-timezone", func(t *testing.T) {
		with := calculate(t, bctWithTimezone)
		without := calculate(t, bctWithoutTimezone)

		assert.Empty(t, without.Results[0].Timezone)

		with.Results[0].Timezone = ""
		assert.Equal(t, with, without, "every other field reads the same")
	})
}
