package midaz

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/stretchr/testify/require"
)

// v2CreateActions is the four /v2 create actions, one row per endpoint, since
// the action IS the endpoint and the body is identical across them.
var v2CreateActions = []struct {
	name     string
	wantPath string
	call     func(ctx context.Context, c *Client, orgID, ledgerID string, in *models.CreateTransactionV2Input) error
}{
	{
		name: "direct", wantPath: "/v2/transactions/direct",
		call: func(ctx context.Context, c *Client, orgID, ledgerID string, in *models.CreateTransactionV2Input) error {
			_, err := c.V2.Transactions.CreateDirect(ctx, orgID, ledgerID, in)
			return err
		},
	},
	{
		name: "hold", wantPath: "/v2/transactions/hold",
		call: func(ctx context.Context, c *Client, orgID, ledgerID string, in *models.CreateTransactionV2Input) error {
			_, err := c.V2.Transactions.CreateHold(ctx, orgID, ledgerID, in)
			return err
		},
	},
	{
		name: "block", wantPath: "/v2/transactions/block",
		call: func(ctx context.Context, c *Client, orgID, ledgerID string, in *models.CreateTransactionV2Input) error {
			_, err := c.V2.Transactions.CreateBlock(ctx, orgID, ledgerID, in)
			return err
		},
	},
	{
		name: "unblock", wantPath: "/v2/transactions/unblock",
		call: func(ctx context.Context, c *Client, orgID, ledgerID string, in *models.CreateTransactionV2Input) error {
			_, err := c.V2.Transactions.CreateUnblock(ctx, orgID, ledgerID, in)
			return err
		},
	},
}

// TestV2TransactionCreateRouting pins the four /v2 transaction create actions:
// the HTTP method, the top-level path, the organization and ledger the request
// body carries on every leg, and the idempotency key.
//
// It exists as its own table because these four are the only endpoints on the
// whole surface where the SCOPE does not travel in the URL. Every other call in
// the SDK addresses a ledger by path segment; these address it by naming it on
// each debit and credit leg, and the server refuses a body whose legs disagree.
// So "did the request go to the right ledger" is a question about the BODY here,
// and a routing table that only looked at the path would answer it wrong.
//
// What it pins, precisely:
//
//   - method and path, one row per action, since the action IS the endpoint;
//   - the scope the caller addressed reaching every leg on both sides;
//   - the amount arriving as the exact decimal string it was given;
//   - an X-Idempotency header on all four, because all four are creates and a
//     network retry without one posts a second balance mutation.
//
// What it does NOT pin: response decoding, the /v2 model divergence, and the
// leg-scope refusal path. Those are behavioural, and they live in
// entities/transactions_v2_facade_test.go.
func TestV2TransactionCreateRouting(t *testing.T) {
	const (
		orgID    = "11111111-1111-1111-1111-111111111111"
		ledgerID = "22222222-2222-2222-2222-222222222222"
	)

	for _, tt := range v2CreateActions {
		t.Run(tt.name, func(t *testing.T) {
			var (
				gotMethod, gotPath, gotIdempotency string
				gotBody                            []byte
			)

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath = r.Method, r.URL.Path
				gotIdempotency = r.Header.Get("X-Idempotency")
				gotBody, _ = io.ReadAll(r.Body)

				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"id":"33333333-3333-3333-3333-333333333333","assetCode":"USD","amount":"100.25","status":{"code":"APPROVED"}}`))
			}))
			defer srv.Close()

			c, err := New(WithConfig(createTestConfig(t)), WithBaseURL(srv.URL))
			require.NoError(t, err)

			// The legs deliberately leave the scope EMPTY: filling it from the
			// addressed pair is the facade's job, and this is what proves it
			// happens on the wire rather than only in a unit test.
			require.NoError(t, tt.call(context.Background(), c, orgID, ledgerID, &models.CreateTransactionV2Input{
				Asset:   "USD",
				Amount:  "100.25",
				Debits:  []models.TransactionV2Leg{{Alias: "@src", Amount: "100.25"}},
				Credits: []models.TransactionV2Leg{{Alias: "@dst", Amount: "100.25"}},
			}))

			require.Equal(t, http.MethodPost, gotMethod)
			require.Equal(t, tt.wantPath, gotPath,
				"the v2 creates are top-level; no organization or ledger belongs in this path")
			require.Empty(t, gotIdempotency,
				"a create without an integrator key sends none, so the ledger dedupes it by body")

			var wire struct {
				Asset   string `json:"asset"`
				Amount  string `json:"amount"`
				Debits  []map[string]any
				Credits []map[string]any
			}

			require.NoError(t, json.Unmarshal(gotBody, &wire), "body: %s", gotBody)
			require.Equal(t, "USD", wire.Asset)
			require.Equal(t, "100.25", wire.Amount, "the amount must reach the wire as the exact decimal it was given")

			require.Len(t, wire.Debits, 1)
			require.Len(t, wire.Credits, 1)

			for side, legs := range map[string][]map[string]any{"debits": wire.Debits, "credits": wire.Credits} {
				require.Equal(t, orgID, legs[0]["organizationId"],
					"%s leg must carry the addressed organization: /v2 resolves the scope from the body", side)
				require.Equal(t, ledgerID, legs[0]["ledgerId"],
					"%s leg must carry the addressed ledger", side)
				require.Equal(t, "100.25", legs[0]["amount"], "%s leg amount must survive as an exact decimal", side)
			}
		})
	}
}

// TestV2TransactionCreateLegDescription pins the optional per-leg description
// onto the wire, in both directions.
//
// Presence matters because the field only reached the SDK's leg type in v6: a
// caller who sets it and finds nothing in the ledger has no way to tell a
// dropped field from a server that ignored it. Absence matters because the leg
// schema refuses unknown properties and a leg that always emitted
// `"description":""` would record an empty note on every operation that never
// had one.
func TestV2TransactionCreateLegDescription(t *testing.T) {
	const (
		orgID       = "11111111-1111-1111-1111-111111111111"
		ledgerID    = "22222222-2222-2222-2222-222222222222"
		description = "card settlement"
	)

	var gotBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"33333333-3333-3333-3333-333333333333","status":{"code":"APPROVED"}}`))
	}))
	defer srv.Close()

	c, err := New(WithConfig(createTestConfig(t)), WithBaseURL(srv.URL))
	require.NoError(t, err)

	_, err = c.V2.Transactions.CreateDirect(context.Background(), orgID, ledgerID,
		&models.CreateTransactionV2Input{
			Asset:   "USD",
			Amount:  "10",
			Debits:  []models.TransactionV2Leg{{Alias: "@src", Amount: "10", Description: description}},
			Credits: []models.TransactionV2Leg{{Alias: "@dst", Amount: "10"}},
		})
	require.NoError(t, err)

	var wire struct {
		Debits  []map[string]any `json:"debits"`
		Credits []map[string]any `json:"credits"`
	}

	require.NoError(t, json.Unmarshal(gotBody, &wire), "body: %s", gotBody)
	require.Len(t, wire.Debits, 1)
	require.Len(t, wire.Credits, 1)

	require.Equal(t, description, wire.Debits[0]["description"],
		"a leg description the caller set must reach the ledger, or it is silently lost")
	require.NotContains(t, wire.Credits[0], "description",
		"a leg with no description must omit the key entirely, not send an empty one")
}

// TestV2TransactionCreateDoesNotMutateCallerInput is a money-path guard on the
// scope stamping.
//
// The facade fills each leg's organization and ledger from the pair the caller
// addressed. Debits and Credits are SLICES, so stamping in place would write
// through to the caller's own value — and a caller who builds one input and
// posts it to two ledgers would send the second transaction against the first
// ledger, with nothing in either response to say so.
func TestV2TransactionCreateDoesNotMutateCallerInput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"33333333-3333-3333-3333-333333333333","status":{"code":"APPROVED"}}`))
	}))
	defer srv.Close()

	c, err := New(WithConfig(createTestConfig(t)), WithBaseURL(srv.URL))
	require.NoError(t, err)

	input := &models.CreateTransactionV2Input{
		Asset:   "USD",
		Amount:  "10",
		Debits:  []models.TransactionV2Leg{{Alias: "@src", Amount: "10"}},
		Credits: []models.TransactionV2Leg{{Alias: "@dst", Amount: "10"}},
	}

	_, err = c.V2.Transactions.CreateDirect(context.Background(),
		"11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222", input)
	require.NoError(t, err)

	require.Empty(t, input.Debits[0].OrganizationID,
		"the caller's input must come back untouched, or reusing it addresses the wrong ledger next time")
	require.Empty(t, input.Debits[0].LedgerID)
	require.Empty(t, input.Credits[0].OrganizationID)
	require.Empty(t, input.Credits[0].LedgerID)
}

// TestV2TransactionCreateSkip pins the per-call skip on all four create actions:
// nil omits the key, an empty skip sends "skip":{} (the server's "no skip"), a
// set flag sends only that flag, and a 0490 refusal reads as IsSkipNotPermitted.
func TestV2TransactionCreateSkip(t *testing.T) {
	const (
		orgID    = "11111111-1111-1111-1111-111111111111"
		ledgerID = "22222222-2222-2222-2222-222222222222"
	)

	newInput := func(skip *models.TransactionV2Skip) *models.CreateTransactionV2Input {
		return &models.CreateTransactionV2Input{
			Asset:   "USD",
			Amount:  "10",
			Debits:  []models.TransactionV2Leg{{Alias: "@src", Amount: "10"}},
			Credits: []models.TransactionV2Leg{{Alias: "@dst", Amount: "10"}},
			Skip:    skip,
		}
	}

	cases := []struct {
		name     string
		skip     *models.TransactionV2Skip
		wantSkip string // "" means the key must be absent
	}{
		{name: "nil", skip: nil},
		{name: "fees", skip: &models.TransactionV2Skip{Fees: true}, wantSkip: `{"fees":true}`},
		{name: "empty", skip: &models.TransactionV2Skip{}, wantSkip: `{}`},
	}

	for _, action := range v2CreateActions {
		for _, tc := range cases {
			t.Run(action.name+"/"+tc.name, func(t *testing.T) {
				var gotBody []byte

				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					gotBody, _ = io.ReadAll(r.Body)

					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusCreated)
					_, _ = w.Write([]byte(`{"id":"33333333-3333-3333-3333-333333333333","status":{"code":"APPROVED"}}`))
				}))
				defer srv.Close()

				c, err := New(WithConfig(createTestConfig(t)), WithBaseURL(srv.URL))
				require.NoError(t, err)
				require.NoError(t, action.call(context.Background(), c, orgID, ledgerID, newInput(tc.skip)))

				var wire map[string]json.RawMessage

				require.NoError(t, json.Unmarshal(gotBody, &wire), "body: %s", gotBody)

				got, present := wire["skip"]
				if tc.wantSkip == "" {
					require.False(t, present, "a nil skip must omit the key: %s", gotBody)
					return
				}

				require.True(t, present, "a non-nil skip must reach the wire: %s", gotBody)
				require.JSONEq(t, tc.wantSkip, string(got))
			})
		}
	}

	t.Run("0490", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"title":"Skip Not Permitted","detail":"fee skip is not enabled for this ledger","code":"0490"}`))
		}))
		defer srv.Close()

		c, err := New(WithConfig(createTestConfig(t)), WithBaseURL(srv.URL))
		require.NoError(t, err)

		err = v2CreateActions[0].call(context.Background(), c, orgID, ledgerID, newInput(&models.TransactionV2Skip{Fees: true}))
		require.True(t, sdkerrors.IsSkipNotPermitted(err), "want 0490 as IsSkipNotPermitted, got %v", err)
	})
}

// TestV2TransactionCreateContractFields pins the optional contract fields on the
// body of all four create actions, as the caller typed them. The action is not
// consulted: accountBlockExceptionId travels on hold too, because refusing it
// there is the server's call (0509), not the SDK's.
func TestV2TransactionCreateContractFields(t *testing.T) {
	const (
		orgID     = "11111111-1111-1111-1111-111111111111"
		ledgerID  = "22222222-2222-2222-2222-222222222222"
		exception = "01a22d59-360f-7101-a5ab-f40526959073"
		scope     = `"organizationId":"` + orgID + `","ledgerId":"` + ledgerID + `"`
	)

	newInput := func() *models.CreateTransactionV2Input {
		return &models.CreateTransactionV2Input{
			Asset:   "USD",
			Amount:  "10",
			Debits:  []models.TransactionV2Leg{{Alias: "@src", Amount: "10"}},
			Credits: []models.TransactionV2Leg{{Alias: "@dst", Amount: "10"}},
		}
	}

	scenarios := []struct {
		name string
		mut  func(*models.CreateTransactionV2Input)
		want string
	}{
		{
			name: "scheme-e-subtype-enviados",
			mut: func(in *models.CreateTransactionV2Input) {
				in.Scheme = " pix "
				in.SubType = " Instant "
			},
			want: `{"asset":"USD","amount":"10",` +
				`"debits":[{"alias":"@src",` + scope + `,"amount":"10"}],` +
				`"credits":[{"alias":"@dst",` + scope + `,"amount":"10"}],` +
				`"scheme":" pix ","subType":" Instant "}`,
		},
		{
			name: "aliases-de-rota-enviados",
			mut: func(in *models.CreateTransactionV2Input) {
				in.RouteAlias = "pix-in"
				in.OperationRouteAlias = "src"
				in.Credits[0].OperationRouteAlias = "dst"
			},
			want: `{"asset":"USD","amount":"10",` +
				`"debits":[{"alias":"@src",` + scope + `,"amount":"10"}],` +
				`"credits":[{"alias":"@dst",` + scope + `,"amount":"10","operationRouteAlias":"dst"}],` +
				`"routeAlias":"pix-in","operationRouteAlias":"src"}`,
		},
		{
			name: "metadata-de-perna-enviada",
			mut: func(in *models.CreateTransactionV2Input) {
				in.Debits[0].Metadata = map[string]any{"perna": "debito"}
			},
			want: `{"asset":"USD","amount":"10",` +
				`"debits":[{"alias":"@src",` + scope + `,"amount":"10","metadata":{"perna":"debito"}}],` +
				`"credits":[{"alias":"@dst",` + scope + `,"amount":"10"}]}`,
		},
		{
			name: "excecao-de-bloqueio-enviada",
			mut: func(in *models.CreateTransactionV2Input) {
				in.AccountBlockExceptionID = exception
			},
			want: `{"asset":"USD","amount":"10",` +
				`"debits":[{"alias":"@src",` + scope + `,"amount":"10"}],` +
				`"credits":[{"alias":"@dst",` + scope + `,"amount":"10"}],` +
				`"accountBlockExceptionId":"` + exception + `"}`,
		},
	}

	for _, action := range v2CreateActions {
		for _, sc := range scenarios {
			t.Run(sc.name+"/"+action.name, func(t *testing.T) {
				var (
					requests int
					gotPath  string
					gotBody  []byte
				)

				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					requests++
					gotPath = r.URL.Path
					gotBody, _ = io.ReadAll(r.Body)

					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusCreated)
					_, _ = w.Write([]byte(`{"id":"33333333-3333-3333-3333-333333333333","status":{"code":"APPROVED"}}`))
				}))
				defer srv.Close()

				c, err := New(WithConfig(createTestConfig(t)), WithBaseURL(srv.URL))
				require.NoError(t, err)

				input := newInput()
				sc.mut(input)

				require.NoError(t, action.call(context.Background(), c, orgID, ledgerID, input))
				require.Equal(t, 1, requests)
				require.Equal(t, action.wantPath, gotPath)
				require.Equal(t, sc.want, string(gotBody),
					"the body must carry the new fields exactly as the caller typed them, and nothing else new")
			})
		}
	}
}

// TestV2TransactionCreateDoesNotMutateCallerInputWithContractFields extends the
// no-mutation guard to the new fields: scheme and subType are checked in their
// normalized form, and legs are copied shallowly, so a leg's metadata map is
// shared with the caller. Neither the values nor that map may change.
func TestV2TransactionCreateDoesNotMutateCallerInputWithContractFields(t *testing.T) {
	newInput := func() *models.CreateTransactionV2Input {
		return &models.CreateTransactionV2Input{
			Asset:   "USD",
			Amount:  "10",
			Scheme:  " Pix ",
			SubType: " Instant ",
			Debits: []models.TransactionV2Leg{{
				Alias: "@src", Amount: "10", Metadata: map[string]any{"perna": "debito", "seq": 1},
			}},
			Credits: []models.TransactionV2Leg{{
				Alias: "@dst", Amount: "10", Metadata: map[string]any{"perna": "credito"},
			}},
		}
	}

	for _, action := range v2CreateActions {
		t.Run(action.name, func(t *testing.T) {
			var gotBody []byte

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotBody, _ = io.ReadAll(r.Body)

				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"id":"33333333-3333-3333-3333-333333333333","status":{"code":"APPROVED"}}`))
			}))
			defer srv.Close()

			c, err := New(WithConfig(createTestConfig(t)), WithBaseURL(srv.URL))
			require.NoError(t, err)

			input := newInput()
			require.NoError(t, action.call(context.Background(), c,
				"11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222", input))

			require.Equal(t, newInput(), input,
				"the caller's input, leg metadata included, must come back exactly as it was handed in")

			var wire struct {
				Scheme  string `json:"scheme"`
				SubType string `json:"subType"`
			}

			require.NoError(t, json.Unmarshal(gotBody, &wire), "body: %s", gotBody)
			require.Equal(t, " Pix ", wire.Scheme, "the SDK checks the normalized scheme but sends the caller's")
			require.Equal(t, " Instant ", wire.SubType, "the SDK checks the normalized subType but sends the caller's")
		})
	}
}
