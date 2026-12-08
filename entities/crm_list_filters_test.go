// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"iter"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// countingListServer answers every list request with an empty terminal page,
// counting the requests and keeping the query of the last one. The holders and
// instruments list tests share it.
// The counter is atomic and the query mutex-guarded because the handler runs on
// the server's goroutines.
func countingListServer(t *testing.T) (srv *httptest.Server, requests *atomic.Int32, lastQuery func() url.Values) {
	t.Helper()

	requests = &atomic.Int32{}

	var (
		mu sync.Mutex
		q  url.Values
	)

	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)

		mu.Lock()
		q = r.URL.Query()
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[],"limit":7}`))
	}))

	t.Cleanup(srv.Close)

	lastQuery = func() url.Values {
		mu.Lock()
		defer mu.Unlock()

		return q
	}

	return srv, requests, lastQuery
}

// assertListRefused asserts a list call was refused locally: no page, a
// validation error naming every one of fields, and no request on the server.
func assertListRefused[T any](t *testing.T, page *models.ListResponse[T], err error, requests *atomic.Int32, fields ...string) {
	t.Helper()

	if err == nil {
		t.Fatal("a filter the ledger ignores must be refused, not sent and ignored")
	}

	if page != nil {
		t.Fatalf("a refused list must return no page, got %+v", page)
	}

	if !sdkerrors.IsValidationError(err) {
		t.Fatalf("want a validation error, got %v", err)
	}

	for _, field := range fields {
		if !strings.Contains(err.Error(), field) {
			t.Fatalf("the refusal must name %s so the caller knows what to remove, got %v", field, err)
		}
	}

	if n := requests.Load(); n != 0 {
		t.Fatalf("the request must not leave the SDK, server saw %d", n)
	}
}

// assertIteratorRefusedOnce asserts seq yields exactly once, with the error
// List returned, and that the refusal ends the iteration. carriesValue, when
// set, reports a value yielded alongside the error (a page from a Pages-style
// iterator); item iterators pass nil.
func assertIteratorRefusedOnce[V any](t *testing.T, name string, seq iter.Seq2[V, error], listErr error, carriesValue func(V) bool) {
	t.Helper()

	var iterations int

	for v, err := range seq {
		iterations++

		if carriesValue != nil && carriesValue(v) {
			t.Fatalf("%s yielded a page alongside the refusal: %+v", name, v)
		}

		if err == nil || err.Error() != listErr.Error() {
			t.Fatalf("%s error = %v, want the List error %v", name, err, listErr)
		}
	}

	if iterations != 1 {
		t.Fatalf("%s iterated %d times, want exactly 1 (the refusal ends the iteration)", name, iterations)
	}
}

// TestDeprecatedCRMFiltersStillCompile is campos-continuam-compilando: the
// three filters the ledger ignores stay declared, so code outside package
// models that assigns them keeps compiling. Assigning is not sending: Validate
// refuses them, which the holders and instruments facade refusal tests cover.
// Filters other lists honor under the same names (ledgers name and status,
// accounts and assets type and status, portfolios, segments) are still sent:
// outras-listagens-preservadas is pinned by TestV2ListCarriesEveryNarrowingToTheWire.
func TestDeprecatedCRMFiltersStillCompile(t *testing.T) {
	holders := models.HoldersFilters{
		Name:   "Ana",    //nolint:staticcheck // SA1019: this test proves the deprecated field still compiles.
		Status: "ACTIVE", //nolint:staticcheck // SA1019: this test proves the deprecated field still compiles.
	}
	instruments := models.InstrumentFilters{
		Type: "CHECKING", //nolint:staticcheck // SA1019: this test proves the deprecated field still compiles.
	}

	if holders.Name != "Ana" || holders.Status != "ACTIVE" { //nolint:staticcheck // SA1019: reads back the deprecated fields this test assigns.
		t.Fatalf("HoldersFilters = %+v, want the assigned Name and Status", holders)
	}

	if instruments.Type != "CHECKING" { //nolint:staticcheck // SA1019: reads back the deprecated field this test assigns.
		t.Fatalf("InstrumentFilters = %+v, want the assigned Type", instruments)
	}
}
