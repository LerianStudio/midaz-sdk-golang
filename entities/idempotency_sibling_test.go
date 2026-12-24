// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

// TestTracerTransitionsRideCtxKey proves FW1: lifecycle transitions are actions
// (autoGen=false): no auto-gen key, but a caller's key MUST still ride.
func TestTracerTransitionsRideCtxKey(t *testing.T) {
	calls := map[string]func(*httptest.Server, context.Context){
		"rules.Activate": func(s *httptest.Server, ctx context.Context) {
			_, _ = newTestRulesFacade(t, s).Activate(ctx, stampID)
		},
		"rules.Deactivate": func(s *httptest.Server, ctx context.Context) {
			_, _ = newTestRulesFacade(t, s).Deactivate(ctx, stampID)
		},
		"rules.Draft": func(s *httptest.Server, ctx context.Context) {
			_, _ = newTestRulesFacade(t, s).Draft(ctx, stampID)
		},
		"limits.Activate": func(s *httptest.Server, ctx context.Context) {
			_, _ = newTestLimitsFacade(t, s).Activate(ctx, stampID)
		},
		"limits.Deactivate": func(s *httptest.Server, ctx context.Context) {
			_, _ = newTestLimitsFacade(t, s).Deactivate(ctx, stampID)
		},
		"limits.Draft": func(s *httptest.Server, ctx context.Context) {
			_, _ = newTestLimitsFacade(t, s).Draft(ctx, stampID)
		},
	}

	for name, call := range calls {
		for _, want := range []string{"k", ""} {
			t.Run(name+" key="+want, func(t *testing.T) {
				srv, key := idempotencyCaptureServer()
				defer srv.Close()

				ctx := context.Background()
				if want != "" {
					ctx = sdkctx.WithIdempotencyKey(ctx, want)
				}

				call(srv, ctx)

				if got := key(); got != want {
					t.Fatalf("%s: X-Idempotency=%q, want %q", name, got, want)
				}
			})
		}
	}
}

// TestInstrumentsDeleteRelatedPartyStamps proves FW1: DeleteRelatedParty is an
// auto-gen unsafe write (gated, like its sibling Delete).
func TestInstrumentsDeleteRelatedPartyStamps(t *testing.T) {
	del := func(gate bool, ctx context.Context) string {
		srv, key := idempotencyCaptureServer()
		defer srv.Close()

		f := newInstrumentsFacade(newTestLedgerClient(t, srv), gate)
		_ = f.DeleteRelatedParty(ctx, instrumentsFacadeOrgID, instrumentsFacadeHolderID, stampID, stampID)

		return key()
	}

	if got := del(true, context.Background()); got == "" {
		t.Fatal("gate on: want auto-generated X-Idempotency")
	}

	if got := del(false, context.Background()); got != "" {
		t.Fatalf("gate off: want no auto-gen, got %q", got)
	}

	ctx := sdkctx.WithIdempotencyKey(context.Background(), "explicit-key")
	if got := del(false, ctx); got != "explicit-key" {
		t.Fatalf("gate off + ctx key: got %q, want explicit-key", got)
	}
}
