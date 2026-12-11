// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"fmt"
	"strconv"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// dateRangeFormat is the pure-date format for StartDate/EndDate filters
// across every list endpoint that accepts a date range.
const dateRangeFormat = "2006-01-02"

// dateRangeDateTimeLayouts are the date-time formats the ledger accepts in
// StartDate/EndDate besides the pure date. time.RFC3339 covers both the "Z"
// and the numeric-offset spellings. time.Parse accepts fractional seconds
// after the seconds field even when the layout does not spell them out.
var dateRangeDateTimeLayouts = []string{
	time.RFC3339,
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05",
}

// ParseDateRangeBound recognizes one StartDate/EndDate bound of a ledger list
// or count filter. It accepts a pure date (YYYY-MM-DD) or a date-time in one of
// RFC3339 (with "Z" or an offset), YYYY-MM-DDTHH:MM:SS or YYYY-MM-DD HH:MM:SS,
// optionally with fractional seconds. A value without a zone is read as UTC.
//
// It returns the instant in UTC and whether value carried a time of day. A pure
// date resolves to 00:00:00 of that day, or to 23:59:59 when isEnd is true, so
// a pure-date end bound covers the whole day as the server does. An empty or
// unrecognized value returns an error.
//
// Exported because package entities calls it. Treat as an internal contract;
// not part of the user-facing API.
func ParseDateRangeBound(value string, isEnd bool) (time.Time, bool, error) {
	if day, err := time.Parse(dateRangeFormat, value); err == nil {
		if isEnd {
			day = day.Add(24*time.Hour - time.Second)
		}

		return day, false, nil
	}

	for _, layout := range dateRangeDateTimeLayouts {
		if instant, err := time.Parse(layout, value); err == nil {
			return instant.UTC(), true, nil
		}
	}

	return time.Time{}, false, fmt.Errorf("unrecognized date or date-time %q", value)
}

// validateDateRange enforces the SDK-side preconditions on the optional
// StartDate / EndDate pair: each must be a format ParseDateRangeBound
// recognizes when present, and StartDate must not be after EndDate when both
// are present. The order check compares instants: a value without a zone is
// read as UTC and a pure-date EndDate counts as the end of that day. Empty
// strings mean "no bound" and are skipped.
//
// Pulled out of ValidatePageListOpts and ValidateCursorListOpts so the
// rule is enforced identically across page and cursor opts.
func validateDateRange(operation, startDate, endDate string) error {
	var (
		start time.Time
		end   time.Time
		err   error
	)

	if startDate != "" {
		start, _, err = ParseDateRangeBound(startDate, false)
		if err != nil {
			return errors.NewValidationError(operation,
				"start date must be YYYY-MM-DD or a date-time (RFC3339, YYYY-MM-DDTHH:MM:SS or YYYY-MM-DD HH:MM:SS)",
				fmt.Errorf("got %q", startDate))
		}
	}

	if endDate != "" {
		end, _, err = ParseDateRangeBound(endDate, true)
		if err != nil {
			return errors.NewValidationError(operation,
				"end date must be YYYY-MM-DD or a date-time (RFC3339, YYYY-MM-DDTHH:MM:SS or YYYY-MM-DD HH:MM:SS)",
				fmt.Errorf("got %q", endDate))
		}
	}

	if startDate != "" && endDate != "" && start.After(end) {
		return errors.NewValidationError(operation,
			"start date must be on or before end date",
			fmt.Errorf("got start=%q end=%q", startDate, endDate))
	}

	return nil
}

// validateDateRangeRFC3339 is the RFC3339 sibling of validateDateRange for the
// tracer plane, whose list endpoints strict-parse StartDate/EndDate as RFC3339
// server-side rather than the ledger plane's pure date or date-time. Each must
// parse as RFC3339 when present, and StartDate must not be after EndDate when
// both are present. Empty strings mean "no bound" and are skipped.
//
// Additive on purpose: validateDateRange stays the date-range authority for the
// page endpoints and the ledger cursor endpoints (transactions, operations).
func validateDateRangeRFC3339(operation, startDate, endDate string) error {
	var (
		start time.Time
		end   time.Time
		err   error
	)

	if startDate != "" {
		start, err = time.Parse(time.RFC3339, startDate)
		if err != nil {
			return errors.NewValidationError(operation,
				"start date must be RFC3339",
				fmt.Errorf("got %q", startDate))
		}
	}

	if endDate != "" {
		end, err = time.Parse(time.RFC3339, endDate)
		if err != nil {
			return errors.NewValidationError(operation,
				"end date must be RFC3339",
				fmt.Errorf("got %q", endDate))
		}
	}

	if startDate != "" && endDate != "" && start.After(end) {
		return errors.NewValidationError(operation,
			"start date must be on or before end date",
			fmt.Errorf("got start=%q end=%q", startDate, endDate))
	}

	return nil
}

// PageListOpts is the shared base struct for page-based list endpoints.
// Per-entity ListOpts (e.g. AccountsListOpts, PortfoliosListOpts) embed
// PageListOpts to inherit the standard pagination + sort + date-range
// fields, then attach a typed Filters sub-struct carrying only the
// fields that endpoint actually honors.
//
// PageListOpts is a value type. Sharing across goroutines is safe by
// construction because the entity layer never mutates a caller's opts.
//
// # When to use the embedded base
//
// Every page-based list endpoint accepts the same pagination shape
// (Limit + Page), the same sort shape (SortDirection), and the same
// date-range shape (StartDate + EndDate). Pulling these into a shared
// base eliminates boilerplate across 11 entities while preserving the
// per-entity Filters typing that prevents WithStatus from compiling
// on an endpoint that doesn't honor status.
//
// Cursor-based endpoints (transactions, operations) DO NOT use
// PageListOpts — they use their own typed shape with Cursor instead
// of Page. See models.TransactionsListOpts and models.OperationsListOpts.
type PageListOpts struct {
	// Limit is the maximum number of items per page. Zero falls
	// back to the server default. Values above MaxLimit cause
	// the entity-level Validate to return a typed validation error.
	Limit int

	// Page is the 1-indexed page number. Zero means "first page"
	// (the server treats it as page 1). Used for offset-style
	// pagination supported by every page-based endpoint.
	Page int

	// SortDirection orders results by the server's default sort
	// field. Empty string means "server default direction".
	// Validate rejects any value other than "", asc, or desc.
	// Midaz list endpoints do not expose a generic order-by
	// query parameter — sort field selection lives server-side.
	SortDirection SortDirection

	// StartDate filters results created on or after this bound. It
	// accepts a pure date (YYYY-MM-DD) or a date-time in RFC3339 (with
	// "Z" or an offset), YYYY-MM-DDTHH:MM:SS or YYYY-MM-DD HH:MM:SS; a
	// value without a zone is read as UTC. The value is sent as written.
	// Midaz v4.5.0 and later honour an offset and fractional seconds as
	// an exact instant; a ledger before v4.5.0 ignores the offset (reads
	// the clock as written) and drops the fraction, so there send UTC
	// ("Z") or zoneless whole-second values. Empty string means "no lower
	// bound".
	StartDate string

	// EndDate filters results created on or before this bound. It
	// accepts the same formats as StartDate, and the two may differ. A
	// pure date is inclusive and covers that whole day. The server also
	// treats a date-time end at 00:00:00 or 23:59:59 as the whole day.
	// Empty string means "no upper bound".
	EndDate string
}

// ValidatePageListOpts enforces SDK-side preconditions shared by every
// page-based list endpoint. Per-entity Validate methods call this
// first, then layer in their own filter-specific checks. Returns a
// typed *errors.Error of category validation on failure.
//
// StartDate and EndDate must each be a pure date or a date-time in a
// format ParseDateRangeBound recognizes, and StartDate must not be after
// EndDate, compared as instants with a pure-date EndDate counting as the
// end of that day.
//
// Exported because per-entity ListOpts in package entities call it.
// Treat as an internal contract; not part of the user-facing API.
func ValidatePageListOpts(operation string, o PageListOpts) error {
	if o.Limit < 0 {
		return errors.NewValidationError(operation,
			"limit must be non-negative",
			fmt.Errorf("got %d", o.Limit))
	}

	if o.Limit > MaxLimit {
		return errors.NewValidationError(operation,
			"limit exceeds maximum",
			fmt.Errorf("got %d, max %d", o.Limit, MaxLimit))
	}

	if o.Page < 0 {
		return errors.NewValidationError(operation,
			"page must be non-negative",
			fmt.Errorf("got %d", o.Page))
	}

	switch o.SortDirection {
	case "", SortAscending, SortDescending:
	default:
		return errors.NewValidationError(operation,
			"sort direction must be empty, asc, or desc",
			fmt.Errorf("got %q", o.SortDirection))
	}

	return validateDateRange(operation, o.StartDate, o.EndDate)
}

// validatePageNonNegative rejects a negative page number with the same error
// ValidatePageListOpts returns. It backs the list options that carry a Page
// field without embedding PageListOpts (HoldersListOpts, InstrumentsListOpts).
func validatePageNonNegative(operation string, page int) error {
	if page < 0 {
		return errors.NewValidationError(operation,
			"page must be non-negative",
			fmt.Errorf("got %d", page))
	}

	return nil
}

// PageQueryParams renders the shared pagination/sort/date-range fields
// of PageListOpts into the wire query parameter map. Per-entity
// toQueryParams methods call this first, then layer in their own
// filter-specific keys.
//
// Empty/zero fields are omitted so the server applies its own defaults
// rather than the SDK forcing a value.
//
// Exported because per-entity ListOpts in package entities call it.
// Treat as an internal contract; not part of the user-facing API.
func PageQueryParams(o PageListOpts) map[string]string {
	params := make(map[string]string)

	if o.Limit > 0 {
		params[QueryParamLimit] = strconv.Itoa(o.Limit)
	}

	if o.Page > 0 {
		params[QueryParamPage] = strconv.Itoa(o.Page)
	}

	if o.SortDirection != "" {
		params[QueryParamOrderDirection] = string(o.SortDirection)
	}

	if o.StartDate != "" {
		params[QueryParamStartDate] = o.StartDate
	}

	if o.EndDate != "" {
		params[QueryParamEndDate] = o.EndDate
	}

	return params
}
