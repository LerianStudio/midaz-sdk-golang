// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"net/http"
	"strings"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// GetIdempotencyOutcome reads what the ledger holds under the X-Idempotency key
// of a single-transaction create: a snapshot, never proof that none applied.
// Batch and cross-ledger keys read absent. Requires Midaz 4.8.0 or later.
func (f *transactionsV2Facade) GetIdempotencyOutcome(ctx context.Context, orgID, ledgerID, key string) (*models.TransactionIdempotency, error) {
	const operation = "V2.Transactions.GetIdempotencyOutcome"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	// The key is a query value the ledger accepts in any form: only empty is refused.
	if key == "" {
		return nil, errors.NewMissingParameterError(operation, "key")
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetTransactionIdempotencyV2(ctx, orgID, ledgerID, &genledger.GetTransactionIdempotencyV2Params{Key: key}, spaceAsPercent20)

	return readOne[models.TransactionIdempotency](operation, resp, err)
}

// FenceIdempotencyKey fences the key of a single-transaction create: a fenced
// answer proves none moved money and none can, if the creates sent X-TTL 604800
// and the fence lands within 7 days of the first send. Batch and cross-ledger
// keys are not covered. Idempotent, no X-Idempotency header, sent once; a ledger
// not on the PostgreSQL engine answers 503 (0570). Requires Midaz 4.8.0 or later.
func (f *transactionsV2Facade) FenceIdempotencyKey(ctx context.Context, orgID, ledgerID, key string) (*models.TransactionIdempotency, error) {
	const operation = "V2.Transactions.FenceIdempotencyKey"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	// The key is a query value the ledger accepts in any form: only empty is refused.
	if key == "" {
		return nil, errors.NewMissingParameterError(operation, "key")
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.FenceTransactionIdempotencyV2(ctx, orgID, ledgerID, &genledger.FenceTransactionIdempotencyV2Params{Key: key}, spaceAsPercent20)

	return readOne[models.TransactionIdempotency](operation, resp, err)
}

// spaceAsPercent20 rewrites the generated form encoding of a space in the key
// ("+") to "%20", which every query decoder reads as a space; a literal plus is
// already "%2B".
func spaceAsPercent20(_ context.Context, req *http.Request) error {
	req.URL.RawQuery = strings.ReplaceAll(req.URL.RawQuery, "+", "%20")

	return nil
}
