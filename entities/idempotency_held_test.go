// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry"
)

// The held mark reaches the caller, and after an SDK resend it describes the
// attempt whose answer is returned.
func TestTransactionConflictReportsIdempotencyHeld(t *testing.T) {
	create := func(ctx context.Context, f *transactionsFacade) error {
		_, err := f.CreateJSON(ctx, txOrgID, txLedgerID, sampleTransactionInput())
		return err
	}
	commit := func(ctx context.Context, f *transactionsFacade) error {
		_, err := f.Commit(ctx, txOrgID, txLedgerID, txID)
		return err
	}
	cancel := func(ctx context.Context, f *transactionsFacade) error {
		_, err := f.Cancel(ctx, txOrgID, txLedgerID, txID)
		return err
	}

	tests := []struct {
		name    string
		call    func(context.Context, *transactionsFacade) error
		code    string
		is      func(error) bool
		held    []string // header value per attempt
		retries int
		want    bool
	}{
		{"create 0084 held", create, "0084", sdkerrors.IsIdempotencyError, []string{"true"}, 0, true},
		{"create 0084 another body", create, "0084", sdkerrors.IsIdempotencyError, []string{""}, 0, false},
		{"commit 0486 held", commit, "0486", sdkerrors.IsPendingTransactionLocked, []string{"true"}, 0, true},
		{"commit 0486 opposite holds it", commit, "0486", sdkerrors.IsPendingTransactionLocked, []string{""}, 0, false},
		{"cancel 0486 held", cancel, "0486", sdkerrors.IsPendingTransactionLocked, []string{"true"}, 0, true},
		{"cancel 0486 opposite holds it", cancel, "0486", sdkerrors.IsPendingTransactionLocked, []string{""}, 0, false},
		{"resend ends not held", create, "0084", sdkerrors.IsIdempotencyError, []string{"true", ""}, 1, false},
		{"resend ends held", create, "0084", sdkerrors.IsIdempotencyError, []string{"", "true"}, 1, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls atomic.Int32

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				n := min(int(calls.Add(1)), len(tt.held))
				if v := tt.held[n-1]; v != "" {
					w.Header().Set("X-Idempotency-Held", v)
				}

				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, `{"code":"`+tt.code+`","title":"conflict"}`)
			}))
			defer srv.Close()

			planes, err := newPlaneClients(planeClientsConfig{
				ledgerURL: srv.URL,
				tracerURL: srv.URL + "/v1",
				auth: authRoundTripperConfig{
					tokenProvider: func(context.Context) (string, error) { return "tok-1", nil },
				},
				httpClient: srv.Client(),
				retryOptions: retry.Options{
					MaxRetries:    tt.retries,
					InitialDelay:  time.Millisecond,
					MaxDelay:      time.Millisecond,
					BackoffFactor: 1,
				},
			})
			require.NoError(t, err)

			err = tt.call(context.Background(), newTransactionsFacade(planes.Ledger, false))
			require.Error(t, err)
			assert.True(t, tt.is(err))
			assert.Equal(t, int32(len(tt.held)), calls.Load())

			var sdkErr *sdkerrors.Error
			require.ErrorAs(t, err, &sdkErr)
			assert.Equal(t, tt.want, sdkErr.IdempotencyHeld)
		})
	}
}
