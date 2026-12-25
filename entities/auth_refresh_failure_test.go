package entities

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/auth"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

const (
	refreshOrgID    = "11111111-1111-1111-1111-111111111111"
	refreshLedgerID = "33333333-3333-3333-3333-333333333333"
	refreshTokenA   = "token-A"
	refreshTokenB   = "token-B"
)

// refreshClientSeq gives each stack its own credential: the token cache and
// shared exchange in pkg/auth are global per endpoint|clientID|secret.
var refreshClientSeq atomic.Int64

// amReply is what the test Access Manager answers to one token exchange.
type amReply struct {
	// status 0 or 200 answers a token; any other status answers that status.
	status int
	token  string
	// hold runs before the answer, to keep the exchange open.
	hold func(r *http.Request)
}

// amStub is an Access Manager whose answer depends on the exchange number
// (1-based).
type amStub struct {
	srv       *httptest.Server
	exchanges atomic.Int32
	reply     func(n int32) amReply
}

func newAMStub(t *testing.T, reply func(n int32) amReply) *amStub {
	t.Helper()

	stub := &amStub{reply: reply}
	stub.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		rep := stub.reply(stub.exchanges.Add(1))

		if rep.hold != nil {
			rep.hold(r)
		}

		w.Header().Set("Content-Type", "application/json")

		if rep.status != 0 && rep.status != http.StatusOK {
			w.WriteHeader(rep.status)
			_, _ = w.Write([]byte(`{"message":"refused"}`))

			return
		}

		_ = json.NewEncoder(w).Encode(auth.TokenResponse{
			AccessToken: rep.token,
			TokenType:   "Bearer",
			ExpiresAt:   time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		})
	}))
	t.Cleanup(stub.srv.Close)

	return stub
}

// ledgerReq is one request the test ledger received.
type ledgerReq struct {
	method string
	path   string
	body   string
	header http.Header
}

// ledgerStub answers 401 to any request that does not carry token B and 200 to
// the ones that do, recording every request.
type ledgerStub struct {
	srv  *httptest.Server
	mu   sync.Mutex
	reqs []ledgerReq
	// hook runs after the request is recorded and before it is answered.
	hook func(r *http.Request, n int)
}

func newLedgerStub(t *testing.T) *ledgerStub {
	t.Helper()

	stub := &ledgerStub{}
	stub.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)

		stub.mu.Lock()
		stub.reqs = append(stub.reqs, ledgerReq{method: r.Method, path: r.URL.Path, body: string(body), header: r.Header.Clone()})
		n := len(stub.reqs)
		hook := stub.hook
		stub.mu.Unlock()

		if hook != nil {
			hook(r, n)
		}

		w.Header().Set("Content-Type", "application/json")

		if r.Header.Get("Authorization") != "Bearer "+refreshTokenB {
			w.Header().Set("X-Request-Id", "req-ledger-401")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"0041","title":"Unauthorized","message":"token expired","status":401}`))

			return
		}

		_, _ = w.Write([]byte(`{"id":"` + refreshLedgerID + `","name":"Treasury"}`))
	}))
	t.Cleanup(stub.srv.Close)

	return stub
}

func (l *ledgerStub) requests() []ledgerReq {
	l.mu.Lock()
	defer l.mu.Unlock()

	return append([]ledgerReq(nil), l.reqs...)
}

// refreshStackConfig tunes newRefreshStack.
type refreshStackConfig struct {
	retry retry.Options
	// policy is the custom retry policy, nil for none.
	policy func(*http.Response, error) bool
	// reply is the Access Manager script. The first exchange must answer token A.
	reply func(n int32) amReply
	// source, when non-nil, replaces the static client credential.
	source auth.CredentialSource
	// wrapAuth adjusts the real auth wiring before the planes are built.
	wrapAuth func(*authRoundTripperConfig)
	// hook runs on each ledger request.
	hook func(r *http.Request, n int)
}

// refreshStack is the test ledger and Access Manager wired through
// newPlaneClients with the real accessManagerAuthConfig.
type refreshStack struct {
	planes   *PlaneClients
	am       *amStub
	ledger   *ledgerStub
	provider func(context.Context) (string, error)
}

func newRefreshStack(t *testing.T, cfg refreshStackConfig) *refreshStack {
	t.Helper()

	am := newAMStub(t, cfg.reply)
	ledger := newLedgerStub(t)
	ledger.hook = cfg.hook

	seq := refreshClientSeq.Add(1)
	manager := auth.AccessManager{
		Enabled:           true,
		Address:           am.srv.URL,
		ClientID:          fmt.Sprintf("refresh-client-%d", seq),
		ClientSecret:      fmt.Sprintf("refresh-secret-%d", seq),
		AllowInsecureHTTP: true,
	}

	if cfg.source != nil {
		manager = auth.AccessManager{Enabled: true, Address: am.srv.URL, CredentialSource: cfg.source, AllowInsecureHTTP: true}
	}

	pluginCfg := createMockPluginAuthConfig(manager)
	authCfg := accessManagerAuthConfig(pluginCfg, pluginCfg.pluginAuth)

	if cfg.wrapAuth != nil {
		cfg.wrapAuth(&authCfg)
	}

	planes, err := newPlaneClients(planeClientsConfig{
		ledgerURL:         ledger.srv.URL,
		tracerURL:         ledger.srv.URL + "/v1",
		auth:              authCfg,
		httpClient:        ledger.srv.Client(),
		retryOptions:      cfg.retry,
		customRetryPolicy: cfg.policy,
	})
	require.NoError(t, err)

	stack := &refreshStack{planes: planes, am: am, ledger: ledger, provider: authCfg.tokenProvider}

	// The first call puts token A in the cache; the ledger refuses it later.
	token, err := stack.provider(context.Background())
	require.NoError(t, err)
	require.Equal(t, refreshTokenA, token)
	require.EqualValues(t, 1, am.exchanges.Load())

	return stack
}

// transientAM answers token A, then status, then token B from the third
// exchange on.
func transientAM(status int) func(int32) amReply {
	return func(n int32) amReply {
		switch n {
		case 1:
			return amReply{token: refreshTokenA}
		case 2:
			return amReply{status: status}
		default:
			return amReply{token: refreshTokenB}
		}
	}
}

// failingAM answers token A, then status on every later exchange.
func failingAM(status int) func(int32) amReply {
	return func(n int32) amReply {
		if n == 1 {
			return amReply{token: refreshTokenA}
		}

		return amReply{status: status}
	}
}

func (s *refreshStack) v1Get(ctx context.Context) error {
	_, err := newLedgersFacade(s.planes.Ledger, false).Get(ctx, refreshOrgID, refreshLedgerID)
	return err
}

func (s *refreshStack) v2Get(ctx context.Context) error {
	_, err := newLedgersV2Facade(s.planes.Ledger, false).Get(ctx, refreshOrgID, refreshLedgerID)
	return err
}

func (s *refreshStack) create(ctx context.Context) error {
	_, err := newLedgersFacade(s.planes.Ledger, false).Create(ctx, refreshOrgID, &models.CreateLedgerInput{Name: "Treasury"})
	return err
}

// assertTokenFailure checks the transient refresh outcome: the token error with
// the Access Manager status, classified internal and not authentication.
func assertTokenFailure(t *testing.T, err error, wantStatus int) {
	t.Helper()

	require.Error(t, err)
	assert.True(t, auth.IsAccessManagerTokenFetchError(err), "got %v", err)

	var tokenErr *auth.AccessManagerTokenRequestError
	require.ErrorAs(t, err, &tokenErr, "got %v", err)
	assert.Equal(t, wantStatus, tokenErr.StatusCode())

	assert.False(t, sdkerrors.IsAuthenticationError(err))
	assert.True(t, sdkerrors.IsInternalError(err))

	assertNoRefreshCause(t, err)
}

// assertNoRefreshCause checks that a transient refresh failure, which returns
// the token error itself, carries no TokenRefreshCause.
func assertNoRefreshCause(t *testing.T, err error) {
	t.Helper()

	cause, ok := sdkerrors.TokenRefreshCause(err)
	assert.False(t, ok, "got cause %v", cause)
	assert.NoError(t, cause)
}

// assertRefreshCauseStatus checks that a definitive refusal keeps the 401 and
// carries the Access Manager status in TokenRefreshCause.
func assertRefreshCauseStatus(t *testing.T, err error, wantStatus int) {
	t.Helper()

	cause, ok := sdkerrors.TokenRefreshCause(err)
	require.True(t, ok, "no refresh cause on %v", err)

	var tokenErr *auth.AccessManagerTokenRequestError
	require.ErrorAs(t, cause, &tokenErr)
	assert.Equal(t, wantStatus, tokenErr.StatusCode())
}

// unauthorizedBaseline is the error the same facade returns when the ledger
// answers the 401 and no refresh is possible (anonymous stack), with the
// requests that ledger received.
func unauthorizedBaseline(t *testing.T, v2 bool) ([]ledgerReq, error) {
	t.Helper()

	ledger := newLedgerStub(t)

	planes, err := newPlaneClients(planeClientsConfig{
		ledgerURL:    ledger.srv.URL,
		tracerURL:    ledger.srv.URL + "/v1",
		httpClient:   ledger.srv.Client(),
		retryOptions: planeTestRetryOptions(),
	})
	require.NoError(t, err)

	if v2 {
		_, err = newLedgersV2Facade(planes.Ledger, false).Get(context.Background(), refreshOrgID, refreshLedgerID)
	} else {
		_, err = newLedgersFacade(planes.Ledger, false).Get(context.Background(), refreshOrgID, refreshLedgerID)
	}

	require.Error(t, err)
	require.True(t, sdkerrors.IsAuthenticationError(err))

	return ledger.requests(), err
}

func headersWithoutAuthorization(h http.Header) http.Header {
	clone := h.Clone()
	clone.Del("Authorization")

	return clone
}

func assertLedgerRead(t *testing.T, req ledgerReq, path, token string) {
	t.Helper()

	assert.Equal(t, http.MethodGet, req.method)
	assert.Equal(t, path, req.path)
	assert.Empty(t, req.body)
	assert.Equal(t, "Bearer "+token, req.header.Get("Authorization"))
	assert.Empty(t, req.header.Values(idempotencyHeader), "a read carries no X-Idempotency")
}

// TestAuthRefreshFailure_RetriesOff covers the transient and definitive refresh
// outcomes through the facade with retries disabled.
func TestAuthRefreshFailure_RetriesOff(t *testing.T) {
	const v1Path = "/v1/organizations/" + refreshOrgID + "/ledgers/" + refreshLedgerID

	t.Run("refresh-transitorio-devolve-erro-do-token", func(t *testing.T) {
		stack := newRefreshStack(t, refreshStackConfig{retry: planeTestRetryOptions(), reply: transientAM(http.StatusServiceUnavailable)})

		err := stack.v1Get(context.Background())

		assertTokenFailure(t, err, http.StatusServiceUnavailable)

		reqs := stack.ledger.requests()
		require.Len(t, reqs, 1, "the ledger receives the request once")
		assertLedgerRead(t, reqs[0], v1Path, refreshTokenA)
		assert.EqualValues(t, 2, stack.am.exchanges.Load())
	})

	t.Run("refresh-transitorio-429", func(t *testing.T) {
		stack := newRefreshStack(t, refreshStackConfig{retry: planeTestRetryOptions(), reply: transientAM(http.StatusTooManyRequests)})

		err := stack.v1Get(context.Background())

		assertTokenFailure(t, err, http.StatusTooManyRequests)
		assert.Len(t, stack.ledger.requests(), 1)
	})

	t.Run("refresh-transitorio-falha-de-conexao", func(t *testing.T) {
		stack := newRefreshStack(t, refreshStackConfig{retry: planeTestRetryOptions(), reply: transientAM(http.StatusServiceUnavailable)})

		// The Access Manager delivered token A; from here on the connection is refused.
		stack.am.srv.Close()

		err := stack.v1Get(context.Background())

		require.Error(t, err)
		assert.True(t, auth.IsAccessManagerTokenFetchError(err), "got %v", err)

		var tokenErr *auth.AccessManagerTokenRequestError
		require.ErrorAs(t, err, &tokenErr, "got %v", err)
		assert.Zero(t, tokenErr.StatusCode())
		assert.False(t, sdkerrors.IsAuthenticationError(err))
		assertNoRefreshCause(t, err)
		assert.Len(t, stack.ledger.requests(), 1)
	})

	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(fmt.Sprintf("recusa-definitiva-preservada/%d", status), func(t *testing.T) {
			_, baseline := unauthorizedBaseline(t, false)
			stack := newRefreshStack(t, refreshStackConfig{retry: planeTestRetryOptions(), reply: failingAM(status)})

			err := stack.v1Get(context.Background())

			require.Error(t, err)
			assert.True(t, sdkerrors.IsAuthenticationError(err))
			require.ErrorIs(t, err, sdkerrors.ErrAuth)
			assert.False(t, auth.IsAccessManagerTokenFetchError(err))
			assertRefreshCauseStatus(t, err, status)

			var got, want *sdkerrors.Error
			require.ErrorAs(t, err, &got)
			require.ErrorAs(t, baseline, &want)
			assert.False(t, got.Retryable())
			assert.Equal(t, want.StatusCode, got.StatusCode)
			assert.Equal(t, want.Code, got.Code)
			assert.Equal(t, want.APICode, got.APICode)
			assert.Equal(t, want.RequestID, got.RequestID)
			assert.Equal(t, want.Category, got.Category)
			assert.Equal(t, want.Operation, got.Operation)
			assert.Equal(t, http.StatusUnauthorized, got.StatusCode)
			assert.Equal(t, "req-ledger-401", got.RequestID)

			// The refresh was refused, so the 401 is final and nothing is replayed.
			assert.Len(t, stack.ledger.requests(), 1)
		})
	}

	t.Run("token-404-nao-vira-not-found", func(t *testing.T) {
		stack := newRefreshStack(t, refreshStackConfig{retry: planeTestRetryOptions(), reply: failingAM(http.StatusNotFound)})

		err := stack.v1Get(context.Background())

		require.Error(t, err)
		assert.True(t, sdkerrors.IsAuthenticationError(err))
		assert.False(t, sdkerrors.IsNotFoundError(err))
		assert.False(t, auth.IsAccessManagerTokenFetchError(err))
		assertRefreshCauseStatus(t, err, http.StatusNotFound)
	})

	// The CredentialSource answers until the ledger's 401, then fails from its
	// failFrom-th call on: 1 is the refresh key, 3 is the token exchange.
	for _, failFrom := range []int32{1, 3} {
		t.Run(fmt.Sprintf("credential-source-sem-sentinel/falha-na-chamada-%d", failFrom), func(t *testing.T) {
			var (
				armed atomic.Bool
				calls atomic.Int32
			)

			sourceErr := stderrors.New("credential source down")

			seq := refreshClientSeq.Add(1)
			source := auth.CredentialSourceFunc(func(context.Context) (string, string, error) {
				if armed.Load() && calls.Add(1) >= failFrom {
					return "", "", sourceErr
				}

				return fmt.Sprintf("refresh-source-%d", seq), "secret", nil
			})

			stack := newRefreshStack(t, refreshStackConfig{
				retry:  planeTestRetryOptions(),
				reply:  transientAM(http.StatusServiceUnavailable),
				source: source,
				hook:   func(*http.Request, int) { armed.Store(true) },
			})

			err := stack.v1Get(context.Background())

			require.Error(t, err)
			assert.True(t, sdkerrors.IsAuthenticationError(err), "the 401 is kept, got %v", err)
			assert.False(t, auth.IsAccessManagerTokenFetchError(err))

			cause, ok := sdkerrors.TokenRefreshCause(err)
			require.True(t, ok, "no refresh cause on %v", err)
			require.ErrorIs(t, cause, sourceErr)
			assert.Len(t, stack.ledger.requests(), 1)
		})
	}

	t.Run("v1-e-v2-com-a-mesma-classificacao", func(t *testing.T) {
		reads := []struct {
			name string
			v2   bool
			path string
			read func(*refreshStack) error
		}{
			{"v1", false, v1Path, func(s *refreshStack) error { return s.v1Get(context.Background()) }},
			{"v2", true, "/v2/organizations/" + refreshOrgID + "/ledgers/" + refreshLedgerID, func(s *refreshStack) error { return s.v2Get(context.Background()) }},
		}

		tokenErrs := make([]*auth.AccessManagerTokenRequestError, 0, len(reads))
		categories := make([]sdkerrors.ErrorCategory, 0, len(reads))

		for _, read := range reads {
			stack := newRefreshStack(t, refreshStackConfig{retry: planeTestRetryOptions(), reply: transientAM(http.StatusServiceUnavailable)})

			err := read.read(stack)

			assertTokenFailure(t, err, http.StatusServiceUnavailable)

			var tokenErr *auth.AccessManagerTokenRequestError
			require.ErrorAs(t, err, &tokenErr)

			var sdkErr *sdkerrors.Error
			require.ErrorAs(t, err, &sdkErr)

			tokenErrs = append(tokenErrs, tokenErr)
			categories = append(categories, sdkErr.Category)

			reqs := stack.ledger.requests()
			require.Len(t, reqs, 1, read.name)
			assertLedgerRead(t, reqs[0], read.path, refreshTokenA)

			// Method, path, body and every header but Authorization are what the
			// SDK sent before this change: the same read on a stack without refresh.
			baselineReqs, _ := unauthorizedBaseline(t, read.v2)
			require.Len(t, baselineReqs, 1, read.name)
			assert.Equal(t, baselineReqs[0].method, reqs[0].method, read.name)
			assert.Equal(t, baselineReqs[0].path, reqs[0].path, read.name)
			assert.Equal(t, baselineReqs[0].body, reqs[0].body, read.name)
			assert.Equal(t, headersWithoutAuthorization(baselineReqs[0].header), headersWithoutAuthorization(reqs[0].header), read.name)
		}

		assert.Equal(t, categories[0], categories[1])
		assert.Equal(t, tokenErrs[0].StatusCode(), tokenErrs[1].StatusCode())
		assert.Equal(t, tokenErrs[0].Operation, tokenErrs[1].Operation)
		assert.Equal(t, tokenErrs[0].Phase, tokenErrs[1].Phase)
	})
}

// TestAuthRefreshFailure_RetriesOn covers the retry policy by route when the
// refresh fails transiently with retries enabled.
func TestAuthRefreshFailure_RetriesOn(t *testing.T) {
	const (
		v1Path        = "/v1/organizations/" + refreshOrgID + "/ledgers/" + refreshLedgerID
		createPath    = "/v1/organizations/" + refreshOrgID + "/ledgers"
		idempotentKey = "key-refresh-failure-1"
	)

	t.Run("refresh-transitorio-tem-retry-na-leitura", func(t *testing.T) {
		stack := newRefreshStack(t, refreshStackConfig{retry: retryEnabledOptions(3), reply: transientAM(http.StatusServiceUnavailable)})

		require.NoError(t, stack.v1Get(context.Background()))

		reqs := stack.ledger.requests()
		require.Len(t, reqs, 2)
		assertLedgerRead(t, reqs[0], v1Path, refreshTokenA)
		assertLedgerRead(t, reqs[1], v1Path, refreshTokenB)
		assert.EqualValues(t, 3, stack.am.exchanges.Load())
	})

	t.Run("refresh-transitorio-tem-retry-na-escrita-com-chave", func(t *testing.T) {
		stack := newRefreshStack(t, refreshStackConfig{retry: retryEnabledOptions(3), reply: transientAM(http.StatusServiceUnavailable)})

		require.NoError(t, stack.create(sdkctx.WithIdempotencyKey(context.Background(), idempotentKey)))

		reqs := stack.ledger.requests()
		require.Len(t, reqs, 2)
		assert.Equal(t, "Bearer "+refreshTokenA, reqs[0].header.Get("Authorization"))
		assert.Equal(t, "Bearer "+refreshTokenB, reqs[1].header.Get("Authorization"))

		for i, req := range reqs {
			assert.Equal(t, http.MethodPost, req.method, i)
			assert.Equal(t, createPath, req.path, i)
			assert.Equal(t, idempotentKey, req.header.Get(idempotencyHeader), i)
			assert.NotEmpty(t, req.body, i)
			assert.Equal(t, reqs[0].body, req.body, i)
		}

		assert.EqualValues(t, 3, stack.am.exchanges.Load())
	})

	t.Run("escrita-sem-chave-vai-uma-vez", func(t *testing.T) {
		stack := newRefreshStack(t, refreshStackConfig{retry: retryEnabledOptions(3), reply: transientAM(http.StatusServiceUnavailable)})

		err := stack.create(context.Background())

		assertTokenFailure(t, err, http.StatusServiceUnavailable)

		reqs := stack.ledger.requests()
		require.Len(t, reqs, 1, "a keyless write on a route the ledger does not dedupe goes once")
		assert.Equal(t, http.MethodPost, reqs[0].method)
		assert.Equal(t, createPath, reqs[0].path)
		assert.Empty(t, reqs[0].header.Values(idempotencyHeader))
		assert.EqualValues(t, 2, stack.am.exchanges.Load(), "no retry, no extra exchange")
	})
}

// policyCall is one call of the custom retry policy.
type policyCall struct {
	status int
	nilRes bool
	err    error
}

// recordingPolicy records what it receives and answers decision.
type recordingPolicy struct {
	mu       sync.Mutex
	calls    []policyCall
	decision bool
}

func (p *recordingPolicy) decide(resp *http.Response, err error) bool {
	call := policyCall{nilRes: resp == nil, err: err}
	if resp != nil {
		call.status = resp.StatusCode
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	p.calls = append(p.calls, call)

	return p.decision
}

func (p *recordingPolicy) recorded() []policyCall {
	p.mu.Lock()
	defer p.mu.Unlock()

	return append([]policyCall(nil), p.calls...)
}

// TestAuthRefreshFailure_CustomPolicy covers WithCustomRetryPolicy on the
// refresh outcomes.
func TestAuthRefreshFailure_CustomPolicy(t *testing.T) {
	t.Run("policy-recebe-erro-do-token", func(t *testing.T) {
		policy := &recordingPolicy{}
		stack := newRefreshStack(t, refreshStackConfig{
			retry:  retryEnabledOptions(3),
			policy: policy.decide,
			reply:  transientAM(http.StatusServiceUnavailable),
		})

		err := stack.v1Get(context.Background())

		assertTokenFailure(t, err, http.StatusServiceUnavailable)

		calls := policy.recorded()
		require.Len(t, calls, 1)
		assert.True(t, calls[0].nilRes, "the policy gets a nil response")

		var tokenErr *auth.AccessManagerTokenRequestError
		require.ErrorAs(t, calls[0].err, &tokenErr, "got %v", calls[0].err)
		assert.Equal(t, http.StatusServiceUnavailable, tokenErr.StatusCode())

		assert.Len(t, stack.ledger.requests(), 1, "the policy said no: no new attempt")
		assert.EqualValues(t, 2, stack.am.exchanges.Load(), "no extra exchange")
	})

	t.Run("policy-na-recusa-definitiva", func(t *testing.T) {
		policy := &recordingPolicy{}
		stack := newRefreshStack(t, refreshStackConfig{
			retry:  retryEnabledOptions(3),
			policy: policy.decide,
			reply:  failingAM(http.StatusForbidden),
		})

		err := stack.v1Get(context.Background())

		require.Error(t, err)
		assert.True(t, sdkerrors.IsAuthenticationError(err))
		assert.False(t, auth.IsAccessManagerTokenFetchError(err))

		calls := policy.recorded()
		require.Len(t, calls, 1)
		assert.False(t, calls[0].nilRes, "the policy gets the ledger 401")
		assert.Equal(t, http.StatusUnauthorized, calls[0].status)
		assert.Len(t, stack.ledger.requests(), 1)
	})
}

// heldRefresh is an Access Manager script whose refresh exchange (the second)
// stays open until gate closes or the client gives up, answering token B after.
// started closes when that exchange reaches the Access Manager.
type heldRefresh struct {
	gate     chan struct{}
	started  chan struct{}
	gateOnce sync.Once
	startOne sync.Once
}

func newHeldRefresh() *heldRefresh {
	return &heldRefresh{gate: make(chan struct{}), started: make(chan struct{})}
}

func (h *heldRefresh) open() { h.gateOnce.Do(func() { close(h.gate) }) }

func (h *heldRefresh) reply(n int32) amReply {
	if n == 1 {
		return amReply{token: refreshTokenA}
	}

	return amReply{token: refreshTokenB, hold: func(r *http.Request) {
		h.startOne.Do(func() { close(h.started) })

		select {
		case <-h.gate:
		case <-r.Context().Done():
		}
	}}
}

// TestAuthRefreshFailure_RequestDeadline covers the request's own deadline
// ending its wait for the refresh.
func TestAuthRefreshFailure_RequestDeadline(t *testing.T) {
	t.Run("prazo-da-request-estoura-no-refresh", func(t *testing.T) {
		held := newHeldRefresh()
		stack := newRefreshStack(t, refreshStackConfig{retry: planeTestRetryOptions(), reply: held.reply})
		// Registered after the servers, so it runs before their Close.
		t.Cleanup(held.open)

		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()

		var (
			err  error
			done = make(chan struct{})
		)

		go func() {
			defer close(done)

			err = stack.v1Get(ctx)
		}()

		// The Access Manager still holds the exchange: the read must end on its
		// own deadline, not on the exchange ceiling.
		waitOrFail(t, held.started, "the refresh exchange to start")
		waitOrFail(t, done, "the read to end on its own deadline")

		require.Error(t, err)
		assert.True(t, sdkerrors.IsTimeoutError(err), "got %v", err)
		assert.False(t, sdkerrors.IsAuthenticationError(err))
		assert.Len(t, stack.ledger.requests(), 1)
		assert.EqualValues(t, 2, stack.am.exchanges.Load())
	})
}

// refreshFollowerKey marks the follower's context.
type refreshFollowerKey struct{}

// followerPath is the ledger path the follower reads.
const followerPath = "/v1/organizations/" + refreshOrgID + "/ledgers/" + refreshFollowerLedgerID

const refreshFollowerLedgerID = "44444444-4444-4444-4444-444444444444"

// sharedRefresh wires two concurrent reads, a leader and a follower, onto one
// refresh exchange held by the Access Manager.
type sharedRefresh struct {
	held             *heldRefresh
	stack            *refreshStack
	followerAtLedger chan struct{}
	followerAtKey    chan struct{}
	atLedgerOnce     sync.Once
	atKeyOnce        sync.Once
}

func newSharedRefresh(t *testing.T) *sharedRefresh {
	t.Helper()

	shared := &sharedRefresh{
		held:             newHeldRefresh(),
		followerAtLedger: make(chan struct{}),
		followerAtKey:    make(chan struct{}),
	}

	shared.stack = newRefreshStack(t, refreshStackConfig{
		retry: planeTestRetryOptions(),
		reply: shared.held.reply,
		wrapAuth: func(cfg *authRoundTripperConfig) {
			realKey := cfg.refreshKey
			cfg.refreshKey = func(ctx context.Context) (string, error) {
				if ctx.Value(refreshFollowerKey{}) != nil {
					shared.atKeyOnce.Do(func() { close(shared.followerAtKey) })
				}

				return realKey(ctx)
			}
		},
		hook: shared.followerHook,
	})
	// Open the held exchange before the servers close, whatever the outcome.
	t.Cleanup(shared.held.open)

	return shared
}

// followerHook keeps the follower's 401 back until the leader's exchange is in
// flight, so the follower joins that exchange instead of starting one.
func (s *sharedRefresh) followerHook(r *http.Request, _ int) {
	if r.Header.Get("Authorization") != "Bearer "+refreshTokenA || r.URL.Path != followerPath {
		return
	}

	s.atLedgerOnce.Do(func() { close(s.followerAtLedger) })

	select {
	case <-s.held.started:
	case <-time.After(5 * time.Second):
	case <-r.Context().Done():
	}
}

// TestAuthRefreshFailure_LeaderDeadline covers the leader's deadline ending
// only its own wait for a refresh shared with another request.
func TestAuthRefreshFailure_LeaderDeadline(t *testing.T) {
	t.Run("prazo-do-lider-nao-vaza", func(t *testing.T) {
		shared := newSharedRefresh(t)
		facade := newLedgersFacade(shared.stack.planes.Ledger, false)

		var (
			wg                     sync.WaitGroup
			leaderErr, followerErr error
			followerLedger         *models.Ledger
			leaderDone             = make(chan struct{})
		)

		wg.Go(func() {
			ctx := context.WithValue(context.Background(), refreshFollowerKey{}, true)
			followerLedger, followerErr = facade.Get(ctx, refreshOrgID, refreshFollowerLedgerID)
		})

		waitOrFail(t, shared.followerAtLedger, "the follower to reach the ledger")

		leaderCtx, cancelLeader := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancelLeader()

		wg.Go(func() {
			defer close(leaderDone)

			_, leaderErr = facade.Get(leaderCtx, refreshOrgID, refreshLedgerID)
		})

		waitOrFail(t, shared.held.started, "the leader's exchange to start")

		// The follower reaches the shared refresh after this signal. If it lost
		// the processor for longer than the leader's deadline between the signal
		// and joining the flight, it would open a second refresh and the exchange
		// count below would be 3 (a theoretical flake, not seen in practice).
		waitOrFail(t, shared.followerAtKey, "the follower to reach the refresh")

		// The leader must leave on its own deadline while the Access Manager
		// still holds the exchange.
		waitOrFail(t, leaderDone, "the leader to end on its own deadline")
		shared.held.open()

		allDone := make(chan struct{})

		go func() {
			wg.Wait()
			close(allDone)
		}()

		waitOrFail(t, allDone, "both reads to return")

		require.Error(t, leaderErr)
		assert.True(t, sdkerrors.IsTimeoutError(leaderErr), "got %v", leaderErr)
		assert.False(t, sdkerrors.IsAuthenticationError(leaderErr))

		require.NoError(t, followerErr)
		require.NotNil(t, followerLedger)

		assert.EqualValues(t, 2, shared.stack.am.exchanges.Load(), "both reads share one refresh exchange")
		assert.Equal(t, []string{"Bearer " + refreshTokenA, "Bearer " + refreshTokenB}, followerAuths(shared.stack.ledger.requests()))
	})
}

// followerAuths lists the Authorization headers the follower's reads carried.
func followerAuths(reqs []ledgerReq) []string {
	var auths []string

	for _, req := range reqs {
		if req.path == followerPath {
			auths = append(auths, req.header.Get("Authorization"))
		}
	}

	return auths
}
