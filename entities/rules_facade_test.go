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
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/gentracer"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry"
)

const ruleID = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"

// ruleJSON is a canonical server rule body, camelCase with the ruleId identity.
func ruleJSON(id, status string) string {
	return `{"ruleId":"` + id + `","name":"block-high-value","expression":"transaction.amount > 1000",` +
		`"action":"DENY","status":"` + status + `","scopes":[{"transactionType":"PIX"}],` +
		`"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"}`
}

// TestRulesFacade_Create201 guards the raw 2xx gate. The server returns 201 on
// create and the generated CreateRuleResp parser is status-exact, so the facade
// MUST route through the raw call + 2xx success gate rather than depend on one
// exact success status.
func TestRulesFacade_Create201(t *testing.T) {
	var method, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated) // 201, not 200
		_, _ = w.Write([]byte(ruleJSON(ruleID, "DRAFT")))
	}))
	defer srv.Close()

	rule, err := newTestRulesFacade(t, srv).Create(context.Background(),
		models.NewCreateRuleInput("block-high-value", "transaction.amount > 1000", models.RuleActionDeny))
	if err != nil {
		t.Fatalf("Create @201: %v", err)
	}
	if method != http.MethodPost || path != "/v1/rules" {
		t.Fatalf("create req = %s %s, want POST /v1/rules", method, path)
	}
	if rule == nil || rule.ID != ruleID {
		t.Fatalf("Create @201 returned %+v, want a decoded rule with ID %s", rule, ruleID)
	}
}

// TestRulesFacade_ListFlatEnvelope is the load-bearing envelope red. The tracer
// serializes lists as the FLAT {rules:[...],nextCursor} envelope, not
// {items,pagination}. A straight json.Unmarshal into models.ListResponse[Rule]
// reads Items from the "items" key only and yields EMPTY Items. The facade MUST
// map the domain-keyed envelope so Items is non-empty.
func TestRulesFacade_ListFlatEnvelope(t *testing.T) {
	body := `{"rules":[` + ruleJSON(ruleID, "ACTIVE") + `],"hasMore":false,"nextCursor":""}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	page, err := newTestRulesFacade(t, srv).List(context.Background(), models.RulesListOpts{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("List Items = %d, want 1 (flat {rules:[...]} envelope must map to Items)", len(page.Items))
	}
	if page.Items[0].ID != ruleID || page.Items[0].Status != "ACTIVE" {
		t.Fatalf("List Items[0] = %+v", page.Items[0])
	}
}

// TestRulesFacade_PagesCursorStop chains two cursor pages and stops on an empty
// nextCursor, asserting the cursor advances and exactly two requests are made. A
// loop that never advanced the cursor or never stopped on "" would loop forever.
func TestRulesFacade_PagesCursorStop(t *testing.T) {
	page1 := `{"rules":[` + ruleJSON("11111111-1111-1111-1111-111111111111", "ACTIVE") + `],"hasMore":true,"nextCursor":"c2"}`
	page2 := `{"rules":[` + ruleJSON("22222222-2222-2222-2222-222222222222", "ACTIVE") + `],"hasMore":false,"nextCursor":""}`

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

	all, err := CollectAll(newTestRulesFacade(t, srv).ListAll(context.Background(), models.RulesListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1},
	}))
	if err != nil {
		t.Fatalf("CollectAll: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("collected %d rules, want 2", len(all))
	}
	if len(cursors) != 2 || cursors[0] != "" || cursors[1] != "c2" {
		t.Fatalf("cursor chain = %v, want ['' 'c2'] and exactly 2 requests", cursors)
	}
}

// TestRulesFacade_PagesCtxCancel proves a cancelled context terminates iteration
// with the context error before any request.
func TestRulesFacade_PagesCtxCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"rules":[],"nextCursor":""}`))
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := CollectAll(newTestRulesFacade(t, srv).ListAll(ctx, models.RulesListOpts{}))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// TestRulesFacade_Delete204 proves delete succeeds on a 204 no-body response with
// nothing to decode.
func TestRulesFacade_Delete204(t *testing.T) {
	var method, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	if err := newTestRulesFacade(t, srv).Delete(context.Background(), ruleID); err != nil {
		t.Fatalf("Delete @204: %v", err)
	}
	if method != http.MethodDelete || path != "/v1/rules/"+ruleID {
		t.Fatalf("delete req = %s %s, want DELETE /v1/rules/%s", method, path, ruleID)
	}
}

// TestRulesFacade_Lifecycle proves each body-less state transition POSTs the
// right path and decodes the 200 rule body.
func TestRulesFacade_Lifecycle(t *testing.T) {
	tests := []struct {
		name     string
		call     func(f *rulesFacade) (*models.Rule, error)
		wantPath string
		status   string
	}{
		{"activate", func(f *rulesFacade) (*models.Rule, error) { return f.Activate(context.Background(), ruleID) }, "/v1/rules/" + ruleID + "/activate", "ACTIVE"},
		{"deactivate", func(f *rulesFacade) (*models.Rule, error) { return f.Deactivate(context.Background(), ruleID) }, "/v1/rules/" + ruleID + "/deactivate", "INACTIVE"},
		{"draft", func(f *rulesFacade) (*models.Rule, error) { return f.Draft(context.Background(), ruleID) }, "/v1/rules/" + ruleID + "/draft", "DRAFT"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var method, path string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				method, path = r.Method, r.URL.Path
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(ruleJSON(ruleID, tt.status)))
			}))
			defer srv.Close()

			rule, err := tt.call(newTestRulesFacade(t, srv))
			if err != nil {
				t.Fatalf("%s: %v", tt.name, err)
			}
			if method != http.MethodPost || path != tt.wantPath {
				t.Fatalf("%s req = %s %s, want POST %s", tt.name, method, path, tt.wantPath)
			}
			if rule == nil || rule.Status != tt.status {
				t.Fatalf("%s returned %+v, want status %s", tt.name, rule, tt.status)
			}
		})
	}
}

// TestRulesFacade_Update proves the PATCH omit-unset body reaches the server and
// the 200 rule decodes.
func TestRulesFacade_Update(t *testing.T) {
	var method, path, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(ruleJSON(ruleID, "DRAFT")))
	}))
	defer srv.Close()

	_, err := newTestRulesFacade(t, srv).Update(context.Background(), ruleID,
		models.NewUpdateRuleInput().WithExpression("transaction.amount > 2000"))
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if method != http.MethodPatch || path != "/v1/rules/"+ruleID {
		t.Fatalf("update req = %s %s, want PATCH /v1/rules/%s", method, path, ruleID)
	}
	if !strings.Contains(body, `"expression"`) || strings.Contains(body, `"name"`) {
		t.Fatalf("update body = %q, want only the set expression field", body)
	}
}

// TestRulesFacade_Error maps a non-2xx problem+json into *errors.Error with the
// server request-ID threaded through.
func TestRulesFacade_Error(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-rule-422")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"code":"TRACER-0009","title":"Invalid","status":422}`))
	}))
	defer srv.Close()

	_, err := newTestRulesFacade(t, srv).Get(context.Background(), ruleID)
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "TRACER-0009" || sdkErr.RequestID != "req-rule-422" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestRulesFacade_ListError maps a non-2xx problem+json from the LIST endpoint
// into *errors.Error with the APICode and server request-ID extracted. This
// exercises List's own DecodeProblemJSON branch — distinct from the decodeOne
// path Get uses in TestRulesFacade_Error.
func TestRulesFacade_ListError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-rule-list-422")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"code":"TRACER-0011","title":"Invalid","status":422}`))
	}))
	defer srv.Close()

	_, err := newTestRulesFacade(t, srv).List(context.Background(), models.RulesListOpts{})
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "TRACER-0011" || sdkErr.RequestID != "req-rule-list-422" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestRulesFacade_ListMalformedBody proves a 200 whose body is not valid JSON
// for the flat {rules:[...]} envelope surfaces as a typed response-decode error
// rather than an empty page or a panic.
//
// The class is a RESPONSE DECODE error, not an internal one: the server
// answered and the SDK could not read the answer, which is a different fact
// from "the SDK is broken" and is what a caller needs in order to decide
// whether to reconcile.
func TestRulesFacade_ListMalformedBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"rules": not-valid-json`))
	}))
	defer srv.Close()

	_, err := newTestRulesFacade(t, srv).List(context.Background(), models.RulesListOpts{})
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.Code != sdkerrors.CodeResponseDecode {
		t.Fatalf("error code = %q, want %q (malformed body must be a response-decode error)", sdkErr.Code, sdkerrors.CodeResponseDecode)
	}
}

// TestRulesFacade_ValidateBeforeWire proves bad input is rejected before any
// round trip (no server contact).
func TestRulesFacade_ValidateBeforeWire(t *testing.T) {
	var hit bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hit = true
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	f := newTestRulesFacade(t, srv)

	if _, err := f.Create(context.Background(), models.NewCreateRuleInput("r", "amount > 1", "MAYBE")); err == nil {
		t.Fatalf("bad action should be rejected before the wire")
	}
	if _, err := f.Create(context.Background(), models.NewCreateRuleInput("r", "  ", models.RuleActionAllow)); err == nil {
		t.Fatalf("empty expression should be rejected before the wire")
	}
	if hit {
		t.Fatalf("validation failures must not contact the server")
	}
}

// TestRulesFacade_CreateExpressionLiteralSendsOnce pins the 0606 refusal of
// Midaz 4.7.0 and later: the create is sent once with the body the SDK always
// sent, the server detail reaches the caller unchanged, and IsExpressionLiteral
// names the code on a validation error. The body is the problem+json the
// Tracer renders for a timestamp getter called without a zone.
func TestRulesFacade_CreateExpressionLiteralSendsOnce(t *testing.T) {
	const detail = `The expression compares with a literal that never matches, or reads a time without a zone. ` +
		`Detail: getHours() without a time zone reads UTC; pass the zone, e.g. getHours("America/Sao_Paulo")`

	// \u003e is how encoding/json writes >.
	const wantBody = `{"name":"night-pix","expression":"transaction.timestamp.getHours() \u003e= 22","action":"DENY"}`

	problem, err := json.Marshal(map[string]any{
		"type": "https://errors.lerian.studio/v1/0606", "title": "Expression Literal", "status": http.StatusBadRequest,
		"detail": detail, "code": "0606", "entityType": "Rule",
	})
	require.NoError(t, err)

	var calls int
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write(problem)
	}))
	t.Cleanup(srv.Close)

	_, err = newRulesFacade(newRetryingTestTracerClient(t, srv), true).Create(context.Background(),
		models.NewCreateRuleInput("night-pix", "transaction.timestamp.getHours() >= 22", models.RuleActionDeny))
	require.Error(t, err)
	// One request because the retry layer never resends an HTTP 400; 0606 gets
	// no special treatment.
	assert.Equal(t, 1, calls)
	assert.Equal(t, wantBody, string(body))

	var sdkErr *sdkerrors.Error
	require.ErrorAs(t, err, &sdkErr)
	assert.True(t, sdkerrors.IsExpressionLiteral(err))
	assert.Equal(t, sdkerrors.APICodeExpressionLiteral, sdkErr.APICode)
	assert.Equal(t, sdkerrors.CategoryValidation, sdkErr.Category)
	assert.True(t, sdkerrors.IsValidationError(err))
	assert.False(t, sdkErr.Retryable())
	assert.Contains(t, err.Error(), detail)
}

func newTestRulesFacade(t *testing.T, srv *httptest.Server) *rulesFacade {
	t.Helper()
	return newRulesFacade(newTestTracerClient(t, srv), true)
}

// newTestTracerClient builds a tracer plane client pointed at the test server
// with a static Bearer token. Shared by the Phase 4 tracer-facade tests.
func newTestTracerClient(t *testing.T, srv *httptest.Server) *gentracer.ClientWithResponses {
	t.Helper()

	return newTracerClientWithRetry(t, srv, planeTestRetryOptions())
}

// tracerTestRetries is the retry budget of newRetryingTestTracerClient: a
// retried request reaches the server 1+tracerTestRetries times.
const tracerTestRetries = 2

// newRetryingTestTracerClient is newTestTracerClient with the retry layer ON:
// the production retryable set (retry.DefaultOptions) with tracerTestRetries
// retries and 1 ms delays, so a test can prove which statuses are re-sent.
func newRetryingTestTracerClient(t *testing.T, srv *httptest.Server) *gentracer.ClientWithResponses {
	t.Helper()

	opts := *retry.DefaultOptions()
	opts.MaxRetries = tracerTestRetries
	opts.InitialDelay = time.Millisecond
	opts.MaxDelay = time.Millisecond
	opts.JitterFactor = 0

	return newTracerClientWithRetry(t, srv, opts)
}

func newTracerClientWithRetry(t *testing.T, srv *httptest.Server, opts retry.Options) *gentracer.ClientWithResponses {
	t.Helper()

	planes, err := newPlaneClients(planeClientsConfig{
		ledgerURL: srv.URL,
		tracerURL: srv.URL + "/v1",
		auth: authRoundTripperConfig{
			tokenProvider: func(context.Context) (string, error) { return "tok-1", nil },
		},
		httpClient:   srv.Client(),
		retryOptions: opts,
	})
	if err != nil {
		t.Fatalf("newPlaneClients: %v", err)
	}

	return planes.Tracer
}

// countTracerRequests runs call through a retrying tracer client against a
// server that answers every request with status, contentType and body, and
// returns how many requests reached the server with the error call returned.
func countTracerRequests(t *testing.T, status int, contentType, body string, call func(*gentracer.ClientWithResponses) error) (int, error) {
	t.Helper()

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	err := call(newRetryingTestTracerClient(t, srv))

	return int(hits.Load()), err
}

// assertRetryLayerActive is the control for the "a 4xx read is not retried"
// assertions: the same call through the same retrying client is re-sent on a
// 503, so a single request on a 4xx is the retry layer's decision, not a
// client with retries off.
func assertRetryLayerActive(t *testing.T, call func(*gentracer.ClientWithResponses) error) {
	t.Helper()

	hits, err := countTracerRequests(t, http.StatusServiceUnavailable, "application/problem+json",
		`{"code":"TRACER-0503","title":"Service Unavailable","status":503}`, call)
	if err == nil || hits != 1+tracerTestRetries {
		t.Fatalf("503 control: %d requests (err %v), want %d: the retry layer must be active", hits, err, 1+tracerTestRetries)
	}
}

// wireScopeBefore is the scope develop put on the wire for wireFullScope before
// Scope.Scheme existed, recorded from the rules and limits create/update bodies.
const wireScopeBefore = `{"accountId":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","merchantId":"ffffffff-ffff-ffff-ffff-ffffffffffff",` +
	`"portfolioId":"66666666-7777-8888-9999-000000000000","segmentId":"11111111-2222-3333-4444-555555555555",` +
	`"subType":"INSTANT","transactionType":"PIX"}`

// wireFullScope sets every Scope field except Scheme, which the caller adds.
func wireFullScope(scheme *string) models.Scope {
	return models.Scope{
		AccountID: strPtr(valAccountID), MerchantID: strPtr(valMatchedID), PortfolioID: strPtr(valPortfolioX),
		SegmentID: strPtr(valSegmentID), SubType: strPtr("INSTANT"), TransactionType: strPtr("PIX"), Scheme: scheme,
	}
}

// wireScopeWithSchemeTED is wireScopeBefore with scheme TED in the generated
// key order.
func wireScopeWithSchemeTED() string {
	return strings.Replace(wireScopeBefore, `"portfolioId":"66666666-7777-8888-9999-000000000000",`,
		`"portfolioId":"66666666-7777-8888-9999-000000000000","scheme":"TED",`, 1)
}

// bodyRecorder is an httptest server that records the last request body and
// answers every request with the given JSON.
func bodyRecorder(t *testing.T, response string) (*httptest.Server, *[]byte) {
	t.Helper()

	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(srv.Close)

	return srv, &body
}

// TestRulesFacade_ScopeSchemeWire pins the rule bodies on the wire: without
// Scheme they are byte for byte the develop bodies, with Scheme the scope
// carries it. It also proves Get and List read scheme back from the server.
func TestRulesFacade_ScopeSchemeWire(t *testing.T) {
	const (
		createBefore = `{"name":"block-high-value","description":"blocks","expression":"transaction.amount \u003e 1000","action":"DENY","scopes":[` + wireScopeBefore + `]}`
		updateBefore = `{"name":"renamed","scopes":[` + wireScopeBefore + `]}`
	)

	srv, body := bodyRecorder(t, ruleJSON(ruleID, "DRAFT"))
	f := newTestRulesFacade(t, srv)
	ted := "TED"

	tests := []struct {
		name string
		call func() error
		want string
	}{
		{"create without scheme", func() error {
			_, err := f.Create(context.Background(), models.NewCreateRuleInput("block-high-value", "transaction.amount > 1000", models.RuleActionDeny).
				WithDescription("blocks").WithScope(wireFullScope(nil)))
			return err
		}, createBefore},
		{"update without scheme", func() error {
			_, err := f.Update(context.Background(), ruleID, models.NewUpdateRuleInput().WithName("renamed").WithScopes([]models.Scope{wireFullScope(nil)}))
			return err
		}, updateBefore},
		{"create with scheme", func() error {
			_, err := f.Create(context.Background(), models.NewCreateRuleInput("block-high-value", "transaction.amount > 1000", models.RuleActionDeny).
				WithDescription("blocks").WithScope(wireFullScope(&ted)))
			return err
		}, strings.Replace(createBefore, wireScopeBefore, wireScopeWithSchemeTED(), 1)},
		{"update with scheme", func() error {
			_, err := f.Update(context.Background(), ruleID, models.NewUpdateRuleInput().WithName("renamed").WithScopes([]models.Scope{wireFullScope(&ted)}))
			return err
		}, strings.Replace(updateBefore, wireScopeBefore, wireScopeWithSchemeTED(), 1)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); err != nil {
				t.Fatalf("call: %v", err)
			}
			if !bytes.Equal(*body, []byte(tt.want)) {
				t.Fatalf("request body:\n got %s\nwant %s", *body, tt.want)
			}
		})
	}

	withScheme := strings.Replace(ruleJSON(ruleID, "ACTIVE"), `"scopes":[{"transactionType":"PIX"}]`, `"scopes":[{"scheme":"TED","transactionType":"PIX"}]`, 1)
	readSrv, _ := bodyRecorder(t, withScheme)
	listSrv, _ := bodyRecorder(t, `{"rules":[`+withScheme+`],"nextCursor":""}`)

	rule, err := newTestRulesFacade(t, readSrv).Get(context.Background(), ruleID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	page, err := newTestRulesFacade(t, listSrv).List(context.Background(), models.RulesListOpts{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("List Items = %d, want 1", len(page.Items))
	}

	for name, r := range map[string]models.Rule{"Get": *rule, "List": page.Items[0]} {
		if len(r.Scopes) != 1 || r.Scopes[0].Scheme == nil || *r.Scopes[0].Scheme != "TED" ||
			r.Scopes[0].TransactionType == nil || *r.Scopes[0].TransactionType != "PIX" {
			t.Fatalf("%s scopes = %+v, want scheme TED and transactionType PIX", name, r.Scopes)
		}
	}
}

// listQueryCase is one list call checked against the raw query it put on the
// wire. want is compared byte for byte; wantValues, when set, is compared as
// parsed values instead, for combinations whose key order is the generator's.
type listQueryCase struct {
	name       string
	call       func(*httptest.Server) error
	want       string
	wantValues url.Values
}

// runListQueryCases runs each case against a server that records the raw query
// and answers with the given empty list body.
func runListQueryCases(t *testing.T, emptyList string, cases []listQueryCase) {
	t.Helper()

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var raw string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw = r.URL.RawQuery
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(emptyList))
			}))
			defer srv.Close()

			if err := tc.call(srv); err != nil {
				t.Fatalf("List: %v", err)
			}

			if tc.wantValues == nil {
				if raw != tc.want {
					t.Fatalf("query:\n got %q\nwant %q", raw, tc.want)
				}

				return
			}

			got, err := url.ParseQuery(raw)
			if err != nil {
				t.Fatalf("parse query %q: %v", raw, err)
			}
			if !reflect.DeepEqual(got, tc.wantValues) {
				t.Fatalf("query values:\n got %v\nwant %v", got, tc.wantValues)
			}
		})
	}
}

// withQueryParam parses a recorded raw query and adds key=value to it.
func withQueryParam(t *testing.T, raw string, pairs ...string) url.Values {
	t.Helper()

	values, err := url.ParseQuery(raw)
	if err != nil {
		t.Fatalf("parse recorded query %q: %v", raw, err)
	}

	for i := 0; i+1 < len(pairs); i += 2 {
		values.Set(pairs[i], pairs[i+1])
	}

	return values
}

// assertSchemeRefusedByServer proves a 400 the server returns for a scheme out
// of its format comes back as *errors.Error classified as a validation error,
// carrying the upstream status and code, and is sent once by a client whose
// retry layer is on (assertRetryLayerActive is the control).
func assertSchemeRefusedByServer(t *testing.T, call func(*gentracer.ClientWithResponses) error) {
	t.Helper()

	hits, err := countTracerRequests(t, http.StatusBadRequest, "application/problem+json",
		`{"code":"TRACER-0400","title":"Bad Request","status":400,"detail":"invalid scheme"}`, call)

	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T (%v), want *errors.Error", err, err)
	}
	if !sdkerrors.IsValidationError(err) || sdkErr.APICode != "TRACER-0400" {
		t.Fatalf("decoded error = %+v, want a validation error with code TRACER-0400", sdkErr)
	}
	if got, ok := sdkerrors.ActualHTTPStatus(err); !ok || got != http.StatusBadRequest {
		t.Fatalf("upstream status = %d (%v), want 400", got, ok)
	}
	if hits != 1 {
		t.Fatalf("server hits = %d, want 1 (a 4xx read is not retried)", hits)
	}

	assertRetryLayerActive(t, call)
}

// rulesQueryAllBefore is the query develop sent for rulesOptsAll, recorded from
// the wire before the scheme filter existed.
const rulesQueryAllBefore = `name=block&status=ACTIVE&action=DENY&account_id=aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa` +
	`&segment_id=11111111-2222-3333-4444-555555555555&portfolio_id=66666666-7777-8888-9999-000000000000` +
	`&merchant_id=ffffffff-ffff-ffff-ffff-ffffffffffff&transaction_type=PIX&sub_type=INSTANT` +
	`&limit=25&cursor=cur-1&sort_by=name&sort_order=desc`

// rulesOptsAll sets every rules list option that existed before scheme.
func rulesOptsAll() models.RulesListOpts {
	return models.RulesListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 25, Cursor: "cur-1", SortDirection: models.SortDescending},
		SortBy:         "name",
		Filters: models.RulesFilters{
			Name: "block", Status: "ACTIVE", Action: "DENY", AccountID: valAccountID, SegmentID: valSegmentID,
			PortfolioID: valPortfolioX, MerchantID: valMatchedID, TransactionType: "PIX", SubType: "INSTANT",
		},
	}
}

// TestRulesFacade_ListParamMapping proves the scheme filter reaches the wire
// verbatim only when set, that the query without it is the one develop sent,
// and that the server's 400 for a bad scheme is classified.
func TestRulesFacade_ListParamMapping(t *testing.T) {
	list := func(opts models.RulesListOpts) func(*httptest.Server) error {
		return func(srv *httptest.Server) error {
			_, err := newTestRulesFacade(t, srv).List(context.Background(), opts)
			return err
		}
	}

	withScheme := func(scheme string) models.RulesListOpts {
		opts := rulesOptsAll()
		opts.Filters.Scheme = scheme

		return opts
	}

	runListQueryCases(t, `{"rules":[],"nextCursor":""}`, []listQueryCase{
		{name: "no filter is unchanged", call: list(models.RulesListOpts{}), want: ""},
		{name: "existing filters are unchanged", call: list(rulesOptsAll()), want: rulesQueryAllBefore},
		{name: "scheme alone, verbatim", call: list(models.RulesListOpts{Filters: models.RulesFilters{Scheme: "pix"}}), want: "scheme=pix"},
		{name: "scheme with the existing filters", call: list(withScheme("PIX")), wantValues: withQueryParam(t, rulesQueryAllBefore, "scheme", "PIX")},
	})

	t.Run("server refuses the scheme", func(t *testing.T) {
		assertSchemeRefusedByServer(t, func(c *gentracer.ClientWithResponses) error {
			_, err := newRulesFacade(c, true).List(context.Background(), models.RulesListOpts{Filters: models.RulesFilters{Scheme: "P I X"}})
			return err
		})
	})
}
