// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/gentracer"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/shopspring/decimal"
)

const (
	validationID  = "dddddddd-dddd-dddd-dddd-dddddddddddd"
	valRequestID  = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"
	valAccountID  = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	valLimitID    = "cccccccc-cccc-cccc-cccc-cccccccccccc"
	valMatchedID  = "ffffffff-ffff-ffff-ffff-ffffffffffff"
	valSegmentID  = "11111111-2222-3333-4444-555555555555"
	valPortfolioX = "66666666-7777-8888-9999-000000000000"
	// bigMoney is larger than any float64 can hold exactly — its round trip
	// proves money never touches binary floating point.
	bigMoney       = "79228162514264337593543950335.75"
	limitAmountStr = "50000000000000000000.123456789"
	usageStr       = "12345678901234567890.987654321"
	attemptStr     = "1000000000000000000.5"
)

// limitUsageJSON is a canonical LimitUsageDetail wire body with the money triple
// as quoted strings (swaggertype:"string" on the server).
func limitUsageJSON() string {
	return `{"limitId":"` + valLimitID + `","limitAmount":"` + limitAmountStr + `",` +
		`"currentUsage":"` + usageStr + `","attemptedAmount":"` + attemptStr + `",` +
		`"exceeded":true,"period":"DAILY","scope":"account"}`
}

// validationResponseJSON is a canonical ValidationResponse (the POST verdict).
func validationResponseJSON(decision string) string {
	return `{"decision":"` + decision + `","reason":"matched",` +
		`"matchedRuleIds":["` + valMatchedID + `"],"evaluatedRuleIds":["` + valMatchedID + `"],` +
		`"limitUsageDetails":[` + limitUsageJSON() + `],` +
		`"processingTimeMs":2.5,"totalRulesLoaded":3,"truncated":false,` +
		`"validationId":"` + validationID + `","requestId":"` + valRequestID + `",` +
		`"evaluatedAt":"2026-01-01T00:00:00Z"}`
}

// transactionValidationJSON is a canonical stored record (the Get body).
func transactionValidationJSON() string {
	return `{"validationId":"` + validationID + `","requestId":"` + valRequestID + `",` +
		`"decision":"DENY","reason":"limit exceeded","amount":"` + bigMoney + `","asset":"USD",` +
		`"transactionType":"PIX",` +
		`"account":{"accountId":"` + valAccountID + `","status":"ACTIVE","type":"deposit"},` +
		`"matchedRuleIds":["` + valMatchedID + `"],"evaluatedRuleIds":["` + valMatchedID + `"],` +
		`"limitUsageDetails":[` + limitUsageJSON() + `],` +
		`"processingTimeMs":2.5,"totalRulesLoaded":3,"truncated":false,` +
		`"transactionTimestamp":"2026-01-01T00:00:00Z","createdAt":"2026-01-01T00:00:00Z"}`
}

// validationSummaryJSON is a canonical list item.
func validationSummaryJSON(id string) string {
	return `{"validationId":"` + id + `","accountId":"` + valAccountID + `",` +
		`"segmentId":"` + valSegmentID + `","portfolioId":"` + valPortfolioX + `",` +
		`"amount":"` + bigMoney + `","asset":"USD","decision":"ALLOW","reason":"ok",` +
		`"transactionType":"CARD","matchedRuleIds":["` + valMatchedID + `"],` +
		`"exceededLimitIds":["` + valLimitID + `"],"processingTimeMs":1.1,` +
		`"createdAt":"2026-01-01T00:00:00Z"}`
}

func validInput() *models.ValidateTransactionInput {
	return models.NewValidateTransactionInput(
		valRequestID,
		decimal.RequireFromString(bigMoney),
		"USD",
		"2026-01-01T00:00:00Z",
		models.AccountContext{AccountID: valAccountID, Status: "ACTIVE", Type: "deposit"},
	)
}

// evaluators are the two verdict writes; they share input, decode and errors and differ only in path.
type evaluator struct {
	name, path string
	call       func(*validationsFacade, context.Context, *models.ValidateTransactionInput) (*models.ValidationResponse, error)
}

var evaluators = []evaluator{
	{"Evaluate", "/v1/validations", (*validationsFacade).Evaluate},
	{"EvaluateRulesOnly", "/v1/validations/rules-only", (*validationsFacade).EvaluateRulesOnly},
}

// TestValidationsFacade_Evaluate200and201 is the load-bearing raw-gate red. The
// server returns 200 on an idempotent replay and 201 on a new verdict, but the
// generated ValidateTransactionResp parser only fills JSON200 on an exact 200.
// A WithResponse-based Evaluate drops the 201 body. The facade MUST route the
// write through the raw call + 2xx success gate so BOTH statuses decode, WITHOUT
// surfacing the 200/201 distinction to the caller.
func TestValidationsFacade_Evaluate200and201(t *testing.T) {
	for _, ev := range evaluators {
		for _, status := range []int{http.StatusOK, http.StatusCreated} {
			t.Run(ev.name+"/"+http.StatusText(status), func(t *testing.T) { assertEvaluateDecodes(t, ev, status) })
		}
	}
}

func assertEvaluateDecodes(t *testing.T, ev evaluator, status int) {
	t.Helper()

	var method, path, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(validationResponseJSON("DENY")))
	}))
	defer srv.Close()

	resp, err := ev.call(newTestValidationsFacade(t, srv), context.Background(), validInput())
	if err != nil {
		t.Fatalf("%s @%d: %v", ev.name, status, err)
	}
	if method != http.MethodPost || path != ev.path {
		t.Fatalf("%s req = %s %s, want POST %s", ev.name, method, path, ev.path)
	}
	if resp == nil || resp.Decision != "DENY" || resp.ValidationID != validationID {
		t.Fatalf("%s @%d returned %+v", ev.name, status, resp)
	}
	// Money is a quoted string on the wire (never a JSON number).
	if !strings.Contains(body, `"amount":"`+bigMoney+`"`) {
		t.Fatalf("request body amount not a quoted decimal string: %q", body)
	}
}

// TestValidationsFacade_EvaluateRulesOnlyRefused pins that a Tracer without the route (404, 405)
// comes back as *errors.Error carrying the upstream status.
func TestValidationsFacade_EvaluateRulesOnlyRefused(t *testing.T) {
	for _, tt := range []struct {
		status      int
		contentType string
		body        string
	}{
		{http.StatusNotFound, "text/plain; charset=utf-8", "Cannot POST /v1/validations/rules-only"},
		{http.StatusMethodNotAllowed, "text/plain; charset=utf-8", "Method Not Allowed"},
	} {
		t.Run(http.StatusText(tt.status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tt.contentType)
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			resp, err := newTestValidationsFacade(t, srv).EvaluateRulesOnly(context.Background(), validInput())
			var sdkErr *sdkerrors.Error
			if resp != nil || !errors.As(err, &sdkErr) {
				t.Fatalf("got (%+v, %T %v), want (nil, *errors.Error)", resp, err, err)
			}
			if got, ok := sdkerrors.ActualHTTPStatus(err); !ok || got != tt.status {
				t.Fatalf("upstream status = %d (%v), want %d", got, ok, tt.status)
			}
		})
	}
}

// TestValidationsFacade_EvaluateMoneyDecimal proves the verdict's
// LimitUsageDetails money triple (limitAmount/currentUsage/attemptedAmount)
// decodes with EXACT decimal precision on the POST /v1/validations path — each
// value exceeds float64's exact range, so a float path would corrupt it. The
// Get path is covered by TestValidationsFacade_MoneyDecimal; this guards the
// Evaluate response decode.
func TestValidationsFacade_EvaluateMoneyDecimal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(validationResponseJSON("DENY")))
	}))
	defer srv.Close()

	resp, err := newTestValidationsFacade(t, srv).Evaluate(context.Background(), validInput())
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	if len(resp.LimitUsageDetails) != 1 {
		t.Fatalf("LimitUsageDetails = %d, want 1", len(resp.LimitUsageDetails))
	}
	d := resp.LimitUsageDetails[0]
	if d.LimitAmount.String() != limitAmountStr || d.CurrentUsage.String() != usageStr || d.AttemptedAmount.String() != attemptStr {
		t.Fatalf("money triple lost precision: got {%s, %s, %s}", d.LimitAmount, d.CurrentUsage, d.AttemptedAmount)
	}
}

// TestValidationsFacade_MoneyDecimal proves the Amount and the LimitUsageDetail
// triple round-trip as exact decimals with no float loss. bigMoney exceeds
// float64's exact range, so an accidental float path would corrupt it.
func TestValidationsFacade_MoneyDecimal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(transactionValidationJSON()))
	}))
	defer srv.Close()

	rec, err := newTestValidationsFacade(t, srv).Get(context.Background(), validationID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	if !rec.Amount.Equal(decimal.RequireFromString(bigMoney)) || rec.Amount.String() != bigMoney {
		t.Fatalf("Amount = %s, want exact %s", rec.Amount, bigMoney)
	}
	if len(rec.LimitUsageDetails) != 1 {
		t.Fatalf("LimitUsageDetails = %d, want 1", len(rec.LimitUsageDetails))
	}
	d := rec.LimitUsageDetails[0]
	if d.LimitAmount.String() != limitAmountStr || d.CurrentUsage.String() != usageStr || d.AttemptedAmount.String() != attemptStr {
		t.Fatalf("limit triple lost precision: got {%s, %s, %s}", d.LimitAmount, d.CurrentUsage, d.AttemptedAmount)
	}
}

// TestValidationsFacade_ListFlatEnvelope is the load-bearing envelope red. The
// tracer serializes the list as {transactionValidations:[...],nextCursor}. A
// straight json.Unmarshal into models.ListResponse reads Items only from the
// "items" key and yields EMPTY Items. The facade MUST map the domain-keyed
// envelope (correct key: transactionValidations) so Items is non-empty.
func TestValidationsFacade_ListFlatEnvelope(t *testing.T) {
	body := `{"transactionValidations":[` + validationSummaryJSON(validationID) + `],"hasMore":false,"nextCursor":""}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	page, err := newTestValidationsFacade(t, srv).List(context.Background(), models.ValidationsListOpts{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("List Items = %d, want 1 (flat {transactionValidations:[...]} must map to Items)", len(page.Items))
	}
	item := page.Items[0]
	if item.ValidationID != validationID || item.Decision != "ALLOW" {
		t.Fatalf("List Items[0] = %+v", item)
	}
	if !item.Amount.Equal(decimal.RequireFromString(bigMoney)) {
		t.Fatalf("list item Amount = %s, want %s", item.Amount, bigMoney)
	}
}

// TestValidationsFacade_ListParamMapping proves every field listValidationsParams
// maps reaches the wire under the correct query key. Guards against a copy-paste
// mis-map (e.g. AccountID written to matched_rule_id) silently returning the wrong
// protection records. Dates are RFC3339 (the tracer server strict-parses them so).
func TestValidationsFacade_ListParamMapping(t *testing.T) {
	var q url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"transactionValidations":[],"nextCursor":""}`))
	}))
	defer srv.Close()

	opts := models.ValidationsListOpts{
		CursorListOpts: models.CursorListOpts{
			Limit:         25,
			Cursor:        "cur-1",
			SortDirection: models.SortDescending,
			StartDate:     "2026-01-01T00:00:00Z",
			EndDate:       "2026-01-31T23:59:59Z",
		},
		SortBy: "processing_time_ms",
		Filters: models.ValidationsFilters{
			Decision:        "DENY",
			AccountID:       valAccountID,
			MatchedRuleID:   valMatchedID,
			ExceededLimitID: valLimitID,
			SegmentID:       valSegmentID,
			PortfolioID:     valPortfolioX,
			TransactionType: "CARD",
			Scheme:          "CARD",
			TransactionID:   v46TransactionID,
		},
	}

	if _, err := newTestValidationsFacade(t, srv).List(context.Background(), opts); err != nil {
		t.Fatalf("List: %v", err)
	}

	for key, want := range map[string]string{
		"limit":             "25",
		"cursor":            "cur-1",
		"sort_order":        "desc",
		"sort_by":           "processing_time_ms",
		"start_date":        "2026-01-01T00:00:00Z",
		"end_date":          "2026-01-31T23:59:59Z",
		"decision":          "DENY",
		"account_id":        valAccountID,
		"matched_rule_id":   valMatchedID,
		"exceeded_limit_id": valLimitID,
		"segment_id":        valSegmentID,
		"portfolio_id":      valPortfolioX,
		"transaction_type":  "CARD",
		"scheme":            "CARD",
		"transaction_id":    v46TransactionID,
	} {
		if got := q.Get(key); got != want {
			t.Fatalf("query %s = %q, want %q", key, got, want)
		}
	}
}

// TestValidationsFacade_PagesCursorStop chains two cursor pages, stops on an
// empty nextCursor, and asserts the cursor advances across exactly two requests.
func TestValidationsFacade_PagesCursorStop(t *testing.T) {
	page1 := `{"transactionValidations":[` + validationSummaryJSON("11111111-1111-1111-1111-111111111111") + `],"hasMore":true,"nextCursor":"c2"}`
	page2 := `{"transactionValidations":[` + validationSummaryJSON("22222222-2222-2222-2222-222222222222") + `],"hasMore":false,"nextCursor":""}`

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

	all, err := CollectAll(newTestValidationsFacade(t, srv).ListAll(context.Background(), models.ValidationsListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1},
	}))
	if err != nil {
		t.Fatalf("CollectAll: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("collected %d validations, want 2", len(all))
	}
	if len(cursors) != 2 || cursors[0] != "" || cursors[1] != "c2" {
		t.Fatalf("cursor chain = %v, want ['' 'c2'] and exactly 2 requests", cursors)
	}
}

// TestValidationsFacade_PagesCtxCancel proves a cancelled context terminates
// iteration with the context error before any request.
func TestValidationsFacade_PagesCtxCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"transactionValidations":[],"nextCursor":""}`))
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := CollectAll(newTestValidationsFacade(t, srv).ListAll(ctx, models.ValidationsListOpts{}))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// TestValidationsFacade_Get decodes the full stored record, including the
// account context and the decision.
func TestValidationsFacade_Get(t *testing.T) {
	var method, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(transactionValidationJSON()))
	}))
	defer srv.Close()

	rec, err := newTestValidationsFacade(t, srv).Get(context.Background(), validationID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if method != http.MethodGet || path != "/v1/validations/"+validationID {
		t.Fatalf("get req = %s %s, want GET /v1/validations/%s", method, path, validationID)
	}
	if rec.ValidationID != validationID || rec.Decision != "DENY" || rec.Account.AccountID != valAccountID {
		t.Fatalf("Get returned %+v", rec)
	}
}

// TestValidationsFacade_ValidateBeforeWire proves bad input is rejected before
// any round trip (no server contact).
func TestValidationsFacade_ValidateBeforeWire(t *testing.T) {
	var hit bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hit = true
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	f := newTestValidationsFacade(t, srv)
	acct := models.AccountContext{AccountID: valAccountID, Status: "ACTIVE", Type: "deposit"}

	bad := []struct {
		name  string
		input *models.ValidateTransactionInput
	}{
		{"zero amount", models.NewValidateTransactionInput(valRequestID, decimal.Zero, "USD", "2026-01-01T00:00:00Z", acct)},
		{"negative amount", models.NewValidateTransactionInput(valRequestID, decimal.RequireFromString("-1"), "USD", "2026-01-01T00:00:00Z", acct)},
		{"bad asset", models.NewValidateTransactionInput(valRequestID, decimal.NewFromInt(1), "US", "2026-01-01T00:00:00Z", acct)},
		{"empty requestId", models.NewValidateTransactionInput("  ", decimal.NewFromInt(1), "USD", "2026-01-01T00:00:00Z", acct)},
		{"empty organization", validInput().WithOrganizationID("")},
		{"missing account", models.NewValidateTransactionInput(valRequestID, decimal.NewFromInt(1), "USD", "2026-01-01T00:00:00Z", models.AccountContext{})},
	}
	for _, ev := range evaluators {
		for _, tt := range bad {
			if _, err := ev.call(f, context.Background(), tt.input); err == nil {
				t.Fatalf("%s %s: want validation error before the wire", ev.name, tt.name)
			}
		}
	}
	if hit {
		t.Fatalf("validation failures must not contact the server")
	}
}

// TestValidationsFacade_Error maps a non-2xx problem+json from Get into
// *errors.Error with the server request-ID threaded through.
func TestValidationsFacade_Error(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-val-404")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":"TRACER-0020","title":"Not Found","status":404}`))
	}))
	defer srv.Close()

	_, err := newTestValidationsFacade(t, srv).Get(context.Background(), validationID)
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "TRACER-0020" || sdkErr.RequestID != "req-val-404" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestValidationsFacade_ListError maps a non-2xx problem+json from the LIST
// endpoint into *errors.Error — exercising List's own DecodeProblemJSON branch,
// distinct from the decodeOne path Get uses.
func TestValidationsFacade_ListError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-val-list-422")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"code":"TRACER-0021","title":"Invalid","status":422}`))
	}))
	defer srv.Close()

	_, err := newTestValidationsFacade(t, srv).List(context.Background(), models.ValidationsListOpts{})
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "TRACER-0021" || sdkErr.RequestID != "req-val-list-422" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestValidationsFacade_ListMalformedBody proves a 200 whose body is not valid
// JSON for the flat envelope surfaces as a typed response-decode error.
//
// The class is a RESPONSE DECODE error, not an internal one: the server
// answered and the SDK could not read the answer, which is a different fact
// from "the SDK is broken" and is what a caller needs in order to decide
// whether to reconcile.
func TestValidationsFacade_ListMalformedBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"transactionValidations": not-json`))
	}))
	defer srv.Close()

	_, err := newTestValidationsFacade(t, srv).List(context.Background(), models.ValidationsListOpts{})
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.Code != sdkerrors.CodeResponseDecode {
		t.Fatalf("error code = %q, want %q", sdkErr.Code, sdkerrors.CodeResponseDecode)
	}
}

func newTestValidationsFacade(t *testing.T, srv *httptest.Server) *validationsFacade {
	t.Helper()
	return newValidationsFacade(newTestTracerClient(t, srv))
}

// Tracer 4.6.0 decision-field fixtures. Every value is non-zero and distinct so
// a field the facade drops or mis-maps cannot pass as a deliberate empty.
const (
	v46OrgID         = "0a0a0a0a-0a0a-4a0a-8a0a-0a0a0a0a0a0a"
	v46LedgerID      = "1b1b1b1b-1b1b-4b1b-8b1b-1b1b1b1b1b1b"
	v46TransactionID = "2c2c2c2c-2c2c-4c2c-8c2c-2c2c2c2c2c2c"
	v46PolicyID      = "3d3d3d3d-3d3d-4d3d-8d3d-3d3d3d3d3d3d"
	v46BindingID     = "6a6a6a6a-6a6a-4a6a-8a6a-6a6a6a6a6a6a"
	v46SourceAmount  = "12345678901234567890.123456789"
)

// v46DecisionJSON renders the 4.6.0 decision block (no surrounding braces) with
// the per-record outcome and instruction source.
func v46DecisionJSON(outcome, instructionSource string) string {
	return `"organizationId":"` + v46OrgID + `","ledgerId":"` + v46LedgerID + `",` +
		`"transactionId":"` + v46TransactionID + `","outcome":"` + outcome + `",` +
		`"instructionSource":"` + instructionSource + `","scheme":"TED",` +
		`"policies":[{"policyId":"` + v46PolicyID + `","revision":4,"controls":[` +
		`{"control":"LIMITS","verdict":"DENY","instruction":"ENFORCE","effect":"REFUSE",` +
		`"decidedBy":["` + valLimitID + `"],"bindingId":"` + v46BindingID + `"}]}],` +
		`"sources":[{"accountId":"` + valAccountID + `","accountType":"deposit",` +
		`"segmentId":"` + valSegmentID + `","portfolioId":"` + valPortfolioX + `",` +
		`"amount":"` + v46SourceAmount + `","decision":"DENY",` +
		`"matchedRuleIds":["` + valMatchedID + `"],"exceededLimitIds":["` + valLimitID + `"]}]`
}

// withV46Decision splices the 4.6.0 decision block into a canonical record body.
func withV46Decision(body, outcome, instructionSource string) string {
	return strings.TrimSuffix(body, "}") + "," + v46DecisionJSON(outcome, instructionSource) + "}"
}

// v46Read is the read side of the 4.6.0 block, shared by Get and List items.
type v46Read struct {
	OrganizationID, LedgerID, TransactionID, Outcome, InstructionSource *string
	Scheme                                                              string
	Policies                                                            []models.PolicyEvaluation
	Sources                                                             []models.ValidationSource
}

func derefOrMissing(p *string) string {
	if p == nil {
		return "<nil>"
	}

	return *p
}

// assertV46Read checks every 4.6.0 field reached the public model unchanged.
func assertV46Read(t *testing.T, got v46Read, outcome, instructionSource string) {
	t.Helper()

	for name, pair := range map[string][2]string{
		"organizationId":    {derefOrMissing(got.OrganizationID), v46OrgID},
		"ledgerId":          {derefOrMissing(got.LedgerID), v46LedgerID},
		"transactionId":     {derefOrMissing(got.TransactionID), v46TransactionID},
		"outcome":           {derefOrMissing(got.Outcome), outcome},
		"instructionSource": {derefOrMissing(got.InstructionSource), instructionSource},
		"scheme":            {got.Scheme, "TED"},
	} {
		if pair[0] != pair[1] {
			t.Fatalf("%s = %q, want %q", name, pair[0], pair[1])
		}
	}

	if len(got.Policies) != 1 || got.Policies[0].PolicyID != v46PolicyID || got.Policies[0].Revision != 4 ||
		len(got.Policies[0].Controls) != 1 {
		t.Fatalf("policies = %+v", got.Policies)
	}

	c := got.Policies[0].Controls[0]
	if c.Control != "LIMITS" || c.Verdict != "DENY" || c.Instruction != "ENFORCE" || c.Effect != "REFUSE" ||
		len(c.DecidedBy) != 1 || c.DecidedBy[0] != valLimitID || derefOrMissing(c.BindingID) != v46BindingID {
		t.Fatalf("control = %+v", c)
	}

	if len(got.Sources) != 1 {
		t.Fatalf("sources = %+v, want 1", got.Sources)
	}

	s := got.Sources[0]
	if s.AccountID != valAccountID || derefOrMissing(s.AccountType) != "deposit" ||
		derefOrMissing(s.SegmentID) != valSegmentID || derefOrMissing(s.PortfolioID) != valPortfolioX ||
		s.Amount.String() != v46SourceAmount || derefOrMissing(s.Decision) != "DENY" ||
		len(s.MatchedRuleIDs) != 1 || s.MatchedRuleIDs[0] != valMatchedID ||
		len(s.ExceededLimitIDs) != 1 || s.ExceededLimitIDs[0] != valLimitID {
		t.Fatalf("source = %+v", s)
	}
}

// TestValidationsFacade_GetV46DecisionFields proves Get carries every Tracer
// 4.6.0 field to the public record, and that a pre-4.6.0 body still decodes
// with the new fields at the zero value and the existing ones intact.
func TestValidationsFacade_GetV46DecisionFields(t *testing.T) {
	tests := []struct {
		name string
		body string
		want func(t *testing.T, rec *models.TransactionValidation)
	}{
		{"4.6.0 record", withV46Decision(transactionValidationJSON(), "REFUSE", "FALLBACK"), func(t *testing.T, rec *models.TransactionValidation) {
			t.Helper()
			assertV46Read(t, v46Read{rec.OrganizationID, rec.LedgerID, rec.TransactionID, rec.Outcome, rec.InstructionSource, rec.Scheme, rec.Policies, rec.Sources}, "REFUSE", "FALLBACK")
		}},
		{"pre-4.6.0 record", transactionValidationJSON(), func(t *testing.T, rec *models.TransactionValidation) {
			t.Helper()
			if rec.OrganizationID != nil || rec.LedgerID != nil || rec.TransactionID != nil || rec.Outcome != nil ||
				rec.InstructionSource != nil || rec.Scheme != "" || rec.Policies != nil || rec.Sources != nil {
				t.Fatalf("pre-4.6.0 record decoded non-zero 4.6.0 fields: %+v", rec)
			}
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			rec, err := newTestValidationsFacade(t, srv).Get(context.Background(), validationID)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			if rec.ValidationID != validationID || rec.Decision != "DENY" || rec.TransactionType != "PIX" ||
				rec.Account.AccountID != valAccountID || rec.Amount.String() != bigMoney {
				t.Fatalf("existing fields lost: %+v", rec)
			}
			tt.want(t, rec)
		})
	}
}

// TestValidationsFacade_ListV46DecisionFields proves each List item carries its
// own 4.6.0 fields (distinct outcome and instruction source per item) and that
// the server cursor still reaches Pagination.NextCursor.
func TestValidationsFacade_ListV46DecisionFields(t *testing.T) {
	const otherID = "22222222-2222-2222-2222-222222222222"

	body := `{"transactionValidations":[` +
		withV46Decision(validationSummaryJSON(validationID), "REFUSE", "FALLBACK") + `,` +
		withV46Decision(validationSummaryJSON(otherID), "PROCEED", "BINDING") +
		`],"hasMore":true,"nextCursor":"cur-v46"}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	page, err := newTestValidationsFacade(t, srv).List(context.Background(), models.ValidationsListOpts{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if page.Pagination.NextCursor != "cur-v46" {
		t.Fatalf("NextCursor = %q, want cur-v46", page.Pagination.NextCursor)
	}
	if len(page.Items) != 2 {
		t.Fatalf("List Items = %d, want 2", len(page.Items))
	}

	for i, want := range []struct{ id, outcome, source string }{
		{validationID, "REFUSE", "FALLBACK"},
		{otherID, "PROCEED", "BINDING"},
	} {
		item := page.Items[i]
		if item.ValidationID != want.id || item.AccountID != valAccountID || !item.Amount.Equal(decimal.RequireFromString(bigMoney)) {
			t.Fatalf("Items[%d] existing fields = %+v", i, item)
		}
		assertV46Read(t, v46Read{item.OrganizationID, item.LedgerID, item.TransactionID, item.Outcome, item.InstructionSource, item.Scheme, item.Policies, item.Sources}, want.outcome, want.source)
	}
}

// Request bodies Evaluate and EvaluateRulesOnly sent on develop before the
// Tracer 4.6.0 read fields were added, recorded from the wire. The read fields
// live on the response models only; these pin that the request side did not move.
const (
	evaluateBodyMinimal = `{"requestId":"eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee","amount":"79228162514264337593543950335.75",` +
		`"asset":"USD","transactionTimestamp":"2026-01-01T00:00:00Z",` +
		`"account":{"accountId":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","status":"ACTIVE","type":"deposit"}}`
	evaluateBodyFull = `{"requestId":"eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee","amount":"79228162514264337593543950335.75",` +
		`"asset":"USD","transactionTimestamp":"2026-01-01T00:00:00Z",` +
		`"account":{"accountId":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","status":"ACTIVE","type":"deposit"},` +
		`"segment":{"segmentId":"11111111-2222-3333-4444-555555555555","name":"Retail","metadata":{"tier":"gold"}},` +
		`"portfolio":{"portfolioId":"66666666-7777-8888-9999-000000000000","name":"Private"},` +
		`"merchant":{"merchantId":"ffffffff-ffff-ffff-ffff-ffffffffffff","category":"5411","country":"BR","name":"Padaria","metadata":{"mcc":"5411"}},` +
		`"transactionType":"PIX","subType":"INSTANT","metadata":{"attempt":2,"channel":"mobile"}}`
)

// fullValidInput is validInput with every optional party and field set.
func fullValidInput() *models.ValidateTransactionInput {
	segName, pfName := "Retail", "Private"

	return validInput().
		WithSegment(models.SegmentContext{SegmentID: valSegmentID, Name: &segName, Metadata: map[string]any{"tier": "gold"}}).
		WithPortfolio(models.PortfolioContext{PortfolioID: valPortfolioX, Name: &pfName}).
		WithMerchant(models.MerchantContext{MerchantID: valMatchedID, Category: "5411", Country: "BR", Name: "Padaria", Metadata: map[string]any{"mcc": "5411"}}).
		WithTransactionType("PIX").
		WithSubType("INSTANT").
		WithMetadata(map[string]any{"channel": "mobile", "attempt": 2})
}

// TestValidationsFacade_EvaluateBodyUnchanged pins, byte for byte, the request
// body both verdict writes send for an input already in use before the 4.6.0
// read fields, together with the method and path.
//
//nolint:revive // cognitive-complexity: two verdict writes times two inputs, each subtest with its own server closure; the complexity is the table, not branching logic. Matches the repo's per-test convention.
func TestValidationsFacade_EvaluateBodyUnchanged(t *testing.T) {
	inputs := []struct {
		name  string
		input func() *models.ValidateTransactionInput
		want  string
	}{
		{"minimal", validInput, evaluateBodyMinimal},
		{"every optional field", fullValidInput, evaluateBodyFull},
	}

	for _, ev := range evaluators {
		for _, in := range inputs {
			t.Run(ev.name+"/"+in.name, func(t *testing.T) {
				var method, path string
				var body []byte
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					method, path = r.Method, r.URL.Path
					body, _ = io.ReadAll(r.Body)
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusCreated)
					_, _ = w.Write([]byte(validationResponseJSON("ALLOW")))
				}))
				defer srv.Close()

				if _, err := ev.call(newTestValidationsFacade(t, srv), context.Background(), in.input()); err != nil {
					t.Fatalf("%s: %v", ev.name, err)
				}
				if method != http.MethodPost || path != ev.path {
					t.Fatalf("req = %s %s, want POST %s", method, path, ev.path)
				}
				if !bytes.Equal(body, []byte(in.want)) {
					t.Fatalf("request body changed:\n got %s\nwant %s", body, in.want)
				}
			})
		}
	}
}

// validationsQueryAllBefore is the query develop sent for validationsOptsAll,
// recorded from the wire before the scheme and transaction_id filters existed.
const validationsQueryAllBefore = `limit=25&cursor=cur-1&sort_by=processing_time_ms&sort_order=desc` +
	`&start_date=2026-01-01T00%3A00%3A00Z&end_date=2026-01-31T23%3A59%3A59Z&decision=DENY` +
	`&account_id=aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa&matched_rule_id=ffffffff-ffff-ffff-ffff-ffffffffffff` +
	`&exceeded_limit_id=cccccccc-cccc-cccc-cccc-cccccccccccc&segment_id=11111111-2222-3333-4444-555555555555` +
	`&portfolio_id=66666666-7777-8888-9999-000000000000&transaction_type=CARD`

// validationsOptsAll sets every validations list option that existed before
// scheme and transaction_id.
func validationsOptsAll() models.ValidationsListOpts {
	return models.ValidationsListOpts{
		CursorListOpts: models.CursorListOpts{
			Limit: 25, Cursor: "cur-1", SortDirection: models.SortDescending,
			StartDate: "2026-01-01T00:00:00Z", EndDate: "2026-01-31T23:59:59Z",
		},
		SortBy: "processing_time_ms",
		Filters: models.ValidationsFilters{
			Decision: "DENY", AccountID: valAccountID, MatchedRuleID: valMatchedID, ExceededLimitID: valLimitID,
			SegmentID: valSegmentID, PortfolioID: valPortfolioX, TransactionType: "CARD",
		},
	}
}

// TestValidationsFacade_ListParamMappingSchemeAndTransactionID proves scheme
// and transaction_id reach the wire only when set (scheme verbatim), that the
// query without them is the one develop sent, that an invalid transaction id is
// refused before any request, and that the server's 400 for a bad scheme is
// classified.
func TestValidationsFacade_ListParamMappingSchemeAndTransactionID(t *testing.T) {
	list := func(opts models.ValidationsListOpts) func(*httptest.Server) error {
		return func(srv *httptest.Server) error {
			_, err := newTestValidationsFacade(t, srv).List(context.Background(), opts)
			return err
		}
	}

	withFilters := func(scheme, transactionID string) models.ValidationsListOpts {
		opts := validationsOptsAll()
		opts.Filters.Scheme = scheme
		opts.Filters.TransactionID = transactionID

		return opts
	}

	upperTransactionID := strings.ToUpper(v46TransactionID)

	runListQueryCases(t, `{"transactionValidations":[],"nextCursor":""}`, []listQueryCase{
		{name: "no filter is unchanged", call: list(models.ValidationsListOpts{}), want: ""},
		{name: "existing filters are unchanged", call: list(validationsOptsAll()), want: validationsQueryAllBefore},
		{name: "scheme alone, verbatim", call: list(models.ValidationsListOpts{Filters: models.ValidationsFilters{Scheme: "pix"}}), want: "scheme=pix"},
		{name: "transaction id alone", call: list(models.ValidationsListOpts{Filters: models.ValidationsFilters{TransactionID: v46TransactionID}}), want: "transaction_id=" + v46TransactionID},
		{name: "upper-case transaction id accepted", call: list(models.ValidationsListOpts{Filters: models.ValidationsFilters{TransactionID: upperTransactionID}}), want: "transaction_id=" + upperTransactionID},
		{name: "scheme and transaction id with the existing filters", call: list(withFilters("CARD", v46TransactionID)),
			wantValues: withQueryParam(t, validationsQueryAllBefore, "scheme", "CARD", "transaction_id", v46TransactionID)},
	})

	t.Run("invalid transaction id refused before the wire", func(t *testing.T) {
		var hit bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hit = true
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		for _, bad := range []string{"not-a-uuid", strings.ReplaceAll(v46TransactionID, "-", ""), "   ", v46TransactionID + "0"} {
			err := list(models.ValidationsListOpts{Filters: models.ValidationsFilters{TransactionID: bad}})(srv)

			var sdkErr *sdkerrors.Error
			if !errors.As(err, &sdkErr) || sdkErr.Code != sdkerrors.CodeValidation || !sdkerrors.IsValidationError(err) {
				t.Fatalf("TransactionID %q: err = %v, want *errors.Error code %q", bad, err, sdkerrors.CodeValidation)
			}
		}
		if hit {
			t.Fatalf("an invalid transaction id must not contact the server")
		}
	})

	t.Run("server refuses the scheme", func(t *testing.T) {
		assertSchemeRefusedByServer(t, func(c *gentracer.ClientWithResponses) error {
			_, err := newValidationsFacade(c).List(context.Background(), models.ValidationsListOpts{Filters: models.ValidationsFilters{Scheme: "P I X"}})
			return err
		})
	})
}

// TestValidationsFacade_ListParamMappingSchemeAcrossPages proves scheme and
// decision ride on every cursor page, with the cursor still advancing.
func TestValidationsFacade_ListParamMappingSchemeAcrossPages(t *testing.T) {
	page1 := `{"transactionValidations":[` + validationSummaryJSON("11111111-1111-1111-1111-111111111111") + `],"hasMore":true,"nextCursor":"c2"}`
	page2 := `{"transactionValidations":[` + validationSummaryJSON("22222222-2222-2222-2222-222222222222") + `],"hasMore":false,"nextCursor":""}`

	var queries []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query())
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("cursor") == "c2" {
			_, _ = w.Write([]byte(page2))
		} else {
			_, _ = w.Write([]byte(page1))
		}
	}))
	defer srv.Close()

	all, err := CollectAll(newTestValidationsFacade(t, srv).ListAll(context.Background(), models.ValidationsListOpts{
		Filters: models.ValidationsFilters{Decision: "DENY", Scheme: "TED"},
	}))
	if err != nil {
		t.Fatalf("CollectAll: %v", err)
	}
	if len(all) != 2 || len(queries) != 2 {
		t.Fatalf("collected %d validations over %d requests, want 2 over 2", len(all), len(queries))
	}

	for i, wantCursor := range []string{"", "c2"} {
		q := queries[i]
		if q.Get("scheme") != "TED" || q.Get("decision") != "DENY" || q.Get("cursor") != wantCursor {
			t.Fatalf("request %d query = %v, want scheme TED, decision DENY, cursor %q", i, q, wantCursor)
		}
	}
}

// Fixtures for the reservations of a validation. Every value is non-zero and
// distinct so a field decoded into the wrong slot cannot pass.
const (
	vresID1      = "a1a1a1a1-a1a1-4a1a-8a1a-a1a1a1a1a1a1"
	vresID2      = "b2b2b2b2-b2b2-4b2b-8b2b-b2b2b2b2b2b2"
	vresLimit2   = "c3c3c3c3-c3c3-4c3c-8c3c-c3c3c3c3c3c3"
	vresAmount1  = "79228162514264337593543950335.75"
	vresAmount2  = "0.000000000000000001"
	vresScopeKey = "acct:" + valAccountID + "|seg:" + valSegmentID
)

// validationReservationsJSON is the {reservations:[...]} body with one held and
// one confirmed hold.
func validationReservationsJSON() string {
	return `{"reservations":[` +
		`{"reservationId":"` + vresID1 + `","status":"RESERVED","limitId":"` + valLimitID + `",` +
		`"transactionId":"` + v46TransactionID + `","amount":"` + vresAmount1 + `","scopeKey":"` + vresScopeKey + `",` +
		`"periodKey":"2026-01-15","createdAt":"2026-01-15T10:00:00Z","reservationExpiresAt":"2026-01-15T10:05:00Z"},` +
		`{"reservationId":"` + vresID2 + `","status":"CONFIRMED","limitId":"` + vresLimit2 + `",` +
		`"transactionId":"` + v46TransactionID + `","amount":"` + vresAmount2 + `","scopeKey":"",` +
		`"periodKey":"2026-01","createdAt":"2026-01-15T10:00:01Z","reservationExpiresAt":"2026-01-16T10:00:01Z",` +
		`"confirmedAt":"2026-01-15T10:00:02Z","releasedAt":"2026-01-16T10:00:03Z"}]}`
}

// TestValidationsFacade_ListReservations proves the reservations of a validation
// decode with every field, money as exact decimal, on GET
// /v1/validations/{id}/reservations.
func TestValidationsFacade_ListReservations(t *testing.T) {
	var method, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(validationReservationsJSON()))
	}))
	defer srv.Close()

	got, err := newTestValidationsFacade(t, srv).ListReservations(context.Background(), validationID)
	if err != nil {
		t.Fatalf("ListReservations: %v", err)
	}
	if method != http.MethodGet || path != "/v1/validations/"+validationID+"/reservations" {
		t.Fatalf("req = %s %s, want GET /v1/validations/%s/reservations", method, path, validationID)
	}
	if len(got) != 2 {
		t.Fatalf("reservations = %d, want 2", len(got))
	}

	first, second := got[0], got[1]
	if first.ReservationID != vresID1 || first.Status != "RESERVED" || first.LimitID != valLimitID ||
		first.TransactionID != v46TransactionID || first.Amount.String() != vresAmount1 ||
		first.ScopeKey != vresScopeKey || first.PeriodKey != "2026-01-15" ||
		!first.CreatedAt.Equal(time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)) ||
		!first.ReservationExpiresAt.Equal(time.Date(2026, 1, 15, 10, 5, 0, 0, time.UTC)) ||
		first.ConfirmedAt != nil || first.ReleasedAt != nil {
		t.Fatalf("reservations[0] = %+v", first)
	}
	if second.ReservationID != vresID2 || second.Status != "CONFIRMED" || second.LimitID != vresLimit2 ||
		!second.Amount.Equal(decimal.RequireFromString(vresAmount2)) || second.ScopeKey != "" || second.PeriodKey != "2026-01" ||
		second.ConfirmedAt == nil || !second.ConfirmedAt.Equal(time.Date(2026, 1, 15, 10, 0, 2, 0, time.UTC)) ||
		second.ReleasedAt == nil || !second.ReleasedAt.Equal(time.Date(2026, 1, 16, 10, 0, 3, 0, time.UTC)) {
		t.Fatalf("reservations[1] = %+v", second)
	}
}

// TestValidationsFacade_ListReservationsEmpty proves a validation with no holds
// returns an empty, non-nil slice and no error, whether the server sends an
// empty list or a null one.
func TestValidationsFacade_ListReservationsEmpty(t *testing.T) {
	for _, body := range []string{`{"reservations":[]}`, `{"reservations":null}`} {
		t.Run(body, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()

			got, err := newTestValidationsFacade(t, srv).ListReservations(context.Background(), validationID)
			if err != nil {
				t.Fatalf("ListReservations: %v", err)
			}
			if got == nil || len(got) != 0 {
				t.Fatalf("reservations = %#v, want an empty non-nil slice", got)
			}
		})
	}
}

// TestValidationsFacade_ListReservationsBadID proves an empty id, one with a
// path separator and a dot segment are refused locally, as validation errors,
// before any request.
func TestValidationsFacade_ListReservationsBadID(t *testing.T) {
	var hit bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hit = true
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	f := newTestValidationsFacade(t, srv)
	for _, bad := range []string{"", "   ", validationID + "/x", "..", "../" + validationID} {
		got, err := f.ListReservations(context.Background(), bad)

		var sdkErr *sdkerrors.Error
		if got != nil || !errors.As(err, &sdkErr) || !sdkerrors.IsValidationError(err) {
			t.Fatalf("id %q: got (%v, %T %v), want (nil, validation *errors.Error)", bad, got, err, err)
		}
	}
	if hit {
		t.Fatalf("a bad validation id must not contact the server")
	}
}

// TestValidationsFacade_ListReservationsNotFound proves both 404s come back as
// *errors.Error carrying the upstream status, each sent once by a client whose
// retry layer is on (a 4xx read is not retried; the 503 control proves the
// layer re-sends what it should): the unknown validation (code 0432) classified
// as not found, and a Tracer before 4.6.0 that does not serve the route.
func TestValidationsFacade_ListReservationsNotFound(t *testing.T) {
	listReservations := func(c *gentracer.ClientWithResponses) error {
		got, err := newValidationsFacade(c).ListReservations(context.Background(), validationID)
		if got != nil {
			return fmt.Errorf("got %v, want nil alongside the error: %w", got, err)
		}

		return err
	}

	tests := []struct {
		name        string
		contentType string
		body        string
		wantCode    string
	}{
		{"unknown validation", "application/problem+json", `{"code":"0432","title":"Not Found","status":404,"detail":"validation not found"}`, "0432"},
		{"route not served", "text/plain; charset=utf-8", "Cannot GET /v1/validations/" + validationID + "/reservations", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hits, err := countTracerRequests(t, http.StatusNotFound, tt.contentType, tt.body, listReservations)

			var sdkErr *sdkerrors.Error
			if !errors.As(err, &sdkErr) {
				t.Fatalf("got %T %v, want *errors.Error", err, err)
			}
			if status, ok := sdkerrors.ActualHTTPStatus(err); !ok || status != http.StatusNotFound {
				t.Fatalf("upstream status = %d (%v), want 404", status, ok)
			}
			if !sdkerrors.IsNotFoundError(err) {
				t.Fatalf("err = %+v, want classified as not found", sdkErr)
			}
			if sdkErr.APICode != tt.wantCode {
				t.Fatalf("APICode = %q, want %q", sdkErr.APICode, tt.wantCode)
			}
			if hits != 1 {
				t.Fatalf("server hits = %d, want 1 (a 4xx read is not retried)", hits)
			}
		})
	}

	t.Run("503 control is retried", func(t *testing.T) { assertRetryLayerActive(t, listReservations) })
}
