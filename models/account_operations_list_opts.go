// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"fmt"
	"strings"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// Sort keys accepted by AccountOperationsListOpts.SortBy. The server compares
// the key case-insensitively and ignores surrounding whitespace, and so does
// Validate; the value goes to the wire exactly as the caller set it.
const (
	// OperationsSortByID orders operations by id. It is the server default;
	// ids are UUIDv7, so id order follows creation order.
	OperationsSortByID = "id"

	// OperationsSortByCreatedAt orders operations by creation date, then id.
	OperationsSortByCreatedAt = "created_at"
)

// AccountOperationsListOpts is the typed options struct for the
// account-scoped operations sub-list (GetAllOperationsByAccount).
//
// This is a CURSOR-PAGINATED endpoint, so it embeds CursorListOpts
// (Limit/Cursor/SortDirection/StartDate/EndDate) — never Page.
//
// OperationsListOpts is an alias of this type: the server has exactly one
// operations list and it is account-scoped, so both names address the same
// endpoint and honour the same filters.
//
// AccountOperationsListOpts is a value type. Concurrent-safe by construction.
type AccountOperationsListOpts struct {
	CursorListOpts

	// SortBy names the sort key: OperationsSortByID or OperationsSortByCreatedAt
	// (sent as sort_by). Empty falls back to the server default (id) and sends
	// no sort_by. Validate accepts either key in any case and with surrounding
	// whitespace; the value is sent verbatim. A cursor belongs to the sort key
	// it was issued with: reusing it with another key is rejected by the
	// server (400, code 0082). Requires Midaz 4.3.0 or newer; older servers
	// ignore the parameter and return the default order.
	SortBy string

	// Filters narrows the result set. Zero value means no narrowing.
	Filters AccountOperationsFilters
}

// AccountOperationsFilters is the typed filter set the account-operations
// sub-list actually honors, mirroring the generated
// GetAllOperationsByAccountParams filter slots.
type AccountOperationsFilters struct {
	// Type narrows by operation type (e.g. "DEBIT", "CREDIT").
	Type string

	// Direction narrows by accounting direction (e.g. "debit", "credit").
	Direction string

	// RouteID narrows by operation route ID (UUID).
	RouteID string

	// RouteCode narrows by operation route code.
	RouteCode string
}

// Validate enforces SDK-side preconditions on AccountOperationsListOpts: the
// shared cursor-list checks (limit bounds, sort direction, date range) and the
// sort key, which MUST be empty, OperationsSortByID or
// OperationsSortByCreatedAt (compared case-insensitively, ignoring surrounding
// whitespace).
func (o AccountOperationsListOpts) Validate() error {
	const operation = "AccountOperationsListOpts.Validate"

	if err := ValidateCursorListOpts(operation, o.CursorListOpts); err != nil {
		return err
	}

	return validateOperationsSortBy(operation, o.SortBy)
}

// validateOperationsSortBy mirrors the server's sort-key check without
// rewriting the value the caller set.
func validateOperationsSortBy(operation, sortBy string) error {
	if sortBy == "" {
		return nil
	}

	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case OperationsSortByID, OperationsSortByCreatedAt:
		return nil
	default:
		return errors.NewValidationError(operation,
			"sort by must be empty, id, or created_at",
			fmt.Errorf("got %q", sortBy))
	}
}
