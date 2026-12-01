// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"errors"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
)

// The limits below come from the Midaz 4.6.0 account block exceptions route:
// the batch size from its contract, the alias length and the TTL range from
// what a Midaz 4.6.0 ledger was observed to refuse. If a newer server widens
// one of them, the SDK refuses early until it is updated.
const (
	// maxAccountBlockExceptionsPerBatch is the most exceptions one call
	// creates: the maxItems of the batch schema CreateAccountBlockExceptionsInput
	// in api/ledger.openapi.yaml (the server answers 0504 above it).
	maxAccountBlockExceptionsPerBatch = 100

	// maxAccountBlockExceptionAliasLength is the longest account alias of an
	// exception, in characters. The item schema CreateAccountBlockExceptionInput
	// declares no maxLength on accountAlias; the limit was confirmed against a
	// Midaz 4.6.0 ledger, which refuses a longer alias with 0047.
	maxAccountBlockExceptionAliasLength = 100

	// maxAccountBlockExceptionTTLSeconds is the longest lifetime of an
	// exception, in seconds. The item schema CreateAccountBlockExceptionInput
	// states the range 1 to 86400 only in the description of ttl, with no
	// minimum or maximum; a Midaz 4.6.0 ledger was observed to accept 86400 and
	// to refuse 0, a negative ttl and 86401 with 0506.
	maxAccountBlockExceptionTTLSeconds = 86400
)

// CreateAccountBlockExceptionsInput is the payload of one account block
// exceptions call: a batch of 1 to 100 single-use exceptions, each authorizing
// one debit of an exact amount from a blocked account. The SDK follows the
// Midaz 4.6.0 contract of this route, served on /v2 only.
//
// The server does not read X-Idempotency on this route, and every call creates
// new exceptions. The SDK sends no key, and the retry layer does not resend the
// call.
type CreateAccountBlockExceptionsInput struct {
	// Exceptions are the exceptions to create, from 1 to 100. The server
	// answers them in the same order. Required.
	Exceptions []AccountBlockExceptionInput `json:"exceptions"`
}

// AccountBlockExceptionInput is one exception of a batch: the account it
// authorizes, the exact amount of the debit and, optionally, its lifetime.
//
// The server schema is closed, so the optional TTL is omitted when unset.
type AccountBlockExceptionInput struct {
	// AccountAlias is the alias of the source account the exception
	// authorizes, up to 100 characters. Required. Only an empty alias is
	// refused locally; its format, a blank alias included, is left to the
	// server.
	AccountAlias string `json:"accountAlias"`

	// Amount is the exact amount of the authorized debit, as a positive
	// decimal string. It is sent as given, without rewriting (for example
	// "10.00" stays "10.00"). Required.
	Amount string `json:"amount"`

	// TTL is the lifetime of the exception in seconds, from 1 to 86400. Zero
	// is omitted and the server default (300) applies.
	TTL int `json:"ttl,omitempty"`
}

// AccountBlockExceptions is the outcome of one account block exceptions call:
// the exceptions created, in request order. The SDK follows the Midaz 4.6.0
// contract of this route, served on /v2 only.
type AccountBlockExceptions struct {
	// Exceptions are the exceptions created, in request order.
	Exceptions []AccountBlockException `json:"exceptions"`
}

// AccountBlockException is one created single-use exception. Its identifier is
// what a transaction create sends as AccountBlockExceptionID to debit the
// blocked account once, for the exact amount, before ExpiresAt.
type AccountBlockException struct {
	// AccountBlockExceptionID is the single-use exception identifier.
	AccountBlockExceptionID string `json:"accountBlockExceptionId"`

	// AccountAlias is the alias of the source account the exception
	// authorizes.
	AccountAlias string `json:"accountAlias"`

	// Amount is the authorized amount, echoed by the server as the request sent
	// it (for example "10.00").
	Amount string `json:"amount"`

	// ExpiresAt is when the exception expires, derived from the applied TTL.
	ExpiresAt time.Time `json:"expiresAt"`
}

// NewCreateAccountBlockExceptionsInput builds an empty account block
// exceptions payload. Add each exception with WithException or
// WithExceptionTTL.
func NewCreateAccountBlockExceptionsInput() *CreateAccountBlockExceptionsInput {
	return &CreateAccountBlockExceptionsInput{}
}

// WithException adds an exception for the given account alias and exact
// amount, with the server default lifetime.
func (input *CreateAccountBlockExceptionsInput) WithException(accountAlias, amount string) *CreateAccountBlockExceptionsInput {
	if input == nil {
		return nil
	}

	input.Exceptions = append(input.Exceptions, AccountBlockExceptionInput{
		AccountAlias: accountAlias,
		Amount:       amount,
	})

	return input
}

// WithExceptionTTL adds an exception for the given account alias and exact
// amount, valid for ttlSeconds seconds, from 1 to 86400. A ttlSeconds of zero
// is omitted and the server default lifetime applies, as with WithException.
func (input *CreateAccountBlockExceptionsInput) WithExceptionTTL(accountAlias, amount string, ttlSeconds int) *CreateAccountBlockExceptionsInput {
	if input == nil {
		return nil
	}

	input.Exceptions = append(input.Exceptions, AccountBlockExceptionInput{
		AccountAlias: accountAlias,
		Amount:       amount,
		TTL:          ttlSeconds,
	})

	return input
}

// Validate enforces what the contract and the answers of a Midaz 4.6.0 ledger
// establish for an account block exceptions payload: from 1 to 100
// exceptions, each with a non-empty account alias of at most 100 characters,
// a positive decimal amount and a TTL from 0 (omitted) to 86400 seconds. A
// field of an exception is named with its index, as in exceptions[1].amount.
// Only an empty alias is refused locally: whether the alias exists, its format
// and every other rule that depends on server state are left to the server.
// No value of the input is rewritten.
func (input *CreateAccountBlockExceptionsInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	switch {
	case len(input.Exceptions) == 0:
		errs.Append("exceptions", "at least one exception is required")
	case len(input.Exceptions) > maxAccountBlockExceptionsPerBatch:
		errs.Append("exceptions", "must not exceed "+strconv.Itoa(maxAccountBlockExceptionsPerBatch)+" items")
	}

	for i, exception := range input.Exceptions {
		validateAccountBlockException(&errs, "exceptions["+strconv.Itoa(i)+"]", exception)
	}

	return errs.OrNil()
}

// validateAccountBlockException checks one exception of a batch, naming each
// field under prefix so the caller can locate the offending item.
func validateAccountBlockException(errs *validation.FieldErrors, prefix string, exception AccountBlockExceptionInput) {
	// Counted in RUNES, not bytes, to match the server's maxLength.
	switch {
	case exception.AccountAlias == "":
		errs.Append(prefix+".accountAlias", "is required")
	case utf8.RuneCountInString(exception.AccountAlias) > maxAccountBlockExceptionAliasLength:
		errs.Append(prefix+".accountAlias", "must not exceed "+strconv.Itoa(maxAccountBlockExceptionAliasLength)+" characters")
	}

	if exception.Amount == "" {
		errs.Append(prefix+".amount", "is required")
	} else if amount, err := decimal.NewFromString(exception.Amount); err != nil || !amount.IsPositive() {
		errs.Append(prefix+".amount", "must be a positive decimal")
	}

	switch {
	case exception.TTL < 0:
		errs.Append(prefix+".ttl", "must be greater than or equal to 0")
	case exception.TTL > maxAccountBlockExceptionTTLSeconds:
		errs.Append(prefix+".ttl", "must not exceed "+strconv.Itoa(maxAccountBlockExceptionTTLSeconds)+" seconds")
	}
}
