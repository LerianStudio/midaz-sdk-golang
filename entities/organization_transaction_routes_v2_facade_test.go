// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

// The organization transaction-route collection path of the captured
// organization, written out.
const organizationTransactionRoutesPath = "/v2/organizations/01a23816-8781-7382-bf7d-7e22c431aa11/transaction-routes"

// capturedOrgPixOutListItemJSON is the pix_out route as the organization lists
// served it (captures tr-org-listagem-sem-alias and tr-org-listagem-com-alias):
// no ledgerId, the alias, the required routes and the optional route.
const capturedOrgPixOutListItemJSON = `{"id":"01a23816-8844-795e-9373-10d20c05b20c","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"Pix out","description":"Pix out route","metadata":{"channel":"pix"},"createdAt":"2026-12-02T18:48:50.50061Z","updatedAt":"2026-12-02T18:48:50.50061Z","deletedAt":null,"alias":"pix_out",` +
	`"operationRoutes":[{"id":"01a23816-880d-7b1c-9b81-97ab3ad63228","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR source","description":"TR source description","code":"TR-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.445725Z","updatedAt":"2026-12-02T18:48:50.445725Z","deletedAt":null},` +
	`{"id":"01a23816-881e-7b9d-80c8-c9998d7fcf42","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR destination","description":"TR destination description","code":"TR-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.462759Z","updatedAt":"2026-12-02T18:48:50.462759Z","deletedAt":null}],` +
	`"optionalOperationRoutes":[` + capturedOptionalOperationRouteJSON + `]}`

// capturedOrgTransactionRoutesListJSON is the page served to
// GET .../transaction-routes?limit=10&sort_order=asc on the organization
// (capture tr-org-listagem-sem-alias): the organization's route, without
// ledgerId, and a route created on a ledger, with it.
const capturedOrgTransactionRoutesListJSON = `{"items":[` + capturedOrgPixOutListItemJSON + `,` +
	`{"id":"01a23816-8873-7eac-a7d1-7673fe4c13c2","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","ledgerId":"01a23816-878e-792b-b1d4-78683a6bbf51","title":"Ledger route","description":"Ledger scoped route","metadata":{"scope":"ledger"},"createdAt":"2026-12-02T18:48:50.547959Z","updatedAt":"2026-12-02T18:48:50.547959Z","deletedAt":null,` +
	`"operationRoutes":[{"id":"01a23816-880d-7b1c-9b81-97ab3ad63228","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR source","description":"TR source description","code":"TR-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.445725Z","updatedAt":"2026-12-02T18:48:50.445725Z","deletedAt":null},` +
	`{"id":"01a23816-881e-7b9d-80c8-c9998d7fcf42","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR destination","description":"TR destination description","code":"TR-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.462759Z","updatedAt":"2026-12-02T18:48:50.462759Z","deletedAt":null}],` +
	`"optionalOperationRoutes":[]}],"limit":10}`

// capturedOrgTransactionRoutesByAliasJSON is the page served to
// GET .../transaction-routes?limit=10&alias=pix_out on the organization
// (capture tr-org-listagem-com-alias).
const capturedOrgTransactionRoutesByAliasJSON = `{"items":[` + capturedOrgPixOutListItemJSON + `],"limit":10}`

// capturedOrgTransactionRoutesUnknownAliasJSON is the page served to
// GET .../transaction-routes?limit=10&alias=nao_existe on the organization
// (capture tr-org-listagem-alias-inexistente).
const capturedOrgTransactionRoutesUnknownAliasJSON = `{"items":[],"limit":10}`

// capturedTransactionRouteNotFoundJSON is the 404 body served to a read of the
// deleted organization route (capture tr-org-leitura-apos-remocao-0105).
const capturedTransactionRouteNotFoundJSON = `{"type":"https://errors.lerian.studio/v1/0105","title":"Transaction Route Not Found","status":404,"detail":"The provided transaction route does not exist in our records. Please verify the transaction route and try again.","code":"0105","entityType":"TransactionRoute"}`

// capturedRouteAliasImmutableJSON is the 422 body served to a patch that
// changed the alias already set (capture tr-org-edicao-troca-alias-0584).
const capturedRouteAliasImmutableJSON = `{"type":"https://errors.lerian.studio/v1/0584","title":"Route Alias Immutable","status":422,"detail":"The alias of the transaction route is already set and cannot be changed or removed. To rename the alias of a linked operation route, unlink it in one update and link it again with the new alias in another.","code":"0584","entityType":"TransactionRoute"}`

// capturedUnexpectedAliasFieldJSON is the 400 body the /v1 surface served to a
// create with alias (capture tr-v1-criacao-com-alias-0053). INFERRED as what a
// /v2 server older than Midaz v4.5.0 answers; no old server was exercised.
const capturedUnexpectedAliasFieldJSON = `{"title":"Unexpected Fields in the Request","message":"The request body contains more fields than expected. Please send only the allowed fields as per the documentation. The unexpected fields are listed in the fields object.","code":"0053","fields":{"alias":"v1_alias"}}`

// newOrgTransactionRoutesFacade builds the facade over a test client with the
// given idempotency gate.
func newOrgTransactionRoutesFacade(t *testing.T, srv *httptest.Server, enableIdempotency bool) *organizationTransactionRoutesV2Facade {
	t.Helper()

	return newOrganizationTransactionRoutesV2Facade(newTestLedgerClient(t, srv), enableIdempotency)
}

// newOrgTransactionRouteCreateInput is the input the captured create sent:
// alias, two required routes, one optional route and metadata.
func newOrgTransactionRouteCreateInput() *models.CreateTransactionRouteInput {
	return models.NewCreateTransactionRouteInput("Pix out", "Pix out route",
		[]string{capturedSourceOperationRoute, capturedDestinationOpRoute}).
		WithMetadata(map[string]any{"channel": "pix"}).
		WithAlias("pix_out").
		WithOptionalOperationRoutes([]uuid.UUID{uuid.MustParse(capturedOptionalOpRoute)})
}

// assertCapturedPixOutRoute checks the captured organization route: ids, no
// ledger, alias and the optional route as served.
func assertCapturedPixOutRoute(t *testing.T, route *models.TransactionRoute, title string, optional int) {
	t.Helper()

	if route == nil {
		t.Fatal("route = nil, want the served route")
	}

	if route.ID.String() != capturedTransactionRouteID || route.OrganizationID.String() != capturedRoutesOrgID {
		t.Fatalf("ids = %s / %s, want %s / %s", route.ID, route.OrganizationID, capturedTransactionRouteID, capturedRoutesOrgID)
	}

	if route.LedgerID != uuid.Nil {
		t.Fatalf("LedgerID = %s, want the zero UUID for an organization route", route.LedgerID)
	}

	if route.Title != title || route.Alias != "pix_out" || len(route.OperationRoutes) != 2 {
		t.Fatalf("route = %+v, want title %q, alias pix_out and two required routes", route, title)
	}

	if len(route.OptionalOperationRoutes) != optional {
		t.Fatalf("optional routes = %+v, want %d", route.OptionalOperationRoutes, optional)
	}

	if optional == 1 {
		got := route.OptionalOperationRoutes[0]
		if got.ID.String() != capturedOptionalOpRoute || got.Title != "TR optional fee" || got.Code != "TR-OPT-001" || got.OperationType != "source" {
			t.Fatalf("optional route = %+v, want the served TR-OPT-001", got)
		}
	}
}

func TestOrganizationTransactionRoutesV2_CRUD(t *testing.T) {
	t.Run("tr-org-criacao, opcionais-na-criacao e alias-na-criacao", testOrgTrCriacao)

	t.Run("tr-org-leitura, opcionais-lidas e alias-lido", testOrgTrLeitura)

	t.Run("tr-org-edicao e opcionais-limpas-na-edicao", testOrgTrEdicao)

	t.Run("tr-org-remocao", testOrgTrRemocao)

	t.Run("tr-org-listagem", testOrgTrListagem)

	t.Run("tr-org-listagem: same query as the by-ledger list", testOrgTrListagemMesmaQuery)
}

// testOrgTrCriacao is the "tr-org-criacao, opcionais-na-criacao e alias-na-criacao" case of TestOrganizationTransactionRoutesV2_CRUD.
func testOrgTrCriacao(t *testing.T) {
	const want = `{"title":"Pix out","description":"Pix out route","metadata":{"channel":"pix"},` +
		`"operationRoutes":["01a23816-880d-7b1c-9b81-97ab3ad63228","01a23816-881e-7b9d-80c8-c9998d7fcf42"],` +
		`"alias":"pix_out","optionalOperationRoutes":["01a23816-8833-7057-9388-76cc64f4bb0d"]}`

	var method, path, body string

	srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusCreated, capturedCreatedTransactionRouteJSON)

	route, err := newOrgTransactionRoutesFacade(t, srv, true).Create(context.Background(), capturedRoutesOrgID, newOrgTransactionRouteCreateInput())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if method != "POST" || path != organizationTransactionRoutesPath {
		t.Fatalf("create req = %s %s, want POST %s", method, path, organizationTransactionRoutesPath)
	}

	if body != want {
		t.Fatalf("body = %q, want exactly %q", body, want)
	}

	if !sameJSON(t, body, capturedCreateTransactionRouteRequestJSON) {
		t.Fatalf("body = %q, want the document the ledger accepted: %q", body, capturedCreateTransactionRouteRequestJSON)
	}

	// The same input through the by-ledger facade sends the same body.
	var ledgerMethod, ledgerPath, ledgerBody string

	ledgerSrv := routeWriteServer(t, &ledgerMethod, &ledgerPath, &ledgerBody, "application/json", http.StatusCreated, capturedCreatedTransactionRouteJSON)

	if _, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, ledgerSrv), true).
		Create(context.Background(), capturedRoutesOrgID, capturedRoutesLedgerID, newOrgTransactionRouteCreateInput()); err != nil {
		t.Fatalf("by-ledger Create: %v", err)
	}

	if body != ledgerBody {
		t.Fatalf("organization body = %q, by-ledger body = %q, want the same body", body, ledgerBody)
	}

	assertCapturedPixOutRoute(t, route, "Pix out", 1)
}

// testOrgTrLeitura is the "tr-org-leitura, opcionais-lidas e alias-lido" case of TestOrganizationTransactionRoutesV2_CRUD.
func testOrgTrLeitura(t *testing.T) {
	var method, path string

	srv := readCapturingServer(t, &method, &path, capturedCreatedTransactionRouteJSON)

	route, err := newOrgTransactionRoutesFacade(t, srv, true).Get(context.Background(), capturedRoutesOrgID, capturedTransactionRouteID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	if method != "GET" || path != organizationTransactionRoutesPath+"/01a23816-8844-795e-9373-10d20c05b20c" {
		t.Fatalf("get req = %s %s", method, path)
	}

	assertCapturedPixOutRoute(t, route, "Pix out", 1)
}

// testOrgTrEdicao is the "tr-org-edicao e opcionais-limpas-na-edicao" case of TestOrganizationTransactionRoutesV2_CRUD.
func testOrgTrEdicao(t *testing.T) {
	var method, path, body string

	srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusOK, capturedClearedTransactionRouteJSON)

	route, err := newOrgTransactionRoutesFacade(t, srv, true).Update(context.Background(), capturedRoutesOrgID, capturedTransactionRouteID,
		models.NewUpdateTransactionRouteInput().WithTitle("Pix out edited").WithOptionalOperationRoutes([]uuid.UUID{}))
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	if method != "PATCH" || path != organizationTransactionRoutesPath+"/01a23816-8844-795e-9373-10d20c05b20c" {
		t.Fatalf("update req = %s %s", method, path)
	}

	const want = `{"title":"Pix out edited","optionalOperationRoutes":[]}`
	if body != want {
		t.Fatalf("body = %q, want exactly %q", body, want)
	}

	if !sameJSON(t, body, capturedClearOptionalRoutesRequestJSON) {
		t.Fatalf("body = %q, want the document the ledger accepted: %q", body, capturedClearOptionalRoutesRequestJSON)
	}

	assertCapturedPixOutRoute(t, route, "Pix out edited", 0)
}

// testOrgTrRemocao is the "tr-org-remocao" case of TestOrganizationTransactionRoutesV2_CRUD.
func testOrgTrRemocao(t *testing.T) {
	var method, path, body string

	srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusNoContent, "")

	if err := newOrgTransactionRoutesFacade(t, srv, true).Delete(context.Background(), capturedRoutesOrgID, capturedTransactionRouteID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	if method != "DELETE" || path != organizationTransactionRoutesPath+"/01a23816-8844-795e-9373-10d20c05b20c" {
		t.Fatalf("delete req = %s %s", method, path)
	}
}

// testOrgTrListagem is the "tr-org-listagem" case of TestOrganizationTransactionRoutesV2_CRUD.
func testOrgTrListagem(t *testing.T) {
	recorder := newOrgListRecorder(t, func(url.Values) (int, string) { return http.StatusOK, capturedOrgTransactionRoutesListJSON })

	page, err := newOrgTransactionRoutesFacade(t, recorder.srv, true).List(context.Background(), capturedRoutesOrgID, models.TransactionRoutesListOpts{
		CursorListOpts: cursorOptsFixture(),
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	query := recorder.assertListRequestsAt(t, organizationTransactionRoutesPath, 1)[0]

	assertNarrowingsOnWire(t, query, map[string]string{
		"limit": "5", "cursor": "cur-in", "sort_order": "asc",
		"start_date": "2025-01-01", "end_date": "2025-01-31",
	})

	if len(page.Items) != 2 || page.Items[0].ID.String() != capturedTransactionRouteID ||
		page.Items[1].ID.String() != "01a23816-8873-7eac-a7d1-7673fe4c13c2" {
		t.Fatalf("items = %+v, want the two served routes in order", page.Items)
	}

	if page.Pagination.Limit != 10 || page.Pagination.NextCursor != "" {
		t.Fatalf("pagination = %+v, want limit 10 and no next cursor, as served", page.Pagination)
	}
}

// testOrgTrListagemMesmaQuery is the "tr-org-listagem: same query as the by-ledger list" case of TestOrganizationTransactionRoutesV2_CRUD.
func testOrgTrListagemMesmaQuery(t *testing.T) {
	opts := models.TransactionRoutesListOpts{
		CursorListOpts: cursorOptsFixture(),
		Filters: models.TransactionRoutesFilters{
			Name: "Settlement", Status: "ACTIVE", OperationRouteID: capturedSourceOperationRoute, Alias: "pix_out",
		},
	}

	var orgQuery, ledgerQuery string

	if _, err := newOrgTransactionRoutesFacade(t, rawQueryServer(t, &orgQuery), true).
		List(context.Background(), capturedRoutesOrgID, opts); err != nil {
		t.Fatalf("List: %v", err)
	}

	if _, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, rawQueryServer(t, &ledgerQuery)), true).
		List(context.Background(), capturedRoutesOrgID, capturedRoutesLedgerID, opts); err != nil {
		t.Fatalf("by-ledger List: %v", err)
	}

	const want = "alias=pix_out&cursor=cur-in&end_date=2025-01-31&limit=5&name=Settlement" +
		"&operation_route_id=01a23816-880d-7b1c-9b81-97ab3ad63228&sort_order=asc&start_date=2025-01-01&status=ACTIVE"
	if orgQuery != want || ledgerQuery != want {
		t.Fatalf("organization query = %q, by-ledger query = %q, want both %q", orgQuery, ledgerQuery, want)
	}
}

func TestOrganizationTransactionRoutesV2_AliasAndOptionalRoutes(t *testing.T) {
	refused := []struct {
		name string
		call func(f *organizationTransactionRoutesV2Facade) error
	}{
		{"alias-invalido-recusado/Create", func(f *organizationTransactionRoutesV2Facade) error {
			_, err := f.Create(context.Background(), capturedRoutesOrgID, newOrgTransactionRouteCreateInput().WithAlias("pix out"))
			return err
		}},
		{"alias-invalido-recusado/Update", func(f *organizationTransactionRoutesV2Facade) error {
			_, err := f.Update(context.Background(), capturedRoutesOrgID, capturedTransactionRouteID,
				models.NewUpdateTransactionRouteInput().WithAlias("01a23816-8844-795e-9373-10d20c05b20c"))
			return err
		}},
	}

	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32

			err := tt.call(newOrgTransactionRoutesFacade(t, countingServer(t, &requests, http.StatusOK, `{}`), true))
			if err == nil || !sdkerrors.IsValidationError(err) || !strings.Contains(err.Error(), "alias") {
				t.Fatalf("err = %v, want a validation error naming alias", err)
			}

			if got := requests.Load(); got != 0 {
				t.Fatalf("requests = %d, want 0", got)
			}
		})
	}

	t.Run("alias-imutavel-repassado", func(t *testing.T) {
		var requests atomic.Int32

		srv := countingServer(t, &requests, http.StatusUnprocessableEntity, capturedRouteAliasImmutableJSON)

		_, err := newOrgTransactionRoutesFacade(t, srv, true).Update(context.Background(), capturedRoutesOrgID, capturedTransactionRouteID,
			models.NewUpdateTransactionRouteInput().WithAlias("pix_in"))
		assertServerRefusal(t, err, http.StatusUnprocessableEntity, "0584")

		if got := requests.Load(); got != 1 {
			t.Fatalf("requests = %d, want 1", got)
		}
	})

	// The 0053 body is the /v1 answer to a body with alias, INFERRED as what a
	// /v2 server older than Midaz v4.5.0 answers. Under the default retry
	// policy, which does not list 400 as retryable, this proves that a Create
	// carrying alias gets the 400 with its code passed through and is sent once.
	t.Run("servidor-sem-os-campos", func(t *testing.T) {
		var requests atomic.Int32

		srv := countingServer(t, &requests, http.StatusBadRequest, capturedUnexpectedAliasFieldJSON)

		_, err := newOrganizationTransactionRoutesV2Facade(newRetryingTestLedgerClient(t, srv), true).
			Create(context.Background(), capturedRoutesOrgID, newOrgTransactionRouteCreateInput())
		assertServerRefusal(t, err, http.StatusBadRequest, "0053")

		if got := requests.Load(); got != 1 {
			t.Fatalf("requests = %d, want 1: the 400 must be passed through, not resent", got)
		}
	})
}

func TestOrganizationTransactionRoutesV2_AliasFilter(t *testing.T) {
	t.Run("filtro-alias-na-organizacao", testOrgTrFiltroAliasNaOrganizacao)

	t.Run("filtro-alias-vazio-omitido", testOrgTrFiltroAliasVazioOmitido)

	t.Run("filtro-alias-sem-resultado", testOrgTrFiltroAliasSemResultado)
}

// testOrgTrFiltroAliasNaOrganizacao is the "filtro-alias-na-organizacao" case of TestOrganizationTransactionRoutesV2_AliasFilter.
func testOrgTrFiltroAliasNaOrganizacao(t *testing.T) {
	recorder := newOrgListRecorder(t, func(url.Values) (int, string) { return http.StatusOK, capturedOrgTransactionRoutesByAliasJSON })

	opts := models.TransactionRoutesListOpts{Filters: models.TransactionRoutesFilters{Alias: "pix_out"}}
	opts.Limit = 10

	page, err := newOrgTransactionRoutesFacade(t, recorder.srv, true).List(context.Background(), capturedRoutesOrgID, opts)
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	query := recorder.assertListRequestsAt(t, organizationTransactionRoutesPath, 1)[0]

	if got := query["alias"]; len(got) != 1 || got[0] != "pix_out" {
		t.Fatalf("alias = %q, want exactly one alias=pix_out", got)
	}

	if len(page.Items) != 1 || page.Items[0].Alias != "pix_out" || page.Items[0].ID.String() != capturedTransactionRouteID {
		t.Fatalf("items = %+v, want the served pix_out route", page.Items)
	}
}

// testOrgTrFiltroAliasVazioOmitido is the "filtro-alias-vazio-omitido" case of TestOrganizationTransactionRoutesV2_AliasFilter.
func testOrgTrFiltroAliasVazioOmitido(t *testing.T) {
	recorder := newOrgListRecorder(t, func(url.Values) (int, string) { return http.StatusOK, capturedOrgTransactionRoutesListJSON })

	opts := models.TransactionRoutesListOpts{Filters: models.TransactionRoutesFilters{Name: "Settlement"}}
	opts.Limit = 10

	if _, err := newOrgTransactionRoutesFacade(t, recorder.srv, true).List(context.Background(), capturedRoutesOrgID, opts); err != nil {
		t.Fatalf("List: %v", err)
	}

	query := recorder.assertListRequestsAt(t, organizationTransactionRoutesPath, 1)[0]

	if got, ok := query["alias"]; ok {
		t.Fatalf("alias = %v, want the parameter omitted entirely when unset", got)
	}
}

// testOrgTrFiltroAliasSemResultado is the "filtro-alias-sem-resultado" case of TestOrganizationTransactionRoutesV2_AliasFilter.
func testOrgTrFiltroAliasSemResultado(t *testing.T) {
	recorder := newOrgListRecorder(t, func(url.Values) (int, string) {
		return http.StatusOK, capturedOrgTransactionRoutesUnknownAliasJSON
	})

	opts := models.TransactionRoutesListOpts{Filters: models.TransactionRoutesFilters{Alias: "nao_existe"}}
	opts.Limit = 10

	page, err := newOrgTransactionRoutesFacade(t, recorder.srv, true).List(context.Background(), capturedRoutesOrgID, opts)
	if err != nil {
		t.Fatalf("List: %v, want nil", err)
	}

	if got := recorder.assertListRequestsAt(t, organizationTransactionRoutesPath, 1)[0].Get("alias"); got != "nao_existe" {
		t.Fatalf("alias = %q, want nao_existe", got)
	}

	if page == nil || len(page.Items) != 0 {
		t.Fatalf("page = %+v, want an empty list", page)
	}
}

// orgTrPaginationOpts are the opts the pagination cases list with: filters
// every page must keep, beside the cursor; the alias among them.
func orgTrPaginationOpts() models.TransactionRoutesListOpts {
	return models.TransactionRoutesListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 1, SortDirection: models.SortAscending},
		Filters: models.TransactionRoutesFilters{
			Name: "Settlement", Status: "ACTIVE", OperationRouteID: capturedSourceOperationRoute, Alias: "pix_out",
		},
	}
}

// orgTrPaginationFilters is the wire form of orgTrPaginationOpts.
func orgTrPaginationFilters() map[string]string {
	return map[string]string{
		"limit": "1", "sort_order": "asc", "name": "Settlement", "status": "ACTIVE",
		"operation_route_id": "01a23816-880d-7b1c-9b81-97ab3ad63228", "alias": "pix_out",
	}
}

// orgTrTwoPages answers the first request with one route and a cursor, and the
// request carrying that cursor with the second route and no cursor.
func orgTrTwoPages(query url.Values) (int, string) {
	if query.Get("cursor") == "cur-2" {
		return http.StatusOK, `{"items":[{"id":"` + orgPageSecondID + `","alias":"pix_out"}],"limit":1}`
	}

	return http.StatusOK, `{"items":[{"id":"` + orgPageFirstID + `","alias":"pix_out"}],"limit":1,"next_cursor":"cur-2"}`
}

// assertTrTwoPages checks both requests: path, cursor, every filter, and the
// alias exactly once.
func assertTrTwoPages(t *testing.T, recorder *orgListRecorder) {
	t.Helper()

	queries := recorder.assertListRequestsAt(t, organizationTransactionRoutesPath, 2)
	assertCursorChain(t, queries)

	for i, query := range queries {
		assertNarrowingsOnWire(t, query, orgTrPaginationFilters())

		if got := query["alias"]; len(got) != 1 {
			t.Fatalf("page %d alias = %q, want exactly one", i+1, got)
		}
	}
}

func TestOrganizationTransactionRoutesV2_Pagination(t *testing.T) {
	t.Run("org-paginas-ate-o-fim", testOrgTrPaginasAteOFim)
	t.Run("filtro-alias-mantido-entre-paginas/Pages", testOrgTrFiltroAliasMantidoPages)
	t.Run("filtro-alias-mantido-entre-paginas/All", testOrgTrFiltroAliasMantidoAll)
	t.Run("org-erro-interrompe-iteracao", testOrgTrErroInterrompeIteracao)
}

// testOrgTrPaginasAteOFim is the "org-paginas-ate-o-fim" case of
// TestOrganizationTransactionRoutesV2_Pagination.
func testOrgTrPaginasAteOFim(t *testing.T) {
	recorder := newOrgListRecorder(t, orgTrTwoPages)

	ids, err := collectV2IDs(newOrgTransactionRoutesFacade(t, recorder.srv, true).All(context.Background(), capturedRoutesOrgID, orgTrPaginationOpts()),
		func(r models.TransactionRoute) string { return r.ID.String() })
	if err != nil {
		t.Fatalf("All: %v", err)
	}

	if len(ids) != 2 || ids[0] != orgPageFirstID || ids[1] != orgPageSecondID {
		t.Fatalf("ids = %v, want [%s %s]", ids, orgPageFirstID, orgPageSecondID)
	}

	assertTrTwoPages(t, recorder)
}

// testOrgTrFiltroAliasMantidoPages is the "filtro-alias-mantido-entre-paginas"
// case of TestOrganizationTransactionRoutesV2_Pagination, through Pages.
func testOrgTrFiltroAliasMantidoPages(t *testing.T) {
	recorder := newOrgListRecorder(t, orgTrTwoPages)

	if err := firstSeqError(newOrgTransactionRoutesFacade(t, recorder.srv, true).Pages(context.Background(), capturedRoutesOrgID, orgTrPaginationOpts())); err != nil {
		t.Fatalf("Pages: %v", err)
	}

	assertTrTwoPages(t, recorder)
}

// testOrgTrFiltroAliasMantidoAll is the "filtro-alias-mantido-entre-paginas"
// case of TestOrganizationTransactionRoutesV2_Pagination, through All.
func testOrgTrFiltroAliasMantidoAll(t *testing.T) {
	recorder := newOrgListRecorder(t, orgTrTwoPages)

	if err := firstSeqError(newOrgTransactionRoutesFacade(t, recorder.srv, true).All(context.Background(), capturedRoutesOrgID, orgTrPaginationOpts())); err != nil {
		t.Fatalf("All: %v", err)
	}

	assertTrTwoPages(t, recorder)
}

// testOrgTrErroInterrompeIteracao is the "org-erro-interrompe-iteracao" case
// of TestOrganizationTransactionRoutesV2_Pagination.
func testOrgTrErroInterrompeIteracao(t *testing.T) {
	recorder := newOrgListRecorder(t, orgPageThenRefusal)

	pages, iterErr := countPagesUntilError(newOrgTransactionRoutesFacade(t, recorder.srv, true).
		Pages(context.Background(), capturedRoutesOrgID, orgTrPaginationOpts()))

	if pages != 1 || iterErr == nil {
		t.Fatalf("pages = %d, err = %v, want one page and then the error", pages, iterErr)
	}

	assertServerRefusal(t, iterErr, http.StatusBadRequest, "0047")

	queries := recorder.assertListRequestsAt(t, organizationTransactionRoutesPath, 2)
	assertNarrowingsOnWire(t, queries[1], orgTrPaginationFilters())
}

func TestOrganizationTransactionRoutesV2_LedgerScope(t *testing.T) {
	// The null case is DERIVED from the captured body: the server was observed
	// omitting ledgerId, not serving null.
	nullLedgerJSON := strings.Replace(capturedCreatedTransactionRouteJSON,
		`"organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11",`,
		`"organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","ledgerId":null,`, 1)

	reads := []struct {
		name string
		body string
	}{
		{"org-rota-sem-ledger: absent", capturedCreatedTransactionRouteJSON},
		{"org-rota-sem-ledger: null (derived)", nullLedgerJSON},
	}

	for _, read := range reads {
		t.Run(read.name, func(t *testing.T) {
			if strings.Contains(read.name, "null") && !strings.Contains(read.body, `"ledgerId":null`) {
				t.Fatal("the derived body must carry ledgerId null")
			}

			var method, path string

			srv := readCapturingServer(t, &method, &path, read.body)

			route, err := newOrgTransactionRoutesFacade(t, srv, true).Get(context.Background(), capturedRoutesOrgID, capturedTransactionRouteID)
			if err != nil {
				t.Fatalf("Get: %v", err)
			}

			assertCapturedPixOutRoute(t, route, "Pix out", 1)
		})
	}

	t.Run("org-lista-mistura-escopos", func(t *testing.T) {
		recorder := newOrgListRecorder(t, func(url.Values) (int, string) { return http.StatusOK, capturedOrgTransactionRoutesListJSON })

		page, err := newOrgTransactionRoutesFacade(t, recorder.srv, true).List(context.Background(), capturedRoutesOrgID, models.TransactionRoutesListOpts{})
		if err != nil {
			t.Fatalf("List: %v", err)
		}

		recorder.assertListRequestsAt(t, organizationTransactionRoutesPath, 1)

		if len(page.Items) != 2 {
			t.Fatalf("items = %d, want 2", len(page.Items))
		}

		if page.Items[0].LedgerID != uuid.Nil {
			t.Fatalf("organization route LedgerID = %s, want the zero UUID", page.Items[0].LedgerID)
		}

		if page.Items[1].LedgerID.String() != capturedRoutesLedgerID {
			t.Fatalf("ledger route LedgerID = %s, want %s", page.Items[1].LedgerID, capturedRoutesLedgerID)
		}
	})
}

// orgTransactionRouteCalls is every method of the facade, called with the
// given org and route ids and a valid input.
func orgTransactionRouteCalls(orgID, routeID string) []struct {
	name string
	call func(f *organizationTransactionRoutesV2Facade) error
} {
	return []struct {
		name string
		call func(f *organizationTransactionRoutesV2Facade) error
	}{
		{"List", func(f *organizationTransactionRoutesV2Facade) error {
			_, err := f.List(context.Background(), orgID, models.TransactionRoutesListOpts{})
			return err
		}},
		{"Pages", func(f *organizationTransactionRoutesV2Facade) error {
			return firstSeqError(f.Pages(context.Background(), orgID, models.TransactionRoutesListOpts{}))
		}},
		{"All", func(f *organizationTransactionRoutesV2Facade) error {
			return firstSeqError(f.All(context.Background(), orgID, models.TransactionRoutesListOpts{}))
		}},
		{"Create", func(f *organizationTransactionRoutesV2Facade) error {
			_, err := f.Create(context.Background(), orgID, newOrgTransactionRouteCreateInput())
			return err
		}},
		{"Get", func(f *organizationTransactionRoutesV2Facade) error {
			_, err := f.Get(context.Background(), orgID, routeID)
			return err
		}},
		{"Update", func(f *organizationTransactionRoutesV2Facade) error {
			_, err := f.Update(context.Background(), orgID, routeID, models.NewUpdateTransactionRouteInput().WithTitle("Renamed"))
			return err
		}},
		{"Delete", func(f *organizationTransactionRoutesV2Facade) error {
			return f.Delete(context.Background(), orgID, routeID)
		}},
	}
}

// checkOrgTrRefused runs one call of the facade over a counting server and
// checks it is refused locally, naming want.
func checkOrgTrRefused(t *testing.T, call func(f *organizationTransactionRoutesV2Facade) error, want string) {
	t.Helper()

	var requests atomic.Int32

	err := call(newOrgTransactionRoutesFacade(t, countingServer(t, &requests, http.StatusOK, `{}`), true))
	assertRefusedLocally(t, err, &requests, want)
}

func TestOrganizationTransactionRoutesV2_LocalRefusals(t *testing.T) {
	for _, tt := range orgTransactionRouteCalls("", capturedTransactionRouteID) {
		t.Run("org-id-de-organizacao-vazio/"+tt.name, func(t *testing.T) {
			checkOrgTrRefused(t, tt.call, "parameter: orgID")
		})
	}

	// The id parameter is named "id" (orgRouteIDNames).
	for _, routeID := range []string{"", ".", ".."} {
		for _, tt := range orgTransactionRouteCalls(capturedRoutesOrgID, routeID) {
			if !isByIDMethod(tt.name) {
				continue
			}

			t.Run("org-id-de-rota-invalido/"+tt.name+"/"+routeID, func(t *testing.T) {
				checkOrgTrRefused(t, tt.call, orgRouteIDNames[routeID])
			})
		}
	}

	inputs := []struct {
		name string
		call func(f *organizationTransactionRoutesV2Facade) error
	}{
		{"org-input-nulo/Create", func(f *organizationTransactionRoutesV2Facade) error {
			_, err := f.Create(context.Background(), capturedRoutesOrgID, nil)
			return err
		}},
		{"org-input-nulo/Update", func(f *organizationTransactionRoutesV2Facade) error {
			_, err := f.Update(context.Background(), capturedRoutesOrgID, capturedTransactionRouteID, nil)
			return err
		}},
		{"org-update-vazio", func(f *organizationTransactionRoutesV2Facade) error {
			_, err := f.Update(context.Background(), capturedRoutesOrgID, capturedTransactionRouteID, models.NewUpdateTransactionRouteInput())
			return err
		}},
	}

	for _, tt := range inputs {
		t.Run(tt.name, func(t *testing.T) {
			checkOrgTrRefused(t, tt.call, "")
		})
	}
}

// orgTransactionRouteWrites is the three writes of the facade, each over ctx.
func orgTransactionRouteWrites(ctx context.Context) []struct {
	name, method, path string
	call               func(f *organizationTransactionRoutesV2Facade) error
} {
	return []struct {
		name, method, path string
		call               func(f *organizationTransactionRoutesV2Facade) error
	}{
		{"Create", "POST", "/v2/organizations/01a23816-8781-7382-bf7d-7e22c431aa11/transaction-routes", func(f *organizationTransactionRoutesV2Facade) error {
			_, err := f.Create(ctx, capturedRoutesOrgID, newOrgTransactionRouteCreateInput())
			return err
		}},
		{"Update", "PATCH", "/v2/organizations/01a23816-8781-7382-bf7d-7e22c431aa11/transaction-routes/01a23816-8844-795e-9373-10d20c05b20c", func(f *organizationTransactionRoutesV2Facade) error {
			_, err := f.Update(ctx, capturedRoutesOrgID, capturedTransactionRouteID, models.NewUpdateTransactionRouteInput().WithTitle("Renamed"))
			return err
		}},
		{"Delete", "DELETE", "/v2/organizations/01a23816-8781-7382-bf7d-7e22c431aa11/transaction-routes/01a23816-8844-795e-9373-10d20c05b20c", func(f *organizationTransactionRoutesV2Facade) error {
			return f.Delete(ctx, capturedRoutesOrgID, capturedTransactionRouteID)
		}},
	}
}

func TestOrganizationTransactionRoutesV2_Idempotency(t *testing.T) {
	for _, tt := range orgTransactionRouteWrites(context.Background()) {
		t.Run("org-escrita-sem-chave-por-padrao/"+tt.name, func(t *testing.T) {
			checkOrgWriteKeys(t, capturedCreatedTransactionRouteJSON, tt.method, tt.path, func(srv *httptest.Server) error {
				return tt.call(newOrgTransactionRoutesFacade(t, srv, false))
			}, noIdempotencyKey, "the header absent")
		})
	}

	for _, tt := range orgTransactionRouteWrites(sdkctx.WithIdempotencyKey(context.Background(), "caller-key")) {
		t.Run("org-escrita-com-chave-do-contexto/"+tt.name, func(t *testing.T) {
			checkOrgWriteKeys(t, capturedCreatedTransactionRouteJSON, tt.method, tt.path, func(srv *httptest.Server) error {
				return tt.call(newOrgTransactionRoutesFacade(t, srv, false))
			}, callerIdempotencyKey, "exactly caller-key")
		})
	}

	for _, tt := range orgTransactionRouteWrites(context.Background()) {
		t.Run("org-escrita-com-idempotencia-ligada/"+tt.name, func(t *testing.T) {
			checkOrgWriteKeys(t, capturedCreatedTransactionRouteJSON, tt.method, tt.path, func(srv *httptest.Server) error {
				return tt.call(newOrgTransactionRoutesFacade(t, srv, true))
			}, generatedIdempotencyKey, "one generated key")
		})
	}
}

func TestOrganizationTransactionRoutesV2_ServerRefusals(t *testing.T) {
	t.Run("org-rota-inexistente", func(t *testing.T) {
		var requests atomic.Int32

		srv := countingServer(t, &requests, http.StatusNotFound, capturedTransactionRouteNotFoundJSON)

		_, err := newOrgTransactionRoutesFacade(t, srv, true).Get(context.Background(), capturedRoutesOrgID, capturedTransactionRouteID)
		if !sdkerrors.IsNotFoundError(err) {
			t.Fatalf("err = %v, want a not-found error", err)
		}

		assertServerRefusal(t, err, http.StatusNotFound, "0105")

		if got := requests.Load(); got != 1 {
			t.Fatalf("requests = %d, want 1", got)
		}
	})

	// The 0484 body is the /v1 answer to the organization path; the /v1 surface
	// served the same body for /v1/organizations/{id}/transaction-routes
	// (capture v1-caminho-de-organizacao-transaction-routes-0484). INFERRED as
	// what a /v2 server older than Midaz v4.1.0 answers. Under the default retry
	// policy, which does not list 404 as retryable, this proves the 404 is
	// passed through with its code and not retried.
	for _, tt := range orgTransactionRouteWrites(context.Background()) {
		t.Run("org-servidor-sem-a-rota/"+tt.name, func(t *testing.T) {
			var requests atomic.Int32

			srv := countingServer(t, &requests, http.StatusNotFound, capturedRouteNotFoundJSON)

			err := tt.call(newOrganizationTransactionRoutesV2Facade(newRetryingTestLedgerClient(t, srv), true))
			assertServerRefusal(t, err, http.StatusNotFound, "0484")

			if got := requests.Load(); got != 1 {
				t.Fatalf("requests = %d, want 1: the 404 must be passed through, not retried", got)
			}
		})
	}
}

// The link captures on the organization (openspec change
// accept-transaction-route-link-object, capturas/), compacted as served.
// capturedOrgLinkCreateRequestJSON was sent byte for byte as the SDK serializes
// it (capture tr-org-create-links-corpo-sdk) and answered 201 with
// capturedOrgLinkCreatedRouteJSON; capturedOrgLinkUpdatedRouteJSON is the 200
// body of tr-org-update-links-corpo-sdk, sent with the same bytes as
// capturedLinkUpdateRequestJSON on the organization ids.
const capturedOrgLinkCreateRequestJSON = `{"title":"Org pix out links sdk","description":"Org pix out route with links","metadata":null,"operationRoutes":[` +
	`{"id":"01a24263-74a5-79f8-aa71-60a2371c62bc","alias":"src"},` +
	`{"id":"01a24263-74b3-7065-9fab-0fdcabb2f99b"},` +
	`{"id":"01a24263-74be-77ea-8e97-3f61a1e4abdd","alias":"fees","optional":true}]}`

const capturedOrgLinkCreatedRouteJSON = `{"id":"01a24268-cf52-73b4-a7f5-e32e7cc1dcfa","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org pix out links sdk","description":"Org pix out route with links","createdAt":"2026-12-04T18:54:54.802241Z","updatedAt":"2026-12-04T18:54:54.802241Z","deletedAt":null,"operationRoutes":[` +
	`{"id":"01a24263-74b3-7065-9fab-0fdcabb2f99b","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org link destination","description":"Org link destination description","code":"ORG-LNK-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.923021Z","updatedAt":"2026-12-04T18:49:03.923021Z","deletedAt":null},` +
	`{"id":"01a24263-74a5-79f8-aa71-60a2371c62bc","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org link source","description":"Org link source description","code":"ORG-LNK-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.90965Z","updatedAt":"2026-12-04T18:49:03.90965Z","deletedAt":null,"alias":"src"}],"optionalOperationRoutes":[` +
	`{"id":"01a24263-74be-77ea-8e97-3f61a1e4abdd","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org link optional fee","description":"Org link optional fee description","code":"ORG-LNK-FEE-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.934515Z","updatedAt":"2026-12-04T18:49:03.934515Z","deletedAt":null,"alias":"fees"}]}`

const capturedOrgLinkUpdateRequestJSON = `{"operationRoutes":[` +
	`{"id":"01a24263-74a5-79f8-aa71-60a2371c62bc"},` +
	`{"id":"01a24263-74b3-7065-9fab-0fdcabb2f99b","alias":"dst"}]}`

const capturedOrgLinkUpdatedRouteJSON = `{"id":"01a24263-7512-7704-80b5-3c8df7488cbf","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org pix out links","description":"Org pix out route with links","createdAt":"2026-12-04T18:49:04.018456Z","updatedAt":"2026-12-04T18:54:54.848401Z","deletedAt":null,"operationRoutes":[` +
	`{"id":"01a24263-74b3-7065-9fab-0fdcabb2f99b","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org link destination","description":"Org link destination description","code":"ORG-LNK-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.923021Z","updatedAt":"2026-12-04T18:49:03.923021Z","deletedAt":null,"alias":"dst"},` +
	`{"id":"01a24263-74a5-79f8-aa71-60a2371c62bc","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org link source","description":"Org link source description","code":"ORG-LNK-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.90965Z","updatedAt":"2026-12-04T18:49:03.90965Z","deletedAt":null,"alias":"src"}],"optionalOperationRoutes":[` +
	`{"id":"01a24263-74be-77ea-8e97-3f61a1e4abdd","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org link optional fee","description":"Org link optional fee description","code":"ORG-LNK-FEE-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.934515Z","updatedAt":"2026-12-04T18:49:03.934515Z","deletedAt":null,"alias":"fees"}]}`

// capturedOrgLinkRouteJSON is the body served to
// GET /v2/organizations/{id}/transaction-routes/{id} (capture tr-org-get).
const capturedOrgLinkRouteJSON = `{"id":"01a24263-7512-7704-80b5-3c8df7488cbf","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org pix out links","description":"Org pix out route with links","createdAt":"2026-12-04T18:49:04.018456Z","updatedAt":"2026-12-04T18:49:04.018456Z","deletedAt":null,"operationRoutes":[` +
	`{"id":"01a24263-74a5-79f8-aa71-60a2371c62bc","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org link source","description":"Org link source description","code":"ORG-LNK-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.90965Z","updatedAt":"2026-12-04T18:49:03.90965Z","deletedAt":null,"alias":"src"},` +
	`{"id":"01a24263-74b3-7065-9fab-0fdcabb2f99b","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org link destination","description":"Org link destination description","code":"ORG-LNK-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.923021Z","updatedAt":"2026-12-04T18:49:03.923021Z","deletedAt":null}],"optionalOperationRoutes":[` +
	`{"id":"01a24263-74be-77ea-8e97-3f61a1e4abdd","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org link optional fee","description":"Org link optional fee description","code":"ORG-LNK-FEE-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.934515Z","updatedAt":"2026-12-04T18:49:03.934515Z","deletedAt":null,"alias":"fees"}]}`

// capturedOrgLinkRoutesListJSON is the page served to
// GET /v2/organizations/{id}/transaction-routes?limit=10 (capture tr-org-list):
// the route created on the ledger, after its update, and the organization's
// route.
const capturedOrgLinkRoutesListJSON = `{"items":[` +
	`{"id":"01a24263-74c8-7b87-b957-627bd681a186","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Pix out links","description":"Pix out route with links","createdAt":"2026-12-04T18:49:03.94475Z","updatedAt":"2026-12-04T18:49:03.998817Z","deletedAt":null,"operationRoutes":[` +
	`{"id":"01a24263-747b-76c9-8708-cd130f0b0f19","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link source","description":"Link source description","code":"LNK-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.867443Z","updatedAt":"2026-12-04T18:49:03.867443Z","deletedAt":null,"alias":"src"},` +
	`{"id":"01a24263-7490-70e6-9bd5-b18e6c43ea73","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link destination","description":"Link destination description","code":"LNK-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.888049Z","updatedAt":"2026-12-04T18:49:03.888049Z","deletedAt":null,"alias":"dst"}],"optionalOperationRoutes":[` +
	`{"id":"01a24263-749b-7992-a5e1-cd76ca7c6bb2","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link optional fee","description":"Link optional fee description","code":"LNK-FEE-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.899625Z","updatedAt":"2026-12-04T18:49:03.899625Z","deletedAt":null,"alias":"fees"}]},` +
	`{"id":"01a24263-7512-7704-80b5-3c8df7488cbf","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org pix out links","description":"Org pix out route with links","createdAt":"2026-12-04T18:49:04.018456Z","updatedAt":"2026-12-04T18:49:04.018456Z","deletedAt":null,"operationRoutes":[` +
	`{"id":"01a24263-74a5-79f8-aa71-60a2371c62bc","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org link source","description":"Org link source description","code":"ORG-LNK-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.90965Z","updatedAt":"2026-12-04T18:49:03.90965Z","deletedAt":null,"alias":"src"},` +
	`{"id":"01a24263-74b3-7065-9fab-0fdcabb2f99b","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org link destination","description":"Org link destination description","code":"ORG-LNK-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.923021Z","updatedAt":"2026-12-04T18:49:03.923021Z","deletedAt":null}],"optionalOperationRoutes":[` +
	`{"id":"01a24263-74be-77ea-8e97-3f61a1e4abdd","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","title":"Org link optional fee","description":"Org link optional fee description","code":"ORG-LNK-FEE-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.934515Z","updatedAt":"2026-12-04T18:49:03.934515Z","deletedAt":null,"alias":"fees"}]}],"limit":10}`

// orgLinkTransactionRoutesPath is the organization transaction-route path of
// the link captures.
const orgLinkTransactionRoutesPath = "/v2/organizations/" + linkCapturedOrgID + "/transaction-routes"

// orgLinkCreatedAliases is the link aliases of the captured organization route
// as created: the destination without alias, src and the optional fees.
func orgLinkCreatedAliases() map[string]string {
	return map[string]string{
		linkCapturedOrgDestRoute: "", linkCapturedOrgSourceRoute: "src", "optional:" + linkCapturedOrgFeeRoute: "fees",
	}
}

func TestOrganizationTransactionRoutesV2_OperationRouteLinks(t *testing.T) {
	t.Run("create-links-organizacao", testOrgTrLinksCreate)

	t.Run("update-links-enviados", testOrgTrLinksUpdate)

	t.Run("leitura-alias-nas-escritas-e-na-listagem/Get", testOrgTrLinksGet)

	t.Run("leitura-alias-nas-escritas-e-na-listagem/List", testOrgTrLinksList)

	testOrgTrLinksLocalRefusals(t)
}

// testOrgTrLinksCreate is the "create-links-organizacao" case of TestOrganizationTransactionRoutesV2_OperationRouteLinks.
func testOrgTrLinksCreate(t *testing.T) {
	var method, path, body string

	srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusCreated, capturedOrgLinkCreatedRouteJSON)

	route, err := newOrgTransactionRoutesFacade(t, srv, true).Create(context.Background(), linkCapturedOrgID,
		newCapturedLinksCreateInput("Org pix out links sdk", "Org pix out route with links",
			linkCapturedOrgSourceRoute, linkCapturedOrgDestRoute, linkCapturedOrgFeeRoute))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if method != http.MethodPost || path != orgLinkTransactionRoutesPath {
		t.Fatalf("create req = %s %s, want POST %s", method, path, orgLinkTransactionRoutesPath)
	}

	// The SDK sends the same bytes the live ledger accepted.
	if body != capturedOrgLinkCreateRequestJSON {
		t.Fatalf("body = %q, want exactly %q", body, capturedOrgLinkCreateRequestJSON)
	}

	assertLinkAliases(t, route, orgLinkCreatedAliases())

	// The same input through the by-ledger facade sends the same body.
	var ledgerMethod, ledgerPath, ledgerBody string

	ledgerSrv := routeWriteServer(t, &ledgerMethod, &ledgerPath, &ledgerBody, "application/json", http.StatusCreated, capturedLinkCreatedRouteJSON)

	if _, err := newTransactionRoutesV2Facade(newTestLedgerClient(t, ledgerSrv), true).Create(context.Background(), linkCapturedOrgID, linkCapturedLedgerID,
		newCapturedLinksCreateInput("Org pix out links sdk", "Org pix out route with links",
			linkCapturedOrgSourceRoute, linkCapturedOrgDestRoute, linkCapturedOrgFeeRoute)); err != nil {
		t.Fatalf("by-ledger Create: %v", err)
	}

	if body != ledgerBody {
		t.Fatalf("organization body = %q, by-ledger body = %q, want the same body", body, ledgerBody)
	}
}

// testOrgTrLinksUpdate is the "update-links-enviados" case of TestOrganizationTransactionRoutesV2_OperationRouteLinks.
func testOrgTrLinksUpdate(t *testing.T) {
	var method, path, body string

	srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusOK, capturedOrgLinkUpdatedRouteJSON)

	route, err := newOrgTransactionRoutesFacade(t, srv, true).Update(context.Background(), linkCapturedOrgID, linkCapturedOrgRouteID,
		newCapturedLinksUpdateInput(linkCapturedOrgSourceRoute, linkCapturedOrgDestRoute))
	if err != nil {
		t.Fatalf("Update: %v", err)
	}

	if method != http.MethodPatch || path != orgLinkTransactionRoutesPath+"/"+linkCapturedOrgRouteID {
		t.Fatalf("update req = %s %s, want PATCH %s/%s", method, path, orgLinkTransactionRoutesPath, linkCapturedOrgRouteID)
	}

	if body != capturedOrgLinkUpdateRequestJSON {
		t.Fatalf("body = %q, want exactly %q", body, capturedOrgLinkUpdateRequestJSON)
	}

	assertLinkAliases(t, route, map[string]string{
		linkCapturedOrgDestRoute: "dst", linkCapturedOrgSourceRoute: "src", "optional:" + linkCapturedOrgFeeRoute: "fees",
	})
}

// testOrgTrLinksGet is the "leitura-alias-nas-escritas-e-na-listagem/Get" case of TestOrganizationTransactionRoutesV2_OperationRouteLinks.
func testOrgTrLinksGet(t *testing.T) {
	var method, path string

	srv := readCapturingServer(t, &method, &path, capturedOrgLinkRouteJSON)

	route, err := newOrgTransactionRoutesFacade(t, srv, true).Get(context.Background(), linkCapturedOrgID, linkCapturedOrgRouteID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}

	if method != http.MethodGet || path != orgLinkTransactionRoutesPath+"/"+linkCapturedOrgRouteID {
		t.Fatalf("get req = %s %s", method, path)
	}

	assertLinkAliases(t, route, orgLinkCreatedAliases())
}

// testOrgTrLinksList is the "leitura-alias-nas-escritas-e-na-listagem/List" case of TestOrganizationTransactionRoutesV2_OperationRouteLinks.
func testOrgTrLinksList(t *testing.T) {
	recorder := newOrgListRecorder(t, func(url.Values) (int, string) { return http.StatusOK, capturedOrgLinkRoutesListJSON })

	page, err := newOrgTransactionRoutesFacade(t, recorder.srv, true).List(context.Background(), linkCapturedOrgID, models.TransactionRoutesListOpts{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	recorder.assertListRequestsAt(t, orgLinkTransactionRoutesPath, 1)

	if len(page.Items) != 2 || page.Items[0].ID.String() != linkCapturedRouteID || page.Items[1].ID.String() != linkCapturedOrgRouteID {
		t.Fatalf("items = %+v, want the two served routes in order", page.Items)
	}

	assertLinkAliases(t, &page.Items[0], map[string]string{
		linkCapturedSourceRoute: "src", linkCapturedDestRoute: "dst", "optional:" + linkCapturedFeeRoute: "fees",
	})
	assertLinkAliases(t, &page.Items[1], orgLinkCreatedAliases())
}

// testOrgTrLinksLocalRefusals runs the local refusals of TestOrganizationTransactionRoutesV2_OperationRouteLinks,
// each as its own subtest.
func testOrgTrLinksLocalRefusals(t *testing.T) {
	t.Helper()

	links := []models.TransactionRouteLink{{ID: uuid.MustParse(linkCapturedOrgSourceRoute), Alias: "src"}}
	refused := []struct {
		name, want string
		call       func(f *organizationTransactionRoutesV2Facade) error
	}{
		{"create-duas-listas-recusado", "OperationRouteLinks", func(f *organizationTransactionRoutesV2Facade) error {
			_, err := f.Create(context.Background(), linkCapturedOrgID,
				models.NewCreateTransactionRouteInput("Org pix out links sdk", "", []string{linkCapturedOrgDestRoute}).WithOperationRouteLinks(links))
			return err
		}},
		{"update-duas-listas-recusado", "OperationRouteLinks", func(f *organizationTransactionRoutesV2Facade) error {
			routes := []uuid.UUID{uuid.MustParse(linkCapturedOrgDestRoute)}
			input := models.NewUpdateTransactionRouteInput().WithOperationRouteLinks(links)
			input.OperationRoutes = &routes

			_, err := f.Update(context.Background(), linkCapturedOrgID, linkCapturedOrgRouteID, input)

			return err
		}},
		{"alias-formato-invalido", "operationRoutes[1].alias", func(f *organizationTransactionRoutesV2Facade) error {
			_, err := f.Create(context.Background(), linkCapturedOrgID, models.NewCreateTransactionRouteInput("Org pix out links sdk", "", nil).
				WithOperationRouteLinks(append(slices.Clone(links), models.TransactionRouteLink{ID: uuid.MustParse(linkCapturedOrgDestRoute), Alias: "a b"})))
			return err
		}},
		{"alias-repetido-na-lista", `repeats alias "src"`, func(f *organizationTransactionRoutesV2Facade) error {
			_, err := f.Update(context.Background(), linkCapturedOrgID, linkCapturedOrgRouteID, models.NewUpdateTransactionRouteInput().
				WithOperationRouteLinks(append(slices.Clone(links), models.TransactionRouteLink{ID: uuid.MustParse(linkCapturedOrgDestRoute), Alias: "src"})))
			return err
		}},
	}

	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			checkOrgTrRefused(t, tt.call, tt.want)
		})
	}
}

// The link refusals a local Midaz ledger served on 2026-12-04 (openspec change
// accept-transaction-route-link-object, capturas/), compacted as served:
// 0047 to the same operation route sent twice with different aliases
// (tr-recusa-0047-id-repetido-objetos), 0541 to a link that is also optional
// (tr-recusa-0541-obrigatorio-e-opcional), 0583 to an alias another link of
// the route has (tr-recusa-0583-alias-de-outro-link) and 0584 to a change of a
// link alias already set (tr-recusa-0584-alias-imutavel).
const (
	capturedLinkDuplicateIDJSON         = `{"type":"https://errors.lerian.studio/v1/0047","title":"Bad Request","status":400,"detail":"The server could not understand the request due to malformed syntax. Please check the listed fields and try again.","errors":[{"message":"operation route 01a24263-747b-76c9-8708-cd130f0b0f19 is listed more than once with a different alias or optionality","location":"operationRoutes[1]"}],"code":"0047","entityType":"TransactionRoute"}`
	capturedLinkRequiredAndOptionalJSON = `{"type":"https://errors.lerian.studio/v1/0541","title":"Operation Route Both Required and Optional","status":400,"detail":"The operation route 01a24263-747b-76c9-8708-cd130f0b0f19 is listed in both operationRoutes and optionalOperationRoutes. Each linked operation route must be either required or optional.","code":"0541","entityType":"TransactionRoute"}`
	capturedLinkAliasUnavailableJSON    = `{"type":"https://errors.lerian.studio/v1/0583","title":"Operation Route Alias Unavailable","status":409,"detail":"The alias is already used by another operation route linked to this transaction route. Choose a different alias and try again.","code":"0583","entityType":"operation_transaction_route"}`
	capturedLinkAliasImmutableJSON      = `{"type":"https://errors.lerian.studio/v1/0584","title":"Route Alias Immutable","status":422,"detail":"The alias of the operation route 01a24263-747b-76c9-8708-cd130f0b0f19 in this transaction route is already set and cannot be changed or removed. To rename the alias of a linked operation route, unlink it in one update and link it again with the new alias in another.","code":"0584","entityType":"TransactionRoute"}`
)

// TestV2TransactionRouteLinks_ServerRefusals pins recusas-do-servidor-repassadas:
// the link refusals the SDK does not check locally reach the caller from both
// /v2 facades as classified errors with the status, code and message the
// server sent, after one request.
func TestV2TransactionRouteLinks_ServerRefusals(t *testing.T) {
	src, dst := uuid.MustParse(linkCapturedSourceRoute), uuid.MustParse(linkCapturedDestRoute)

	refusals := []struct {
		name, code, detail string
		status             int
		body               string
		create             *models.CreateTransactionRouteInput
		update             *models.UpdateTransactionRouteInput
	}{
		{
			name: "0047 operation route sent twice", code: "0047", status: http.StatusBadRequest, body: capturedLinkDuplicateIDJSON,
			detail: "The server could not understand the request due to malformed syntax.",
			create: models.NewCreateTransactionRouteInput("Refused", "", nil).WithOperationRouteLinks([]models.TransactionRouteLink{
				{ID: src}, {ID: src, Alias: "src"}, {ID: dst},
			}),
		},
		{
			name: "0541 required and optional", code: "0541", status: http.StatusBadRequest, body: capturedLinkRequiredAndOptionalJSON,
			detail: "is listed in both operationRoutes and optionalOperationRoutes.",
			create: models.NewCreateTransactionRouteInput("Refused", "", nil).
				WithOperationRouteLinks([]models.TransactionRouteLink{{ID: src, Alias: "src"}, {ID: dst}}).
				WithOptionalOperationRoutes([]uuid.UUID{src}),
		},
		{
			name: "0583 alias of another link", code: "0583", status: http.StatusConflict, body: capturedLinkAliasUnavailableJSON,
			detail: "The alias is already used by another operation route linked to this transaction route.",
			update: models.NewUpdateTransactionRouteInput().WithOperationRouteLinks([]models.TransactionRouteLink{{ID: src}, {ID: dst, Alias: "a1"}}),
		},
		{
			name: "0584 link alias already set", code: "0584", status: http.StatusUnprocessableEntity, body: capturedLinkAliasImmutableJSON,
			detail: "in this transaction route is already set and cannot be changed or removed.",
			update: models.NewUpdateTransactionRouteInput().WithOperationRouteLinks([]models.TransactionRouteLink{{ID: src, Alias: "other"}, {ID: dst}}),
		},
	}

	for _, tt := range refusals {
		for _, surface := range []string{"by ledger", "by organization"} {
			t.Run("recusas-do-servidor-repassadas/"+tt.name+"/"+surface, func(t *testing.T) {
				var requests atomic.Int32

				srv := countingServer(t, &requests, tt.status, tt.body)
				err := sendLinkRouteWrite(t, srv, surface == "by organization", tt.create, tt.update)
				assertServerRefusal(t, err, tt.status, tt.code)

				if !strings.Contains(err.Error(), tt.detail) {
					t.Fatalf("err = %v, want the server message %q passed through", err, tt.detail)
				}

				if got := requests.Load(); got != 1 {
					t.Fatalf("requests = %d, want 1: the refusal must be passed through, not resent", got)
				}
			})
		}
	}
}

// sendLinkRouteWrite sends create, or update when create is nil, through a
// retrying client to the by-ledger or the by-organization /v2 facade.
func sendLinkRouteWrite(t *testing.T, srv *httptest.Server, byOrganization bool,
	create *models.CreateTransactionRouteInput, update *models.UpdateTransactionRouteInput,
) error {
	t.Helper()

	client := newRetryingTestLedgerClient(t, srv)

	var err error

	switch {
	case byOrganization && create != nil:
		_, err = newOrganizationTransactionRoutesV2Facade(client, true).Create(context.Background(), linkCapturedOrgID, create)
	case byOrganization:
		_, err = newOrganizationTransactionRoutesV2Facade(client, true).Update(context.Background(), linkCapturedOrgID, linkCapturedOrgRouteID, update)
	case create != nil:
		_, err = newTransactionRoutesV2Facade(client, true).Create(context.Background(), linkCapturedOrgID, linkCapturedLedgerID, create)
	default:
		_, err = newTransactionRoutesV2Facade(client, true).Update(context.Background(), linkCapturedOrgID, linkCapturedLedgerID, linkCapturedRouteID, update)
	}

	return err
}

// TestOrganizationTransactionRoutesV2_BodyUnchangedWithoutLinks pins
// corpo-create-uuid-inalterado and corpo-update-uuid-inalterado on the
// organization facade: the inputs that do not use OperationRouteLinks send,
// byte for byte, the body origin/develop serialized for them, to the
// organization path, with an empty query and no X-Idempotency under the
// default configuration.
func TestOrganizationTransactionRoutesV2_BodyUnchangedWithoutLinks(t *testing.T) {
	const routeID = unchangedWriteRouteID

	collectionPath := "/v2/organizations/" + transactionRoutesOrgID + "/transaction-routes"

	for _, row := range uuidOnlyCreateBodies() {
		t.Run("corpo-create-uuid-inalterado/"+row.name, func(t *testing.T) {
			var got unchangedWriteRequest

			srv := unchangedWriteServer(t, &got)

			if _, err := newOrgTransactionRoutesFacade(t, srv, false).Create(context.Background(), transactionRoutesOrgID, row.input()); err != nil {
				t.Fatalf("Create: %v", err)
			}

			assertUnchangedWrite(t, got, http.MethodPost, collectionPath, row.want)
		})
	}

	for _, row := range uuidOnlyUpdateBodies() {
		t.Run("corpo-update-uuid-inalterado/"+row.name, func(t *testing.T) {
			var got unchangedWriteRequest

			srv := unchangedWriteServer(t, &got)

			if _, err := newOrgTransactionRoutesFacade(t, srv, false).Update(context.Background(), transactionRoutesOrgID, routeID, row.input()); err != nil {
				t.Fatalf("Update: %v", err)
			}

			assertUnchangedWrite(t, got, http.MethodPatch, collectionPath+"/"+routeID, row.want)
		})
	}
}
