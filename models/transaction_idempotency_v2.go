// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

// IdempotencyOutcome is what the ledger holds under a create's X-Idempotency key.
type IdempotencyOutcome string

// The four outcomes of a read or fence of an idempotency key.
const (
	// IdempotencyOutcomeRecorded means a create under the key is approved, held or noted.
	IdempotencyOutcomeRecorded IdempotencyOutcome = "recorded"
	// IdempotencyOutcomeUndetermined means a create under the key may still apply, or
	// its outcome is not settled.
	IdempotencyOutcomeUndetermined IdempotencyOutcome = "undetermined"
	// IdempotencyOutcomeAbsent means no key is held at the read. A snapshot, not proof
	// that nothing applied.
	IdempotencyOutcomeAbsent IdempotencyOutcome = "absent"
	// IdempotencyOutcomeFenced means a fence is held under the key. Only the answer of
	// FenceIdempotencyKey itself proves that no create under the key moved money.
	IdempotencyOutcomeFenced IdempotencyOutcome = "fenced"
)

// TransactionIdempotency answers V2.Transactions.GetIdempotencyOutcome and
// V2.Transactions.FenceIdempotencyKey. Midaz 4.8.0 and later.
type TransactionIdempotency struct {
	Outcome IdempotencyOutcome `json:"outcome"`

	// TransactionID is set when Outcome is recorded, empty otherwise.
	TransactionID string `json:"transactionId,omitempty"`
}
