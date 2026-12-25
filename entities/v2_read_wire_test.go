// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

// The V2 reads in this file are the ones a routing table cannot vouch for: each
// answers with a shape of its own — a settings object, a point-in-time balance,
// a bare array, a count that travels in a HEADER rather than a body — so the
// decode is per-endpoint code and a sibling row proves nothing about it.
//
// The shared failure is the same one this epic has now fixed on four surfaces:
// a read that returns a zero-valued model with a nil error. Nothing distinguishes
// "the account holds nothing" from "the SDK dropped the answer", and on a
// reconciliation path the two lead to opposite actions.

// TestV2LookupReadsDecodeTheResourceTheyName covers the alias and external-code
// lookups, which reach an account by a path segment the caller controls rather
// than by id.
//
// The external-code lookup matters beyond its coverage: it reaches the ledger's
// EXTERNAL account, the counterparty every deposit is drawn from. A zero-valued
// answer there names no account at all, and the deposit is built against it.
func TestV2LookupReadsDecodeTheResourceTheyName(t *testing.T) {
	reads := []struct {
		name     string
		body     string
		wantID   string
		wantMore map[string]string
		read     func(t *testing.T, srv *httptest.Server) (*models.Account, error)
	}{
		{
			name:     "V2.Accounts.GetByAlias",
			body:     `{"id":"acc-alias","alias":"@cash","assetCode":"USD","type":"deposit"}`,
			wantID:   "acc-alias",
			wantMore: map[string]string{"alias": "@cash", "assetCode": "USD"},
			read: func(t *testing.T, srv *httptest.Server) (*models.Account, error) {
				t.Helper()

				return newAccountsV2Facade(newTestLedgerClient(t, srv), true).
					GetByAlias(context.Background(), v2Org, v2Ledger, "@cash")
			},
		},
		{
			name:     "V2.Accounts.GetByExternalCode",
			body:     `{"id":"acc-external","alias":"@external/USD","assetCode":"USD","type":"external"}`,
			wantID:   "acc-external",
			wantMore: map[string]string{"alias": "@external/USD", "assetCode": "USD"},
			read: func(t *testing.T, srv *httptest.Server) (*models.Account, error) {
				t.Helper()

				return newAccountsV2Facade(newTestLedgerClient(t, srv), true).
					GetByExternalCode(context.Background(), v2Org, v2Ledger, "USD")
			},
		},
	}

	for _, read := range reads {
		t.Run(read.name, func(t *testing.T) {
			account, err := read.read(t, emptyBodyServer(t, http.StatusOK, read.body))
			if err != nil {
				t.Fatalf("read: %v", err)
			}

			if account.ID != read.wantID {
				t.Fatalf("id = %q, want %q", account.ID, read.wantID)
			}

			got := map[string]string{"alias": derefString(account.Alias), "assetCode": account.AssetCode}
			for field, want := range read.wantMore {
				if got[field] != want {
					t.Fatalf("%s = %q, want %q", field, got[field], want)
				}
			}
		})
	}
}

// TestV2LedgerSettingsDecodeEveryGate is the decode guard for a read whose whole
// payload is booleans.
//
// Booleans are the worst thing to lose in a decode: a dropped field is
// indistinguishable from a deliberate `false`, and every gate here reads
// "permitted" when it is lost. A caller checking whether this ledger allows a
// fee skip gets "yes" from a decode that returned nothing at all — so the
// fixture sets each flag to the value that is NOT the zero value.
func TestV2LedgerSettingsDecodeEveryGate(t *testing.T) {
	const body = `{
		"accounting":{"requireHolder":true,"validateAccountType":true,"validateRoutes":true},
		"overrides":{"allowFeeSkip":true,"allowHolderSkip":true,"allowTracerSkip":true}
	}`

	settings, err := newLedgersV2Facade(newTestLedgerClient(t, emptyBodyServer(t, http.StatusOK, body)), true).
		GetSettings(context.Background(), v2Org, v2UUIDA)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}

	gates := map[string]bool{
		"accounting.requireHolder":       settings.Accounting.RequireHolder,
		"accounting.validateAccountType": settings.Accounting.ValidateAccountType,
		"accounting.validateRoutes":      settings.Accounting.ValidateRoutes,
		"overrides.allowFeeSkip":         settings.Overrides.AllowFeeSkip,
		"overrides.allowHolderSkip":      settings.Overrides.AllowHolderSkip,
		"overrides.allowTracerSkip":      settings.Overrides.AllowTracerSkip,
	}

	for gate, enabled := range gates {
		if !enabled {
			t.Fatalf("%s = false, want true — a dropped gate reads as one the ledger never set", gate)
		}
	}
}

// TestV2LedgerSettingsDecodeCrossLedger guards the optional crossLedger block.
//
// The block is a pointer so that "the server did not report it" (nil, a server
// older than v4.1.0) stays distinct from "the ledger has it off" (Enabled
// false). A decode that fabricated a false block for an older server would read
// as a deliberate setting the server never sent.
func TestV2LedgerSettingsDecodeCrossLedger(t *testing.T) {
	const blocks = `"accounting":{"requireHolder":true,"validateAccountType":true,"validateRoutes":true},` +
		`"overrides":{"allowFeeSkip":true,"allowHolderSkip":true,"allowTracerSkip":true},` +
		`"tracer":{"failPosture":"strict","mode":"sync","timeoutMs":1500}`

	cases := []struct {
		name string
		body string
		want *models.CrossLedgerSettings
	}{
		{
			name: "enabled",
			body: `{` + blocks + `,"crossLedger":{"enabled":true}}`,
			want: &models.CrossLedgerSettings{Enabled: true},
		},
		{
			name: "disabled",
			body: `{` + blocks + `,"crossLedger":{"enabled":false}}`,
			want: &models.CrossLedgerSettings{Enabled: false},
		},
		{
			name: "absent on a server without the block",
			body: `{` + blocks + `}`,
			want: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings, err := newLedgersV2Facade(newTestLedgerClient(t, emptyBodyServer(t, http.StatusOK, tc.body)), true).
				GetSettings(context.Background(), v2Org, v2UUIDA)
			if err != nil {
				t.Fatalf("GetSettings: %v", err)
			}

			if (settings.CrossLedger != nil) != (tc.want != nil) {
				t.Fatalf("crossLedger = %+v, want %+v — nil only when the server did not report the block", settings.CrossLedger, tc.want)
			}

			if tc.want != nil && settings.CrossLedger.Enabled != tc.want.Enabled {
				t.Fatalf("crossLedger.enabled = %t, want %t", settings.CrossLedger.Enabled, tc.want.Enabled)
			}

			want := models.LedgerSettings{
				Accounting: models.AccountingValidation{RequireHolder: true, ValidateAccountType: true, ValidateRoutes: true},
				Overrides:  models.OverridePolicy{AllowFeeSkip: true, AllowHolderSkip: true, AllowTracerSkip: true},
				Tracer:     models.TracerSettings{FailPosture: "strict", Mode: "sync", TimeoutMs: 1500},
			}

			if settings.Accounting != want.Accounting || settings.Overrides != want.Overrides || settings.Tracer != want.Tracer {
				t.Fatalf("settings = %+v, want the three blocks the server sent: %+v", settings, want)
			}
		})
	}
}

// TestV2LedgerSettingsDecodeBalances guards the optional balances block.
//
// The block is a pointer so that "the server did not report it" (nil, a server
// older than v4.5.0) stays distinct from "the ledger keeps deleted balances
// forever" (DeletedRetentionDays 0). A decode that fabricated a zero block for
// an older server would read as a deliberate setting the server never sent.
func TestV2LedgerSettingsDecodeBalances(t *testing.T) {
	const blocks = `"accounting":{"requireHolder":true,"validateAccountType":true,"validateRoutes":true},` +
		`"overrides":{"allowFeeSkip":true,"allowHolderSkip":true,"allowTracerSkip":true},` +
		`"tracer":{"failPosture":"strict","mode":"sync","timeoutMs":1500}`

	cases := []struct {
		name string
		body string
		want *models.BalanceRetentionSettings
	}{
		{
			name: "retention reported",
			body: `{` + blocks + `,"balances":{"deletedRetentionDays":30}}`,
			want: &models.BalanceRetentionSettings{DeletedRetentionDays: 30},
		},
		{
			name: "zero retention reported",
			body: `{` + blocks + `,"balances":{"deletedRetentionDays":0}}`,
			want: &models.BalanceRetentionSettings{DeletedRetentionDays: 0},
		},
		{
			name: "absent on a server without the block",
			body: `{` + blocks + `}`,
			want: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings, err := newLedgersV2Facade(newTestLedgerClient(t, emptyBodyServer(t, http.StatusOK, tc.body)), true).
				GetSettings(context.Background(), v2Org, v2UUIDA)
			if err != nil {
				t.Fatalf("GetSettings: %v", err)
			}

			if (settings.Balances != nil) != (tc.want != nil) {
				t.Fatalf("balances = %+v, want %+v — nil only when the server did not report the block", settings.Balances, tc.want)
			}

			if tc.want != nil && settings.Balances.DeletedRetentionDays != tc.want.DeletedRetentionDays {
				t.Fatalf("balances.deletedRetentionDays = %d, want %d", settings.Balances.DeletedRetentionDays, tc.want.DeletedRetentionDays)
			}

			want := models.LedgerSettings{
				Accounting: models.AccountingValidation{RequireHolder: true, ValidateAccountType: true, ValidateRoutes: true},
				Overrides:  models.OverridePolicy{AllowFeeSkip: true, AllowHolderSkip: true, AllowTracerSkip: true},
				Tracer:     models.TracerSettings{FailPosture: "strict", Mode: "sync", TimeoutMs: 1500},
			}

			if settings.Accounting != want.Accounting || settings.Overrides != want.Overrides || settings.Tracer != want.Tracer {
				t.Fatalf("settings = %+v, want the three blocks the server sent: %+v", settings, want)
			}
		})
	}
}

// TestV2LedgerSettingsDecodeRealMidazResponse decodes a settings body captured
// verbatim from a Midaz server that reports crossLedger and balances.
//
// The decode must hand back tracer.flow, crossLedger and balances with the
// values the server sent.
func TestV2LedgerSettingsDecodeRealMidazResponse(t *testing.T) {
	const body = `{"accounting":{"validateAccountType":false,"validateRoutes":false,"requireHolder":false},"tracer":{"mode":"off","failPosture":"closed","timeoutMs":250,"flow":"reserve"},"overrides":{"allowFeeSkip":false,"allowTracerSkip":false,"allowHolderSkip":false},"crossLedger":{"enabled":true},"balances":{"deletedRetentionDays":0}}`

	settings, err := newLedgersV2Facade(newTestLedgerClient(t, emptyBodyServer(t, http.StatusOK, body)), true).
		GetSettings(context.Background(), v2Org, v2UUIDA)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}

	if settings.CrossLedger == nil || !settings.CrossLedger.Enabled {
		t.Fatalf("crossLedger = %+v, want a block with enabled=true", settings.CrossLedger)
	}

	if settings.Balances == nil || settings.Balances.DeletedRetentionDays != 0 {
		t.Fatalf("balances = %+v, want a block with deletedRetentionDays=0", settings.Balances)
	}

	if settings.Tracer.Mode != "off" || settings.Tracer.FailPosture != "closed" || settings.Tracer.TimeoutMs != 250 || settings.Tracer.Flow != "reserve" {
		t.Fatalf("tracer = %+v, want off/closed/250/reserve", settings.Tracer)
	}
}

// TestV2OperationRouteGetDeliversEveryAccountingAction guards the action set of
// an operation route read.
//
// An action the model does not declare is dropped on decode with a nil error,
// and the caller then posts against a route that looks as if the server never
// configured it. Each row asserts every action: the ones the server sent with
// their rubrics, and the ones it did not as nil.
func TestV2OperationRouteGetDeliversEveryAccountingAction(t *testing.T) {
	reads := []struct {
		name   string
		body   string
		wantID string
		want   map[string]*operationRouteRubrics
	}{
		{name: "eight actions", body: operationRouteEightActionsJSON, wantID: operationRouteEightActionsID, want: wantEightActions},
		{name: "bridge route", body: operationRouteBridgeJSON, wantID: operationRouteBridgeID, want: wantBridgeActions},
		{name: "block without unblock", body: operationRouteBlockWithoutUnblockJSON, wantID: v2UUIDA, want: wantBlockWithoutUnblockActions},
		{name: "server without the new actions", body: operationRouteSixActionsJSON, wantID: v2UUIDB, want: wantSixActions},
	}

	for _, read := range reads {
		t.Run(read.name, func(t *testing.T) {
			var method, path string

			srv := readCapturingServer(t, &method, &path, read.body)

			route, err := newOperationRoutesV2Facade(newTestLedgerClient(t, srv), true).
				Get(context.Background(), v2Org, v2Ledger, read.wantID)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}

			wantPath := "/v2/organizations/" + v2Org + "/ledgers/" + v2Ledger + "/operation-routes/" + read.wantID
			if method != http.MethodGet || path != wantPath {
				t.Fatalf("get req = %s %s, want GET %s", method, path, wantPath)
			}

			assertOperationRouteActions(t, route, read.wantID, read.want)
		})
	}
}

// TestV2BalanceHistoryKeepsMoneyExact is the money-path decode guard for the
// point-in-time reads.
//
// A balance history is what a reconciliation run compares against. Rounding
// "1500.00000001" through a float reports a discrepancy that does not exist,
// and rounding it the other way hides one that does.
func TestV2BalanceHistoryKeepsMoneyExact(t *testing.T) {
	const (
		available = "1500.00000001"
		onHold    = "0.00000002"
	)

	// The non-zero overdraftUsed and position values pin the decode; today's
	// Midaz point-in-time reads serve overdraftUsed "0" and a zero limit.
	entry := `{"id":"bh-1","accountId":"` + v2Account + `","assetCode":"USD","available":"` +
		available + `","onHold":"` + onHold + `","version":7,` +
		`"overdraftUsed":"12","position":{"available":"1488.00000001","onHold":"0.00000002","overdraftLimitAvailable":"88"}}`

	t.Run("single balance history", func(t *testing.T) {
		history, err := newBalancesV2Facade(newTestLedgerClient(t, emptyBodyServer(t, http.StatusOK, entry)), true).
			GetBalanceHistory(context.Background(), v2Org, v2Ledger, v2UUIDA, balanceInstant)
		if err != nil {
			t.Fatalf("GetBalanceHistory: %v", err)
		}

		assertHistoryExact(t, *history, available, onHold)
	})

	t.Run("account balance history", func(t *testing.T) {
		entries, err := newBalancesV2Facade(newTestLedgerClient(t, emptyBodyServer(t, http.StatusOK, "["+entry+"]")), true).
			GetAccountBalancesHistory(context.Background(), v2Org, v2Ledger, v2Account, balanceInstant)
		if err != nil {
			t.Fatalf("GetAccountBalancesHistory: %v", err)
		}

		if len(entries) != 1 {
			t.Fatalf("decoded %d entries, want 1", len(entries))
		}

		assertHistoryExact(t, entries[0], available, onHold)
	})
}

// assertHistoryExact checks one history entry decoded its money without loss.
func assertHistoryExact(t *testing.T, entry models.BalanceHistory, available, onHold string) {
	t.Helper()

	if entry.Available.String() != available {
		t.Fatalf("available = %s, want the exact decimal %s", entry.Available, available)
	}

	if entry.OnHold.String() != onHold {
		t.Fatalf("onHold = %s, want the exact decimal %s", entry.OnHold, onHold)
	}

	if entry.Version != 7 {
		t.Fatalf("version = %d, want 7 — the optimistic-lock version a writer needs", entry.Version)
	}

	assertBalanceReadFields(t, entry.OverdraftUsed, entry.Position, "12", "1488.00000001", "0.00000002", "88")
}

// TestV2BalanceLookupListsDecodeTheirItems covers the two balance lists reached
// by alias and external code. They answer with a paginated envelope like the
// other lists but take no opts, so nothing else in this package exercises them.
func TestV2BalanceLookupListsDecodeTheirItems(t *testing.T) {
	const body = `{"items":[{"id":"bal-x","assetCode":"USD","available":"42.5","key":"default",` +
		`"overdraftUsed":"37.50","position":{"available":"5","onHold":"1.5","overdraftLimitAvailable":"62.50"}}],"limit":10}`

	lists := []struct {
		name string
		list func(t *testing.T, srv *httptest.Server) (*models.ListResponse[models.Balance], error)
	}{
		{
			name: "V2.Balances.ListBalancesByAccountAlias",
			list: func(t *testing.T, srv *httptest.Server) (*models.ListResponse[models.Balance], error) {
				t.Helper()

				return newBalancesV2Facade(newTestLedgerClient(t, srv), true).
					ListBalancesByAccountAlias(context.Background(), v2Org, v2Ledger, "@cash")
			},
		},
		{
			name: "V2.Balances.ListBalancesByExternalCode",
			list: func(t *testing.T, srv *httptest.Server) (*models.ListResponse[models.Balance], error) {
				t.Helper()

				return newBalancesV2Facade(newTestLedgerClient(t, srv), true).
					ListBalancesByExternalCode(context.Background(), v2Org, v2Ledger, "USD")
			},
		},
	}

	for _, list := range lists {
		t.Run(list.name, func(t *testing.T) {
			page, err := list.list(t, emptyBodyServer(t, http.StatusOK, body))
			if err != nil {
				t.Fatalf("list: %v", err)
			}

			if len(page.Items) != 1 {
				t.Fatalf("decoded %d balances, want 1", len(page.Items))
			}

			if got := page.Items[0].Available.String(); got != "42.5" {
				t.Fatalf("available = %s, want the exact decimal 42.5", got)
			}

			if page.Items[0].ID != "bal-x" {
				t.Fatalf("id = %q, want bal-x", page.Items[0].ID)
			}

			assertBalanceReadFields(t, page.Items[0].OverdraftUsed, page.Items[0].Position, "37.50", "5", "1.5", "62.50")
		})
	}
}

// TestV2MetadataIndexListDecodesEachIndex pins the bare-array read's positive
// half. The empty-body table already proves it accepts "null" and preserves a
// gateway status; neither says the index fields arrive.
func TestV2MetadataIndexListDecodesEachIndex(t *testing.T) {
	const body = `[{"indexName":"idx_customer_id","entityName":"account","metadataKey":"customer_id","unique":true}]`

	indexes, err := newMetadataIndexesV2Facade(newTestLedgerClient(t, emptyBodyServer(t, http.StatusOK, body)), true).
		List(context.Background(), "account")
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	if len(indexes) != 1 {
		t.Fatalf("decoded %d indexes, want 1", len(indexes))
	}

	if indexes[0].MetadataKey != "customer_id" || !indexes[0].Unique {
		t.Fatalf("index = %+v, want the customer_id key marked unique", indexes[0])
	}
}

// v2Counts is one row per V2 count. Each reaches its own generated HEAD
// operation, so the seven are seven behaviours rather than one.
var v2Counts = []struct {
	name  string
	count func(t *testing.T, srv *httptest.Server) (int, error)
}{
	{"V2.Organizations.Count", func(t *testing.T, srv *httptest.Server) (int, error) {
		t.Helper()

		return newOrganizationsV2Facade(newTestLedgerClient(t, srv), true).Count(context.Background())
	}},
	{"V2.Ledgers.Count", func(t *testing.T, srv *httptest.Server) (int, error) {
		t.Helper()

		return newLedgersV2Facade(newTestLedgerClient(t, srv), true).Count(context.Background(), v2Org)
	}},
	{"V2.Accounts.Count", func(t *testing.T, srv *httptest.Server) (int, error) {
		t.Helper()

		return newAccountsV2Facade(newTestLedgerClient(t, srv), true).Count(context.Background(), v2Org, v2Ledger)
	}},
	{"V2.Assets.Count", func(t *testing.T, srv *httptest.Server) (int, error) {
		t.Helper()

		return newAssetsV2Facade(newTestLedgerClient(t, srv), true).Count(context.Background(), v2Org, v2Ledger)
	}},
	{"V2.Portfolios.Count", func(t *testing.T, srv *httptest.Server) (int, error) {
		t.Helper()

		return newPortfoliosV2Facade(newTestLedgerClient(t, srv), true).Count(context.Background(), v2Org, v2Ledger)
	}},
	{"V2.Segments.Count", func(t *testing.T, srv *httptest.Server) (int, error) {
		t.Helper()

		return newSegmentsV2Facade(newTestLedgerClient(t, srv), true).Count(context.Background(), v2Org, v2Ledger)
	}},
	// The seventh count is the only one that takes opts, which is why it was
	// the one left out. Its narrowings are pinned next door
	// (transactions_list_filters_test.go); what it needs HERE is the half the
	// other six get — that the total is read from the header and that an
	// unreadable one is refused.
	{"V2.Transactions.Count", func(t *testing.T, srv *httptest.Server) (int, error) {
		t.Helper()

		return newTransactionsV2Facade(newTestLedgerClient(t, srv), true).
			Count(context.Background(), v2Org, v2Ledger, models.TransactionsListOpts{})
	}},
}

// TestV2CountReadsTheTotalFromTheHeader pins where a V2 count actually comes
// from: an X-Total-Count header on a HEAD reply, not a body.
//
// The endpoint is HEAD, so there is nothing else to read. A count that looked in
// the body would find nothing and, without the header check below, report zero.
func TestV2CountReadsTheTotalFromTheHeader(t *testing.T) {
	for _, count := range v2Counts {
		t.Run(count.name, func(t *testing.T) {
			got, err := count.count(t, totalCountServer(t, "42", http.StatusOK))
			if err != nil {
				t.Fatalf("Count: %v", err)
			}

			if got != 42 {
				t.Fatalf("count = %d, want 42", got)
			}
		})
	}
}

// TestV2CountRefusesAnUnreadableTotal is the half that keeps the count honest.
//
// A count is used to decide whether a page walk is finished and whether a
// migration moved everything. A silent zero from a missing or malformed header
// reads as "there is nothing here" — the same answer as a genuinely empty
// ledger, and the reason a caller stops looking.
//
// The CATEGORY is asserted, not merely non-nil: the server answered 200, so
// nothing is wrong with the caller's request or their permissions — the SDK
// could not read the reply. An unreadable total that surfaced as a validation
// or not-found error would send the caller to fix an input that is fine.
func TestV2CountRefusesAnUnreadableTotal(t *testing.T) {
	headers := []struct {
		name  string
		value string
	}{
		{name: "header absent", value: ""},
		{name: "header blank", value: "   "},
		{name: "header not a number", value: "many"},
		{name: "header negative", value: "-1"},
	}

	for _, count := range v2Counts {
		t.Run(count.name, func(t *testing.T) {
			for _, header := range headers {
				t.Run(header.name, func(t *testing.T) {
					got, err := count.count(t, totalCountServer(t, header.value, http.StatusOK))
					if err == nil {
						t.Fatalf("an unreadable total must not read as %d", got)
					}

					if !sdkerrors.IsResponseDecodeError(err) {
						t.Fatalf("err = %v, want a response decode error: the request was fine and the reply was not", err)
					}
				})
			}
		})
	}
}

// totalCountServer answers every request with status and, when value is not
// empty, an X-Total-Count header carrying it.
func totalCountServer(t *testing.T, value string, status int) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if value != "" {
			w.Header().Set(HeaderTotalCount, value)
		}

		w.WriteHeader(status)
	}))

	t.Cleanup(srv.Close)

	return srv
}

// Identifiers of the transfer the fee list captures belong to.
const (
	feesOrgID    = "01a232d4-9d41-74ee-bb46-65fc7bf1635e"
	feesLedgerID = "01a232d4-9d4e-7285-bffa-c97c4a8b9d58"
	feesTxID     = "01a232d4-9f5a-7569-b5b5-f03a162486d5"
)

// feesTxPath is the read-by-id path of that transfer.
const feesTxPath = "/v2/organizations/" + feesOrgID + "/ledgers/" + feesLedgerID + "/transactions/" + feesTxID

// chargedFeeList is the list of the captured transfer, written by hand.
func chargedFeeList() *models.TransactionFees {
	return &models.TransactionFees{
		TransactionID: feesTxID,
		Recorded:      true,
		Available:     true,
		Items: []models.TransactionFeeItem{{
			FeeKey:    "tarifaFixa",
			Label:     "Tarifa fixa",
			Source:    models.TransactionFeeSourcePackage,
			AssetCode: "BRL",
			Amount:    "2",
			Outcome:   models.TransactionFeeOutcomeCharged,
			PackageID: "01a232d4-9e3c-717a-a36e-2bfcef9a3174",
		}},
	}
}

// newRetryingTransactionsV2Facade builds the facade over a ledger client whose
// retry engine is ENABLED, so a request that is retryable is retried.
func newRetryingTransactionsV2Facade(t *testing.T, srv *httptest.Server) *transactionsV2Facade {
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

	return newV2Services(planes.Ledger, false).Transactions
}

// TestTransactionsV2_Get pins the /v2 read by id with and without the fee list:
// the query is sent only when the context asks for the read without the list.
func TestTransactionsV2_Get(t *testing.T) {
	t.Run("leitura-traz-a-lista", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, capturedFeesGetWithList)

		tx, err := newTestTransactionsV2Facade(t, srv).Get(context.Background(), feesOrgID, feesLedgerID, feesTxID)
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodGet, req.method)
		assert.Equal(t, feesTxPath, req.path)
		assert.Empty(t, req.raw)

		assert.Equal(t, feesTxID, tx.ID)
		assert.Equal(t, "APPROVED", tx.Status.Code)
		assert.Equal(t, chargedFeeList(), tx.Fees)
	})

	t.Run("leitura-sem-marcacao-permanece-identica", func(t *testing.T) {
		for name, ctx := range map[string]context.Context{
			"background":              context.Background(),
			"other context tags only": sdkctx.WithIncludeDeleted(sdkctx.WithoutHTTPRetries(context.Background()), true),
		} {
			rec, srv := newAPServer(t, http.StatusOK, capturedFeesGetWithList)

			_, err := newTestTransactionsV2Facade(t, srv).Get(ctx, feesOrgID, feesLedgerID, feesTxID)
			require.NoError(t, err, name)

			req := rec.only(t)
			assert.Equal(t, http.MethodGet, req.method, name)
			assert.Equal(t, feesTxPath, req.path, name)
			assert.Empty(t, req.raw, "%s: the untagged read sends no query", name)
		}
	})

	t.Run("leitura-marcada-envia-include-fees-false", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, capturedFeesGetWithoutList)

		ctx := sdkctx.WithoutTransactionFees(context.Background())

		tx, err := newTestTransactionsV2Facade(t, srv).Get(ctx, feesOrgID, feesLedgerID, feesTxID)
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodGet, req.method)
		assert.Equal(t, feesTxPath, req.path)
		assert.Equal(t, "include_fees=false", req.raw)

		assert.Equal(t, feesTxID, tx.ID)
		assert.Nil(t, tx.Fees, "the server omitted the list")
	})
}

// TestTransactionsV2_GetFees pins the dedicated read of the fee list: the
// route, the decoded list, the local refusal of an empty path id and the server
// refusal passed on.
func TestTransactionsV2_GetFees(t *testing.T) {
	t.Run("leitura-dedicada-devolve-a-lista", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, capturedFeesList)

		got, err := newTestTransactionsV2Facade(t, srv).GetFees(context.Background(), feesOrgID, feesLedgerID, feesTxID)
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodGet, req.method)
		assert.Equal(t, feesTxPath+"/fees", req.path)
		assert.Empty(t, req.raw)
		assert.Equal(t, chargedFeeList(), got)
	})

	t.Run("leitura-dedicada-recusa-id-vazio", func(t *testing.T) {
		tests := []struct {
			param                       string
			orgID, ledgerID, transactID string
		}{
			{"orgID", "", feesLedgerID, feesTxID},
			{"ledgerID", feesOrgID, "", feesTxID},
			{"transactionID", feesOrgID, feesLedgerID, ""},
		}

		for _, tt := range tests {
			t.Run(tt.param, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusOK, capturedFeesList)

				got, err := newTestTransactionsV2Facade(t, srv).GetFees(context.Background(), tt.orgID, tt.ledgerID, tt.transactID)
				require.Error(t, err)
				assert.Nil(t, got)
				assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)
				assert.Contains(t, err.Error(), "missing required parameter: "+tt.param)
				assert.Empty(t, rec.all(), "a refused path id must never reach the server")
			})
		}
	})

	t.Run("leitura-dedicada-repassa-recusa-do-servidor", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusNotFound, capturedFeesListNotFound)

		got, err := newTestTransactionsV2Facade(t, srv).GetFees(context.Background(), feesOrgID, feesLedgerID,
			"f85ef909-4cd2-4d2d-984a-808ab01a2062")
		require.Error(t, err)
		assert.Nil(t, got)

		var sdkErr *sdkerrors.Error
		require.ErrorAs(t, err, &sdkErr)
		assert.Equal(t, http.StatusNotFound, sdkerrors.GetStatusCode(err))
		assert.Equal(t, "0007", sdkErr.APICode)
		assert.Len(t, rec.all(), 1)
	})

	t.Run("leitura-dedicada-lista-ilegivel", func(t *testing.T) {
		attempts := fastRetryOpts().MaxRetries + 1

		requireUnreadable := func(t *testing.T, err error) {
			t.Helper()

			require.Error(t, err)

			var sdkErr *sdkerrors.Error
			require.ErrorAs(t, err, &sdkErr)
			assert.Equal(t, http.StatusServiceUnavailable, sdkerrors.GetStatusCode(err))
			assert.Equal(t, "0567", sdkErr.APICode)
		}

		t.Run("the 503 is retried, and a later 200 delivers the list", func(t *testing.T) {
			calls := 0
			rec, srv := newAPServerFunc(t, func(*http.Request) (int, string) {
				calls++
				if calls == 1 {
					return http.StatusServiceUnavailable, forcedFeesListUnreadable
				}

				return http.StatusOK, capturedFeesList
			})

			got, err := newRetryingTransactionsV2Facade(t, srv).GetFees(context.Background(), feesOrgID, feesLedgerID, feesTxID)
			require.NoError(t, err)
			assert.Equal(t, chargedFeeList(), got)
			assert.Len(t, rec.all(), 2)
		})

		t.Run("retries exhausted: the API error with status 503 and code 0567", func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusServiceUnavailable, forcedFeesListUnreadable)

			got, err := newRetryingTransactionsV2Facade(t, srv).GetFees(context.Background(), feesOrgID, feesLedgerID, feesTxID)
			requireUnreadable(t, err)
			assert.Nil(t, got)
			assert.Len(t, rec.all(), attempts, "one request plus MaxRetries of the test client's retry options")
		})

		t.Run("with sdkctx.WithoutHTTPRetries: one request, the same error", func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusServiceUnavailable, forcedFeesListUnreadable)

			ctx := sdkctx.WithoutHTTPRetries(context.Background())

			got, err := newRetryingTransactionsV2Facade(t, srv).GetFees(ctx, feesOrgID, feesLedgerID, feesTxID)
			requireUnreadable(t, err)
			assert.Nil(t, got)
			assert.Len(t, rec.all(), 1)
		})
	})
}

// TestTransactionsV2_FeesStatesSendOneRequest pins D7: a list not recorded (on
// both reads) or not available (on Get, the only read that serves that state
// with 200) is a success, passed on as served, with exactly one request even
// when the client retries. The dedicated route answers an unreadable list with
// 503 instead; see leitura-dedicada-lista-ilegivel in TestTransactionsV2_GetFees,
// which also proves the retry engine on GetFees.
func TestTransactionsV2_FeesStatesSendOneRequest(t *testing.T) {
	const notRecordedTx = "01a232d4-6704-723e-b624-60df425a6d19"

	notRecorded := &models.TransactionFees{
		TransactionID: notRecordedTx, Recorded: false, Available: true, Items: []models.TransactionFeeItem{},
	}
	unavailable := &models.TransactionFees{
		TransactionID: feesTxID, Recorded: false, Available: false, Items: []models.TransactionFeeItem{},
	}

	reads := []struct {
		name string
		body string
		txID string
		read func(f *transactionsV2Facade, txID string) (*models.TransactionFees, error)
		want *models.TransactionFees
	}{
		{"lista-nao-gravada: Get", capturedFeesGetNotRecorded, notRecordedTx, readFeesThroughGet, notRecorded},
		{"lista-nao-gravada: GetFees", capturedFeesListNotRecorded, notRecordedTx, readFeesThroughGetFees, notRecorded},
		{"lista-indisponivel (FORCED fixture): Get", forcedFeesGetUnavailable, feesTxID, readFeesThroughGet, unavailable},
	}

	retried := []struct {
		name string
		body string
		read func(f *transactionsV2Facade, txID string) (*models.TransactionFees, error)
	}{
		{"the harness retries: a 503 on Get is sent again", capturedFeesGetWithList, readFeesThroughGet},
	}

	for _, tt := range retried {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			rec, srv := newAPServerFunc(t, func(*http.Request) (int, string) {
				calls++
				if calls == 1 {
					return http.StatusServiceUnavailable, ""
				}

				return http.StatusOK, tt.body
			})

			_, err := tt.read(newRetryingTransactionsV2Facade(t, srv), feesTxID)
			require.NoError(t, err)
			assert.Len(t, rec.all(), 2, "without a working retry engine the one-request checks below prove nothing")
		})
	}

	for _, tt := range reads {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, tt.body)

			got, err := tt.read(newRetryingTransactionsV2Facade(t, srv), tt.txID)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Len(t, rec.all(), 1, "the SDK must not read again")
		})
	}
}

// readFeesThroughGet reads the list carried by the transaction.
func readFeesThroughGet(f *transactionsV2Facade, txID string) (*models.TransactionFees, error) {
	tx, err := f.Get(context.Background(), feesOrgID, feesLedgerID, txID)
	if err != nil {
		return nil, err
	}

	return tx.Fees, nil
}

// readFeesThroughGetFees reads the list on its own.
func readFeesThroughGetFees(f *transactionsV2Facade, txID string) (*models.TransactionFees, error) {
	return f.GetFees(context.Background(), feesOrgID, feesLedgerID, txID)
}

// The transaction-route ids and bodies a local Midaz ledger served on
// 2026-12-02 (openspec change expose-organization-accounting-routes,
// capturas/transaction-routes-organizacao.json). Compacted to one line,
// otherwise as served. The route was created on the organization, so it
// carries no ledgerId.
const (
	capturedTransactionRouteID   = "01a23816-8844-795e-9373-10d20c05b20c"
	capturedRouteOrganizationID  = "01a23816-8781-7382-bf7d-7e22c431aa11"
	capturedSourceOperationRoute = "01a23816-880d-7b1c-9b81-97ab3ad63228"
	capturedDestinationOpRoute   = "01a23816-881e-7b9d-80c8-c9998d7fcf42"
	capturedOptionalOpRoute      = "01a23816-8833-7057-9388-76cc64f4bb0d"
)

// capturedTransactionRouteOperationRoutesJSON is the operationRoutes array of
// the captured route, in the order the create and patch responses served it.
const capturedTransactionRouteOperationRoutesJSON = `"operationRoutes":[{"id":"01a23816-881e-7b9d-80c8-c9998d7fcf42","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR destination","description":"TR destination description","code":"TR-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.462759Z","updatedAt":"2026-12-02T18:48:50.462759Z","deletedAt":null},` +
	`{"id":"01a23816-880d-7b1c-9b81-97ab3ad63228","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR source","description":"TR source description","code":"TR-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.445725Z","updatedAt":"2026-12-02T18:48:50.445725Z","deletedAt":null}]`

// capturedOptionalOperationRouteJSON is the one optional operation route the
// captured route was created with.
const capturedOptionalOperationRouteJSON = `{"id":"01a23816-8833-7057-9388-76cc64f4bb0d","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR optional fee","description":"TR optional fee description","code":"TR-OPT-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.483018Z","updatedAt":"2026-12-02T18:48:50.483018Z","deletedAt":null}`

// capturedCreatedTransactionRouteJSON is the 201 body of the create with alias
// "pix_out" and one optional operation route
// (capture tr-org-criacao-com-alias-e-opcional).
const capturedCreatedTransactionRouteJSON = `{"id":"01a23816-8844-795e-9373-10d20c05b20c","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"Pix out","description":"Pix out route","metadata":{"channel":"pix"},"createdAt":"2026-12-02T18:48:50.50061Z","updatedAt":"2026-12-02T18:48:50.50061Z","deletedAt":null,"alias":"pix_out",` +
	capturedTransactionRouteOperationRoutesJSON + `,"optionalOperationRoutes":[` + capturedOptionalOperationRouteJSON + `]}`

// capturedClearedTransactionRouteJSON is the 200 body of the patch that sent
// "optionalOperationRoutes":[] (capture tr-org-edicao-limpa-opcionais).
const capturedClearedTransactionRouteJSON = `{"id":"01a23816-8844-795e-9373-10d20c05b20c","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"Pix out edited","description":"Pix out route","metadata":{"channel":"pix"},"createdAt":"2026-12-02T18:48:50.50061Z","updatedAt":"2026-12-02T18:48:50.607544Z","deletedAt":null,"alias":"pix_out",` +
	capturedTransactionRouteOperationRoutesJSON + `,"optionalOperationRoutes":[]}`

// TestV2TransactionRouteGetDeliversAliasAndOptionalRoutes pins that a /v2
// transaction-route read reaches the caller with the alias and the optional
// operation routes the server served, and with an empty list when the server
// served none.
func TestV2TransactionRouteGetDeliversAliasAndOptionalRoutes(t *testing.T) {
	wantPath := "/v2/organizations/" + v2Org + "/ledgers/" + v2Ledger + "/transaction-routes/" + capturedTransactionRouteID

	t.Run("opcionais-lidas e alias-lido", func(t *testing.T) {
		var method, path string

		srv := readCapturingServer(t, &method, &path, capturedCreatedTransactionRouteJSON)

		route, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).
			Get(context.Background(), v2Org, v2Ledger, capturedTransactionRouteID)
		require.NoError(t, err)

		assert.Equal(t, http.MethodGet, method)
		assert.Equal(t, wantPath, path)
		assert.Equal(t, capturedTransactionRouteID, route.ID.String())
		assert.Equal(t, capturedRouteOrganizationID, route.OrganizationID.String())
		assert.Equal(t, "00000000-0000-0000-0000-000000000000", route.LedgerID.String())
		assert.Equal(t, "pix_out", route.Alias)

		require.Len(t, route.OperationRoutes, 2)
		assert.Equal(t, capturedDestinationOpRoute, route.OperationRoutes[0].ID.String())
		assert.Equal(t, capturedSourceOperationRoute, route.OperationRoutes[1].ID.String())

		require.Len(t, route.OptionalOperationRoutes, 1)
		optional := route.OptionalOperationRoutes[0]
		assert.Equal(t, capturedOptionalOpRoute, optional.ID.String())
		assert.Equal(t, "TR optional fee", optional.Title)
		assert.Equal(t, "TR-OPT-001", optional.Code)
		assert.Equal(t, "source", optional.OperationType)
	})

	t.Run("opcionais-vazias-ou-ausentes: empty", func(t *testing.T) {
		var method, path string

		srv := readCapturingServer(t, &method, &path, capturedClearedTransactionRouteJSON)

		route, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).
			Get(context.Background(), v2Org, v2Ledger, capturedTransactionRouteID)
		require.NoError(t, err)

		assert.Equal(t, wantPath, path)
		assert.Equal(t, "pix_out", route.Alias)
		assert.Empty(t, route.OptionalOperationRoutes)
		assert.Len(t, route.OperationRoutes, 2)
	})
}

// capturedLinkRouteJSON is the body served to
// GET /v2/organizations/{id}/ledgers/{id}/transaction-routes/{id} for the route
// created with links (capture tr-ledger-get of the openspec change
// accept-transaction-route-link-object, capturas/).
const capturedLinkRouteJSON = `{"id":"01a24263-74c8-7b87-b957-627bd681a186","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Pix out links","description":"Pix out route with links","createdAt":"2026-12-04T18:49:03.94475Z","updatedAt":"2026-12-04T18:49:03.94475Z","deletedAt":null,"operationRoutes":[` +
	`{"id":"01a24263-747b-76c9-8708-cd130f0b0f19","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link source","description":"Link source description","code":"LNK-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.867443Z","updatedAt":"2026-12-04T18:49:03.867443Z","deletedAt":null,"alias":"src"},` +
	`{"id":"01a24263-7490-70e6-9bd5-b18e6c43ea73","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link destination","description":"Link destination description","code":"LNK-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.888049Z","updatedAt":"2026-12-04T18:49:03.888049Z","deletedAt":null}],"optionalOperationRoutes":[` +
	`{"id":"01a24263-749b-7992-a5e1-cd76ca7c6bb2","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link optional fee","description":"Link optional fee description","code":"LNK-FEE-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.899625Z","updatedAt":"2026-12-04T18:49:03.899625Z","deletedAt":null,"alias":"fees"}]}`

// TestV2TransactionRouteGetDeliversLinkAliases pins
// leitura-alias-nas-escritas-e-na-listagem on the /v2 read by ledger: each link
// reaches the caller with the alias the server served, and empty when it
// served none.
func TestV2TransactionRouteGetDeliversLinkAliases(t *testing.T) {
	var method, path string

	srv := readCapturingServer(t, &method, &path, capturedLinkRouteJSON)

	route, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).
		Get(context.Background(), v2Org, v2Ledger, linkCapturedRouteID)
	require.NoError(t, err)

	assert.Equal(t, http.MethodGet, method)
	assert.Equal(t, v2LedgerTransactionRoutesPath+"/"+linkCapturedRouteID, path)
	assert.Equal(t, linkCapturedRouteID, route.ID.String())
	assert.Equal(t, linkCapturedLedgerID, route.LedgerID.String())
	assertLinkAliases(t, route, map[string]string{
		linkCapturedSourceRoute: "src", linkCapturedDestRoute: "", "optional:" + linkCapturedFeeRoute: "fees",
	})

	require.Len(t, route.OperationRoutes, 2)
	assert.Equal(t, "LNK-SRC-001", route.OperationRoutes[0].Code)
	assert.Equal(t, "LNK-DST-001", route.OperationRoutes[1].Code)
}
