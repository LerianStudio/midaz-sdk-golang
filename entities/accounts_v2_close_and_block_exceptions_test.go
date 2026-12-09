// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

// Identifiers of the captured exchanges below.
const (
	acOrgID              = "01a23397-d489-7919-8cf2-598e042fba77"
	acLedgerID           = "01a23397-d49e-797f-9cf9-5ce926d5e27f"
	acAccountID          = "01a23397-d4d2-7efa-b8e2-a3fc8689aa5e"
	acAlias              = "@saldo-11068"
	acAccountsURL        = "/v2/organizations/" + acOrgID + "/ledgers/" + acLedgerID + "/accounts"
	acAccountURL         = acAccountsURL + "/" + acAccountID
	acCloseURL           = acAccountURL + "/close"
	acBlockExceptionsURL = acAccountsURL + "/block-exceptions"
)

// The literals below are request and response bodies captured from a local
// Midaz ledger (develop, contract of 4.6.0) on 2026-12-01, in compact form with
// the server's key order. Tests compare against them; none is produced by the
// SDK's own marshal. The ledger served the problem bodies as
// application/problem+json; the test server serves them as application/json,
// which changes nothing, because the SDK decodes a refusal from its body.
const (
	// POST accounts/{id}/close, 204 with no body: fechamento-aceito
	acCloseAccepted = ``
	// GET accounts/{id} after the close, 200: closedAt filled, status unchanged
	acAccountAfterClose = `{"id":"01a23397-d4d2-7efa-b8e2-a3fc8689aa5e","name":"zero-11068","parentAccountId":null,"entityId":null,"holderId":"e15ea4d9-2dbd-536c-8d86-100b1ced9148","assetCode":"BRL","organizationId":"01a23397-d489-7919-8cf2-598e042fba77","ledgerId":"01a23397-d49e-797f-9cf9-5ce926d5e27f","portfolioId":null,"segmentId":null,"status":{"code":"ACTIVE","description":null},"alias":"@zero-11068","type":"deposit","blocked":false,"holderCheckSkipped":false,"createdAt":"2026-12-01T21:51:58.165217Z","updatedAt":"2026-12-01T21:51:58.165217Z","deletedAt":null,"closedAt":"2026-12-01T21:52:00.350131Z"}`
	// POST accounts/{id}/close of a closed account, 409/0521
	acErrAlreadyClosed = `{"type":"https://errors.lerian.studio/v1/0521","title":"Account Already Closed Error","status":409,"detail":"The account is already closed and cannot be closed again. The recorded closing instant is preserved; please review the account state and try again if this was unexpected.","code":"0521","entityType":"Account"}`
	// POST accounts/{id}/close of an account with a balance, 422/0523
	acErrBalanceNotZero = `{"type":"https://errors.lerian.studio/v1/0523","title":"Account Balance Not Zero Error","status":422,"detail":"The account cannot be closed because at least one of its balances still holds available funds, funds on hold or used overdraft. Please settle every balance to exactly zero and try again.","code":"0523","entityType":"Account"}`
	// POST accounts/{id}/close of an external account, 422/0074
	acErrExternalAccount = `{"type":"https://errors.lerian.studio/v1/0074","title":"External Account Modification Prohibited","status":422,"detail":"Accounts of type 'external' cannot be deleted or modified as they are used for traceability with external systems. Please review your request and ensure operations are only performed on internal accounts.","code":"0074","entityType":"Account"}`
	// POST accounts/{id}/close of an id that does not exist, 404/0007
	acErrAccountNotFound = `{"type":"https://errors.lerian.studio/v1/0007","title":"Entity Not Found","status":404,"detail":"No entity was found for the given ID. Please make sure to use the correct ID for the entity you are trying to manage.","code":"0007","entityType":"Account"}`

	// POST accounts/block-exceptions with and without ttl, the request sent
	acBlockExceptionsRequest = `{"exceptions":[{"accountAlias":"@saldo-11068","amount":"10.00","ttl":60},{"accountAlias":"@saldo-11068","amount":"5"}]}`
	// and its 201 answer
	acBlockExceptionsResponse = `{"exceptions":[{"accountBlockExceptionId":"01a23397-ddde-727a-b2ff-91f3e34e4782","accountAlias":"@saldo-11068","amount":"10.00","expiresAt":"2026-12-01T21:53:00.478159299Z"},{"accountBlockExceptionId":"01a23397-ddde-727e-9e06-8781f8827f00","accountAlias":"@saldo-11068","amount":"5","expiresAt":"2026-12-01T21:57:00.478159299Z"}]}`
	// POST accounts/block-exceptions for an alias the ledger lacks, 404/0507
	acErrAliasNotFound = `{"type":"https://errors.lerian.studio/v1/0507","title":"Account Block Exception Alias Not Found","status":404,"detail":"The 'accountAlias' of the exception at index 0 does not exist in this ledger: @naoexiste. No exception was created. Please verify the alias and try again.","code":"0507","entityType":"AccountBlockException"}`
	// POST accounts/block-exceptions with amount "-1", 400/0505
	acErrInvalidAmount = `{"type":"https://errors.lerian.studio/v1/0505","title":"Invalid Account Block Exception Amount","status":400,"detail":"The 'amount' of the exception at index 0 must be a positive decimal value. Please verify the amount and try again.","code":"0505","entityType":"AccountBlockException"}`

	// The two answers below are what the ledger served on /v1, which has neither
	// route. A server older than 4.6.0 is INFERRED to answer /v2 the same way;
	// this was not executed against an older server.
	//
	// POST /v1/.../accounts/{id}/close, 404/0484
	acErrRouteNotFound = `{"code":"0484","message":"The requested route does not exist. Please verify the HTTP method and path and try again.","title":"Route Not Found"}`
	// POST /v1/.../accounts/block-exceptions, 405/0485
	acErrMethodNotAllowed = `{"code":"0485","message":"The HTTP method is not allowed for the requested route. Please verify the method and try again.","title":"Method Not Allowed"}`
)

func newTestAccountsV2Facade(t *testing.T, srv *httptest.Server, enableIdempotency bool) *accountsV2Facade {
	t.Helper()

	return newV2Services(newTestLedgerClient(t, srv), enableIdempotency).Accounts
}

// acBlockExceptionsInput is the batch of the captured exchange: the first
// exception with a ttl of 60 seconds, the second without.
func acBlockExceptionsInput() *models.CreateAccountBlockExceptionsInput {
	return models.NewCreateAccountBlockExceptionsInput().
		WithExceptionTTL(acAlias, "10.00", 60).
		WithException(acAlias, "5")
}

func TestAccountsV2Facade_Close(t *testing.T) {
	t.Run("fechamento-aceito", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusNoContent, acCloseAccepted)

		err := newTestAccountsV2Facade(t, srv, false).Close(context.Background(), acOrgID, acLedgerID, acAccountID)
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPost, req.method)
		assert.Equal(t, acCloseURL, req.path)
		assert.Empty(t, req.raw)
		assert.Empty(t, req.body, "the close carries no body")
	})

	t.Run("closedat-lido-apos-fechamento", func(t *testing.T) {
		rec, srv := newAPServerFunc(t, func(r *http.Request) (int, string) {
			if r.Method == http.MethodPost {
				return http.StatusNoContent, acCloseAccepted
			}

			return http.StatusOK, acAccountAfterClose
		})

		f := newTestAccountsV2Facade(t, srv, false)

		require.NoError(t, f.Close(context.Background(), acOrgID, acLedgerID, acAccountID))
		require.Len(t, rec.all(), 1, "the close makes no read of its own")

		account, err := f.Get(context.Background(), acOrgID, acLedgerID, acAccountID)
		require.NoError(t, err)

		got := rec.all()
		require.Len(t, got, 2)
		assert.Equal(t, http.MethodPost, got[0].method)
		assert.Equal(t, acCloseURL, got[0].path)
		assert.Equal(t, http.MethodGet, got[1].method)
		assert.Equal(t, acAccountURL, got[1].path)

		require.NotNil(t, account.ClosedAt)
		assert.True(t, account.ClosedAt.Equal(time.Date(2026, 12, 1, 21, 52, 0, 350131000, time.UTC)), "got %v", account.ClosedAt)
		assert.Equal(t, "ACTIVE", account.Status.Code, "closing leaves the status as served")
	})
}

func TestAccountsV2Facade_CreateBlockExceptions(t *testing.T) {
	t.Run("lote-de-excecoes-aceito", func(t *testing.T) {
		// Also carries ttl-ausente-omitido and valor-enviado-como-digitado at the facade level.
		rec, srv := newAPServer(t, http.StatusCreated, acBlockExceptionsResponse)

		result, err := newTestAccountsV2Facade(t, srv, false).CreateBlockExceptions(context.Background(), acOrgID, acLedgerID, acBlockExceptionsInput())
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPost, req.method)
		assert.Equal(t, acBlockExceptionsURL, req.path)
		assert.Empty(t, req.raw)
		assert.JSONEq(t, acBlockExceptionsRequest, req.body, "the body matches the captured request")

		assert.Equal(t, &models.AccountBlockExceptions{
			Exceptions: []models.AccountBlockException{
				{
					AccountBlockExceptionID: "01a23397-ddde-727a-b2ff-91f3e34e4782",
					AccountAlias:            acAlias,
					Amount:                  "10.00",
					ExpiresAt:               time.Date(2026, 12, 1, 21, 53, 0, 478159299, time.UTC),
				},
				{
					AccountBlockExceptionID: "01a23397-ddde-727e-9e06-8781f8827f00",
					AccountAlias:            acAlias,
					Amount:                  "5",
					ExpiresAt:               time.Date(2026, 12, 1, 21, 57, 0, 478159299, time.UTC),
				},
			},
		}, result)
	})

	t.Run("limites-aceitos", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, acBlockExceptionsResponse)

		input := models.NewCreateAccountBlockExceptionsInput().
			WithException("@"+strings.Repeat("a", 99), "1").
			WithExceptionTTL(acAlias, "1", 1).
			WithExceptionTTL(acAlias, "1", 86400)
		for range 97 {
			input.WithException(acAlias, "1")
		}

		_, err := newTestAccountsV2Facade(t, srv, false).CreateBlockExceptions(context.Background(), acOrgID, acLedgerID, input)
		require.NoError(t, err)
		assert.Len(t, rec.all(), 1, "a batch at every limit is not refused locally and is sent")
	})
}

// acWrite is one of the two keyless writes, with the status and body the
// server answers it with on success.
type acWrite struct {
	name   string
	status int
	body   string
	call   func(ctx context.Context, f *accountsV2Facade) error
}

func acWrites() []acWrite {
	return []acWrite{
		{"Close", http.StatusNoContent, acCloseAccepted, func(ctx context.Context, f *accountsV2Facade) error {
			return f.Close(ctx, acOrgID, acLedgerID, acAccountID)
		}},
		{"CreateBlockExceptions", http.StatusCreated, acBlockExceptionsResponse, func(ctx context.Context, f *accountsV2Facade) error {
			_, err := f.CreateBlockExceptions(ctx, acOrgID, acLedgerID, acBlockExceptionsInput())
			return err
		}},
	}
}

// acKeyConfigs are the three configurations a keyless write must ignore: the
// default, the client idempotency option on, and a key and TTL in the context.
func acKeyConfigs() []struct {
	name string
	ctx  context.Context
	gate bool
} {
	return []struct {
		name string
		ctx  context.Context
		gate bool
	}{
		{"default", context.Background(), false},
		{"client idempotency on", context.Background(), true},
		{"key and ttl in the context", sdkctx.WithIdempotencyTTL(sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), 600), false},
	}
}

func TestAccountsV2Facade_WritesSendNoIdempotencyKey(t *testing.T) {
	scenarios := map[string]string{"Close": "fechamento-sem-chave", "CreateBlockExceptions": "excecoes-sem-chave"}

	for _, write := range acWrites() {
		if write.name == "CreateBlockExceptions" {
			continue // it sends the key by the create rule: TestAccountsV2Facade_CreateBlockExceptionsSendsKeyOnce.
		}

		for _, cfg := range acKeyConfigs() {
			t.Run(scenarios[write.name]+"/"+cfg.name, func(t *testing.T) {
				rec, srv := newAPServer(t, write.status, write.body)

				require.NoError(t, write.call(cfg.ctx, newTestAccountsV2Facade(t, srv, cfg.gate)))

				req := rec.only(t)
				assert.Empty(t, req.header.Values("X-Idempotency"), "%s never sends X-Idempotency", write.name)
				assert.Empty(t, req.header.Values("X-TTL"), "%s never sends X-TTL", write.name)
			})
		}
	}

	// Control: the same configurations DO stamp the facade's Create, so the rows
	// above are not passing because the configuration has no effect.
	t.Run("control: Create still stamps the key", func(t *testing.T) {
		for _, cfg := range acKeyConfigs()[1:] {
			rec, srv := newAPServer(t, http.StatusCreated, acAccountAfterClose)

			_, err := newTestAccountsV2Facade(t, srv, cfg.gate).Create(cfg.ctx, acOrgID, acLedgerID,
				models.NewCreateAccountInput("zero-11068", "BRL", "deposit"))
			require.NoError(t, err)
			assert.NotEmpty(t, rec.only(t).header.Get("X-Idempotency"), "%s: Create must still send X-Idempotency", cfg.name)
		}
	})
}

// newRetryingAccountsV2Facade builds the facade over a ledger client whose
// retry engine is ENABLED, so a request that is retryable is retried. The
// client gate is on, which must not matter to these keyless writes.
func newRetryingAccountsV2Facade(t *testing.T, srv *httptest.Server) *accountsV2Facade {
	t.Helper()

	planes, err := newPlaneClients(planeClientsConfig{
		ledgerURL: srv.URL,
		tracerURL: srv.URL + "/v1",
		auth: authRoundTripperConfig{
			tokenProvider: func(context.Context) (string, error) { return "tok-1", nil },
		},
		httpClient:   srv.Client(),
		retryOptions: fastRetryOpts(),
	})
	require.NoError(t, err)

	return newV2Services(planes.Ledger, true).Accounts
}

func TestAccountsV2Facade_WriteRetryIsNotAttempted(t *testing.T) {
	t.Run("control: a read is retried on 503", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusServiceUnavailable, "")

		_, err := newRetryingAccountsV2Facade(t, srv).Get(context.Background(), acOrgID, acLedgerID, acAccountID)
		require.Error(t, err)
		assert.Greater(t, len(rec.all()), 1, "the retry engine must be on, or the write rows prove nothing")
	})

	scenarios := map[string]string{"Close": "fechamento-nao-repetido", "CreateBlockExceptions": "excecoes-nao-repetidas"}

	for _, write := range acWrites() {
		t.Run(scenarios[write.name]+"/503", func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusServiceUnavailable, "")

			err := write.call(sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), newRetryingAccountsV2Facade(t, srv))
			require.Error(t, err)
			assert.Equal(t, http.StatusServiceUnavailable, sdkerrors.GetStatusCode(err))
			assert.Len(t, rec.all(), 1, "%s is sent exactly once", write.name)
		})
	}
}

// newAccountsV2OverFailingTransport builds the real plane chain (retry RT ->
// auth RT -> generated client) with the retry engine ENABLED over a transport
// that resets every connection.
func newAccountsV2OverFailingTransport(t *testing.T, attempts *atomic.Int32) *accountsV2Facade {
	t.Helper()

	planes, err := newPlaneClients(planeClientsConfig{
		ledgerURL: "http://ledger.test",
		tracerURL: "http://tracer.test/v1",
		auth: authRoundTripperConfig{
			tokenProvider: func(context.Context) (string, error) { return "tok-1", nil },
		},
		httpClient:   &http.Client{Transport: bcCountingTransportError{err: syscall.ECONNRESET, attempts: attempts}},
		retryOptions: fastRetryOpts(),
	})
	require.NoError(t, err)

	return newV2Services(planes.Ledger, true).Accounts
}

func TestAccountsV2Facade_TransportFailureIsNotRetried(t *testing.T) {
	t.Run("control: a read is retried on a reset connection", func(t *testing.T) {
		var attempts atomic.Int32

		_, err := newAccountsV2OverFailingTransport(t, &attempts).Get(context.Background(), acOrgID, acLedgerID, acAccountID)
		require.Error(t, err)
		assert.Greater(t, attempts.Load(), int32(1), "the retry engine must retry this failure, or the write rows prove nothing")
	})

	scenarios := map[string]string{"Close": "fechamento-nao-repetido", "CreateBlockExceptions": "excecoes-nao-repetidas"}

	for _, write := range acWrites() {
		t.Run(scenarios[write.name]+"/transport", func(t *testing.T) {
			var attempts atomic.Int32

			err := write.call(sdkctx.WithIdempotencyKey(context.Background(), "ctx-key"), newAccountsV2OverFailingTransport(t, &attempts))
			require.Error(t, err)
			require.ErrorIs(t, err, syscall.ECONNRESET, "the error of that one attempt is returned")
			assert.Equal(t, int32(1), attempts.Load(), "%s reaches the transport exactly once", write.name)
		})
	}
}

// acOperation is one of the two new operations, called with three path values
// in the order its path takes them; isNil reports a nil result alongside the
// error (always true for Close, which returns no result).
type acOperation struct {
	name     string
	scenario string
	params   [3]string
	call     func(ctx context.Context, f *accountsV2Facade, org, ledger, id string) (bool, error)
}

func acOperations() []acOperation {
	return []acOperation{
		{"Close", "id-invalido-recusado-no-fechamento", [3]string{"orgID", "ledgerID", "id"}, func(ctx context.Context, f *accountsV2Facade, org, ledger, id string) (bool, error) {
			return true, f.Close(ctx, org, ledger, id)
		}},
		{"CreateBlockExceptions", "id-invalido-recusado-nas-excecoes", [3]string{"orgID", "ledgerID", ""}, func(ctx context.Context, f *accountsV2Facade, org, ledger, _ string) (bool, error) {
			got, err := f.CreateBlockExceptions(ctx, org, ledger, acBlockExceptionsInput())
			return got == nil, err
		}},
	}
}

func TestAccountsV2Facade_PathIDRefusals(t *testing.T) {
	valid := [3]string{acOrgID, acLedgerID, acAccountID}

	for _, op := range acOperations() {
		for position, param := range op.params {
			if param == "" {
				continue
			}

			for _, bad := range []string{"", "..", "a/b", "a%2Fb", " " + valid[position]} {
				t.Run(op.scenario+"/"+param+"="+strconv.Quote(bad), func(t *testing.T) {
					rec, srv := newAPServer(t, http.StatusCreated, acBlockExceptionsResponse)

					values := valid
					values[position] = bad

					isNil, err := op.call(context.Background(), newTestAccountsV2Facade(t, srv, true), values[0], values[1], values[2])
					require.Error(t, err)
					assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)
					assert.Contains(t, err.Error(), "V2.Accounts."+op.name, "the error names the operation")
					// The exact labelled form requirePathIDs emits, so a wrong
					// parameter name fails the row ("id" alone is a substring of
					// "invalid").
					wantParam := param + " = " + strconv.Quote(bad)
					if bad == "" {
						wantParam = "missing required parameter: " + param
					}

					assert.Contains(t, err.Error(), wantParam, "the error names the parameter")
					assert.True(t, isNil)
					assert.Empty(t, rec.all(), "a refused path id must never reach the server")
				})
			}
		}
	}
}

func TestAccountsV2Facade_CreateBlockExceptionsLocalRefusals(t *testing.T) {
	tests := []struct {
		name      string
		input     *models.CreateAccountBlockExceptionsInput
		wantField string
	}{
		{"input-nulo-recusado", nil, "input cannot be nil"},
		{"lote-vazio-recusado", models.NewCreateAccountBlockExceptionsInput(), "exceptions"},
		{"item-invalido-identificado", models.NewCreateAccountBlockExceptionsInput().WithException(acAlias, "1").WithException(acAlias, "-1"), "exceptions[1].amount"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusCreated, acBlockExceptionsResponse)

			var got *models.AccountBlockExceptions

			var err error

			require.NotPanics(t, func() {
				got, err = newTestAccountsV2Facade(t, srv, true).CreateBlockExceptions(context.Background(), acOrgID, acLedgerID, tt.input)
			})
			require.Error(t, err)
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)
			assert.Contains(t, err.Error(), tt.wantField)
			assert.Nil(t, got)
			assert.Empty(t, rec.all(), "a locally refused batch must never reach the server")
		})
	}
}

func TestAccountsV2Facade_ServerRefusalsKeepStatusAndCode(t *testing.T) {
	closeCall := func(ctx context.Context, f *accountsV2Facade) (bool, error) {
		return true, f.Close(ctx, acOrgID, acLedgerID, acAccountID)
	}

	tests := []struct {
		name     string
		status   int
		body     string
		wantCode string
		call     func(ctx context.Context, f *accountsV2Facade) (bool, error)
	}{
		{"conta-ja-fechada-repassada", http.StatusConflict, acErrAlreadyClosed, "0521", closeCall},
		{"conta-com-saldo-repassada", http.StatusUnprocessableEntity, acErrBalanceNotZero, "0523", closeCall},
		{"conta-externa-repassada", http.StatusUnprocessableEntity, acErrExternalAccount, "0074", closeCall},
		{"conta-inexistente-repassada", http.StatusNotFound, acErrAccountNotFound, "0007", closeCall},
		{"alias-inexistente-repassado", http.StatusNotFound, acErrAliasNotFound, "0507", func(ctx context.Context, f *accountsV2Facade) (bool, error) {
			got, err := f.CreateBlockExceptions(ctx, acOrgID, acLedgerID, models.NewCreateAccountBlockExceptionsInput().WithException("@naoexiste", "1"))
			return got == nil, err
		}},
		// The captured 0505 answered amount "-1", which the SDK refuses locally;
		// here the server answers it to a batch the local validation accepted.
		{"recusa-de-valor-do-servidor-repassada", http.StatusBadRequest, acErrInvalidAmount, "0505", func(ctx context.Context, f *accountsV2Facade) (bool, error) {
			got, err := f.CreateBlockExceptions(ctx, acOrgID, acLedgerID, models.NewCreateAccountBlockExceptionsInput().WithException(acAlias, "1"))
			return got == nil, err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, tt.status, tt.body)

			isNil, err := tt.call(context.Background(), newTestAccountsV2Facade(t, srv, false))
			require.Error(t, err)

			var sdkErr *sdkerrors.Error
			require.ErrorAs(t, err, &sdkErr)
			assert.Equal(t, tt.status, sdkerrors.GetStatusCode(err))
			assert.Equal(t, tt.wantCode, sdkErr.APICode)
			assert.True(t, isNil)
			assert.Len(t, rec.all(), 1)
		})
	}
}

func TestAccountsV2Facade_ServerWithoutTheRoute(t *testing.T) {
	// INFERRED, not executed against an older server: the answers are the ones
	// the ledger served on /v1, which has neither route. The SDK passes the
	// refusal on with the served status.
	tests := []struct {
		name   string
		status int
		body   string
		op     string
	}{
		{"servidor-sem-a-rota-de-fechamento", http.StatusNotFound, acErrRouteNotFound, "Close"},
		{"servidor-sem-a-rota-de-excecoes/404", http.StatusNotFound, acErrRouteNotFound, "CreateBlockExceptions"},
		{"servidor-sem-a-rota-de-excecoes/405", http.StatusMethodNotAllowed, acErrMethodNotAllowed, "CreateBlockExceptions"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, srv := newAPServer(t, tt.status, tt.body)

			for _, op := range acOperations() {
				if op.name != tt.op {
					continue
				}

				isNil, err := op.call(context.Background(), newTestAccountsV2Facade(t, srv, false), acOrgID, acLedgerID, acAccountID)
				require.Error(t, err)
				assert.Equal(t, tt.status, sdkerrors.GetStatusCode(err))
				assert.True(t, isNil, "no model comes back")
			}
		})
	}
}

func TestAccountsV2Facade_CreateBlockExceptionsEmptySuccessBody(t *testing.T) {
	// corpo-vazio-em-excecoes: a 2xx without the result is an error with a nil
	// result, never an empty batch.
	for _, body := range []string{"", "null", "{}"} {
		t.Run("corpo-vazio-em-excecoes/"+strconv.Quote(body), func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusCreated, body)

			got, err := newTestAccountsV2Facade(t, srv, false).CreateBlockExceptions(context.Background(), acOrgID, acLedgerID, acBlockExceptionsInput())
			require.Error(t, err)
			assert.True(t, sdkerrors.IsResponseDecodeError(err), "want a response-decode error, got %v", err)
			assert.Nil(t, got, "the result must be nil alongside the error")
		})
	}
}

// TestAccountsV2Facade_CreateBlockExceptionsSendsKeyOnce covers IK-11, IK-13 and
// IK-14: X-Idempotency follows the create rule (the context key k2, a generated
// one, or none), and the batch is sent once on a 503 or a 500 without fence,
// since Midaz 4.6 serves the route without honoring the key.
func TestAccountsV2Facade_CreateBlockExceptionsSendsKeyOnce(t *testing.T) {
	for _, cfg := range keyOnceConfigs() {
		for _, status := range []int{http.StatusServiceUnavailable, http.StatusInternalServerError} {
			t.Run(cfg.name+"/"+strconv.Itoa(status), func(t *testing.T) {
				assertKeyOnce(t, cfg, status, func(ctx context.Context, v2 V2Services) error {
					_, err := v2.Accounts.CreateBlockExceptions(ctx, acOrgID, acLedgerID, acBlockExceptionsInput())
					return err
				})
			})
		}
	}
}
