// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// Identifiers of the captured exchanges below.
const (
	btOrgID    = "01a236dc-304a-7557-b4b5-cf2a76c1d768"
	btLedgerID = "01a236dc-307a-7de1-b3a0-5694b791c6d6"
	// btUnknownLedgerID is the ledger id of the captured exchange on a ledger
	// that does not exist.
	btUnknownLedgerID = "01a236dc-0000-7000-8000-000000000000"
	btTotals          = "/organizations/" + btOrgID + "/ledgers/" + btLedgerID + "/balances/metrics/totals"
)

// The literals below are response bodies captured from a local Midaz ledger
// (develop, auth off) on 2026-12-02, in compact form with the server's key
// order, except the ones marked as derived or inferred.
const (
	// GET .../balances/metrics/totals?balance_key=default&asset_code=BRL, 200,
	// the same body on /v1 and /v2: two non-external balances (the external
	// account's default balance is left out)
	btTotalsDefaultBRL = `{"balanceKey":"default","assetCode":"BRL","available":"150.5","onHold":"0","count":2}`
	// GET ...?balance_key=default&asset_code=brl, 200: the asset compared
	// exactly answers zero totals
	btTotalsAssetLowercase = `{"balanceKey":"default","assetCode":"brl","available":"0","onHold":"0","count":0}`
	// GET ...?balance_key=naoexiste&asset_code=BRL, 200
	btTotalsUnknownKey = `{"balanceKey":"naoexiste","assetCode":"BRL","available":"0","onHold":"0","count":0}`
	// GET ...?balance_key=default&asset_code=BRL on btUnknownLedgerID, 200
	btTotalsUnknownLedger = `{"balanceKey":"default","assetCode":"BRL","available":"0","onHold":"0","count":0}`
	// Derived: the local ledger has no such values. Amounts past float64
	// precision and a count past int32, in the shape of btTotalsDefaultBRL.
	btTotalsExactValues = `{"balanceKey":"default","assetCode":"BRL","available":"1234567890123.00000001","onHold":"0.00000002","count":3000000000}`
	// /v2, balance_key with whitespace, 400/0082 in application/problem+json
	btErrFilterV2 = `{"type":"https://errors.lerian.studio/v1/0082","title":"Invalid Query Parameter","status":400,"detail":"One or more query parameters are in an incorrect format. Please check the following parameters 'balance_key' and ensure they meet the required format before trying again.","code":"0082","entityType":"Balance"}`
	// /v1, balance_key absent, 400/0082 in the legacy application/json shape
	btErrFilterV1 = `{"title":"Invalid Query Parameter","message":"One or more query parameters are in an incorrect format. Please check the following parameters 'balance_key' and ensure they meet the required format before trying again.","code":"0082"}`
	// Inferred: 404/0484 of a route the current ledger does not have
	// (.../balances/metrics/naoexiste), taken as what a server older than 4.4.0
	// answers on the totals route. Not executed against an older server.
	btErrNoRouteV2 = `{"type":"https://errors.lerian.studio/v1/0484","title":"Route Not Found","status":404,"detail":"The requested route does not exist. Please verify the HTTP method and path and try again.","code":"0484"}`
	// Inferred: the /v1 legacy shape of the same 404/0484.
	btErrNoRouteV1 = `{"code":"0484","message":"The requested route does not exist. Please verify the HTTP method and path and try again.","title":"Route Not Found"}`
	// Derived: 503/0542 was not reproduced on the local ledger; the code comes
	// from the operation's description in the contract, the problem+json shape
	// from btErrFilterV2, the title and detail are written here.
	btErrUnavailableV2 = `{"type":"https://errors.lerian.studio/v1/0542","title":"Service Unavailable","status":503,"detail":"The balance state could not be read. Please try again.","code":"0542","entityType":"Balance"}`
	// Derived: the same 503/0542 in the /v1 legacy shape of btErrFilterV1 and
	// btErrNoRouteV1.
	btErrUnavailableV1 = `{"title":"Service Unavailable","message":"The balance state could not be read. Please try again.","code":"0542"}`
)

// btSurface is one of the two facades, reached over a ledger client.
type btSurface struct {
	name            string
	operation       string
	path            string
	orgParam        string
	refusalType     string
	refusalBody     string
	noRouteBody     string
	unavailableBody string
	read            func(ctx context.Context, ledger *genledger.ClientWithResponses, org, ledgerID, balanceKey, assetCode string) (*models.BalanceTotals, error)
}

func btSurfaces() []btSurface {
	return []btSurface{
		{
			name: "v1", operation: "Balances.GetBalanceTotals", path: "/v1" + btTotals, orgParam: "organizationID",
			refusalType: "application/json", refusalBody: btErrFilterV1, noRouteBody: btErrNoRouteV1, unavailableBody: btErrUnavailableV1,
			read: func(ctx context.Context, ledger *genledger.ClientWithResponses, org, ledgerID, balanceKey, assetCode string) (*models.BalanceTotals, error) {
				return newBalancesFacade(ledger, true).GetBalanceTotals(ctx, org, ledgerID, balanceKey, assetCode)
			},
		},
		{
			name: "v2", operation: "V2.Balances.GetBalanceTotals", path: "/v2" + btTotals, orgParam: "orgID",
			refusalType: "application/problem+json", refusalBody: btErrFilterV2, noRouteBody: btErrNoRouteV2, unavailableBody: btErrUnavailableV2,
			read: func(ctx context.Context, ledger *genledger.ClientWithResponses, org, ledgerID, balanceKey, assetCode string) (*models.BalanceTotals, error) {
				return newBalancesV2Facade(ledger, true).GetBalanceTotals(ctx, org, ledgerID, balanceKey, assetCode)
			},
		},
	}
}

// btQuery is the exact query a totals read must carry: the two filters and no
// other parameter.
func btQuery(balanceKey, assetCode string) url.Values {
	return url.Values{"balance_key": {balanceKey}, "asset_code": {assetCode}}
}

// assertBTTotals checks a decoded result field by field, the amounts as exact
// decimals.
func assertBTTotals(t *testing.T, got *models.BalanceTotals, balanceKey, assetCode, available, onHold string, count int64) {
	t.Helper()

	require.NotNil(t, got)
	assert.Equal(t, balanceKey, got.BalanceKey)
	assert.Equal(t, assetCode, got.AssetCode)
	assert.True(t, decimal.RequireFromString(available).Equal(got.Available), "available = %s, want %s", got.Available, available)
	assert.True(t, decimal.RequireFromString(onHold).Equal(got.OnHold), "onHold = %s, want %s", got.OnHold, onHold)
	assert.Equal(t, count, got.Count)
}

// assertBTLocalRefusal checks a refusal made before any request: a validation
// error of the surface's operation that names the parameter.
func assertBTLocalRefusal(t *testing.T, s btSurface, err error, wantParam string) {
	t.Helper()

	require.Error(t, err)
	assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)

	var sdkErr *sdkerrors.Error
	require.ErrorAs(t, err, &sdkErr)
	assert.Equal(t, s.operation, sdkErr.Operation)
	assert.Contains(t, err.Error(), wantParam)
}

// btRefusingServer fails the test if any request reaches it.
func btRefusingServer(t *testing.T) (*apServer, *httptest.Server) {
	t.Helper()

	return newAPServerFunc(t, func(*http.Request) (int, string) {
		t.Error("server must not be hit for a locally refused read")
		return http.StatusOK, btTotalsDefaultBRL
	})
}

// newRetryingBalancesLedgerClient builds a ledger client whose retry engine is
// ENABLED, so a retryable read is retried.
func newRetryingBalancesLedgerClient(t *testing.T, srv *httptest.Server) *genledger.ClientWithResponses {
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

	return planes.Ledger
}

func TestBalanceTotalsFacade_Reads(t *testing.T) {
	for _, s := range btSurfaces() {
		// totais-lidos-v1, totais-lidos-v2
		t.Run("totais-lidos-"+s.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, btTotalsDefaultBRL)

			got, err := s.read(context.Background(), newTestLedgerClient(t, srv), btOrgID, btLedgerID, "default", "BRL")
			require.NoError(t, err)

			req := rec.only(t)
			assert.Equal(t, http.MethodGet, req.method)
			assert.Equal(t, s.path, req.path)
			assert.Equal(t, btQuery("default", "BRL"), req.query)
			assert.Empty(t, req.body, "the totals read carries no body")

			assertBTTotals(t, got, "default", "BRL", "150.5", "0", 2)
		})
	}

	zeroBodies := []struct {
		name       string
		ledgerID   string
		balanceKey string
		assetCode  string
		body       string
	}{
		{"balance key that does not exist", btLedgerID, "naoexiste", "BRL", btTotalsUnknownKey},
		{"asset in a different case", btLedgerID, "default", "brl", btTotalsAssetLowercase},
		{"ledger that does not exist", btUnknownLedgerID, "default", "BRL", btTotalsUnknownLedger},
	}

	for _, s := range btSurfaces() {
		for _, zb := range zeroBodies {
			t.Run("totais-zerados-entregues/"+s.name+"/"+zb.name, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusOK, zb.body)

				got, err := s.read(context.Background(), newTestLedgerClient(t, srv), btOrgID, zb.ledgerID, zb.balanceKey, zb.assetCode)
				require.NoError(t, err)

				assertBTTotals(t, got, zb.balanceKey, zb.assetCode, "0", "0", 0)
				assert.Len(t, rec.all(), 1)
			})
		}
	}
}

func TestBalanceTotalsFacade_FiltersSentAsGiven(t *testing.T) {
	for _, s := range btSurfaces() {
		t.Run("filtros-enviados-como-informados/"+s.name, func(t *testing.T) {
			// Captured as the reply to balance_key=default&asset_code=brl; reused
			// here as the reply to DEFAULT and brl.
			rec, srv := newAPServer(t, http.StatusOK, btTotalsAssetLowercase)

			got, err := s.read(context.Background(), newTestLedgerClient(t, srv), btOrgID, btLedgerID, "DEFAULT", "brl")
			require.NoError(t, err)

			req := rec.only(t)
			assert.Equal(t, btQuery("DEFAULT", "brl"), req.query)

			assertBTTotals(t, got, "default", "brl", "0", "0", 0)
		})
	}
}

func TestBalanceTotalsFacade_ExactValues(t *testing.T) {
	for _, s := range btSurfaces() {
		t.Run("valores-exatos/"+s.name, func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusOK, btTotalsExactValues)

			got, err := s.read(context.Background(), newTestLedgerClient(t, srv), btOrgID, btLedgerID, "default", "BRL")
			require.NoError(t, err)

			assertBTTotals(t, got, "default", "BRL", "1234567890123.00000001", "0.00000002", 3000000000)
		})
	}
}

func TestBalanceTotalsFacade_LocalFilterRefusals(t *testing.T) {
	tests := []struct {
		scenario   string
		balanceKey string
		assetCode  string
		wantParam  string
		notParam   string
	}{
		{"balance-key-vazia-recusada", "", "BRL", "balanceKey", ""},
		{"balance-key-vazia-recusada/both empty", "", "", "balanceKey", "assetCode"},
		{"asset-code-vazio-recusado", "default", "", "assetCode", ""},
	}

	for _, s := range btSurfaces() {
		for _, tt := range tests {
			scenario, variant, _ := strings.Cut(tt.scenario, "/")

			name := scenario + "/" + s.name
			if variant != "" {
				name += "/" + variant
			}

			t.Run(name, func(t *testing.T) {
				rec, srv := btRefusingServer(t)

				got, err := s.read(context.Background(), newTestLedgerClient(t, srv), btOrgID, btLedgerID, tt.balanceKey, tt.assetCode)
				assertBTLocalRefusal(t, s, err, tt.wantParam)

				if tt.notParam != "" {
					assert.NotContains(t, err.Error(), tt.notParam)
				}

				assert.Nil(t, got)
				assert.Empty(t, rec.all(), "a refused filter must never reach the server")
			})
		}
	}
}

func TestBalanceTotalsFacade_PathIDRefusals(t *testing.T) {
	valid := [2]string{btOrgID, btLedgerID}

	for _, s := range btSurfaces() {
		for position, param := range [2]string{s.orgParam, "ledgerID"} {
			for _, bad := range []string{"", "..", "a/b", "a%2Fb", " " + valid[position]} {
				t.Run("id-invalido-recusado-nos-totais/"+s.name+"/"+param+"="+strconv.Quote(bad), func(t *testing.T) {
					rec, srv := btRefusingServer(t)

					values := valid
					values[position] = bad

					got, err := s.read(context.Background(), newTestLedgerClient(t, srv), values[0], values[1], "default", "BRL")
					assertBTLocalRefusal(t, s, err, param)
					assert.Nil(t, got)
					assert.Empty(t, rec.all(), "a refused path id must never reach the server")
				})
			}
		}

		t.Run("id-invalido-recusado-nos-totais/"+s.name+"/ids before filters", func(t *testing.T) {
			rec, srv := btRefusingServer(t)

			got, err := s.read(context.Background(), newTestLedgerClient(t, srv), "", btLedgerID, "", "BRL")
			assertBTLocalRefusal(t, s, err, s.orgParam)
			assert.NotContains(t, err.Error(), "balanceKey", "the path ids are checked before the filters")
			assert.Nil(t, got)
			assert.Empty(t, rec.all())
		})
	}
}

func TestBalanceTotalsFacade_NonEmptyFilterReachesTheServer(t *testing.T) {
	// Only the empty string is refused locally; the server refuses the rest with
	// 0082.
	for _, s := range btSurfaces() {
		for _, key := range []string{"a b", "   ", strings.Repeat("a", 101)} {
			t.Run("filtro-nao-vazio-segue-ao-servidor/"+s.name+"/"+strconv.Quote(key), func(t *testing.T) {
				// Captured 0082 bodies reused for all three values (/v2: the
				// whitespace and 101-character captures, byte-identical; /v1: the
				// sem-balance-key-v1 capture); only-spaces was not captured.
				rec, srv := newAPServer(t, http.StatusBadRequest, s.refusalBody)

				got, err := s.read(context.Background(), newTestLedgerClient(t, srv), btOrgID, btLedgerID, key, "BRL")
				require.Error(t, err)

				req := rec.only(t)
				assert.Equal(t, btQuery(key, "BRL"), req.query, "the filter reaches the server as given")

				var sdkErr *sdkerrors.Error
				require.ErrorAs(t, err, &sdkErr)
				assert.Equal(t, http.StatusBadRequest, sdkerrors.GetStatusCode(err))
				assert.Equal(t, "0082", sdkErr.APICode)
				assert.Nil(t, got)
			})
		}
	}
}

func TestBalanceTotalsFacade_ServerRefusalsKeepStatusAndCode(t *testing.T) {
	type refusal struct {
		name        string
		status      int
		contentType string
		body        string
		wantCode    string
	}

	for _, s := range btSurfaces() {
		refusals := []refusal{
			// filtro-invalido-repassado-v1, filtro-invalido-repassado-v2
			{"filtro-invalido-repassado-" + s.name, http.StatusBadRequest, s.refusalType, s.refusalBody, "0082"},
			// inferred bodies, see btErrNoRouteV2
			{"servidor-sem-a-rota-de-totais/" + s.name, http.StatusNotFound, s.refusalType, s.noRouteBody, "0484"},
			// derived bodies, client without retry
			{"indisponibilidade-repassada/" + s.name, http.StatusServiceUnavailable, s.refusalType, s.unavailableBody, "0542"},
		}

		for _, tt := range refusals {
			t.Run(tt.name, func(t *testing.T) {
				var (
					mu    sync.Mutex
					paths []string
				)

				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					mu.Lock()
					paths = append(paths, r.URL.Path)
					mu.Unlock()

					w.Header().Set("Content-Type", tt.contentType)
					w.WriteHeader(tt.status)
					_, _ = w.Write([]byte(tt.body))
				}))
				t.Cleanup(srv.Close)

				got, err := s.read(context.Background(), newTestLedgerClient(t, srv), btOrgID, btLedgerID, "default", "BRL")
				require.Error(t, err)

				var sdkErr *sdkerrors.Error
				require.ErrorAs(t, err, &sdkErr)
				assert.Equal(t, tt.status, sdkerrors.GetStatusCode(err))
				assert.Equal(t, tt.wantCode, sdkErr.APICode)
				assert.Nil(t, got)

				mu.Lock()
				defer mu.Unlock()
				assert.Equal(t, []string{s.path}, paths, "one request, and no alternative path is tried")
			})
		}
	}
}

func TestBalanceTotalsFacade_EmptySuccessBody(t *testing.T) {
	// Derived bodies. A 2xx without the totals is an error with a nil result,
	// never zero totals the server did not state.
	for _, s := range btSurfaces() {
		for _, body := range []string{"", "null", "{}"} {
			t.Run("corpo-vazio-nos-totais/"+s.name+"/"+strconv.Quote(body), func(t *testing.T) {
				srv := emptyBodyServer(t, http.StatusOK, body)

				got, err := s.read(context.Background(), newTestLedgerClient(t, srv), btOrgID, btLedgerID, "default", "BRL")
				require.Error(t, err)
				assert.True(t, sdkerrors.IsResponseDecodeError(err), "want a response-decode error, got %v", err)
				assert.Nil(t, got, "the result must be nil alongside the error")
			})
		}
	}
}

func TestBalanceTotalsFacade_IncompleteTotalsRefused(t *testing.T) {
	// Derived bodies: a 2xx object that does not carry available, onHold and
	// count decodes into zero totals; the read refuses it instead.
	bodies := []struct {
		name string
		body string
	}{
		{"object with a space", `{ }`},
		{"object with a newline", "{\n}"},
		{"message only", `{"message":"ok"}`},
		{"balanceKey and assetCode only", `{"balanceKey":"default","assetCode":"BRL"}`},
		{"no available", `{"balanceKey":"default","assetCode":"BRL","onHold":"0","count":2}`},
		{"no onHold", `{"balanceKey":"default","assetCode":"BRL","available":"150.5","count":2}`},
		{"no count", `{"balanceKey":"default","assetCode":"BRL","available":"150.5","onHold":"0"}`},
		{"available null", `{"balanceKey":"default","assetCode":"BRL","available":null,"onHold":"0","count":2}`},
		{"onHold null", `{"balanceKey":"default","assetCode":"BRL","available":"150.5","onHold":null,"count":2}`},
		{"count null", `{"balanceKey":"default","assetCode":"BRL","available":"150.5","onHold":"0","count":null}`},
	}

	for _, s := range btSurfaces() {
		for _, b := range bodies {
			t.Run("totais-incompletos-recusados/"+s.name+"/"+b.name, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusOK, b.body)

				got, err := s.read(context.Background(), newTestLedgerClient(t, srv), btOrgID, btLedgerID, "default", "BRL")
				require.Error(t, err)
				assert.True(t, sdkerrors.IsResponseDecodeError(err), "want a response-decode error, got %v", err)

				var sdkErr *sdkerrors.Error
				require.ErrorAs(t, err, &sdkErr)
				assert.Equal(t, s.operation, sdkErr.Operation)
				assert.Nil(t, got, "the result must be nil alongside the error")
				assert.Len(t, rec.all(), 1)
			})
		}
	}
}

func TestBalanceTotalsFacade_ReadRetriedOn503(t *testing.T) {
	// The 503 bodies are derived (see btErrUnavailableV2); the 200 body is
	// captured.
	for _, s := range btSurfaces() {
		t.Run("leitura-de-totais-repetida-em-503/"+s.name, func(t *testing.T) {
			var calls atomic.Int32

			rec, srv := newAPServerFunc(t, func(*http.Request) (int, string) {
				if calls.Add(1) == 1 {
					return http.StatusServiceUnavailable, s.unavailableBody
				}

				return http.StatusOK, btTotalsDefaultBRL
			})

			got, err := s.read(context.Background(), newRetryingBalancesLedgerClient(t, srv), btOrgID, btLedgerID, "default", "BRL")
			require.NoError(t, err)

			reqs := rec.all()
			require.Len(t, reqs, 2, "one 503 and one retry")

			for _, req := range reqs {
				assert.Equal(t, http.MethodGet, req.method)
				assert.Equal(t, s.path, req.path)
				assert.Equal(t, btQuery("default", "BRL"), req.query)
				assert.Empty(t, req.body)
			}

			assert.Equal(t, reqs[0].raw, reqs[1].raw, "the retry sends the same request")

			assertBTTotals(t, got, "default", "BRL", "150.5", "0", 2)
		})
	}
}
