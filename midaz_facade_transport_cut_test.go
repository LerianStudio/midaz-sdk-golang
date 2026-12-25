package midaz

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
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
