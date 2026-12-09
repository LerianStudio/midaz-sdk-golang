// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"errors"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
)

// RevertTransactionV2Input is the optional body of a /v2 transaction revert,
// sent by V2.Transactions.RevertWithInput (Midaz 4.7.0 and later). Only the
// fields that are filled reach the wire; an input with every field empty sends
// the revert with no body, exactly as V2.Transactions.Revert does.
//
// On a server older than 4.7.0 the body is not guaranteed to be honoured.
type RevertTransactionV2Input struct {
	// Description is the description of the reverse transaction (Midaz 4.7.0
	// and later). When empty the reverse keeps the original transaction's
	// description.
	Description string `json:"description,omitempty"`

	// AccountBlockExceptionID is the optional single-use account-block
	// exception, a UUID (Midaz 4.7.0 and later). It authorizes one debit of an
	// exact amount out of a blocked source account of the reverse and is
	// consumed on use. The SDK checks only its UUID format: the server refuses
	// an exception that does not exist, expired, was already used or does not
	// cover the debit (code 0508).
	//
	// The revert is retried only when it carries an idempotency key, so set
	// one with sdkctx.WithIdempotencyKey when sending an exception: without it
	// a lost response leaves the caller unable to tell whether the revert ran.
	AccountBlockExceptionID string `json:"accountBlockExceptionId,omitempty"`
}

// Validate refuses a nil input and an AccountBlockExceptionID that is not a
// UUID. An input with every field empty is valid: it is the plain revert.
func (input *RevertTransactionV2Input) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	if input.AccountBlockExceptionID != "" && !validation.IsValidUUID(input.AccountBlockExceptionID) {
		errs.Append("accountBlockExceptionId", "must be a valid UUID")
	}

	return errs.OrNil()
}
