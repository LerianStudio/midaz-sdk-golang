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
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestTransactionsV2Facade(t *testing.T, srv *httptest.Server) *transactionsV2Facade {
	t.Helper()

	return newTransactionsV2Facade(newTestLedgerClient(t, srv), true)
}

// sampleV2Input builds a minimal, valid two-leg transaction with the leg scope
// left EMPTY, which is what a caller writes when they let the facade fill it.
func sampleV2Input() *models.CreateTransactionV2Input {
	return &models.CreateTransactionV2Input{
		Asset:   "USD",
		Amount:  "100",
		Debits:  []models.TransactionV2Leg{{Alias: "@src", Amount: "100"}},
		Credits: []models.TransactionV2Leg{{Alias: "@dst", Amount: "100"}},
	}
}

// TestTransactionsV2Facade_RefusesContradictingLegScope is the money-path guard
// on the scope reconciliation.
//
// /v2 resolves which ledger a transaction is created in from the BODY, and it
// refuses a body whose legs disagree. So the failure this prevents is not a
// rejected request — the server would catch that — it is the one where the
// caller addresses ledger A, one leg out of twelve says ledger B, and nobody
// notices which ledger the SDK meant. Refusing locally names the side and the
// index, which the server's own rejection does not.
func TestTransactionsV2Facade_RefusesContradictingLegScope(t *testing.T) {
	tests := []struct {
		name string
		mut  func(*models.CreateTransactionV2Input)
		want string
	}{
		{
			name: "debit leg names another ledger",
			mut:  func(in *models.CreateTransactionV2Input) { in.Debits[0].LedgerID = "other-ledger" },
			want: "debits[0].ledgerId",
		},
		{
			name: "credit leg names another organization",
			mut:  func(in *models.CreateTransactionV2Input) { in.Credits[0].OrganizationID = "other-org" },
			want: "credits[0].organizationId",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reached bool

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				reached = true

				w.WriteHeader(http.StatusCreated)
			}))
			defer srv.Close()

			input := sampleV2Input()
			tt.mut(input)

			_, err := newTestTransactionsV2Facade(t, srv).CreateDirect(context.Background(), txOrgID, txLedgerID, input)
			if err == nil {
				t.Fatal("expected a refusal for a leg naming a different scope")
			}

			if !sdkerrors.IsValidationError(err) {
				t.Fatalf("err = %v, want a validation error", err)
			}

			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to name %q so the caller knows which leg to fix", err, tt.want)
			}

			if reached {
				t.Fatal("a contradicting scope must not reach the wire")
			}
		})
	}
}

// TestTransactionsV2Facade_AcceptsMatchingLegScopeInAnyCase pins that a leg
// spelling the addressed pair in a different letter case is ACCEPTED.
//
// A UUID's text spelling is case-insensitive, and the server compares the two
// that way. Being stricter here would refuse a body the ledger accepts — a
// transaction rejected by the SDK for a reason the server does not recognise.
func TestTransactionsV2Facade_AcceptsMatchingLegScopeInAnyCase(t *testing.T) {
	var gotBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"` + txID + `","status":{"code":"APPROVED"}}`))
	}))
	defer srv.Close()

	input := sampleV2Input()
	input.Debits[0].OrganizationID = strings.ToUpper(txOrgID)
	input.Debits[0].LedgerID = strings.ToUpper(txLedgerID)

	if _, err := newTestTransactionsV2Facade(t, srv).CreateDirect(context.Background(), txOrgID, txLedgerID, input); err != nil {
		t.Fatalf("CreateDirect: %v", err)
	}

	// The leg keeps its own spelling — the facade fills empties, it does not
	// rewrite what the caller already said.
	var wire struct {
		Debits []map[string]any `json:"debits"`
	}

	if err := json.Unmarshal(gotBody, &wire); err != nil {
		t.Fatalf("body not JSON: %v (%s)", err, gotBody)
	}

	if wire.Debits[0]["organizationId"] != strings.ToUpper(txOrgID) {
		t.Fatalf("debit leg organizationId = %v, want the caller's own spelling %q",
			wire.Debits[0]["organizationId"], strings.ToUpper(txOrgID))
	}
}

// TestTransactionsV2Facade_DecodesTheV2Shape pins the response divergence that
// makes TransactionV2 a separate type rather than an alias.
//
// /v2 dropped four /v1 fields and kept two /v1 dropped. The two it kept are the
// ones worth asserting: feesSkipped and tracerSkipped tell a caller whether the
// fee engine and Tracer ran at all, and a model that silently discarded them
// would leave a reconciliation client unable to explain a transaction that
// charged no fee.
func TestTransactionsV2Facade_DecodesTheV2Shape(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"` + txID + `",
			"amount":"1500.00000001",
			"assetCode":"USD",
			"debit":["@src"],
			"credit":["@dst"],
			"feesSkipped":true,
			"tracerSkipped":true,
			"status":{"code":"APPROVED"},
			"operations":[{"id":"op-1","amount":{"value":"1500.00000001"},"type":"DEBIT"}]
		}`))
	}))
	defer srv.Close()

	tx, err := newTestTransactionsV2Facade(t, srv).Get(context.Background(), txOrgID, txLedgerID, txID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	if !tx.FeesSkipped || !tx.TracerSkipped {
		t.Fatalf("feesSkipped=%v tracerSkipped=%v, want both true: /v2 serves these and /v1 does not",
			tx.FeesSkipped, tx.TracerSkipped)
	}

	if tx.Amount != "1500.00000001" {
		t.Fatalf("amount = %q, want the exact decimal the server sent", tx.Amount)
	}

	if len(tx.Debit) != 1 || tx.Debit[0] != "@src" {
		t.Fatalf("debit = %v, want the alias list /v2 spells debit (not source)", tx.Debit)
	}

	if len(tx.Operations) != 1 || tx.Operations[0].Amount.Value == nil ||
		tx.Operations[0].Amount.Value.String() != "1500.00000001" {
		t.Fatalf("operation amount did not survive as a decimal: %+v", tx.Operations)
	}
}

// TestTransactionsV2Facade_CancelSynthesizesOnEmptyBody pins the one lifecycle
// action that can answer with nothing.
//
// The server projects the canonical transaction onto the /v2 shape and that
// projection is nil-preserving, so a cancel can come back as an empty body or
// the literal "null". Failing the decode there would report a CANCELLED
// transaction as an error and invite the caller to cancel it again.
func TestTransactionsV2Facade_CancelSynthesizesOnEmptyBody(t *testing.T) {
	for _, body := range []string{"", "null"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(body))
		}))

		tx, err := newTestTransactionsV2Facade(t, srv).Cancel(context.Background(), txOrgID, txLedgerID, txID)
		srv.Close()

		if err != nil {
			t.Fatalf("Cancel with body %q: %v", body, err)
		}

		if tx.ID != txID || tx.Status.Code != string(models.TransactionStatusCanceled) {
			t.Fatalf("Cancel with body %q returned %+v, want the cancelled transaction's id and status", body, tx)
		}
	}
}

// TestTransactionsV2Facade_CommitAndRevertStayBodiless pins the wire commit and
// revert shipped with: no body. The server's lifecycle body is optional and only
// carries an account-block grant the SDK never sends.
func TestTransactionsV2Facade_CommitAndRevertStayBodiless(t *testing.T) {
	actions := map[string]func(*transactionsV2Facade) (*models.TransactionV2, error){
		"commit": func(f *transactionsV2Facade) (*models.TransactionV2, error) {
			return f.Commit(context.Background(), txOrgID, txLedgerID, txID)
		},
		"revert": func(f *transactionsV2Facade) (*models.TransactionV2, error) {
			return f.Revert(context.Background(), txOrgID, txLedgerID, txID)
		},
	}

	for name, action := range actions {
		t.Run(name, func(t *testing.T) {
			var body []byte

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ = io.ReadAll(r.Body)

				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"id":"tx-1","status":{"code":"APPROVED"}}`))
			}))
			defer srv.Close()

			if _, err := action(newTestTransactionsV2Facade(t, srv)); err != nil {
				t.Fatalf("%s: %v", name, err)
			}

			if len(body) != 0 {
				t.Fatalf("%s sent body %q, want none", name, body)
			}
		})
	}
}

// TestTransactionsV2Facade_RevertWithDescription pins the reverse description on
// the wire.
func TestTransactionsV2Facade_RevertWithDescription(t *testing.T) {
	for _, tt := range []struct{ description, wantBody string }{
		{"Estorno", `{"description":"Estorno"}`},
		{"", ""},
	} {
		var body []byte

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ = io.ReadAll(r.Body)

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"tx-1","status":{"code":"APPROVED"}}`))
		}))

		_, err := newTestTransactionsV2Facade(t, srv).RevertWithDescription(context.Background(), txOrgID, txLedgerID, txID, tt.description)
		srv.Close()

		if err != nil {
			t.Fatalf("RevertWithDescription(%q): %v", tt.description, err)
		}

		if string(body) != tt.wantBody {
			t.Fatalf("RevertWithDescription(%q) sent body %q, want %q", tt.description, body, tt.wantBody)
		}
	}
}

// TestTransactionsV2Facade_LifecycleReadsCrossLedgerGroup pins commit, cancel and
// revert on a transaction that belongs to a cross-ledger group: the server answers with
// the whole group, and the call returns the member it was about. A group with no
// such member is a decode error naming the group, never an empty transaction.
func TestTransactionsV2Facade_LifecycleReadsCrossLedgerGroup(t *testing.T) {
	const (
		groupID = "4d5e6f70-4444-4444-8444-4d5e6f708192"
		otherID = "5e6f7081-5555-4555-8555-5e6f708192a3"
	)

	commit := func(f *transactionsV2Facade) (*models.TransactionV2, error) {
		return f.Commit(context.Background(), txOrgID, txLedgerID, txID)
	}
	revert := func(f *transactionsV2Facade) (*models.TransactionV2, error) {
		return f.Revert(context.Background(), txOrgID, txLedgerID, txID)
	}
	cancel := func(f *transactionsV2Facade) (*models.TransactionV2, error) {
		return f.Cancel(context.Background(), txOrgID, txLedgerID, txID)
	}

	tests := []struct {
		name      string
		call      func(*transactionsV2Facade) (*models.TransactionV2, error)
		body      string
		wantID    string // "" means a decode error naming the group
		wantOrder int    // the order the server numbered the returned member with
	}{
		{
			name: "commit returns the committed member",
			call: commit,
			body: `{"groupId":"` + groupID + `","transactions":[` +
				`{"id":"` + otherID + `","status":{"code":"APPROVED"},"order":1},` +
				`{"id":"` + txID + `","status":{"code":"APPROVED"},"order":2}]}`,
			wantID:    txID,
			wantOrder: 2,
		},
		{
			name: "cancel returns the cancelled member",
			call: cancel,
			body: `{"groupId":"` + groupID + `","transactions":[` +
				`{"id":"` + otherID + `","status":{"code":"CANCELED"},"order":1},` +
				`{"id":"` + txID + `","status":{"code":"CANCELED"},"order":2}]}`,
			wantID:    txID,
			wantOrder: 2,
		},
		{
			name: "cancel group without the addressed member",
			call: cancel,
			body: `{"groupId":"` + groupID + `","transactions":[{"id":"` + otherID + `","status":{"code":"CANCELED"}}]}`,
		},
		{
			name: "revert returns the reversal of the addressed transaction",
			call: revert,
			body: `{"groupId":"` + groupID + `","revertedGroupId":"` + otherID + `","transactions":[` +
				`{"id":"rev-other","parentTransactionId":"` + otherID + `","status":{"code":"APPROVED"},"order":1},` +
				`{"id":"rev-addressed","parentTransactionId":"` + txID + `","status":{"code":"APPROVED"},"order":2}]}`,
			wantID:    "rev-addressed",
			wantOrder: 2,
		},
		{
			name: "commit group without the addressed member",
			call: commit,
			body: `{"groupId":"` + groupID + `","transactions":[{"id":"` + otherID + `","status":{"code":"APPROVED"}}]}`,
		},
		{
			name: "revert group without the addressed reversal",
			call: revert,
			body: `{"groupId":"` + groupID + `","transactions":[{"id":"rev-other","parentTransactionId":"` + otherID + `"}]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			tx, err := tt.call(newTestTransactionsV2Facade(t, srv))

			if tt.wantID == "" {
				if !sdkerrors.IsResponseDecodeError(err) || !strings.Contains(err.Error(), groupID) {
					t.Fatalf("got (%+v, %v), want a response-decode error naming group %s", tx, err, groupID)
				}

				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			assertReturnedMember(t, tx, tt.wantID, tt.wantOrder)
		})
	}
}

// assertReturnedMember checks that a grouped lifecycle answer returned the
// addressed member with the order the server numbered it with.
func assertReturnedMember(t *testing.T, tx *models.TransactionV2, wantID string, wantOrder int) {
	t.Helper()

	if tx.ID != wantID {
		t.Fatalf("returned transaction %q, want %q", tx.ID, wantID)
	}

	if tx.Order != wantOrder {
		t.Fatalf("returned transaction order = %d, want the served %d", tx.Order, wantOrder)
	}
}

// TestTransactionsV2Facade_CreateRefusesInvalidPayloadLocally pins that a payload
// the SDK can see is wrong is classified as a validation failure and never
// reaches the wire. On a create, an unclassified failure is the one a caller
// retries — against a request that never left.
func TestTransactionsV2Facade_CreateRefusesInvalidPayloadLocally(t *testing.T) {
	tests := []struct {
		name  string
		input *models.CreateTransactionV2Input
	}{
		{
			name: "no credit side",
			input: &models.CreateTransactionV2Input{
				Asset: "USD", Amount: "100",
				Debits: []models.TransactionV2Leg{{Alias: "@src", Amount: "100"}},
			},
		},
		{
			name: "leg carries both an amount and a share",
			input: &models.CreateTransactionV2Input{
				Asset: "USD", Amount: "100",
				Debits: []models.TransactionV2Leg{{
					Alias: "@src", Amount: "100", Share: &models.TransactionV2Share{Percentage: 100},
				}},
				Credits: []models.TransactionV2Leg{{Alias: "@dst", Amount: "100"}},
			},
		},
		{
			name: "leg carries neither an amount nor a share",
			input: &models.CreateTransactionV2Input{
				Asset: "USD", Amount: "100",
				Debits:  []models.TransactionV2Leg{{Alias: "@src"}},
				Credits: []models.TransactionV2Leg{{Alias: "@dst", Amount: "100"}},
			},
		},
		{
			name: "zero share moves nothing while the transaction commits",
			input: &models.CreateTransactionV2Input{
				Asset: "USD", Amount: "100",
				Debits:  []models.TransactionV2Leg{{Alias: "@src", Share: &models.TransactionV2Share{Percentage: 0}}},
				Credits: []models.TransactionV2Leg{{Alias: "@dst", Amount: "100"}},
			},
		},
		{
			name: "non-positive total",
			input: &models.CreateTransactionV2Input{
				Asset: "USD", Amount: "0",
				Debits:  []models.TransactionV2Leg{{Alias: "@src", Amount: "0"}},
				Credits: []models.TransactionV2Leg{{Alias: "@dst", Amount: "0"}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reached bool

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				reached = true

				w.WriteHeader(http.StatusCreated)
			}))
			defer srv.Close()

			_, err := newTestTransactionsV2Facade(t, srv).CreateDirect(context.Background(), txOrgID, txLedgerID, tt.input)
			if err == nil {
				t.Fatal("expected a local refusal")
			}

			if !sdkerrors.IsValidationError(err) {
				t.Fatalf("err = %v, want a validation error", err)
			}

			if reached {
				t.Fatal("a locally refused payload must not reach the wire")
			}
		})
	}
}

// TestTransactionsV2Facade_CreateRequiresAnAddressedScope pins that the two scope
// arguments are mandatory. They are not path segments, so the shared path-id
// guard does not cover them — without this check an empty pair would be stamped
// onto every leg and the server would answer 400 for a mistake the SDK could see.
func TestTransactionsV2Facade_CreateRequiresAnAddressedScope(t *testing.T) {
	tests := []struct {
		name     string
		orgID    string
		ledgerID string
	}{
		{"no organization", "", txLedgerID},
		{"no ledger", txOrgID, ""},
		{"blank organization", "   ", txLedgerID},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reached bool

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				reached = true

				w.WriteHeader(http.StatusCreated)
			}))
			defer srv.Close()

			_, err := newTestTransactionsV2Facade(t, srv).CreateDirect(context.Background(), tt.orgID, tt.ledgerID, sampleV2Input())
			if err == nil {
				t.Fatal("expected a refusal for a missing scope")
			}

			if reached {
				t.Fatal("a missing scope must not reach the wire")
			}
		})
	}
}

// TestTransactionsV2Facade_ListAdvancesByCursor is the infinite-loop guard for the
// /v2 transaction iterator. The endpoint advances by next_cursor, so an iterator
// that incremented a page number would re-request the FIRST page for as long as
// the server reported more results, yielding the same transactions forever. The
// request cap turns that into a fast failure instead of a hang.
func TestTransactionsV2Facade_ListAdvancesByCursor(t *testing.T) {
	var seenCursors []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cursor := r.URL.Query().Get("cursor")
		seenCursors = append(seenCursors, cursor)

		if len(seenCursors) > 4 {
			t.Fatalf("iterator did not terminate: cursors=%v", seenCursors)
		}

		w.Header().Set("Content-Type", "application/json")

		if cursor == "cur-2" {
			_, _ = w.Write([]byte(`{"items":[{"id":"t-2","amount":"20"}],"limit":1}`))
			return
		}

		_, _ = w.Write([]byte(`{"items":[{"id":"t-1","amount":"10"}],"limit":1,"next_cursor":"cur-2"}`))
	}))
	defer srv.Close()

	var ids []string

	for tx, err := range newTestTransactionsV2Facade(t, srv).All(context.Background(), txOrgID, txLedgerID,
		models.TransactionsListOpts{CursorListOpts: models.CursorListOpts{Limit: 1}}) {
		if err != nil {
			t.Fatalf("All: %v", err)
		}

		ids = append(ids, tx.ID)
	}

	if len(ids) != 2 || ids[0] != "t-1" || ids[1] != "t-2" {
		t.Fatalf("ids = %v, want [t-1 t-2]", ids)
	}

	if len(seenCursors) != 2 || seenCursors[0] != "" || seenCursors[1] != "cur-2" {
		t.Fatalf("cursors = %v, want the iterator to advance by next_cursor", seenCursors)
	}
}

// TestTransactionsCountRefusesUndeclaredFilters is the count-side twin of the
// list refusal, on BOTH surfaces.
//
// The count endpoint declares status, route and the date range and nothing else,
// so AssetCode, Reference, SourceAccount, DestinationAccount and the metadata
// predicate had no wire slot and were dropped in silence. That is worse than the
// same drop on List: a count answers with a NUMBER, so an unnarrowed total is
// plausible, unattributable, and read as the narrowed one. The assertion is that
// nothing was sent.
func TestTransactionsCountRefusesUndeclaredFilters(t *testing.T) {
	refused := []struct {
		name    string
		filters models.TransactionsFilters
		named   string
	}{
		{"an asset code", models.TransactionsFilters{AssetCode: "USD"}, "AssetCode"},
		{"a reference", models.TransactionsFilters{Reference: "ref-1"}, "Reference"},
		{"a source account", models.TransactionsFilters{SourceAccount: "@src"}, "SourceAccount"},
		{"a destination account", models.TransactionsFilters{DestinationAccount: "@dst"}, "DestinationAccount"},
		{"a metadata predicate", models.TransactionsFilters{MetadataKey: "transferId", MetadataValue: "t-1"}, "MetadataKey"},
	}

	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			var requests int

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests++

				w.Header().Set("X-Total-Count", "42")
				w.WriteHeader(http.StatusOK)
			}))
			defer srv.Close()

			opts := models.TransactionsListOpts{Filters: tt.filters}

			assertCountRefuses(t, "Transactions.Count", tt.named, func() (int, error) {
				return newTestTransactionsFacade(t, srv).Count(context.Background(), txOrgID, txLedgerID, opts)
			})
			assertCountRefuses(t, "V2.Transactions.Count", tt.named, func() (int, error) {
				return newTestTransactionsV2Facade(t, srv).Count(context.Background(), txOrgID, txLedgerID, opts)
			})

			if requests != 0 {
				t.Fatalf("issued %d requests; a filter the count cannot express must be refused before the wire", requests)
			}
		})
	}
}

// assertCountRefuses checks one Count surface refuses one undeclared filter, as
// a validation error naming the field.
func assertCountRefuses(t *testing.T, surface, field string, count func() (int, error)) {
	t.Helper()

	got, err := count()
	if err == nil {
		t.Fatalf("%s returned %d; %s has no wire slot and must be refused, not dropped", surface, got, field)
	}

	if !sdkerrors.IsValidationError(err) {
		t.Fatalf("%s err = %v, want a validation error the caller can act on", surface, err)
	}

	if !strings.Contains(err.Error(), field) {
		t.Fatalf("%s err = %v, want the refusal to name %s", surface, err, field)
	}
}

// TestTransactionsCountV2SendsTheSameDateTimeBoundsAsV1 pins that the /v2 count
// renders a date-time range exactly as /v1 does: countTransactionsV2Params
// delegates to countTransactionsParams, so the two must never drift.
func TestTransactionsCountV2SendsTheSameDateTimeBoundsAsV1(t *testing.T) {
	t.Run("count-v2-segue-a-mesma-regra", func(t *testing.T) {
		opts := models.TransactionsListOpts{
			CursorListOpts: models.CursorListOpts{StartDate: "2026-12-04T17:36:00-03:00", EndDate: "2026-12-04 20:36:40"},
		}

		capture := func(count func(srv *httptest.Server) (int, error)) url.Values {
			var query url.Values

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				query = r.URL.Query()

				w.Header().Set("X-Total-Count", "7")
				w.WriteHeader(http.StatusOK)
			}))
			defer srv.Close()

			_, err := count(srv)
			require.NoError(t, err)

			return query
		}

		v1 := capture(func(srv *httptest.Server) (int, error) {
			return newTestTransactionsFacade(t, srv).Count(context.Background(), txOrgID, txLedgerID, opts)
		})
		v2 := capture(func(srv *httptest.Server) (int, error) {
			return newTestTransactionsV2Facade(t, srv).Count(context.Background(), txOrgID, txLedgerID, opts)
		})

		assert.Equal(t, "2026-12-04T17:36:00-03:00", v2.Get("start_date"))
		assert.Equal(t, "2026-12-04T20:36:40Z", v2.Get("end_date"))
		assert.Equal(t, v1.Get("start_date"), v2.Get("start_date"))
		assert.Equal(t, v1.Get("end_date"), v2.Get("end_date"))
	})
}

// TestTransactionsCountStillSendsItsDeclaredFilters is the boundary on the
// refusal above: Status, Route and the date range ARE declared on the count
// endpoint, so the new guard must not have swallowed the two filters Count
// exists to honour.
func TestTransactionsCountStillSendsItsDeclaredFilters(t *testing.T) {
	var query string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery

		w.Header().Set("X-Total-Count", "7")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	honoured := models.TransactionsListOpts{
		CursorListOpts: models.CursorListOpts{StartDate: "2026-01-01", EndDate: "2026-01-31"},
		Filters:        models.TransactionsFilters{Status: "APPROVED", Route: "cashin"},
	}

	got, err := newTestTransactionsV2Facade(t, srv).Count(context.Background(), txOrgID, txLedgerID, honoured)
	if err != nil {
		t.Fatalf("Count with only declared filters: %v", err)
	}

	if got != 7 {
		t.Fatalf("count = %d, want 7", got)
	}

	for _, want := range []string{"status=APPROVED", "route=cashin", "start_date=", "end_date="} {
		if !strings.Contains(query, want) {
			t.Fatalf("query = %q, want it to carry %q", query, want)
		}
	}
}

// TestTransactionsV2Facade_CreateBatch_PostsOneOrderedRequestUnderOneKey pins the
// atomic batch wire shape: one POST, items flat beside action and order, every
// leg scoped, one key for the whole batch, and the wrapped answer in order.
func TestTransactionsV2Facade_CreateBatch_PostsOneOrderedRequestUnderOneKey(t *testing.T) {
	var (
		requests     int
		method, path string
		key, ttl     string
		body         []byte
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		method, path = r.Method, r.URL.Path
		key, ttl = r.Header.Get("X-Idempotency"), r.Header.Get("X-TTL")
		body, _ = io.ReadAll(r.Body)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"transactions":[
			{"id":"tx-direct","order":1,"amount":"100","status":{"code":"APPROVED"}},
			{"id":"tx-hold","order":2,"amount":"40","status":{"code":"PENDING"}}]}`))
	}))
	defer srv.Close()

	hold := sampleV2Input()
	hold.Amount, hold.Debits[0].Amount, hold.Credits[0].Amount = "40", "40", "40"

	ctx := sdkctx.WithIdempotencyTTL(sdkctx.WithIdempotencyKey(context.Background(), "cashin:E123"), 3600)

	got, err := newTestTransactionsV2Facade(t, srv).CreateBatch(ctx, txOrgID, txLedgerID, []models.TransactionBatchItemV2{
		{Action: models.TransactionBatchActionDirect, Order: 1, CreateTransactionV2Input: sampleV2Input()},
		{Action: models.TransactionBatchActionHold, Order: 2, CreateTransactionV2Input: hold},
	})
	if err != nil {
		t.Fatalf("CreateBatch: %v", err)
	}

	if requests != 1 || method != http.MethodPost || path != "/v2/transactions/batch" {
		t.Fatalf("requests=%d %s %s, want one POST /v2/transactions/batch", requests, method, path)
	}

	if key != "cashin:E123" || ttl != "3600" {
		t.Fatalf("X-Idempotency=%q X-TTL=%q, want the sdkctx key and TTL for the whole batch", key, ttl)
	}

	var wire struct {
		Transactions []struct {
			Action  string                    `json:"action"`
			Order   int                       `json:"order"`
			Amount  string                    `json:"amount"`
			Asset   string                    `json:"asset"`
			Debits  []models.TransactionV2Leg `json:"debits"`
			Credits []models.TransactionV2Leg `json:"credits"`
		} `json:"transactions"`
	}

	if err := json.Unmarshal(body, &wire); err != nil {
		t.Fatalf("body not JSON: %v (%s)", err, body)
	}

	want := []struct {
		action, amount string
		order          int
	}{{"direct", "100", 1}, {"hold", "40", 2}}

	if len(wire.Transactions) != len(want) {
		t.Fatalf("items on the wire = %d, want %d (%s)", len(wire.Transactions), len(want), body)
	}

	for i, w := range want {
		item := wire.Transactions[i]
		if item.Action != w.action || item.Order != w.order || item.Amount != w.amount || item.Asset != "USD" {
			t.Fatalf("item %d = %+v, want action %s order %d amount %s flat beside them", i, item, w.action, w.order, w.amount)
		}

		for _, leg := range append(item.Debits, item.Credits...) {
			if leg.OrganizationID != txOrgID || leg.LedgerID != txLedgerID {
				t.Fatalf("item %d leg %+v is not scoped to the addressed org and ledger", i, leg)
			}
		}
	}

	if len(got) != 2 || got[0].ID != "tx-direct" || got[1].ID != "tx-hold" || got[1].Status.Code != "PENDING" {
		t.Fatalf("decoded = %+v, want tx-direct then tx-hold in order", got)
	}

	assertBatchOrders(t, got, 1, 2)
}

// assertBatchOrders checks that each transaction of a batch decoded its served
// order and no group.
func assertBatchOrders(t *testing.T, got []*models.TransactionV2, wantOrders ...int) {
	t.Helper()

	for i, wantOrder := range wantOrders {
		if got[i].Order != wantOrder || got[i].GroupID != "" {
			t.Fatalf("decoded[%d] order=%d groupId=%q, want the served order %d and no group", i, got[i].Order, got[i].GroupID, wantOrder)
		}
	}
}

// TestTransactionsV2Facade_CreateBatch_RefusesABadItemLocallyNamingIt pins that a
// batch item is scoped and validated like a single create, and that the refusal
// names the item so a caller with fifty items knows which one to fix.
func TestTransactionsV2Facade_CreateBatch_RefusesABadItemLocallyNamingIt(t *testing.T) {
	invalid := sampleV2Input()
	invalid.Credits = nil

	ownKey := sampleV2Input()
	ownKey.IdempotencyKey = "cashin:E1"

	tests := []struct {
		name  string
		input *models.CreateTransactionV2Input
		want  string
	}{
		{"invalid payload", invalid, "transactions[1]"},
		{"no create body", nil, "transactions[1]"},
		{"item carries its own key", ownKey, "transactions[1]"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reached bool

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				reached = true

				w.WriteHeader(http.StatusCreated)
			}))
			defer srv.Close()

			_, err := newTestTransactionsV2Facade(t, srv).CreateBatch(context.Background(), txOrgID, txLedgerID, []models.TransactionBatchItemV2{
				{Action: models.TransactionBatchActionDirect, Order: 1, CreateTransactionV2Input: sampleV2Input()},
				{Action: models.TransactionBatchActionHold, Order: 2, CreateTransactionV2Input: tt.input},
			})

			if !sdkerrors.IsValidationError(err) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want a validation error naming %s", err, tt.want)
			}

			if reached {
				t.Fatal("a locally refused batch must not reach the wire")
			}
		})
	}
}

// Cross-ledger 201 bodies, captured verbatim from a Midaz ledger on 2026-11-26
// for a direct and a hold create whose debit leg named one ledger and whose
// credit leg named another ledger of the same organization. The direct group
// carries one CREATED transaction per ledger; the hold group carries only the
// PENDING part the hold reserved.
const (
	crossLedgerDirectGroupJSON = `{"groupId":"01a2193f-9540-799f-8c22-3a988eef1aff","transactions":[{"id":"01a2193f-9542-7ebb-94b2-4193580ca9c3","groupId":"01a2193f-9540-799f-8c22-3a988eef1aff","description":"probe 9271","status":{"code":"CREATED","description":"CREATED"},"amount":"10","assetCode":"BRL","debit":["@alice"],"credit":["@external/BRL"],"ledgerId":"01a2193f-4d0c-7ba5-bb53-42d79cf1701d","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","feesSkipped":false,"tracerSkipped":false,"createdAt":"2026-11-26T19:05:27.107013548Z","updatedAt":"2026-11-26T19:05:27.107013686Z","deletedAt":null,"operations":[{"id":"01a2193f-9566-7c10-b8d5-3db52aeecc29","transactionId":"01a2193f-9542-7ebb-94b2-4193580ca9c3","description":"probe 9271","type":"DEBIT","assetCode":"BRL","amount":{"value":"10"},"balance":{"available":"100","onHold":"0","version":1,"overdraftUsed":"0"},"balanceAfter":{"available":"90","onHold":"0","version":2,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a2193f-6e84-70ee-92e6-fe2ec819a38b","accountAlias":"@alice","balanceKey":"default","balanceId":"01a2193f-6e93-79a1-a512-80e5f0d1d841","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","ledgerId":"01a2193f-4d0c-7ba5-bb53-42d79cf1701d","balanceAffected":true,"direction":"debit","createdAt":"2026-11-26T19:05:27.107013548Z","updatedAt":"2026-11-26T19:05:27.107013839Z","deletedAt":null,"metadata":null},{"id":"01a2193f-9566-7c13-aa31-dcd5afed82a8","transactionId":"01a2193f-9542-7ebb-94b2-4193580ca9c3","description":"probe 9271","type":"CREDIT","assetCode":"BRL","amount":{"value":"10"},"balance":{"available":"100","onHold":"0","version":1,"overdraftUsed":"0"},"balanceAfter":{"available":"90","onHold":"0","version":2,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a2193f-6e34-7a8c-9235-fc2988f68047","accountAlias":"@external/BRL","balanceKey":"default","balanceId":"01a2193f-6e4a-73e4-b01b-768e60623f63","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","ledgerId":"01a2193f-4d0c-7ba5-bb53-42d79cf1701d","balanceAffected":true,"direction":"credit","createdAt":"2026-11-26T19:05:27.107013548Z","updatedAt":"2026-11-26T19:05:27.107013839Z","deletedAt":null,"metadata":null}],"order":1,"fees":{"transactionId":"01a2193f-9542-7ebb-94b2-4193580ca9c3","recorded":false,"available":true,"items":[]}},{"id":"01a2193f-9543-703d-8df0-70a1341b5fab","groupId":"01a2193f-9540-799f-8c22-3a988eef1aff","description":"probe 9271","status":{"code":"CREATED","description":"CREATED"},"amount":"10","assetCode":"BRL","debit":["@external/BRL"],"credit":["@bob"],"ledgerId":"01a2193f-4d26-721b-b604-464fa60c7e43","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","feesSkipped":false,"tracerSkipped":false,"createdAt":"2026-11-26T19:05:27.107066874Z","updatedAt":"2026-11-26T19:05:27.107066968Z","deletedAt":null,"operations":[{"id":"01a2193f-9566-7c2a-8a84-caba3300971f","transactionId":"01a2193f-9543-703d-8df0-70a1341b5fab","description":"probe 9271","type":"DEBIT","assetCode":"BRL","amount":{"value":"10"},"balance":{"available":"0","onHold":"0","version":0,"overdraftUsed":"0"},"balanceAfter":{"available":"10","onHold":"0","version":1,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a2193f-6e67-7d00-896e-5f34df0b065b","accountAlias":"@external/BRL","balanceKey":"default","balanceId":"01a2193f-6e6b-7e0e-9a77-f732a31ae9bb","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","ledgerId":"01a2193f-4d26-721b-b604-464fa60c7e43","balanceAffected":true,"direction":"debit","createdAt":"2026-11-26T19:05:27.107066874Z","updatedAt":"2026-11-26T19:05:27.107067063Z","deletedAt":null,"metadata":null},{"id":"01a2193f-9566-7c2e-a923-01a83bd89040","transactionId":"01a2193f-9543-703d-8df0-70a1341b5fab","description":"probe 9271","type":"CREDIT","assetCode":"BRL","amount":{"value":"10"},"balance":{"available":"0","onHold":"0","version":0,"overdraftUsed":"0"},"balanceAfter":{"available":"10","onHold":"0","version":1,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a2193f-6eab-7b0e-9920-f573ee27b927","accountAlias":"@bob","balanceKey":"default","balanceId":"01a2193f-6eb6-7226-8565-513257b19816","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","ledgerId":"01a2193f-4d26-721b-b604-464fa60c7e43","balanceAffected":true,"direction":"credit","createdAt":"2026-11-26T19:05:27.107066874Z","updatedAt":"2026-11-26T19:05:27.107067063Z","deletedAt":null,"metadata":null}],"order":2,"fees":{"transactionId":"01a2193f-9543-703d-8df0-70a1341b5fab","recorded":false,"available":true,"items":[]}}]}`

	crossLedgerHoldGroupJSON = `{"groupId":"01a2193f-95db-7225-ae05-ec34be8f8cec","transactions":[{"id":"01a2193f-95e3-7bd4-8e69-bfd96d929c35","groupId":"01a2193f-95db-7225-ae05-ec34be8f8cec","description":"probe 9271","status":{"code":"PENDING","description":"PENDING"},"amount":"7","assetCode":"BRL","debit":["@alice"],"credit":["@external/BRL"],"ledgerId":"01a2193f-4d0c-7ba5-bb53-42d79cf1701d","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","feesSkipped":false,"tracerSkipped":false,"createdAt":"2026-11-26T19:05:27.267881135Z","updatedAt":"2026-11-26T19:05:27.267881568Z","deletedAt":null,"operations":[{"id":"01a2193f-95ec-781c-aed3-4763b49c91c5","transactionId":"01a2193f-95e3-7bd4-8e69-bfd96d929c35","description":"probe 9271","type":"ON_HOLD","assetCode":"BRL","amount":{"value":"7"},"balance":{"available":"90","onHold":"0","version":2,"overdraftUsed":"0"},"balanceAfter":{"available":"83","onHold":"7","version":3,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a2193f-6e84-70ee-92e6-fe2ec819a38b","accountAlias":"@alice","balanceKey":"default","balanceId":"01a2193f-6e93-79a1-a512-80e5f0d1d841","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","ledgerId":"01a2193f-4d0c-7ba5-bb53-42d79cf1701d","balanceAffected":true,"direction":"debit","createdAt":"2026-11-26T19:05:27.267881135Z","updatedAt":"2026-11-26T19:05:27.267881928Z","deletedAt":null,"metadata":null}],"order":1,"fees":{"transactionId":"01a2193f-95e3-7bd4-8e69-bfd96d929c35","recorded":false,"available":true,"items":[]}}]}`
)

// The organization and the two ledgers the captured groups were created in.
const (
	crossLedgerOrgID   = "01a2193f-4ce6-753d-8673-2712abdbfe5b"
	crossLedgerLedgerA = "01a2193f-4d0c-7ba5-bb53-42d79cf1701d"
	crossLedgerLedgerB = "01a2193f-4d26-721b-b604-464fa60c7e43"
)

// sampleCrossLedgerV2Input builds the test's own input: a debit of @alice in
// ledger A and a credit of @bob in ledger B, each leg naming its own pair. It is
// not the request the captured groups answered, which came from a different
// probe request; the tests check the SDK against the served bytes. Every call
// returns a fresh input, so a test can build a second one to compare against
// after the call.
func sampleCrossLedgerV2Input() *models.CreateTransactionV2Input {
	return &models.CreateTransactionV2Input{
		Asset:       "BRL",
		Amount:      "10",
		Description: "cross-ledger transfer",
		Debits: []models.TransactionV2Leg{
			{Alias: "@alice", OrganizationID: crossLedgerOrgID, LedgerID: crossLedgerLedgerA, Amount: "10"},
		},
		Credits: []models.TransactionV2Leg{
			{Alias: "@bob", OrganizationID: crossLedgerOrgID, LedgerID: crossLedgerLedgerB, Amount: "10"},
		},
	}
}

// crossLedgerCreates lists the two cross-ledger creates with the endpoint each
// posts to and the single-ledger method its single-pair refusal points at, so
// every behaviour the two share is pinned on both.
var crossLedgerCreates = []struct {
	name   string
	path   string
	single string
	create func(*transactionsV2Facade, context.Context, *models.CreateTransactionV2Input) (*models.CrossLedgerTransactionGroupV2, error)
}{
	{
		name:   "CreateDirectCrossLedger",
		path:   "/v2/transactions/direct",
		single: "CreateDirect",
		create: (*transactionsV2Facade).CreateDirectCrossLedger,
	},
	{
		name:   "CreateHoldCrossLedger",
		path:   "/v2/transactions/hold",
		single: "CreateHold",
		create: (*transactionsV2Facade).CreateHoldCrossLedger,
	},
}

// crossLedgerRequest is what a cross-ledger create sent.
type crossLedgerRequest struct {
	requests     int
	method, path string
	body         []byte
}

// crossLedgerServer answers every request with status and response, recording
// the request it got.
func crossLedgerServer(t *testing.T, status int, contentType, response string) (*httptest.Server, *crossLedgerRequest) {
	t.Helper()

	got := &crossLedgerRequest{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.requests++
		got.method, got.path = r.Method, r.URL.Path
		got.body, _ = io.ReadAll(r.Body)

		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(response))
	}))

	t.Cleanup(srv.Close)

	return srv, got
}

// TestTransactionsV2Facade_CreateCrossLedgerReturnsTheServedGroup covers the
// scenarios criacao-direct-cross-ledger and criacao-hold-cross-ledger: one POST
// to the action's endpoint, and the group exactly as served. The hold answer has
// ONE transaction for two ledgers, and the SDK must not invent the second.
func TestTransactionsV2Facade_CreateCrossLedgerReturnsTheServedGroup(t *testing.T) {
	tests := []struct {
		scenario string
		create   int
		response string
		groupID  string
		want     []crossLedgerTransactionWant
	}{
		{
			scenario: "criacao-direct-cross-ledger",
			create:   0,
			response: crossLedgerDirectGroupJSON,
			groupID:  "01a2193f-9540-799f-8c22-3a988eef1aff",
			want: []crossLedgerTransactionWant{
				{id: "01a2193f-9542-7ebb-94b2-4193580ca9c3", ledgerID: crossLedgerLedgerA, status: "CREATED", order: 1},
				{id: "01a2193f-9543-703d-8df0-70a1341b5fab", ledgerID: crossLedgerLedgerB, status: "CREATED", order: 2},
			},
		},
		{
			scenario: "criacao-hold-cross-ledger",
			create:   1,
			response: crossLedgerHoldGroupJSON,
			groupID:  "01a2193f-95db-7225-ae05-ec34be8f8cec",
			want: []crossLedgerTransactionWant{
				{id: "01a2193f-95e3-7bd4-8e69-bfd96d929c35", ledgerID: crossLedgerLedgerA, status: "PENDING", order: 1},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.scenario, func(t *testing.T) {
			c := crossLedgerCreates[tt.create]
			srv, got := crossLedgerServer(t, http.StatusCreated, "application/json", tt.response)

			group, err := c.create(newTestTransactionsV2Facade(t, srv), context.Background(), sampleCrossLedgerV2Input())
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}

			if got.requests != 1 || got.method != http.MethodPost || got.path != c.path {
				t.Fatalf("requests=%d %s %s, want one POST %s", got.requests, got.method, got.path, c.path)
			}

			assertCrossLedgerGroup(t, group, tt.groupID, tt.want)
		})
	}
}

// crossLedgerTransactionWant is what one served transaction of a group must
// decode to.
type crossLedgerTransactionWant struct {
	id, ledgerID, status string
	order                int
}

// assertCrossLedgerGroup checks that group carries groupID and exactly the
// wanted transactions, in the served order, each with its served order and
// the group's id.
func assertCrossLedgerGroup(t *testing.T, group *models.CrossLedgerTransactionGroupV2, groupID string, want []crossLedgerTransactionWant) {
	t.Helper()

	if group.GroupID != groupID {
		t.Fatalf("GroupID = %q, want the served %q", group.GroupID, groupID)
	}

	if len(group.Transactions) != len(want) {
		t.Fatalf("transactions = %d, want the %d served", len(group.Transactions), len(want))
	}

	for i, w := range want {
		tx := group.Transactions[i]
		if tx.ID != w.id || tx.LedgerID != w.ledgerID || tx.Status.Code != w.status {
			t.Fatalf("transactions[%d] = {%s %s %s}, want {%s %s %s} in served order",
				i, tx.ID, tx.LedgerID, tx.Status.Code, w.id, w.ledgerID, w.status)
		}

		if tx.Order != w.order || tx.GroupID != groupID {
			t.Fatalf("transactions[%d] order=%d groupId=%q, want order %d in group %q",
				i, tx.Order, tx.GroupID, w.order, groupID)
		}
	}
}

// TestTransactionsV2Facade_CrossLedgerSendsTheCallersLegs covers the scenarios
// corpo-cross-ledger-enviado and espacos-nos-identificadores-da-perna on both
// creates: the body is the /v2 create body with each leg's own pair, trimmed and
// never filled, and the caller's input is left as it was.
func TestTransactionsV2Facade_CrossLedgerSendsTheCallersLegs(t *testing.T) {
	// Written by hand from the input below, not produced by the SDK.
	const wantBody = `{"asset":"BRL","amount":"10",` +
		`"debits":[{"alias":"@alice","organizationId":"` + crossLedgerOrgID + `","ledgerId":"` + crossLedgerLedgerA + `","amount":"10"}],` +
		`"credits":[{"alias":"@bob","organizationId":"` + crossLedgerOrgID + `","ledgerId":"` + crossLedgerLedgerB + `","amount":"10"}],` +
		`"description":"cross-ledger transfer"}`

	tests := []struct {
		scenario string
		mut      func(*models.CreateTransactionV2Input)
	}{
		{
			scenario: "corpo-cross-ledger-enviado",
			mut:      func(*models.CreateTransactionV2Input) {},
		},
		{
			scenario: "espacos-nos-identificadores-da-perna",
			mut: func(in *models.CreateTransactionV2Input) {
				in.Debits[0].OrganizationID = " " + crossLedgerOrgID + " "
				in.Debits[0].LedgerID = "\t" + crossLedgerLedgerA
				in.Credits[0].LedgerID = crossLedgerLedgerB + "  "
			},
		},
	}

	for _, c := range crossLedgerCreates {
		for _, tt := range tests {
			t.Run(c.name+"/"+tt.scenario, func(t *testing.T) {
				srv, got := crossLedgerServer(t, http.StatusCreated, "application/json", crossLedgerDirectGroupJSON)

				input := sampleCrossLedgerV2Input()
				tt.mut(input)

				if _, err := c.create(newTestTransactionsV2Facade(t, srv), context.Background(), input); err != nil {
					t.Fatalf("%s: %v", c.name, err)
				}

				if string(got.body) != wantBody {
					t.Fatalf("body = %s\nwant   %s", got.body, wantBody)
				}

				want := sampleCrossLedgerV2Input()
				tt.mut(want)

				if !reflect.DeepEqual(input, want) {
					t.Fatalf("the caller's input changed: %+v, want %+v", input, want)
				}
			})
		}
	}
}

// TestTransactionsV2Facade_CrossLedgerRefusesLocally covers, on both creates, the
// scenarios pernas-em-mesmo-ledger-recusadas, mesmo-ledger-em-caixas-diferentes,
// perna-sem-escopo-recusada and input-nulo-ou-invalido-recusado: each is a
// validation error naming the operation, and nothing reaches the wire.
//
// A single-pair refusal also names the single-ledger method to use, because the
// fix is a different call, not a different body.
func TestTransactionsV2Facade_CrossLedgerRefusesLocally(t *testing.T) {
	sameLedger := func(mut func(*models.TransactionV2Leg)) func() *models.CreateTransactionV2Input {
		return func() *models.CreateTransactionV2Input {
			in := sampleCrossLedgerV2Input()
			in.Credits[0].LedgerID = crossLedgerLedgerA
			mut(&in.Credits[0])

			return in
		}
	}

	mutated := func(mut func(*models.CreateTransactionV2Input)) func() *models.CreateTransactionV2Input {
		return func() *models.CreateTransactionV2Input {
			in := sampleCrossLedgerV2Input()
			mut(in)

			return in
		}
	}

	tests := []struct {
		scenario   string
		input      func() *models.CreateTransactionV2Input
		want       string // "" when the refusal only has to name the operation
		singlePair bool   // the refusal must point at the single-ledger method
	}{
		{
			scenario:   "pernas-em-mesmo-ledger-recusadas",
			input:      sameLedger(func(*models.TransactionV2Leg) {}),
			singlePair: true,
		},
		{
			scenario: "pernas-em-mesmo-ledger-recusadas/spelled with surrounding spaces",
			input: sameLedger(func(leg *models.TransactionV2Leg) {
				leg.OrganizationID, leg.LedgerID = " "+leg.OrganizationID, leg.LedgerID+" "
			}),
			singlePair: true,
		},
		{
			scenario: "mesmo-ledger-em-caixas-diferentes",
			input: sameLedger(func(leg *models.TransactionV2Leg) {
				leg.OrganizationID, leg.LedgerID = strings.ToUpper(leg.OrganizationID), strings.ToUpper(leg.LedgerID)
			}),
			singlePair: true,
		},
		{
			scenario: "perna-sem-escopo-recusada/debit leg without organization",
			input:    mutated(func(in *models.CreateTransactionV2Input) { in.Debits[0].OrganizationID = "" }),
			want:     "debits[0]",
		},
		{
			scenario: "perna-sem-escopo-recusada/credit leg without ledger",
			input:    mutated(func(in *models.CreateTransactionV2Input) { in.Credits[0].LedgerID = "" }),
			want:     "credits[0]",
		},
		{
			scenario: "perna-sem-escopo-recusada/credit leg with a blank ledger",
			input:    mutated(func(in *models.CreateTransactionV2Input) { in.Credits[0].LedgerID = "   " }),
			want:     "credits[0]",
		},
		{
			scenario: "input-nulo-ou-invalido-recusado/nil input",
			input:    func() *models.CreateTransactionV2Input { return nil },
			want:     "input cannot be nil",
		},
		{
			scenario: "input-nulo-ou-invalido-recusado/no asset",
			input:    mutated(func(in *models.CreateTransactionV2Input) { in.Asset = "" }),
			want:     "asset",
		},
		{
			scenario: "input-nulo-ou-invalido-recusado/zero amount",
			input:    mutated(func(in *models.CreateTransactionV2Input) { in.Amount = "0" }),
			want:     "amount",
		},
		{
			scenario: "input-nulo-ou-invalido-recusado/negative amount",
			input:    mutated(func(in *models.CreateTransactionV2Input) { in.Amount = "-10" }),
			want:     "amount",
		},
		{
			scenario: "input-nulo-ou-invalido-recusado/no credit side",
			input:    mutated(func(in *models.CreateTransactionV2Input) { in.Credits = nil }),
			want:     "credits",
		},
	}

	for _, c := range crossLedgerCreates {
		for _, tt := range tests {
			t.Run(c.name+"/"+tt.scenario, func(t *testing.T) {
				srv, got := crossLedgerServer(t, http.StatusCreated, "application/json", crossLedgerDirectGroupJSON)

				group, err := c.create(newTestTransactionsV2Facade(t, srv), context.Background(), tt.input())

				pointer := ""
				if tt.singlePair {
					pointer = "use " + c.single + " for"
				}

				assertCrossLedgerLocalRefusal(t, group, err, "V2.Transactions."+c.name, tt.want, pointer)

				if got.requests != 0 {
					t.Fatalf("requests = %d, want none: a locally refused create must not reach the wire", got.requests)
				}
			})
		}
	}
}

// assertCrossLedgerLocalRefusal checks a local refusal: a validation error and
// no group, an error naming operation, and naming want and pointer when they are
// not empty.
func assertCrossLedgerLocalRefusal(t *testing.T, group *models.CrossLedgerTransactionGroupV2, err error, operation, want, pointer string) {
	t.Helper()

	if !sdkerrors.IsValidationError(err) || group != nil {
		t.Fatalf("got (%+v, %v), want a validation error and no group", group, err)
	}

	if !strings.Contains(err.Error(), operation) {
		t.Fatalf("err = %v, want it to name %s", err, operation)
	}

	if want != "" && !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want it to name %q", err, want)
	}

	if pointer != "" && !strings.Contains(err.Error(), pointer) {
		t.Fatalf("err = %v, want it to point at the single-ledger method (%q)", err, pointer)
	}
}

// TestTransactionsV2Facade_CrossLedgerCountsDifferentOrganizationsAsDistinctPairs
// covers the scenario organizacoes-diferentes-contam-como-pares-distintos: legs
// in the same ledger id under two organizations are two pairs, so the request
// leaves and the server decides.
func TestTransactionsV2Facade_CrossLedgerCountsDifferentOrganizationsAsDistinctPairs(t *testing.T) {
	const otherOrgID = "5f607182-5555-4555-8555-5f6071829304"

	for _, c := range crossLedgerCreates {
		t.Run(c.name, func(t *testing.T) {
			srv, got := crossLedgerServer(t, http.StatusCreated, "application/json", crossLedgerDirectGroupJSON)

			input := sampleCrossLedgerV2Input()
			input.Credits[0].OrganizationID, input.Credits[0].LedgerID = otherOrgID, crossLedgerLedgerA

			if _, err := c.create(newTestTransactionsV2Facade(t, srv), context.Background(), input); err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}

			if got.requests != 1 {
				t.Fatalf("requests = %d, want exactly one", got.requests)
			}
		})
	}
}

// crossLedgerSingleTransactionJSON is the 201 the same ledger served, on
// 2026-11-26, to a direct create whose legs named ONE ledger: a transaction, not
// a group. Kept verbatim, because its shape is what the group guard must refuse.
const crossLedgerSingleTransactionJSON = `{"id":"01a2193f-6ecc-7ae1-b06b-86721b2bf2e7","description":"","status":{"code":"CREATED","description":"CREATED"},"amount":"100","assetCode":"BRL","debit":["@external/BRL"],"credit":["@alice"],"ledgerId":"01a2193f-4d0c-7ba5-bb53-42d79cf1701d","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","feesSkipped":false,"tracerSkipped":false,"createdAt":"2026-11-26T19:05:17.260713844Z","updatedAt":"2026-11-26T19:05:17.306428447Z","deletedAt":null,"operations":[{"id":"01a2193f-6f1d-7835-9890-78cd543e89c5","transactionId":"01a2193f-6ecc-7ae1-b06b-86721b2bf2e7","description":"","type":"DEBIT","assetCode":"BRL","amount":{"value":"100"},"balance":{"available":"0","onHold":"0","version":0,"overdraftUsed":"0"},"balanceAfter":{"available":"100","onHold":"0","version":1,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a2193f-6e34-7a8c-9235-fc2988f68047","accountAlias":"@external/BRL","balanceKey":"default","balanceId":"01a2193f-6e4a-73e4-b01b-768e60623f63","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","ledgerId":"01a2193f-4d0c-7ba5-bb53-42d79cf1701d","balanceAffected":true,"direction":"debit","createdAt":"2026-11-26T19:05:17.260713844Z","updatedAt":"2026-11-26T19:05:17.306428581Z","deletedAt":null,"metadata":null},{"id":"01a2193f-6f1d-7839-8a21-46965de97904","transactionId":"01a2193f-6ecc-7ae1-b06b-86721b2bf2e7","description":"","type":"CREDIT","assetCode":"BRL","amount":{"value":"100"},"balance":{"available":"0","onHold":"0","version":0,"overdraftUsed":"0"},"balanceAfter":{"available":"100","onHold":"0","version":1,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a2193f-6e84-70ee-92e6-fe2ec819a38b","accountAlias":"@alice","balanceKey":"default","balanceId":"01a2193f-6e93-79a1-a512-80e5f0d1d841","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","ledgerId":"01a2193f-4d0c-7ba5-bb53-42d79cf1701d","balanceAffected":true,"direction":"credit","createdAt":"2026-11-26T19:05:17.260713844Z","updatedAt":"2026-11-26T19:05:17.306428581Z","deletedAt":null,"metadata":null}],"fees":{"transactionId":"01a2193f-6ecc-7ae1-b06b-86721b2bf2e7","recorded":false,"available":true,"items":[]}}`

// TestTransactionsV2Facade_CrossLedgerRefusesAResponseThatIsNotAGroup covers the
// scenarios resposta-de-transacao-unica-recusada and grupo-sem-transacoes-recusado
// on both creates. Each body decodes cleanly into the group type, so only the
// group guard stands between it and a zero-valued group returned as success; the
// refusal is a decode error because the create may have taken effect.
func TestTransactionsV2Facade_CrossLedgerRefusesAResponseThatIsNotAGroup(t *testing.T) {
	const groupID = "01a2193f-9540-799f-8c22-3a988eef1aff"

	tests := []struct {
		scenario string
		body     string
	}{
		{scenario: "resposta-de-transacao-unica-recusada", body: crossLedgerSingleTransactionJSON},
		{scenario: "grupo-sem-transacoes-recusado/empty transactions", body: `{"groupId":"` + groupID + `","transactions":[]}`},
		{scenario: "grupo-sem-transacoes-recusado/absent transactions", body: `{"groupId":"` + groupID + `"}`},
		{scenario: "transactions without a groupId", body: `{"transactions":[{"id":"` + txID + `","status":{"code":"CREATED"}}]}`},
	}

	for _, c := range crossLedgerCreates {
		for _, tt := range tests {
			t.Run(c.name+"/"+tt.scenario, func(t *testing.T) {
				srv, got := crossLedgerServer(t, http.StatusCreated, "application/json", tt.body)

				group, err := c.create(newTestTransactionsV2Facade(t, srv), context.Background(), sampleCrossLedgerV2Input())

				if !sdkerrors.IsResponseDecodeError(err) || group != nil {
					t.Fatalf("got (%+v, %v), want a response-decode error and no group", group, err)
				}

				if !strings.Contains(err.Error(), "HTTP 201") {
					t.Fatalf("err = %v, want it to carry the status the server answered", err)
				}

				if got.requests != 1 {
					t.Fatalf("requests = %d, want exactly one", got.requests)
				}
			})
		}
	}
}

// Cross-ledger refusals, captured verbatim from the same ledger on 2026-11-26:
// 0249 answered a direct create across two ledgers with crossLedger.enabled off,
// and 0499 answered a block create across two ledgers, the refusal a server
// that takes legs in one pair only gives every action.
const (
	crossLedgerNotEnabledJSON = `{"type":"https://errors.lerian.studio/v1/0249","title":"Cross-Ledger Not Enabled Error","status":422,"detail":"Ledger 01a2193f-4d0c-7ba5-bb53-42d79cf1701d is not enabled for cross-ledger transactions. Enable crossLedger.enabled on every ledger involved.","code":"0249","entityType":"Ledger"}`

	crossLedgerScopeMismatchJSON = `{"type":"https://errors.lerian.studio/v1/0499","title":"Transaction Scope Mismatch","status":422,"detail":"Every leg of the transaction must name the same organization and ledger. Please review your input so that all legs share one scope and try again.","code":"0499","entityType":"Transaction"}`
)

// TestTransactionsV2Facade_CrossLedgerSurfacesServerRefusals covers the scenarios
// servidor-recusa-cross-ledger-desligado and servidor-recusa-escopos-diferentes
// on both creates: the server's refusal comes back as the facade's API error
// with its status and code, and no group.
func TestTransactionsV2Facade_CrossLedgerSurfacesServerRefusals(t *testing.T) {
	tests := []struct {
		scenario string
		body     string
		code     string
	}{
		{scenario: "servidor-recusa-cross-ledger-desligado", body: crossLedgerNotEnabledJSON, code: "0249"},
		{scenario: "servidor-recusa-escopos-diferentes", body: crossLedgerScopeMismatchJSON, code: "0499"},
	}

	for _, c := range crossLedgerCreates {
		for _, tt := range tests {
			t.Run(c.name+"/"+tt.scenario, func(t *testing.T) {
				srv, got := crossLedgerServer(t, http.StatusUnprocessableEntity, "application/problem+json", tt.body)

				group, err := c.create(newTestTransactionsV2Facade(t, srv), context.Background(), sampleCrossLedgerV2Input())

				assertCrossLedgerAPIRefusal(t, group, err, http.StatusUnprocessableEntity, tt.code)

				if got.requests != 1 {
					t.Fatalf("requests = %d, want exactly one: a 422 is not retried", got.requests)
				}
			})
		}
	}
}

// assertCrossLedgerAPIRefusal checks a server refusal: no group, and the API
// error with the served status and code.
func assertCrossLedgerAPIRefusal(t *testing.T, group *models.CrossLedgerTransactionGroupV2, err error, status int, code string) {
	t.Helper()

	if group != nil {
		t.Fatalf("group = %+v, want none on a refusal", group)
	}

	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T (%v), want *errors.Error", err, err)
	}

	if sdkErr.StatusCode != status || sdkErr.APICode != code {
		t.Fatalf("decoded error = %+v, want status %d and code %s", sdkErr, status, code)
	}
}

// capturedTransactionV2Fields is the body a local Midaz ledger served for a /v2
// transaction read (GET without query, 200), without the closing brace and
// without the "fees" object, which the server added last. The two bodies below
// are the captured one (with "fees") and the same body without it, as a server
// that predates the field answers.
const capturedTransactionV2Fields = `{
	"id":"01a1d70c-9321-7c0a-932c-3514bd0dd443",
	"description":"fund",
	"status":{"code":"APPROVED","description":"APPROVED"},
	"amount":"10",
	"assetCode":"BRL",
	"debit":["@external/BRL"],
	"credit":["@fc2"],
	"ledgerId":"01a1d70b-4884-79c1-83f0-c015a6f80cbf",
	"organizationId":"01a1d70b-485f-715c-b483-be6b0ece0f65",
	"feesSkipped":false,
	"tracerSkipped":false,
	"createdAt":"2026-11-13T22:34:47.969789Z",
	"updatedAt":"2026-11-13T22:34:47.994123Z",
	"deletedAt":null,
	"metadata":{"feeDebtSettlements":"[{\"debtId\":\"01a1d70c-9269-7ed6-99ac-21b77d8bb96a:from:0:debit\",\"debtorRef\":\"@fc2#default\",\"creditRef\":\"@receita_a#default\",\"amount\":\"3\",\"opened\":\"3\",\"seq\":\"1\"}]"},
	"operations":[
		{"id":"01a1d70c-9359-739b-8e04-c468ae9e328d","transactionId":"01a1d70c-9321-7c0a-932c-3514bd0dd443","description":"fund","type":"DEBIT","assetCode":"BRL","amount":{"value":"10"},"balance":{"available":"0","onHold":"0","version":0,"overdraftUsed":"0"},"balanceAfter":{"available":"10","onHold":"0","version":1,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a1d70b-48a6-7bbc-b596-e8dc0570ccb3","accountAlias":"@external/BRL","balanceKey":"default","balanceId":"01a1d70b-48b1-7db5-9e8d-78e55a68b610","organizationId":"01a1d70b-485f-715c-b483-be6b0ece0f65","ledgerId":"01a1d70b-4884-79c1-83f0-c015a6f80cbf","balanceAffected":true,"direction":"debit","createdAt":"2026-11-13T22:34:47.969789Z","updatedAt":"2026-11-13T22:34:47.994123Z","deletedAt":null,"metadata":null},
		{"id":"01a1d70c-9359-739f-b483-c04d580bba47","transactionId":"01a1d70c-9321-7c0a-932c-3514bd0dd443","description":"fund","type":"CREDIT","assetCode":"BRL","amount":{"value":"10"},"balance":{"available":"0","onHold":"0","version":0,"overdraftUsed":"0"},"balanceAfter":{"available":"10","onHold":"0","version":1,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a1d70c-91ec-7915-aafe-c378ee91acde","accountAlias":"@fc2","balanceKey":"default","balanceId":"01a1d70c-9209-76e0-b347-ab85e846e805","organizationId":"01a1d70b-485f-715c-b483-be6b0ece0f65","ledgerId":"01a1d70b-4884-79c1-83f0-c015a6f80cbf","balanceAffected":true,"direction":"credit","createdAt":"2026-11-13T22:34:47.969789Z","updatedAt":"2026-11-13T22:34:47.994123Z","deletedAt":null,"metadata":null},
		{"id":"01a1d70c-9359-73a0-858c-742525de04a1","transactionId":"01a1d70c-9321-7c0a-932c-3514bd0dd443","description":"fund","type":"FEE_SETTLEMENT","assetCode":"BRL","amount":{"value":"3"},"balance":{"available":"10","onHold":"0","version":1,"overdraftUsed":"0"},"balanceAfter":{"available":"7","onHold":"0","version":2,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a1d70c-91ec-7915-aafe-c378ee91acde","accountAlias":"@fc2","balanceKey":"default","balanceId":"01a1d70c-9209-76e0-b347-ab85e846e805","organizationId":"01a1d70b-485f-715c-b483-be6b0ece0f65","ledgerId":"01a1d70b-4884-79c1-83f0-c015a6f80cbf","balanceAffected":true,"direction":"debit","createdAt":"2026-11-13T22:34:47.969789Z","updatedAt":"2026-11-13T22:34:47.994123Z","deletedAt":null,"metadata":null},
		{"id":"01a1d70c-9359-73a6-94b3-ab55cbee90be","transactionId":"01a1d70c-9321-7c0a-932c-3514bd0dd443","description":"fund","type":"FEE_SETTLEMENT","assetCode":"BRL","amount":{"value":"3"},"balance":{"available":"0","onHold":"0","version":0,"overdraftUsed":"0"},"balanceAfter":{"available":"3","onHold":"0","version":1,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a1d70b-7127-767d-98d7-4630804bbbb7","accountAlias":"@receita_a","balanceKey":"default","balanceId":"01a1d70b-7138-7b9f-867d-626f6f05c296","organizationId":"01a1d70b-485f-715c-b483-be6b0ece0f65","ledgerId":"01a1d70b-4884-79c1-83f0-c015a6f80cbf","balanceAffected":true,"direction":"credit","createdAt":"2026-11-13T22:34:47.969789Z","updatedAt":"2026-11-13T22:34:47.994123Z","deletedAt":null,"metadata":null}
	]`

// TestTransactionsV2Facade_GetByIDSendsNoQueryAndReadsTheFeeListWhenServed pins the /v2
// read by id across the server versions that do and do not serve "fees".
//
// The v4.6.0 contract gave GetTransactionV2 an optional include_fees query.
// The facade passes no params, so the request stays the bare path it was. A
// server that sends "fees" fills models.TransactionV2.Fees and one that does
// not leaves it nil; every other field of the model is the same either way.
func TestTransactionsV2Facade_GetByIDSendsNoQueryAndReadsTheFeeListWhenServed(t *testing.T) {
	const (
		orgID    = "01a1d70b-485f-715c-b483-be6b0ece0f65"
		ledgerID = "01a1d70b-4884-79c1-83f0-c015a6f80cbf"
		id       = "01a1d70c-9321-7c0a-932c-3514bd0dd443"
	)

	cases := []struct {
		name string
		body string
	}{
		{
			name: "server serves fees",
			body: capturedTransactionV2Fields + `,
	"fees":{"transactionId":"01a1d70c-9321-7c0a-932c-3514bd0dd443","recorded":false,"available":true,"items":[]}
}`,
		},
		{
			name: "server without fees",
			body: capturedTransactionV2Fields + `
}`,
		},
	}

	got := make([]*models.TransactionV2, 0, len(cases))

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var method, path, rawQuery string

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				method, path, rawQuery = r.Method, r.URL.Path, r.URL.RawQuery

				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			tx, err := newTestTransactionsV2Facade(t, srv).Get(context.Background(), orgID, ledgerID, id)
			require.NoError(t, err)
			require.NotNil(t, tx)

			assert.Equal(t, http.MethodGet, method)
			assert.Equal(t, "/v2/organizations/"+orgID+"/ledgers/"+ledgerID+"/transactions/"+id, path)
			assert.Empty(t, rawQuery, "the read must not send include_fees or any other query")

			assert.Equal(t, id, tx.ID)
			assert.Equal(t, "10", tx.Amount)
			assert.Equal(t, "BRL", tx.AssetCode)
			assert.Equal(t, "APPROVED", tx.Status.Code)
			assert.Equal(t, []string{"@external/BRL"}, tx.Debit)
			assert.Equal(t, []string{"@fc2"}, tx.Credit)
			assert.Equal(t, orgID, tx.OrganizationID)
			assert.Equal(t, ledgerID, tx.LedgerID)
			assert.False(t, tx.FeesSkipped)
			assert.Contains(t, tx.Metadata, "feeDebtSettlements")
			assert.Equal(t, "2026-11-13T22:34:47.969789Z", tx.CreatedAt.UTC().Format(time.RFC3339Nano))

			require.Len(t, tx.Operations, 4)
			assert.Equal(t, "FEE_SETTLEMENT", tx.Operations[2].Type)
			assert.Equal(t, "@fc2", tx.Operations[2].AccountAlias)
			require.NotNil(t, tx.Operations[2].Amount.Value)
			assert.Equal(t, "3", tx.Operations[2].Amount.Value.String())

			got = append(got, tx)
		})
	}

	require.Len(t, got, len(cases))

	require.NotNil(t, got[0].Fees, "the body with fees must fill Fees")
	assert.Equal(t, &models.TransactionFees{
		TransactionID: "01a1d70c-9321-7c0a-932c-3514bd0dd443",
		Recorded:      false,
		Available:     true,
		Items:         []models.TransactionFeeItem{},
	}, got[0].Fees)
	assert.Nil(t, got[1].Fees, "the body without fees must leave Fees nil")

	withFees, withoutFees := *got[0], *got[1]
	withFees.Fees, withoutFees.Fees = nil, nil
	assert.Equal(t, withFees, withoutFees, "apart from Fees, a body with fees must deliver the same model as one without")
}

// The atomic batch exchange a Midaz ledger served on 2026-11-30: one direct item
// carrying scheme, subType and debit-leg metadata. Both bodies are compacted to
// one line and otherwise kept byte for byte.
const (
	capturedV2BatchContractFieldsRequestJSON  = `{"transactions":[{"action":"direct","order":1,"asset":"BRL","amount":"1","scheme":"pix","subType":"refund","debits":[{"alias":"@external/BRL","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","amount":"1","metadata":{"item":"1"}}],"credits":[{"alias":"@alice-11067","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","amount":"1"}]}]}`
	capturedV2BatchContractFieldsResponseJSON = `{"transactions":[{"id":"01a22d8c-3543-762e-9965-c6816a8907c4","description":"","status":{"code":"CREATED","description":"CREATED"},"amount":"1","assetCode":"BRL","debit":["@external/BRL"],"credit":["@alice-11067"],"ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","feesSkipped":false,"tracerSkipped":false,"scheme":"PIX","subType":"refund","createdAt":"2026-11-30T17:41:33.123486677Z","updatedAt":"2026-11-30T17:41:33.123486947Z","deletedAt":null,"operations":[{"id":"01a22d8c-354b-7606-b3aa-d103758f1888","transactionId":"01a22d8c-3543-762e-9965-c6816a8907c4","description":"","type":"DEBIT","assetCode":"BRL","amount":{"value":"1"},"balance":{"available":"9","onHold":"0","version":11,"overdraftUsed":"0"},"balanceAfter":{"available":"10","onHold":"0","version":12,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a22d59-39c3-7147-9ff1-0e06f5e97839","accountAlias":"@external/BRL","balanceKey":"default","balanceId":"01a22d59-3b8f-791e-af57-ad05aac311b3","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","balanceAffected":true,"direction":"debit","createdAt":"2026-11-30T17:41:33.123486677Z","updatedAt":"2026-11-30T17:41:33.12348716Z","deletedAt":null,"metadata":{"item":"1"}},{"id":"01a22d8c-354b-7608-a29b-2b6748fe8aeb","transactionId":"01a22d8c-3543-762e-9965-c6816a8907c4","description":"","type":"CREDIT","assetCode":"BRL","amount":{"value":"1"},"balance":{"available":"8","onHold":"1","version":12,"overdraftUsed":"0"},"balanceAfter":{"available":"9","onHold":"1","version":13,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a22d59-3c22-799d-be08-0dbb3cfb2bac","accountAlias":"@alice-11067","balanceKey":"default","balanceId":"01a22d59-3d13-7406-9bd2-382f676f616a","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","balanceAffected":true,"direction":"credit","createdAt":"2026-11-30T17:41:33.123486677Z","updatedAt":"2026-11-30T17:41:33.12348716Z","deletedAt":null,"metadata":null}],"order":1,"fees":{"transactionId":"01a22d8c-3543-762e-9965-c6816a8907c4","recorded":false,"available":true,"items":[]}}]}`

	// The organization and ledger the captured batch was created in.
	capturedV2OrgID    = "01a22d59-360f-7101-a5ab-f40526959073"
	capturedV2LedgerID = "01a22d59-37b3-7c57-bd0a-b53f58033dcf"
)

// TestTransactionsV2Facade_CreateBatch_CarriesTheContractFields pins
// lote-com-campos-novos: a batch item takes the same optional fields as a single
// create, flat beside action and order, and the batch answer decodes the
// normalized classification and the operation metadata the server returns.
func TestTransactionsV2Facade_CreateBatch_CarriesTheContractFields(t *testing.T) {
	var (
		requests int
		body     []byte
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		body, _ = io.ReadAll(r.Body)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(capturedV2BatchContractFieldsResponseJSON))
	}))
	defer srv.Close()

	item := &models.CreateTransactionV2Input{
		Asset:   "BRL",
		Amount:  "1",
		Scheme:  "pix",
		SubType: "refund",
		Debits:  []models.TransactionV2Leg{{Alias: "@external/BRL", Amount: "1", Metadata: map[string]any{"item": "1"}}},
		Credits: []models.TransactionV2Leg{{Alias: "@alice-11067", Amount: "1"}},
	}

	got, err := newTestTransactionsV2Facade(t, srv).CreateBatch(context.Background(), capturedV2OrgID, capturedV2LedgerID,
		[]models.TransactionBatchItemV2{{Action: models.TransactionBatchActionDirect, Order: 1, CreateTransactionV2Input: item}})
	require.NoError(t, err)
	require.Equal(t, 1, requests)

	// The server's own record of the request it accepted; key order aside, the
	// SDK must send exactly that.
	assert.JSONEq(t, capturedV2BatchContractFieldsRequestJSON, string(body))

	require.Len(t, got, 1)
	assert.Equal(t, "PIX", got[0].Scheme, "the batch answer carries the server-normalized scheme")
	assert.Equal(t, "refund", got[0].SubType)
	require.Len(t, got[0].Operations, 2)
	assert.Equal(t, map[string]any{"item": "1"}, got[0].Operations[0].Metadata,
		"the debit operation carries the metadata of the leg that produced it")
	assert.Nil(t, got[0].Operations[1].Metadata)
}

// TestTransactionsV2Facade_CreateBatch_RefusesAnItemWithRouteIDAndAlias pins
// lote-com-item-invalido-recusado: every item runs the same local checks as a
// single create, and the refusal names the item and the field before anything
// is sent.
func TestTransactionsV2Facade_CreateBatch_RefusesAnItemWithRouteIDAndAlias(t *testing.T) {
	var requests int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++

		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	invalid := sampleV2Input()
	invalid.RouteID = "01a22d59-360f-7101-a5ab-f40526959073"
	invalid.RouteAlias = "pix-in"

	_, err := newTestTransactionsV2Facade(t, srv).CreateBatch(context.Background(), txOrgID, txLedgerID, []models.TransactionBatchItemV2{
		{Action: models.TransactionBatchActionDirect, Order: 1, CreateTransactionV2Input: sampleV2Input()},
		{Action: models.TransactionBatchActionDirect, Order: 2, CreateTransactionV2Input: invalid},
	})

	require.Error(t, err)
	assert.True(t, sdkerrors.IsValidationError(err), "err = %v, want a validation error", err)
	assert.Contains(t, err.Error(), "transactions[1]", "the refusal must name the second item")
	assert.Contains(t, err.Error(), "routeAlias", "the refusal must name the field")
	assert.Zero(t, requests, "a locally refused batch must not reach the wire")
}

// Refusals a Midaz ledger served on 2026-11-30 to /v2 creates, compacted to one
// line and otherwise kept byte for byte. Each depends on ledger state or on the
// action, so the SDK sends the request and hands the refusal back.
const (
	capturedV2Refusal0509ExceptionOnHoldJSON   = `{"type":"https://errors.lerian.studio/v1/0509","title":"Account Block Exception Not Supported","status":400,"detail":"The 'accountBlockExceptionId' field is not accepted on the hold operation. Please present it on the direct, commit or revert operation instead.","code":"0509","entityType":"Transaction"}`
	capturedV2Refusal0512ReservedLegKeyJSON    = `{"type":"https://errors.lerian.studio/v1/0512","title":"Reserved Metadata Key","status":400,"detail":"The metadata key feeLeg is reserved by the ledger, which writes it itself. Please remove it from your request and try again.","errors":[{"message":"Key: 'CreateTransactionV2Request.debits[0].metadata[feeLeg]' Error:Field validation for 'metadata[feeLeg]' failed on the 'noreservedkey' tag","location":"debits[0].metadata[feeLeg]"}],"code":"0512"}`
	capturedV2Refusal0579RouteAliasUnknownJSON = `{"type":"https://errors.lerian.studio/v1/0579","title":"Transaction Route Alias Not Found","status":404,"detail":"No transaction route with the alias 'pix-in' exists in this organization. Please verify the routeAlias and try again.","errors":[{"message":"No transaction route with the alias 'pix-in' exists in this organization. Please verify the routeAlias and try again.","location":"routeAlias"}],"code":"0579","entityType":"TransactionRoute"}`
	capturedV2Refusal0508ExceptionInvalidJSON  = `{"type":"https://errors.lerian.studio/v1/0508","title":"Invalid Account Block Exception","status":422,"detail":"The 'accountBlockExceptionId' presented does not exist, has expired or has already been used, or does not authorize this transaction's source account and debited amount. Please create a new exception and try again.","code":"0508","entityType":"Transaction"}`

	// capturedV2Refusal0053UnexpectedFieldJSON was served for a body carrying
	// "scheme":"". A ledger that predates the field is expected to answer a
	// filled scheme with the same code; that case itself was not captured.
	capturedV2Refusal0053UnexpectedFieldJSON = `{"type":"https://errors.lerian.studio/v1/0053","title":"Unexpected Fields in the Request","status":400,"detail":"The request body contains more fields than expected. Please send only the allowed fields as per the documentation. The unexpected fields are listed in the fields object.","errors":[{"message":"unexpected field","location":"scheme"}],"code":"0053"}`
)

// TestTransactionsV2Facade_CreateRelaysServerRefusals pins the refusals the SDK
// deliberately leaves to the server: the request leaves once, and the error the
// caller gets back keeps the served status and code.
func TestTransactionsV2Facade_CreateRelaysServerRefusals(t *testing.T) {
	const exception = "01a22d59-360f-7101-a5ab-f40526959073"

	direct := func(ctx context.Context, f *transactionsV2Facade, in *models.CreateTransactionV2Input) error {
		_, err := f.CreateDirect(ctx, txOrgID, txLedgerID, in)
		return err
	}

	tests := []struct {
		name     string
		status   int
		body     string
		wantCode string
		mut      func(*models.CreateTransactionV2Input)
		create   func(context.Context, *transactionsV2Facade, *models.CreateTransactionV2Input) error
	}{
		{
			name: "excecao-de-bloqueio-no-hold-repassada", status: http.StatusBadRequest,
			body: capturedV2Refusal0509ExceptionOnHoldJSON, wantCode: "0509",
			mut: func(in *models.CreateTransactionV2Input) { in.AccountBlockExceptionID = exception },
			create: func(ctx context.Context, f *transactionsV2Facade, in *models.CreateTransactionV2Input) error {
				_, err := f.CreateHold(ctx, txOrgID, txLedgerID, in)
				return err
			},
		},
		{
			name: "chave-reservada-repassada", status: http.StatusBadRequest,
			body: capturedV2Refusal0512ReservedLegKeyJSON, wantCode: "0512",
			mut:    func(in *models.CreateTransactionV2Input) { in.Debits[0].Metadata = map[string]any{"feeLeg": "x"} },
			create: direct,
		},
		{
			name: "alias-inexistente-repassado", status: http.StatusNotFound,
			body: capturedV2Refusal0579RouteAliasUnknownJSON, wantCode: "0579",
			mut:    func(in *models.CreateTransactionV2Input) { in.RouteAlias = "pix-in" },
			create: direct,
		},
		{
			name: "excecao-invalida-repassada", status: http.StatusUnprocessableEntity,
			body: capturedV2Refusal0508ExceptionInvalidJSON, wantCode: "0508",
			mut:    func(in *models.CreateTransactionV2Input) { in.AccountBlockExceptionID = exception },
			create: direct,
		},
		{
			name: "servidor-sem-o-campo", status: http.StatusBadRequest,
			body: capturedV2Refusal0053UnexpectedFieldJSON, wantCode: "0053",
			mut:    func(in *models.CreateTransactionV2Input) { in.Scheme = "PIX" },
			create: direct,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var requests int

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests++

				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			input := sampleV2Input()
			tt.mut(input)

			err := tt.create(context.Background(), newTestTransactionsV2Facade(t, srv), input)
			require.Error(t, err)
			assert.Equal(t, 1, requests, "the SDK leaves this refusal to the server, so the request must leave")

			var sdkErr *sdkerrors.Error
			require.ErrorAs(t, err, &sdkErr)
			assert.Equal(t, tt.status, sdkerrors.GetStatusCode(err))
			assert.Equal(t, tt.wantCode, sdkErr.APICode)
		})
	}
}

// TestTransactionsCountRefusesTheParentFilter pins the parent filter on the two
// counts: refused on both surfaces before anything is sent, whether well formed
// (the /v2 count would accept it and return the unnarrowed total) or not a UUID.
func TestTransactionsCountRefusesTheParentFilter(t *testing.T) {
	const parentID = "01a22d8c-33ec-7828-9b9b-85b4684bd764"

	t.Run("filtro-por-pai-recusado-na-contagem", func(t *testing.T) {
		var requests int

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests++

			w.Header().Set("X-Total-Count", "14")
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		opts := models.TransactionsListOpts{Filters: models.TransactionsFilters{ParentTransactionID: parentID}}

		assertCountRefuses(t, "Transactions.Count", "ParentTransactionID", func() (int, error) {
			return newTestTransactionsFacade(t, srv).Count(context.Background(), txOrgID, txLedgerID, opts)
		})
		assertCountRefuses(t, "V2.Transactions.Count", "ParentTransactionID", func() (int, error) {
			return newTestTransactionsV2Facade(t, srv).Count(context.Background(), txOrgID, txLedgerID, opts)
		})

		no := false
		restricted := models.TransactionsListOpts{Filters: models.TransactionsFilters{Restricted: &no}}

		assertCountRefuses(t, "Transactions.Count", "Restricted", func() (int, error) {
			return newTestTransactionsFacade(t, srv).Count(context.Background(), txOrgID, txLedgerID, restricted)
		})
		assertCountRefuses(t, "V2.Transactions.Count", "Restricted", func() (int, error) {
			return newTestTransactionsV2Facade(t, srv).Count(context.Background(), txOrgID, txLedgerID, restricted)
		})

		if requests != 0 {
			t.Fatalf("issued %d requests; the parent and restricted filters must be refused before the wire", requests)
		}
	})

	t.Run("filtro-por-pai-invalido-recusado", func(t *testing.T) {
		var requests int

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			requests++

			w.Header().Set("X-Total-Count", "14")
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		opts := models.TransactionsListOpts{Filters: models.TransactionsFilters{ParentTransactionID: "abc"}}

		assertCountRefuses(t, "Transactions.Count", "ParentTransactionID", func() (int, error) {
			return newTestTransactionsFacade(t, srv).Count(context.Background(), txOrgID, txLedgerID, opts)
		})
		assertCountRefuses(t, "V2.Transactions.Count", "ParentTransactionID", func() (int, error) {
			return newTestTransactionsV2Facade(t, srv).Count(context.Background(), txOrgID, txLedgerID, opts)
		})

		if requests != 0 {
			t.Fatalf("issued %d requests; a malformed parent filter must be refused before the wire", requests)
		}
	})
}

// TestTransactionsRefusedFiltersKeepTheirError pins that the parent filter left
// the filters the lists and counts already refused exactly as they were: the
// same error text, also when the parent filter is set beside them, and the
// declared count filters still reach the wire without parent_transaction_id.
func TestTransactionsRefusedFiltersKeepTheirError(t *testing.T) {
	const parentID = "01a22d8c-33ec-7828-9b9b-85b4684bd764"

	t.Run("demais-filtros-inalterados", func(t *testing.T) {
		const (
			listRefusal = ": the transaction list does not narrow by Status on either surface; it honours only the " +
				"metadata predicate and the date range, so sending these would return every transaction in the " +
				"ledger unfiltered. Narrow client-side, carry the identifier in metadata, or use Count for Status " +
				"and Route — noting that Count with no date range counts TODAY only, not the whole ledger"
			countRefusal = ": the transaction count does not narrow by AssetCode on either surface; it honours only " +
				"Status, Route and the date range, so sending these would return a count of every transaction in " +
				"the window rather than the narrowed one. Count the narrowed set client-side from List, or drop the filter"
		)

		var (
			requests int
			query    string
		)

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests++
			query = r.URL.RawQuery

			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Total-Count", "7")
			_, _ = w.Write([]byte(`{"items":[]}`))
		}))
		defer srv.Close()

		status := models.TransactionsListOpts{Filters: models.TransactionsFilters{Status: "APPROVED"}}
		asset := models.TransactionsListOpts{Filters: models.TransactionsFilters{AssetCode: "USD"}}

		_, err := newTestTransactionsFacade(t, srv).List(context.Background(), txOrgID, txLedgerID, status)
		require.EqualError(t, err, "validation error during Transactions.List"+listRefusal)

		_, err = newTestTransactionsV2Facade(t, srv).List(context.Background(), txOrgID, txLedgerID, status)
		require.EqualError(t, err, "validation error during V2.Transactions.List"+listRefusal)

		_, err = newTestTransactionsFacade(t, srv).Count(context.Background(), txOrgID, txLedgerID, asset)
		require.EqualError(t, err, "validation error during Transactions.Count"+countRefusal)

		_, err = newTestTransactionsV2Facade(t, srv).Count(context.Background(), txOrgID, txLedgerID, asset)
		require.EqualError(t, err, "validation error during V2.Transactions.Count"+countRefusal)

		// Beside the parent filter, the list still names only Status: its
		// refusal runs first and its text is unchanged.
		statusAndParent := status
		statusAndParent.Filters.ParentTransactionID = parentID

		_, err = newTestTransactionsFacade(t, srv).List(context.Background(), txOrgID, txLedgerID, statusAndParent)
		require.EqualError(t, err, "validation error during Transactions.List"+listRefusal)

		_, err = newTestTransactionsV2Facade(t, srv).List(context.Background(), txOrgID, txLedgerID, statusAndParent)
		require.EqualError(t, err, "validation error during V2.Transactions.List"+listRefusal)

		// The count names every refused filter it was given, the parent filter
		// after the ones it refused before.
		assetAndParent := asset
		assetAndParent.Filters.ParentTransactionID = parentID

		for _, surface := range []struct {
			name  string
			count func() (int, error)
		}{
			{"Transactions.Count", func() (int, error) {
				return newTestTransactionsFacade(t, srv).Count(context.Background(), txOrgID, txLedgerID, assetAndParent)
			}},
			{"V2.Transactions.Count", func() (int, error) {
				return newTestTransactionsV2Facade(t, srv).Count(context.Background(), txOrgID, txLedgerID, assetAndParent)
			}},
		} {
			_, err = surface.count()
			require.Error(t, err)
			assert.Contains(t, err.Error(), "does not narrow by AssetCode, ParentTransactionID on either surface", surface.name)
		}

		require.Zero(t, requests, "a refused filter must not reach the wire")

		honoured := models.TransactionsListOpts{Filters: models.TransactionsFilters{Status: "APPROVED", Route: "cashin"}}

		got, err := newTestTransactionsV2Facade(t, srv).Count(context.Background(), txOrgID, txLedgerID, honoured)
		require.NoError(t, err)
		assert.Equal(t, 7, got)
		assert.Contains(t, query, "status=APPROVED")
		assert.Contains(t, query, "route=cashin")
		assert.NotContains(t, query, "parent_transaction_id")
	})
}

// TestTransactionsV2Facade_CreateRefusesContractFieldViolationsLocally pins that
// the local checks on the optional create fields run through every create path,
// not only in the model: each violation comes back as a validation error and no
// request reaches the server, on the four single-ledger creates and on the two
// cross-ledger creates, which validate the same input.
func TestTransactionsV2Facade_CreateRefusesContractFieldViolationsLocally(t *testing.T) {
	const routeUUID = "01a22d59-360f-7101-a5ab-f40526959073"

	violations := []struct {
		name string
		mut  func(*models.CreateTransactionV2Input)
	}{
		{"scheme-invalido-recusado", func(in *models.CreateTransactionV2Input) { in.Scheme = "pix br" }},
		{"subtype-longo-recusado", func(in *models.CreateTransactionV2Input) { in.SubType = strings.Repeat("a", 51) }},
		{"id-e-alias-juntos-recusados", func(in *models.CreateTransactionV2Input) {
			in.RouteID = routeUUID
			in.RouteAlias = "pix-in"
		}},
		{"alias-fora-do-formato-recusado", func(in *models.CreateTransactionV2Input) { in.RouteAlias = "pix in" }},
		{"alias-de-operacao-sem-rota-recusado", func(in *models.CreateTransactionV2Input) {
			in.Credits[0].OperationRouteAlias = "dst"
		}},
		{"metadata-de-perna-aninhada-recusada", func(in *models.CreateTransactionV2Input) {
			in.Debits[0].Metadata = map[string]any{"a": map[string]any{"b": 1}}
		}},
		{"excecao-de-bloqueio-invalida-recusada", func(in *models.CreateTransactionV2Input) { in.AccountBlockExceptionID = "abc" }},
	}

	creates := []struct {
		name  string
		input func() *models.CreateTransactionV2Input
		call  func(context.Context, *transactionsV2Facade, *models.CreateTransactionV2Input) error
	}{
		{"CreateDirect", sampleV2Input, func(ctx context.Context, f *transactionsV2Facade, in *models.CreateTransactionV2Input) error {
			_, err := f.CreateDirect(ctx, txOrgID, txLedgerID, in)
			return err
		}},
		{"CreateHold", sampleV2Input, func(ctx context.Context, f *transactionsV2Facade, in *models.CreateTransactionV2Input) error {
			_, err := f.CreateHold(ctx, txOrgID, txLedgerID, in)
			return err
		}},
		{"CreateBlock", sampleV2Input, func(ctx context.Context, f *transactionsV2Facade, in *models.CreateTransactionV2Input) error {
			_, err := f.CreateBlock(ctx, txOrgID, txLedgerID, in)
			return err
		}},
		{"CreateUnblock", sampleV2Input, func(ctx context.Context, f *transactionsV2Facade, in *models.CreateTransactionV2Input) error {
			_, err := f.CreateUnblock(ctx, txOrgID, txLedgerID, in)
			return err
		}},
		{"CreateDirectCrossLedger", sampleCrossLedgerV2Input, func(ctx context.Context, f *transactionsV2Facade, in *models.CreateTransactionV2Input) error {
			_, err := f.CreateDirectCrossLedger(ctx, in)
			return err
		}},
		{"CreateHoldCrossLedger", sampleCrossLedgerV2Input, func(ctx context.Context, f *transactionsV2Facade, in *models.CreateTransactionV2Input) error {
			_, err := f.CreateHoldCrossLedger(ctx, in)
			return err
		}},
	}

	for _, v := range violations {
		for _, c := range creates {
			t.Run(v.name+"/"+c.name, func(t *testing.T) {
				var requests int

				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					requests++

					w.WriteHeader(http.StatusCreated)
				}))
				defer srv.Close()

				input := c.input()
				v.mut(input)

				err := c.call(context.Background(), newTestTransactionsV2Facade(t, srv), input)
				require.Error(t, err)
				assert.True(t, sdkerrors.IsValidationError(err), "err = %v, want a validation error", err)
				assert.Zero(t, requests, "a locally refused create must not reach the wire")
			})
		}
	}
}

// TestTransactionsV2_FeesSuppressionScope pins marcacao-nao-afeta-outras-operacoes:
// only Get reads sdkctx.WithoutTransactionFees, so a create, the listing and
// the dedicated read with a tagged context send no include_fees.
func TestTransactionsV2_FeesSuppressionScope(t *testing.T) {
	t.Run("marcacao-nao-afeta-outras-operacoes", func(t *testing.T) {
		rec, srv := newAPServerFunc(t, func(r *http.Request) (int, string) {
			switch {
			case r.URL.Path == "/v2/transactions/direct":
				return http.StatusCreated, capturedFeesDirectCreated
			case strings.HasSuffix(r.URL.Path, "/fees"):
				return http.StatusOK, capturedFeesList
			default:
				return http.StatusOK, capturedFeesListedDesc
			}
		})

		ctx := sdkctx.WithoutTransactionFees(context.Background())
		f := newTestTransactionsV2Facade(t, srv)

		_, err := f.CreateDirect(ctx, txOrgID, txLedgerID, sampleV2Input())
		require.NoError(t, err)

		_, err = f.List(ctx, txOrgID, txLedgerID, models.TransactionsListOpts{})
		require.NoError(t, err)

		_, err = f.GetFees(ctx, txOrgID, txLedgerID, txID)
		require.NoError(t, err)

		requests := rec.all()
		require.Len(t, requests, 3)

		for _, req := range requests {
			assert.NotContains(t, req.raw, "include_fees", "%s %s", req.method, req.path)
		}

		assert.Empty(t, requests[2].raw, "GetFees sends no query at all")
	})
}

// TestTransactionsV2_CreateFees pins the fee list on every create response
// that carries it: direct, hold, each item of an atomic batch and each
// transaction of a cross-ledger group. The expected lists are written by hand
// from the captures.
func TestTransactionsV2_CreateFees(t *testing.T) {
	const packageA = "01a232d4-9e3c-717a-a36e-2bfcef9a3174"

	charged := func(txID string) *models.TransactionFees {
		return &models.TransactionFees{
			TransactionID: txID, Recorded: true, Available: true,
			Items: []models.TransactionFeeItem{{
				FeeKey: "tarifaFixa", Label: "Tarifa fixa", Source: models.TransactionFeeSourcePackage,
				AssetCode: "BRL", Amount: "2", Outcome: models.TransactionFeeOutcomeCharged, PackageID: packageA,
			}},
		}
	}

	t.Run("criacao-direta-com-tarifa-cobrada", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, capturedFeesDirectCreated)

		tx, err := newTestTransactionsV2Facade(t, srv).CreateDirect(context.Background(), txOrgID, txLedgerID, sampleV2Input())
		require.NoError(t, err)

		assert.Equal(t, "/v2/transactions/direct", rec.only(t).path)
		assert.Equal(t, charged("01a232d4-9f5a-7569-b5b5-f03a162486d5"), tx.Fees)
	})

	t.Run("lista-nao-gravada: criacao direta", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, capturedFeesDirectNotRecorded)

		tx, err := newTestTransactionsV2Facade(t, srv).CreateDirect(context.Background(), txOrgID, txLedgerID, sampleV2Input())
		require.NoError(t, err)

		assert.Len(t, rec.all(), 1, "the SDK must not read again")
		assert.Equal(t, &models.TransactionFees{
			TransactionID: "01a232d4-6704-723e-b624-60df425a6d19", Recorded: false, Available: true,
			Items: []models.TransactionFeeItem{},
		}, tx.Fees)

		feeLegs := 0

		for _, op := range tx.Operations {
			if op.Metadata["feeLeg"] == "true" {
				feeLegs++
			}
		}

		assert.Equal(t, 2, feeLegs, "the fee was charged: a fee debit and a fee credit")
	})

	t.Run("criacao-hold-com-lista", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, capturedFeesHoldCreated)

		tx, err := newTestTransactionsV2Facade(t, srv).CreateHold(context.Background(), txOrgID, txLedgerID, sampleV2Input())
		require.NoError(t, err)

		assert.Equal(t, "/v2/transactions/hold", rec.only(t).path)
		assert.Equal(t, "PENDING", tx.Status.Code)
		assert.Equal(t, charged("01a232d4-9f98-7d95-a97a-c21a24128227"), tx.Fees)
	})

	t.Run("lote-atomico-com-lista-por-item", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, capturedFeesBatchCreated)

		got, err := newTestTransactionsV2Facade(t, srv).CreateBatch(context.Background(), txOrgID, txLedgerID,
			[]models.TransactionBatchItemV2{
				{Action: models.TransactionBatchActionDirect, Order: 1, CreateTransactionV2Input: sampleV2Input()},
				{Action: models.TransactionBatchActionHold, Order: 2, CreateTransactionV2Input: sampleV2Input()},
			})
		require.NoError(t, err)

		assert.Equal(t, "/v2/transactions/batch", rec.only(t).path)
		require.Len(t, got, 2)
		assert.Equal(t, charged("01a232d4-9fbb-7817-a921-a62813babff4"), got[0].Fees, "first item, served order")
		assert.Equal(t, charged("01a232d4-9fbb-7947-8987-17b2bdc3a251"), got[1].Fees, "second item, served order")
	})

	t.Run("grupo-cross-ledger-com-lista-por-transacao", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, capturedFeesCrossLedgerGroup)

		group, err := newTestTransactionsV2Facade(t, srv).CreateDirectCrossLedger(context.Background(), sampleCrossLedgerV2Input())
		require.NoError(t, err)

		assert.Equal(t, "/v2/transactions/direct", rec.only(t).path)
		assert.Equal(t, "01a232d4-a1d1-7ba7-aeca-b2475e4db8c1", group.GroupID)
		require.Len(t, group.Transactions, 2)
		assert.Equal(t, charged("01a232d4-a1d4-7dd6-a454-49c7f2c900c9"), group.Transactions[0].Fees)
		assert.Equal(t, &models.TransactionFees{
			TransactionID: "01a232d4-a1d5-71c7-9092-76da3e587853", Recorded: true, Available: true,
			Items: []models.TransactionFeeItem{{
				FeeKey: "tarifaFixa", Label: "Tarifa fixa B", Source: models.TransactionFeeSourcePackage,
				AssetCode: "BRL", Amount: "0", Outcome: models.TransactionFeeOutcomeExempt,
				Reason: models.TransactionFeeReasonCrossLedgerBridge, PackageID: "01a232d4-a1a8-79f6-b668-611e4b2f8e3c",
			}},
		}, group.Transactions[1].Fees)
	})
}

// TestTransactionsV2_OperationsWithoutFees pins operacoes-que-nao-servem-a-lista
// with the captured answers: the listing, update, commit, cancel and revert of
// charged transactions come back without the list, so Fees is nil on each.
func TestTransactionsV2_OperationsWithoutFees(t *testing.T) {
	const (
		orgID     = "01a232dc-3a6e-7bf0-87b7-645485793001"
		ledgerID  = "01a232dc-3a78-7631-accb-2c95ae7196b0"
		directID  = "01a232dc-3cae-7d8d-a53d-18c34d5d3cb3"
		holdID    = "01a232dc-3cd0-79a2-99ce-abf4ea8bcdf8"
		batchHold = "01a232dc-3cf8-79ca-9718-41162e08bc54"
	)

	single := []struct {
		name   string
		status int
		body   string
		call   func(f *transactionsV2Facade) (*models.TransactionV2, error)
	}{
		{"operacoes-que-nao-servem-a-lista: update", http.StatusOK, capturedFeesUpdated, func(f *transactionsV2Facade) (*models.TransactionV2, error) {
			return f.Update(context.Background(), orgID, ledgerID, directID,
				&models.UpdateTransactionV2Input{Description: "captura 11066: direta atualizada"})
		}},
		{"operacoes-que-nao-servem-a-lista: commit", http.StatusCreated, capturedFeesCommitted, func(f *transactionsV2Facade) (*models.TransactionV2, error) {
			return f.Commit(context.Background(), orgID, ledgerID, holdID)
		}},
		{"operacoes-que-nao-servem-a-lista: cancel", http.StatusCreated, capturedFeesCanceled, func(f *transactionsV2Facade) (*models.TransactionV2, error) {
			return f.Cancel(context.Background(), orgID, ledgerID, batchHold)
		}},
		{"operacoes-que-nao-servem-a-lista: revert", http.StatusCreated, capturedFeesReverted, func(f *transactionsV2Facade) (*models.TransactionV2, error) {
			return f.Revert(context.Background(), orgID, ledgerID, directID)
		}},
	}

	for _, tt := range single {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, tt.status, tt.body)

			tx, err := tt.call(newTestTransactionsV2Facade(t, srv))
			require.NoError(t, err)
			require.NotNil(t, tx)
			assert.Len(t, rec.all(), 1)
			assert.Nil(t, tx.Fees)
		})
	}

	t.Run("operacoes-que-nao-servem-a-lista: list", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, capturedFeesListedDesc)

		page, err := newTestTransactionsV2Facade(t, srv).List(context.Background(), orgID, ledgerID, models.TransactionsListOpts{})
		require.NoError(t, err)
		assert.Len(t, rec.all(), 1)

		require.Len(t, page.Items, 8)

		for i, tx := range page.Items {
			assert.Nil(t, tx.Fees, "Items[%d] %s", i, tx.ID)
		}
	})
}

func TestTransactionsV2Facade_CreateBatch_CapToBatchCredit(t *testing.T) {
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(capturedV2BatchContractFieldsResponseJSON))
	}))
	defer srv.Close()

	_, err := newTestTransactionsV2Facade(t, srv).CreateBatch(context.Background(), capturedV2OrgID, capturedV2LedgerID,
		[]models.TransactionBatchItemV2{{Action: models.TransactionBatchActionHold, Order: 1, CapToBatchCredit: true, CreateTransactionV2Input: sampleV2Input()}})
	require.NoError(t, err)
	var request struct {
		Transactions []map[string]json.RawMessage `json:"transactions"`
	}
	require.NoError(t, json.Unmarshal(body, &request))
	require.Len(t, request.Transactions, 1)
	assert.JSONEq(t, `true`, string(request.Transactions[0]["capToBatchCredit"]))
}
