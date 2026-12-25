// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

// retryEnabledOptions is the retry-enabled variant used ONLY by the composition
// / end-to-end money-write tests. The shared facade harness
// (planeTestRetryOptions) keeps retries OFF for determinism; these tests need
// the engine actually looping.
func retryEnabledOptions(maxRetries int) retry.Options {
	return retry.Options{
		MaxRetries:         maxRetries,
		InitialDelay:       time.Millisecond,
		MaxDelay:           5 * time.Millisecond,
		BackoffFactor:      2.0,
		RetryableHTTPCodes: []int{http.StatusServiceUnavailable, http.StatusGatewayTimeout},
		RetryableErrors:    []string{"i/o timeout"},
	}
}

// TestRetryComposesWithAuthReplay is F2(a): the retry engine and a LIVE auth
// round tripper coexist. Server serves 401 → 503 → 200 to a POST carrying a
// body + X-Idempotency. This locks the money-path invariant three reviewers
// verified by construction but nobody tested: across the auth 401-replay AND
// the engine retry, EVERY wire request carries identical body bytes AND an
// identical X-Idempotency key, and the two layers compose to
// 1 initial + 1 auth-replay + 1 engine-retry = 3 wire requests.
func TestRetryComposesWithAuthReplay(t *testing.T) {
	var (
		mu     sync.Mutex
		bodies [][]byte
		keys   []string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)

		mu.Lock()
		bodies = append(bodies, b)
		keys = append(keys, r.Header.Get(idempotencyHeader))
		n := len(bodies)
		mu.Unlock()

		switch n {
		case 1:
			w.WriteHeader(http.StatusUnauthorized) // triggers auth refresh+replay
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable) // triggers engine retry
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer srv.Close()

	authRT := newAuthRefreshRoundTripper(http.DefaultTransport, authRoundTripperConfig{
		tokenProvider: func(context.Context) (string, error) { return "tok-live", nil },
	})
	rt := newRetryRoundTripper(authRT, retryEnabledOptions(3), nil)

	payload := []byte(`{"amount":100,"asset":"BRL"}`)
	req, _ := http.NewRequest(http.MethodPost, srv.URL, bytes.NewReader(payload))
	req.Header.Set(idempotencyHeader, "key-compose")

	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	defer resp.Body.Close()

	mu.Lock()
	defer mu.Unlock()

	if len(bodies) != 3 {
		t.Fatalf("wire requests = %d, want 3 (1 initial + 1 auth-replay + 1 engine-retry)", len(bodies))
	}

	for i := range bodies {
		if len(bodies[i]) == 0 {
			t.Fatalf("wire %d body is empty (body did not survive retry x auth)", i+1)
		}

		if !bytes.Equal(bodies[i], payload) {
			t.Fatalf("wire %d body = %q, want %q", i+1, bodies[i], payload)
		}

		if keys[i] != "key-compose" {
			t.Fatalf("wire %d X-Idempotency = %q, want key-compose (key mutated across replay/retry)", i+1, keys[i])
		}
	}

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("final status = %d, want 200", resp.StatusCode)
	}
}

// newRetryEnabledTxFacade builds a transactions facade over the REAL plane
// chain (retry RT -> live auth RT -> generated ledger client) with retries
// enabled — the end-to-end money-write harness for F2(b).
func newRetryEnabledTxFacade(t *testing.T, srv *httptest.Server, maxRetries int) *transactionsFacade {
	t.Helper()

	return newTransactionsFacade(newRetryEnabledPlanes(t, srv, maxRetries).Ledger, true)
}

// newRetryEnabledPlanes builds the real plane chain (retry RT -> live auth RT -> generated clients).
func newRetryEnabledPlanes(t *testing.T, srv *httptest.Server, maxRetries int) *PlaneClients {
	t.Helper()

	return newRetryPlanes(t, srv, retryEnabledOptions(maxRetries))
}

// newRetryPlanes builds the real plane chain with the given retry options.
func newRetryPlanes(t *testing.T, srv *httptest.Server, opts retry.Options) *PlaneClients {
	t.Helper()

	planes, err := newPlaneClients(planeClientsConfig{
		ledgerURL: srv.URL,
		tracerURL: srv.URL + "/v1",
		auth: authRoundTripperConfig{
			tokenProvider: func(context.Context) (string, error) { return "tok-live", nil },
		},
		httpClient:   srv.Client(),
		retryOptions: opts,
	})
	if err != nil {
		t.Fatalf("newPlaneClients: %v", err)
	}

	return planes
}

// TestFacadeWriteRetriesWithStableAutoIdempotency is F2(b): a real facade WRITE
// (Transactions.CreateJSON, the auto-idempotent money-write) through the full
// plane chain with retries enabled. Server 503,503,200 → exactly 3 attempts,
// all carrying the SAME auto-GENERATED X-Idempotency key (not an explicit one)
// and identical body. A per-attempt-regenerated key would be a double-charge.
// Each retry fires retry.WithAttemptHook, which callers read to mark a retried
// failure as possibly applied.
func TestFacadeWriteRetriesWithStableAutoIdempotency(t *testing.T) {
	var (
		mu     sync.Mutex
		bodies [][]byte
		keys   []string
		hooks  int
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)

		mu.Lock()
		bodies = append(bodies, b)
		keys = append(keys, r.Header.Get(idempotencyHeader))
		n := len(bodies)
		mu.Unlock()

		if n < 3 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"type":"about:blank","title":"Service Unavailable","status":503}`))

			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(txResponseBody()))
	}))
	defer srv.Close()

	ctx := retry.WithAttemptHook(context.Background(), func(context.Context, int, error, time.Duration) { hooks++ })

	tx, err := newRetryEnabledTxFacade(t, srv, 3).
		CreateJSON(ctx, txOrgID, txLedgerID, sampleTransactionInput())
	if err != nil {
		t.Fatalf("CreateJSON: %v", err)
	}

	if hooks != 2 {
		t.Fatalf("attempt hook fired %d times, want 2 (once per retry)", hooks)
	}

	if tx == nil || tx.ID != txID {
		t.Fatalf("decoded tx = %+v, want id %s", tx, txID)
	}

	mu.Lock()
	defer mu.Unlock()

	if len(bodies) != 3 {
		t.Fatalf("attempts = %d, want 3 (1 + 2 retries)", len(bodies))
	}

	if keys[0] == "" {
		t.Fatalf("attempt 1 carried no auto-generated X-Idempotency key")
	}

	for i := range bodies {
		if keys[i] != keys[0] {
			t.Fatalf("attempt %d X-Idempotency = %q, want %q (auto-gen key must be stable across retries)", i+1, keys[i], keys[0])
		}

		if len(bodies[i]) == 0 || !bytes.Equal(bodies[i], bodies[0]) {
			t.Fatalf("attempt %d body = %q, want identical non-empty %q", i+1, bodies[i], bodies[0])
		}
	}
}

// TestFacadeWritePersistentServerErrorDecodesProblem is F2(b), second half: on
// a persistent 503 the FACADE returns a DECODED problem error (via the real
// decodeOne / readRawResponse path), not a garbled internal error, after the
// retry budget is spent.
func TestFacadeWritePersistentServerErrorDecodesProblem(t *testing.T) {
	var count int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&count, 1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"type":"about:blank","title":"Service Unavailable","status":503,"detail":"boom"}`))
	}))
	defer srv.Close()

	_, err := newRetryEnabledTxFacade(t, srv, 2).
		CreateJSON(context.Background(), txOrgID, txLedgerID, sampleTransactionInput())
	if err == nil {
		t.Fatalf("CreateJSON: want a decoded 503 error after exhaustion")
	}

	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error (decoded problem, not garbled internal)", err)
	}

	if sdkErr.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("StatusCode = %d, want 503", sdkErr.StatusCode)
	}

	if got := atomic.LoadInt32(&count); got != 3 {
		t.Fatalf("attempts = %d, want 3 (1 + 2 retries)", got)
	}
}

// timeoutFirst makes the first wire attempt fail with a non-dial transport timeout when on,
// and counts every attempt that leaves the retry layer.
type timeoutFirst struct {
	base     http.RoundTripper
	on       bool
	attempts atomic.Int32
}

func (t *timeoutFirst) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.attempts.Add(1) == 1 && t.on {
		return nil, &net.OpError{Op: "read", Err: timeoutErr{}}
	}

	return t.base.RoundTrip(req)
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

// TestFacadeWriteRetriesIdempotencyInFlight: a 409/0084 is retried only when it can be this call's
// own earlier attempt: under a key the SDK generated (opt-in random, or derived from the request). A
// key the caller supplied (ctx or input field) may be held by another call's older claim, so its
// 0084 surfaces as an error. Any other 409 is never retried.
func TestFacadeWriteRetriesIdempotencyInFlight(t *testing.T) {
	for _, tc := range []struct {
		name     string
		replies  []string // per request that reaches the server: "503", "504", a 409 code, or "201"
		ctxKey   string
		inputKey string
		timeout  bool // the first attempt fails with a transport timeout before reaching the server
		block    bool // a /v1 block on a client that is not opted in: the key is derived from the request
		keyless  bool // a /v1 json create on a client that is not opted in: no key on the wire, the ledger dedupes by body
		attempts int32
		wantErr  bool
	}{
		{name: "sdk key 503 then 0084 retried", replies: []string{"503", "0084", "201"}, attempts: 3},
		{name: "sdk key timeout then 0084 retried", replies: []string{"0084", "201"}, timeout: true, attempts: 3},
		{
			name:    "derived key 504 then 0084 retried",
			replies: []string{"504", "0084", "201"}, block: true, attempts: 3,
		},
		{name: "keyless 504 then 0084 retried", replies: []string{"504", "0084", "201"}, keyless: true, attempts: 3},
		{name: "caller ctx key 504 then 0084 surfaces", replies: []string{"504", "0084", "201"}, ctxKey: "caller-key", attempts: 2, wantErr: true},
		{name: "caller ctx key 503 then 0084 surfaces", replies: []string{"503", "0084", "201"}, ctxKey: "caller-key", attempts: 2, wantErr: true},
		{name: "input key 504 then 0084 surfaces", replies: []string{"504", "0084", "201"}, inputKey: "input-key", attempts: 2, wantErr: true},
		{name: "other 409 not retried", replies: []string{"503", "0101", "201"}, attempts: 2, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, seenKeys := keyRecordingServer(tc.replies)
			defer srv.Close()

			wire := &timeoutFirst{base: srv.Client().Transport, on: tc.timeout}
			srv.Client().Transport = wire

			input := sampleTransactionInput()
			input.IdempotencyKey = tc.inputKey

			ctx := sdkctx.WithIdempotencyKey(context.Background(), tc.ctxKey)

			facade := newTransactionsFacade(newRetryEnabledPlanes(t, srv, 3).Ledger, !tc.block && !tc.keyless)

			create := facade.CreateJSON
			if tc.block {
				create = facade.CreateBlock
			}

			tx, err := create(ctx, txOrgID, txLedgerID, input)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}

			if !tc.wantErr && (tx == nil || tx.ID != txID) {
				t.Fatalf("decoded tx = %+v, want id %s", tx, txID)
			}

			if got := wire.attempts.Load(); got != tc.attempts {
				t.Fatalf("attempts = %d, want %d", got, tc.attempts)
			}

			if keys := seenKeys(); !oneKey(keys, tc.ctxKey+tc.inputKey, tc.keyless) {
				t.Fatalf("keys = %v, want one stable key (the caller's when supplied; none when keyless)", keys)
			}
		})
	}
}

// TestPlaneWriteSurfacesCallerStamped0084: a key the caller stamps itself through the exported
// plane client carries no SDK mark, so its 0084 surfaces instead of being retried.
func TestPlaneWriteSurfacesCallerStamped0084(t *testing.T) {
	var attempts atomic.Int32

	replies := []string{"504", "0084", "201"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeReply(w, replies[attempts.Add(1)-1])
	}))
	defer srv.Close()

	stamp := func(_ context.Context, req *http.Request) error {
		req.Header.Set(idempotencyHeader, "their-key")

		return nil
	}

	resp, err := newRetryEnabledPlanes(t, srv, 3).Ledger.CreateTransactionJSONWithBody(context.Background(),
		txOrgID, txLedgerID, &genledger.CreateTransactionJSONParams{}, jsonContentType, strings.NewReader("{}"), stamp)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusConflict || attempts.Load() != 2 {
		t.Fatalf("status = %d after %d attempts, want 409 after 2", resp.StatusCode, attempts.Load())
	}
}

// keyRecordingServer answers each request with the next reply and returns the X-Idempotency
// header of every request it has seen.
func keyRecordingServer(replies []string) (*httptest.Server, func() []string) {
	var (
		mu   sync.Mutex
		keys []string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		keys = append(keys, r.Header.Get(idempotencyHeader))
		reply := replies[len(keys)-1]
		mu.Unlock()

		writeReply(w, reply)
	}))

	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()

		return append([]string(nil), keys...)
	}
}

// oneKey reports whether every key is the same non-empty key, equal to want when want is set;
// with none, whether no request carried a key.
func oneKey(keys []string, want string, none bool) bool {
	for _, key := range keys {
		if none != (key == "") || key != keys[0] || (want != "" && key != want) {
			return false
		}
	}

	return true
}

// writeReply answers "503", "504", "201" with the sample transaction, or a 409 carrying reply as its code.
func writeReply(w http.ResponseWriter, reply string) {
	w.Header().Set("Content-Type", "application/json")

	switch reply {
	case "503":
		w.WriteHeader(http.StatusServiceUnavailable)
	case "504":
		w.WriteHeader(http.StatusGatewayTimeout)
	case "201":
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(txResponseBody()))
	default:
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"code":"` + reply + `","title":"Conflict","status":409}`))
	}
}

// TestFacadeWriteStopsRetryingAfterSlotTTL: a write whose X-TTL has passed since its
// first send is not retried, since Midaz may no longer hold the key and would run it again.
// The first attempt answers 503 after the slot's 1 s, so the retry would land past it.
func TestFacadeWriteStopsRetryingAfterSlotTTL(t *testing.T) {
	var attempts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		if attempts.Add(1) == 1 {
			time.Sleep(1100 * time.Millisecond)
			w.WriteHeader(http.StatusServiceUnavailable)

			return
		}

		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(txResponseBody()))
	}))
	defer srv.Close()

	ctx := sdkctx.WithIdempotencyTTL(context.Background(), 1)

	_, err := newRetryEnabledTxFacade(t, srv, 3).CreateJSON(ctx, txOrgID, txLedgerID, sampleTransactionInput())
	if err == nil {
		t.Fatal("err = nil, want the 503 the retry was refused after")
	}

	if got := attempts.Load(); got != 1 {
		t.Fatalf("attempts = %d, want 1", got)
	}
}

// TestTracerWriteFencedNotRetried is RS-04: a Tracer or ledger create that gets a 500 carrying
// X-Idempotency-Fenced reaches the server once over a plane that retries 500, and the
// caller gets that 500 decoded and not retryable. The writes send the context key, so the
// fence, not the keyless gate, is what stops the retry.
func TestTracerWriteFencedNotRetried(t *testing.T) {
	const problem = `{"code":"0046","title":"Internal Server Error","status":500}`

	for _, tc := range []struct {
		name   string
		create func(ctx context.Context, planes *PlaneClients) error
	}{
		{name: "Policies.Create", create: func(ctx context.Context, planes *PlaneClients) error {
			_, err := newPoliciesFacade(planes.Tracer, false).Create(ctx, &models.CreatePolicyInput{Name: "antifraude"})

			return err
		}},
		{name: "Rules.Create", create: func(ctx context.Context, planes *PlaneClients) error {
			_, err := newRulesFacade(planes.Tracer, false).Create(ctx,
				models.NewCreateRuleInput("block-high-value", "transaction.amount > 1000", models.RuleActionDeny))

			return err
		}},
		{name: "Organizations.Create", create: func(ctx context.Context, planes *PlaneClients) error {
			_, err := newOrganizationsFacade(planes.Ledger, true).Create(ctx,
				models.NewCreateOrganizationInput("Acme", "00000000000000"))

			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var (
				attempts atomic.Int32
				key      atomic.Value
			)

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				key.Store(r.Header.Get(idempotencyHeader))
				w.Header().Set("X-Idempotency-Fenced", "true")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(problem))
			}))
			defer srv.Close()

			ctx := sdkctx.WithIdempotencyKey(context.Background(), "caller-key")

			err := tc.create(ctx, newRetryPlanes(t, srv, fastRetryOpts()))

			var sdkErr *sdkerrors.Error
			if !errors.As(err, &sdkErr) || sdkErr.StatusCode != http.StatusInternalServerError || sdkErr.APICode != "0046" {
				t.Fatalf("err = %v, want the decoded 500 with code 0046", err)
			}

			if sdkErr.Retryable() || !sdkerrors.IsInternalError(err) {
				t.Fatalf("err = %v, want an internal error that is not retryable", err)
			}

			if got := attempts.Load(); got != 1 {
				t.Fatalf("attempts = %d, want 1", got)
			}

			if got := key.Load(); got != "caller-key" {
				t.Fatalf("X-Idempotency = %v, want caller-key", got)
			}
		})
	}
}

// TestTracerKeyedWriteRetry covers IK-07, IK-08 and IK-10 over the real Tracer plane
// with a retry policy that retries 503:
//   - IK-07 Policies.Publish with the context key k1: 503 without fence, then 201,
//     is two requests with k1 and the 201 revision;
//   - IK-08 each of the six writes with no key and the gate off: a 503 is one
//     request without X-Idempotency;
//   - IK-10 Policies.Create with k1 already used with another body: the 409 0084
//     is one request and IsIdempotencyError.
func TestTracerKeyedWriteRetry(t *testing.T) {
	const (
		unavailable = `{"code":"0567","title":"Service Unavailable","status":503}`
		revision    = `{"policyId":"` + stampID + `","revision":5,"publishedBy":"system","publishedAt":"2026-12-01T10:00:00Z","rules":[],"limits":[]}`
		keyReused   = `{"code":"0084","title":"Conflict","status":409}`
	)

	wantUnavailable := func(t *testing.T, _ any, err error) {
		t.Helper()

		if sdkerrors.GetStatusCode(err) != http.StatusServiceUnavailable {
			t.Fatalf("err = %v, want the 503", err)
		}
	}

	for _, tc := range []struct {
		name     string
		ctxKey   string
		replies  []scriptedReply
		call     func(ctx context.Context, planes *PlaneClients) (any, error)
		attempts int
		check    func(t *testing.T, got any, err error)
	}{
		{
			name: "IK-07 publish retried with the same key", ctxKey: "k1",
			replies: []scriptedReply{{status: 503, body: unavailable}, {status: 201, body: revision}},
			call: func(ctx context.Context, planes *PlaneClients) (any, error) {
				return newPoliciesFacade(planes.Tracer, false).Publish(ctx, stampID, 4)
			},
			attempts: 2,
			check: func(t *testing.T, got any, err error) {
				t.Helper()

				rev, ok := got.(*models.PolicyRevision)
				if err != nil || !ok || rev.Revision != 5 || rev.PolicyID != stampID {
					t.Fatalf("got %+v, %v; want revision 5 of %s", got, err, stampID)
				}
			},
		},
		{
			name:    "IK-08 keyless binding create sent once",
			replies: []scriptedReply{{status: 503, body: unavailable}, {status: 201, body: "{}"}},
			call: func(ctx context.Context, planes *PlaneClients) (any, error) {
				return newBindingsFacade(planes.Tracer, false).Create(ctx,
					models.NewCreateBindingInput(bindingLedgerID, bindingPolicyID, models.BindingActionEnforce, models.BindingActionInherit).WithScheme("PIX"))
			},
			attempts: 1,
			check:    wantUnavailable,
		},
		{
			name:    "IK-08 keyless policy create sent once",
			replies: []scriptedReply{{status: 503, body: unavailable}, {status: 201, body: "{}"}},
			call: func(ctx context.Context, planes *PlaneClients) (any, error) {
				return newPoliciesFacade(planes.Tracer, false).Create(ctx, &models.CreatePolicyInput{Name: "antifraude"})
			},
			attempts: 1,
			check:    wantUnavailable,
		},
		{
			name:    "IK-08 keyless policy publish sent once",
			replies: []scriptedReply{{status: 503, body: unavailable}, {status: 201, body: "{}"}},
			call: func(ctx context.Context, planes *PlaneClients) (any, error) {
				return newPoliciesFacade(planes.Tracer, false).Publish(ctx, stampID, 4)
			},
			attempts: 1,
			check:    wantUnavailable,
		},
		{
			name:    "IK-08 keyless policy revert sent once",
			replies: []scriptedReply{{status: 503, body: unavailable}, {status: 201, body: "{}"}},
			call: func(ctx context.Context, planes *PlaneClients) (any, error) {
				return newPoliciesFacade(planes.Tracer, false).Revert(ctx, stampID, 1)
			},
			attempts: 1,
			check:    wantUnavailable,
		},
		{
			name:    "IK-08 keyless rule publish sent once",
			replies: []scriptedReply{{status: 503, body: unavailable}, {status: 201, body: "{}"}},
			call: func(ctx context.Context, planes *PlaneClients) (any, error) {
				return newRulesFacade(planes.Tracer, false).Publish(ctx, stampID, &models.PublishVersionOpts{DraftVersion: 1})
			},
			attempts: 1,
			check:    wantUnavailable,
		},
		{
			name:    "IK-08 keyless limit publish sent once",
			replies: []scriptedReply{{status: 503, body: unavailable}, {status: 201, body: "{}"}},
			call: func(ctx context.Context, planes *PlaneClients) (any, error) {
				return newLimitsFacade(planes.Tracer, false).Publish(ctx, stampID, &models.PublishVersionOpts{DraftVersion: 1})
			},
			attempts: 1,
			check:    wantUnavailable,
		},
		{
			name: "IK-10 reused key with another body surfaces 0084", ctxKey: "k1",
			replies: []scriptedReply{{status: 409, body: keyReused}, {status: 201, body: "{}"}},
			call: func(ctx context.Context, planes *PlaneClients) (any, error) {
				return newPoliciesFacade(planes.Tracer, false).Create(ctx, &models.CreatePolicyInput{Name: "outra"})
			},
			attempts: 1,
			check: func(t *testing.T, _ any, err error) {
				t.Helper()

				if !sdkerrors.IsIdempotencyError(err) {
					t.Fatalf("err = %v, want an idempotency error (0084)", err)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, seenKeys := fenceScriptServer(tc.replies)
			defer srv.Close()

			ctx := context.Background()
			if tc.ctxKey != "" {
				ctx = sdkctx.WithIdempotencyKey(ctx, tc.ctxKey)
			}

			got, err := tc.call(ctx, newRetryPlanes(t, srv, fastRetryOpts()))
			tc.check(t, got, err)

			keys := seenKeys()
			if len(keys) != tc.attempts {
				t.Fatalf("requests = %d, want %d", len(keys), tc.attempts)
			}

			for i, k := range keys {
				if k != tc.ctxKey {
					t.Fatalf("request %d X-Idempotency = %q, want %q", i+1, k, tc.ctxKey)
				}
			}
		})
	}
}

// TestTracerBindingReplayReturnsFirst is IK-09: two Bindings.Create calls with the
// same key and body, the second answered as a replay (X-Idempotency-Replayed: true),
// both succeed with the same binding and both requests carry the key.
func TestTracerBindingReplayReturnsFirst(t *testing.T) {
	var (
		mu   sync.Mutex
		keys []string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		keys = append(keys, r.Header.Get(idempotencyHeader))
		replay := len(keys) > 1
		mu.Unlock()

		if replay {
			w.Header().Set("X-Idempotency-Replayed", "true")
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(bindingBody))
	}))
	defer srv.Close()

	facade := newBindingsFacade(newRetryPlanes(t, srv, fastRetryOpts()).Tracer, false)
	ctx := sdkctx.WithIdempotencyKey(context.Background(), "k1")
	input := models.NewCreateBindingInput(bindingLedgerID, bindingPolicyID, models.BindingActionEnforce, models.BindingActionInherit).WithScheme("PIX")

	first, err := facade.Create(ctx, input)
	if err != nil {
		t.Fatalf("first create: %v", err)
	}

	second, err := facade.Create(ctx, input)
	if err != nil {
		t.Fatalf("replayed create: %v", err)
	}

	if first.ID != bindingID || !reflect.DeepEqual(first, second) {
		t.Fatalf("bindings = %+v and %+v, want the same binding %s", first, second, bindingID)
	}

	mu.Lock()
	defer mu.Unlock()

	if len(keys) != 2 || keys[0] != "k1" || keys[1] != "k1" {
		t.Fatalf("keys = %v, want [k1 k1]", keys)
	}
}

// TestTransactionsV2RevertWithInputRetry pins the retry of the /v2 revert with a
// body over a plane that retries 503, on a facade with the idempotency gate on
// (MIDAZ_IDEMPOTENCY=true): with the context key, the 503 is retried with the
// same key and the same body; without it, the request carries no key and is sent
// once, because the revert never generates one.
func TestTransactionsV2RevertWithInputRetry(t *testing.T) {
	t.Run("revert-input-com-chave-no-contexto", func(t *testing.T) {
		reqs, got, err := revertWithInputOver503(t, "k1")
		if err != nil || got == nil || got.ParentTransactionID != txID {
			t.Fatalf("got %+v, %v; want the reversal of %s", got, err, txID)
		}

		assertRevertAttempts(t, reqs, 2, "k1")
	})

	t.Run("revert-input-sem-chave", func(t *testing.T) {
		reqs, _, err := revertWithInputOver503(t, "")
		if sdkerrors.GetStatusCode(err) != http.StatusServiceUnavailable {
			t.Fatalf("err = %v, want the 503", err)
		}

		assertRevertAttempts(t, reqs, 1, "")
	})
}

// revertWithInputOver503 sends a RevertWithInput, with ctxKey in the context
// when not empty, to a server that answers 503 once and then 201, over a plane
// that retries 503 and a facade with the idempotency gate on.
func revertWithInputOver503(t *testing.T, ctxKey string) ([]apRequest, *models.TransactionV2, error) {
	t.Helper()

	const unavailable = `{"code":"0567","title":"Service Unavailable","status":503}`

	var calls atomic.Int32

	rec, srv := newAPServerFunc(t, func(*http.Request) (int, string) {
		if calls.Add(1) == 1 {
			return http.StatusServiceUnavailable, unavailable
		}

		return http.StatusCreated, `{"id":"` + stampID + `","parentTransactionId":"` + txID + `","status":{"code":"APPROVED"}}`
	})

	ctx := context.Background()
	if ctxKey != "" {
		ctx = sdkctx.WithIdempotencyKey(ctx, ctxKey)
	}

	input := &models.RevertTransactionV2Input{Description: "estorno", AccountBlockExceptionID: stampID}
	planes := newRetryPlanes(t, srv, fastRetryOpts())
	got, err := newTransactionsV2Facade(planes.Ledger, true).RevertWithInput(ctx, txOrgID, txLedgerID, txID, input)

	return rec.all(), got, err
}

// assertRevertAttempts checks the number of attempts and that every one carries
// wantKey as X-Idempotency and the same non-empty body as the first.
func assertRevertAttempts(t *testing.T, reqs []apRequest, wantAttempts int, wantKey string) {
	t.Helper()

	if len(reqs) != wantAttempts {
		t.Fatalf("requests = %d, want %d", len(reqs), wantAttempts)
	}

	for i, req := range reqs {
		if k := req.header.Get(idempotencyHeader); k != wantKey {
			t.Fatalf("request %d X-Idempotency = %q, want %q", i+1, k, wantKey)
		}

		if req.body == "" || req.body != reqs[0].body {
			t.Fatalf("request %d body = %q, want identical non-empty %q", i+1, req.body, reqs[0].body)
		}
	}
}
