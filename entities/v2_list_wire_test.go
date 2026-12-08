// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"iter"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
)

// The path ids, uuids and dates every V2 behavioural table in this package
// shares. They are ordinary fixtures with one constraint: the uuids must be
// REAL uuids, because the route and account-type models decode their id into
// uuid.UUID and a fake id fails the unmarshal before the behaviour under test
// is ever reached.
const (
	v2Org     = "11111111-1111-1111-1111-111111111111"
	v2Ledger  = "22222222-2222-2222-2222-222222222222"
	v2Account = "33333333-3333-3333-3333-333333333333"
	v2UUIDA   = "44444444-4444-4444-4444-444444444444"
	v2UUIDB   = "55555555-5555-5555-5555-555555555555"

	v2StartDate = "2025-01-01"
	v2EndDate   = "2025-01-31"
)

// The V2 list surface is bridged, not written: every listXV2Params reads its V1
// twin's output and copies it across field by field, because oapi-codegen emits
// a distinct Go type per operation. A field missed in that copy is the quietest
// defect this SDK can ship — the caller sets a narrowing, the request goes out
// WITHOUT it, and the full result set comes back reading exactly like a narrowed
// one. Nothing errors, nothing is empty, and the caller reconciles against rows
// they asked not to see.
//
// So the property is not "the list works". It is: every narrowing the caller set
// is on the wire, and the page that comes back reaches them decoded. Both halves
// are asserted per row, because a bridge that dropped a field and a decoder that
// dropped the page fail in opposite directions and one row proves neither.
//
// EXHAUSTIVENESS, AND THE TWELVE LINES THIS TABLE CANNOT REACH. The claim above
// is mutation-proven, not asserted: deleting any one of the 102 `Field:
// v1.Field` assignments in v2_params.go reddens this suite — 91 of them do.
// The remaining eleven copy a field that NO opts type can set, so they always
// copy nil and no row can distinguish their absence:
//
//   - Metadata, on all nine bridge functions that carry it. No V1 mapper in
//     this package assigns params.Metadata at all; the ledger's JSON-string
//     metadata predicate has no SDK opts surface. (The transaction list's
//     metadata.<key> predicate is a different query parameter, injected by
//     metadataFilterEditors and pinned in transactions_list_filters_test.go.)
//   - DoingBusinessAs and LegalDocument, on listOrganizationsV2Params.
//     OrganizationsFilters declares neither and listOrganizationsParams never
//     sets them; those two identifiers appear nowhere else in the package.
//
// Those eleven stay in the bridge on purpose — the bridge exists so that a
// filter added to a V1 mapper reaches /v2 without anyone wiring it twice, and a
// deleted line is that silent drop arriving later. A TWELFTH unreddenable
// line is a finding, not an exemption: re-run the sweep when this table or
// v2_params.go changes, and either pin the line or add it here with its reason.

// v2ListReads is one row per V2 list whose narrowings travel through the
// listXV2Params bridge, with the query the row's opts must produce and the page
// body it must decode. Twelve rows, which is every bridged list EXCEPT the
// transaction list: that one refuses six of its filters and expresses its
// metadata predicate through a request editor, so it is pinned end to end next
// door in transactions_list_filters_test.go rather than duplicated here.
//
// PAGE-based and CURSOR-based families are both here, and the pagination
// assertion differs by row for that reason: a page family that echoed a cursor
// would stop early, and a cursor family that counted pages would loop. The row
// states which signal it expects to survive the decode.
var v2ListReads = []struct {
	name string
	// wantQuery is every narrowing the row's opts set. A key absent from the
	// wire fails the row; the map is exhaustive for what the opts can express,
	// not a sample — every field of the row's filter struct is set above and
	// asserted here, including the ones carried by a request editor rather
	// than by the params struct.
	wantQuery map[string]string
	// page is a realistic single page for this family.
	page string
	// wantIDs are the item ids page must decode into, in order.
	wantIDs []string
	// wantPagination is the page/cursor signal the caller reads to keep walking.
	wantPagination models.Pagination
	list           func(t *testing.T, srv *httptest.Server) ([]string, models.Pagination, error)
}{
	{
		name: "V2.Organizations.List",
		wantQuery: map[string]string{
			"limit": "5", "page": "2", "sort_order": "asc",
			"start_date": "2025-01-01", "end_date": "2025-01-31",
			"legal_name": "Acme", "status": "ACTIVE", "include_deleted": "true",
		},
		page:           `{"items":[{"id":"org-a","legalName":"Acme"},{"id":"org-b","legalName":"Acme Two"}],"limit":5,"page":2}`,
		wantIDs:        []string{"org-a", "org-b"},
		wantPagination: models.Pagination{Limit: 5, Page: 2, ItemCount: 2},
		list: func(t *testing.T, srv *httptest.Server) ([]string, models.Pagination, error) {
			t.Helper()

			page, err := newOrganizationsV2Facade(newTestLedgerClient(t, srv), true).
				List(context.Background(), models.OrganizationsListOpts{
					PageListOpts: pageOptsFixture(),
					Filters:      models.OrganizationsFilters{LegalName: "Acme", Status: "ACTIVE", IncludeDeleted: true},
				})

			return idsOfPage(page, err, func(o models.Organization) string { return o.ID })
		},
	},
	{
		name: "V2.Ledgers.List",
		wantQuery: map[string]string{
			"limit": "5", "page": "2", "sort_order": "asc",
			"start_date": "2025-01-01", "end_date": "2025-01-31",
			"name": "Treasury", "status": "ACTIVE", "include_deleted": "true",
		},
		page:           `{"items":[{"id":"led-a","name":"Treasury"}],"limit":5,"page":2}`,
		wantIDs:        []string{"led-a"},
		wantPagination: models.Pagination{Limit: 5, Page: 2, ItemCount: 1},
		list: func(t *testing.T, srv *httptest.Server) ([]string, models.Pagination, error) {
			t.Helper()

			page, err := newLedgersV2Facade(newTestLedgerClient(t, srv), true).
				List(context.Background(), v2Org, models.LedgersListOpts{
					PageListOpts: pageOptsFixture(),
					Filters:      models.LedgersFilters{Name: "Treasury", Status: "ACTIVE", IncludeDeleted: true},
				})

			return idsOfPage(page, err, func(l models.Ledger) string { return l.ID })
		},
	},
	{
		name: "V2.Accounts.List",
		// Twelve filters, the widest opts on the surface. All twelve are set
		// and all twelve are asserted, which is where "exhaustive, not a
		// sample" earns its keep: six of them reach the wire through a
		// listAccountsV2Params bridge line nothing else in the suite runs.
		wantQuery: map[string]string{
			"limit": "5", "page": "2", "sort_order": "asc",
			"start_date": "2025-01-01", "end_date": "2025-01-31",
			"type": "deposit", "status": "ACTIVE", "asset_code": "USD",
			"alias": "@cash", "include_deleted": "true",
			"portfolio_id": v2UUIDA, "segment_id": v2UUIDB,
			"parent_account_id": v2Account, "entity_id": "ent-9",
			"name": "Cash USD", "blocked": "true", "holder_id": "hld-1",
		},
		page:           `{"items":[{"id":"acc-a","alias":"@cash","assetCode":"USD"}],"limit":5,"page":2}`,
		wantIDs:        []string{"acc-a"},
		wantPagination: models.Pagination{Limit: 5, Page: 2, ItemCount: 1},
		list: func(t *testing.T, srv *httptest.Server) ([]string, models.Pagination, error) {
			t.Helper()

			page, err := newAccountsV2Facade(newTestLedgerClient(t, srv), true).
				List(context.Background(), v2Org, v2Ledger, models.AccountsListOpts{
					PageListOpts: pageOptsFixture(),
					Filters: models.AccountsFilters{
						Type: "deposit", Status: "ACTIVE", AssetCode: "USD",
						Alias: "@cash", IncludeDeleted: true,
						PortfolioID: v2UUIDA, SegmentID: v2UUIDB,
						ParentAccountID: v2Account, EntityID: "ent-9",
						Name: "Cash USD", Blocked: true, HolderID: "hld-1",
					},
				})

			return idsOfPage(page, err, func(a models.Account) string { return a.ID })
		},
	},
	{
		name: "V2.AccountTypes.List",
		wantQuery: map[string]string{
			"limit": "5", "page": "2", "cursor": "at-cursor", "sort_order": "asc",
			"start_date": "2025-01-01", "end_date": "2025-01-31",
			"key_value": "CASH", "name": "Cash", "include_deleted": "true",
		},
		page:           `{"items":[{"id":"` + v2UUIDA + `","keyValue":"CASH"}],"limit":5,"page":2}`,
		wantIDs:        []string{v2UUIDA},
		wantPagination: models.Pagination{Limit: 5, Page: 2, ItemCount: 1},
		list: func(t *testing.T, srv *httptest.Server) ([]string, models.Pagination, error) {
			t.Helper()

			page, err := newAccountTypesV2Facade(newTestLedgerClient(t, srv), true).
				List(context.Background(), v2Org, v2Ledger, models.AccountTypesListOpts{
					PageListOpts: pageOptsFixture(),
					Cursor:       "at-cursor",
					Filters:      models.AccountTypesFilters{Name: "Cash", KeyValue: "CASH", IncludeDeleted: true},
				})

			return idsOfPage(page, err, func(at models.AccountType) string { return at.ID.String() })
		},
	},
	{
		name: "V2.Assets.List",
		wantQuery: map[string]string{
			"limit": "5", "page": "2", "sort_order": "asc",
			"start_date": "2025-01-01", "end_date": "2025-01-31",
			"code": "USD", "type": "currency", "status": "ACTIVE",
		},
		page:           `{"items":[{"id":"ast-a","code":"USD"}],"limit":5,"page":2}`,
		wantIDs:        []string{"ast-a"},
		wantPagination: models.Pagination{Limit: 5, Page: 2, ItemCount: 1},
		list: func(t *testing.T, srv *httptest.Server) ([]string, models.Pagination, error) {
			t.Helper()

			page, err := newAssetsV2Facade(newTestLedgerClient(t, srv), true).
				List(context.Background(), v2Org, v2Ledger, models.AssetsListOpts{
					PageListOpts: pageOptsFixture(),
					Filters:      models.AssetsFilters{Code: "USD", Type: "currency", Status: "ACTIVE"},
				})

			return idsOfPage(page, err, func(a models.Asset) string { return a.ID })
		},
	},
	{
		name: "V2.Portfolios.List",
		wantQuery: map[string]string{
			"limit": "5", "page": "2", "sort_order": "asc",
			"start_date": "2025-01-01", "end_date": "2025-01-31",
			"name": "Alpha", "entity_id": "ent-1", "status": "ACTIVE", "include_deleted": "true",
		},
		page:           `{"items":[{"id":"pf-a","name":"Alpha"}],"limit":5,"page":2}`,
		wantIDs:        []string{"pf-a"},
		wantPagination: models.Pagination{Limit: 5, Page: 2, ItemCount: 1},
		list: func(t *testing.T, srv *httptest.Server) ([]string, models.Pagination, error) {
			t.Helper()

			page, err := newPortfoliosV2Facade(newTestLedgerClient(t, srv), true).
				List(context.Background(), v2Org, v2Ledger, models.PortfoliosListOpts{
					PageListOpts: pageOptsFixture(),
					Filters: models.PortfoliosFilters{
						Name: "Alpha", EntityID: "ent-1", Status: "ACTIVE", IncludeDeleted: true,
					},
				})

			return idsOfPage(page, err, func(p models.Portfolio) string { return p.ID })
		},
	},
	{
		name: "V2.Segments.List",
		wantQuery: map[string]string{
			"limit": "5", "page": "2", "sort_order": "asc",
			"start_date": "2025-01-01", "end_date": "2025-01-31",
			"name": "North", "status": "ACTIVE", "include_deleted": "true",
		},
		page:           `{"items":[{"id":"sg-a","name":"North"}],"limit":5,"page":2}`,
		wantIDs:        []string{"sg-a"},
		wantPagination: models.Pagination{Limit: 5, Page: 2, ItemCount: 1},
		list: func(t *testing.T, srv *httptest.Server) ([]string, models.Pagination, error) {
			t.Helper()

			page, err := newSegmentsV2Facade(newTestLedgerClient(t, srv), true).
				List(context.Background(), v2Org, v2Ledger, models.SegmentsListOpts{
					PageListOpts: pageOptsFixture(),
					Filters:      models.SegmentsFilters{Name: "North", Status: "ACTIVE", IncludeDeleted: true},
				})

			return idsOfPage(page, err, func(s models.Segment) string { return s.ID })
		},
	},
	{
		name: "V2.OperationRoutes.List",
		wantQuery: map[string]string{
			"limit": "5", "cursor": "cur-in", "sort_order": "asc",
			"start_date": "2025-01-01", "end_date": "2025-01-31",
			"name": "Cashin", "status": "ACTIVE", "operation_type": "source",
		},
		page:           `{"items":[{"id":"` + v2UUIDA + `","title":"Cashin"}],"limit":5,"next_cursor":"cur-out"}`,
		wantIDs:        []string{v2UUIDA},
		wantPagination: models.Pagination{Limit: 5, NextCursor: "cur-out", ItemCount: 1},
		list: func(t *testing.T, srv *httptest.Server) ([]string, models.Pagination, error) {
			t.Helper()

			page, err := newOperationRoutesV2Facade(newTestLedgerClient(t, srv), true).
				List(context.Background(), v2Org, v2Ledger, models.OperationRoutesListOpts{
					CursorListOpts: cursorOptsFixture(),
					Filters: models.OperationRoutesFilters{
						Name: "Cashin", Status: "ACTIVE", OperationType: "source",
					},
				})

			return idsOfPage(page, err, func(r models.OperationRoute) string { return r.ID.String() })
		},
	},
	{
		name: "V2.TransactionRoutes.List",
		wantQuery: map[string]string{
			"limit": "5", "cursor": "cur-in", "sort_order": "asc",
			"start_date": "2025-01-01", "end_date": "2025-01-31",
			"name": "Settlement", "status": "ACTIVE", "operation_route_id": v2UUIDB,
		},
		page:           `{"items":[{"id":"` + v2UUIDA + `","title":"Settlement"}],"limit":5,"next_cursor":"cur-out"}`,
		wantIDs:        []string{v2UUIDA},
		wantPagination: models.Pagination{Limit: 5, NextCursor: "cur-out", ItemCount: 1},
		list: func(t *testing.T, srv *httptest.Server) ([]string, models.Pagination, error) {
			t.Helper()

			page, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).
				List(context.Background(), v2Org, v2Ledger, models.TransactionRoutesListOpts{
					CursorListOpts: cursorOptsFixture(),
					Filters: models.TransactionRoutesFilters{
						Name: "Settlement", Status: "ACTIVE", OperationRouteID: v2UUIDB,
					},
				})

			return idsOfPage(page, err, func(r models.TransactionRoute) string { return r.ID.String() })
		},
	},
	{
		name: "V2.Balances.ListBalances",
		wantQuery: map[string]string{
			"limit": "5", "cursor": "cur-in", "sort_order": "asc",
			"start_date": "2025-01-01", "end_date": "2025-01-31",
		},
		page:           `{"items":[{"id":"bal-a","assetCode":"USD","available":"10.5"}],"limit":5,"next_cursor":"cur-out"}`,
		wantIDs:        []string{"bal-a"},
		wantPagination: models.Pagination{Limit: 5, NextCursor: "cur-out", ItemCount: 1},
		list: func(t *testing.T, srv *httptest.Server) ([]string, models.Pagination, error) {
			t.Helper()

			page, err := newBalancesV2Facade(newTestLedgerClient(t, srv), true).
				ListBalances(context.Background(), v2Org, v2Ledger, models.BalancesListOpts{
					CursorListOpts: cursorOptsFixture(),
				})

			return idsOfPage(page, err, func(b models.Balance) string { return b.ID })
		},
	},
	{
		name: "V2.Balances.ListAccountBalances",
		wantQuery: map[string]string{
			"limit": "5", "cursor": "cur-in", "sort_order": "asc",
			"start_date": "2025-01-01", "end_date": "2025-01-31",
		},
		page:           `{"items":[{"id":"bal-b","assetCode":"USD","available":"7"}],"limit":5,"next_cursor":"cur-out"}`,
		wantIDs:        []string{"bal-b"},
		wantPagination: models.Pagination{Limit: 5, NextCursor: "cur-out", ItemCount: 1},
		list: func(t *testing.T, srv *httptest.Server) ([]string, models.Pagination, error) {
			t.Helper()

			page, err := newBalancesV2Facade(newTestLedgerClient(t, srv), true).
				ListAccountBalances(context.Background(), v2Org, v2Ledger, v2Account, models.BalancesListOpts{
					CursorListOpts: cursorOptsFixture(),
				})

			return idsOfPage(page, err, func(b models.Balance) string { return b.ID })
		},
	},
	// ops-sort-created-at-v2 and ops-sort-com-outros-filtros: the sort key
	// travels with the sort direction, limit and type filter, and the page it
	// returns still decodes.
	{
		name: "V2.Operations.ListOperations",
		wantQuery: map[string]string{
			"limit": "5", "cursor": "cur-in", "sort_order": "asc",
			"start_date": "2025-01-01", "end_date": "2025-01-31",
			"type": "DEBIT", "direction": "debit",
			"route_id": v2UUIDB, "route_code": "CASHOUT",
			"sort_by": "created_at",
		},
		page:           `{"items":[{"id":"op-a","amount":{"value":"3"}}],"limit":5,"next_cursor":"cur-out"}`,
		wantIDs:        []string{"op-a"},
		wantPagination: models.Pagination{Limit: 5, NextCursor: "cur-out", ItemCount: 1},
		list: func(t *testing.T, srv *httptest.Server) ([]string, models.Pagination, error) {
			t.Helper()

			page, err := newOperationsV2Facade(newTestLedgerClient(t, srv), true).
				ListOperations(context.Background(), v2Org, v2Ledger, v2Account, models.OperationsListOpts{
					CursorListOpts: cursorOptsFixture(),
					SortBy:         models.OperationsSortByCreatedAt,
					Filters: models.AccountOperationsFilters{
						Type: "DEBIT", Direction: "debit",
						RouteID: v2UUIDB, RouteCode: "CASHOUT",
					},
				})

			return idsOfPage(page, err, func(o models.Operation) string { return o.ID })
		},
	},
}

// TestV2ListCarriesEveryNarrowingToTheWire is the bridge guard.
//
// Each row sets every narrowing its opts can express and asserts the query that
// left. A field the listXV2Params copy forgot is silently absent here, which is
// the whole point: on a live server that absence is invisible, because an
// unnarrowed result set looks exactly like a narrowed one to the caller.
func TestV2ListCarriesEveryNarrowingToTheWire(t *testing.T) {
	for _, read := range v2ListReads {
		t.Run(read.name, func(t *testing.T) {
			var query url.Values

			srv := queryCapturingServer(t, &query, read.page)

			if _, _, err := read.list(t, srv); err != nil {
				t.Fatalf("List: %v", err)
			}

			assertNarrowingsOnWire(t, query, read.wantQuery)
		})
	}
}

// TestV2ListDecodesThePageItReceives is the other half. A bridge that carried
// every filter perfectly and a decoder that dropped the items would both pass
// the query assertion above; a caller reads the items and the cursor, not the
// request.
func TestV2ListDecodesThePageItReceives(t *testing.T) {
	for _, read := range v2ListReads {
		t.Run(read.name, func(t *testing.T) {
			var query url.Values

			srv := queryCapturingServer(t, &query, read.page)

			ids, pagination, err := read.list(t, srv)
			if err != nil {
				t.Fatalf("List: %v", err)
			}

			assertIDs(t, ids, read.wantIDs)

			if pagination != read.wantPagination {
				t.Fatalf("pagination = %+v, want %+v — the caller cannot walk past this page",
					pagination, read.wantPagination)
			}
		})
	}
}

// TestV2OperationRoutesListDeliversAccountingActions asserts that the decoded
// page reaches the caller with every accounting action of each item, block,
// unblock and crossLedger included — not only its id.
func TestV2OperationRoutesListDeliversAccountingActions(t *testing.T) {
	var method, path string

	srv := readCapturingServer(t, &method, &path, `{"items":[`+operationRouteEightActionsJSON+`,`+operationRouteBridgeJSON+`],"limit":2}`)

	page, err := newOperationRoutesV2Facade(newTestLedgerClient(t, srv), true).
		List(context.Background(), v2Org, v2Ledger, models.OperationRoutesListOpts{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	wantPath := "/v2/organizations/" + v2Org + "/ledgers/" + v2Ledger + "/operation-routes"
	if method != http.MethodGet || path != wantPath {
		t.Fatalf("list req = %s %s, want GET %s", method, path, wantPath)
	}

	if page == nil || len(page.Items) != 2 {
		t.Fatalf("List = %+v, want the two routes the server sent", page)
	}

	assertOperationRouteActions(t, &page.Items[0], operationRouteEightActionsID, wantEightActions)
	assertOperationRouteActions(t, &page.Items[1], operationRouteBridgeID, wantBridgeActions)
}

// TestV2ListSendsNoNarrowingWhenTheCallerSetNone is the negative half of the
// bridge guard: a mapper that emitted a zero value instead of omitting the
// field narrows a result set the caller asked to see whole. "limit=0" is the
// expensive spelling — a server that honours it returns nothing.
func TestV2ListSendsNoNarrowingWhenTheCallerSetNone(t *testing.T) {
	var query url.Values

	srv := queryCapturingServer(t, &query, `{"items":[],"limit":10}`)

	if _, err := newAccountsV2Facade(newTestLedgerClient(t, srv), true).
		List(context.Background(), v2Org, v2Ledger, models.AccountsListOpts{}); err != nil {
		t.Fatalf("List: %v", err)
	}

	omitted := []string{
		"limit", "page", "sort_order", "start_date", "end_date",
		"status", "type", "alias", "asset_code", "portfolio_id", "segment_id",
		"parent_account_id", "entity_id", "name", "blocked", "holder_id",
		"include_deleted",
	}

	for _, key := range omitted {
		if got, ok := query[key]; ok {
			t.Fatalf("%s = %v, want the parameter omitted entirely when unset", key, got)
		}
	}

	// ops-sort-ausente-preservado on /v2: an unset sort key sends no sort_by,
	// and the bridge adds nothing else either.
	if _, err := newOperationsV2Facade(newTestLedgerClient(t, srv), true).
		ListOperations(context.Background(), v2Org, v2Ledger, v2Account, models.OperationsListOpts{}); err != nil {
		t.Fatalf("ListOperations: %v", err)
	}

	assertExactQuery(t, query, map[string]string{})
}

// The narrowing every row sets. They are constants rather than per-row values
// so that each row's wantQuery stays a LITERAL expectation: a table that
// computed the expected query from the same fixture it sent would pass no
// matter what the bridge did with it.
const (
	v2ListLimit  = 5
	v2ListPage   = 2
	v2ListCursor = "cur-in"
)

// pageOptsFixture is the page-based narrowing every page row sets.
func pageOptsFixture() models.PageListOpts {
	return models.PageListOpts{
		Limit:         v2ListLimit,
		Page:          v2ListPage,
		SortDirection: models.SortAscending,
		StartDate:     v2StartDate,
		EndDate:       v2EndDate,
	}
}

// cursorOptsFixture is pageOptsFixture for the cursor families.
func cursorOptsFixture() models.CursorListOpts {
	return models.CursorListOpts{
		Limit:         v2ListLimit,
		Cursor:        v2ListCursor,
		SortDirection: models.SortAscending,
		StartDate:     v2StartDate,
		EndDate:       v2EndDate,
	}
}

// queryCapturingServer records the query of every request and answers each one
// with body.
func queryCapturingServer(t *testing.T, query *url.Values, body string) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*query = r.URL.Query()

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))

	t.Cleanup(srv.Close)

	return srv
}

// assertNarrowingsOnWire checks every expected narrowing against the query that left.
func assertNarrowingsOnWire(t *testing.T, got url.Values, want map[string]string) {
	t.Helper()

	for key, value := range want {
		if got.Get(key) != value {
			t.Fatalf("%s = %q, want %q — a narrowing the caller set never reached the server",
				key, got.Get(key), value)
		}
	}
}

// assertExactQuery checks the query that left carries exactly the wanted keys
// and values: nothing missing and nothing extra.
func assertExactQuery(t *testing.T, got url.Values, want map[string]string) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("query = %v, want exactly %v", got, want)
	}

	for key, value := range want {
		if got.Get(key) != value {
			t.Fatalf("%s = %q, want %q (query %v)", key, got.Get(key), value, got)
		}
	}
}

// twoPageServer answers firstPage, which carries nextCursor, until a request
// sends that cursor back, then answers lastPage. It records the query of every
// request and fails the test past four requests, so an iterator that never
// stops fails fast instead of hanging.
func twoPageServer(t *testing.T, firstPage, lastPage, nextCursor string) (*httptest.Server, *[]url.Values) {
	t.Helper()

	var queries []url.Values

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query())
		if len(queries) > 4 {
			t.Fatalf("infinite loop: iterator did not terminate, queries=%v", queries)
		}

		w.Header().Set("Content-Type", "application/json")

		if r.URL.Query().Get("cursor") == nextCursor {
			_, _ = w.Write([]byte(lastPage))
			return
		}

		_, _ = w.Write([]byte(firstPage))
	}))

	t.Cleanup(srv.Close)

	return srv, &queries
}

// pageNumberLimit is the page size every pageNumberServer envelope echoes; the
// tests that drive it list with Limit 2.
const pageNumberLimit = 2

// pageNumberServer answers the way the page-numbered CRM listings (holders,
// instruments, accounts by holder) do: the page query param selects
// pageItems[page-1] (page 1 when absent), a page past the last answers an empty
// page, and cursor is ignored. Every envelope carries limit and page and never
// next_cursor or total. Each entry of pageItems is the JSON array of that
// page's items, and every page is sized pageNumberLimit. It records the query
// of every request and fails the test past four requests, so an iterator that
// never stops fails fast instead of hanging.
func pageNumberServer(t *testing.T, pageItems ...string) (*httptest.Server, *[]url.Values) {
	t.Helper()

	var queries []url.Values

	srv := httptest.NewServer(pageNumberHandler(t, &queries, pageItems...))
	t.Cleanup(srv.Close)

	return srv, &queries
}

// pageNumberHandler is the handler behind pageNumberServer, for tests that wrap
// it to record more than the query.
func pageNumberHandler(t *testing.T, queries *[]url.Values, pageItems ...string) http.Handler {
	t.Helper()

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*queries = append(*queries, r.URL.Query())
		if len(*queries) > 4 {
			t.Errorf("infinite loop: iterator did not terminate, queries=%v", *queries)
			http.Error(w, "too many requests", http.StatusInternalServerError)

			return
		}

		page := 1
		if raw := r.URL.Query().Get("page"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 {
				http.Error(w, "invalid page", http.StatusBadRequest)
				return
			}

			page = n
		}

		items := "[]"
		if page <= len(pageItems) {
			items = pageItems[page-1]
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":` + items + `,"limit":` + strconv.Itoa(pageNumberLimit) + `,"page":` + strconv.Itoa(page) + `}`))
	})
}

// assertEveryPageCarries checks a two-page walk: exactly two requests, each
// carrying key=value, the second carrying the cursor the first page returned.
func assertEveryPageCarries(t *testing.T, queries []url.Values, key, value, wantCursor string) {
	t.Helper()

	if len(queries) != 2 {
		t.Fatalf("requests = %d, want 2", len(queries))
	}

	for i, query := range queries {
		if got := query.Get(key); got != value {
			t.Fatalf("request %d %s = %q, want %q", i+1, key, got, value)
		}
	}

	if got := queries[1].Get("cursor"); got != wantCursor {
		t.Fatalf("second request cursor = %q, want the first page's next_cursor %q", got, wantCursor)
	}
}

// drainSeq walks an iterator to its end and returns the first error it yields.
// A nil iterator yields nothing, as in CollectAll.
func drainSeq[T any](seq iter.Seq2[T, error]) error {
	if seq == nil {
		return nil
	}

	for _, err := range seq {
		if err != nil {
			return err
		}
	}

	return nil
}

// assertIDs compares the decoded item ids with the ids the fixture page carries.
func assertIDs(t *testing.T, got, want []string) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("decoded %d items, want %d", len(got), len(want))
	}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("item %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// idsOfPage drains a decoded page into the ids the assertions compare, guarding
// the nil dereference a failed read would otherwise cause in the extractor.
func idsOfPage[T any](page *models.ListResponse[T], err error, id func(T) string) ([]string, models.Pagination, error) {
	if err != nil {
		return nil, models.Pagination{}, err
	}

	if page == nil {
		return nil, models.Pagination{}, nil
	}

	ids := make([]string, 0, len(page.Items))
	for _, item := range page.Items {
		ids = append(ids, id(item))
	}

	return ids, page.Pagination, nil
}

// capturedV2ListByParentJSON is the page a Midaz ledger served on 2026-11-30 to
// GET /v2/.../transactions?limit=10&parent_transaction_id=<parent>: the one
// reversal a Revert created. Compacted to one line, otherwise byte for byte.
const capturedV2ListByParentJSON = `{"items":[{"id":"01a22d8c-36e5-731d-a124-09573faede3b","parentTransactionId":"01a22d8c-33ec-7828-9b9b-85b4684bd764","description":"captura 11067","status":{"code":"APPROVED","description":"APPROVED"},"amount":"1","assetCode":"BRL","debit":["@alice-11067"],"credit":["@external/BRL"],"ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","feesSkipped":false,"tracerSkipped":false,"scheme":"PIX","subType":"instant","createdAt":"2026-11-30T17:41:33.541204Z","updatedAt":"2026-11-30T17:41:33.545382Z","deletedAt":null,"operations":[{"id":"01a22d8c-36eb-7de1-ac3a-813ed4a7a02d","transactionId":"01a22d8c-36e5-731d-a124-09573faede3b","description":"captura 11067","type":"DEBIT","assetCode":"BRL","amount":{"value":"1"},"balance":{"available":"9","onHold":"1","version":13,"overdraftUsed":"0"},"balanceAfter":{"available":"8","onHold":"1","version":14,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a22d59-3c22-799d-be08-0dbb3cfb2bac","accountAlias":"@alice-11067","balanceKey":"default","balanceId":"01a22d59-3d13-7406-9bd2-382f676f616a","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","balanceAffected":true,"direction":"debit","createdAt":"2026-11-30T17:41:33.541204Z","updatedAt":"2026-11-30T17:41:33.545382Z","deletedAt":null,"metadata":{"perna":"credito"}},{"id":"01a22d8c-36eb-7de3-8597-dbafd06e04df","transactionId":"01a22d8c-36e5-731d-a124-09573faede3b","description":"captura 11067","type":"CREDIT","assetCode":"BRL","amount":{"value":"1"},"balance":{"available":"10","onHold":"0","version":12,"overdraftUsed":"0"},"balanceAfter":{"available":"9","onHold":"0","version":13,"overdraftUsed":"0"},"status":{"code":"","description":null},"accountId":"01a22d59-39c3-7147-9ff1-0e06f5e97839","accountAlias":"@external/BRL","balanceKey":"default","balanceId":"01a22d59-3b8f-791e-af57-ad05aac311b3","organizationId":"01a22d59-360f-7101-a5ab-f40526959073","ledgerId":"01a22d59-37b3-7c57-bd0a-b53f58033dcf","balanceAffected":true,"direction":"credit","createdAt":"2026-11-30T17:41:33.541204Z","updatedAt":"2026-11-30T17:41:33.545382Z","deletedAt":null,"metadata":{"perna":"debito"}}]}],"limit":10}`

// The parent the captured page was filtered by, and the reversal it served.
const (
	capturedParentTransactionID   = "01a22d8c-33ec-7828-9b9b-85b4684bd764"
	capturedReversalTransactionID = "01a22d8c-36e5-731d-a124-09573faede3b"
)

// TestV2TransactionsListFiltersByParent pins the parent-transaction filter on
// the /v2 transaction list: it reaches the wire as parent_transaction_id and the
// served reversal decodes with its parent.
func TestV2TransactionsListFiltersByParent(t *testing.T) {
	t.Run("listagem-v2-filtrada-por-pai", func(t *testing.T) {
		var query url.Values

		srv := queryCapturingServer(t, &query, capturedV2ListByParentJSON)

		opts := models.TransactionsListOpts{Filters: models.TransactionsFilters{ParentTransactionID: capturedParentTransactionID}}
		opts.Limit = 10

		page, err := newTransactionsV2Facade(newTestLedgerClient(t, srv), true).List(context.Background(), v2Org, v2Ledger, opts)
		if err != nil {
			t.Fatalf("List: %v", err)
		}

		if got := query.Get("parent_transaction_id"); got != capturedParentTransactionID {
			t.Fatalf("parent_transaction_id = %q, want %q", got, capturedParentTransactionID)
		}

		if len(page.Items) != 1 || page.Items[0].ID != capturedReversalTransactionID ||
			page.Items[0].ParentTransactionID != capturedParentTransactionID {
			t.Fatalf("items = %+v, want the served reversal with parentTransactionId %s", page.Items, capturedParentTransactionID)
		}
	})
}

// twoPageParentServer serves two cursor pages and records the
// parent_transaction_id of every request it receives.
func twoPageParentServer(t *testing.T, parents *[]string) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*parents = append(*parents, r.URL.Query().Get("parent_transaction_id"))

		w.Header().Set("Content-Type", "application/json")

		if r.URL.Query().Get("cursor") == "cur-2" {
			_, _ = w.Write([]byte(`{"items":[{"id":"t-2","amount":"1"}],"limit":1}`))
			return
		}

		_, _ = w.Write([]byte(`{"items":[{"id":"t-1","amount":"1"}],"limit":1,"next_cursor":"cur-2"}`))
	}))
	t.Cleanup(srv.Close)

	return srv
}

// TestV2TransactionsListIterationKeepsTheParentFilter pins that Pages and All
// send the parent filter on every page they request.
func TestV2TransactionsListIterationKeepsTheParentFilter(t *testing.T) {
	opts := models.TransactionsListOpts{Filters: models.TransactionsFilters{ParentTransactionID: capturedParentTransactionID}}

	iterations := []struct {
		name string
		walk func(f *transactionsV2Facade) error
	}{
		{"Pages", func(f *transactionsV2Facade) error {
			return firstSeqError(f.Pages(context.Background(), v2Org, v2Ledger, opts))
		}},
		{"All", func(f *transactionsV2Facade) error {
			return firstSeqError(f.All(context.Background(), v2Org, v2Ledger, opts))
		}},
	}

	for _, it := range iterations {
		t.Run("iteracao-v2-mantem-o-filtro/"+it.name, func(t *testing.T) {
			var parents []string

			srv := twoPageParentServer(t, &parents)

			if err := it.walk(newTransactionsV2Facade(newTestLedgerClient(t, srv), true)); err != nil {
				t.Fatalf("%s: %v", it.name, err)
			}

			if len(parents) != 2 || parents[0] != capturedParentTransactionID || parents[1] != capturedParentTransactionID {
				t.Fatalf("parent_transaction_id per request = %q, want %s on both pages", parents, capturedParentTransactionID)
			}
		})
	}
}

// rawQueryServer answers an empty page and records the raw query it received.
func rawQueryServer(t *testing.T, raw *string) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*raw = r.URL.RawQuery

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	t.Cleanup(srv.Close)

	return srv
}

// TestV2TransactionsListUnchangedWithoutParent pins that, without the parent
// filter, both transaction lists send the query they sent before.
func TestV2TransactionsListUnchangedWithoutParent(t *testing.T) {
	// The literal is what origin/develop sends for these opts: the generated
	// client encodes the query in key order, and the metadata editor re-encodes
	// it the same way.
	const want = "cursor=CUR&end_date=2026-01-31&limit=10&metadata.orderId=abc-123&sort_order=desc&start_date=2026-01-01"

	opts := models.TransactionsListOpts{Filters: models.TransactionsFilters{MetadataKey: "orderId", MetadataValue: "abc-123"}}
	opts.Limit = 10
	opts.Cursor = "CUR"
	opts.SortDirection = models.SortDescending
	opts.StartDate = "2026-01-01"
	opts.EndDate = "2026-01-31"

	surfaces := []struct {
		name string
		list func(srv *httptest.Server) error
	}{
		{"V2", func(srv *httptest.Server) error {
			_, err := newTransactionsV2Facade(newTestLedgerClient(t, srv), true).List(context.Background(), v2Org, v2Ledger, opts)
			return err
		}},
		{"V1", func(srv *httptest.Server) error {
			_, err := newTransactionsFacade(newTestLedgerClient(t, srv), true).List(context.Background(), v2Org, v2Ledger, opts)
			return err
		}},
	}

	for _, surface := range surfaces {
		t.Run("listagem-sem-filtro-inalterada/"+surface.name, func(t *testing.T) {
			var raw string

			if err := surface.list(rawQueryServer(t, &raw)); err != nil {
				t.Fatalf("List: %v", err)
			}

			if raw != want {
				t.Fatalf("query = %q, want %q", raw, want)
			}
		})
	}
}

// TestV2TransactionsListSendsDateTimeAsWritten pins that the /v2 transaction
// list sends a date-time range with the text the caller wrote.
func TestV2TransactionsListSendsDateTimeAsWritten(t *testing.T) {
	t.Run("listagem-v2-envia-data-hora-sem-alterar", func(t *testing.T) {
		var query url.Values

		opts := models.TransactionsListOpts{
			CursorListOpts: models.CursorListOpts{StartDate: "2026-12-04T20:36:00Z", EndDate: "2026-12-04T20:36:40Z"},
		}

		srv := queryCapturingServer(t, &query, `{"items":[]}`)

		if _, err := newTransactionsV2Facade(newTestLedgerClient(t, srv), true).List(context.Background(), v2Org, v2Ledger, opts); err != nil {
			t.Fatalf("List: %v", err)
		}

		assertExactQuery(t, query, map[string]string{
			"start_date": "2026-12-04T20:36:00Z",
			"end_date":   "2026-12-04T20:36:40Z",
		})
	})
}

// TestV2TransactionsListCombinesParentWithOtherNarrowing pins that the parent
// filter travels beside the metadata predicate and the cursor rather than
// replacing either: the metadata editor re-encodes the query after the
// generated client builds it, so a regression there would drop one of them.
func TestV2TransactionsListCombinesParentWithOtherNarrowing(t *testing.T) {
	t.Run("listagem-v2-filtrada-por-pai: with metadata and cursor", func(t *testing.T) {
		var query url.Values

		srv := queryCapturingServer(t, &query, `{"items":[]}`)

		opts := models.TransactionsListOpts{Filters: models.TransactionsFilters{
			ParentTransactionID: capturedParentTransactionID,
			MetadataKey:         "orderId",
			MetadataValue:       "abc-123",
		}}
		opts.Cursor = "CUR"

		if _, err := newTransactionsV2Facade(newTestLedgerClient(t, srv), true).List(context.Background(), v2Org, v2Ledger, opts); err != nil {
			t.Fatalf("List: %v", err)
		}

		assertNarrowingsOnWire(t, query, map[string]string{
			"parent_transaction_id": capturedParentTransactionID,
			"metadata.orderId":      "abc-123",
			"cursor":                "CUR",
		})
	})
}

// capturedV2LedgerListByAliasJSON is the page a local Midaz ledger served on
// 2026-12-02 to GET /v2/.../ledgers/{id}/transaction-routes?limit=10&alias=pix_out
// (capture tr-ledger-v2-listagem-com-alias): the one route with that alias, an
// organization route listed by the ledger. Compacted to one line, otherwise as
// served.
const capturedV2LedgerListByAliasJSON = `{"items":[{"id":"01a23816-8844-795e-9373-10d20c05b20c","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"Pix out","description":"Pix out route","metadata":{"channel":"pix"},"createdAt":"2026-12-02T18:48:50.50061Z","updatedAt":"2026-12-02T18:48:50.50061Z","deletedAt":null,"alias":"pix_out",` +
	`"operationRoutes":[{"id":"01a23816-880d-7b1c-9b81-97ab3ad63228","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR source","description":"TR source description","code":"TR-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.445725Z","updatedAt":"2026-12-02T18:48:50.445725Z","deletedAt":null},` +
	`{"id":"01a23816-881e-7b9d-80c8-c9998d7fcf42","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR destination","description":"TR destination description","code":"TR-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.462759Z","updatedAt":"2026-12-02T18:48:50.462759Z","deletedAt":null}],` +
	`"optionalOperationRoutes":[` + capturedOptionalOperationRouteJSON + `]}],"limit":10}`

// TestV2TransactionRoutesListFiltersByAlias pins the alias filter on the /v2
// transaction-route list by ledger: it reaches the wire as alias, exactly once,
// beside the filters the request editors carry, and the served page decodes.
func TestV2TransactionRoutesListFiltersByAlias(t *testing.T) {
	t.Run("filtro-alias-no-ledger-v2", func(t *testing.T) {
		var query url.Values

		srv := queryCapturingServer(t, &query, capturedV2LedgerListByAliasJSON)

		opts := models.TransactionRoutesListOpts{Filters: models.TransactionRoutesFilters{Alias: "pix_out"}}
		opts.Limit = 10

		page, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).List(context.Background(), v2Org, v2Ledger, opts)
		if err != nil {
			t.Fatalf("List: %v", err)
		}

		if got := query["alias"]; len(got) != 1 || got[0] != "pix_out" {
			t.Fatalf("alias = %q, want exactly one alias=pix_out", got)
		}

		if len(page.Items) != 1 || page.Items[0].ID.String() != capturedTransactionRouteID ||
			page.Items[0].Alias != "pix_out" || len(page.Items[0].OptionalOperationRoutes) != 1 {
			t.Fatalf("items = %+v, want the served route with alias pix_out and one optional route", page.Items)
		}
	})

	t.Run("filtro-alias-no-ledger-v2: beside the editor filters", func(t *testing.T) {
		var query url.Values

		srv := queryCapturingServer(t, &query, `{"items":[]}`)

		opts := models.TransactionRoutesListOpts{
			CursorListOpts: cursorOptsFixture(),
			Filters: models.TransactionRoutesFilters{
				Name: "Settlement", Status: "ACTIVE", OperationRouteID: v2UUIDB, Alias: "pix_out",
			},
		}

		if _, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).List(context.Background(), v2Org, v2Ledger, opts); err != nil {
			t.Fatalf("List: %v", err)
		}

		if got := query["alias"]; len(got) != 1 || got[0] != "pix_out" {
			t.Fatalf("alias = %q, want exactly one alias=pix_out", got)
		}

		assertNarrowingsOnWire(t, query, map[string]string{
			"limit": "5", "cursor": "cur-in", "sort_order": "asc",
			"start_date": "2025-01-01", "end_date": "2025-01-31",
			"name": "Settlement", "status": "ACTIVE", "operation_route_id": v2UUIDB,
		})
	})

	t.Run("filtro-alias-vazio-omitido", func(t *testing.T) {
		var query url.Values

		srv := queryCapturingServer(t, &query, `{"items":[]}`)

		opts := models.TransactionRoutesListOpts{Filters: models.TransactionRoutesFilters{Name: "Settlement"}}
		opts.Limit = 10

		if _, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).List(context.Background(), v2Org, v2Ledger, opts); err != nil {
			t.Fatalf("List: %v", err)
		}

		if got, ok := query["alias"]; ok {
			t.Fatalf("alias = %v, want the parameter omitted entirely when unset", got)
		}
	})
}

// twoPageAliasServer serves two cursor pages of transaction routes and records
// the alias parameters of every request it receives.
func twoPageAliasServer(t *testing.T, aliases *[][]string) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*aliases = append(*aliases, r.URL.Query()["alias"])

		w.Header().Set("Content-Type", "application/json")

		if r.URL.Query().Get("cursor") == "cur-2" {
			_, _ = w.Write([]byte(`{"items":[{"id":"` + v2UUIDB + `","alias":"pix_out"}],"limit":1}`))
			return
		}

		_, _ = w.Write([]byte(`{"items":[{"id":"` + v2UUIDA + `","alias":"pix_out"}],"limit":1,"next_cursor":"cur-2"}`))
	}))
	t.Cleanup(srv.Close)

	return srv
}

// TestV2TransactionRoutesListIterationKeepsTheAliasFilter pins that Pages and
// All send the alias filter, once, on every page they request.
func TestV2TransactionRoutesListIterationKeepsTheAliasFilter(t *testing.T) {
	opts := models.TransactionRoutesListOpts{Filters: models.TransactionRoutesFilters{Alias: "pix_out"}}

	iterations := []struct {
		name string
		walk func(f *transactionRoutesV2Facade) error
	}{
		{"Pages", func(f *transactionRoutesV2Facade) error {
			return firstSeqError(f.Pages(context.Background(), v2Org, v2Ledger, opts))
		}},
		{"All", func(f *transactionRoutesV2Facade) error {
			return firstSeqError(f.All(context.Background(), v2Org, v2Ledger, opts))
		}},
	}

	for _, it := range iterations {
		t.Run("filtro-alias-mantido-entre-paginas/"+it.name, func(t *testing.T) {
			var aliases [][]string

			srv := twoPageAliasServer(t, &aliases)

			if err := it.walk(newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true)); err != nil {
				t.Fatalf("%s: %v", it.name, err)
			}

			if len(aliases) != 2 {
				t.Fatalf("requests = %d, want 2", len(aliases))
			}

			for i, got := range aliases {
				if len(got) != 1 || got[0] != "pix_out" {
					t.Fatalf("page %d alias = %q, want exactly one alias=pix_out", i+1, got)
				}
			}
		})
	}
}

// TestV2TransactionRoutesListUnchangedWithoutAlias pins that, without the alias
// filter, the /v1 and the /v2 transaction-route lists by ledger send the query
// they sent before.
func TestV2TransactionRoutesListUnchangedWithoutAlias(t *testing.T) {
	// The literal is what origin/develop sends for these opts on both surfaces:
	// the filter editors re-encode the query in key order.
	const want = "cursor=CUR&end_date=2026-01-31&limit=10&name=Settlement&operation_route_id=" + v2UUIDB +
		"&sort_order=desc&start_date=2026-01-01&status=ACTIVE"

	opts := models.TransactionRoutesListOpts{Filters: models.TransactionRoutesFilters{
		Name: "Settlement", Status: "ACTIVE", OperationRouteID: v2UUIDB,
	}}
	opts.Limit = 10
	opts.Cursor = "CUR"
	opts.SortDirection = models.SortDescending
	opts.StartDate = "2026-01-01"
	opts.EndDate = "2026-01-31"

	surfaces := []struct {
		name string
		list func(srv *httptest.Server) error
	}{
		{"V2", func(srv *httptest.Server) error {
			_, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).List(context.Background(), v2Org, v2Ledger, opts)
			return err
		}},
		{"V1", func(srv *httptest.Server) error {
			_, err := newTransactionRoutesFacade(newTestLedgerClient(t, srv), true).List(context.Background(), v2Org, v2Ledger, opts)
			return err
		}},
	}

	for _, surface := range surfaces {
		t.Run("query-de-listagem-inalterada/"+surface.name, func(t *testing.T) {
			var raw string

			if err := surface.list(rawQueryServer(t, &raw)); err != nil {
				t.Fatalf("List: %v", err)
			}

			if raw != want {
				t.Fatalf("query = %q, want %q", raw, want)
			}
		})
	}
}

// capturedLinkRoutesListJSON is the page served to
// GET /v2/organizations/{id}/ledgers/{id}/transaction-routes?limit=10 on the
// ledger of the link captures (capture tr-ledger-list of the openspec change
// accept-transaction-route-link-object, capturas/).
const capturedLinkRoutesListJSON = `{"items":[` +
	`{"id":"01a24263-74c8-7b87-b957-627bd681a186","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Pix out links","description":"Pix out route with links","createdAt":"2026-12-04T18:49:03.94475Z","updatedAt":"2026-12-04T18:49:03.94475Z","deletedAt":null,"operationRoutes":[` +
	`{"id":"01a24263-747b-76c9-8708-cd130f0b0f19","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link source","description":"Link source description","code":"LNK-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.867443Z","updatedAt":"2026-12-04T18:49:03.867443Z","deletedAt":null,"alias":"src"},` +
	`{"id":"01a24263-7490-70e6-9bd5-b18e6c43ea73","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link destination","description":"Link destination description","code":"LNK-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.888049Z","updatedAt":"2026-12-04T18:49:03.888049Z","deletedAt":null}],"optionalOperationRoutes":[` +
	`{"id":"01a24263-749b-7992-a5e1-cd76ca7c6bb2","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link optional fee","description":"Link optional fee description","code":"LNK-FEE-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.899625Z","updatedAt":"2026-12-04T18:49:03.899625Z","deletedAt":null,"alias":"fees"}]}],"limit":10}`

// TestV2TransactionRoutesListDeliversLinkAliases pins
// leitura-alias-nas-escritas-e-na-listagem on the /v2 list by ledger: each
// listed route carries the alias of each link as served.
func TestV2TransactionRoutesListDeliversLinkAliases(t *testing.T) {
	var query url.Values

	srv := queryCapturingServer(t, &query, capturedLinkRoutesListJSON)

	opts := models.TransactionRoutesListOpts{}
	opts.Limit = 10

	page, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, srv), true).List(context.Background(), v2Org, v2Ledger, opts)
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	if got := query.Get("limit"); got != "10" {
		t.Fatalf("limit = %q, want 10", got)
	}

	if len(page.Items) != 1 || page.Items[0].ID.String() != linkCapturedRouteID {
		t.Fatalf("items = %+v, want the one served route", page.Items)
	}

	assertLinkAliases(t, &page.Items[0], map[string]string{
		linkCapturedSourceRoute: "src", linkCapturedDestRoute: "", "optional:" + linkCapturedFeeRoute: "fees",
	})
}
