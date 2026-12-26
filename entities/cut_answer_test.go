// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sendHalfAnswer flushes a 200 head and the first bytes of a body.
func sendHalfAnswer(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `{"id":`)
	_ = http.NewResponseController(w).Flush()
}

type cutAnswerCase struct {
	name      string
	http2     bool
	handler   http.HandlerFunc
	timeout   time.Duration
	cancel    bool
	predicate func(error) bool
	cause     error
}

// TestFacadeSuccessBodyReadFailure: a 2xx body the SDK failed to read is a
// network or timeout failure over a received answer. A caller's cancel and a
// body over the size cap are response decode errors.
func TestFacadeSuccessBodyReadFailure(t *testing.T) {
	cases := []cutAnswerCase{
		{name: "HTTP/1.1 short body", predicate: sdkerrors.IsNetworkError, cause: io.ErrUnexpectedEOF,
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Length", "1000")
				sendHalfAnswer(w)
			}},
		{name: "HTTP/2 stream reset", http2: true, predicate: sdkerrors.IsNetworkError,
			handler: func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, 2, r.ProtoMajor)
				sendHalfAnswer(w)
				panic(http.ErrAbortHandler)
			}},
		{name: "timeout mid-read", timeout: time.Second, predicate: sdkerrors.IsTimeoutError, cause: context.DeadlineExceeded,
			handler: func(w http.ResponseWriter, r *http.Request) {
				sendHalfAnswer(w)
				<-r.Context().Done()
			}},
		{name: "cancel mid-read", cancel: true, predicate: sdkerrors.IsResponseDecodeError, cause: context.Canceled,
			handler: func(w http.ResponseWriter, r *http.Request) {
				sendHalfAnswer(w)
				<-r.Context().Done()
			}},
		{name: "over the size cap", predicate: sdkerrors.IsResponseDecodeError,
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(make([]byte, maxHTTPResponseBodyBytes+1))
			}},
	}

	calls := map[string]func(context.Context, *transactionsFacade) error{
		"Transactions.CreateJSON": func(ctx context.Context, f *transactionsFacade) error {
			_, err := f.CreateJSON(ctx, txOrgID, txLedgerID, sampleTransactionInput())
			return err
		},
		"Transactions.Get": func(ctx context.Context, f *transactionsFacade) error {
			_, err := f.Get(ctx, txOrgID, txLedgerID, txID)
			return err
		},
	}

	for _, tc := range cases {
		for operation, call := range calls {
			t.Run(tc.name+"/"+operation, func(t *testing.T) { assertCutAnswer(t, tc, operation, call) })
		}
	}
}

func assertCutAnswer(t *testing.T, tc cutAnswerCase, operation string, call func(context.Context, *transactionsFacade) error) {
	t.Helper()

	srv := httptest.NewUnstartedServer(tc.handler)
	if tc.http2 {
		srv.EnableHTTP2 = true
		srv.StartTLS()
	} else {
		srv.Start()
	}
	defer srv.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	if tc.timeout > 0 {
		var expire context.CancelFunc

		ctx, expire = context.WithTimeout(ctx, tc.timeout)
		defer expire()
	}

	// Cancels only once the status and headers are in hand.
	if tc.cancel {
		base := srv.Client().Transport
		srv.Client().Transport = refreshCauseRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			resp, err := base.RoundTrip(req)
			cancel()

			return resp, err
		})
	}

	err := call(ctx, newTestTransactionsFacade(t, srv))

	require.True(t, tc.predicate(err), "got %v", err)
	assert.Contains(t, err.Error(), "HTTP 200")

	if tc.cause != nil {
		require.ErrorIs(t, err, tc.cause)
	}

	var sdkErr *sdkerrors.Error
	require.ErrorAs(t, err, &sdkErr)
	assert.Equal(t, operation, sdkErr.Operation)
	assert.True(t, sdkErr.HTTPRequestSent)
	assert.True(t, sdkErr.HTTPResponseReceived)
	assert.False(t, sdkErr.Retryable())
}
