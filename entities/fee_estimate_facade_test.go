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
	"reflect"
	"strings"
	"testing"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

const (
	feeEstimateOrgID     = "11111111-1111-1111-1111-111111111111"
	feeEstimateLedgerID  = "22222222-2222-2222-2222-222222222222"
	feeEstimatePackageID = "33333333-3333-3333-3333-333333333333"
)

func feeEstimateBase() string {
	return "/v2/organizations/" + feeEstimateOrgID + "/ledgers/" + feeEstimateLedgerID + "/estimates"
}

func feeEstimateInput() *models.FeeEstimateInput {
	return &models.FeeEstimateInput{
		PackageID: feeEstimatePackageID,
		Transaction: models.FeeEstimateTransactionInput{
			Description: "estimate",
			Send: &models.SendInput{
				Asset: "BRL",
				Value: "100.00",
				Source: &models.SourceInput{
					From: []models.FromToInput{
						{AccountAlias: "@source", Amount: models.AmountInput{Asset: "BRL", Value: "100.00"}},
					},
				},
				Distribute: &models.DistributeInput{
					To: []models.FromToInput{
						{AccountAlias: "@dest", Amount: models.AmountInput{Asset: "BRL", Value: "100.00"}},
					},
				},
			},
		},
	}
}

// TestFeeEstimateFacade_Applied is the money-adjacent happy path: a 2xx whose
// feesApplied is populated must decode the fee-adjusted transaction, and every
// amount (the fee-adjusted send value) must ride the wire as a string with no
// float hop. 0.333333333333333333 is unrepresentable in float64 and would drift.
func TestFeeEstimateFacade_Applied(t *testing.T) {
	const precise = "0.333333333333333333"
	resp := `{"message":"Successfully estimated fee.","feesApplied":{` +
		`"ledgerId":"` + feeEstimateLedgerID + `",` +
		`"segmentId":"44444444-4444-4444-4444-444444444444",` +
		`"transaction":{"description":"estimate","chartOfAccountsGroupName":"FUNDING","code":"C1","pending":false,` +
		`"routeId":"55555555-5555-5555-5555-555555555555",` +
		`"metadata":{"packageAppliedID":"pkg-1"},` +
		`"send":{"asset":"BRL","value":"` + precise + `",` +
		`"source":{"from":[{"accountAlias":"@source","amount":{"asset":"BRL","value":"` + precise + `"},"chartOfAccounts":"1000"}]},` +
		`"distribute":{"to":[{"accountAlias":"@dest","amount":{"asset":"BRL","value":"` + precise + `"},"chartOfAccounts":"2000"}]}}}}}`

	var m, p, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m, p = r.Method, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(resp))
	}))
	defer srv.Close()

	out, err := newTestFeeEstimateFacade(t, srv).EstimateFee(context.Background(), feeEstimateOrgID, feeEstimateLedgerID, feeEstimateInput())
	if err != nil {
		t.Fatalf("EstimateFee: %v", err)
	}
	if m != http.MethodPost || p != feeEstimateBase() {
		t.Fatalf("req = %s %s, want POST %s", m, p, feeEstimateBase())
	}
	if !strings.Contains(body, `"packageId":"`+feeEstimatePackageID+`"`) {
		t.Fatalf("body = %q, want packageId", body)
	}
	if !strings.Contains(body, `"value":"100.00"`) {
		t.Fatalf("body = %q, want string send value (no float hop)", body)
	}
	requireNoLedgerIDInRequestBody(t, body)
	if out.Message != "Successfully estimated fee." {
		t.Fatalf("Message = %q", out.Message)
	}
	if out.FeesApplied == nil {
		t.Fatalf("FeesApplied nil, want populated result")
	}
	if out.FeesApplied.LedgerID != feeEstimateLedgerID {
		t.Fatalf("LedgerID = %q", out.FeesApplied.LedgerID)
	}
	if out.FeesApplied.SegmentID == nil || *out.FeesApplied.SegmentID != "44444444-4444-4444-4444-444444444444" {
		t.Fatalf("SegmentID = %v", out.FeesApplied.SegmentID)
	}
	tx := out.FeesApplied.Transaction
	if tx.Send == nil || tx.Send.Value != precise {
		t.Fatalf("fee-adjusted send value = %+v, want %q (no float hop)", tx.Send, precise)
	}
	if len(tx.Send.Source.From) != 1 || tx.Send.Source.From[0].Amount.Value != precise {
		t.Fatalf("source amount = %+v, want %q", tx.Send.Source, precise)
	}
	if tx.Send.Source.From[0].AccountAlias != "@source" {
		t.Fatalf("source leg accountAlias = %q, want %q", tx.Send.Source.From[0].AccountAlias, "@source")
	}
	if len(tx.Send.Distribute.To) != 1 || tx.Send.Distribute.To[0].Amount.Value != precise {
		t.Fatalf("distribute amount = %+v, want %q", tx.Send.Distribute, precise)
	}
	assertLegChartOfAccounts(t, tx.Send, "1000", "2000")
	if tx.RouteID == nil || *tx.RouteID != "55555555-5555-5555-5555-555555555555" {
		t.Fatalf("routeId = %v", tx.RouteID)
	}
}

// assertLegChartOfAccounts checks the chartOfAccounts the first source and the
// first destination leg of the fee-adjusted send decoded.
func assertLegChartOfAccounts(t *testing.T, send *models.FeeAdjustedSend, wantSource, wantDestination string) {
	t.Helper()

	if got := send.Source.From[0].ChartOfAccounts; got != wantSource {
		t.Fatalf("source leg chartOfAccounts = %q, want %q", got, wantSource)
	}

	if got := send.Distribute.To[0].ChartOfAccounts; got != wantDestination {
		t.Fatalf("distribute leg chartOfAccounts = %q, want %q", got, wantDestination)
	}
}

// TestFeeEstimateFacade_GoldenRequestBody pins the estimate request body against
// a hand-written payload. The estimate reuses the transaction leg types, so any
// change to their serialization moves this endpoint too — and the quote it
// returns drives real fee-bearing transactions. The leg identity is accountAlias,
// matching the ledger DTO the engine unmarshals into
// (components/ledger/pkg/feeshared/model.FeeEstimate embeds
// pkg/mtransaction.Transaction, whose FromTo carries only accountAlias); money
// rides as decimal strings; a nil source/distribute is omitted, never null.
//
// The golden is an EXACT whole-body comparison, so it is also the midaz v4
// contract rail: the absent ledgerId key is asserted by construction — a body that
// reintroduces it fails here, and the server would reject it with 400 (closed
// schema).
func TestFeeEstimateFacade_GoldenRequestBody(t *testing.T) {
	want := map[string]any{
		"packageId": feeEstimatePackageID,
		"transaction": map[string]any{
			"description": "estimate",
			"send": map[string]any{
				"asset": "BRL",
				"value": "100.00",
				"source": map[string]any{"from": []any{map[string]any{
					"accountAlias": "@source",
					"amount":       map[string]any{"asset": "BRL", "value": "100.00"},
				}}},
				"distribute": map[string]any{"to": []any{map[string]any{
					"accountAlias": "@dest",
					"amount":       map[string]any{"asset": "BRL", "value": "100.00"},
				}}},
			},
		},
	}

	var gotBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":"Successfully estimated fee.","feesApplied":null}`))
	}))
	defer srv.Close()

	if _, err := newTestFeeEstimateFacade(t, srv).EstimateFee(
		context.Background(), feeEstimateOrgID, feeEstimateLedgerID, feeEstimateInput()); err != nil {
		t.Fatalf("EstimateFee: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(gotBody, &got); err != nil {
		t.Fatalf("request body is not a JSON object: %v (%s)", err, gotBody)
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("estimate request body is not the golden payload\n got: %s\nwant: %v", gotBody, want)
	}
}

// TestFeeEstimateFacade_GoldenRequestBodyNumericValueAndShareLeg pins the two
// estimate inputs where the leg struct tags and the leg mappers DISAGREE — the
// only reason the request is well formed is that the leg types marshal through
// their mappers:
//
//   - a NUMERIC Value. Every Value field is `any`, so a caller may hand over an
//     int or a float; the mapper renders money as a decimal STRING, while the
//     tags would ship a JSON number and reopen a float hop on the money path.
//   - a leg priced by Share instead of Amount. The mapper omits the amount key,
//     while the tags would ship amount:{"asset":"","value":null} next to the
//     share, which the /transactions/json contract rejects.
//
// The pre-existing golden uses decimal strings and full amount legs — inputs
// where tags and mappers happen to agree — so it cannot see either regression.
func TestFeeEstimateFacade_GoldenRequestBodyNumericValueAndShareLeg(t *testing.T) {
	input := &models.FeeEstimateInput{
		PackageID: feeEstimatePackageID,
		Transaction: models.FeeEstimateTransactionInput{
			Description: "estimate",
			Send: &models.SendInput{
				Asset: "BRL",
				Value: 100,
				Source: &models.SourceInput{
					From: []models.FromToInput{
						{AccountAlias: "@source", Amount: models.AmountInput{Asset: "BRL", Value: 100}},
					},
				},
				Distribute: &models.DistributeInput{
					To: []models.FromToInput{
						{AccountAlias: "@dest", Share: &models.Share{Percentage: 100}},
					},
				},
			},
		},
	}

	want := map[string]any{
		"packageId": feeEstimatePackageID,
		"transaction": map[string]any{
			"description": "estimate",
			"send": map[string]any{
				"asset": "BRL",
				"value": "100",
				"source": map[string]any{"from": []any{map[string]any{
					"accountAlias": "@source",
					"amount":       map[string]any{"asset": "BRL", "value": "100"},
				}}},
				"distribute": map[string]any{"to": []any{map[string]any{
					"accountAlias": "@dest",
					"share":        map[string]any{"percentage": float64(100)},
				}}},
			},
		},
	}

	var gotBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":"Successfully estimated fee.","feesApplied":null}`))
	}))
	defer srv.Close()

	if _, err := newTestFeeEstimateFacade(t, srv).EstimateFee(
		context.Background(), feeEstimateOrgID, feeEstimateLedgerID, input); err != nil {
		t.Fatalf("EstimateFee: %v", err)
	}

	if !strings.Contains(string(gotBody), `"value":"100"`) {
		t.Errorf("body = %s, want a numeric Value rendered as the decimal string \"100\"", gotBody)
	}

	var got map[string]any
	if err := json.Unmarshal(gotBody, &got); err != nil {
		t.Fatalf("request body is not a JSON object: %v (%s)", err, gotBody)
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("estimate request body is not the golden payload\n got: %s\nwant: %v", gotBody, want)
	}
}

// TestFeeEstimateFacade_NoRules is the critical branch: a 2xx with feesApplied
// null (no fee/gratuity rules matched) is a SUCCESS, not an error. The facade
// must return (resp, nil) with FeesApplied == nil and the message intact.
func TestFeeEstimateFacade_NoRules(t *testing.T) {
	resp := `{"message":"No fee or gratuity rules were found for the given parameters.","feesApplied":null}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(resp))
	}))
	defer srv.Close()

	out, err := newTestFeeEstimateFacade(t, srv).EstimateFee(context.Background(), feeEstimateOrgID, feeEstimateLedgerID, feeEstimateInput())
	if err != nil {
		t.Fatalf("EstimateFee no-rules must NOT error: %v", err)
	}
	if out.FeesApplied != nil {
		t.Fatalf("FeesApplied = %+v, want nil", out.FeesApplied)
	}
	if !strings.Contains(out.Message, "No fee or gratuity rules") {
		t.Fatalf("Message = %q", out.Message)
	}
}

// TestFeeEstimateFacade_AppliedNilSend is the pointer nil-safety guard: a 2xx
// whose feesApplied is populated but transaction.send is null must decode without
// panicking (FeeAdjustedTransaction.Send is a *pointer) and return the result with
// a nil Send.
func TestFeeEstimateFacade_AppliedNilSend(t *testing.T) {
	resp := `{"message":"Successfully estimated fee.","feesApplied":{` +
		`"ledgerId":"` + feeEstimateLedgerID + `",` +
		`"transaction":{"description":"estimate","send":null}}}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(resp))
	}))
	defer srv.Close()

	out, err := newTestFeeEstimateFacade(t, srv).EstimateFee(context.Background(), feeEstimateOrgID, feeEstimateLedgerID, feeEstimateInput())
	if err != nil {
		t.Fatalf("EstimateFee with null send must NOT error: %v", err)
	}
	if out.FeesApplied == nil {
		t.Fatalf("FeesApplied nil, want populated result")
	}
	if out.FeesApplied.LedgerID != feeEstimateLedgerID {
		t.Fatalf("LedgerID = %q", out.FeesApplied.LedgerID)
	}
	if out.FeesApplied.Transaction.Send != nil {
		t.Fatalf("Send = %+v, want nil (null send decoded to nil pointer)", out.FeesApplied.Transaction.Send)
	}
}

// TestFeeEstimateFacade_ErrorDecodes asserts a non-2xx maps to *errors.Error
// with RFC 9457 fields + request-ID correlation.
func TestFeeEstimateFacade_ErrorDecodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-est-422")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"code":"LEDGER-0088","title":"Unprocessable","status":422}`))
	}))
	defer srv.Close()

	_, err := newTestFeeEstimateFacade(t, srv).EstimateFee(context.Background(), feeEstimateOrgID, feeEstimateLedgerID, feeEstimateInput())
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "LEDGER-0088" || sdkErr.RequestID != "req-est-422" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestFeeEstimateFacade_WriteReplaySafe is the 401-replay guard: the request
// body must survive a token-refresh replay intact (rewindable writeJSON body).
func TestFeeEstimateFacade_WriteReplaySafe(t *testing.T) {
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
		_, _ = w.Write([]byte(`{"message":"No fee or gratuity rules were found for the given parameters.","feesApplied":null}`))
	}))
	defer srv.Close()

	_, err := newTestFeeEstimateFacade(t, srv).EstimateFee(context.Background(), feeEstimateOrgID, feeEstimateLedgerID, feeEstimateInput())
	if err != nil {
		t.Fatalf("EstimateFee with one 401 refresh: %v", err)
	}
	if attempts < 2 {
		t.Fatalf("attempts = %d, want >= 2", attempts)
	}
	if !strings.Contains(replayed, `"packageId":"`+feeEstimatePackageID+`"`) {
		t.Fatalf("replayed body = %q, want full JSON", replayed)
	}
	// The replayed body must satisfy the same contract as the first attempt.
	requireNoLedgerIDInRequestBody(t, replayed)
}

// TestFeeEstimateFacade_Validation rejects bad input before any request leaves.
func TestFeeEstimateFacade_Validation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		t.Fatal("no request should reach the server on validation failure")
	}))
	defer srv.Close()

	facade := newTestFeeEstimateFacade(t, srv)

	if _, err := facade.EstimateFee(context.Background(), feeEstimateOrgID, feeEstimateLedgerID, &models.FeeEstimateInput{}); err == nil {
		t.Fatal("EstimateFee with empty input must fail validation")
	}
}

// TestFeeEstimateFacade_LedgerIsPathOnly is the midaz v4 contract rail on the
// estimate: the ledger scopes the request through the URL alone and the body must
// carry NO ledgerId. The server removed the field and closed the schema
// (additionalProperties: false), so a body still carrying it is rejected with 400
// and every fee quote dies with it.
func TestFeeEstimateFacade_LedgerIsPathOnly(t *testing.T) {
	var gotPath, body string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":"no rules matched"}`))
	}))
	defer srv.Close()

	if _, err := newTestFeeEstimateFacade(t, srv).EstimateFee(context.Background(), feeEstimateOrgID, feeEstimateLedgerID, feeEstimateInput()); err != nil {
		t.Fatalf("EstimateFee: %v", err)
	}

	if gotPath != feeEstimateBase() {
		t.Fatalf("path = %q, want %q (the ledger scopes the request through the URL)", gotPath, feeEstimateBase())
	}

	requireNoLedgerIDInRequestBody(t, body)
}

func newTestFeeEstimateFacade(t *testing.T, srv *httptest.Server) *feeEstimateFacade {
	t.Helper()
	return newFeeEstimateFacade(newTestLedgerClient(t, srv))
}

// capturedFeeEstimateWithFeeList is the 200 body a local Midaz ledger (develop,
// contract of 4.6.0) served on 2026-12-01 to an estimate of 100 against a
// package with a flat fee of 2, compacted to one line with the server's key
// order: feesApplied with the fee legs and fees with one charged item.
const capturedFeeEstimateWithFeeList = `{"message":"Successfully estimated fee.","feesApplied":{"ledgerId":"01a232d4-9d4e-7285-bffa-c97c4a8b9d58","transaction":{"description":"captura 11066: estimate","metadata":{"packageAppliedID":"01a232d4-9e3c-717a-a36e-2bfcef9a3174","tarifa":"pacote"},"send":{"asset":"BRL","value":"102","source":{"from":[{"accountAlias":"@alice-1796149124","amount":{"asset":"BRL","value":"100","overdraftAmount":"0"},"chartOfAccounts":"","metadata":null},{"accountAlias":"@alice-1796149124","amount":{"asset":"BRL","value":"2","overdraftAmount":"0"},"chartOfAccounts":"","metadata":{"feeLeg":"true"}}]},"distribute":{"to":[{"accountAlias":"@bob-1796149124","amount":{"asset":"BRL","value":"100","overdraftAmount":"0"},"chartOfAccounts":"","metadata":null},{"accountAlias":"@fees-1796149124","amount":{"asset":"BRL","value":"2","overdraftAmount":"0"},"chartOfAccounts":"","metadata":{"feeLeg":"true","source":"@alice-1796149124"}}]}}}},"fees":{"items":[{"feeKey":"tarifaFixa","label":"Tarifa fixa","source":"package","assetCode":"BRL","amount":"2","deductible":false,"outcome":"charged","packageId":"01a232d4-9e3c-717a-a36e-2bfcef9a3174"}]}}`

// TestFeeEstimateFacade_FeesList pins estimate-com-tarifa through the facade:
// the captured fees.items reaches the caller in the shape of a transaction
// fee item, while the request keeps the method, path and body it always had.
func TestFeeEstimateFacade_FeesList(t *testing.T) {
	wantBody := map[string]any{
		"packageId": feeEstimatePackageID,
		"transaction": map[string]any{
			"description": "estimate",
			"send": map[string]any{
				"asset": "BRL",
				"value": "100.00",
				"source": map[string]any{"from": []any{map[string]any{
					"accountAlias": "@source",
					"amount":       map[string]any{"asset": "BRL", "value": "100.00"},
				}}},
				"distribute": map[string]any{"to": []any{map[string]any{
					"accountAlias": "@dest",
					"amount":       map[string]any{"asset": "BRL", "value": "100.00"},
				}}},
			},
		},
	}

	var (
		method, path string
		gotBody      []byte
		calls        int
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		method, path = r.Method, r.URL.Path
		gotBody, _ = io.ReadAll(r.Body)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(capturedFeeEstimateWithFeeList))
	}))
	defer srv.Close()

	out, err := newTestFeeEstimateFacade(t, srv).EstimateFee(
		context.Background(), feeEstimateOrgID, feeEstimateLedgerID, feeEstimateInput())
	if err != nil {
		t.Fatalf("EstimateFee: %v", err)
	}

	if calls != 1 || method != http.MethodPost || path != feeEstimateBase() {
		t.Fatalf("requests = %d, last %s %s, want one POST %s", calls, method, path, feeEstimateBase())
	}

	var got map[string]any
	if err := json.Unmarshal(gotBody, &got); err != nil {
		t.Fatalf("request body is not a JSON object: %v (%s)", err, gotBody)
	}

	if !reflect.DeepEqual(got, wantBody) {
		t.Fatalf("estimate request body changed\n got: %s\nwant: %v", gotBody, wantBody)
	}

	if out.Message != "Successfully estimated fee." {
		t.Fatalf("Message = %q, want the served message", out.Message)
	}

	if out.FeesApplied == nil || out.FeesApplied.LedgerID != "01a232d4-9d4e-7285-bffa-c97c4a8b9d58" {
		t.Fatalf("FeesApplied = %+v, want the served projection", out.FeesApplied)
	}

	want := &models.FeeEstimateFees{Items: []models.TransactionFeeItem{{
		FeeKey:    "tarifaFixa",
		Label:     "Tarifa fixa",
		Source:    models.TransactionFeeSourcePackage,
		AssetCode: "BRL",
		Amount:    "2",
		Outcome:   models.TransactionFeeOutcomeCharged,
		PackageID: "01a232d4-9e3c-717a-a36e-2bfcef9a3174",
	}}}

	if !reflect.DeepEqual(out.Fees, want) {
		t.Fatalf("Fees = %+v, want %+v", out.Fees, want)
	}
}
