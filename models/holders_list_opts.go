// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"fmt"
	"strings"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// HoldersListOpts is the typed options struct for the holder list surface:
// V2.Holders.List and the All / Pages iterators.
//
// Embeds CursorListOpts for the shared cursor/sort fields; attaches a
// HoldersFilters sub-struct carrying the holders endpoint's filter fields.
// Name and Status are deprecated: the endpoint does not apply them, so
// Validate refuses a set value.
//
// HoldersListOpts is a value type. Concurrent-safe by construction —
// the entity layer never mutates a caller's opts.
//
// IMPORTANT: This is a CURSOR-PAGINATED endpoint. The struct does NOT
// expose Page or Offset fields. Seed Cursor to resume a mid-stream page,
// or read the NextCursor from the previous response's Pagination to fetch
// the next page. v3 compile-time prevents the v2 footgun where setting
// WithPage on a cursor endpoint silently dropped the value (audit finding 5.5).
// The endpoint has no start_date/end_date slot, so Validate REJECTS any date
// filter rather than shipping a silently-ignored one.
type HoldersListOpts struct {
	CursorListOpts

	// Filters narrows the result set. Zero value means no narrowing.
	Filters HoldersFilters
}

// HoldersFilters is the typed filter set for the holders endpoint
// (replaces the v2 mega-struct ListOptions with its 30+ fluent setters
// that mostly no-op'd on this endpoint — audit finding 5.12). Document and
// ExternalID narrow the result; IncludeDeleted widens it to soft-deleted
// holders. Name and Status stay declared for compatibility only and are
// refused by Validate.
type HoldersFilters struct {
	// Name was meant to narrow by holder name.
	//
	// Deprecated: Midaz does not apply this filter on the holders list and
	// returns every holder. HoldersListOpts.Validate refuses a set value; narrow
	// by Document or ExternalID, or filter client-side.
	Name string

	// Document narrows by holder document (CPF/CNPJ).
	Document string

	// Status was meant to narrow by holder status.
	//
	// Deprecated: Midaz does not apply this filter on the holders list and
	// returns every holder. HoldersListOpts.Validate refuses a set value; narrow
	// by Document or ExternalID, or filter client-side.
	Status string

	// ExternalID narrows by external system identifier.
	ExternalID string

	// IncludeDeleted, when true, includes soft-deleted holders.
	IncludeDeleted bool
}

// Validate enforces the shared cursor-list preconditions (limit bounds, sort
// direction) and REJECTS any date filter: the generated ListHoldersParams has no
// start_date/end_date slot, so a date would validate then silently drop,
// returning the full unfiltered set.
//
// After those checks it REJECTS a set Filters.Name or Filters.Status: the ledger
// ignores both and answers with every holder, so the caller would read an
// unnarrowed result as a narrowed one. Inputs that already failed the earlier
// checks keep returning the same error.
func (o HoldersListOpts) Validate() error {
	const operation = "HoldersListOpts.Validate"

	if err := ValidateCursorListOptsNoDates(operation, o.CursorListOpts); err != nil {
		return err
	}

	return refuseIgnoredHolderFilters(operation, o.Filters)
}

// refuseIgnoredHolderFilters rejects the HoldersFilters fields the holders list
// does not apply, naming every one the caller set so a caller with both set
// fixes both at once.
func refuseIgnoredHolderFilters(operation string, filters HoldersFilters) error {
	ignored := []struct {
		field string
		value string
	}{
		{"Filters.Name", filters.Name},
		{"Filters.Status", filters.Status},
	}

	var named []string

	for _, f := range ignored {
		// Deliberately NOT TrimSpace: a value that is only whitespace is still a
		// value the caller SET, and the ledger would ignore it like any other.
		if f.value != "" {
			named = append(named, f.field)
		}
	}

	if len(named) == 0 {
		return nil
	}

	return errors.NewValidationError(operation, fmt.Sprintf(
		"the holders list does not narrow by %s; the ledger ignores name and status filters and "+
			"returns every holder unfiltered. Narrow by Filters.Document or Filters.ExternalID, or "+
			"filter client-side",
		strings.Join(named, ", ")), nil)
}

// ToQueryParams renders an HoldersListOpts into the wire query map.
// Filters.Name and Filters.Status are never rendered: the endpoint does not
// apply them and Validate refuses a set value.
//
// Exported because the entity layer in package entities calls it.
// Treat as an internal contract; not part of the user-facing API.
func (o HoldersListOpts) ToQueryParams() map[string]string {
	params := CursorQueryParams(o.CursorListOpts)

	if o.Filters.Document != "" {
		params["document"] = o.Filters.Document
	}

	if o.Filters.ExternalID != "" {
		params["external_id"] = o.Filters.ExternalID
	}

	if o.Filters.IncludeDeleted {
		params["include_deleted"] = "true"
	}

	return params
}
