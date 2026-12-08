// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import "strconv"

// HoldersListOpts is the typed options struct for the holder list surface:
// V2.Holders.List and the All / Pages iterators.
//
// Embeds CursorListOpts for the shared limit/sort fields; attaches a
// HoldersFilters sub-struct carrying only the filter fields the holders
// endpoint actually honors.
//
// HoldersListOpts is a value type. Concurrent-safe by construction —
// the entity layer never mutates a caller's opts.
//
// IMPORTANT: the server paginates this endpoint by PAGE NUMBER. It answers
// with no next_cursor and no total. Set Page to fetch a given page; Pages and
// All start at Page (or page 1) and advance it while each page comes back
// full. The promoted Cursor field is still sent as the cursor query param, as
// before, but the server does not use it on this route: use Page instead.
// The endpoint has no start_date/end_date slot, so Validate REJECTS any date
// filter rather than shipping a silently-ignored one.
type HoldersListOpts struct {
	CursorListOpts

	// Page is the 1-indexed page number. Zero means "first page" and is not
	// sent. Validate rejects a negative value.
	Page int

	// Filters narrows the result set. Zero value means no narrowing.
	Filters HoldersFilters
}

// HoldersFilters is the typed filter set for the holders endpoint.
// Only fields the endpoint actually honors are exposed (replaces the
// v2 mega-struct ListOptions with its 30+ fluent setters that mostly
// no-op'd on this endpoint — audit finding 5.12).
type HoldersFilters struct {
	// Name narrows by holder name (substring match per API).
	Name string

	// Document narrows by holder document (CPF/CNPJ).
	Document string

	// Status narrows by holder status.
	Status string

	// ExternalID narrows by external system identifier.
	ExternalID string

	// IncludeDeleted, when true, includes soft-deleted holders.
	IncludeDeleted bool
}

// Validate enforces the shared list preconditions (limit bounds, sort
// direction), rejects a negative Page, and REJECTS any date filter: the
// generated ListHoldersParams has no start_date/end_date slot, so a date would
// validate then silently drop, returning the full unfiltered set.
func (o HoldersListOpts) Validate() error {
	const operation = "HoldersListOpts.Validate"

	if err := ValidateCursorListOptsNoDates(operation, o.CursorListOpts); err != nil {
		return err
	}

	return validatePageNonNegative(operation, o.Page)
}

// ToQueryParams renders an HoldersListOpts into the wire query map.
//
// Exported because the entity layer in package entities calls it.
// Treat as an internal contract; not part of the user-facing API.
func (o HoldersListOpts) ToQueryParams() map[string]string {
	params := CursorQueryParams(o.CursorListOpts)

	if o.Page > 0 {
		params[QueryParamPage] = strconv.Itoa(o.Page)
	}

	if o.Filters.Name != "" {
		params["name"] = o.Filters.Name
	}

	if o.Filters.Document != "" {
		params["document"] = o.Filters.Document
	}

	if o.Filters.Status != "" {
		params["status"] = o.Filters.Status
	}

	if o.Filters.ExternalID != "" {
		params["external_id"] = o.Filters.ExternalID
	}

	if o.Filters.IncludeDeleted {
		params["include_deleted"] = "true"
	}

	return params
}
