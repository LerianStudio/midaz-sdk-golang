// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validV2Leg(alias string) TransactionV2Leg {
	return TransactionV2Leg{
		Alias:          alias,
		OrganizationID: "11111111-1111-1111-1111-111111111111",
		LedgerID:       "22222222-2222-2222-2222-222222222222",
		Amount:         "100",
	}
}

func validV2Input() *CreateTransactionV2Input {
	return &CreateTransactionV2Input{
		Asset:   "USD",
		Amount:  "100",
		Debits:  []TransactionV2Leg{validV2Leg("@src")},
		Credits: []TransactionV2Leg{validV2Leg("@dst")},
	}
}

// TestCreateTransactionV2Input_Validate covers the local refusals, each named by
// the obligation it enforces on the server side.
func TestCreateTransactionV2Input_Validate(t *testing.T) {
	tests := []struct {
		name      string
		mut       func(*CreateTransactionV2Input)
		wantField string
	}{
		{"valid", func(*CreateTransactionV2Input) {}, ""},
		{"no asset", func(in *CreateTransactionV2Input) { in.Asset = "" }, "asset"},
		{"no amount", func(in *CreateTransactionV2Input) { in.Amount = "" }, "amount"},
		{"negative amount", func(in *CreateTransactionV2Input) { in.Amount = "-1" }, "amount"},
		{"zero amount", func(in *CreateTransactionV2Input) { in.Amount = "0" }, "amount"},
		{"no debit side", func(in *CreateTransactionV2Input) { in.Debits = nil }, "debits"},
		{"no credit side", func(in *CreateTransactionV2Input) { in.Credits = nil }, "credits"},
		{
			"leg with no alias",
			func(in *CreateTransactionV2Input) { in.Debits[0].Alias = "" },
			"debits[0]",
		},
		{
			"leg with no scope",
			func(in *CreateTransactionV2Input) { in.Credits[0].LedgerID = "" },
			"credits[0]",
		},
		{
			"leg with both amount and share",
			func(in *CreateTransactionV2Input) { in.Debits[0].Share = &TransactionV2Share{Percentage: 50} },
			"debits[0]",
		},
		{
			"leg with neither amount nor share",
			func(in *CreateTransactionV2Input) { in.Debits[0].Amount = "" },
			"debits[0]",
		},
		{
			"share percentage of zero moves nothing",
			func(in *CreateTransactionV2Input) {
				in.Debits[0].Amount = ""
				in.Debits[0].Share = &TransactionV2Share{Percentage: 0}
			},
			"debits[0]",
		},
		{
			"share percentage above 100",
			func(in *CreateTransactionV2Input) {
				in.Debits[0].Amount = ""
				in.Debits[0].Share = &TransactionV2Share{Percentage: 101}
			},
			"debits[0]",
		},
		{
			// Zero on the narrowing factor means "do not narrow", which is the
			// only reading that lets the field be omitted at all.
			"share with a zero narrowing factor is valid",
			func(in *CreateTransactionV2Input) {
				in.Debits[0].Amount = ""
				in.Debits[0].Share = &TransactionV2Share{Percentage: 60, PercentageOfPercentage: 0}
			},
			"",
		},
		{
			"more than 500 legs on one side",
			func(in *CreateTransactionV2Input) {
				legs := make([]TransactionV2Leg, 501)
				for i := range legs {
					legs[i] = validV2Leg("@src")
				}

				in.Debits = legs
			},
			"debits",
		},
		{
			"nested metadata",
			func(in *CreateTransactionV2Input) {
				in.Metadata = map[string]any{"nested": map[string]any{"a": 1}}
			},
			"metadata",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := validV2Input()
			tt.mut(input)

			err := input.Validate()

			if tt.wantField == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}

				return
			}

			if err == nil {
				t.Fatalf("Validate() = nil, want a failure naming %q", tt.wantField)
			}

			if !strings.Contains(err.Error(), tt.wantField) {
				t.Fatalf("Validate() = %v, want it to name %q", err, tt.wantField)
			}
		})
	}
}

// TestCreateTransactionV2Input_WireShape pins the request body the four /v2
// create actions send.
//
// The two things that matter: the idempotency key must NOT be in the body (it is
// a header, and a body field would both leak it into the idempotency hash source
// and fail the server's strict decode), and both leg arrays must always be
// present because the server treats an absent side as a missing field.
func TestCreateTransactionV2Input_WireShape(t *testing.T) {
	input := validV2Input()
	input.IdempotencyKey = "must-not-travel-in-the-body"
	input.Description = "payout"

	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	for _, absent := range []string{"idempotencyKey", "IdempotencyKey"} {
		if _, ok := wire[absent]; ok {
			t.Fatalf("%q must not appear in the body: it is the X-Idempotency header", absent)
		}
	}

	if strings.Contains(string(raw), "must-not-travel") {
		t.Fatalf("the idempotency key leaked into the body: %s", raw)
	}

	for _, required := range []string{"asset", "amount", "debits", "credits"} {
		if _, ok := wire[required]; !ok {
			t.Fatalf("%q missing from the body: the server requires it: %s", required, raw)
		}
	}

	// A share leg must omit "amount" entirely rather than send "": the server
	// refuses a leg carrying both value expressions.
	shareInput := validV2Input()
	shareInput.Debits[0].Amount = ""
	shareInput.Debits[0].Share = &TransactionV2Share{Percentage: 100}

	raw, err = json.Marshal(shareInput)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var shareWire struct {
		Debits []map[string]any `json:"debits"`
	}

	if err := json.Unmarshal(raw, &shareWire); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	if _, ok := shareWire.Debits[0]["amount"]; ok {
		t.Fatalf("a share leg must not send an amount key at all: %s", raw)
	}
}

// TestTransactionV2_DropsAndKeepsTheRightFields pins the /v1 ↔ /v2 response
// divergence at the type level.
//
// This is the reason TransactionV2 is a separate type rather than an alias. A
// field /v2 does not serve would decode to its zero value forever and read as
// "empty" rather than "not served" — and route or chartOfAccountsGroupName
// coming back empty on every transaction is the kind of thing a reconciliation
// pipeline notices months later.
func TestTransactionV2_DropsAndKeepsTheRightFields(t *testing.T) {
	tests := []struct {
		typ     reflect.Type
		name    string
		absent  []string
		absentW string
		present []string
	}{
		{
			typ:     reflect.TypeOf(TransactionV2{}),
			name:    "TransactionV2",
			absent:  []string{"ChartOfAccountsGroupName", "Route", "Source", "Destination", "Template", "ExternalID", "Pending"},
			absentW: "/v2 does not serve this field; carrying it would decode as an empty value forever",
			present: []string{"FeesSkipped", "TracerSkipped", "Debit", "Credit", "Fees"},
		},
		{
			typ:     reflect.TypeOf(OperationV2{}),
			name:    "OperationV2",
			absent:  []string{"ChartOfAccounts", "Route"},
			absentW: "/v2 dropped this from the nested operation shape",
			present: []string{"RouteID", "RouteCode", "RouteDescription", "BalanceAfter"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, name := range tt.absent {
				if _, ok := tt.typ.FieldByName(name); ok {
					t.Errorf("%s must not carry %s: %s", tt.name, name, tt.absentW)
				}
			}

			for _, name := range tt.present {
				if _, ok := tt.typ.FieldByName(name); !ok {
					t.Errorf("%s is missing %s, which /v2 does serve", tt.name, name)
				}
			}
		})
	}
}

// TestUpdateTransactionV2Input_Validate pins that an empty patch is refused. A
// PATCH that changes nothing still costs a round trip and an audit entry, and it
// is far more often a caller bug than an intention.
func TestUpdateTransactionV2Input_Validate(t *testing.T) {
	if err := (&UpdateTransactionV2Input{}).Validate(); err == nil {
		t.Fatal("an empty patch must be refused")
	}

	if err := (&UpdateTransactionV2Input{Description: "corrected"}).Validate(); err != nil {
		t.Fatalf("a description-only patch must be accepted, got %v", err)
	}

	if err := (&UpdateTransactionV2Input{Metadata: map[string]any{"ref": "abc"}}).Validate(); err != nil {
		t.Fatalf("a metadata-only patch must be accepted, got %v", err)
	}

	if err := (&UpdateTransactionV2Input{Metadata: map[string]any{"n": map[string]any{"a": 1}}}).Validate(); err == nil {
		t.Fatal("nested metadata must be refused")
	}
}

// TestCreateTransactionV2Input_ContractFieldsJSON pins the exact body the new
// optional create fields produce, and that an input which leaves them empty
// sends none of their keys. The values travel exactly as the caller typed them:
// the SDK checks the normalized form of scheme and subType but never rewrites
// them, so " pix " leaves as " pix ".
func TestCreateTransactionV2Input_ContractFieldsJSON(t *testing.T) {
	const (
		debitLeg  = `{"alias":"@src","organizationId":"11111111-1111-1111-1111-111111111111","ledgerId":"22222222-2222-2222-2222-222222222222","amount":"100"}`
		creditLeg = `{"alias":"@dst","organizationId":"11111111-1111-1111-1111-111111111111","ledgerId":"22222222-2222-2222-2222-222222222222","amount":"100"}`
		legsJSON  = `"debits":[` + debitLeg + `],"credits":[` + creditLeg + `]`
		routeUUID = "01a22d59-360f-7101-a5ab-f40526959073"
	)

	tests := []struct {
		name string
		mut  func(*CreateTransactionV2Input)
		want string
	}{
		{
			name: "scheme-e-subtype-enviados",
			mut: func(in *CreateTransactionV2Input) {
				in.Scheme = " pix "
				in.SubType = " Instant "
			},
			want: `{"asset":"USD","amount":"100",` + legsJSON + `,"scheme":" pix ","subType":" Instant "}`,
		},
		{
			name: "aliases-de-rota-enviados",
			mut: func(in *CreateTransactionV2Input) {
				in.RouteAlias = "pix-in"
				in.OperationRouteAlias = "src"
				in.Credits[0].OperationRouteAlias = "dst"
			},
			want: `{"asset":"USD","amount":"100","debits":[` + debitLeg + `],"credits":[` +
				`{"alias":"@dst","organizationId":"11111111-1111-1111-1111-111111111111","ledgerId":"22222222-2222-2222-2222-222222222222","amount":"100","operationRouteAlias":"dst"}` +
				`],"routeAlias":"pix-in","operationRouteAlias":"src"}`,
		},
		{
			name: "metadata-de-perna-enviada",
			mut: func(in *CreateTransactionV2Input) {
				in.Debits[0].Metadata = map[string]any{"perna": "debito"}
			},
			want: `{"asset":"USD","amount":"100","debits":[` +
				`{"alias":"@src","organizationId":"11111111-1111-1111-1111-111111111111","ledgerId":"22222222-2222-2222-2222-222222222222","amount":"100","metadata":{"perna":"debito"}}` +
				`],"credits":[` + creditLeg + `]}`,
		},
		{
			name: "excecao-de-bloqueio-enviada",
			mut: func(in *CreateTransactionV2Input) {
				in.AccountBlockExceptionID = routeUUID
			},
			want: `{"asset":"USD","amount":"100",` + legsJSON + `,"accountBlockExceptionId":"` + routeUUID + `"}`,
		},
		{
			name: "classificacao-ausente-omitida",
			mut:  func(*CreateTransactionV2Input) {},
			want: `{"asset":"USD","amount":"100",` + legsJSON + `}`,
		},
		{
			name: "aliases-ausentes-omitidos",
			mut: func(in *CreateTransactionV2Input) {
				in.RouteID = routeUUID
				in.OperationRouteID = routeUUID
			},
			want: `{"asset":"USD","amount":"100",` + legsJSON + `,"routeId":"` + routeUUID + `","operationRouteId":"` + routeUUID + `"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := validV2Input()
			tt.mut(input)

			raw, err := json.Marshal(input)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}

			if string(raw) != tt.want {
				t.Fatalf("body =\n%s\nwant\n%s", raw, tt.want)
			}
		})
	}
}

// crossLedgerDirectGroupJSON is the 201 the Midaz ledger served to a direct create
// whose debit and credit legs named two ledgers of one organization. It is kept
// byte for byte, the fee lists, order and the per-transaction groupId included,
// so the decode is pinned against what the server really sends.
const crossLedgerDirectGroupJSON = `{"groupId":"01a2193f-9540-799f-8c22-3a988eef1aff","transactions":[{"id":"01a2193f-9542-7ebb-94b2-4193580ca9c3","groupId":"01a2193f-9540-799f-8c22-3a988eef1aff","description":"probe 9271","status":{"code":"CREATED","description":"CREATED"},"amount":"10","assetCode":"BRL","debit":["@alice"],"credit":["@external/BRL"],"ledgerId":"01a2193f-4d0c-7ba5-bb53-42d79cf1701d","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","feesSkipped":false,"tracerSkipped":false,"createdAt":"2026-11-26T19:05:27.107013548Z","updatedAt":"2026-11-26T19:05:27.107013686Z","deletedAt":null,"operations":[{"id":"01a2193f-9566-7c10-b8d5-3db52aeecc29","transactionId":"01a2193f-9542-7ebb-94b2-4193580ca9c3","description":"probe 9271","type":"DEBIT","assetCode":"BRL","amount":{"value":"10"},"balance":{"available":"100","onHold":"0","version":1,"overdraftUsed":"0"},"balanceAfter":{"available":"90","onHold":"0","version":2,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a2193f-6e84-70ee-92e6-fe2ec819a38b","accountAlias":"@alice","balanceKey":"default","balanceId":"01a2193f-6e93-79a1-a512-80e5f0d1d841","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","ledgerId":"01a2193f-4d0c-7ba5-bb53-42d79cf1701d","balanceAffected":true,"direction":"debit","createdAt":"2026-11-26T19:05:27.107013548Z","updatedAt":"2026-11-26T19:05:27.107013839Z","deletedAt":null,"metadata":null},{"id":"01a2193f-9566-7c13-aa31-dcd5afed82a8","transactionId":"01a2193f-9542-7ebb-94b2-4193580ca9c3","description":"probe 9271","type":"CREDIT","assetCode":"BRL","amount":{"value":"10"},"balance":{"available":"100","onHold":"0","version":1,"overdraftUsed":"0"},"balanceAfter":{"available":"90","onHold":"0","version":2,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a2193f-6e34-7a8c-9235-fc2988f68047","accountAlias":"@external/BRL","balanceKey":"default","balanceId":"01a2193f-6e4a-73e4-b01b-768e60623f63","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","ledgerId":"01a2193f-4d0c-7ba5-bb53-42d79cf1701d","balanceAffected":true,"direction":"credit","createdAt":"2026-11-26T19:05:27.107013548Z","updatedAt":"2026-11-26T19:05:27.107013839Z","deletedAt":null,"metadata":null}],"order":1,"fees":{"transactionId":"01a2193f-9542-7ebb-94b2-4193580ca9c3","recorded":false,"available":true,"items":[]}},{"id":"01a2193f-9543-703d-8df0-70a1341b5fab","groupId":"01a2193f-9540-799f-8c22-3a988eef1aff","description":"probe 9271","status":{"code":"CREATED","description":"CREATED"},"amount":"10","assetCode":"BRL","debit":["@external/BRL"],"credit":["@bob"],"ledgerId":"01a2193f-4d26-721b-b604-464fa60c7e43","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","feesSkipped":false,"tracerSkipped":false,"createdAt":"2026-11-26T19:05:27.107066874Z","updatedAt":"2026-11-26T19:05:27.107066968Z","deletedAt":null,"operations":[{"id":"01a2193f-9566-7c2a-8a84-caba3300971f","transactionId":"01a2193f-9543-703d-8df0-70a1341b5fab","description":"probe 9271","type":"DEBIT","assetCode":"BRL","amount":{"value":"10"},"balance":{"available":"0","onHold":"0","version":0,"overdraftUsed":"0"},"balanceAfter":{"available":"10","onHold":"0","version":1,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a2193f-6e67-7d00-896e-5f34df0b065b","accountAlias":"@external/BRL","balanceKey":"default","balanceId":"01a2193f-6e6b-7e0e-9a77-f732a31ae9bb","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","ledgerId":"01a2193f-4d26-721b-b604-464fa60c7e43","balanceAffected":true,"direction":"debit","createdAt":"2026-11-26T19:05:27.107066874Z","updatedAt":"2026-11-26T19:05:27.107067063Z","deletedAt":null,"metadata":null},{"id":"01a2193f-9566-7c2e-a923-01a83bd89040","transactionId":"01a2193f-9543-703d-8df0-70a1341b5fab","description":"probe 9271","type":"CREDIT","assetCode":"BRL","amount":{"value":"10"},"balance":{"available":"0","onHold":"0","version":0,"overdraftUsed":"0"},"balanceAfter":{"available":"10","onHold":"0","version":1,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a2193f-6eab-7b0e-9920-f573ee27b927","accountAlias":"@bob","balanceKey":"default","balanceId":"01a2193f-6eb6-7226-8565-513257b19816","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","ledgerId":"01a2193f-4d26-721b-b604-464fa60c7e43","balanceAffected":true,"direction":"credit","createdAt":"2026-11-26T19:05:27.107066874Z","updatedAt":"2026-11-26T19:05:27.107067063Z","deletedAt":null,"metadata":null}],"order":2,"fees":{"transactionId":"01a2193f-9543-703d-8df0-70a1341b5fab","recorded":false,"available":true,"items":[]}}]}`

// crossLedgerHoldGroupJSON is the 201 the same server served to a hold create
// with the same two ledgers: one PENDING transaction, the part the hold reserved.
const crossLedgerHoldGroupJSON = `{"groupId":"01a2193f-95db-7225-ae05-ec34be8f8cec","transactions":[{"id":"01a2193f-95e3-7bd4-8e69-bfd96d929c35","groupId":"01a2193f-95db-7225-ae05-ec34be8f8cec","description":"probe 9271","status":{"code":"PENDING","description":"PENDING"},"amount":"7","assetCode":"BRL","debit":["@alice"],"credit":["@external/BRL"],"ledgerId":"01a2193f-4d0c-7ba5-bb53-42d79cf1701d","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","feesSkipped":false,"tracerSkipped":false,"createdAt":"2026-11-26T19:05:27.267881135Z","updatedAt":"2026-11-26T19:05:27.267881568Z","deletedAt":null,"operations":[{"id":"01a2193f-95ec-781c-aed3-4763b49c91c5","transactionId":"01a2193f-95e3-7bd4-8e69-bfd96d929c35","description":"probe 9271","type":"ON_HOLD","assetCode":"BRL","amount":{"value":"7"},"balance":{"available":"90","onHold":"0","version":2,"overdraftUsed":"0"},"balanceAfter":{"available":"83","onHold":"7","version":3,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a2193f-6e84-70ee-92e6-fe2ec819a38b","accountAlias":"@alice","balanceKey":"default","balanceId":"01a2193f-6e93-79a1-a512-80e5f0d1d841","organizationId":"01a2193f-4ce6-753d-8673-2712abdbfe5b","ledgerId":"01a2193f-4d0c-7ba5-bb53-42d79cf1701d","balanceAffected":true,"direction":"debit","createdAt":"2026-11-26T19:05:27.267881135Z","updatedAt":"2026-11-26T19:05:27.267881928Z","deletedAt":null,"metadata":null}],"order":1,"fees":{"transactionId":"01a2193f-95e3-7bd4-8e69-bfd96d929c35","recorded":false,"available":true,"items":[]}}]}`

// TestCrossLedgerTransactionGroupV2_DecodesServedGroups pins the decode of the
// two cross-ledger group shapes the server serves: a direct group with one
// CREATED transaction per ledger, and a hold group with only the PENDING part.
// Every expectation is read off the served JSON, so a field that stops decoding
// fails here instead of surfacing as an empty value in a caller.
//
// It also covers grupo-ordem-lida and grupo-id-nos-membros: each transaction
// carries the order it was served with and the same groupId as the envelope,
// whose GroupID stays as before.
func TestCrossLedgerTransactionGroupV2_DecodesServedGroups(t *testing.T) {
	const (
		ledgerA = "01a2193f-4d0c-7ba5-bb53-42d79cf1701d"
		ledgerB = "01a2193f-4d26-721b-b604-464fa60c7e43"
	)

	tests := []struct {
		name    string
		body    string
		groupID string
		want    []servedTransaction
	}{
		{
			name:    "direct group",
			body:    crossLedgerDirectGroupJSON,
			groupID: "01a2193f-9540-799f-8c22-3a988eef1aff",
			want: []servedTransaction{
				{id: "01a2193f-9542-7ebb-94b2-4193580ca9c3", ledgerID: ledgerA, status: "CREATED", order: 1},
				{id: "01a2193f-9543-703d-8df0-70a1341b5fab", ledgerID: ledgerB, status: "CREATED", order: 2},
			},
		},
		{
			name:    "hold group",
			body:    crossLedgerHoldGroupJSON,
			groupID: "01a2193f-95db-7225-ae05-ec34be8f8cec",
			want: []servedTransaction{
				{id: "01a2193f-95e3-7bd4-8e69-bfd96d929c35", ledgerID: ledgerA, status: "PENDING", order: 1},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var group CrossLedgerTransactionGroupV2
			if err := json.Unmarshal([]byte(tt.body), &group); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}

			if group.GroupID != tt.groupID {
				t.Fatalf("GroupID = %q, want %q", group.GroupID, tt.groupID)
			}

			if len(group.Transactions) != len(tt.want) {
				t.Fatalf("len(Transactions) = %d, want %d", len(group.Transactions), len(tt.want))
			}

			for i, want := range tt.want {
				checkServedTransaction(t, i, group.Transactions[i], want, tt.groupID)
			}
		})
	}
}

// servedTransaction is what one transaction of a served group must decode to.
type servedTransaction struct {
	id       string
	ledgerID string
	status   string
	order    int
}

// checkServedTransaction reports every field of the transaction at index i
// that differs from the served one, groupID being the envelope's group.
func checkServedTransaction(t *testing.T, i int, got TransactionV2, want servedTransaction, groupID string) {
	t.Helper()

	if got.ID != want.id {
		t.Errorf("Transactions[%d].ID = %q, want %q (served order)", i, got.ID, want.id)
	}

	if got.LedgerID != want.ledgerID {
		t.Errorf("Transactions[%d].LedgerID = %q, want %q", i, got.LedgerID, want.ledgerID)
	}

	if got.Status.Code != want.status {
		t.Errorf("Transactions[%d].Status.Code = %q, want %q", i, got.Status.Code, want.status)
	}

	if got.Order != want.order {
		t.Errorf("Transactions[%d].Order = %d, want %d", i, got.Order, want.order)
	}

	if got.GroupID != groupID {
		t.Errorf("Transactions[%d].GroupID = %q, want the envelope's %q", i, got.GroupID, groupID)
	}
}

// Responses a Midaz ledger served on 2026-11-30 (auth off, creator recording
// off), compacted to one line and otherwise kept byte for byte, fee lists
// included, so the decode is pinned against what the server sends.
const (
	// capturedV2DirectWithClassificationJSON answered a direct create that sent
	// scheme " pix ", subType " Instant " and metadata on both legs.
	capturedV2DirectWithClassificationJSON = `{"id":"01a22d8c-33ec-7828-9b9b-85b4684bd764","description":"captura 11067","status":{"code":"CREATED","description":"CREATED"},"amount":"1","assetCode":"BRL","debit":["@external/BRL"],"credit":["@alice-11067"],"ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","feesSkipped":false,"tracerSkipped":false,"scheme":"PIX","subType":"instant","createdAt":"2026-11-30T17:41:32.780535073Z","updatedAt":"2026-11-30T17:41:32.799211966Z","deletedAt":null,"operations":[{"id":"01a22d8c-3405-70c6-b16f-43af1212ae85","transactionId":"01a22d8c-33ec-7828-9b9b-85b4684bd764","description":"captura 11067","type":"DEBIT","assetCode":"BRL","amount":{"value":"1"},"balance":{"available":"7","onHold":"0","version":9,"overdraftUsed":"0"},"balanceAfter":{"available":"8","onHold":"0","version":10,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a22d59-39c3-7147-9ff1-0e06f5e97839","accountAlias":"@external/BRL","balanceKey":"default","balanceId":"01a22d59-3b8f-791e-af57-ad05aac311b3","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","balanceAffected":true,"direction":"debit","createdAt":"2026-11-30T17:41:32.780535073Z","updatedAt":"2026-11-30T17:41:32.799212081Z","deletedAt":null,"metadata":{"perna":"debito"}},{"id":"01a22d8c-3405-70ca-b3cf-74ce67cc91bb","transactionId":"01a22d8c-33ec-7828-9b9b-85b4684bd764","description":"captura 11067","type":"CREDIT","assetCode":"BRL","amount":{"value":"1"},"balance":{"available":"7","onHold":"0","version":9,"overdraftUsed":"0"},"balanceAfter":{"available":"8","onHold":"0","version":10,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a22d59-3c22-799d-be08-0dbb3cfb2bac","accountAlias":"@alice-11067","balanceKey":"default","balanceId":"01a22d59-3d13-7406-9bd2-382f676f616a","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","balanceAffected":true,"direction":"credit","createdAt":"2026-11-30T17:41:32.780535073Z","updatedAt":"2026-11-30T17:41:32.799212081Z","deletedAt":null,"metadata":{"perna":"credito"}}],"fees":{"transactionId":"01a22d8c-33ec-7828-9b9b-85b4684bd764","recorded":false,"available":true,"items":[]}}`

	// capturedV2DirectBlankClassificationJSON answered a direct create that sent
	// scheme and subType as only spaces, which the server treats as absent.
	capturedV2DirectBlankClassificationJSON = `{"id":"01a22d8c-3465-7137-857d-1735e457a978","description":"","status":{"code":"CREATED","description":"CREATED"},"amount":"1","assetCode":"BRL","debit":["@external/BRL"],"credit":["@alice-11067"],"ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","feesSkipped":false,"tracerSkipped":false,"createdAt":"2026-11-30T17:41:32.901080805Z","updatedAt":"2026-11-30T17:41:32.907576909Z","deletedAt":null,"operations":[{"id":"01a22d8c-346f-7041-8248-3528e529f6c1","transactionId":"01a22d8c-3465-7137-857d-1735e457a978","description":"","type":"DEBIT","assetCode":"BRL","amount":{"value":"1"},"balance":{"available":"8","onHold":"0","version":10,"overdraftUsed":"0"},"balanceAfter":{"available":"9","onHold":"0","version":11,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a22d59-39c3-7147-9ff1-0e06f5e97839","accountAlias":"@external/BRL","balanceKey":"default","balanceId":"01a22d59-3b8f-791e-af57-ad05aac311b3","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","balanceAffected":true,"direction":"debit","createdAt":"2026-11-30T17:41:32.901080805Z","updatedAt":"2026-11-30T17:41:32.907577019Z","deletedAt":null,"metadata":null},{"id":"01a22d8c-346f-7043-8ea5-a34539831ca6","transactionId":"01a22d8c-3465-7137-857d-1735e457a978","description":"","type":"CREDIT","assetCode":"BRL","amount":{"value":"1"},"balance":{"available":"8","onHold":"0","version":10,"overdraftUsed":"0"},"balanceAfter":{"available":"9","onHold":"0","version":11,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a22d59-3c22-799d-be08-0dbb3cfb2bac","accountAlias":"@alice-11067","balanceKey":"default","balanceId":"01a22d59-3d13-7406-9bd2-382f676f616a","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","balanceAffected":true,"direction":"credit","createdAt":"2026-11-30T17:41:32.901080805Z","updatedAt":"2026-11-30T17:41:32.907577019Z","deletedAt":null,"metadata":null}],"fees":{"transactionId":"01a22d8c-3465-7137-857d-1735e457a978","recorded":false,"available":true,"items":[]}}`

	// capturedV2GetWithClassificationJSON answered the read of the first
	// transaction.
	capturedV2GetWithClassificationJSON = `{"id":"01a22d8c-33ec-7828-9b9b-85b4684bd764","description":"captura 11067","status":{"code":"APPROVED","description":"APPROVED"},"amount":"1","assetCode":"BRL","debit":["@external/BRL"],"credit":["@alice-11067"],"ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","feesSkipped":false,"tracerSkipped":false,"scheme":"PIX","subType":"instant","createdAt":"2026-11-30T17:41:32.780535Z","updatedAt":"2026-11-30T17:41:32.799211Z","deletedAt":null,"operations":[{"id":"01a22d8c-3405-70c6-b16f-43af1212ae85","transactionId":"01a22d8c-33ec-7828-9b9b-85b4684bd764","description":"captura 11067","type":"DEBIT","assetCode":"BRL","amount":{"value":"1"},"balance":{"available":"7","onHold":"0","version":9,"overdraftUsed":"0"},"balanceAfter":{"available":"8","onHold":"0","version":10,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a22d59-39c3-7147-9ff1-0e06f5e97839","accountAlias":"@external/BRL","balanceKey":"default","balanceId":"01a22d59-3b8f-791e-af57-ad05aac311b3","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","balanceAffected":true,"direction":"debit","createdAt":"2026-11-30T17:41:32.780535Z","updatedAt":"2026-11-30T17:41:32.799212Z","deletedAt":null,"metadata":{"perna":"debito"}},{"id":"01a22d8c-3405-70ca-b3cf-74ce67cc91bb","transactionId":"01a22d8c-33ec-7828-9b9b-85b4684bd764","description":"captura 11067","type":"CREDIT","assetCode":"BRL","amount":{"value":"1"},"balance":{"available":"7","onHold":"0","version":9,"overdraftUsed":"0"},"balanceAfter":{"available":"8","onHold":"0","version":10,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a22d59-3c22-799d-be08-0dbb3cfb2bac","accountAlias":"@alice-11067","balanceKey":"default","balanceId":"01a22d59-3d13-7406-9bd2-382f676f616a","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","balanceAffected":true,"direction":"credit","createdAt":"2026-11-30T17:41:32.780535Z","updatedAt":"2026-11-30T17:41:32.799212Z","deletedAt":null,"metadata":{"perna":"credito"}}],"fees":{"transactionId":"01a22d8c-33ec-7828-9b9b-85b4684bd764","recorded":false,"available":true,"items":[]}}`
)

// specV2TransactionWithCreatedByJSON is NOT captured: the ledger the captures
// came from does not record creators, so createdBy was never served. It is
// written from the vendored ledger spec (TransactionV2 response schema and its
// createdBy example).
const specV2TransactionWithCreatedByJSON = `{"id":"01a22d8c-33ec-7828-9b9b-85b4684bd764","amount":"1","assetCode":"BRL","status":{"code":"APPROVED","description":"APPROVED"},"ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","feesSkipped":false,"tracerSkipped":false,"scheme":"PIX","subType":"instant","createdBy":"7f2c1e4a-0b1d-4c8e-9a53-2d6e5f1a9b30","createdAt":"2026-11-30T17:41:32.780535Z","updatedAt":"2026-11-30T17:41:32.799211Z"}`

// decodeTransactionV2 decodes one served transaction body.
func decodeTransactionV2(t *testing.T, body string) TransactionV2 {
	t.Helper()

	var tx TransactionV2
	if err := json.Unmarshal([]byte(body), &tx); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	return tx
}

// TestTransactionV2_DecodesContractFields pins that the classification and the
// creator the server returns survive the decode, and that their absence or a
// null reads as empty.
func TestTransactionV2_DecodesContractFields(t *testing.T) {
	classification := []struct {
		name                       string
		body                       string
		scheme, subType, createdBy string
	}{
		{"leitura-com-classificacao: create response", capturedV2DirectWithClassificationJSON, "PIX", "instant", ""},
		{"leitura-com-classificacao: read response", capturedV2GetWithClassificationJSON, "PIX", "instant", ""},
		{
			"leitura-com-classificacao: createdBy from the spec, not captured", specV2TransactionWithCreatedByJSON,
			"PIX", "instant", "7f2c1e4a-0b1d-4c8e-9a53-2d6e5f1a9b30",
		},
		{"leitura-sem-classificacao: keys absent", capturedV2DirectBlankClassificationJSON, "", "", ""},
		{
			"leitura-sem-classificacao: keys null",
			`{"id":"01a22d8c-3465-7137-857d-1735e457a978","amount":"1","assetCode":"BRL","status":{"code":"CREATED"},"scheme":null,"subType":null,"createdBy":null}`,
			"", "", "",
		},
	}

	for _, tt := range classification {
		t.Run(tt.name, func(t *testing.T) {
			tx := decodeTransactionV2(t, tt.body)

			if tx.Scheme != tt.scheme || tx.SubType != tt.subType || tx.CreatedBy != tt.createdBy {
				t.Fatalf("scheme=%q subType=%q createdBy=%q, want %q %q %q",
					tx.Scheme, tx.SubType, tx.CreatedBy, tt.scheme, tt.subType, tt.createdBy)
			}
		})
	}
}

// TestTransactionV2_DecodesOtherFieldsWithoutClassification pins that a body
// without the classification keys still decodes every other field as before.
func TestTransactionV2_DecodesOtherFieldsWithoutClassification(t *testing.T) {
	t.Run("leitura-sem-classificacao: other fields decode as before", func(t *testing.T) {
		tx := decodeTransactionV2(t, capturedV2DirectBlankClassificationJSON)

		if tx.ID != "01a22d8c-3465-7137-857d-1735e457a978" || tx.Amount != "1" || tx.AssetCode != "BRL" ||
			tx.Status.Code != "CREATED" || tx.LedgerID != "01a22d59-37b3-7c57-bd0a-b53f58033dcf" {
			t.Fatalf("decoded = %+v, want the served id, amount, asset, status and ledger", tx)
		}

		if len(tx.Debit) != 1 || tx.Debit[0] != "@external/BRL" || len(tx.Credit) != 1 || tx.Credit[0] != "@alice-11067" {
			t.Fatalf("debit=%v credit=%v, want the served alias lists", tx.Debit, tx.Credit)
		}

		if len(tx.Operations) != 2 || tx.Operations[0].Metadata != nil || tx.Operations[1].Metadata != nil {
			t.Fatalf("operations = %+v, want two operations with no metadata", tx.Operations)
		}
	})
}

// TestTransactionV2_DecodesOperationMetadata pins that each operation carries
// back the metadata of the leg that produced it.
func TestTransactionV2_DecodesOperationMetadata(t *testing.T) {
	t.Run("metadata-da-operacao-devolvida", func(t *testing.T) {
		tx := decodeTransactionV2(t, capturedV2DirectWithClassificationJSON)

		want := []struct{ direction, perna string }{{"debit", "debito"}, {"credit", "credito"}}

		if len(tx.Operations) != len(want) {
			t.Fatalf("len(Operations) = %d, want %d", len(tx.Operations), len(want))
		}

		for i, w := range want {
			op := tx.Operations[i]
			if op.Direction != w.direction || op.Metadata["perna"] != w.perna {
				t.Errorf("Operations[%d] direction=%q metadata=%v, want %q with perna=%q",
					i, op.Direction, op.Metadata, w.direction, w.perna)
			}
		}
	})
}

// decodeTransactionFees decodes one served fee list body.
func decodeTransactionFees(t *testing.T, body string) TransactionFees {
	t.Helper()

	var fees TransactionFees
	require.NoError(t, json.Unmarshal([]byte(body), &fees))

	return fees
}

// TestTransactionFeeItem pins the decode of each kind of evaluated fee against
// captured lists. The expected items are written by hand from the captures, and
// the comparison is deep: an optional field the server did not send must stay
// nil or empty, never a zero that reads as a value.
func TestTransactionFeeItem(t *testing.T) {
	const (
		accountPlanID = "01a232d4-a06a-774d-89d3-664e1170410b"
		planAccountID = "01a232d4-9dee-79a2-b2bd-67268d98bb3c"
		packageFixed  = "01a232d4-9e3c-717a-a36e-2bfcef9a3174"
		packageFixed2 = "01a232dc-3b3e-78e2-9751-b78cd64856d1"
		packageDeduct = "01a232dc-3b53-7cff-9d76-25c5bb710390"
	)

	tests := []struct {
		name string
		body string
		want TransactionFeeItem
	}{
		{
			name: "tarifa-de-account-plan: unit inside the free quota",
			body: capturedFeesAccountPlanQuota,
			want: TransactionFeeItem{
				FeeKey: "tedEnviada", Label: "TED enviada", Source: TransactionFeeSourceAccountPlan,
				AssetCode: "BRL", Amount: "0", Outcome: TransactionFeeOutcomeQuota,
				AccountID: planAccountID, AccountAlias: "@plano-1796149124", AccountPlanID: accountPlanID,
				AccountPlanVersion: int64Ptr(1), Unit: int64Ptr(1), FreeQuota: int64Ptr(1),
			},
		},
		{
			name: "tarifa-de-account-plan: unit past the free quota",
			body: capturedFeeListAccountPlanCharged,
			want: TransactionFeeItem{
				FeeKey: "tedEnviada", Label: "TED enviada", Source: TransactionFeeSourceAccountPlan,
				AssetCode: "BRL", Amount: "3", Outcome: TransactionFeeOutcomeCharged,
				AccountID: planAccountID, AccountAlias: "@plano-1796149124", AccountPlanID: accountPlanID,
				AccountPlanVersion: int64Ptr(1), Unit: int64Ptr(2), FreeQuota: int64Ptr(1),
			},
		},
		{
			name: "tarifa-de-pacote-sem-campos-de-plano",
			body: capturedFeeListPackageCharged,
			want: TransactionFeeItem{
				FeeKey: "tarifaFixa", Label: "Tarifa fixa", Source: TransactionFeeSourcePackage,
				AssetCode: "BRL", Amount: "2", Outcome: TransactionFeeOutcomeCharged, PackageID: packageFixed,
			},
		},
		{
			name: "tarifa-de-pacote-sem-campos-de-plano: deductible",
			body: capturedFeeListDeductible,
			want: TransactionFeeItem{
				FeeKey: "tarifaDedutivel", Label: "Tarifa dedutivel", Source: TransactionFeeSourcePackage,
				AssetCode: "BRL", Amount: "2", Deductible: true, Outcome: TransactionFeeOutcomeCharged,
				PackageID: packageDeduct,
			},
		},
		{
			name: "tarifa-isenta-com-motivo: all_source_accounts_exempt",
			body: capturedFeesExemptSource,
			want: TransactionFeeItem{
				FeeKey: "tarifaFixa", Label: "Tarifa fixa", Source: TransactionFeeSourcePackage,
				AssetCode: "BRL", Amount: "0", Outcome: TransactionFeeOutcomeExempt,
				Reason: TransactionFeeReasonAllSourceAccountsExempt, PackageID: packageFixed,
			},
		},
		{
			name: "tarifa-isenta-com-motivo: all_destination_accounts_exempt",
			body: capturedFeeListExemptDestination,
			want: TransactionFeeItem{
				FeeKey: "tarifaDedutivel", Label: "Tarifa dedutivel", Source: TransactionFeeSourcePackage,
				AssetCode: "BRL", Amount: "0", Deductible: true, Outcome: TransactionFeeOutcomeExempt,
				Reason: TransactionFeeReasonAllDestinationAccountsExempt, PackageID: packageDeduct,
			},
		},
		{
			name: "tarifa-isenta-com-motivo: all_accounts_exempt",
			body: capturedFeeListExemptAll,
			want: TransactionFeeItem{
				FeeKey: "tarifaTodos", Label: "Tarifa todos", Source: TransactionFeeSourcePackage,
				AssetCode: "BRL", Amount: "0", Outcome: TransactionFeeOutcomeExempt,
				Reason: TransactionFeeReasonAllAccountsExempt, PackageID: "01a232dc-3b6c-74bd-9d12-1ad074e45145",
			},
		},
		{
			name: "tarifa-isenta-com-motivo: cross_ledger_bridge",
			body: capturedFeesCrossLedgerBridge,
			want: TransactionFeeItem{
				FeeKey: "tarifaFixa", Label: "Tarifa fixa B", Source: TransactionFeeSourcePackage,
				AssetCode: "BRL", Amount: "0", Outcome: TransactionFeeOutcomeExempt,
				Reason: TransactionFeeReasonCrossLedgerBridge, PackageID: "01a232d4-a1a8-79f6-b668-611e4b2f8e3c",
			},
		},
		{
			name: "tarifa-isenta-com-motivo: zero_fee_amount",
			body: capturedFeeListZeroAmount,
			want: TransactionFeeItem{
				FeeKey: "tarifaZero", Label: "Tarifa zero", Source: TransactionFeeSourcePackage,
				AssetCode: "BRL", Amount: "0", Outcome: TransactionFeeOutcomeExempt,
				Reason: TransactionFeeReasonZeroFeeAmount, PackageID: "01a232dc-52d3-7c23-964c-4f1fa066537b",
			},
		},
		{
			name: "tarifa-isenta-com-motivo: external_source_pays_no_fees",
			body: `{"recorded":true,"available":true,"items":[{"outcome":"exempt","reason":"external_source_pays_no_fees"}]}`,
			want: TransactionFeeItem{
				Outcome: TransactionFeeOutcomeExempt, Reason: TransactionFeeReasonExternalSourcePaysNoFees,
			},
		},
		{
			name: "tarifa-adiavel-com-divida",
			body: capturedFeeListDeferredDebt,
			want: TransactionFeeItem{
				FeeKey: "tarifaAdiavel", Label: "Tarifa adiavel", Source: TransactionFeeSourcePackage,
				AssetCode: "BRL", Amount: "5", Outcome: TransactionFeeOutcomeCharged,
				PackageID: "01a232d4-a108-749f-b6ab-fd6fc5c82c01", Collected: "1", Deferred: "4",
				FeeDebtIDs: []string{"01a232d4-a11b-71c7-af04-7a1e18d858f3:from:1:debit"},
			},
		},
		{
			name: "tarifa-adiavel-com-divida: fee funded in full",
			body: capturedFeeListDeferredPaid,
			want: TransactionFeeItem{
				FeeKey: "tarifaAdiavel", Label: "Tarifa adiavel", Source: TransactionFeeSourcePackage,
				AssetCode: "BRL", Amount: "5", Outcome: TransactionFeeOutcomeCharged,
				PackageID: "01a232dc-3b86-7b11-b9da-3162616cc984", Collected: "5", Deferred: "0",
				FeeDebtIDs: []string{},
			},
		},
		{
			name: "outcome released: canceled hold",
			body: capturedFeeListReleased,
			want: TransactionFeeItem{
				FeeKey: "tarifaFixa", Label: "Tarifa fixa", Source: TransactionFeeSourcePackage,
				AssetCode: "BRL", Amount: "2", Outcome: TransactionFeeOutcomeReleased, PackageID: packageFixed2,
			},
		},
		{
			name: "outcome reversed: reversal transaction",
			body: capturedFeeListReversed,
			want: TransactionFeeItem{
				FeeKey: "tarifaFixa", Label: "Tarifa fixa", Source: TransactionFeeSourcePackage,
				AssetCode: "BRL", Amount: "2", Outcome: TransactionFeeOutcomeReversed, PackageID: packageFixed2,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fees := decodeTransactionFees(t, tt.body)

			require.Len(t, fees.Items, 1)
			require.Equal(t, tt.want, fees.Items[0])
		})
	}

	t.Run("feeDebtIds absent is nil, served [] is empty and not nil", func(t *testing.T) {
		absent := decodeTransactionFees(t, capturedFeeListPackageCharged).Items[0]
		assert.Nil(t, absent.FeeDebtIDs, "key not served")

		funded := decodeTransactionFees(t, capturedFeeListDeferredPaid).Items[0]
		require.NotNil(t, funded.FeeDebtIDs, "served as []")
		assert.Empty(t, funded.FeeDebtIDs)
	})

	t.Run("feeDebtIds nil and empty are both omitted on encode", func(t *testing.T) {
		for name, ids := range map[string][]string{"nil": nil, "empty": {}} {
			raw, err := json.Marshal(TransactionFeeItem{FeeKey: "tarifaAdiavel", FeeDebtIDs: ids})
			require.NoError(t, err, name)
			assert.NotContains(t, string(raw), `"feeDebtIds"`, name)
		}
	})
}

// TestTransactionFeeItem_UnknownEnum pins resultado-desconhecido-e-aceito: an
// outcome, reason or source the SDK does not know decodes as its raw string.
// The item is written by hand, not captured: the server sends only the values
// of its contract.
func TestTransactionFeeItem_UnknownEnum(t *testing.T) {
	t.Run("resultado-desconhecido-e-aceito", func(t *testing.T) {
		const handWritten = `{"transactionId":"01a232d4-9f5a-7569-b5b5-f03a162486d5","recorded":true,"available":true,` +
			`"items":[{"feeKey":"tarifaFixa","label":"Tarifa fixa","source":"partner_plan","assetCode":"BRL",` +
			`"amount":"0","deductible":false,"outcome":"waived_later","reason":"holiday_exempt"}]}`

		fees := decodeTransactionFees(t, handWritten)

		require.Len(t, fees.Items, 1)
		assert.Equal(t, TransactionFeeOutcome("waived_later"), fees.Items[0].Outcome)
		assert.Equal(t, TransactionFeeReason("holiday_exempt"), fees.Items[0].Reason)
		assert.Equal(t, TransactionFeeSource("partner_plan"), fees.Items[0].Source)
	})
}

// TestTransactionV2_Fees pins the decode of the fee list carried by a /v2
// transaction in each state the server serves, and its absence.
func TestTransactionV2_Fees(t *testing.T) {
	const chargedID = "01a232d4-9f5a-7569-b5b5-f03a162486d5"

	charged := TransactionFeeItem{
		FeeKey: "tarifaFixa", Label: "Tarifa fixa", Source: TransactionFeeSourcePackage,
		AssetCode: "BRL", Amount: "2", Outcome: TransactionFeeOutcomeCharged,
		PackageID: "01a232d4-9e3c-717a-a36e-2bfcef9a3174",
	}

	tests := []struct {
		name string
		body string
		want *TransactionFees
	}{
		{
			name: "criacao-direta-com-tarifa-cobrada: list recorded",
			body: capturedV2DirectWithFeeListJSON,
			want: &TransactionFees{
				TransactionID: chargedID, Recorded: true, Available: true,
				Items: []TransactionFeeItem{charged},
			},
		},
		{
			name: "lista-nao-gravada",
			body: capturedV2DirectFeeListNotRecordedJSON,
			want: &TransactionFees{
				TransactionID: "01a232d4-6704-723e-b624-60df425a6d19", Recorded: false, Available: true,
				Items: []TransactionFeeItem{},
			},
		},
		{
			name: "lista-indisponivel (FORCED fixture)",
			body: forcedV2GetFeeListUnavailableJSON,
			want: &TransactionFees{
				TransactionID: chargedID, Recorded: false, Available: false,
				Items: []TransactionFeeItem{},
			},
		},
		{
			name: "lista-vazia-nao-e-nula",
			body: capturedV2CreditEmptyFeeListJSON,
			want: &TransactionFees{
				TransactionID: "01a232d4-9e4d-71f8-86ac-f730b71927bc", Recorded: false, Available: true,
				Items: []TransactionFeeItem{},
			},
		},
		{
			name: "servidor-sem-o-campo",
			body: capturedV2GetWithoutFeesJSON,
			want: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tx := decodeTransactionV2(t, tt.body)

			require.Equal(t, tt.want, tx.Fees)
		})
	}
}

// TestTransactionV2_FeesListBody pins the decode of a fee list served on its
// own, as the dedicated read answers it with 200. A list the ledger cannot read
// is not a 200 body on that route: it answers 503 (0567).
func TestTransactionV2_FeesListBody(t *testing.T) {
	tests := []struct {
		name string
		body string
		want TransactionFees
	}{
		{
			name: "leitura-dedicada-devolve-a-lista",
			body: capturedFeeListPackageCharged,
			want: TransactionFees{
				TransactionID: "01a232d4-9f5a-7569-b5b5-f03a162486d5", Recorded: true, Available: true,
				Items: []TransactionFeeItem{{
					FeeKey: "tarifaFixa", Label: "Tarifa fixa", Source: TransactionFeeSourcePackage,
					AssetCode: "BRL", Amount: "2", Outcome: TransactionFeeOutcomeCharged,
					PackageID: "01a232d4-9e3c-717a-a36e-2bfcef9a3174",
				}},
			},
		},
		{
			name: "lista-nao-gravada",
			body: capturedFeeListNotRecorded,
			want: TransactionFees{
				TransactionID: "01a232d4-6704-723e-b624-60df425a6d19", Recorded: false, Available: true,
				Items: []TransactionFeeItem{},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, decodeTransactionFees(t, tt.body))
		})
	}
}

// TestTransactionV2_FeesSerialization pins that a transaction without the list
// serializes as before, with no fees key, and that one with the list emits it
// back as served.
func TestTransactionV2_FeesSerialization(t *testing.T) {
	t.Run("nil Fees omits the key", func(t *testing.T) {
		for name, tx := range map[string]TransactionV2{
			"zero value":            {},
			"read without the list": decodeTransactionV2(t, capturedV2GetWithoutFeesJSON),
		} {
			raw, err := json.Marshal(tx)
			require.NoError(t, err, name)

			var wire map[string]any
			require.NoError(t, json.Unmarshal(raw, &wire), name)
			assert.NotContains(t, wire, "fees", name)
		}
	})

	t.Run("served list is emitted back", func(t *testing.T) {
		raw, err := json.Marshal(decodeTransactionV2(t, capturedV2DirectWithFeeListJSON))
		require.NoError(t, err)

		var wire struct {
			Fees json.RawMessage `json:"fees"`
		}
		require.NoError(t, json.Unmarshal(raw, &wire))
		require.JSONEq(t, capturedFeeListPackageCharged, string(wire.Fees))
	})
}

// TestTransactionV2_FeesKeepExistingFields pins campos-existentes-inalterados:
// a transaction served with the list still decodes every field the SDK already
// read, feesSkipped and the fee metadata keys included.
func TestTransactionV2_FeesKeepExistingFields(t *testing.T) {
	t.Run("campos-existentes-inalterados", func(t *testing.T) {
		tx := decodeTransactionV2(t, capturedV2DirectWithFeeListJSON)

		assert.Equal(t, "01a232d4-9f5a-7569-b5b5-f03a162486d5", tx.ID)
		assert.Equal(t, "102", tx.Amount)
		assert.Equal(t, "BRL", tx.AssetCode)
		assert.Equal(t, "captura 11066: direta com tarifa", tx.Description)
		assert.Equal(t, "CREATED", tx.Status.Code)
		assert.Equal(t, []string{"@alice-1796149124", "@alice-1796149124"}, tx.Debit)
		assert.Equal(t, []string{"@bob-1796149124", "@fees-1796149124"}, tx.Credit)
		assert.Equal(t, "01a232d4-9d4e-7285-bffa-c97c4a8b9d58", tx.LedgerID)
		assert.Equal(t, "01a232d4-9d41-74ee-bb46-65fc7bf1635e", tx.OrganizationID)
		assert.False(t, tx.FeesSkipped)
		assert.False(t, tx.TracerSkipped)
		assert.Equal(t, map[string]any{
			"feeApplied":       "true",
			"packageAppliedID": "01a232d4-9e3c-717a-a36e-2bfcef9a3174",
			"tarifa":           "pacote",
		}, tx.Metadata)

		wantOps := []struct {
			alias, direction, amount string
			feeLeg                   any
		}{
			{"@alice-1796149124", "debit", "100", nil},
			{"@alice-1796149124", "debit", "2", "true"},
			{"@bob-1796149124", "credit", "100", nil},
			{"@fees-1796149124", "credit", "2", "true"},
		}

		require.Len(t, tx.Operations, len(wantOps))

		for i, want := range wantOps {
			op := tx.Operations[i]
			assert.Equal(t, want.alias, op.AccountAlias, "Operations[%d]", i)
			assert.Equal(t, want.direction, op.Direction, "Operations[%d]", i)
			require.NotNil(t, op.Amount.Value, "Operations[%d]", i)
			assert.Equal(t, want.amount, op.Amount.Value.String(), "Operations[%d]", i)
			assert.Equal(t, want.feeLeg, op.Metadata["feeLeg"], "Operations[%d]", i)
		}
	})

	// The body is DERIVED from capturedV2DirectWithFeeListJSON: only
	// feesSkipped and tracerSkipped are switched to true, which the captured
	// transaction served as false, so a lost flag cannot pass as false.
	t.Run("campos-existentes-inalterados: feesSkipped and tracerSkipped true (derived)", func(t *testing.T) {
		const served = `"feesSkipped":false,"tracerSkipped":false`

		require.Equal(t, 1, strings.Count(capturedV2DirectWithFeeListJSON, served))

		derived := strings.Replace(capturedV2DirectWithFeeListJSON, served,
			`"feesSkipped":true,"tracerSkipped":true`, 1)

		tx := decodeTransactionV2(t, derived)

		assert.True(t, tx.FeesSkipped)
		assert.True(t, tx.TracerSkipped)
		require.NotNil(t, tx.Fees)
		assert.True(t, tx.Fees.Recorded)
		assert.True(t, tx.Fees.Available)
		require.Len(t, tx.Fees.Items, 1)
		assert.Equal(t, TransactionFeeOutcomeCharged, tx.Fees.Items[0].Outcome)
	})
}

// v2BatchResponseJSON is NOT captured: it is written by hand in the shape the
// atomic batch answers, each transaction with its one-based order.
const v2BatchResponseJSON = `{"transactions":[` +
	`{"id":"01a22d8c-33ec-7828-9b9b-85b4684bd764","order":1,"amount":"100","assetCode":"BRL","status":{"code":"APPROVED"}},` +
	`{"id":"01a22d8c-3465-7137-857d-1735e457a978","order":2,"amount":"40","assetCode":"BRL","status":{"code":"PENDING"}}]}`

// TestTransactionV2_DecodesOrderAndGroupID pins the decode of order and
// groupId, and that a response without them reads as zero and empty.
func TestTransactionV2_DecodesOrderAndGroupID(t *testing.T) {
	t.Run("lote-ordem-lida", func(t *testing.T) {
		var batch struct {
			Transactions []TransactionV2 `json:"transactions"`
		}
		require.NoError(t, json.Unmarshal([]byte(v2BatchResponseJSON), &batch))

		require.Len(t, batch.Transactions, 2)
		assert.Equal(t, "01a22d8c-33ec-7828-9b9b-85b4684bd764", batch.Transactions[0].ID)
		assert.Equal(t, 1, batch.Transactions[0].Order)
		assert.Equal(t, "01a22d8c-3465-7137-857d-1735e457a978", batch.Transactions[1].ID)
		assert.Equal(t, 2, batch.Transactions[1].Order)
	})

	// The body is DERIVED from capturedV2GetWithClassificationJSON: only the
	// groupId of a cross-ledger group is added, as the read of a group member
	// carries it.
	t.Run("grupo-id-na-leitura-do-membro (derived)", func(t *testing.T) {
		const (
			served  = `{"id":"01a22d8c-33ec-7828-9b9b-85b4684bd764",`
			groupID = "01a2193f-9540-799f-8c22-3a988eef1aff"
		)

		require.True(t, strings.HasPrefix(capturedV2GetWithClassificationJSON, served))

		derived := served + `"groupId":"` + groupID + `",` + strings.TrimPrefix(capturedV2GetWithClassificationJSON, served)

		tx := decodeTransactionV2(t, derived)

		assert.Equal(t, groupID, tx.GroupID)
		assert.Equal(t, "01a22d8c-33ec-7828-9b9b-85b4684bd764", tx.ID)
	})

	// A batch member carries order but no groupId: the two fields are read
	// independently.
	t.Run("transacao-fora-de-grupo: batch member", func(t *testing.T) {
		var batch struct {
			Transactions []TransactionV2 `json:"transactions"`
		}
		require.NoError(t, json.Unmarshal([]byte(v2BatchResponseJSON), &batch))

		require.Len(t, batch.Transactions, 2)
		assert.Equal(t, 2, batch.Transactions[1].Order)
		assert.Empty(t, batch.Transactions[1].GroupID)
	})

	absent := []struct {
		name string
		body string
	}{
		{"transacao-sem-ordem-na-resposta: create response", capturedV2DirectWithClassificationJSON},
		{"transacao-sem-ordem-na-resposta: read response", capturedV2GetWithClassificationJSON},
	}

	for _, tt := range absent {
		t.Run(tt.name, func(t *testing.T) {
			tx := decodeTransactionV2(t, tt.body)

			assert.Zero(t, tx.Order)
			assert.Empty(t, tx.GroupID)
		})
	}
}

// TestTransactionV2_IgnoresAccountPlanFees pins
// preservacao-accountplanfees-nao-exposto: a create response carrying
// accountPlanFees decodes without error to the same transaction as without
// it, and the SDK still has no field for it.
func TestTransactionV2_IgnoresAccountPlanFees(t *testing.T) {
	t.Run("preservacao-accountplanfees-nao-exposto", func(t *testing.T) {
		// The body is DERIVED from capturedV2DirectWithFeeListJSON: only an
		// accountPlanFees list in the shape the server serves is added.
		const served = `"feesSkipped":false,"tracerSkipped":false`

		require.Equal(t, 1, strings.Count(capturedV2DirectWithFeeListJSON, served))

		derived := strings.Replace(capturedV2DirectWithFeeListJSON, served, served+
			`,"accountPlanFees":[{"accountId":"01a232d4-9d6a-7d4e-8a3b-3c1f2e4d5a6b","accountAlias":"@alice-1796149124",`+
			`"accountPlanId":"01a232d4-9e1a-7b2c-9d3e-4f5a6b7c8d9e","accountPlanVersion":1,"feeKey":"tarifaFixa",`+
			`"outcome":"charged","unit":11,"freeQuota":10,"amount":"2","trigger":"transaction","period":"2026-12"}]`, 1)

		var tx TransactionV2
		require.NoError(t, json.Unmarshal([]byte(derived), &tx))

		assert.Equal(t, decodeTransactionV2(t, capturedV2DirectWithFeeListJSON), tx)

		_, exposed := reflect.TypeOf(TransactionV2{}).FieldByName("AccountPlanFees")
		assert.False(t, exposed, "TransactionV2 must not expose accountPlanFees: Fees answers the same per fee")
	})
}
