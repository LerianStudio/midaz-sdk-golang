// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

const idemPath = "/v2/organizations/" + txOrgID + "/ledgers/" + txLedgerID + "/transaction-idempotency"

type idemCall struct {
	name   string
	method string
	path   string
	call   func(*transactionsV2Facade, context.Context, string) (*models.TransactionIdempotency, error)
}

var idemCalls = []idemCall{
	{"GetIdempotencyOutcome", http.MethodGet, idemPath,
		func(f *transactionsV2Facade, ctx context.Context, key string) (*models.TransactionIdempotency, error) {
			return f.GetIdempotencyOutcome(ctx, txOrgID, txLedgerID, key)
		}},
	{"FenceIdempotencyKey", http.MethodPost, idemPath + "/fence",
		func(f *transactionsV2Facade, ctx context.Context, key string) (*models.TransactionIdempotency, error) {
			return f.FenceIdempotencyKey(ctx, txOrgID, txLedgerID, key)
		}},
}

// TestTransactionsV2_Idempotency pins both operations: route, the key's exact
// bytes on the wire, no idempotency header, all four outcomes, the refused
// empty key, the 0570 refusal and context cancellation.
func TestTransactionsV2_Idempotency(t *testing.T) {
	for _, op := range idemCalls {
		t.Run(op.name+"/outcomes", func(t *testing.T) {
			for _, tt := range []struct {
				body string
				want models.TransactionIdempotency
			}{
				{`{"outcome":"recorded","transactionId":"` + txID + `"}`,
					models.TransactionIdempotency{Outcome: models.IdempotencyOutcomeRecorded, TransactionID: txID}},
				{`{"outcome":"undetermined"}`, models.TransactionIdempotency{Outcome: models.IdempotencyOutcomeUndetermined}},
				{`{"outcome":"absent"}`, models.TransactionIdempotency{Outcome: models.IdempotencyOutcomeAbsent}},
				{`{"outcome":"fenced"}`, models.TransactionIdempotency{Outcome: models.IdempotencyOutcomeFenced}},
			} {
				rec, srv := newAPServer(t, http.StatusOK, tt.body)

				got, err := op.call(newTestTransactionsV2Facade(t, srv), context.Background(), "k-1")
				require.NoError(t, err)
				assert.Equal(t, tt.want, *got)

				req := rec.only(t)
				assert.Equal(t, op.method, req.method)
				assert.Equal(t, op.path, req.path)
				assert.Empty(t, req.header.Get("X-Idempotency"))
			}
		})

		t.Run(op.name+"/key reaches the server escaped", func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, `{"outcome":"absent"}`)

			_, err := op.call(newTestTransactionsV2Facade(t, srv), context.Background(), "a+b c&d=é")
			require.NoError(t, err)

			req := rec.only(t)
			assert.Equal(t, "key=a%2Bb%20c%26d%3D%C3%A9", req.raw)
			assert.Equal(t, "a+b c&d=é", req.query.Get("key"))
		})

		t.Run(op.name+"/empty key is refused before the wire", func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, `{"outcome":"absent"}`)

			got, err := op.call(newTestTransactionsV2Facade(t, srv), context.Background(), "")
			require.Error(t, err)
			assert.Nil(t, got)
			assert.True(t, sdkerrors.IsValidationError(err))
			assert.Empty(t, rec.all())
		})

		t.Run(op.name+"/0570 keeps the server code", func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusServiceUnavailable,
				`{"code":"0570","title":"Service Unavailable","message":"engine"}`)

			got, err := op.call(newTestTransactionsV2Facade(t, srv), context.Background(), "k-1")
			require.Error(t, err)
			assert.Nil(t, got)
			assert.Equal(t, http.StatusServiceUnavailable, sdkerrors.GetStatusCode(err))

			var apiErr *sdkerrors.Error
			require.ErrorAs(t, err, &apiErr)
			assert.Equal(t, "0570", apiErr.APICode)
		})

		t.Run(op.name+"/cancelled context sends nothing", func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, `{"outcome":"absent"}`)

			ctx, cancel := context.WithCancel(context.Background())
			cancel()

			got, err := op.call(newTestTransactionsV2Facade(t, srv), ctx, "k-1")
			require.ErrorIs(t, err, context.Canceled)
			assert.Nil(t, got)
			assert.Empty(t, rec.all())
		})
	}

	t.Run("FenceIdempotencyKey is sent once on a 503", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusServiceUnavailable, `{"code":"0570","message":"engine"}`)

		_, err := newTestTransactionsV2Facade(t, srv).FenceIdempotencyKey(context.Background(), txOrgID, txLedgerID, "k-1")
		require.Error(t, err)
		assert.Len(t, rec.all(), 1)
	})
}
