// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"errors"

	"github.com/google/uuid"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
)

// MoveTransactionRouteAliasInput is the body of an alias move, served by the /v2
// routes of Midaz v4.8.0 or later. The source (the route named here)
// gives the name to the receiver (the route in the path).
type MoveTransactionRouteAliasInput struct {
	// Alias is the flow name being moved: the alias the source route holds now.
	Alias string `json:"alias"`

	// FromTransactionRouteID is the route that holds the alias now.
	FromTransactionRouteID uuid.UUID `json:"fromTransactionRouteId"`
}

// MoveTransactionRouteAliasResult holds both routes as the move answer returned them.
// A replay of a recorded success returns that answer. A fresh request returns
// Moved=false if To already holds the alias, even if From holds another one.
type MoveTransactionRouteAliasResult struct {
	Moved bool             `json:"moved"`
	From  TransactionRoute `json:"from"`
	To    TransactionRoute `json:"to"`
}

// Validate checks the input before any request is sent.
func (input *MoveTransactionRouteAliasInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	if input.Alias == "" {
		errs.Append("alias", "is required")
	} else if !isValidRouteAlias(input.Alias) {
		errs.Append("alias", routeAliasRule)
	}

	if input.FromTransactionRouteID == uuid.Nil {
		errs.Append("fromTransactionRouteId", "is required")
	}

	return errs.OrNil()
}
