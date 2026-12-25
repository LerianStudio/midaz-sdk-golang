package midaz

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/auth"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
)

// TestFacadeTransport_CutAnswer: the server answers and closes before the body
// is complete. A 2xx is an unreadable answer; a cut refusal stays internal, so
// it never reads as a definite one.
func TestFacadeTransport_CutAnswer(t *testing.T) {
	cut := func(t *testing.T, statusLine string) error {
		t.Helper()

		baseURL := rawTCPServer(t, func(conn net.Conn) {
			_ = readFullRequest(conn)
			_, _ = io.WriteString(conn, "HTTP/1.1 "+statusLine+"\r\nContent-Type: application/json\r\nContent-Length: 1000\r\n\r\n{\"id\":")
			_ = conn.Close()
		})

		_, err := newFacadeTransportClient(t, baseURL).V2.Transactions.CreateDirect(
			context.Background(), transportTestOrgID, transportTestLedgerID, facadeTransportInput())

		return err
	}

	t.Run("2xx", func(t *testing.T) {
		err := cut(t, "201 Created")

		require.True(t, sdkerrors.IsResponseDecodeError(err), "got %v", err)
		require.ErrorIs(t, err, io.ErrUnexpectedEOF)
		assert.True(t, sdkerrors.HTTPRequestSent(err))
		assert.True(t, sdkerrors.HTTPResponseReceived(err))

		var sdkErr *sdkerrors.Error
		require.ErrorAs(t, err, &sdkErr)
		assert.False(t, sdkErr.Retryable())
		assert.Equal(t, "V2.Transactions.CreateDirect", sdkErr.Operation)
	})

	// The fence arrived with the headers, so a cut body must not lose it.
	t.Run("fenced 5xx", func(t *testing.T) {
		err := cut(t, "500 Internal Server Error\r\nX-Idempotency-Fenced: true")

		var sdkErr *sdkerrors.Error
		require.ErrorAs(t, err, &sdkErr)
		assert.False(t, sdkErr.Retryable())
		status, actual := sdkerrors.ActualHTTPStatus(err)
		assert.True(t, actual)
		assert.Equal(t, http.StatusInternalServerError, status)
	})

	t.Run("refusal", func(t *testing.T) {
		err := cut(t, "422 Unprocessable Entity")

		require.True(t, sdkerrors.IsInternalError(err), "got %v", err)
		assert.True(t, sdkerrors.HTTPRequestSent(err))
		_, actual := sdkerrors.ActualHTTPStatus(err)
		assert.False(t, actual)
	})
}

// TestFacadeTransport_SiblingCancelAfterSend: an errgroup sibling refused with
// 422 cancels a write the server already holds. Its error is the cancel cause,
// so it says nothing about whether this write was sent.
func TestFacadeTransport_SiblingCancelAfterSend(t *testing.T) {
	arrived := make(chan struct{})

	var once sync.Once

	baseURL := rawTCPServer(t, func(conn net.Conn) {
		req, err := http.ReadRequest(bufio.NewReader(conn))
		if err != nil {
			return
		}

		_, _ = io.Copy(io.Discard, req.Body)

		if req.Method == http.MethodPost {
			once.Do(func() { close(arrived) })
			_, _ = io.Copy(io.Discard, conn)

			return
		}

		<-arrived

		_, _ = io.WriteString(conn, "HTTP/1.1 422 Unprocessable Entity\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		_ = conn.Close()
	})

	c := newFacadeTransportClient(t, baseURL)
	group, ctx := errgroup.WithContext(context.Background())

	var writeErr error

	group.Go(func() error {
		_, writeErr = c.V2.Transactions.CreateDirect(ctx, transportTestOrgID, transportTestLedgerID, facadeTransportInput())
		return nil
	})
	group.Go(func() error {
		_, err := c.V2.Ledgers.Get(ctx, transportTestOrgID, transportTestLedgerID)
		return err
	})

	require.Error(t, group.Wait())
	assert.True(t, sdkerrors.HTTPRequestSent(writeErr), "got %v", writeErr)
}

// TestFacadeTransport_SlowBodyOn2xx: the client timeout expiring after a 201
// head is still a timeout, over an answer that was received.
func TestFacadeTransport_SlowBodyOn2xx(t *testing.T) {
	baseURL := rawTCPServer(t, func(conn net.Conn) {
		_ = readFullRequest(conn)
		_, _ = io.WriteString(conn, "HTTP/1.1 201 Created\r\nContent-Length: 1000\r\n\r\n{")
		_, _ = io.Copy(io.Discard, conn)
	})

	_, err := newFacadeTransportClient(t, baseURL, WithTimeout(500*time.Millisecond)).V2.Transactions.CreateDirect(
		context.Background(), transportTestOrgID, transportTestLedgerID, facadeTransportInput())

	require.True(t, sdkerrors.IsTimeoutError(err), "got %v", err)
	assert.True(t, sdkerrors.HTTPRequestSent(err))
	assert.True(t, sdkerrors.HTTPResponseReceived(err))

	var sdkErr *sdkerrors.Error
	require.ErrorAs(t, err, &sdkErr)
	assert.False(t, sdkErr.Retryable())
}

// TestFacadeTransport_ForeignTokenCauseAfterSend: a write the server holds is
// canceled with another call's token error as its cause, in every shape a
// caller can get one from the public surface.
func TestFacadeTransport_ForeignTokenCauseAfterSend(t *testing.T) {
	refused := newFacadeTransportClient(t, closedPortURL(t),
		WithAccessManager(refreshTestAccessManager(closedPortURL(t))), WithRetryOptions(retry.WithMaxRetries(0)))

	_, rawPlaneErr := refused.Planes().Ledger.GetLedgerByID(t.Context(), transportTestOrgID, transportTestLedgerID) //nolint:bodyclose // no response
	require.True(t, auth.IsAccessManagerTokenFetchError(rawPlaneErr), "got %v", rawPlaneErr)

	_, facadeErr := refused.V2.Ledgers.Get(t.Context(), transportTestOrgID, transportTestLedgerID)
	require.False(t, sdkerrors.HTTPRequestSent(facadeErr), "got %v", facadeErr)

	denied := refreshFacadeServer(t, func(w http.ResponseWriter, _ *http.Request) {
		writeRefreshTestResponse(w, http.StatusUnauthorized, "denied")
	}, http.NotFound)
	_, deniedErr := newFacadeTransportClient(t, denied.URL, WithAccessManager(refreshTestAccessManager(denied.URL))).
		V2.Ledgers.Get(t.Context(), transportTestOrgID, transportTestLedgerID)

	var transportCause *url.Error
	require.ErrorAs(t, deniedErr, &transportCause)

	causes := map[string]error{
		"raw token error":           &auth.AccessManagerTokenRequestError{Err: errors.New("sibling token refused")},
		"raw plane client error":    rawPlaneErr,
		"unwrapped facade error":    errors.Unwrap(facadeErr),
		"bare marker":               transportCause.Err,
		"join behind another error": errors.Join(sdkerrors.NewValidationError("sibling.Op", "refused", nil), rawPlaneErr),
	}

	for name, foreign := range causes {
		t.Run(name, func(t *testing.T) {
			require.Error(t, foreign)

			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)

			baseURL := rawTCPServer(t, func(conn net.Conn) {
				_ = readFullRequest(conn)
				cancel(foreign)
				_, _ = io.Copy(io.Discard, conn)
			})

			_, err := newFacadeTransportClient(t, baseURL).V2.Transactions.CreateDirect(
				ctx, transportTestOrgID, transportTestLedgerID, facadeTransportInput())

			require.ErrorIs(t, err, foreign)
			assert.True(t, sdkerrors.HTTPRequestSent(err), "got %v", err)
		})
	}
}

// TestFacadeTransport_TokenFailureAfterAResentWrite: attempt 1 reaches the
// server and is reset, attempt 2 is refused with 401 and its refresh fails.
func TestFacadeTransport_TokenFailureAfterAResentWrite(t *testing.T) {
	var exchanges, writes atomic.Int32

	srv := refreshFacadeServer(t, func(w http.ResponseWriter, _ *http.Request) {
		if exchanges.Add(1) == 1 {
			writeRefreshTestResponse(w, http.StatusOK, refreshTokenBody)
			return
		}

		writeRefreshTestResponse(w, http.StatusServiceUnavailable, "unavailable")
	}, func(w http.ResponseWriter, r *http.Request) {
		if writes.Add(1) > 1 {
			writeRefreshTestResponse(w, http.StatusUnauthorized, resourceProblem)
			return
		}

		_, _ = io.Copy(io.Discard, r.Body)

		if conn, _, err := http.NewResponseController(w).Hijack(); err == nil {
			resetConn(conn)
		}
	})
	c := newFacadeTransportClient(t, srv.URL, WithAccessManager(refreshTestAccessManager(srv.URL)),
		WithRetryOptions(retry.WithMaxRetries(1), retry.WithInitialDelay(time.Millisecond), retry.WithMaxDelay(time.Millisecond)))

	_, err := c.V2.Transactions.CreateDirect(
		t.Context(), transportTestOrgID, transportTestLedgerID, facadeTransportInput())

	require.True(t, auth.IsAccessManagerTokenFetchError(err), "got %v", err)
	require.EqualValues(t, 2, writes.Load())
	assert.True(t, sdkerrors.HTTPRequestSent(err), "got %v", err)
}
