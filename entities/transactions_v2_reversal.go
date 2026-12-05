// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
)

// GetReversal reports whether a transaction has been reverted and the ID of the
// reversal. An unreadable source returns the API error, never Reverted false.
// Requires Midaz 4.7.0 or later.
func (f *transactionsV2Facade) GetReversal(ctx context.Context, orgID, ledgerID, transactionID string) (*models.TransactionReversal, error) {
	const operation = "V2.Transactions.GetReversal"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID, "transactionID", transactionID); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readOne drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetTransactionReversalV2(ctx, orgID, ledgerID, transactionID)

	return readOne[models.TransactionReversal](operation, resp, err)
}
