// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

// TransactionReversal answers whether a /v2 transaction has been reverted
// (V2.Transactions.GetReversal). Midaz 4.7.0 and later.
type TransactionReversal struct {
	// Reverted is true as soon as a revert of the transaction is applied, before
	// the transaction lists show it: exactly when reverting it again would be
	// refused as already reverted.
	Reverted bool `json:"reverted"`

	// ReversalTransactionID is the ID of the reversal transaction. Set whenever
	// Reverted is true, empty otherwise.
	ReversalTransactionID string `json:"reversalTransactionId,omitempty"`
}
