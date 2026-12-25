// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

const (
	billingPkgOrgID    = "11111111-1111-1111-1111-111111111111"
	billingPkgLedgerID = "22222222-2222-2222-2222-222222222222"
)

func billingPkgBase() string {
	return "/v2/organizations/" + billingPkgOrgID + "/ledgers/" + billingPkgLedgerID + "/billing-packages"
}

// TestBillingPackagesFacade_ListAndPaginate exercises PAGE-mode pagination: the
// loop advances Page while HasMore() is true (Total arithmetic) and must NOT stop
// after page 1 because the page-mode envelope emits no next_cursor. A cursor-style
// "stop on empty cursor" would silently drop page 2.
func TestBillingPackagesFacade_ListAndPaginate(t *testing.T) {
	page1 := `{"items":[{"id":"aaaa","label":"P1","type":"volume","ledgerId":"led","feeAmount":"1.00"}],"limit":1,"page":1,"total":2}`
	page2 := `{"items":[{"id":"bbbb","label":"P2","type":"maintenance","ledgerId":"led","feeAmount":"2.00"}],"limit":1,"page":2,"total":2}`

	var gotPath string
	var seenPages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		page := r.URL.Query().Get("page")
		seenPages = append(seenPages, page)
		w.Header().Set("Content-Type", "application/json")
		if page == "2" {
			_, _ = w.Write([]byte(page2))
		} else {
			_, _ = w.Write([]byte(page1))
		}
	}))
	defer srv.Close()

	facade := newTestBillingPackagesFacade(t, srv)

	first, err := facade.List(context.Background(), billingPkgOrgID, billingPkgLedgerID, models.BillingPackagesListOpts{PageListOpts: models.PageListOpts{Limit: 1}})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if gotPath != billingPkgBase() {
		t.Fatalf("path = %q, want %q", gotPath, billingPkgBase())
	}
	if len(first.Items) != 1 || first.Items[0].Label != "P1" {
		t.Fatalf("List page 1 = %+v", first.Items)
	}

	seenPages = nil // discard the standalone List call above; assert only the iterator's page walk.
	all, err := CollectAll(facade.ListAll(context.Background(), billingPkgOrgID, billingPkgLedgerID, models.BillingPackagesListOpts{PageListOpts: models.PageListOpts{Limit: 1}}))
	if err != nil {
		t.Fatalf("CollectAll: %v", err)
	}
	if len(all) != 2 || all[0].Label != "P1" || all[1].Label != "P2" {
		t.Fatalf("ListAll = %+v (want 2 items across 2 pages; a page-1-only stop is data loss)", all)
	}
	if len(seenPages) != 2 || seenPages[0] != "1" || seenPages[1] != "2" {
		t.Fatalf("seenPages = %v, want page walk [1 2] (a page-1-only stop is data loss)", seenPages)
	}
}

// TestBillingPackagesFacade_StringAmountRoundTrip is the money-adjacent third-rail
// guard: feeAmount, pricing-tier unitPrice, and discount-tier percentage must ride
// the wire as JSON strings and survive unchanged. 0.333333333333333333 is
// unrepresentable in float64 and would visibly drift through a float hop.
func TestBillingPackagesFacade_StringAmountRoundTrip(t *testing.T) {
	const precise = "0.333333333333333333"
	resp := `{"id":"cccc","label":"Precise","type":"volume","ledgerId":"led",` +
		`"tiers":[{"minQuantity":0,"unitPrice":"` + precise + `"}],` +
		`"discountTiers":[{"minQuantity":100,"discountPercentage":"` + precise + `"}],` +
		`"feeAmount":"` + precise + `"}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(resp))
	}))
	defer srv.Close()

	bp, err := newTestBillingPackagesFacade(t, srv).Get(context.Background(), billingPkgOrgID, billingPkgLedgerID, "cccc")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if bp.FeeAmount == nil || *bp.FeeAmount != precise {
		t.Fatalf("FeeAmount = %v, want %q (no float hop)", bp.FeeAmount, precise)
	}
	if bp.Tiers == nil || (*bp.Tiers)[0].UnitPrice != precise {
		t.Fatalf("Tiers[0].UnitPrice = %+v, want %q", bp.Tiers, precise)
	}
	if bp.DiscountTiers == nil || (*bp.DiscountTiers)[0].DiscountPercentage != precise {
		t.Fatalf("DiscountTiers[0].DiscountPercentage = %+v, want %q", bp.DiscountTiers, precise)
	}
}

// TestBillingPackagesFacade_CRUD round-trips Create/Get/Update/Delete. Create must
// succeed on the server's 201 (spec says 200) — routing through RAW WithBody +
// isSuccess(2xx) is what makes that hold.
//
//nolint:revive // cognitive-complexity: four CRUD subtests each with their own server closure; matches the repo's per-test convention.
func TestBillingPackagesFacade_CRUD(t *testing.T) {
	const id = "33333333-3333-3333-3333-333333333333"

	t.Run("create-201", func(t *testing.T) {
		var m, p, body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated) // server returns 201, spec says 200
			_, _ = w.Write([]byte(`{"id":"` + id + `","label":"Vol","type":"volume","ledgerId":"led"}`))
		}))
		defer srv.Close()

		input := models.NewCreateVolumeBillingPackageInput("Vol", "BRL", "@d", "@c").
			WithEventFilter("route-1", "APPROVED").
			WithPricingModel("tiered").
			WithPricingTiers(models.BillingPricingTier{MinQuantity: 0, UnitPrice: "1.50"}).
			WithEnable(true)

		bp, err := newTestBillingPackagesFacade(t, srv).Create(context.Background(), billingPkgOrgID, billingPkgLedgerID, input)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if m != http.MethodPost || p != billingPkgBase() {
			t.Fatalf("create req = %s %s", m, p)
		}
		if !strings.Contains(body, `"label":"Vol"`) || !strings.Contains(body, `"unitPrice":"1.50"`) {
			t.Fatalf("body = %q, want create input wire shape", body)
		}
		requireNoLedgerIDInRequestBody(t, body)
		if bp.ID != id || bp.Label != "Vol" {
			t.Fatalf("Create returned %+v", bp)
		}
	})

	t.Run("get", func(t *testing.T) {
		var m, p string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","label":"Vol"}`))
		}))
		defer srv.Close()

		bp, err := newTestBillingPackagesFacade(t, srv).Get(context.Background(), billingPkgOrgID, billingPkgLedgerID, id)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if m != http.MethodGet || p != billingPkgBase()+"/"+id {
			t.Fatalf("get req = %s %s", m, p)
		}
		if bp.ID != id {
			t.Fatalf("Get returned %+v", bp)
		}
	})

	t.Run("update", func(t *testing.T) {
		var m, p, body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","label":"Renamed"}`))
		}))
		defer srv.Close()

		bp, err := newTestBillingPackagesFacade(t, srv).Update(context.Background(), billingPkgOrgID, billingPkgLedgerID, id, models.NewUpdateBillingPackageInput().WithLabel("Renamed"))
		if err != nil {
			t.Fatalf("Update: %v", err)
		}
		if m != http.MethodPatch || p != billingPkgBase()+"/"+id {
			t.Fatalf("update req = %s %s", m, p)
		}
		if !strings.Contains(body, `"label":"Renamed"`) {
			t.Fatalf("body = %q, want marshaled UpdateBillingPackageInput", body)
		}
		if strings.Contains(body, "description") || strings.Contains(body, "enable") {
			t.Fatalf("body = %q, unset fields must be omitted", body)
		}
		if bp.Label != "Renamed" {
			t.Fatalf("Update returned %+v", bp)
		}
	})

	t.Run("delete", func(t *testing.T) {
		var m, p string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()

		if err := newTestBillingPackagesFacade(t, srv).Delete(context.Background(), billingPkgOrgID, billingPkgLedgerID, id); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if m != http.MethodDelete || p != billingPkgBase()+"/"+id {
			t.Fatalf("delete req = %s %s", m, p)
		}
	})
}

// TestBillingPackagesFacade_Filters proves the native type filter slot reaches
// the wire, and that the ledger now travels in the PATH rather than as a
// ledgerId query filter (the v2 route is ledger-scoped).
func TestBillingPackagesFacade_Filters(t *testing.T) {
	var q url.Values

	var gotPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"limit":3,"total":0}`))
	}))
	defer srv.Close()

	_, err := newTestBillingPackagesFacade(t, srv).List(context.Background(), billingPkgOrgID, billingPkgLedgerID, models.BillingPackagesListOpts{
		PageListOpts: models.PageListOpts{Limit: 3},
		Filters:      models.BillingPackagesFilters{Type: "volume"},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	if gotPath != billingPkgBase() {
		t.Fatalf("path = %q, want %q", gotPath, billingPkgBase())
	}

	if got := q.Get("ledgerId"); got != "" {
		t.Fatalf("ledgerId query = %q, want empty (ledger is a path segment on v2)", got)
	}

	if got := q.Get("type"); got != "volume" {
		t.Fatalf("type = %q, want volume", got)
	}

	if got := q.Get("limit"); got != "3" {
		t.Fatalf("limit = %q, want 3", got)
	}
}

// TestBillingPackagesFacade_ErrorDecodes asserts RFC 9457 decode with request-ID.
func TestBillingPackagesFacade_ErrorDecodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-bill-409")
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"code":"LEDGER-0084","title":"Conflict","status":409}`))
	}))
	defer srv.Close()

	_, err := newTestBillingPackagesFacade(t, srv).Get(context.Background(), billingPkgOrgID, billingPkgLedgerID, "33333333-3333-3333-3333-333333333333")
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "LEDGER-0084" || sdkErr.RequestID != "req-bill-409" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestBillingPackagesFacade_WriteReplaySafe is the money-path 401-replay guard:
// the create body must survive a token-refresh replay intact.
func TestBillingPackagesFacade_WriteReplaySafe(t *testing.T) {
	var attempts int
	var replayed string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"code":"LEDGER-0001","title":"Unauthorized","status":401}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		replayed = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"33333333-3333-3333-3333-333333333333","label":"Vol"}`))
	}))
	defer srv.Close()

	input := models.NewCreateVolumeBillingPackageInput("Vol", "BRL", "@d", "@c").
		WithEventFilter("route-1", "APPROVED").
		WithPricingModel("tiered").
		WithPricingTiers(models.BillingPricingTier{MinQuantity: 0, UnitPrice: "1.50"}).
		WithEnable(true)

	_, err := newTestBillingPackagesFacade(t, srv).Create(context.Background(), billingPkgOrgID, billingPkgLedgerID, input)
	if err != nil {
		t.Fatalf("Create with one 401 refresh: %v", err)
	}
	if attempts < 2 {
		t.Fatalf("attempts = %d, want >= 2", attempts)
	}
	if !strings.Contains(replayed, `"label":"Vol"`) {
		t.Fatalf("replayed body = %q, want full JSON", replayed)
	}
	// The replayed body must satisfy the same contract as the first attempt.
	requireNoLedgerIDInRequestBody(t, replayed)
}

// TestBillingPackagesFacade_Validation rejects bad input before any request leaves.
func TestBillingPackagesFacade_Validation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		t.Fatal("no request should reach the server on validation failure")
	}))
	defer srv.Close()

	facade := newTestBillingPackagesFacade(t, srv)

	if _, err := facade.Create(context.Background(), billingPkgOrgID, billingPkgLedgerID, &models.CreateBillingPackageInput{}); err == nil {
		t.Fatal("Create with empty input must fail validation")
	}
	if _, err := facade.Update(context.Background(), billingPkgOrgID, billingPkgLedgerID, "id", models.NewUpdateBillingPackageInput()); err == nil {
		t.Fatal("Update with empty payload must fail validation")
	}
}

// TestBillingPackagesFacade_LedgerIsPathOnly is the midaz v4 contract rail on the
// billing-package create: the ledger scopes the request through the URL alone and
// the body must carry NO ledgerId. The server removed the field and closed the
// schema (additionalProperties: false), so a body still carrying it is rejected
// with 400 — no billing package (which prices money movement) could be registered
// at all.
func TestBillingPackagesFacade_LedgerIsPathOnly(t *testing.T) {
	var gotPath, body string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"aaaa","label":"Vol","type":"volume"}`))
	}))
	defer srv.Close()

	input := models.NewCreateVolumeBillingPackageInput("Vol", "BRL", "@d", "@c").
		WithEventFilter("route-1", "APPROVED").
		WithPricingModel("tiered").
		WithPricingTiers(models.BillingPricingTier{MinQuantity: 0, UnitPrice: "1.50"}).
		WithEnable(true)

	if _, err := newTestBillingPackagesFacade(t, srv).Create(context.Background(), billingPkgOrgID, billingPkgLedgerID, input); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if gotPath != billingPkgBase() {
		t.Fatalf("path = %q, want %q (the ledger scopes the request through the URL)", gotPath, billingPkgBase())
	}

	requireNoLedgerIDInRequestBody(t, body)
}

func newTestBillingPackagesFacade(t *testing.T, srv *httptest.Server) *billingPackagesFacade {
	t.Helper()
	return newBillingPackagesFacade(newTestLedgerClient(t, srv), true)
}

// Identifiers of the captured deferrable exchanges below.
const (
	bpdOrgID       = "01a23218-96bf-7b94-b29a-fd709be894dd"
	bpdLedgerID    = "01a23218-96ca-7715-b090-e036f095d240"
	bpdPackagesURL = "/v2/organizations/" + bpdOrgID + "/ledgers/" + bpdLedgerID + "/billing-packages"
	bpdDeferrable  = "01a23218-9711-75fa-ac64-30567de4d601"
	bpdPlain       = "01a23218-971d-742e-9caa-40e50f641cc3"
	bpdVolume      = "01a23218-9742-79aa-b560-74edeb0dc2d3"
)

// The literals below are request and response bodies captured from a local
// Midaz ledger (develop, contract of 4.6.0), in compact form with the server's
// key order for responses and the SDK's key order for requests.
const (
	// POST billing-packages, maintenance with deferrable true: request body
	bpdMaintenanceDeferrableRequest = `{"label":"MANUT-ADIAVEL-1796136801","type":"maintenance","enable":true,"assetCode":"BRL","feeAmount":"2.00","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]},"deferrable":true}`
	// POST billing-packages, maintenance with deferrable true: 201 body
	bpdMaintenanceDeferrableCreated = `{"id":"01a23218-9711-75fa-ac64-30567de4d601","organizationId":"01a23218-96bf-7b94-b29a-fd709be894dd","ledgerId":"01a23218-96ca-7715-b090-e036f095d240","label":"MANUT-ADIAVEL-1796136801","type":"maintenance","enable":true,"timezone":"UTC","assetCode":"BRL","feeAmount":"2","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]},"deferrable":true,"createdAt":"2026-12-01T14:53:22Z","updatedAt":"2026-12-01T14:53:22Z"}`
	// POST billing-packages, maintenance without deferrable: request body
	bpdMaintenancePlainRequest = `{"label":"MANUT-SEM-1796136801","type":"maintenance","enable":true,"assetCode":"BRL","feeAmount":"2.00","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]}}`
	// POST billing-packages, maintenance without deferrable: 201 body
	bpdMaintenancePlainCreated = `{"id":"01a23218-971d-742e-9caa-40e50f641cc3","organizationId":"01a23218-96bf-7b94-b29a-fd709be894dd","ledgerId":"01a23218-96ca-7715-b090-e036f095d240","label":"MANUT-SEM-1796136801","type":"maintenance","enable":true,"timezone":"UTC","assetCode":"BRL","feeAmount":"2","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]},"deferrable":false,"createdAt":"2026-12-01T14:53:22Z","updatedAt":"2026-12-01T14:53:22Z"}`
	// POST billing-packages, volume without deferrable: request body
	bpdVolumePlainRequest = `{"label":"VOL-SEM-1796136801","type":"volume","enable":true,"eventFilter":{"transactionRoute":"route-1796136801","status":"APPROVED"},"pricingModel":"tiered","tiers":[{"minQuantity":0,"unitPrice":"0.10"}],"assetCode":"BRL","debitAccountAlias":"@cust-1796136801","creditAccountAlias":"@fees-1796136801"}`
	// POST billing-packages, volume without deferrable: 201 body
	bpdVolumeCreated = `{"id":"01a23218-9742-79aa-b560-74edeb0dc2d3","organizationId":"01a23218-96bf-7b94-b29a-fd709be894dd","ledgerId":"01a23218-96ca-7715-b090-e036f095d240","label":"VOL-SEM-1796136801","type":"volume","enable":true,"timezone":"UTC","eventFilter":{"transactionRoute":"route-1796136801","status":"APPROVED"},"pricingModel":"tiered","tiers":[{"minQuantity":0,"unitPrice":"0.1"}],"assetCode":"BRL","debitAccountAlias":"@cust-1796136801","creditAccountAlias":"@fees-1796136801","createdAt":"2026-12-01T14:53:22Z","updatedAt":"2026-12-01T14:53:22Z"}`
	// POST billing-packages, volume with deferrable true: request body
	bpdVolumeTrueRequest = `{"label":"VOL-TRUE-1796136801","type":"volume","enable":true,"eventFilter":{"transactionRoute":"route-1796136801","status":"APPROVED"},"pricingModel":"tiered","tiers":[{"minQuantity":0,"unitPrice":"0.10"}],"assetCode":"BRL","debitAccountAlias":"@cust-1796136801","creditAccountAlias":"@fees-1796136801","deferrable":true}`
	// POST billing-packages, volume with deferrable false: request body
	bpdVolumeFalseRequest = `{"label":"VOL-FALSE-1796136801","type":"volume","enable":true,"eventFilter":{"transactionRoute":"route-1796136801","status":"APPROVED"},"pricingModel":"tiered","tiers":[{"minQuantity":0,"unitPrice":"0.10"}],"assetCode":"BRL","debitAccountAlias":"@cust-1796136801","creditAccountAlias":"@fees-1796136801","deferrable":false}`
	// POST billing-packages, volume with deferrable (true or false), 400/0053
	bpdErrDeferrableOnVolume = `{"type":"https://errors.lerian.studio/v1/0053","title":"Unexpected Fields in the Request","status":400,"detail":"The request body contains fields that are not allowed for this type of billing package. feeAmount, maintenanceCreditAccount, accountTarget, deferrable, and accounting are not allowed for volume packages","code":"0053","entityType":"BillingPackage"}`
	// GET billing-packages/{id}, deferrable maintenance package, 200
	bpdMaintenanceDeferrableRead = `{"id":"01a23218-9711-75fa-ac64-30567de4d601","organizationId":"01a23218-96bf-7b94-b29a-fd709be894dd","ledgerId":"01a23218-96ca-7715-b090-e036f095d240","label":"MANUT-ADIAVEL-1796136801","type":"maintenance","enable":true,"timezone":"UTC","assetCode":"BRL","feeAmount":"2","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]},"deferrable":true,"createdAt":"2026-12-01T14:53:22Z","updatedAt":"2026-12-01T14:53:22Z"}`
	// GET billing-packages/{id}, maintenance package created without deferrable, 200
	bpdMaintenancePlainRead = `{"id":"01a23218-971d-742e-9caa-40e50f641cc3","organizationId":"01a23218-96bf-7b94-b29a-fd709be894dd","ledgerId":"01a23218-96ca-7715-b090-e036f095d240","label":"MANUT-SEM-1796136801","type":"maintenance","enable":true,"timezone":"UTC","assetCode":"BRL","feeAmount":"2","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]},"deferrable":false,"createdAt":"2026-12-01T14:53:22Z","updatedAt":"2026-12-01T14:53:22Z"}`
	// GET billing-packages, 200, the two maintenance packages
	bpdMaintenanceList = `{"items":[{"id":"01a23218-971d-742e-9caa-40e50f641cc3","organizationId":"01a23218-96bf-7b94-b29a-fd709be894dd","ledgerId":"01a23218-96ca-7715-b090-e036f095d240","label":"MANUT-SEM-1796136801","type":"maintenance","enable":true,"timezone":"UTC","assetCode":"BRL","feeAmount":"2","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]},"deferrable":false,"createdAt":"2026-12-01T14:53:22Z","updatedAt":"2026-12-01T14:53:22Z"},{"id":"01a23218-9711-75fa-ac64-30567de4d601","organizationId":"01a23218-96bf-7b94-b29a-fd709be894dd","ledgerId":"01a23218-96ca-7715-b090-e036f095d240","label":"MANUT-ADIAVEL-1796136801","type":"maintenance","enable":true,"timezone":"UTC","assetCode":"BRL","feeAmount":"2","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]},"deferrable":true,"createdAt":"2026-12-01T14:53:22Z","updatedAt":"2026-12-01T14:53:22Z"}],"page":1,"limit":10,"total":2}`
	// GET billing-packages/{id}, volume package, 200, without the deferrable key
	bpdVolumeRead = `{"id":"01a23218-9742-79aa-b560-74edeb0dc2d3","organizationId":"01a23218-96bf-7b94-b29a-fd709be894dd","ledgerId":"01a23218-96ca-7715-b090-e036f095d240","label":"VOL-SEM-1796136801","type":"volume","enable":true,"timezone":"UTC","eventFilter":{"transactionRoute":"route-1796136801","status":"APPROVED"},"pricingModel":"tiered","tiers":[{"minQuantity":0,"unitPrice":"0.1"}],"assetCode":"BRL","debitAccountAlias":"@cust-1796136801","creditAccountAlias":"@fees-1796136801","createdAt":"2026-12-01T14:53:22Z","updatedAt":"2026-12-01T14:53:22Z"}`
)

// bpdMaintenanceInput builds the maintenance create input of the captured
// exchanges, without deferrable.
func bpdMaintenanceInput(label string) *models.CreateBillingPackageInput {
	return models.NewCreateMaintenanceBillingPackageInput(label, "BRL", "2.00", "@fees-1796136801").
		WithAccountTarget(models.BillingAccountTarget{Aliases: &[]string{"@cust-1796136801"}}).
		WithEnable(true)
}

// bpdVolumeInput builds the volume create input of the captured exchanges,
// without deferrable.
func bpdVolumeInput(label string) *models.CreateBillingPackageInput {
	return models.NewCreateVolumeBillingPackageInput(label, "BRL", "@cust-1796136801", "@fees-1796136801").
		WithEventFilter("route-1796136801", "APPROVED").
		WithPricingModel("tiered").
		WithPricingTiers(models.BillingPricingTier{MinQuantity: 0, UnitPrice: "0.10"}).
		WithEnable(true)
}

// TestBillingPackagesFacade_Deferrable pins, over the wire, the optional
// deferrable field of billing packages against the captured exchanges.
func TestBillingPackagesFacade_Deferrable(t *testing.T) {
	t.Run("pacote-de-manutencao-adiavel-criado", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, bpdMaintenanceDeferrableCreated)

		bp, err := newTestBillingPackagesFacade(t, srv).Create(context.Background(), bpdOrgID, bpdLedgerID,
			bpdMaintenanceInput("MANUT-ADIAVEL-1796136801").WithDeferrable(true))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPost, req.method)
		assert.Equal(t, bpdPackagesURL, req.path)
		assert.JSONEq(t, bpdMaintenanceDeferrableRequest, req.body)

		require.NotNil(t, bp.Deferrable)
		assert.True(t, *bp.Deferrable)
	})

	t.Run("corpo-de-billing-package-sem-deferrable", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			input    *models.CreateBillingPackageInput
			response string
			want     string
		}{
			{"maintenance", bpdMaintenanceInput("MANUT-SEM-1796136801"), bpdMaintenancePlainCreated, bpdMaintenancePlainRequest},
			{"volume", bpdVolumeInput("VOL-SEM-1796136801"), bpdVolumeCreated, bpdVolumePlainRequest},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusCreated, tc.response)

				_, err := newTestBillingPackagesFacade(t, srv).Create(context.Background(), bpdOrgID, bpdLedgerID, tc.input)
				require.NoError(t, err)

				body := rec.only(t).body
				assert.JSONEq(t, tc.want, body)
				assert.NotContains(t, body, `"deferrable"`)
			})
		}
	})

	t.Run("leitura-de-pacote-de-manutencao", func(t *testing.T) {
		for _, tc := range []struct {
			id   string
			body string
			want bool
		}{
			{bpdDeferrable, bpdMaintenanceDeferrableRead, true},
			{bpdPlain, bpdMaintenancePlainRead, false},
		} {
			rec, srv := newAPServer(t, http.StatusOK, tc.body)

			bp, err := newTestBillingPackagesFacade(t, srv).Get(context.Background(), bpdOrgID, bpdLedgerID, tc.id)
			require.NoError(t, err)

			assert.Equal(t, bpdPackagesURL+"/"+tc.id, rec.only(t).path)
			require.NotNil(t, bp.Deferrable, "a maintenance package carries the field")
			assert.Equal(t, tc.want, *bp.Deferrable)
		}

		_, srv := newAPServer(t, http.StatusOK, bpdMaintenanceList)

		page, err := newTestBillingPackagesFacade(t, srv).List(context.Background(), bpdOrgID, bpdLedgerID, models.BillingPackagesListOpts{})
		require.NoError(t, err)
		require.Len(t, page.Items, 2)
		require.NotNil(t, page.Items[0].Deferrable)
		assert.False(t, *page.Items[0].Deferrable)
		require.NotNil(t, page.Items[1].Deferrable)
		assert.True(t, *page.Items[1].Deferrable)
	})

	t.Run("leitura-de-pacote-de-volume-sem-deferrable", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, bpdVolumeRead)

		bp, err := newTestBillingPackagesFacade(t, srv).Get(context.Background(), bpdOrgID, bpdLedgerID, bpdVolume)
		require.NoError(t, err)

		assert.Equal(t, models.BillingPackageTypeVolume, bp.Type)
		assert.Nil(t, bp.Deferrable, "a volume package read is absent, not false")
	})

	t.Run("recusa-de-deferrable-em-pacote-de-volume", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			input *models.CreateBillingPackageInput
			want  string
		}{
			{"true", bpdVolumeInput("VOL-TRUE-1796136801").WithDeferrable(true), bpdVolumeTrueRequest},
			{"false", bpdVolumeInput("VOL-FALSE-1796136801").WithDeferrable(false), bpdVolumeFalseRequest},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusBadRequest, bpdErrDeferrableOnVolume)

				bp, err := newTestBillingPackagesFacade(t, srv).Create(context.Background(), bpdOrgID, bpdLedgerID, tc.input)
				require.Error(t, err)

				assert.JSONEq(t, tc.want, rec.only(t).body, "the request reaches the server with the deferrable key")

				var sdkErr *sdkerrors.Error
				require.ErrorAs(t, err, &sdkErr)
				assert.Equal(t, http.StatusBadRequest, sdkerrors.GetStatusCode(err))
				assert.Equal(t, "0053", sdkErr.APICode)
				assert.Nil(t, bp)
			})
		}
	})
}

// TestBillingPackagesFacade_BodiesWithoutDeferrableUnchanged pins, byte for
// byte, what a caller that never sets deferrable sends on a maintenance and a
// volume billing-package create: method, path, no idempotency headers under
// the default configuration, and the exact body, which carries no deferrable
// key.
func TestBillingPackagesFacade_BodiesWithoutDeferrableUnchanged(t *testing.T) {
	t.Run("pacotes-existentes-inalterados", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			input    *models.CreateBillingPackageInput
			response string
			want     string
		}{
			{"maintenance", bpdMaintenanceInput("MANUT-SEM-1796136801"), bpdMaintenancePlainCreated, bpdMaintenancePlainRequest},
			{"volume", bpdVolumeInput("VOL-SEM-1796136801"), bpdVolumeCreated, bpdVolumePlainRequest},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusCreated, tc.response)

				_, err := newBillingPackagesFacade(newTestLedgerClient(t, srv), false).Create(context.Background(), bpdOrgID, bpdLedgerID, tc.input)
				require.NoError(t, err)

				req := rec.only(t)
				assert.Equal(t, http.MethodPost, req.method)
				assert.Equal(t, bpdPackagesURL, req.path)
				assert.Empty(t, req.header.Values(idempotencyHeader))
				assert.Empty(t, req.header.Values(ttlHeader))
				assert.Equal(t, tc.want, req.body)
			})
		}
	})
}

// Billing-package timezone and accounting exchanges. The captured bodies above
// carry no accounting and their reads carry "timezone":"UTC"; the bodies below
// are derived from them in the shape of the 4.6.0 contract.
const (
	bptTimezone           = "America/Sao_Paulo"
	bptTransactionRoute   = "5b0c3d4e-2f1a-4b6c-9d8e-7f6a5b4c3d2e"
	bptOperationRouteFrom = "6c1d4e5f-3a2b-4c7d-8e9f-0a1b2c3d4e5f"
	bptOperationRouteTo   = "7d2e5f6a-4b3c-4d8e-9f0a-1b2c3d4e5f6a"

	// Derived: bpdVolumePlainRequest with a timezone.
	bptVolumeTimezoneRequest = `{"label":"VOL-SEM-1796136801","type":"volume","enable":true,"eventFilter":{"transactionRoute":"route-1796136801","status":"APPROVED"},"pricingModel":"tiered","tiers":[{"minQuantity":0,"unitPrice":"0.10"}],"assetCode":"BRL","debitAccountAlias":"@cust-1796136801","creditAccountAlias":"@fees-1796136801","timezone":"America/Sao_Paulo"}`
	// Derived: bpdVolumeCreated with the timezone of bptVolumeTimezoneRequest.
	bptVolumeTimezoneCreated = `{"id":"01a23218-9742-79aa-b560-74edeb0dc2d3","organizationId":"01a23218-96bf-7b94-b29a-fd709be894dd","ledgerId":"01a23218-96ca-7715-b090-e036f095d240","label":"VOL-SEM-1796136801","type":"volume","enable":true,"timezone":"America/Sao_Paulo","eventFilter":{"transactionRoute":"route-1796136801","status":"APPROVED"},"pricingModel":"tiered","tiers":[{"minQuantity":0,"unitPrice":"0.1"}],"assetCode":"BRL","debitAccountAlias":"@cust-1796136801","creditAccountAlias":"@fees-1796136801","createdAt":"2026-12-01T14:53:22Z","updatedAt":"2026-12-01T14:53:22Z"}`
	// Derived: bpdMaintenanceDeferrableRequest with a timezone and accounting.
	bptMaintenanceRequest = `{"label":"MANUT-ADIAVEL-1796136801","type":"maintenance","enable":true,"assetCode":"BRL","feeAmount":"2.00","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]},"deferrable":true,"timezone":"America/Sao_Paulo","accounting":{"transactionRoute":"5b0c3d4e-2f1a-4b6c-9d8e-7f6a5b4c3d2e","operationRouteFrom":"6c1d4e5f-3a2b-4c7d-8e9f-0a1b2c3d4e5f","operationRouteTo":"7d2e5f6a-4b3c-4d8e-9f0a-1b2c3d4e5f6a"}}`
	// Derived: bpdMaintenanceDeferrableRead with the timezone and accounting of
	// bptMaintenanceRequest.
	bptMaintenanceRead = `{"id":"01a23218-9711-75fa-ac64-30567de4d601","organizationId":"01a23218-96bf-7b94-b29a-fd709be894dd","ledgerId":"01a23218-96ca-7715-b090-e036f095d240","label":"MANUT-ADIAVEL-1796136801","type":"maintenance","enable":true,"timezone":"America/Sao_Paulo","assetCode":"BRL","feeAmount":"2","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]},"accounting":{"transactionRoute":"5b0c3d4e-2f1a-4b6c-9d8e-7f6a5b4c3d2e","operationRouteFrom":"6c1d4e5f-3a2b-4c7d-8e9f-0a1b2c3d4e5f","operationRouteTo":"7d2e5f6a-4b3c-4d8e-9f0a-1b2c3d4e5f6a"},"deferrable":true,"createdAt":"2026-12-01T14:53:22Z","updatedAt":"2026-12-01T14:53:22Z"}`
	// Derived: bpdVolumePlainRequest with the accounting of a maintenance
	// package. Its refusal is not captured: the test answers with
	// bpdErrDeferrableOnVolume, the 0053 refusal captured for deferrable on a
	// volume package, whose detail names accounting too.
	bptVolumeAccountingRequest = `{"label":"VOL-SEM-1796136801","type":"volume","enable":true,"eventFilter":{"transactionRoute":"route-1796136801","status":"APPROVED"},"pricingModel":"tiered","tiers":[{"minQuantity":0,"unitPrice":"0.10"}],"assetCode":"BRL","debitAccountAlias":"@cust-1796136801","creditAccountAlias":"@fees-1796136801","accounting":{"transactionRoute":"5b0c3d4e-2f1a-4b6c-9d8e-7f6a5b4c3d2e","operationRouteFrom":"6c1d4e5f-3a2b-4c7d-8e9f-0a1b2c3d4e5f","operationRouteTo":"7d2e5f6a-4b3c-4d8e-9f0a-1b2c3d4e5f6a"}}`
	// Derived: bpdMaintenancePlainRead without the timezone key, as a server
	// before 4.6.0 answers.
	bptMaintenanceReadWithoutFields = `{"id":"01a23218-971d-742e-9caa-40e50f641cc3","organizationId":"01a23218-96bf-7b94-b29a-fd709be894dd","ledgerId":"01a23218-96ca-7715-b090-e036f095d240","label":"MANUT-SEM-1796136801","type":"maintenance","enable":true,"assetCode":"BRL","feeAmount":"2","maintenanceCreditAccount":"@fees-1796136801","accountTarget":{"aliases":["@cust-1796136801"]},"deferrable":false,"createdAt":"2026-12-01T14:53:22Z","updatedAt":"2026-12-01T14:53:22Z"}`
)

// bptAccounting is the accounting of the derived create bodies.
func bptAccounting() models.AccountPlanAccountingInput {
	return models.AccountPlanAccountingInput{
		TransactionRoute:   bptTransactionRoute,
		OperationRouteFrom: bptOperationRouteFrom,
		OperationRouteTo:   bptOperationRouteTo,
	}
}

// TestBillingPackagesFacade_TimezoneAndAccounting pins, over the wire, the
// optional timezone and accounting of billing packages on Create, Get, List,
// ListAll and Update.
func TestBillingPackagesFacade_TimezoneAndAccounting(t *testing.T) {
	wantAccounting := models.AccountPlanAccounting{
		TransactionRoute:   bptTransactionRoute,
		OperationRouteFrom: bptOperationRouteFrom,
		OperationRouteTo:   bptOperationRouteTo,
	}

	t.Run("criacao-envia-timezone", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, bptVolumeTimezoneCreated)

		bp, err := newTestBillingPackagesFacade(t, srv).Create(context.Background(), bpdOrgID, bpdLedgerID,
			bpdVolumeInput("VOL-SEM-1796136801").WithTimezone(bptTimezone))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPost, req.method)
		assert.Equal(t, bpdPackagesURL, req.path)
		assert.JSONEq(t, bptVolumeTimezoneRequest, req.body)
		assert.Equal(t, bptTimezone, bp.Timezone)
		assert.Nil(t, bp.Accounting)
	})

	t.Run("criacao-sem-timezone-omite-a-chave", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, bpdVolumeCreated)

		bp, err := newBillingPackagesFacade(newTestLedgerClient(t, srv), false).Create(context.Background(), bpdOrgID, bpdLedgerID,
			bpdVolumeInput("VOL-SEM-1796136801"))
		require.NoError(t, err)

		body := rec.only(t).body
		requireSameBytes(t, bpdVolumePlainRequest, body, "the body must be the one sent before the field existed")
		assert.NotContains(t, body, `"timezone"`)
		assert.Equal(t, "UTC", bp.Timezone, "the server picks the zone")
	})

	t.Run("criacao-manutencao-envia-accounting", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, bptMaintenanceRead)

		bp, err := newTestBillingPackagesFacade(t, srv).Create(context.Background(), bpdOrgID, bpdLedgerID,
			bpdMaintenanceInput("MANUT-ADIAVEL-1796136801").WithDeferrable(true).WithTimezone(bptTimezone).WithAccounting(bptAccounting()))
		require.NoError(t, err)

		assert.JSONEq(t, bptMaintenanceRequest, rec.only(t).body)
		require.NotNil(t, bp.Accounting)
		assert.Equal(t, wantAccounting, *bp.Accounting)
	})

	t.Run("criacao-sem-accounting-omite-a-chave", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, bpdMaintenancePlainCreated)

		_, err := newTestBillingPackagesFacade(t, srv).Create(context.Background(), bpdOrgID, bpdLedgerID,
			bpdMaintenanceInput("MANUT-SEM-1796136801"))
		require.NoError(t, err)

		body := rec.only(t).body
		requireSameBytes(t, bpdMaintenancePlainRequest, body, "the body must be the one sent before the field existed")
		assert.NotContains(t, body, `"accounting"`)
	})

	t.Run("volume-com-accounting-segue-para-o-servidor", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusBadRequest, bpdErrDeferrableOnVolume)

		bp, err := newTestBillingPackagesFacade(t, srv).Create(context.Background(), bpdOrgID, bpdLedgerID,
			bpdVolumeInput("VOL-SEM-1796136801").WithAccounting(bptAccounting()))
		require.Error(t, err)
		assert.Nil(t, bp)

		assert.JSONEq(t, bptVolumeAccountingRequest, rec.only(t).body, "the request reaches the server with the accounting key")

		var sdkErr *sdkerrors.Error
		require.ErrorAs(t, err, &sdkErr)
		assert.Equal(t, http.StatusBadRequest, sdkerrors.GetStatusCode(err))
		assert.Equal(t, "0053", sdkErr.APICode)
	})

	t.Run("leitura-de-manutencao-com-timezone-e-accounting", func(t *testing.T) {
		check := func(t *testing.T, via string, bp models.BillingPackage) {
			t.Helper()

			assert.Equal(t, bptTimezone, bp.Timezone, via)
			require.NotNil(t, bp.Accounting, via)
			assert.Equal(t, wantAccounting, *bp.Accounting, via)
		}

		rec, srv := newAPServer(t, http.StatusOK, bptMaintenanceRead)
		bp, err := newTestBillingPackagesFacade(t, srv).Get(context.Background(), bpdOrgID, bpdLedgerID, bpdDeferrable)
		require.NoError(t, err)
		assert.Equal(t, bpdPackagesURL+"/"+bpdDeferrable, rec.only(t).path)
		check(t, "Get", *bp)

		_, srv = newAPServer(t, http.StatusOK, `{"items":[`+bptMaintenanceRead+`],"page":1,"limit":10,"total":1}`)
		page, err := newTestBillingPackagesFacade(t, srv).List(context.Background(), bpdOrgID, bpdLedgerID, models.BillingPackagesListOpts{})
		require.NoError(t, err)
		require.Len(t, page.Items, 1)
		check(t, "List", page.Items[0])

		_, srv = newAPServer(t, http.StatusOK, `{"items":[`+bptMaintenanceRead+`],"page":1,"limit":10,"total":1}`)
		all, err := CollectAll(newTestBillingPackagesFacade(t, srv).ListAll(context.Background(), bpdOrgID, bpdLedgerID, models.BillingPackagesListOpts{}))
		require.NoError(t, err)
		require.Len(t, all, 1)
		check(t, "ListAll", all[0])
	})

	t.Run("leitura-de-servidor-sem-os-campos", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, bptMaintenanceReadWithoutFields)

		bp, err := newTestBillingPackagesFacade(t, srv).Get(context.Background(), bpdOrgID, bpdLedgerID, bpdPlain)
		require.NoError(t, err)

		assert.Equal(t, bpdPlain, bp.ID)
		assert.Empty(t, bp.Timezone)
		assert.Nil(t, bp.Accounting)
	})

	t.Run("update-dos-campos-antigos-manda-o-mesmo-corpo", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, bptMaintenanceRead)

		_, err := newTestBillingPackagesFacade(t, srv).Update(context.Background(), bpdOrgID, bpdLedgerID, bpdDeferrable,
			models.NewUpdateBillingPackageInput().WithLabel("MANUT-RENOMEADO").WithDescription("Pacote revisado").WithEnable(false))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPatch, req.method)
		requireSameBytes(t, `{"description":"Pacote revisado","enable":false,"label":"MANUT-RENOMEADO"}`, req.body, "the update body must be the one sent before the change")
	})
}

// TestBillingPackagesFacade_UpdateIsSentOnce pins that an update is never resent,
// keyed or not: the ledger puts no key guard on the route, so a resend could put
// an old price or receiving account back over a newer edit.
func TestBillingPackagesFacade_UpdateIsSentOnce(t *testing.T) {
	for _, cfg := range keyOnceConfigs() {
		t.Run(cfg.name, func(t *testing.T) {
			assertKeyOnce(t, cfg, http.StatusBadGateway, func(ctx context.Context, v2 V2Services) error {
				_, err := v2.BillingPackages.Update(ctx, bpdOrgID, bpdLedgerID, bpdDeferrable, models.NewUpdateBillingPackageInput().WithFeeAmount("50.00"))
				return err
			})
		})
	}
}

// bpsTwoPages answers a billing-package listing with two pages of limit 2 and
// a total of 3, so the second page ends the iteration.
func bpsTwoPages(r *http.Request) (int, string) {
	if r.URL.Query().Get("page") == "2" {
		return http.StatusOK, `{"items":[{"id":"cccc","label":"B3","type":"volume"}],"page":2,"limit":2,"total":3}`
	}

	return http.StatusOK, `{"items":[{"id":"aaaa","label":"B1","type":"volume"},{"id":"bbbb","label":"B2","type":"volume"}],"page":1,"limit":2,"total":3}`
}

// TestBillingPackagesFacade_SortOrder pins that the billing-package listings
// pass the sort direction on as sort_order, alongside the type filter and on
// every page of the iterators, omit it when unset, and refuse an invalid one
// before any request.
func TestBillingPackagesFacade_SortOrder(t *testing.T) {
	t.Run("billing-listagem-envia-sort-order", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, `{"items":[],"page":1,"limit":3,"total":0}`)

		_, err := newTestBillingPackagesFacade(t, srv).List(context.Background(), bpdOrgID, bpdLedgerID, models.BillingPackagesListOpts{
			PageListOpts: models.PageListOpts{Limit: 3, SortDirection: models.SortDescending},
			Filters:      models.BillingPackagesFilters{Type: models.BillingPackageTypeVolume},
		})
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, bpdPackagesURL, req.path)
		assert.Equal(t, url.Values{"type": {"volume"}, "limit": {"3"}, "sort_order": {"desc"}}, req.query)
	})

	t.Run("billing-listagem-sem-ordenacao-omite-a-chave", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, `{"items":[],"page":1,"limit":3,"total":0}`)

		_, err := newTestBillingPackagesFacade(t, srv).List(context.Background(), bpdOrgID, bpdLedgerID, models.BillingPackagesListOpts{
			PageListOpts: models.PageListOpts{Limit: 3},
			Filters:      models.BillingPackagesFilters{Type: models.BillingPackageTypeVolume},
		})
		require.NoError(t, err)

		req := rec.only(t)
		assert.NotContains(t, req.query, "sort_order")
		assert.Equal(t, url.Values{"type": {"volume"}, "limit": {"3"}}, req.query, "the query sent before sort_order was passed on")
	})

	t.Run("billing-iterador-mantem-a-ordenacao-entre-paginas", func(t *testing.T) {
		opts := models.BillingPackagesListOpts{PageListOpts: models.PageListOpts{Limit: 2, SortDirection: models.SortAscending}}

		for _, tc := range []struct {
			name  string
			count func(f *billingPackagesFacade) (int, error)
		}{
			{"ListAll", func(f *billingPackagesFacade) (int, error) {
				items, err := CollectAll(f.ListAll(context.Background(), bpdOrgID, bpdLedgerID, opts))
				return len(items), err
			}},
			{"ListPages", func(f *billingPackagesFacade) (int, error) {
				n := 0
				for page, err := range f.ListPages(context.Background(), bpdOrgID, bpdLedgerID, opts) {
					if err != nil {
						return n, err
					}

					n += len(page.Items)
				}

				return n, nil
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rec, srv := newAPServerFunc(t, bpsTwoPages)

				n, err := tc.count(newTestBillingPackagesFacade(t, srv))
				require.NoError(t, err)
				assert.Equal(t, 3, n, "items of both pages")

				reqs := rec.all()
				require.Len(t, reqs, 2)
				for i, req := range reqs {
					assert.Equal(t, strconv.Itoa(i+1), req.query.Get("page"))
					assert.Equal(t, "asc", req.query.Get("sort_order"), "page %d", i+1)
				}
			})
		}
	})

	t.Run("direcao-invalida-recusada", func(t *testing.T) {
		opts := models.BillingPackagesListOpts{PageListOpts: models.PageListOpts{SortDirection: "up"}}

		for _, tc := range []struct {
			name string
			call func(f *billingPackagesFacade) error
		}{
			{"List", func(f *billingPackagesFacade) error {
				_, err := f.List(context.Background(), bpdOrgID, bpdLedgerID, opts)
				return err
			}},
			{"ListPages", func(f *billingPackagesFacade) error {
				for _, err := range f.ListPages(context.Background(), bpdOrgID, bpdLedgerID, opts) {
					return err
				}

				return nil
			}},
			{"ListAll", func(f *billingPackagesFacade) error {
				_, err := CollectAll(f.ListAll(context.Background(), bpdOrgID, bpdLedgerID, opts))
				return err
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusOK, `{"items":[],"page":1,"limit":10,"total":0}`)

				err := tc.call(newTestBillingPackagesFacade(t, srv))
				require.Error(t, err)
				assert.True(t, sdkerrors.IsValidationError(err), "err = %v, want a validation error", err)
				assert.Empty(t, rec.all(), "no request is sent")
			})
		}
	})
}
