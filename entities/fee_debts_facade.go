// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
)

// feeDebtsFacade is the hand-written facade over the generated
// genledger.ClientWithResponses for fee debts: the share of a deferrable fee a
// debtor balance could not fund, listed with the account's open total, read
// one by one, and collected on demand. The public surface is models.* plus
// *errors.Error; the generated types never leak.
//
// # Server versions
//
// The SDK follows the Midaz 4.6.0 contract of these routes, served on /v2
// only. Against a server without them the SDK passes the 404 on; this was not
// executed against an older server. The facade does not check the server
// version before calling.
//
// # Idempotency of Collect
//
// Collect carries X-Idempotency when a key resolves: from the input, then the
// context, then a generated one when the client enables idempotency; X-TTL
// rides along when the context sets it. With a key the server answers a repeat
// with the first collection, so the SDK may retry the call on a transient
// failure. Without a key every call is a new collection: the call is sent once
// and a timeout or a 5xx is not retried. A retry with a key may meet the first
// attempt still in flight and get 409/0084, which is passed on.
//
// # Pagination
//
// The listing is CURSOR-paginated, oldest first. The iterators follow
// next_cursor and stop when it comes back empty or equal to the one sent.
type feeDebtsFacade struct {
	ledger *genledger.ClientWithResponses
	// enableIdempotency gates the auto-generated X-Idempotency key on Collect;
	// an explicit or context-supplied key stamps regardless.
	enableIdempotency bool
}

// newFeeDebtsFacade wires the facade over a ledger plane client.
func newFeeDebtsFacade(ledger *genledger.ClientWithResponses, enableIdempotency bool) *feeDebtsFacade {
	return &feeDebtsFacade{ledger: ledger, enableIdempotency: enableIdempotency}
}
