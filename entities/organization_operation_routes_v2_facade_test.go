// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"errors"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

// The organization, ledger and operation routes a local Midaz ledger served on
// 2026-12-02 (openspec change expose-organization-accounting-routes,
// capturas/operation-routes-organizacao.json). Bodies are compacted to one
// line, otherwise as served.
const (
	capturedRoutesOrgID        = "01a23816-8781-7382-bf7d-7e22c431aa11"
	capturedRoutesLedgerID     = "01a23816-878e-792b-b1d4-78683a6bbf51"
	capturedOrgOperationRoute  = "01a23816-879e-7aa0-82d3-e1683e225c4d"
	capturedLedgerOpRouteID    = "01a23816-87d6-701c-857c-6c6980f948d7"
	organizationOperationRoute = "/v2/organizations/" + capturedRoutesOrgID + "/operation-routes"
)

// capturedOrgOperationRouteJSON is the 201 body of the organization-scoped
// create (capture op-org-criacao); the read that followed served the same body
// (op-org-leitura). The route carries no ledgerId.
const capturedOrgOperationRouteJSON = `{"id":"01a23816-879e-7aa0-82d3-e1683e225c4d","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"Org cash out","description":"Org cash out description","code":"ORG-OUT-001","operationType":"source","metadata":{"source":"capture"},"account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.334692Z","updatedAt":"2026-12-02T18:48:50.334692Z","deletedAt":null}`

// capturedOrgOperationRouteEditedJSON is the 200 body of the organization-scoped
// patch (capture op-org-edicao): the server merged the metadata.
const capturedOrgOperationRouteEditedJSON = `{"id":"01a23816-879e-7aa0-82d3-e1683e225c4d","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"Org cash out edited","description":"Org cash out description","code":"ORG-OUT-001","operationType":"source","metadata":{"edited":true,"source":"capture"},"account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.334692Z","updatedAt":"2026-12-02T18:48:50.365482Z","deletedAt":null}`

// capturedOrgOperationRoutesListJSON is the page served to
// GET .../operation-routes?limit=10&sort_order=asc on the organization (capture
// op-org-listagem-mistura-escopos): the organization's route, without ledgerId,
// and a route created on a ledger, with it.
const capturedOrgOperationRoutesListJSON = `{"items":[` + capturedOrgOperationRouteEditedJSON + `,` +
	`{"id":"01a23816-87d6-701c-857c-6c6980f948d7","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","ledgerId":"01a23816-878e-792b-b1d4-78683a6bbf51","title":"Ledger cash in","description":"Ledger cash in description","code":"LED-IN-001","operationType":"destination","metadata":{"source":"capture"},"account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.390004Z","updatedAt":"2026-12-02T18:48:50.390004Z","deletedAt":null}],"limit":10}`

// capturedCreateOrgOperationRouteRequestJSON is the body the ledger accepted for
// op-org-criacao. Its key order differs from the SDK's, so it is compared as
// JSON.
const capturedCreateOrgOperationRouteRequestJSON = `{"title":"Org cash out","description":"Org cash out description","code":"ORG-OUT-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"metadata":{"source":"capture"}}`

// capturedOperationRouteNotFoundJSON is the 404 body served to a read of the
// deleted organization route (capture op-org-leitura-apos-remocao). Operation
// routes answer 0101, not the transaction-route 0105.
const capturedOperationRouteNotFoundJSON = `{"type":"https://errors.lerian.studio/v1/0101","title":"Operation Route Not Found","status":404,"detail":"The provided operation route does not exist in our records. Please verify the operation route and try again.","code":"0101","entityType":"OperationRoute"}`

// capturedRouteNotFoundJSON is the 404 body the /v1 surface served to
// GET /v1/organizations/{id}/operation-routes (capture
// v1-caminho-de-organizacao-operation-routes-0484). INFERRED for a /v2 server
// older than Midaz v4.1.0, which has no organization route path either; no old
// server was exercised.
const capturedRouteNotFoundJSON = `{"code":"0484","message":"The requested route does not exist. Please verify the HTTP method and path and try again.","title":"Route Not Found"}`

// newOrgOperationRoutesFacade builds the facade over a test client with the
// given idempotency gate.
func newOrgOperationRoutesFacade(t *testing.T, srv *httptest.Server, enableIdempotency bool) *organizationOperationRoutesV2Facade {
	t.Helper()

	return newOrganizationOperationRoutesV2Facade(newTestLedgerClient(t, srv), enableIdempotency)
}

// newOrgOperationRouteCreateInput is the input op-org-criacao sent.
func newOrgOperationRouteCreateInput() *models.CreateOperationRouteInput {
	input := models.NewCreateOperationRouteInput("Org cash out", "Org cash out description", "source").
		WithAccountAlias("@cash").
		WithMetadata(map[string]any{"source": "capture"})
	input.Code = "ORG-OUT-001"

	return input
}

func TestOrganizationOperationRoutesV2_CRUD(t *testing.T) {
	t.Run("op-org-criacao", testOrgOpCriacao)

	t.Run("op-org-leitura", testOrgOpLeitura)

	t.Run("op-org-edicao", testOrgOpEdicao)

	t.Run("op-org-remocao", testOrgOpRemocao)

	t.Run("op-org-listagem", testOrgOpListagem)

	t.Run("op-org-listagem: same query as the by-ledger list", testOrgOpListagemMesmaQuery)
}

// testOrgOpCriacao is the "op-org-criacao" case of TestOrganizationOperationRoutesV2_CRUD.
func testOrgOpCriacao(t *testing.T) {
	const want = `{"title":"Org cash out","description":"Org cash out description","code":"ORG-OUT-001","operationType":"source",` +
		`"metadata":{"source":"capture"},"account":{"ruleType":"alias","validIf":"@cash"}}`

	var method, path, body string

	srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusCreated, capturedOrgOperationRouteJSON)

	route, err := newOrgOperationRoutesFacade(t, srv, true).Create(context.Background(), capturedRoutesOrgID, newOrgOperationRouteCreateInput())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if method != http.MethodPost || path != organizationOperationRoute {
		t.Fatalf("create req = %s %s, want POST %s", method, path, organizationOperationRoute)
	}

	if body != want {
		t.Fatalf("body = %q, want exactly %q", body, want)
	}

	if !sameJSON(t, body, capturedCreateOrgOperationRouteRequestJSON) {
		t.Fatalf("body = %q, want the document the ledger accepted: %q", body, capturedCreateOrgOperationRouteRequestJSON)
	}

	// The same input through the by-ledger facade sends the same body.
	var ledgerMethod, ledgerPath, ledgerBody string

	ledgerSrv := routeWriteServer(t, &ledgerMethod, &ledgerPath, &ledgerBody, "application/json", http.StatusCreated, capturedOrgOperationRouteJSON)

	if _, err := newOperationRoutesV2Facade(newTestLedgerClient(t, ledgerSrv), true).
		Create(context.Background(), capturedRoutesOrgID, capturedRoutesLedgerID, newOrgOperationRouteCreateInput()); err != nil {
		t.Fatalf("by-ledger Create: %v", err)
	}

	if body != ledgerBody {
		t.Fatalf("organization body = %q, by-ledger body = %q, want the same body", body, ledgerBody)
	}

	assertCapturedOrgOperationRoute(t, route, "Org cash out")
}

// testOrgOpLeitura is the "op-org-leitura" case of TestOrganizationOperationRoutesV2_CRUD.
func testOrgOpLeitura(t *testing.T) {
	var method, path string

	srv := readCapturingServer(t, &method, &path, capturedOrgOperationRouteJSON)

	route, err := newOrgOperationRoutesFacade(t, srv, true).Get(context.Background(), capturedRoutesOrgID, capturedOrgOperationRoute)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	if method != http.MethodGet || path != organizationOperationRoute+"/"+capturedOrgOperationRoute {
		t.Fatalf("get req = %s %s", method, path)
	}

	assertCapturedOrgOperationRoute(t, route, "Org cash out")
}

// testOrgOpEdicao is the "op-org-edicao" case of TestOrganizationOperationRoutesV2_CRUD.
func testOrgOpEdicao(t *testing.T) {
	const want = `{"metadata":{"edited":true},"title":"Org cash out edited"}`

	var method, path, body string

	srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusOK, capturedOrgOperationRouteEditedJSON)

	route, err := newOrgOperationRoutesFacade(t, srv, true).Update(context.Background(), capturedRoutesOrgID, capturedOrgOperationRoute,
		models.NewUpdateOperationRouteInput().WithTitle("Org cash out edited").WithMetadata(map[string]any{"edited": true}))
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	if method != http.MethodPatch || path != organizationOperationRoute+"/"+capturedOrgOperationRoute {
		t.Fatalf("update req = %s %s", method, path)
	}

	if body != want {
		t.Fatalf("body = %q, want exactly %q", body, want)
	}

	assertCapturedOrgOperationRoute(t, route, "Org cash out edited")

	if edited, _ := route.Metadata["edited"].(bool); !edited || route.Metadata["source"] != "capture" {
		t.Fatalf("metadata = %v, want the merged metadata the server served", route.Metadata)
	}
}

// testOrgOpRemocao is the "op-org-remocao" case of TestOrganizationOperationRoutesV2_CRUD.
func testOrgOpRemocao(t *testing.T) {
	var method, path, body string

	srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusNoContent, "")

	if err := newOrgOperationRoutesFacade(t, srv, true).Delete(context.Background(), capturedRoutesOrgID, capturedOrgOperationRoute); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	if method != http.MethodDelete || path != organizationOperationRoute+"/"+capturedOrgOperationRoute {
		t.Fatalf("delete req = %s %s", method, path)
	}
}

// testOrgOpListagem is the "op-org-listagem" case of TestOrganizationOperationRoutesV2_CRUD.
func testOrgOpListagem(t *testing.T) {
	recorder := newOrgListRecorder(t, func(url.Values) (int, string) { return http.StatusOK, capturedOrgOperationRoutesListJSON })

	page, err := newOrgOperationRoutesFacade(t, recorder.srv, true).List(context.Background(), capturedRoutesOrgID, models.OperationRoutesListOpts{
		CursorListOpts: cursorOptsFixture(),
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	query := recorder.assertListRequests(t, 1)[0]

	assertNarrowingsOnWire(t, query, map[string]string{
		"limit": "5", "cursor": "cur-in", "sort_order": "asc",
		"start_date": "2025-01-01", "end_date": "2025-01-31",
	})

	if len(page.Items) != 2 || page.Items[0].ID.String() != capturedOrgOperationRoute ||
		page.Items[1].ID.String() != capturedLedgerOpRouteID {
		t.Fatalf("items = %+v, want the two served routes in order", page.Items)
	}

	if page.Pagination.Limit != 10 || page.Pagination.NextCursor != "" {
		t.Fatalf("pagination = %+v, want limit 10 and no next cursor, as served", page.Pagination)
	}
}

// testOrgOpListagemMesmaQuery is the "op-org-listagem: same query as the by-ledger list" case of TestOrganizationOperationRoutesV2_CRUD.
func testOrgOpListagemMesmaQuery(t *testing.T) {
	opts := models.OperationRoutesListOpts{
		CursorListOpts: cursorOptsFixture(),
		Filters:        models.OperationRoutesFilters{Name: "Cashin", Status: "ACTIVE", OperationType: "source"},
	}

	var orgQuery, ledgerQuery string

	if _, err := newOrgOperationRoutesFacade(t, rawQueryServer(t, &orgQuery), true).
		List(context.Background(), capturedRoutesOrgID, opts); err != nil {
		t.Fatalf("List: %v", err)
	}

	if _, err := newOperationRoutesV2Facade(newTestLedgerClient(t, rawQueryServer(t, &ledgerQuery)), true).
		List(context.Background(), capturedRoutesOrgID, capturedRoutesLedgerID, opts); err != nil {
		t.Fatalf("by-ledger List: %v", err)
	}

	const want = "cursor=cur-in&end_date=2025-01-31&limit=5&name=Cashin&operation_type=source&sort_order=asc&start_date=2025-01-01&status=ACTIVE"
	if orgQuery != want || ledgerQuery != want {
		t.Fatalf("organization query = %q, by-ledger query = %q, want both %q", orgQuery, ledgerQuery, want)
	}
}

// assertCapturedOrgOperationRoute checks the captured organization route: its
// ids, no ledger, and the served fields.
func assertCapturedOrgOperationRoute(t *testing.T, route *models.OperationRoute, title string) {
	t.Helper()

	if route == nil {
		t.Fatal("route = nil, want the served route")
	}

	if route.ID.String() != capturedOrgOperationRoute || route.OrganizationID.String() != capturedRoutesOrgID {
		t.Fatalf("ids = %s / %s, want %s / %s", route.ID, route.OrganizationID, capturedOrgOperationRoute, capturedRoutesOrgID)
	}

	if route.LedgerID != uuid.Nil {
		t.Fatalf("LedgerID = %s, want the zero UUID for an organization route", route.LedgerID)
	}

	if route.Title != title || route.Code != "ORG-OUT-001" || route.OperationType != "source" {
		t.Fatalf("route = %+v, want title %q, code ORG-OUT-001 and type source", route, title)
	}

	if route.Account == nil || route.Account.RuleType != "alias" || route.Account.ValidIf != "@cash" {
		t.Fatalf("account = %+v, want the alias rule @cash", route.Account)
	}
}

// orgListRequest is what orgListRecorder keeps of one request.
type orgListRequest struct {
	method, path string
	query        url.Values
}

// orgListRecorder records the method, path and query of every request a list
// sends, and answers each with what respond returns for its query.
type orgListRecorder struct {
	srv *httptest.Server

	mu       sync.Mutex
	requests []orgListRequest
}

func newOrgListRecorder(t *testing.T, respond func(query url.Values) (int, string)) *orgListRecorder {
	t.Helper()

	recorder := &orgListRecorder{}

	recorder.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.mu.Lock()
		recorder.requests = append(recorder.requests, orgListRequest{r.Method, r.URL.Path, r.URL.Query()})
		recorder.mu.Unlock()

		status, body := respond(r.URL.Query())

		if status >= http.StatusBadRequest {
			w.Header().Set("Content-Type", "application/problem+json")
		} else {
			w.Header().Set("Content-Type", "application/json")
		}

		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(recorder.srv.Close)

	return recorder
}

// assertListRequests checks that exactly n requests arrived, each a GET on the
// organization operation-routes collection, and returns their queries.
func (recorder *orgListRecorder) assertListRequests(t *testing.T, n int) []url.Values {
	t.Helper()

	return recorder.assertListRequestsAt(t, "/v2/organizations/01a23816-8781-7382-bf7d-7e22c431aa11/operation-routes", n)
}

// assertListRequestsAt checks that exactly n requests arrived, each a GET on
// path, and returns their queries.
func (recorder *orgListRecorder) assertListRequestsAt(t *testing.T, path string, n int) []url.Values {
	t.Helper()

	recorder.mu.Lock()
	defer recorder.mu.Unlock()

	if len(recorder.requests) != n {
		t.Fatalf("requests = %d, want %d", len(recorder.requests), n)
	}

	queries := make([]url.Values, 0, n)

	for i, req := range recorder.requests {
		if req.method != "GET" || req.path != path {
			t.Fatalf("request %d = %s %s, want GET %s", i+1, req.method, req.path, path)
		}

		queries = append(queries, req.query)
	}

	return queries
}

// The two items the paged lists of the organization facades serve.
const (
	orgPageFirstID  = "11111111-1111-1111-1111-111111111111"
	orgPageSecondID = "22222222-2222-2222-2222-222222222222"
)

// orgOpPaginationOpts are the opts both pagination cases list with: filters
// every page must keep, beside the cursor.
func orgOpPaginationOpts() models.OperationRoutesListOpts {
	return models.OperationRoutesListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1, SortDirection: models.SortAscending},
		Filters:        models.OperationRoutesFilters{Name: "Cashin", Status: "ACTIVE", OperationType: "source"},
	}
}

// orgOpPaginationFilters is the wire form of orgOpPaginationOpts.
func orgOpPaginationFilters() map[string]string {
	return map[string]string{"limit": "1", "sort_order": "asc", "name": "Cashin", "status": "ACTIVE", "operation_type": "source"}
}

// orgTwoPages answers the first request with one item and a cursor, and the
// request carrying that cursor with the second item and no cursor.
func orgTwoPages(query url.Values) (int, string) {
	if query.Get("cursor") == "cur-2" {
		return http.StatusOK, `{"items":[{"id":"` + orgPageSecondID + `","title":"b"}],"limit":1}`
	}

	return http.StatusOK, `{"items":[{"id":"` + orgPageFirstID + `","title":"a"}],"limit":1,"next_cursor":"cur-2"}`
}

// orgPageThenRefusal answers the first request with one item and a cursor, and
// the request carrying that cursor with a 400 refusal.
func orgPageThenRefusal(query url.Values) (int, string) {
	if query.Get("cursor") == "cur-2" {
		return http.StatusBadRequest, `{"code":"0047","title":"Bad Request","status":400}`
	}

	return http.StatusOK, `{"items":[{"id":"` + orgPageFirstID + `","title":"a"}],"limit":1,"next_cursor":"cur-2"}`
}

// assertCursorChain checks that the first of two list requests carried no
// cursor and the second carried cur-2.
func assertCursorChain(t *testing.T, queries []url.Values) {
	t.Helper()

	if _, ok := queries[0]["cursor"]; ok || queries[1].Get("cursor") != "cur-2" {
		t.Fatalf("cursors = %q, %q, want none on the first request and cur-2 on the second",
			queries[0]["cursor"], queries[1].Get("cursor"))
	}
}

// countPagesUntilError drains a page iterator and returns how many pages it
// delivered and the error it ended with.
func countPagesUntilError[T any](seq iter.Seq2[*models.ListResponse[T], error]) (int, error) {
	var (
		pages   int
		iterErr error
	)

	for page, err := range seq {
		if err != nil {
			iterErr = err

			continue
		}

		if page != nil {
			pages++
		}
	}

	return pages, iterErr
}

func TestOrganizationOperationRoutesV2_Pagination(t *testing.T) {
	t.Run("org-paginas-ate-o-fim", testOrgOpPaginasAteOFim)
	t.Run("org-erro-interrompe-iteracao", testOrgOpErroInterrompeIteracao)
}

// testOrgOpPaginasAteOFim is the "org-paginas-ate-o-fim" case of
// TestOrganizationOperationRoutesV2_Pagination.
func testOrgOpPaginasAteOFim(t *testing.T) {
	recorder := newOrgListRecorder(t, orgTwoPages)

	ids, err := collectV2IDs(newOrgOperationRoutesFacade(t, recorder.srv, true).All(context.Background(), capturedRoutesOrgID, orgOpPaginationOpts()),
		func(r models.OperationRoute) string { return r.ID.String() })
	if err != nil {
		t.Fatalf("All: %v", err)
	}

	if len(ids) != 2 || ids[0] != orgPageFirstID || ids[1] != orgPageSecondID {
		t.Fatalf("ids = %v, want [%s %s]", ids, orgPageFirstID, orgPageSecondID)
	}

	queries := recorder.assertListRequests(t, 2)
	assertCursorChain(t, queries)

	for _, query := range queries {
		assertNarrowingsOnWire(t, query, orgOpPaginationFilters())
	}
}

// testOrgOpErroInterrompeIteracao is the "org-erro-interrompe-iteracao" case
// of TestOrganizationOperationRoutesV2_Pagination.
func testOrgOpErroInterrompeIteracao(t *testing.T) {
	recorder := newOrgListRecorder(t, orgPageThenRefusal)

	pages, iterErr := countPagesUntilError(newOrgOperationRoutesFacade(t, recorder.srv, true).
		Pages(context.Background(), capturedRoutesOrgID, orgOpPaginationOpts()))

	if pages != 1 || iterErr == nil {
		t.Fatalf("pages = %d, err = %v, want one page and then the error", pages, iterErr)
	}

	assertServerRefusal(t, iterErr, http.StatusBadRequest, "0047")

	queries := recorder.assertListRequests(t, 2)
	assertNarrowingsOnWire(t, queries[1], orgOpPaginationFilters())
}

func TestOrganizationOperationRoutesV2_LedgerScope(t *testing.T) {
	// The null case is DERIVED from the captured body: the server was observed
	// omitting ledgerId, not serving null.
	nullLedgerJSON := strings.Replace(capturedOrgOperationRouteJSON,
		`"organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11",`,
		`"organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","ledgerId":null,`, 1)

	t.Run("org-rota-sem-ledger: absent", func(t *testing.T) {
		testOrgOpRotaSemLedger(t, capturedOrgOperationRouteJSON, false)
	})
	t.Run("org-rota-sem-ledger: null (derived)", func(t *testing.T) {
		testOrgOpRotaSemLedger(t, nullLedgerJSON, true)
	})
	t.Run("org-lista-mistura-escopos", testOrgOpListaMisturaEscopos)
}

// testOrgOpRotaSemLedger is the "org-rota-sem-ledger" case of
// TestOrganizationOperationRoutesV2_LedgerScope, over a body with ledgerId
// absent or (derived) null.
func testOrgOpRotaSemLedger(t *testing.T, body string, null bool) {
	t.Helper()

	if null && !strings.Contains(body, `"ledgerId":null`) {
		t.Fatal("the derived body must carry ledgerId null")
	}

	var method, path string

	srv := readCapturingServer(t, &method, &path, body)

	route, err := newOrgOperationRoutesFacade(t, srv, true).Get(context.Background(), capturedRoutesOrgID, capturedOrgOperationRoute)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	if route.LedgerID != uuid.Nil || route.OrganizationID.String() != capturedRoutesOrgID {
		t.Fatalf("LedgerID = %s, OrganizationID = %s, want the zero UUID and %s",
			route.LedgerID, route.OrganizationID, capturedRoutesOrgID)
	}

	if route.Title != "Org cash out" || route.Code != "ORG-OUT-001" {
		t.Fatalf("route = %+v, want the other fields as served", route)
	}
}

// testOrgOpListaMisturaEscopos is the "org-lista-mistura-escopos" case of
// TestOrganizationOperationRoutesV2_LedgerScope.
func testOrgOpListaMisturaEscopos(t *testing.T) {
	recorder := newOrgListRecorder(t, func(url.Values) (int, string) { return http.StatusOK, capturedOrgOperationRoutesListJSON })

	page, err := newOrgOperationRoutesFacade(t, recorder.srv, true).List(context.Background(), capturedRoutesOrgID, models.OperationRoutesListOpts{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	recorder.assertListRequests(t, 1)

	if len(page.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(page.Items))
	}

	if page.Items[0].LedgerID != uuid.Nil {
		t.Fatalf("organization route LedgerID = %s, want the zero UUID", page.Items[0].LedgerID)
	}

	if page.Items[1].LedgerID.String() != capturedRoutesLedgerID {
		t.Fatalf("ledger route LedgerID = %s, want %s", page.Items[1].LedgerID, capturedRoutesLedgerID)
	}
}

// orgOperationRouteCalls is every method of the facade, called with the given
// org and route ids and a valid input.
func orgOperationRouteCalls(orgID, routeID string) []struct {
	name string
	call func(f *organizationOperationRoutesV2Facade) error
} {
	return []struct {
		name string
		call func(f *organizationOperationRoutesV2Facade) error
	}{
		{"List", func(f *organizationOperationRoutesV2Facade) error {
			_, err := f.List(context.Background(), orgID, models.OperationRoutesListOpts{})
			return err
		}},
		{"Pages", func(f *organizationOperationRoutesV2Facade) error {
			return firstSeqError(f.Pages(context.Background(), orgID, models.OperationRoutesListOpts{}))
		}},
		{"All", func(f *organizationOperationRoutesV2Facade) error {
			return firstSeqError(f.All(context.Background(), orgID, models.OperationRoutesListOpts{}))
		}},
		{"Create", func(f *organizationOperationRoutesV2Facade) error {
			_, err := f.Create(context.Background(), orgID, newOrgOperationRouteCreateInput())
			return err
		}},
		{"Get", func(f *organizationOperationRoutesV2Facade) error {
			_, err := f.Get(context.Background(), orgID, routeID)
			return err
		}},
		{"Update", func(f *organizationOperationRoutesV2Facade) error {
			_, err := f.Update(context.Background(), orgID, routeID, models.NewUpdateOperationRouteInput().WithTitle("Renamed"))
			return err
		}},
		{"Delete", func(f *organizationOperationRoutesV2Facade) error {
			return f.Delete(context.Background(), orgID, routeID)
		}},
	}
}

// assertRefusedLocally checks a local refusal: a validation error naming want
// (when set) and literally 0 requests on the server.
func assertRefusedLocally(t *testing.T, err error, requests *atomic.Int32, want string) {
	t.Helper()

	if err == nil || !sdkerrors.IsValidationError(err) {
		t.Fatalf("err = %v, want a validation error", err)
	}

	if want != "" && !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want it to name %s", err, want)
	}

	if got := requests.Load(); got != 0 {
		t.Fatalf("requests = %d, want 0", got)
	}
}

// orgRouteIDNames is how a refused route id is named: "missing required
// parameter: id" for an empty id, `id = "."` for a dot segment.
var orgRouteIDNames = map[string]string{"": "parameter: id", ".": `id = "."`, "..": `id = ".."`}

// isByIDMethod reports whether a facade method takes a route id.
func isByIDMethod(name string) bool {
	return name == "Get" || name == "Update" || name == "Delete"
}

// checkOrgOpRefused runs one call of the facade over a counting server and
// checks it is refused locally, naming want.
func checkOrgOpRefused(t *testing.T, call func(f *organizationOperationRoutesV2Facade) error, want string) {
	t.Helper()

	var requests atomic.Int32

	err := call(newOrgOperationRoutesFacade(t, countingServer(t, &requests, http.StatusOK, `{}`), true))
	assertRefusedLocally(t, err, &requests, want)
}

func TestOrganizationOperationRoutesV2_LocalRefusals(t *testing.T) {
	for _, tt := range orgOperationRouteCalls("", capturedOrgOperationRoute) {
		t.Run("org-id-de-organizacao-vazio/"+tt.name, func(t *testing.T) {
			checkOrgOpRefused(t, tt.call, "orgID")
		})
	}

	for _, routeID := range []string{"", ".", ".."} {
		for _, tt := range orgOperationRouteCalls(capturedRoutesOrgID, routeID) {
			if !isByIDMethod(tt.name) {
				continue
			}

			t.Run("org-id-de-rota-invalido/"+tt.name+"/"+routeID, func(t *testing.T) {
				checkOrgOpRefused(t, tt.call, orgRouteIDNames[routeID])
			})
		}
	}

	inputs := []struct {
		name string
		call func(f *organizationOperationRoutesV2Facade) error
	}{
		{"org-input-nulo/Create", func(f *organizationOperationRoutesV2Facade) error {
			_, err := f.Create(context.Background(), capturedRoutesOrgID, nil)
			return err
		}},
		{"org-input-nulo/Update", func(f *organizationOperationRoutesV2Facade) error {
			_, err := f.Update(context.Background(), capturedRoutesOrgID, capturedOrgOperationRoute, nil)
			return err
		}},
		{"org-update-vazio", func(f *organizationOperationRoutesV2Facade) error {
			_, err := f.Update(context.Background(), capturedRoutesOrgID, capturedOrgOperationRoute, models.NewUpdateOperationRouteInput())
			return err
		}},
	}

	for _, tt := range inputs {
		t.Run(tt.name, func(t *testing.T) {
			checkOrgOpRefused(t, tt.call, "")
		})
	}
}

// orgOperationRouteWrites is the three writes of the facade, each over ctx.
func orgOperationRouteWrites(ctx context.Context) []struct {
	name, method, path string
	call               func(f *organizationOperationRoutesV2Facade) error
} {
	return []struct {
		name, method, path string
		call               func(f *organizationOperationRoutesV2Facade) error
	}{
		{"Create", "POST", "/v2/organizations/01a23816-8781-7382-bf7d-7e22c431aa11/operation-routes", func(f *organizationOperationRoutesV2Facade) error {
			_, err := f.Create(ctx, capturedRoutesOrgID, newOrgOperationRouteCreateInput())
			return err
		}},
		{"Update", "PATCH", "/v2/organizations/01a23816-8781-7382-bf7d-7e22c431aa11/operation-routes/01a23816-879e-7aa0-82d3-e1683e225c4d", func(f *organizationOperationRoutesV2Facade) error {
			_, err := f.Update(ctx, capturedRoutesOrgID, capturedOrgOperationRoute, models.NewUpdateOperationRouteInput().WithTitle("Renamed"))
			return err
		}},
		{"Delete", "DELETE", "/v2/organizations/01a23816-8781-7382-bf7d-7e22c431aa11/operation-routes/01a23816-879e-7aa0-82d3-e1683e225c4d", func(f *organizationOperationRoutesV2Facade) error {
			return f.Delete(ctx, capturedRoutesOrgID, capturedOrgOperationRoute)
		}},
	}
}

// idempotencyWrite is what idempotencyHeaderServer records of a write.
type idempotencyWrite struct {
	method, path string
	keys         []string
}

// assertWrite checks the method and path the write was sent to.
func (got idempotencyWrite) assertWrite(t *testing.T, method, path string) {
	t.Helper()

	if got.method != method || got.path != path {
		t.Fatalf("write req = %s %s, want %s %s", got.method, got.path, method, path)
	}
}

// idempotencyHeaderServer records the method, path and X-Idempotency values of
// the last request, answers a DELETE with 204 and any other write with 200 and
// response.
func idempotencyHeaderServer(t *testing.T, got *idempotencyWrite, response string) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		*got = idempotencyWrite{method: r.Method, path: r.URL.Path, keys: r.Header.Values(idempotencyHeader)}

		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(srv.Close)

	return srv
}

// Checks of the X-Idempotency values a write sent.
func noIdempotencyKey(keys []string) bool        { return len(keys) == 0 }
func callerIdempotencyKey(keys []string) bool    { return len(keys) == 1 && keys[0] == "caller-key" }
func generatedIdempotencyKey(keys []string) bool { return len(keys) == 1 && keys[0] != "" }

// checkOrgWriteKeys runs one write against idempotencyHeaderServer answering
// response, and checks its method, path and X-Idempotency values with keysOK.
func checkOrgWriteKeys(t *testing.T, response, method, path string, write func(srv *httptest.Server) error,
	keysOK func([]string) bool, want string,
) {
	t.Helper()

	var got idempotencyWrite

	if err := write(idempotencyHeaderServer(t, &got, response)); err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}

	got.assertWrite(t, method, path)

	if !keysOK(got.keys) {
		t.Fatalf("X-Idempotency = %q, want %s", got.keys, want)
	}
}

func TestOrganizationOperationRoutesV2_Idempotency(t *testing.T) {
	for _, tt := range orgOperationRouteWrites(context.Background()) {
		t.Run("org-escrita-sem-chave-por-padrao/"+tt.name, func(t *testing.T) {
			checkOrgWriteKeys(t, capturedOrgOperationRouteJSON, tt.method, tt.path, func(srv *httptest.Server) error {
				return tt.call(newOrgOperationRoutesFacade(t, srv, false))
			}, noIdempotencyKey, "the header absent")
		})
	}

	for _, tt := range orgOperationRouteWrites(sdkctx.WithIdempotencyKey(context.Background(), "caller-key")) {
		t.Run("org-escrita-com-chave-do-contexto/"+tt.name, func(t *testing.T) {
			checkOrgWriteKeys(t, capturedOrgOperationRouteJSON, tt.method, tt.path, func(srv *httptest.Server) error {
				return tt.call(newOrgOperationRoutesFacade(t, srv, false))
			}, callerIdempotencyKey, "exactly caller-key")
		})
	}

	for _, tt := range orgOperationRouteWrites(context.Background()) {
		t.Run("org-escrita-com-idempotencia-ligada/"+tt.name, func(t *testing.T) {
			checkOrgWriteKeys(t, capturedOrgOperationRouteJSON, tt.method, tt.path, func(srv *httptest.Server) error {
				return tt.call(newOrgOperationRoutesFacade(t, srv, true))
			}, generatedIdempotencyKey, "one generated key")
		})
	}
}

// newRetryingOrgOperationRoutesFacade builds the facade over a client like
// newTestLedgerClient's but with the SDK's default retry policy and short
// delays, so a test can see whether a refusal is resent.
func newRetryingOrgOperationRoutesFacade(t *testing.T, srv *httptest.Server) *organizationOperationRoutesV2Facade {
	t.Helper()

	return newOrganizationOperationRoutesV2Facade(newRetryingTestLedgerClient(t, srv), true)
}

// newRetryingTestLedgerClient is newTestLedgerClient with the SDK's default
// retry policy and short delays.
func newRetryingTestLedgerClient(t *testing.T, srv *httptest.Server) *genledger.ClientWithResponses {
	t.Helper()

	options := *retry.DefaultOptions()
	options.InitialDelay = time.Millisecond
	options.MaxDelay = time.Millisecond

	planes, err := newPlaneClients(planeClientsConfig{
		ledgerURL: srv.URL,
		tracerURL: srv.URL + "/v1",
		auth: authRoundTripperConfig{
			tokenProvider: func(context.Context) (string, error) { return "tok-1", nil },
		},
		httpClient:   srv.Client(),
		retryOptions: options,
	})
	if err != nil {
		t.Fatalf("newPlaneClients: %v", err)
	}

	return planes.Ledger
}

func TestOrganizationOperationRoutesV2_ServerRefusals(t *testing.T) {
	t.Run("org-rota-inexistente", func(t *testing.T) {
		var requests atomic.Int32

		srv := countingServer(t, &requests, http.StatusNotFound, capturedOperationRouteNotFoundJSON)

		_, err := newOrgOperationRoutesFacade(t, srv, true).Get(context.Background(), capturedRoutesOrgID, capturedOrgOperationRoute)
		if !sdkerrors.IsNotFoundError(err) {
			t.Fatalf("err = %v, want a not-found error", err)
		}

		assertServerRefusal(t, err, http.StatusNotFound, "0101")

		if got := requests.Load(); got != 1 {
			t.Fatalf("requests = %d, want 1", got)
		}
	})

	// The 0484 body is the /v1 answer to the organization path, INFERRED as what
	// a /v2 server older than Midaz v4.1.0 answers; see capturedRouteNotFoundJSON.
	// Under the default retry policy, which does not list 404 as retryable, this
	// proves the 404 is passed through with its code and not retried.
	for _, tt := range orgOperationRouteWrites(context.Background()) {
		t.Run("org-servidor-sem-a-rota/"+tt.name, func(t *testing.T) {
			var requests atomic.Int32

			srv := countingServer(t, &requests, http.StatusNotFound, capturedRouteNotFoundJSON)

			err := tt.call(newRetryingOrgOperationRoutesFacade(t, srv))
			assertServerRefusal(t, err, http.StatusNotFound, "0484")

			if got := requests.Load(); got != 1 {
				t.Fatalf("requests = %d, want 1: the 404 must be passed through, not retried", got)
			}
		})
	}
}

// assertServerRefusal checks that err is the SDK error carrying the served
// status and code.
func assertServerRefusal(t *testing.T, err error, status int, code string) {
	t.Helper()

	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("err = %T %v, want *errors.Error", err, err)
	}

	if sdkerrors.GetStatusCode(err) != status || sdkErr.APICode != code {
		t.Fatalf("status = %d, code = %q, want %d and %q", sdkerrors.GetStatusCode(err), sdkErr.APICode, status, code)
	}
}
