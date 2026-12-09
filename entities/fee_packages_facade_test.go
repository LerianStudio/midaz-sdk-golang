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
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

const (
	feePackagesOrgID    = "11111111-1111-1111-1111-111111111111"
	feePackagesLedgerID = "22222222-2222-2222-2222-222222222222"
)

func feePackagesBase() string {
	return "/v2/organizations/" + feePackagesOrgID + "/ledgers/" + feePackagesLedgerID + "/packages"
}

// TestFeePackagesFacade_ListAndPaginate pins PAGE-mode pagination against the
// Midaz v4.1 envelope, whose total is the item count of the page itself: the loop
// must keep fetching while a page is full and stop on the first short page.
func TestFeePackagesFacade_ListAndPaginate(t *testing.T) {
	page1 := `{"items":[{"id":"aaaa","feeGroupLabel":"P1","minimumAmount":"100.00","maximumAmount":"1000.00"}],"limit":1,"page":1,"total":1}`
	page2 := `{"items":[{"id":"bbbb","feeGroupLabel":"P2","minimumAmount":"200.00","maximumAmount":"2000.00"}],"limit":1,"page":2,"total":1}`
	page3 := `{"items":[],"limit":1,"page":3,"total":0}`

	var gotPath string
	var seenPages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		page := r.URL.Query().Get("page")
		seenPages = append(seenPages, page)
		w.Header().Set("Content-Type", "application/json")
		switch page {
		case "2":
			_, _ = w.Write([]byte(page2))
		case "3":
			_, _ = w.Write([]byte(page3))
		default:
			_, _ = w.Write([]byte(page1))
		}
	}))
	defer srv.Close()

	facade := newTestFeePackagesFacade(t, srv)

	first, err := facade.List(context.Background(), feePackagesOrgID, feePackagesLedgerID, models.PackagesListOpts{PageListOpts: models.PageListOpts{Limit: 1}})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if gotPath != feePackagesBase() {
		t.Fatalf("path = %q, want %q", gotPath, feePackagesBase())
	}
	if len(first.Items) != 1 || first.Items[0].FeeGroupLabel != "P1" {
		t.Fatalf("List page 1 = %+v", first.Items)
	}

	all, err := CollectAll(facade.All(context.Background(), feePackagesOrgID, feePackagesLedgerID, models.PackagesListOpts{PageListOpts: models.PageListOpts{Limit: 1}}))
	if err != nil {
		t.Fatalf("CollectAll: %v", err)
	}
	if len(all) != 2 || all[0].FeeGroupLabel != "P1" || all[1].FeeGroupLabel != "P2" {
		t.Fatalf("All = %+v (want 2 items across 2 pages; a page-1-only stop is data loss)", all)
	}
}

// TestFeePackagesFacade_StringAmountRoundTrip is the money-adjacent third-rail
// guard: minimum/maximum amounts and fee calculation values must ride the wire
// as JSON strings and survive unchanged — no float hop, no reformat. The value
// 0.333333333333333333 is unrepresentable in float64 and would visibly drift.
func TestFeePackagesFacade_StringAmountRoundTrip(t *testing.T) {
	const precise = "0.333333333333333333"
	resp := `{"id":"cccc","feeGroupLabel":"Precise","minimumAmount":"` + precise + `","maximumAmount":"1000.00",` +
		`"fees":{"admin":{"calculationModel":{"applicationRule":"flat","calculations":[{"type":"percentage","value":"` + precise + `"}]},"creditAccount":"@fees","feeLabel":"Admin","referenceAmount":"originalAmount"}}}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(resp))
	}))
	defer srv.Close()

	pkg, err := newTestFeePackagesFacade(t, srv).Get(context.Background(), feePackagesOrgID, feePackagesLedgerID, "cccc")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if pkg.MinimumAmount != precise {
		t.Fatalf("MinimumAmount = %q, want %q (no float hop)", pkg.MinimumAmount, precise)
	}
	fee, ok := pkg.Fees["admin"]
	if !ok {
		t.Fatalf("fees[admin] missing: %+v", pkg.Fees)
	}
	if len(fee.CalculationModel.Calculations) != 1 || fee.CalculationModel.Calculations[0].Value != precise {
		t.Fatalf("calculation value = %+v, want %q", fee.CalculationModel.Calculations, precise)
	}
}

// TestFeePackagesFacade_CRUD round-trips Create/Get/Update/Delete.
//
//nolint:revive // cognitive-complexity: four CRUD subtests each with their own server closure; matches the repo's per-test convention.
func TestFeePackagesFacade_CRUD(t *testing.T) {
	const id = "33333333-3333-3333-3333-333333333333"

	t.Run("create", func(t *testing.T) {
		var m, p, body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"` + id + `","feeGroupLabel":"Std","minimumAmount":"100.00","maximumAmount":"1000.00"}`))
		}))
		defer srv.Close()

		enable := true
		input := models.NewCreatePackageInput("Std", "100.00", "1000.00", map[string]models.Fee{
			"admin": validFee(),
		}).WithEnable(enable)

		pkg, err := newTestFeePackagesFacade(t, srv).Create(context.Background(), feePackagesOrgID, feePackagesLedgerID, input)
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if m != http.MethodPost || p != feePackagesBase() {
			t.Fatalf("create req = %s %s", m, p)
		}
		if !strings.Contains(body, `"feeGroupLabel":"Std"`) || !strings.Contains(body, `"minimumAmount":"100.00"`) {
			t.Fatalf("body = %q, want flat CreatePackageInput wire shape", body)
		}
		requireNoLedgerIDInRequestBody(t, body)
		if pkg.ID != id || pkg.FeeGroupLabel != "Std" {
			t.Fatalf("Create returned %+v", pkg)
		}
	})

	t.Run("get", func(t *testing.T) {
		var m, p string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","feeGroupLabel":"Std"}`))
		}))
		defer srv.Close()

		pkg, err := newTestFeePackagesFacade(t, srv).Get(context.Background(), feePackagesOrgID, feePackagesLedgerID, id)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if m != http.MethodGet || p != feePackagesBase()+"/"+id {
			t.Fatalf("get req = %s %s", m, p)
		}
		if pkg.ID != id {
			t.Fatalf("Get returned %+v", pkg)
		}
	})

	t.Run("update", func(t *testing.T) {
		var m, p, body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"` + id + `","feeGroupLabel":"Std","maximumAmount":"5000.00"}`))
		}))
		defer srv.Close()

		pkg, err := newTestFeePackagesFacade(t, srv).Update(context.Background(), feePackagesOrgID, feePackagesLedgerID, id, models.NewUpdatePackageInput().WithMaxAmount("5000.00"))
		if err != nil {
			t.Fatalf("Update: %v", err)
		}
		if m != http.MethodPatch || p != feePackagesBase()+"/"+id {
			t.Fatalf("update req = %s %s", m, p)
		}
		if !strings.Contains(body, `"maximumAmount":"5000.00"`) {
			t.Fatalf("body = %q, want marshaled UpdatePackageInput", body)
		}
		if strings.Contains(body, "minimumAmount") {
			t.Fatalf("body = %q, unset fields must be omitted", body)
		}
		if pkg.MaximumAmount != "5000.00" {
			t.Fatalf("Update returned %+v", pkg)
		}
	})

	t.Run("delete", func(t *testing.T) {
		var m, p string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m, p = r.Method, r.URL.Path
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()

		if err := newTestFeePackagesFacade(t, srv).Delete(context.Background(), feePackagesOrgID, feePackagesLedgerID, id); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if m != http.MethodDelete || p != feePackagesBase()+"/"+id {
			t.Fatalf("delete req = %s %s", m, p)
		}
	})
}

// TestFeePackagesFacade_Filters proves the native filter slots reach the wire.
func TestFeePackagesFacade_Filters(t *testing.T) {
	var q url.Values

	var gotPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"limit":3,"total":0}`))
	}))
	defer srv.Close()

	enable := true
	_, err := newTestFeePackagesFacade(t, srv).List(context.Background(), feePackagesOrgID, feePackagesLedgerID, models.PackagesListOpts{
		PageListOpts: models.PageListOpts{Limit: 3},
		Filters: models.PackagesFilters{
			SegmentID:        "seg-1",
			TransactionRoute: "route-1",
			Enable:           &enable,
		},
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}

	// The ledger travels in the PATH on v2, not as a ledgerId query filter.
	if gotPath != feePackagesBase() {
		t.Fatalf("path = %q, want %q", gotPath, feePackagesBase())
	}

	if got := q.Get("ledgerId"); got != "" {
		t.Fatalf("ledgerId query = %q, want empty (ledger is a path segment on v2)", got)
	}

	if got := q.Get("segmentId"); got != "seg-1" {
		t.Fatalf("segmentId = %q, want seg-1", got)
	}
	if got := q.Get("transactionRoute"); got != "route-1" {
		t.Fatalf("transactionRoute = %q, want route-1", got)
	}
	if got := q.Get("enable"); got != "true" {
		t.Fatalf("enable = %q, want true", got)
	}
	if got := q.Get("limit"); got != "3" {
		t.Fatalf("limit = %q, want 3", got)
	}
}

// TestFeePackagesFacade_ErrorDecodes asserts RFC 9457 decode with request-ID.
func TestFeePackagesFacade_ErrorDecodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("X-Request-ID", "req-fee-409")
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"code":"LEDGER-0084","title":"Conflict","status":409}`))
	}))
	defer srv.Close()

	_, err := newTestFeePackagesFacade(t, srv).Get(context.Background(), feePackagesOrgID, feePackagesLedgerID, "33333333-3333-3333-3333-333333333333")
	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}
	if sdkErr.APICode != "LEDGER-0084" || sdkErr.RequestID != "req-fee-409" {
		t.Fatalf("decoded error = %+v", sdkErr)
	}
}

// TestFeePackagesFacade_WriteReplaySafe is the money-path 401-replay guard: the
// create body must survive a token-refresh replay intact.
func TestFeePackagesFacade_WriteReplaySafe(t *testing.T) {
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
		_, _ = w.Write([]byte(`{"id":"33333333-3333-3333-3333-333333333333","feeGroupLabel":"Std"}`))
	}))
	defer srv.Close()

	input := models.NewCreatePackageInput("Std", "100.00", "1000.00", map[string]models.Fee{
		"admin": validFee(),
	}).WithEnable(true)

	_, err := newTestFeePackagesFacade(t, srv).Create(context.Background(), feePackagesOrgID, feePackagesLedgerID, input)
	if err != nil {
		t.Fatalf("Create with one 401 refresh: %v", err)
	}
	if attempts < 2 {
		t.Fatalf("attempts = %d, want >= 2", attempts)
	}
	if !strings.Contains(replayed, `"feeGroupLabel":"Std"`) {
		t.Fatalf("replayed body = %q, want full JSON", replayed)
	}
	// The replayed body must satisfy the same contract as the first attempt.
	requireNoLedgerIDInRequestBody(t, replayed)
}

// TestFeePackagesFacade_Validation rejects bad input before any request leaves.
func TestFeePackagesFacade_Validation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		t.Fatal("no request should reach the server on validation failure")
	}))
	defer srv.Close()

	facade := newTestFeePackagesFacade(t, srv)

	// Missing required fields + empty fees map.
	_, err := facade.Create(context.Background(), feePackagesOrgID, feePackagesLedgerID, &models.CreatePackageInput{})
	if err == nil {
		t.Fatal("Create with empty input must fail validation")
	}

	// Empty PATCH is a no-op round trip.
	_, err = facade.Update(context.Background(), feePackagesOrgID, feePackagesLedgerID, "id", models.NewUpdatePackageInput())
	if err == nil {
		t.Fatal("Update with empty payload must fail validation")
	}
}

// TestFeePackagesFacade_UpdateClearDescription pins the description clear on
// the wire (Midaz 4.7.0+): {"description":null}, a local refusal beside a
// description, and the X-Idempotency rule of every other package PATCH.
func TestFeePackagesFacade_UpdateClearDescription(t *testing.T) {
	const (
		id       = "33333333-3333-3333-3333-333333333333"
		response = `{"id":"` + id + `","feeGroupLabel":"Std"}`
	)

	t.Run("package-limpar-descricao", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, response)

		_, err := newTestFeePackagesFacade(t, srv).Update(context.Background(), feePackagesOrgID, feePackagesLedgerID, id,
			models.NewUpdatePackageInput().WithoutDescription())
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPatch, req.method)
		assert.Equal(t, feePackagesBase()+"/"+id, req.path)
		assert.Equal(t, `{"description":null}`, req.body)
	})

	t.Run("package-limpeza-e-descricao", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, response)

		pkg, err := newTestFeePackagesFacade(t, srv).Update(context.Background(), feePackagesOrgID, feePackagesLedgerID, id,
			models.NewUpdatePackageInput().WithDescription("x").WithoutDescription())
		require.Error(t, err)
		assert.Nil(t, pkg)
		assert.True(t, sdkerrors.IsValidationError(err))
		assert.Contains(t, err.Error(), "description")
		assert.Empty(t, rec.all())
	})

	t.Run("package-limpeza-idempotencia", func(t *testing.T) {
		for name, input := range map[string]*models.UpdatePackageInput{
			"clear":               models.NewUpdatePackageInput().WithoutDescription(),
			"other package PATCH": models.NewUpdatePackageInput().WithMaxAmount("5000.00"),
		} {
			for _, gate := range []bool{false, true} {
				rec, srv := newAPServer(t, http.StatusOK, response)
				ctx := sdkctx.WithIdempotencyKey(context.Background(), "caller-key-1")

				_, err := newFeePackagesFacade(newTestLedgerClient(t, srv), gate).Update(ctx, feePackagesOrgID, feePackagesLedgerID, id, input)
				require.NoError(t, err, "%s gate=%t", name, gate)
				assert.Equal(t, []string{"caller-key-1"}, rec.only(t).header.Values("X-Idempotency"), "%s gate=%t", name, gate)
			}
		}
	})
}

// TestFeePackagesFacade_UpdateMinAmountStringRail is the money-string rail on the
// UPDATE write path: a precise minimum-amount set via WithMinAmount must ride the
// PATCH body as the exact JSON string, no float hop, no reformat.
// 0.333333333333333333 is unrepresentable in float64 and would visibly drift.
func TestFeePackagesFacade_UpdateMinAmountStringRail(t *testing.T) {
	const precise = "0.333333333333333333"
	const id = "33333333-3333-3333-3333-333333333333"

	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"` + id + `","feeGroupLabel":"Std","minimumAmount":"` + precise + `"}`))
	}))
	defer srv.Close()

	_, err := newTestFeePackagesFacade(t, srv).Update(context.Background(), feePackagesOrgID, feePackagesLedgerID, id, models.NewUpdatePackageInput().WithMinAmount(precise))
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !strings.Contains(body, `"minimumAmount":"`+precise+`"`) {
		t.Fatalf("PATCH body = %q, want exact minimumAmount string %q (no float hop)", body, precise)
	}
}

// TestFeePackagesFacade_LedgerIsPathOnly is the midaz v4 contract rail on the
// fee-package create: the ledger scopes the request through the URL alone, and the
// body must carry NO ledgerId. The server removed the field and its schema is
// closed (additionalProperties: false), so a body still carrying it is rejected
// with 400 — the whole fee-package write surface would be dead against midaz v4.
// Every other test here asserts against an SDK-owned mock that accepts any body,
// so this is the only detection for that regression.
func TestFeePackagesFacade_LedgerIsPathOnly(t *testing.T) {
	var gotPath, body string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"aaaa","feeGroupLabel":"Std"}`))
	}))
	defer srv.Close()

	input := models.NewCreatePackageInput("Std", "100.00", "1000.00", map[string]models.Fee{
		"admin": validFee(),
	}).WithEnable(true)

	if _, err := newTestFeePackagesFacade(t, srv).Create(context.Background(), feePackagesOrgID, feePackagesLedgerID, input); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if gotPath != feePackagesBase() {
		t.Fatalf("path = %q, want %q (the ledger scopes the request through the URL)", gotPath, feePackagesBase())
	}

	requireNoLedgerIDInRequestBody(t, body)
}

// requireNoLedgerIDInRequestBody fails if a fee/billing request body carries a
// "ledgerId" key at any depth. midaz v4 removed the field from these request
// schemas and closed them (additionalProperties: false), so the key is a 400 on
// every fee/billing write. Do not weaken this to a top-level-only check.
func requireNoLedgerIDInRequestBody(t *testing.T, body string) {
	t.Helper()

	var decoded any
	if err := json.Unmarshal([]byte(body), &decoded); err != nil {
		t.Fatalf("request body is not valid JSON: %v (%s)", err, body)
	}

	var walk func(node any, path string)
	walk = func(node any, path string) {
		switch v := node.(type) {
		case map[string]any:
			for key, child := range v {
				if key == "ledgerId" {
					t.Fatalf("body = %s\n%s.ledgerId must be absent: midaz v4 rejects the field (closed schema)", body, path)
				}

				walk(child, path+"."+key)
			}
		case []any:
			for i, child := range v {
				walk(child, path+"["+strconv.Itoa(i)+"]")
			}
		}
	}

	walk(decoded, "$")
}

// validFee returns an inner Fee that satisfies CreatePackageInput.Validate's dive
// (server package.go tags: feeLabel/calculationModel/referenceAmount/creditAccount
// required, isDeductibleFrom non-nil, calculation type/value present).
func validFee() models.Fee {
	deductible := false
	return models.Fee{
		CreditAccount:    "@fees",
		FeeLabel:         "Admin",
		ReferenceAmount:  "originalAmount",
		IsDeductibleFrom: &deductible,
		CalculationModel: models.FeeCalculationModel{
			ApplicationRule: "flatFee",
			Calculations:    []models.Calculation{{Type: "flat", Value: "10.00"}},
		},
	}
}

func newTestFeePackagesFacade(t *testing.T, srv *httptest.Server) *feePackagesFacade {
	t.Helper()
	return newFeePackagesFacade(newTestLedgerClient(t, srv), true)
}

// Identifiers of the captured deferrable exchanges below.
const (
	fpdOrgID       = "01a23218-96bf-7b94-b29a-fd709be894dd"
	fpdLedgerID    = "01a23218-96ca-7715-b090-e036f095d240"
	fpdPackagesURL = "/v2/organizations/" + fpdOrgID + "/ledgers/" + fpdLedgerID + "/packages"
	fpdDeferrable  = "01a23218-9762-7132-96f6-694d9c9b2faf"
	fpdPlain       = "01a23218-9779-7814-900a-9d8b6c03a72a"
)

// The literals below are request and response bodies captured from a local
// Midaz ledger (develop, contract of 4.6.0), in compact form with the server's
// key order for responses and the SDK's key order for requests, except the one
// marked as derived.
const (
	// POST packages, fee with deferrable true: request body
	fpdDeferrableRequest = `{"feeGroupLabel":"PKG-ADIAVEL-1796136801","segmentId":null,"transactionRoute":"7792a895-68cf-4141-86c9-7f44f4a78286","minimumAmount":"10.00","maximumAmount":"100000.00","fees":{"adiavel":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.00"}]},"creditAccount":"@fees-1796136801","feeLabel":"Adiavel","isDeductibleFrom":false,"referenceAmount":"originalAmount","deferrable":true}},"enable":true}`
	// POST packages, fee with deferrable true: 201 body
	fpdDeferrableCreated = `{"id":"01a23218-9762-7132-96f6-694d9c9b2faf","feeGroupLabel":"PKG-ADIAVEL-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"7792a895-68cf-4141-86c9-7f44f4a78286","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"adiavel":{"feeLabel":"Adiavel","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":true}},"enable":true,"createdAt":"2026-12-01T14:53:22.146076666Z","updatedAt":"2026-12-01T14:53:22.146076666Z","deletedAt":null}`
	// POST packages, fee without deferrable: request body
	fpdPlainRequest = `{"feeGroupLabel":"PKG-SEM-1796136801","segmentId":null,"transactionRoute":"f08e57b5-65de-4683-be6d-3a4c16861afe","minimumAmount":"10.00","maximumAmount":"100000.00","fees":{"simples":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.00"}]},"creditAccount":"@fees-1796136801","feeLabel":"Simples","isDeductibleFrom":false,"referenceAmount":"originalAmount"}},"enable":true}`
	// POST packages, fee without deferrable: 201 body
	fpdPlainCreated = `{"id":"01a23218-9779-7814-900a-9d8b6c03a72a","feeGroupLabel":"PKG-SEM-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"f08e57b5-65de-4683-be6d-3a4c16861afe","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"simples":{"feeLabel":"Simples","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":false}},"enable":true,"createdAt":"2026-12-01T14:53:22.169525559Z","updatedAt":"2026-12-01T14:53:22.169525559Z","deletedAt":null}`
	// POST packages, fee both deductible and deferrable: request body
	fpdDeductibleDeferrableRequest = `{"feeGroupLabel":"PKG-DED-1796136801","segmentId":null,"transactionRoute":"3feb35e9-fcfe-4a97-862a-e922411e37b8","minimumAmount":"10.00","maximumAmount":"100000.00","fees":{"dedadi":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.00"}]},"creditAccount":"@fees-1796136801","feeLabel":"DedAdi","isDeductibleFrom":true,"referenceAmount":"originalAmount","deferrable":true}},"enable":true}`
	// POST packages, fee both deductible and deferrable, 422/0530
	fpdErrDeductibleDeferrableCreate = `{"type":"https://errors.lerian.studio/v1/0530","title":"Deductible fee cannot be deferrable","status":422,"detail":"Fee dedadi is deducted from the payment (isDeductibleFrom true), so it cannot be deferrable. Set deferrable to false or isDeductibleFrom to false.","code":"0530"}`
	// GET packages/{id}, package with a deferrable fee, 200
	fpdDeferrableRead = `{"id":"01a23218-9762-7132-96f6-694d9c9b2faf","feeGroupLabel":"PKG-ADIAVEL-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"7792a895-68cf-4141-86c9-7f44f4a78286","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"adiavel":{"feeLabel":"Adiavel","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":true}},"enable":true,"createdAt":"2026-12-01T14:53:22.146Z","updatedAt":"2026-12-01T14:53:22.146Z","deletedAt":null}`
	// GET packages/{id}, package whose fee was created without deferrable, 200
	fpdPlainRead = `{"id":"01a23218-9779-7814-900a-9d8b6c03a72a","feeGroupLabel":"PKG-SEM-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"f08e57b5-65de-4683-be6d-3a4c16861afe","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"simples":{"feeLabel":"Simples","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":false}},"enable":true,"createdAt":"2026-12-01T14:53:22.169Z","updatedAt":"2026-12-01T14:53:22.169Z","deletedAt":null}`
	// Derived: fpdDeferrableRead without the deferrable key, as a server that
	// does not know the field answers.
	fpdReadWithoutDeferrable = `{"id":"01a23218-9762-7132-96f6-694d9c9b2faf","feeGroupLabel":"PKG-ADIAVEL-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"7792a895-68cf-4141-86c9-7f44f4a78286","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"adiavel":{"feeLabel":"Adiavel","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801"}},"enable":true,"createdAt":"2026-12-01T14:53:22.146Z","updatedAt":"2026-12-01T14:53:22.146Z","deletedAt":null}`
	// PATCH packages/{id}, fee without deferrable on a deferrable fee: request body
	fpdUpdateKeepRequest = `{"fees":{"adiavel":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.50"}]},"creditAccount":"@fees-1796136801","feeLabel":"Adiavel","isDeductibleFrom":false,"referenceAmount":"originalAmount"}}}`
	// PATCH packages/{id}, fee without deferrable on a deferrable fee: 200 body,
	// the stored deferrable kept
	fpdUpdateKeepResponse = `{"id":"01a23218-9762-7132-96f6-694d9c9b2faf","feeGroupLabel":"PKG-ADIAVEL-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"7792a895-68cf-4141-86c9-7f44f4a78286","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"adiavel":{"feeLabel":"Adiavel","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.5"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":true}},"enable":true,"createdAt":"2026-12-01T14:53:22.146Z","updatedAt":"2026-12-01T14:53:22.206Z","deletedAt":null}`
	// GET packages/{id} after the update without deferrable, 200
	fpdReadAfterKeep = `{"id":"01a23218-9762-7132-96f6-694d9c9b2faf","feeGroupLabel":"PKG-ADIAVEL-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"7792a895-68cf-4141-86c9-7f44f4a78286","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"adiavel":{"feeLabel":"Adiavel","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.5"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":true}},"enable":true,"createdAt":"2026-12-01T14:53:22.146Z","updatedAt":"2026-12-01T14:53:22.206Z","deletedAt":null}`
	// PATCH packages/{id}, fee with deferrable true: request body
	fpdUpdateOnRequest = `{"fees":{"simples":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.00"}]},"creditAccount":"@fees-1796136801","feeLabel":"Simples","isDeductibleFrom":false,"referenceAmount":"originalAmount","deferrable":true}}}`
	// PATCH packages/{id}, fee with deferrable true: 200 body
	fpdUpdateOnResponse = `{"id":"01a23218-9779-7814-900a-9d8b6c03a72a","feeGroupLabel":"PKG-SEM-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"f08e57b5-65de-4683-be6d-3a4c16861afe","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"simples":{"feeLabel":"Simples","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":true}},"enable":true,"createdAt":"2026-12-01T14:53:22.169Z","updatedAt":"2026-12-01T14:53:22.236Z","deletedAt":null}`
	// PATCH packages/{id}, fee with deferrable false: request body
	fpdUpdateOffRequest = `{"fees":{"simples":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.00"}]},"creditAccount":"@fees-1796136801","feeLabel":"Simples","isDeductibleFrom":false,"referenceAmount":"originalAmount","deferrable":false}}}`
	// PATCH packages/{id}, fee with deferrable false: 200 body
	fpdUpdateOffResponse = `{"id":"01a23218-9779-7814-900a-9d8b6c03a72a","feeGroupLabel":"PKG-SEM-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"f08e57b5-65de-4683-be6d-3a4c16861afe","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"simples":{"feeLabel":"Simples","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":false}},"enable":true,"createdAt":"2026-12-01T14:53:22.169Z","updatedAt":"2026-12-01T14:53:22.257Z","deletedAt":null}`
	// PATCH packages/{id}, the fees of fpdReadAfterKeep sent back: request body
	fpdUpdateResentRequest = `{"fees":{"adiavel":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.5"}]},"creditAccount":"@fees-1796136801","feeLabel":"Adiavel","isDeductibleFrom":false,"referenceAmount":"originalAmount","deferrable":true}}}`
	// PATCH packages/{id}, the fees of fpdReadAfterKeep sent back: 200 body
	fpdUpdateResentResponse = `{"id":"01a23218-9762-7132-96f6-694d9c9b2faf","feeGroupLabel":"PKG-ADIAVEL-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"7792a895-68cf-4141-86c9-7f44f4a78286","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"adiavel":{"feeLabel":"Adiavel","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.5"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":true}},"enable":true,"createdAt":"2026-12-01T14:53:22.146Z","updatedAt":"2026-12-01T14:53:22.284Z","deletedAt":null}`
	// PATCH packages/{id}, a deferrable fee made deductible: request body
	fpdUpdateDeductibleRequest = `{"fees":{"adiavel":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.50"}]},"creditAccount":"@fees-1796136801","feeLabel":"Adiavel","isDeductibleFrom":true,"referenceAmount":"originalAmount"}}}`
	// PATCH packages/{id}, a deferrable fee made deductible, 422/0530
	fpdErrDeductibleDeferrableUpdate = `{"type":"https://errors.lerian.studio/v1/0530","title":"Deductible fee cannot be deferrable","status":422,"detail":"Fee adiavel is deducted from the payment (isDeductibleFrom true), so it cannot be deferrable. Set deferrable to false or isDeductibleFrom to false.","code":"0530"}`
)

// fpdFee builds a flat fee of the captured exchanges, without deferrable.
func fpdFee(label, value string, deductible bool) models.Fee {
	return models.Fee{
		CalculationModel: models.FeeCalculationModel{
			ApplicationRule: "flatFee",
			Calculations:    []models.Calculation{{Type: "flat", Value: value}},
		},
		CreditAccount:    "@fees-1796136801",
		FeeLabel:         label,
		IsDeductibleFrom: &deductible,
		ReferenceAmount:  "originalAmount",
	}
}

// fpdDeferrableFee returns fee with Deferrable set to the given value.
func fpdDeferrableFee(fee models.Fee, deferrable bool) models.Fee {
	fee.Deferrable = &deferrable

	return fee
}

// fpdCreateInput builds the create input of the captured exchanges.
func fpdCreateInput(label, route, key string, fee models.Fee) *models.CreatePackageInput {
	return models.NewCreatePackageInput(label, "10.00", "100000.00", map[string]models.Fee{key: fee}).
		WithTransactionRoute(route).
		WithEnable(true)
}

// TestFeePackagesFacade_Deferrable pins, over the wire, the optional
// deferrable field of fee package fees on Create, Get and Update against the
// captured exchanges.
func TestFeePackagesFacade_Deferrable(t *testing.T) {
	t.Run("tarifa-adiavel-criada", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, fpdDeferrableCreated)

		pkg, err := newTestFeePackagesFacade(t, srv).Create(context.Background(), fpdOrgID, fpdLedgerID,
			fpdCreateInput("PKG-ADIAVEL-1796136801", "7792a895-68cf-4141-86c9-7f44f4a78286", "adiavel",
				fpdDeferrableFee(fpdFee("Adiavel", "1.00", false), true)))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPost, req.method)
		assert.Equal(t, fpdPackagesURL, req.path)
		assert.JSONEq(t, fpdDeferrableRequest, req.body)

		deferrable := pkg.Fees["adiavel"].Deferrable
		require.NotNil(t, deferrable)
		assert.True(t, *deferrable)
	})

	t.Run("corpo-de-pacote-sem-deferrable", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, fpdPlainCreated)

		_, err := newTestFeePackagesFacade(t, srv).Create(context.Background(), fpdOrgID, fpdLedgerID,
			fpdCreateInput("PKG-SEM-1796136801", "f08e57b5-65de-4683-be6d-3a4c16861afe", "simples",
				fpdFee("Simples", "1.00", false)))
		require.NoError(t, err)

		body := rec.only(t).body
		assert.JSONEq(t, fpdPlainRequest, body)
		assert.NotContains(t, body, `"deferrable"`)
	})

	t.Run("leitura-de-pacote-com-tarifa-adiavel", func(t *testing.T) {
		for _, tc := range []struct {
			id, body, key string
			want          bool
		}{
			{fpdDeferrable, fpdDeferrableRead, "adiavel", true},
			{fpdPlain, fpdPlainRead, "simples", false},
		} {
			rec, srv := newAPServer(t, http.StatusOK, tc.body)

			pkg, err := newTestFeePackagesFacade(t, srv).Get(context.Background(), fpdOrgID, fpdLedgerID, tc.id)
			require.NoError(t, err)

			assert.Equal(t, fpdPackagesURL+"/"+tc.id, rec.only(t).path)
			deferrable := pkg.Fees[tc.key].Deferrable
			require.NotNil(t, deferrable, "fees[%s] carries the field", tc.key)
			assert.Equal(t, tc.want, *deferrable)
		}
	})

	t.Run("leitura-de-pacote-sem-deferrable", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, fpdReadWithoutDeferrable)

		pkg, err := newTestFeePackagesFacade(t, srv).Get(context.Background(), fpdOrgID, fpdLedgerID, fpdDeferrable)
		require.NoError(t, err)

		require.Contains(t, pkg.Fees, "adiavel")
		assert.Nil(t, pkg.Fees["adiavel"].Deferrable, "absent, not false")
	})

	t.Run("update-liga-adiamento", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fpdUpdateOnResponse)

		pkg, err := newTestFeePackagesFacade(t, srv).Update(context.Background(), fpdOrgID, fpdLedgerID, fpdPlain,
			models.NewUpdatePackageInput().WithFees(map[string]models.Fee{
				"simples": fpdDeferrableFee(fpdFee("Simples", "1.00", false), true),
			}))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPatch, req.method)
		assert.Equal(t, fpdPackagesURL+"/"+fpdPlain, req.path)
		assert.JSONEq(t, fpdUpdateOnRequest, req.body)
		require.NotNil(t, pkg.Fees["simples"].Deferrable)
		assert.True(t, *pkg.Fees["simples"].Deferrable)
	})

	t.Run("update-desliga-adiamento", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fpdUpdateOffResponse)

		pkg, err := newTestFeePackagesFacade(t, srv).Update(context.Background(), fpdOrgID, fpdLedgerID, fpdPlain,
			models.NewUpdatePackageInput().WithFees(map[string]models.Fee{
				"simples": fpdDeferrableFee(fpdFee("Simples", "1.00", false), false),
			}))
		require.NoError(t, err)

		body := rec.only(t).body
		assert.JSONEq(t, fpdUpdateOffRequest, body)
		assert.Contains(t, body, `"deferrable":false`, "an explicit false is sent, not omitted")
		require.NotNil(t, pkg.Fees["simples"].Deferrable)
		assert.False(t, *pkg.Fees["simples"].Deferrable)
	})

	t.Run("update-sem-deferrable-mantem", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fpdUpdateKeepResponse)

		pkg, err := newTestFeePackagesFacade(t, srv).Update(context.Background(), fpdOrgID, fpdLedgerID, fpdDeferrable,
			models.NewUpdatePackageInput().WithFees(map[string]models.Fee{
				"adiavel": fpdFee("Adiavel", "1.50", false),
			}))
		require.NoError(t, err)

		body := rec.only(t).body
		assert.JSONEq(t, fpdUpdateKeepRequest, body)
		assert.NotContains(t, body, `"deferrable"`)
		require.NotNil(t, pkg.Fees["adiavel"].Deferrable, "the server keeps the stored value")
		assert.True(t, *pkg.Fees["adiavel"].Deferrable)
	})

	t.Run("tarifa-lida-e-reenviada", func(t *testing.T) {
		rec, srv := newAPServerFunc(t, func(r *http.Request) (int, string) {
			if r.Method == http.MethodGet {
				return http.StatusOK, fpdReadAfterKeep
			}

			return http.StatusOK, fpdUpdateResentResponse
		})
		facade := newTestFeePackagesFacade(t, srv)

		read, err := facade.Get(context.Background(), fpdOrgID, fpdLedgerID, fpdDeferrable)
		require.NoError(t, err)

		_, err = facade.Update(context.Background(), fpdOrgID, fpdLedgerID, fpdDeferrable,
			models.NewUpdatePackageInput().WithFees(read.Fees))
		require.NoError(t, err)

		reqs := rec.all()
		require.Len(t, reqs, 2)
		assert.Equal(t, http.MethodPatch, reqs[1].method)
		assert.JSONEq(t, fpdUpdateResentRequest, reqs[1].body)
	})

	t.Run("recusa-de-tarifa-dedutivel-e-adiavel", func(t *testing.T) {
		for _, tc := range []struct {
			name, request, response string
			call                    func(ctx context.Context, f *feePackagesFacade) (bool, error)
		}{
			{"create", fpdDeductibleDeferrableRequest, fpdErrDeductibleDeferrableCreate, func(ctx context.Context, f *feePackagesFacade) (bool, error) {
				got, err := f.Create(ctx, fpdOrgID, fpdLedgerID, fpdCreateInput("PKG-DED-1796136801", "3feb35e9-fcfe-4a97-862a-e922411e37b8", "dedadi",
					fpdDeferrableFee(fpdFee("DedAdi", "1.00", true), true)))
				return got == nil, err
			}},
			{"update", fpdUpdateDeductibleRequest, fpdErrDeductibleDeferrableUpdate, func(ctx context.Context, f *feePackagesFacade) (bool, error) {
				got, err := f.Update(ctx, fpdOrgID, fpdLedgerID, fpdDeferrable, models.NewUpdatePackageInput().WithFees(map[string]models.Fee{
					"adiavel": fpdFee("Adiavel", "1.50", true),
				}))
				return got == nil, err
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusUnprocessableEntity, tc.response)

				isNil, err := tc.call(context.Background(), newTestFeePackagesFacade(t, srv))
				require.Error(t, err)

				assert.JSONEq(t, tc.request, rec.only(t).body, "the request reaches the server with the fields as given")

				var sdkErr *sdkerrors.Error
				require.ErrorAs(t, err, &sdkErr)
				assert.Equal(t, http.StatusUnprocessableEntity, sdkerrors.GetStatusCode(err))
				assert.Equal(t, "0530", sdkErr.APICode)
				assert.True(t, isNil)
			})
		}
	})
}

// TestFeePackagesFacade_BodiesWithoutDeferrableUnchanged pins, byte for byte,
// what a caller that never sets deferrable sends on a fee-package create and on
// an update with caller-built fees: method, path, no idempotency headers under
// the default configuration, and the exact body, which carries no deferrable
// key.
func TestFeePackagesFacade_BodiesWithoutDeferrableUnchanged(t *testing.T) {
	t.Run("pacotes-existentes-inalterados", func(t *testing.T) {
		for _, tc := range []struct {
			name, method, path, response, want string
			call                               func(ctx context.Context, f *feePackagesFacade) error
		}{
			{"create", http.MethodPost, fpdPackagesURL, fpdPlainCreated, fpdPlainRequest, func(ctx context.Context, f *feePackagesFacade) error {
				_, err := f.Create(ctx, fpdOrgID, fpdLedgerID, fpdCreateInput("PKG-SEM-1796136801", "f08e57b5-65de-4683-be6d-3a4c16861afe", "simples",
					fpdFee("Simples", "1.00", false)))
				return err
			}},
			{"update with caller-built fees", http.MethodPatch, fpdPackagesURL + "/" + fpdDeferrable, fpdUpdateKeepResponse, fpdUpdateKeepRequest, func(ctx context.Context, f *feePackagesFacade) error {
				_, err := f.Update(ctx, fpdOrgID, fpdLedgerID, fpdDeferrable, models.NewUpdatePackageInput().WithFees(map[string]models.Fee{
					"adiavel": fpdFee("Adiavel", "1.50", false),
				}))
				return err
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusOK, tc.response)

				require.NoError(t, tc.call(context.Background(), newFeePackagesFacade(newTestLedgerClient(t, srv), false)))

				req := rec.only(t)
				assert.Equal(t, tc.method, req.method)
				assert.Equal(t, tc.path, req.path)
				assert.Empty(t, req.header.Values(idempotencyHeader))
				assert.Empty(t, req.header.Values(ttlHeader))
				assert.Equal(t, tc.want, req.body)
			})
		}
	})
}

// Fee-package rounding exchanges, derived from the captured fpdPlain* bodies
// above by adding the rounding key in the shape of the 4.6.0 contract
// (FeeRounding, omitted from a package that has none).
const (
	// Derived: fpdPlainRequest with a rounding of scale 2 and mode floor.
	fprRoundingRequest = `{"feeGroupLabel":"PKG-SEM-1796136801","segmentId":null,"transactionRoute":"f08e57b5-65de-4683-be6d-3a4c16861afe","minimumAmount":"10.00","maximumAmount":"100000.00","fees":{"simples":{"calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1.00"}]},"creditAccount":"@fees-1796136801","feeLabel":"Simples","isDeductibleFrom":false,"referenceAmount":"originalAmount"}},"enable":true,"rounding":{"scale":2,"mode":"floor"}}`
	// Derived: fpdPlainCreated with a rounding of scale 2 and mode floor.
	fprRoundingCreated = `{"id":"01a23218-9779-7814-900a-9d8b6c03a72a","feeGroupLabel":"PKG-SEM-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"f08e57b5-65de-4683-be6d-3a4c16861afe","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"simples":{"feeLabel":"Simples","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":false}},"rounding":{"scale":2,"mode":"floor"},"enable":true,"createdAt":"2026-12-01T14:53:22.169525559Z","updatedAt":"2026-12-01T14:53:22.169525559Z","deletedAt":null}`
	// Derived: PATCH that only replaces the rounding: request body.
	fprUpdateRoundingRequest = `{"rounding":{"scale":4,"mode":"halfUp"}}`
	// Derived: fpdPlainRead with the rounding of fprUpdateRoundingRequest.
	fprUpdateRoundingResponse = `{"id":"01a23218-9779-7814-900a-9d8b6c03a72a","feeGroupLabel":"PKG-SEM-1796136801","description":null,"segmentId":null,"ledgerId":"01a23218-96ca-7715-b090-e036f095d240","transactionRoute":"f08e57b5-65de-4683-be6d-3a4c16861afe","minimumAmount":"10","maximumAmount":"100000","waivedAccounts":null,"fees":{"simples":{"feeLabel":"Simples","calculationModel":{"applicationRule":"flatFee","calculations":[{"type":"flat","value":"1"}]},"referenceAmount":"originalAmount","isDeductibleFrom":false,"creditAccount":"@fees-1796136801","deferrable":false}},"rounding":{"scale":4,"mode":"halfUp"},"enable":true,"createdAt":"2026-12-01T14:53:22.169Z","updatedAt":"2026-12-01T14:55:10.042Z","deletedAt":null}`
	// Derived: the 400/0053 refusal of a closed schema that does not know the
	// rounding field, as a server before 4.6.0 answers.
	fprErrUnknownRounding = `{"type":"https://errors.lerian.studio/v1/0053","title":"Unexpected Fields in the Request","status":400,"detail":"The request body contains more fields than expected. Please send only the allowed fields as per the documentation. The unexpected fields are listed in the fields object.","errors":[{"message":"unexpected field","location":"rounding","value":{"scale":2,"mode":"floor"}}],"code":"0053"}`
)

// requireSameBytes fails unless got is byte for byte equal to want. It backs
// the scenarios whose spec requires the body sent to be identical to the one
// sent before the change; a semantic JSON comparison would hide a change of key
// order or spacing there.
func requireSameBytes(t *testing.T, want, got, label string) {
	t.Helper()

	if got != want {
		t.Fatalf("%s: not byte for byte equal\nwant: %s\ngot:  %s", label, want, got)
	}
}

// fprPlainInput builds the create input of fpdPlainRequest.
func fprPlainInput() *models.CreatePackageInput {
	return fpdCreateInput("PKG-SEM-1796136801", "f08e57b5-65de-4683-be6d-3a4c16861afe", "simples", fpdFee("Simples", "1.00", false))
}

// newRetryingFeePackagesFacade builds the facade over a ledger client whose
// retry engine is ENABLED and with idempotency on, so a create carries a key
// and a retryable write would be retried.
func newRetryingFeePackagesFacade(t *testing.T, srv *httptest.Server) *feePackagesFacade {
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

	return newFeePackagesFacade(planes.Ledger, true)
}

// TestFeePackagesFacade_Rounding pins, over the wire, the optional rounding of
// a fee package on Create, Get, List and Update.
func TestFeePackagesFacade_Rounding(t *testing.T) {
	t.Run("criacao-envia-rounding", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, fprRoundingCreated)

		pkg, err := newTestFeePackagesFacade(t, srv).Create(context.Background(), fpdOrgID, fpdLedgerID,
			fprPlainInput().WithRounding(models.FeeRounding{Scale: 2, Mode: models.FeeRoundingModeFloor}))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPost, req.method)
		assert.Equal(t, fpdPackagesURL, req.path)
		assert.JSONEq(t, fprRoundingRequest, req.body)

		require.NotNil(t, pkg.Rounding)
		assert.Equal(t, models.FeeRounding{Scale: 2, Mode: models.FeeRoundingModeFloor}, *pkg.Rounding)
	})

	t.Run("criacao-sem-rounding-omite-a-chave", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, fpdPlainCreated)

		pkg, err := newFeePackagesFacade(newTestLedgerClient(t, srv), false).Create(context.Background(), fpdOrgID, fpdLedgerID, fprPlainInput())
		require.NoError(t, err)

		body := rec.only(t).body
		requireSameBytes(t, fpdPlainRequest, body, "the body must be the one sent before the field existed")
		assert.NotContains(t, body, `"rounding"`)
		assert.Nil(t, pkg.Rounding)
	})

	t.Run("update-somente-rounding", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fprUpdateRoundingResponse)

		pkg, err := newTestFeePackagesFacade(t, srv).Update(context.Background(), fpdOrgID, fpdLedgerID, fpdPlain,
			models.NewUpdatePackageInput().WithRounding(models.FeeRounding{Scale: 4, Mode: models.FeeRoundingModeHalfUp}))
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, http.MethodPatch, req.method)
		assert.Equal(t, fpdPackagesURL+"/"+fpdPlain, req.path)
		assert.JSONEq(t, fprUpdateRoundingRequest, req.body)

		require.NotNil(t, pkg.Rounding)
		assert.Equal(t, models.FeeRounding{Scale: 4, Mode: models.FeeRoundingModeHalfUp}, *pkg.Rounding)
	})

	t.Run("update-sem-rounding-preserva-o-corpo", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, fpdPlainRead)

		_, err := newTestFeePackagesFacade(t, srv).Update(context.Background(), fpdOrgID, fpdLedgerID, fpdPlain,
			models.NewUpdatePackageInput().WithDescription("Pacote de tarifa revisado"))
		require.NoError(t, err)

		requireSameBytes(t, `{"description":"Pacote de tarifa revisado"}`, rec.only(t).body, "the update body must be the one sent before the field existed")
	})

	t.Run("leitura-com-rounding", func(t *testing.T) {
		want := models.FeeRounding{Scale: 2, Mode: models.FeeRoundingModeFloor}

		rec, srv := newAPServer(t, http.StatusOK, fprRoundingCreated)
		pkg, err := newTestFeePackagesFacade(t, srv).Get(context.Background(), fpdOrgID, fpdLedgerID, fpdPlain)
		require.NoError(t, err)
		assert.Equal(t, fpdPackagesURL+"/"+fpdPlain, rec.only(t).path)
		require.NotNil(t, pkg.Rounding, "Get")
		assert.Equal(t, want, *pkg.Rounding, "Get")

		_, srv = newAPServer(t, http.StatusOK, `{"items":[`+fprRoundingCreated+`],"limit":10,"page":1,"total":1}`)
		page, err := newTestFeePackagesFacade(t, srv).List(context.Background(), fpdOrgID, fpdLedgerID, models.PackagesListOpts{})
		require.NoError(t, err)
		require.Len(t, page.Items, 1)
		require.NotNil(t, page.Items[0].Rounding, "List")
		assert.Equal(t, want, *page.Items[0].Rounding, "List")

		_, srv = newAPServer(t, http.StatusOK, `{"items":[`+fprRoundingCreated+`],"limit":10,"page":1,"total":1}`)
		all, err := CollectAll(newTestFeePackagesFacade(t, srv).All(context.Background(), fpdOrgID, fpdLedgerID, models.PackagesListOpts{}))
		require.NoError(t, err)
		require.Len(t, all, 1)
		require.NotNil(t, all[0].Rounding, "All")
		assert.Equal(t, want, *all[0].Rounding, "All")
	})

	t.Run("leitura-sem-rounding", func(t *testing.T) {
		_, srv := newAPServer(t, http.StatusOK, fpdPlainRead)

		pkg, err := newTestFeePackagesFacade(t, srv).Get(context.Background(), fpdOrgID, fpdLedgerID, fpdPlain)
		require.NoError(t, err)

		assert.Equal(t, fpdPlain, pkg.ID)
		assert.Nil(t, pkg.Rounding, "absent, not a rounding of scale zero")
	})

	t.Run("servidor-anterior-recusa-o-campo", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusBadRequest, fprErrUnknownRounding)

		pkg, err := newRetryingFeePackagesFacade(t, srv).Create(context.Background(), fpdOrgID, fpdLedgerID,
			fprPlainInput().WithRounding(models.FeeRounding{Scale: 2, Mode: models.FeeRoundingModeFloor}))
		require.Error(t, err)
		assert.Nil(t, pkg)

		req := rec.only(t)
		assert.JSONEq(t, fprRoundingRequest, req.body, "the request is sent once, with the rounding key")
		assert.NotEmpty(t, req.header.Get(idempotencyHeader), "the create carries a key, so a retryable write would be retried")

		var sdkErr *sdkerrors.Error
		require.ErrorAs(t, err, &sdkErr)
		assert.Equal(t, http.StatusBadRequest, sdkerrors.GetStatusCode(err))
		assert.Equal(t, "0053", sdkErr.APICode)
	})

	t.Run("control: the retry engine is on", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusServiceUnavailable, "")

		_, err := newRetryingFeePackagesFacade(t, srv).Get(context.Background(), fpdOrgID, fpdLedgerID, fpdPlain)
		require.Error(t, err)
		assert.Greater(t, len(rec.all()), 1, "a read is retried on 503, or the single refusal above proves nothing")
	})
}

// TestFeePackagesFacade_RoundingRefusedLocally pins the local refusal of a
// rounding out of the contract on Create and Update: a validation error that
// cites the field, and no request.
func TestFeePackagesFacade_RoundingRefusedLocally(t *testing.T) {
	for _, tc := range []struct {
		name     string
		rounding models.FeeRounding
		wantKey  string
	}{
		{"escala-fora-da-faixa-recusada", models.FeeRounding{Scale: 19, Mode: models.FeeRoundingModeFloor}, "rounding.scale"},
		{"modo-desconhecido-recusado", models.FeeRounding{Scale: 2, Mode: "ceil"}, "rounding.mode"},
	} {
		for _, op := range []struct {
			name string
			call func(ctx context.Context, f *feePackagesFacade) (*models.FeePackage, error)
		}{
			{"create", func(ctx context.Context, f *feePackagesFacade) (*models.FeePackage, error) {
				return f.Create(ctx, fpdOrgID, fpdLedgerID, fprPlainInput().WithRounding(tc.rounding))
			}},
			{"update", func(ctx context.Context, f *feePackagesFacade) (*models.FeePackage, error) {
				return f.Update(ctx, fpdOrgID, fpdLedgerID, fpdPlain, models.NewUpdatePackageInput().WithRounding(tc.rounding))
			}},
		} {
			t.Run(tc.name+"/"+op.name, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusOK, fpdPlainRead)

				pkg, err := op.call(context.Background(), newTestFeePackagesFacade(t, srv))
				require.Error(t, err)
				assert.Nil(t, pkg)

				assert.True(t, sdkerrors.IsValidationError(err), "err = %v, want a validation error", err)
				assert.Contains(t, err.Error(), tc.wantKey)
				assert.Empty(t, rec.all(), "no request is sent")
			})
		}
	}
}

// fpsTwoPages answers a fee-package listing with two pages of limit 2: a full
// first page and a short second one, which ends the iteration.
func fpsTwoPages(r *http.Request) (int, string) {
	if r.URL.Query().Get("page") == "2" {
		return http.StatusOK, `{"items":[{"id":"cccc","feeGroupLabel":"P3"}],"limit":2,"page":2,"total":1}`
	}

	return http.StatusOK, `{"items":[{"id":"aaaa","feeGroupLabel":"P1"},{"id":"bbbb","feeGroupLabel":"P2"}],"limit":2,"page":1,"total":2}`
}

// TestFeePackagesFacade_SortOrder pins that the fee-package listings pass the
// sort direction on as sort_order, on every page of the iterators, omit it when
// unset, and refuse an invalid one before any request.
func TestFeePackagesFacade_SortOrder(t *testing.T) {
	t.Run("pacotes-listagem-envia-sort-order", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, `{"items":[],"limit":3,"page":1,"total":0}`)

		_, err := newTestFeePackagesFacade(t, srv).List(context.Background(), feePackagesOrgID, feePackagesLedgerID, models.PackagesListOpts{
			PageListOpts: models.PageListOpts{Limit: 3, SortDirection: models.SortAscending},
		})
		require.NoError(t, err)

		req := rec.only(t)
		assert.Equal(t, feePackagesBase(), req.path)
		assert.Equal(t, url.Values{"limit": {"3"}, "sort_order": {"asc"}}, req.query)
	})

	t.Run("pacotes-listagem-sem-ordenacao-omite-a-chave", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusOK, `{"items":[],"limit":3,"page":1,"total":0}`)

		enable := true
		_, err := newTestFeePackagesFacade(t, srv).List(context.Background(), feePackagesOrgID, feePackagesLedgerID, models.PackagesListOpts{
			PageListOpts: models.PageListOpts{Limit: 3},
			Filters:      models.PackagesFilters{SegmentID: "seg-1", TransactionRoute: "route-1", Enable: &enable},
		})
		require.NoError(t, err)

		req := rec.only(t)
		assert.NotContains(t, req.query, "sort_order")
		assert.Equal(t, url.Values{"segmentId": {"seg-1"}, "transactionRoute": {"route-1"}, "enable": {"true"}, "limit": {"3"}}, req.query,
			"the query sent before sort_order was passed on")
	})

	t.Run("pacotes-iterador-mantem-a-ordenacao-entre-paginas", func(t *testing.T) {
		opts := models.PackagesListOpts{PageListOpts: models.PageListOpts{Limit: 2, SortDirection: models.SortDescending}}

		for _, tc := range []struct {
			name  string
			count func(f *feePackagesFacade) (int, error)
		}{
			{"All", func(f *feePackagesFacade) (int, error) {
				items, err := CollectAll(f.All(context.Background(), feePackagesOrgID, feePackagesLedgerID, opts))
				return len(items), err
			}},
			{"Pages", func(f *feePackagesFacade) (int, error) {
				n := 0
				for page, err := range f.Pages(context.Background(), feePackagesOrgID, feePackagesLedgerID, opts) {
					if err != nil {
						return n, err
					}

					n += len(page.Items)
				}

				return n, nil
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rec, srv := newAPServerFunc(t, fpsTwoPages)

				n, err := tc.count(newTestFeePackagesFacade(t, srv))
				require.NoError(t, err)
				assert.Equal(t, 3, n, "items of both pages")

				reqs := rec.all()
				require.Len(t, reqs, 2)
				for i, req := range reqs {
					assert.Equal(t, strconv.Itoa(i+1), req.query.Get("page"))
					assert.Equal(t, "desc", req.query.Get("sort_order"), "page %d", i+1)
				}
			})
		}
	})

	t.Run("direcao-invalida-recusada", func(t *testing.T) {
		opts := models.PackagesListOpts{PageListOpts: models.PageListOpts{SortDirection: "up"}}

		for _, tc := range []struct {
			name string
			call func(f *feePackagesFacade) error
		}{
			{"List", func(f *feePackagesFacade) error {
				_, err := f.List(context.Background(), feePackagesOrgID, feePackagesLedgerID, opts)
				return err
			}},
			{"Pages", func(f *feePackagesFacade) error {
				for _, err := range f.Pages(context.Background(), feePackagesOrgID, feePackagesLedgerID, opts) {
					return err
				}

				return nil
			}},
			{"All", func(f *feePackagesFacade) error {
				_, err := CollectAll(f.All(context.Background(), feePackagesOrgID, feePackagesLedgerID, opts))
				return err
			}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusOK, `{"items":[],"limit":10,"page":1,"total":0}`)

				err := tc.call(newTestFeePackagesFacade(t, srv))
				require.Error(t, err)
				assert.True(t, sdkerrors.IsValidationError(err), "err = %v, want a validation error", err)
				assert.Empty(t, rec.all(), "no request is sent")
			})
		}
	})
}
