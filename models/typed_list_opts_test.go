package models

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAccountsListOpts_ToQueryParams_TypedFilters(t *testing.T) {
	tests := []struct {
		name string
		opts AccountsListOpts
		want map[string]string
	}{
		{
			name: "non-trivial account filters include true booleans",
			opts: AccountsListOpts{
				PageListOpts: PageListOpts{
					Limit:         50,
					Page:          3,
					SortDirection: SortAscending,
					StartDate:     "2026-01-01",
					EndDate:       "2026-01-31",
				},
				Filters: AccountsFilters{
					Type:            "deposit",
					Status:          "ACTIVE",
					AssetCode:       "BRL",
					HolderID:        "holder-123",
					PortfolioID:     "portfolio-123",
					SegmentID:       "segment-123",
					Alias:           "main-cash",
					ParentAccountID: "parent-123",
					Name:            "Cash",
					EntityID:        "entity-123",
					IncludeDeleted:  true,
					Blocked:         true,
				},
			},
			want: map[string]string{
				"limit":             "50",
				"page":              "3",
				"sort_order":        "asc",
				"start_date":        "2026-01-01",
				"end_date":          "2026-01-31",
				"type":              "deposit",
				"status":            "ACTIVE",
				"asset_code":        "BRL",
				"holder_id":         "holder-123",
				"portfolio_id":      "portfolio-123",
				"segment_id":        "segment-123",
				"alias":             "main-cash",
				"parent_account_id": "parent-123",
				"name":              "Cash",
				"entity_id":         "entity-123",
				"include_deleted":   "true",
				"blocked":           "true",
			},
		},
		{
			name: "false boolean filters are omitted",
			opts: AccountsListOpts{
				Filters: AccountsFilters{IncludeDeleted: false, Blocked: false},
			},
			want: map[string]string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, tt.opts.Validate())
			assert.Equal(t, tt.want, tt.opts.ToQueryParams())
		})
	}
}

func TestPortfoliosListOpts_ToQueryParams_TypedFilters(t *testing.T) {
	tests := []struct {
		name string
		opts PortfoliosListOpts
		want map[string]string
	}{
		{
			name: "portfolio filters include typed fields and shared page params",
			opts: PortfoliosListOpts{
				PageListOpts: PageListOpts{Limit: 20, Page: 2, SortDirection: SortDescending},
				Filters: PortfoliosFilters{
					Name:           "Treasury",
					EntityID:       "entity-123",
					Status:         "ACTIVE",
					IncludeDeleted: true,
				},
			},
			want: map[string]string{
				"limit":           "20",
				"page":            "2",
				"sort_order":      "desc",
				"name":            "Treasury",
				"entity_id":       "entity-123",
				"status":          "ACTIVE",
				"include_deleted": "true",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, tt.opts.Validate())
			assert.Equal(t, tt.want, tt.opts.ToQueryParams())
		})
	}
}

func TestPageQueryParams_EmitsOnlyServerSupportedKeys(t *testing.T) {
	opts := PageListOpts{
		Limit:         10,
		Page:          2,
		SortDirection: SortDescending,
	}

	params := PageQueryParams(opts)

	assert.Equal(t, map[string]string{
		"limit":      "10",
		"page":       "2",
		"sort_order": "desc",
	}, params)
}

// TestValidatePageListOpts_DateRange covers M22: SDK-side validation of
// the StartDate/EndDate pair. Malformed dates must be rejected with a
// typed validation error before any HTTP request is issued, and an
// inverted range (start > end) must be flagged as well.
func TestValidatePageListOpts_DateRange(t *testing.T) {
	tests := []struct {
		name    string
		opts    PageListOpts
		wantErr string
	}{
		{name: "no dates is valid", opts: PageListOpts{}},
		{name: "start only is valid", opts: PageListOpts{StartDate: "2026-01-01"}},
		{name: "end only is valid", opts: PageListOpts{EndDate: "2026-12-31"}},
		{name: "valid range", opts: PageListOpts{StartDate: "2026-01-01", EndDate: "2026-12-31"}},
		{name: "equal range is valid", opts: PageListOpts{StartDate: "2026-06-15", EndDate: "2026-06-15"}},
		{name: "malformed start date", opts: PageListOpts{StartDate: "2026-13-50"}, wantErr: "start date must be YYYY-MM-DD"},
		{name: "malformed end date", opts: PageListOpts{EndDate: "not-a-date"}, wantErr: "end date must be YYYY-MM-DD"},
		{name: "RFC3339 is accepted", opts: PageListOpts{StartDate: "2026-01-01T00:00:00Z"}},
		{name: "inverted range", opts: PageListOpts{StartDate: "2026-12-31", EndDate: "2026-01-01"}, wantErr: "start date must be on or before end date"},
		{name: "RFC3339 UTC range is valid", opts: PageListOpts{StartDate: "2026-12-04T20:36:00Z", EndDate: "2026-12-04T20:36:40Z"}},
		{name: "RFC3339 offset range is valid", opts: PageListOpts{StartDate: "2026-12-04T17:36:00-03:00", EndDate: "2026-12-04T17:36:40-03:00"}},
		{name: "zoneless date-time range is valid", opts: PageListOpts{StartDate: "2026-12-04T20:36:00", EndDate: "2026-12-04T20:36:40"}},
		{name: "space-separated date-time range is valid", opts: PageListOpts{StartDate: "2026-12-04 20:36:00", EndDate: "2026-12-04 20:36:40"}},
		{name: "mixed formats are valid", opts: PageListOpts{StartDate: "2026-12-04", EndDate: "2026-12-04T20:36:40Z"}},
		{name: "date-time without seconds is rejected", opts: PageListOpts{StartDate: "2026-12-04T20:36"}, wantErr: "start date must be YYYY-MM-DD"},
		{name: "format error mentions date-time", opts: PageListOpts{StartDate: "2026-12-04T20:36"}, wantErr: "start date must be YYYY-MM-DD or a date-time"},
		{name: "end format error mentions date-time", opts: PageListOpts{EndDate: "not-a-date"}, wantErr: "end date must be YYYY-MM-DD or a date-time"},
		{name: "date-time start after date-time end is rejected", opts: PageListOpts{StartDate: "2026-12-04T20:37:00Z", EndDate: "2026-12-04T20:36:00Z"}, wantErr: "start date must be on or before end date"},
		{name: "date-time start with pure-date end on the same day is valid", opts: PageListOpts{StartDate: "2026-12-04T10:00:00Z", EndDate: "2026-12-04"}},
		{name: "offset moves start past pure-date end", opts: PageListOpts{StartDate: "2026-12-04T23:00:00-03:00", EndDate: "2026-12-04"}, wantErr: "start date must be on or before end date"},
		{name: "inverted pure dates are still rejected", opts: PageListOpts{StartDate: "2026-02-01", EndDate: "2026-01-01"}, wantErr: "start date must be on or before end date"},
		{name: "single bound still passes", opts: PageListOpts{StartDate: "2026-01-01"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidatePageListOpts("test", tt.opts)
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)

			var sdkErr *sdkerrors.Error
			require.ErrorAs(t, err, &sdkErr)
			assert.True(t, strings.HasPrefix(sdkErr.Message, tt.wantErr),
				"want message to start with %q, got %q", tt.wantErr, sdkErr.Message)
		})
	}
}

// TestValidateCursorListOpts_DateRange mirrors TestValidatePageListOpts_DateRange
// for the cursor-paginated shape — same rules, parallel coverage so a future
// drift between the two validators surfaces as a test failure.
func TestValidateCursorListOpts_DateRange(t *testing.T) {
	tests := []struct {
		name    string
		opts    CursorListOpts
		wantErr string
	}{
		{name: "no dates is valid", opts: CursorListOpts{}},
		{name: "valid range", opts: CursorListOpts{StartDate: "2026-01-01", EndDate: "2026-12-31"}},
		{name: "equal range is valid", opts: CursorListOpts{StartDate: "2026-06-15", EndDate: "2026-06-15"}},
		{name: "malformed start date", opts: CursorListOpts{StartDate: "2026-13-50"}, wantErr: "start date must be YYYY-MM-DD"},
		{name: "malformed end date", opts: CursorListOpts{EndDate: "tomorrow"}, wantErr: "end date must be YYYY-MM-DD"},
		{name: "inverted range", opts: CursorListOpts{StartDate: "2026-12-31", EndDate: "2026-01-01"}, wantErr: "start date must be on or before end date"},
		{name: "RFC3339 UTC range is valid", opts: CursorListOpts{StartDate: "2026-12-04T20:36:00Z", EndDate: "2026-12-04T20:36:40Z"}},
		{name: "RFC3339 offset range is valid", opts: CursorListOpts{StartDate: "2026-12-04T17:36:00-03:00", EndDate: "2026-12-04T17:36:40-03:00"}},
		{name: "zoneless date-time range is valid", opts: CursorListOpts{StartDate: "2026-12-04T20:36:00", EndDate: "2026-12-04T20:36:40"}},
		{name: "space-separated date-time range is valid", opts: CursorListOpts{StartDate: "2026-12-04 20:36:00", EndDate: "2026-12-04 20:36:40"}},
		{name: "mixed formats are valid", opts: CursorListOpts{StartDate: "2026-12-04", EndDate: "2026-12-04T20:36:40Z"}},
		{name: "date-time without seconds is rejected", opts: CursorListOpts{StartDate: "2026-12-04T20:36"}, wantErr: "start date must be YYYY-MM-DD"},
		{name: "format error mentions date-time", opts: CursorListOpts{StartDate: "2026-12-04T20:36"}, wantErr: "start date must be YYYY-MM-DD or a date-time"},
		{name: "end format error mentions date-time", opts: CursorListOpts{EndDate: "tomorrow"}, wantErr: "end date must be YYYY-MM-DD or a date-time"},
		{name: "date-time start after date-time end is rejected", opts: CursorListOpts{StartDate: "2026-12-04T20:37:00Z", EndDate: "2026-12-04T20:36:00Z"}, wantErr: "start date must be on or before end date"},
		{name: "date-time start with pure-date end on the same day is valid", opts: CursorListOpts{StartDate: "2026-12-04T10:00:00Z", EndDate: "2026-12-04"}},
		{name: "offset moves start past pure-date end", opts: CursorListOpts{StartDate: "2026-12-04T23:00:00-03:00", EndDate: "2026-12-04"}, wantErr: "start date must be on or before end date"},
		{name: "inverted pure dates are still rejected", opts: CursorListOpts{StartDate: "2026-02-01", EndDate: "2026-01-01"}, wantErr: "start date must be on or before end date"},
		{name: "single bound still passes", opts: CursorListOpts{StartDate: "2026-01-01"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateCursorListOpts("test", tt.opts)
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)

			var sdkErr *sdkerrors.Error
			require.ErrorAs(t, err, &sdkErr)
			assert.True(t, strings.HasPrefix(sdkErr.Message, tt.wantErr),
				"want message to start with %q, got %q", tt.wantErr, sdkErr.Message)
		})
	}
}

// TestParseDateRangeBound pins the formats a ledger StartDate/EndDate bound
// accepts, the instant each resolves to, and whether it carried a time of day.
func TestParseDateRangeBound(t *testing.T) {
	tests := []struct {
		name        string
		value       string
		isEnd       bool
		wantInstant time.Time
		wantHasTime bool
		wantErr     bool
	}{
		{name: "pure date start is start of day", value: "2026-12-04", wantInstant: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)},
		{name: "pure date end is end of day", value: "2026-12-04", isEnd: true, wantInstant: time.Date(2026, 12, 4, 23, 59, 59, 0, time.UTC)},
		{name: "RFC3339 UTC", value: "2026-12-04T20:36:40Z", wantInstant: time.Date(2026, 12, 4, 20, 36, 40, 0, time.UTC), wantHasTime: true},
		{name: "RFC3339 offset is converted to UTC", value: "2026-12-04T17:36:40-03:00", wantInstant: time.Date(2026, 12, 4, 20, 36, 40, 0, time.UTC), wantHasTime: true},
		{name: "zoneless T separator is read as UTC", value: "2026-12-04T20:36:40", wantInstant: time.Date(2026, 12, 4, 20, 36, 40, 0, time.UTC), wantHasTime: true},
		{name: "zoneless space separator is read as UTC", value: "2026-12-04 20:36:40", wantInstant: time.Date(2026, 12, 4, 20, 36, 40, 0, time.UTC), wantHasTime: true},
		{name: "date-time end is not moved", value: "2026-12-04T20:36:40Z", isEnd: true, wantInstant: time.Date(2026, 12, 4, 20, 36, 40, 0, time.UTC), wantHasTime: true},
		{name: "RFC3339 fractional seconds", value: "2026-12-04T20:36:40.123456789Z", wantInstant: time.Date(2026, 12, 4, 20, 36, 40, 123456789, time.UTC), wantHasTime: true},
		{name: "zoneless fractional seconds", value: "2026-12-04T20:36:40.5", wantInstant: time.Date(2026, 12, 4, 20, 36, 40, 500000000, time.UTC), wantHasTime: true},
		{name: "space fractional seconds", value: "2026-12-04 20:36:40.25", wantInstant: time.Date(2026, 12, 4, 20, 36, 40, 250000000, time.UTC), wantHasTime: true},
		{name: "empty is rejected", value: "", wantErr: true},
		{name: "free text is rejected", value: "not-a-date", wantErr: true},
		{name: "impossible date is rejected", value: "2026-13-50", wantErr: true},
		{name: "time without seconds is rejected", value: "2026-12-04T20:36", wantErr: true},
		{name: "hour out of range is rejected", value: "2026-12-04T25:00:00Z", wantErr: true},
		{name: "compact offset is rejected", value: "2026-12-04T20:36:40+0300", wantErr: true},
		{name: "trailing text is rejected", value: "2026-12-04 extra", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			instant, hasTime, err := ParseDateRangeBound(tt.value, tt.isEnd)
			if tt.wantErr {
				require.Error(t, err)
				assert.True(t, instant.IsZero(), "want zero instant on error, got %v", instant)
				assert.False(t, hasTime)

				return
			}

			require.NoError(t, err)
			assert.True(t, tt.wantInstant.Equal(instant), "want %v, got %v", tt.wantInstant, instant)
			assert.Equal(t, time.UTC, instant.Location())
			assert.Equal(t, tt.wantHasTime, hasTime)
		})
	}
}

// TestAssetRatesListOpts_EmbedsCursorListOpts is the M20 shape-consistency
// regression. AssetRatesListOpts must embed CursorListOpts (matching the
// other 4 cursor-paginated opts shapes — Transactions, Operations,
// OperationRoutes, TransactionRoutes) rather than duplicate the cursor
// fields at the top level. Asserts both compile-time field promotion and
// validate-time date-range enforcement.
func TestAssetRatesListOpts_EmbedsCursorListOpts(t *testing.T) {
	t.Run("CursorListOpts is reachable via field promotion", func(t *testing.T) {
		opts := AssetRatesListOpts{
			CursorListOpts: CursorListOpts{
				Limit:         50,
				Cursor:        "abc",
				SortDirection: SortDescending,
				StartDate:     "2026-01-01",
				EndDate:       "2026-12-31",
			},
			Filters: AssetRatesFilters{To: []string{"BRL"}},
		}

		// Promoted-field access compiles and round-trips.
		assert.Equal(t, 50, opts.Limit)
		assert.Equal(t, "abc", opts.Cursor)
		assert.Equal(t, SortDescending, opts.SortDirection)
		assert.Equal(t, "2026-01-01", opts.StartDate)
		assert.Equal(t, "2026-12-31", opts.EndDate)
	})

	t.Run("Validate rejects malformed dates", func(t *testing.T) {
		opts := AssetRatesListOpts{
			CursorListOpts: CursorListOpts{StartDate: "2026-13-50"},
		}
		require.ErrorContains(t, opts.Validate(), "start date must be YYYY-MM-DD")
	})

	t.Run("Validate rejects inverted date range", func(t *testing.T) {
		opts := AssetRatesListOpts{
			CursorListOpts: CursorListOpts{StartDate: "2026-12-31", EndDate: "2026-01-01"},
		}
		require.ErrorContains(t, opts.Validate(), "start date must be on or before end date")
	})

	t.Run("dates emit on the wire as start_date / end_date", func(t *testing.T) {
		opts := AssetRatesListOpts{
			CursorListOpts: CursorListOpts{StartDate: "2026-01-01", EndDate: "2026-12-31"},
		}
		params := opts.ToQueryParams()
		assert.Equal(t, "2026-01-01", params["start_date"])
		assert.Equal(t, "2026-12-31", params["end_date"])
	})
}

// TestValidatePageListOpts_LimitPageSort covers the H23 finding: the
// non-date branches of ValidatePageListOpts (limit caps, negative page,
// invalid sort direction) must return typed validation errors before any
// HTTP request is issued. M22 added the date-range branch; this fills in
// the remaining branches for the central validator that backs 11 typed
// page-based ListOpts.
func TestValidatePageListOpts_LimitPageSort(t *testing.T) {
	tests := []struct {
		name    string
		opts    PageListOpts
		wantErr string
	}{
		{name: "zero values are valid", opts: PageListOpts{}},
		{name: "limit at max is valid", opts: PageListOpts{Limit: MaxLimit}},
		{name: "limit one over max", opts: PageListOpts{Limit: MaxLimit + 1}, wantErr: "limit exceeds maximum"},
		{name: "limit way over max", opts: PageListOpts{Limit: 100000}, wantErr: "limit exceeds maximum"},
		{name: "negative limit", opts: PageListOpts{Limit: -1}, wantErr: "limit must be non-negative"},
		{name: "negative page", opts: PageListOpts{Page: -1}, wantErr: "page must be non-negative"},
		{name: "page=0 is valid (server treats as 1)", opts: PageListOpts{Page: 0}},
		{name: "asc sort is valid", opts: PageListOpts{SortDirection: SortAscending}},
		{name: "desc sort is valid", opts: PageListOpts{SortDirection: SortDescending}},
		{name: "empty sort is valid", opts: PageListOpts{SortDirection: ""}},
		{name: "ASC uppercase is rejected", opts: PageListOpts{SortDirection: "ASC"}, wantErr: "sort direction must be empty"},
		{name: "garbage sort direction", opts: PageListOpts{SortDirection: "weird"}, wantErr: "sort direction must be empty"},
		{name: "combined valid case", opts: PageListOpts{Limit: 50, Page: 3, SortDirection: SortDescending, StartDate: "2026-01-01", EndDate: "2026-12-31"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidatePageListOpts("test", tt.opts)
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

// TestValidateCursorListOpts_LimitCursorSort mirrors
// TestValidatePageListOpts_LimitPageSort for the cursor variant. Cursor
// opts has no Page field; it has a Cursor field instead, which is a free
// string with no SDK-side preconditions (server-issued opaque tokens).
// What we DO need to assert: empty cursor is valid (means "first page")
// and the limit/sort branches behave identically to the page validator.
func TestValidateCursorListOpts_LimitCursorSort(t *testing.T) {
	tests := []struct {
		name    string
		opts    CursorListOpts
		wantErr string
	}{
		{name: "zero values are valid", opts: CursorListOpts{}},
		{name: "empty cursor is valid", opts: CursorListOpts{Cursor: ""}},
		{name: "non-empty cursor is valid", opts: CursorListOpts{Cursor: "abc-token-123"}},
		{name: "limit at max is valid", opts: CursorListOpts{Limit: MaxLimit}},
		{name: "limit one over max", opts: CursorListOpts{Limit: MaxLimit + 1}, wantErr: "limit exceeds maximum"},
		{name: "negative limit", opts: CursorListOpts{Limit: -1}, wantErr: "limit must be non-negative"},
		{name: "asc sort is valid", opts: CursorListOpts{SortDirection: SortAscending}},
		{name: "desc sort is valid", opts: CursorListOpts{SortDirection: SortDescending}},
		{name: "garbage sort direction", opts: CursorListOpts{SortDirection: "weird"}, wantErr: "sort direction must be empty"},
		{name: "combined valid case", opts: CursorListOpts{Limit: 50, Cursor: "c1", SortDirection: SortDescending, StartDate: "2026-01-01", EndDate: "2026-12-31"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateCursorListOpts("test", tt.opts)
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

// TestCursorQueryParams_EmitsOnlyServerSupportedKeys mirrors
// TestPageQueryParams_EmitsOnlyServerSupportedKeys for the cursor opts.
// Pinning the wire encoding so a future shape change surfaces here
// instead of as a server 4xx that nobody reads.
func TestCursorQueryParams_EmitsOnlyServerSupportedKeys(t *testing.T) {
	opts := CursorListOpts{
		Limit:         50,
		Cursor:        "next-token",
		SortDirection: SortAscending,
	}

	params := CursorQueryParams(opts)

	assert.Equal(t, map[string]string{
		"limit":      "50",
		"cursor":     "next-token",
		"sort_order": "asc",
	}, params)

	// Negative space: page and offset must NEVER appear on a cursor opts
	// — that was the v2 footgun audit finding 5.5.
	_, hasPage := params["page"]
	assert.False(t, hasPage, "cursor opts must not emit page= on the wire")

	_, hasOffset := params["offset"]
	assert.False(t, hasOffset, "cursor opts must not emit offset= on the wire")
}

// TestPageListOpts_TypedShape_AllPageBased covers H26 for the limit bounds
// shared by the typed ListOpts that embed PageListOpts: each must construct
// cleanly, validate cleanly when Limit is at the cap, and reject
// Limit=MaxLimit+1, so a regression in any of them surfaces here.
// AccountTypesListOpts embeds PageListOpts too, although the server pages
// account types by cursor. It also doubles as the H29 limit-clamping coverage
// for the entities not previously tested for over-limit behavior.
//
// The contract under test is: validators ERROR on Limit > MaxLimit (no
// silent clamp). If this changes to clamp-and-continue, this test will
// need to be inverted. That's deliberate — the surfacing matters.
func TestPageListOpts_TypedShape_AllPageBased(t *testing.T) {
	type validator interface {
		Validate() error
		ToQueryParams() map[string]string
	}

	tests := []struct {
		name    string
		atMax   validator
		overMax validator
	}{
		{
			name:    "AccountTypesListOpts",
			atMax:   AccountTypesListOpts{PageListOpts: PageListOpts{Limit: MaxLimit}},
			overMax: AccountTypesListOpts{PageListOpts: PageListOpts{Limit: MaxLimit + 1}},
		},
		{
			name:    "AccountsListOpts",
			atMax:   AccountsListOpts{PageListOpts: PageListOpts{Limit: MaxLimit}},
			overMax: AccountsListOpts{PageListOpts: PageListOpts{Limit: MaxLimit + 1}},
		},
		{
			name:    "AssetsListOpts",
			atMax:   AssetsListOpts{PageListOpts: PageListOpts{Limit: MaxLimit}},
			overMax: AssetsListOpts{PageListOpts: PageListOpts{Limit: MaxLimit + 1}},
		},
		{
			name:    "LedgersListOpts",
			atMax:   LedgersListOpts{PageListOpts: PageListOpts{Limit: MaxLimit}},
			overMax: LedgersListOpts{PageListOpts: PageListOpts{Limit: MaxLimit + 1}},
		},
		{
			name:    "OrganizationsListOpts",
			atMax:   OrganizationsListOpts{PageListOpts: PageListOpts{Limit: MaxLimit}},
			overMax: OrganizationsListOpts{PageListOpts: PageListOpts{Limit: MaxLimit + 1}},
		},
		{
			name:    "PortfoliosListOpts",
			atMax:   PortfoliosListOpts{PageListOpts: PageListOpts{Limit: MaxLimit}},
			overMax: PortfoliosListOpts{PageListOpts: PageListOpts{Limit: MaxLimit + 1}},
		},
		{
			name:    "SegmentsListOpts",
			atMax:   SegmentsListOpts{PageListOpts: PageListOpts{Limit: MaxLimit}},
			overMax: SegmentsListOpts{PageListOpts: PageListOpts{Limit: MaxLimit + 1}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, tt.atMax.Validate(), "Limit=MaxLimit must be accepted")
			assert.Equal(t, "100", tt.atMax.ToQueryParams()["limit"], "Limit=MaxLimit must round-trip on the wire")

			err := tt.overMax.Validate()
			require.Error(t, err, "Limit=MaxLimit+1 must be rejected")
			assert.Contains(t, err.Error(), "limit exceeds maximum")
		})
	}
}

// TestCursorListOpts_TypedShape_AllCursorBased mirrors
// TestPageListOpts_TypedShape_AllPageBased for the limit bounds shared by the
// opts that embed CursorListOpts. HoldersListOpts and InstrumentsListOpts embed
// it too, although the server paginates holders and instruments by page number;
// with Page unset they emit no page param. AssetRatesListOpts is already covered
// by an existing test in this file; including it here ensures the
// shape-consistency regression stays intact.
func TestCursorListOpts_TypedShape_AllCursorBased(t *testing.T) {
	type validator interface {
		Validate() error
		ToQueryParams() map[string]string
	}

	tests := []struct {
		name    string
		atMax   validator
		overMax validator
	}{
		{
			name:    "AssetRatesListOpts",
			atMax:   AssetRatesListOpts{CursorListOpts: CursorListOpts{Limit: MaxLimit}},
			overMax: AssetRatesListOpts{CursorListOpts: CursorListOpts{Limit: MaxLimit + 1}},
		},
		{
			name:    "HoldersListOpts",
			atMax:   HoldersListOpts{CursorListOpts: CursorListOpts{Limit: MaxLimit}},
			overMax: HoldersListOpts{CursorListOpts: CursorListOpts{Limit: MaxLimit + 1}},
		},
		{
			name:    "InstrumentsListOpts",
			atMax:   InstrumentsListOpts{CursorListOpts: CursorListOpts{Limit: MaxLimit}},
			overMax: InstrumentsListOpts{CursorListOpts: CursorListOpts{Limit: MaxLimit + 1}},
		},
		{
			name:    "OperationRoutesListOpts",
			atMax:   OperationRoutesListOpts{CursorListOpts: CursorListOpts{Limit: MaxLimit}},
			overMax: OperationRoutesListOpts{CursorListOpts: CursorListOpts{Limit: MaxLimit + 1}},
		},
		// TransactionsListOpts is absent: it renders no query map of its own.
		// Its wire shape is built in package entities (listTransactionsParams),
		// where both surfaces are pinned together, so a renderer here could only
		// describe a request the SDK never sends.
		{
			name:    "TransactionRoutesListOpts",
			atMax:   TransactionRoutesListOpts{CursorListOpts: CursorListOpts{Limit: MaxLimit}},
			overMax: TransactionRoutesListOpts{CursorListOpts: CursorListOpts{Limit: MaxLimit + 1}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, tt.atMax.Validate(), "Limit=MaxLimit must be accepted")
			assert.Equal(t, "100", tt.atMax.ToQueryParams()["limit"], "Limit=MaxLimit must round-trip on the wire")
			// Cursor opts must NEVER emit page on the wire, regardless of opts.
			_, hasPage := tt.atMax.ToQueryParams()["page"]
			assert.False(t, hasPage, "cursor-based opts must not emit page=")

			err := tt.overMax.Validate()
			require.Error(t, err, "Limit=MaxLimit+1 must be rejected")
			assert.Contains(t, err.Error(), "limit exceeds maximum")
		})
	}
}

// TestHoldersListOpts_RefusesIgnoredFilters proves Validate refuses the two
// HoldersFilters fields the ledger does not apply (Name, Status) with ONE
// validation error naming every set field and pointing to the filters that do
// narrow, and that ToQueryParams never renders them. Whitespace counts as set:
// the ledger would ignore it like any other value.
func TestHoldersListOpts_RefusesIgnoredFilters(t *testing.T) {
	tests := []struct {
		name      string
		filters   HoldersFilters
		wantNamed []string
		notNamed  []string
	}{
		// holders-name-recusado
		{"name", HoldersFilters{Name: "Ana"}, []string{"Filters.Name"}, []string{"Filters.Status"}},
		// holders-status-recusado
		{"status", HoldersFilters{Status: "ACTIVE"}, []string{"Filters.Status"}, []string{"Filters.Name"}},
		// holders-name-status-erro-unico
		{"name and status", HoldersFilters{Name: "Ana", Status: "ACTIVE"}, []string{"Filters.Name", "Filters.Status"}, nil},
		// espaco-em-branco-recusado
		{"whitespace-only name", HoldersFilters{Name: "   "}, []string{"Filters.Name"}, []string{"Filters.Status"}},
		{"whitespace-only status", HoldersFilters{Status: "\t\n"}, []string{"Filters.Status"}, []string{"Filters.Name"}},
		// Valid filters set alongside do not hide the refusal.
		{"name with valid filters", HoldersFilters{Name: "Ana", Document: "123", ExternalID: "ext-1", IncludeDeleted: true}, []string{"Filters.Name"}, []string{"Filters.Status"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := HoldersListOpts{Filters: tt.filters}

			err := opts.Validate()
			require.Error(t, err, "a filter the ledger ignores must be refused, not sent")

			// erro-classificavel-validacao
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)

			msg := err.Error()
			for _, field := range tt.wantNamed {
				assert.Contains(t, msg, field, "the refusal must name every set field")
			}

			for _, field := range tt.notNamed {
				assert.NotContains(t, msg, field, "the refusal must not name a field the caller left empty")
			}

			// holders-name-status-erro-unico: one error, fields in declaration order.
			if len(tt.wantNamed) == 2 {
				assert.Less(t, strings.Index(msg, tt.wantNamed[0]), strings.Index(msg, tt.wantNamed[1]),
					"fields must be named in declaration order")
			}

			// holders-erro-aponta-alternativas
			assert.Contains(t, msg, "Filters.Document")
			assert.Contains(t, msg, "Filters.ExternalID")

			params := opts.ToQueryParams()
			assert.NotContains(t, params, "name", "ToQueryParams must not render a filter the ledger ignores")
			assert.NotContains(t, params, "status", "ToQueryParams must not render a filter the ledger ignores")
		})
	}
}

// TestHoldersListOpts_ExistingValidationRunsFirst proves the refusal of
// Name/Status runs AFTER the pre-existing cursor checks, so an input that
// already failed keeps returning the same error (validacoes-existentes-preservadas).
func TestHoldersListOpts_ExistingValidationRunsFirst(t *testing.T) {
	tests := []struct {
		name string
		opts HoldersListOpts
		want string
	}{
		{
			name: "date with name",
			opts: HoldersListOpts{CursorListOpts: CursorListOpts{StartDate: "2026-01-01"}, Filters: HoldersFilters{Name: "Ana"}},
			want: "date filtering is not supported",
		},
		{
			name: "limit over max with name and status",
			opts: HoldersListOpts{CursorListOpts: CursorListOpts{Limit: MaxLimit + 1}, Filters: HoldersFilters{Name: "Ana", Status: "ACTIVE"}},
			want: "limit exceeds maximum",
		},
		{
			name: "negative page with name",
			opts: HoldersListOpts{Page: -1, Filters: HoldersFilters{Name: "Ana"}},
			want: "page must be non-negative",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withoutIgnored := tt.opts
			withoutIgnored.Filters = HoldersFilters{}
			baseline := withoutIgnored.Validate()
			require.Error(t, baseline)

			err := tt.opts.Validate()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
			assert.Equal(t, baseline.Error(), err.Error(), "the pre-existing error must win over the refusal")
			assert.NotContains(t, err.Error(), "Filters.Name")
		})
	}
}

// TestInstrumentsListOpts_RefusesTypeFilter proves Validate refuses
// Filters.Type, which the ledger does not apply, with a validation error that
// names it and points to the filters that do narrow, and that ToQueryParams
// never renders it. Whitespace counts as set.
func TestInstrumentsListOpts_RefusesTypeFilter(t *testing.T) {
	tests := []struct {
		name    string
		filters InstrumentFilters
	}{
		// instr-type-recusado
		{"type", InstrumentFilters{Type: "CHECKING"}},
		// espaco-em-branco-recusado
		{"whitespace-only type", InstrumentFilters{Type: "   "}},
		// Valid filters set alongside do not hide the refusal.
		{"type with valid filters", InstrumentFilters{
			Type: "CHECKING", Document: "DOC-1", IncludeDeleted: true,
			BankingDetailsAccount: "111111", RelatedPartyRole: RelatedPartyRolePrimaryHolder,
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := InstrumentsListOpts{Filters: tt.filters}

			err := opts.Validate()
			require.Error(t, err, "a filter the ledger ignores must be refused, not sent")

			// erro-classificavel-validacao
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)

			msg := err.Error()
			assert.Contains(t, msg, "Filters.Type", "the refusal must name the field")

			// instr-erro-aponta-alternativas
			assert.Contains(t, msg, "Filters.Document")

			assert.NotContains(t, opts.ToQueryParams(), "type", "ToQueryParams must not render a filter the ledger ignores")
		})
	}
}

// TestInstrumentsListOpts_ExistingValidationRunsFirst proves the refusal of
// Type runs AFTER the pre-existing cursor/date and role checks, so an input
// that already failed keeps returning the same error
// (validacoes-existentes-preservadas).
func TestInstrumentsListOpts_ExistingValidationRunsFirst(t *testing.T) {
	tests := []struct {
		name string
		opts InstrumentsListOpts
		want string
	}{
		{
			name: "date with type",
			opts: InstrumentsListOpts{CursorListOpts: CursorListOpts{StartDate: "2026-01-01"}, Filters: InstrumentFilters{Type: "CHECKING"}},
			want: "date filtering is not supported",
		},
		{
			name: "limit over max with type",
			opts: InstrumentsListOpts{CursorListOpts: CursorListOpts{Limit: MaxLimit + 1}, Filters: InstrumentFilters{Type: "CHECKING"}},
			want: "limit exceeds maximum",
		},
		{
			name: "negative page with type",
			opts: InstrumentsListOpts{Page: -1, Filters: InstrumentFilters{Type: "CHECKING"}},
			want: "page must be non-negative",
		},
		{
			name: "invalid role with type",
			opts: InstrumentsListOpts{Filters: InstrumentFilters{RelatedPartyRole: "BOGUS", Type: "CHECKING"}},
			want: "Filters.RelatedPartyRole",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withoutType := tt.opts
			withoutType.Filters.Type = ""
			baseline := withoutType.Validate()
			require.Error(t, baseline)

			err := tt.opts.Validate()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
			assert.Equal(t, baseline.Error(), err.Error(), "the pre-existing error must win over the refusal")
			assert.NotContains(t, err.Error(), "Filters.Type")
		})
	}
}

// TestHoldersInstrumentsListOpts_RejectDates proves the two page-numbered CRM
// endpoints use the NoDates validator: their generated params (ListHoldersParams,
// ListInstrumentsParams) have no start_date/end_date slot, so a date filter must
// fail loud rather than validate-then-silently-drop and return the full
// unfiltered set. Page is honored (proven by the wire tests); dates are not.
func TestHoldersInstrumentsListOpts_RejectDates(t *testing.T) {
	tests := []struct {
		name string
		opts interface{ Validate() error }
	}{
		{"HoldersListOpts StartDate", HoldersListOpts{CursorListOpts: CursorListOpts{StartDate: "2026-01-01"}}},
		{"HoldersListOpts EndDate", HoldersListOpts{CursorListOpts: CursorListOpts{EndDate: "2026-01-31"}}},
		{"InstrumentsListOpts StartDate", InstrumentsListOpts{CursorListOpts: CursorListOpts{StartDate: "2026-01-01"}}},
		{"InstrumentsListOpts EndDate", InstrumentsListOpts{CursorListOpts: CursorListOpts{EndDate: "2026-01-31"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.opts.Validate()
			require.Error(t, err)
			assert.Contains(t, err.Error(), "date filtering is not supported")
		})
	}
}

// TestHoldersInstrumentsListOpts_Page pins the Page field the two CRM listings
// gained: the server paginates both by page number. A negative Page is refused
// by Validate with the same validation error ValidatePageListOpts returns
// (page-negativo-recusado-antes-do-envio); zero and positive pages pass.
func TestHoldersInstrumentsListOpts_Page(t *testing.T) {
	tests := []struct {
		name    string
		opts    interface{ Validate() error }
		wantErr bool
	}{
		{"HoldersListOpts Page -1 is rejected", HoldersListOpts{Page: -1}, true},
		{"HoldersListOpts Page 0 is valid", HoldersListOpts{Page: 0}, false},
		{"HoldersListOpts Page 2 is valid", HoldersListOpts{CursorListOpts: CursorListOpts{Limit: 2}, Page: 2}, false},
		{"InstrumentsListOpts Page -1 is rejected", InstrumentsListOpts{Page: -1}, true},
		{"InstrumentsListOpts Page 0 is valid", InstrumentsListOpts{Page: 0}, false},
		{"InstrumentsListOpts Page 2 is valid", InstrumentsListOpts{CursorListOpts: CursorListOpts{Limit: 2}, Page: 2}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.opts.Validate()
			if !tt.wantErr {
				require.NoError(t, err)
				return
			}

			require.Error(t, err)
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)
			assert.Contains(t, err.Error(), "page must be non-negative")
		})
	}
}

// TestHoldersInstrumentsListOpts_ToQueryParamsPage proves ToQueryParams emits
// page only when Page > 0, and that with Page unset the map is exactly the one
// rendered before the field existed (cursor included). The deprecated
// Name/Status (holders) and Type (instruments) are left unset: Validate refuses
// them and ToQueryParams never renders them.
func TestHoldersInstrumentsListOpts_ToQueryParamsPage(t *testing.T) {
	base := CursorListOpts{Limit: 2, Cursor: "c-1", SortDirection: SortAscending}

	t.Run("HoldersListOpts", func(t *testing.T) {
		filters := HoldersFilters{Document: "123", ExternalID: "ext-1", IncludeDeleted: true}
		unchanged := map[string]string{
			"limit": "2", "cursor": "c-1", "sort_order": "asc",
			"document": "123", "external_id": "ext-1", "include_deleted": "true",
		}

		assert.Equal(t, unchanged, HoldersListOpts{CursorListOpts: base, Filters: filters}.ToQueryParams(),
			"Page unset must render the pre-existing map")

		withPage := map[string]string{"page": "2"}
		for k, v := range unchanged {
			withPage[k] = v
		}

		assert.Equal(t, withPage, HoldersListOpts{CursorListOpts: base, Page: 2, Filters: filters}.ToQueryParams())
	})

	t.Run("InstrumentsListOpts", func(t *testing.T) {
		filters := InstrumentFilters{Document: "DOC-1", IncludeDeleted: true}
		unchanged := map[string]string{
			"limit": "2", "cursor": "c-1", "sort_order": "asc",
			"document": "DOC-1", "include_deleted": "true",
		}

		assert.Equal(t, unchanged, InstrumentsListOpts{CursorListOpts: base, Filters: filters}.ToQueryParams(),
			"Page unset must render the pre-existing map")

		withPage := map[string]string{"page": "2"}
		for k, v := range unchanged {
			withPage[k] = v
		}

		assert.Equal(t, withPage, InstrumentsListOpts{CursorListOpts: base, Page: 2, Filters: filters}.ToQueryParams())
	})
}

// TestAccountTypesListOpts_Cursor pins the Cursor field account types gained:
// the server paginates the route by cursor. Validate accepts any cursor (it is
// an opaque server token), ToQueryParams emits it only when set, and with
// Cursor unset the map is exactly the one rendered before the field existed
// (page included, as before).
func TestAccountTypesListOpts_Cursor(t *testing.T) {
	base := PageListOpts{Limit: 2, Page: 2, SortDirection: SortAscending}
	filters := AccountTypesFilters{Name: "Deposit", KeyValue: "deposit", IncludeDeleted: true}
	unchanged := map[string]string{
		"limit": "2", "page": "2", "sort_order": "asc",
		"name": "Deposit", "key_value": "deposit", "include_deleted": "true",
	}

	t.Run("Validate accepts a cursor", func(t *testing.T) {
		require.NoError(t, AccountTypesListOpts{PageListOpts: base, Cursor: "eyJpZCI6IngifQ=="}.Validate())
		require.NoError(t, AccountTypesListOpts{Cursor: ""}.Validate())
	})

	t.Run("Cursor unset renders the pre-existing map", func(t *testing.T) {
		assert.Equal(t, unchanged, AccountTypesListOpts{PageListOpts: base, Filters: filters}.ToQueryParams())
	})

	t.Run("Cursor set adds cursor", func(t *testing.T) {
		want := map[string]string{"cursor": "c-1"}
		for k, v := range unchanged {
			want[k] = v
		}

		assert.Equal(t, want, AccountTypesListOpts{PageListOpts: base, Cursor: "c-1", Filters: filters}.ToQueryParams())
	})
}

// TestTypedListOpts_ToQueryParams_FilterEncoding pins the wire encoding
// of every typed ListOpts' Filter sub-struct. Each entity's filters are
// per-endpoint (replaces v2's mega-struct ListOptions per audit finding
// 5.12), so a regression in a single Filter→param mapping surfaces here.
//
// Boolean false filters MUST be omitted (existing pattern in
// TestAccountsListOpts_ToQueryParams_TypedFilters); empty strings MUST
// be omitted; populated fields MUST round-trip exactly.
func TestTypedListOpts_ToQueryParams_FilterEncoding(t *testing.T) {
	t.Run("AccountTypesListOpts filters", func(t *testing.T) {
		opts := AccountTypesListOpts{
			PageListOpts: PageListOpts{Limit: 25},
			Filters: AccountTypesFilters{
				Name:           "Deposit",
				KeyValue:       "deposit",
				IncludeDeleted: true,
			},
		}
		require.NoError(t, opts.Validate())
		params := opts.ToQueryParams()
		assert.Equal(t, "25", params["limit"])
		assert.Equal(t, "Deposit", params["name"])
		assert.Equal(t, "deposit", params["key_value"])
		assert.Equal(t, "true", params["include_deleted"])
	})

	t.Run("AssetsListOpts filters", func(t *testing.T) {
		opts := AssetsListOpts{
			PageListOpts: PageListOpts{Limit: 30},
			Filters: AssetsFilters{
				Code:   "USD",
				Type:   "currency",
				Status: "ACTIVE",
			},
		}
		require.NoError(t, opts.Validate())
		params := opts.ToQueryParams()
		assert.Equal(t, "30", params["limit"])
		assert.Equal(t, "USD", params["code"])
		assert.Equal(t, "currency", params["type"])
		assert.Equal(t, "ACTIVE", params["status"])
	})

	t.Run("HoldersListOpts filters", func(t *testing.T) {
		opts := HoldersListOpts{
			Filters: HoldersFilters{
				Document:       "123456789",
				ExternalID:     "ext-1",
				IncludeDeleted: true,
			},
		}
		require.NoError(t, opts.Validate())
		params := opts.ToQueryParams()
		assert.Equal(t, "123456789", params["document"])
		assert.Equal(t, "ext-1", params["external_id"])
		assert.Equal(t, "true", params["include_deleted"])
		assert.NotContains(t, params, "name")
		assert.NotContains(t, params, "status")
	})

	t.Run("LedgersListOpts filters", func(t *testing.T) {
		opts := LedgersListOpts{
			Filters: LedgersFilters{
				Name:           "Main Ledger",
				Status:         "ACTIVE",
				IncludeDeleted: true,
			},
		}
		require.NoError(t, opts.Validate())
		params := opts.ToQueryParams()
		assert.Equal(t, "Main Ledger", params["name"])
		assert.Equal(t, "ACTIVE", params["status"])
		assert.Equal(t, "true", params["include_deleted"])
	})

	t.Run("OrganizationsListOpts filters", func(t *testing.T) {
		opts := OrganizationsListOpts{
			Filters: OrganizationsFilters{
				LegalName:      "Lerian Studio",
				Status:         "ACTIVE",
				IncludeDeleted: true,
			},
		}
		require.NoError(t, opts.Validate())
		params := opts.ToQueryParams()
		assert.Equal(t, "Lerian Studio", params["legal_name"])
		assert.Equal(t, "ACTIVE", params["status"])
		assert.Equal(t, "true", params["include_deleted"])
	})

	t.Run("SegmentsListOpts filters", func(t *testing.T) {
		opts := SegmentsListOpts{
			Filters: SegmentsFilters{
				Name:           "VIP",
				Status:         "ACTIVE",
				IncludeDeleted: true,
			},
		}
		require.NoError(t, opts.Validate())
		params := opts.ToQueryParams()
		assert.Equal(t, "VIP", params["name"])
		assert.Equal(t, "ACTIVE", params["status"])
		assert.Equal(t, "true", params["include_deleted"])
	})

	t.Run("OperationRoutesListOpts filters", func(t *testing.T) {
		opts := OperationRoutesListOpts{
			CursorListOpts: CursorListOpts{Limit: 20},
			Filters: OperationRoutesFilters{
				Name:          "cashin",
				Status:        "ACTIVE",
				OperationType: "DEBIT",
			},
		}
		require.NoError(t, opts.Validate())
		params := opts.ToQueryParams()
		assert.Equal(t, "20", params["limit"])
		assert.Equal(t, "cashin", params["name"])
		assert.Equal(t, "ACTIVE", params["status"])
		assert.Equal(t, "DEBIT", params["operation_type"])
	})

	// There is no TransactionsListOpts case here. It used to assert that all six
	// of AssetCode/Status/Reference/DestinationAccount/SourceAccount/Route
	// rendered onto the wire — the exact request the SDK now REFUSES to send,
	// because no transaction list narrows by any of them. What the list can
	// still express is pinned against both live surfaces in
	// entities/transactions_list_filters_test.go.

	t.Run("TransactionRoutesListOpts filters", func(t *testing.T) {
		opts := TransactionRoutesListOpts{
			CursorListOpts: CursorListOpts{Limit: 25},
			Filters: TransactionRoutesFilters{
				Name:             "transfer",
				Status:           "ACTIVE",
				OperationRouteID: "or-1",
			},
		}
		require.NoError(t, opts.Validate())
		params := opts.ToQueryParams()
		assert.Equal(t, "25", params["limit"])
		assert.Equal(t, "transfer", params["name"])
		assert.Equal(t, "ACTIVE", params["status"])
		assert.Equal(t, "or-1", params["operation_route_id"])
	})
}

// TestUpdateInputMarshalJSON_NilPointersReturnNull is the M31 nil-safety
// smoke test for the four Update*Input types whose MarshalJSON receivers
// were migrated from value to pointer (account, instrument, holder,
// operation_route). Marshaling a nil pointer must round-trip as JSON
// "null" instead of panicking.
func TestUpdateInputMarshalJSON_NilPointersReturnNull(t *testing.T) {
	t.Run("UpdateInstrumentInput nil pointer", func(t *testing.T) {
		var input *UpdateInstrumentInput

		got, err := json.Marshal(input)
		require.NoError(t, err)
		assert.Equal(t, "null", string(got))
	})

	t.Run("UpdateHolderInput nil pointer", func(t *testing.T) {
		var input *UpdateHolderInput

		got, err := json.Marshal(input)
		require.NoError(t, err)
		assert.Equal(t, "null", string(got))
	})

	t.Run("UpdateOperationRouteInput nil pointer", func(t *testing.T) {
		var input *UpdateOperationRouteInput

		got, err := json.Marshal(input)
		require.NoError(t, err)
		assert.Equal(t, "null", string(got))
	})

	// UpdateAccountInput nil pointer is already covered by
	// TestUpdateAccountInputMarshalJSONNilPointer in account_test.go.
}

// TestTransactionsListOpts_MetadataFilter pins the metadata list-filter
// contract: the SDK exposes a SINGLE metadata key/value pair (the server honors
// one metadata.* predicate, not AND-combinable). Both sides must be set
// together, and the key must obey the storage-layer key rules (no '.', no '$'
// prefix).
//
// This covers ACCEPTANCE only. Whether the pair reaches the wire as
// metadata.<key>=<value> is asserted against both live surfaces in
// entities/transactions_list_filters_test.go, which is the only place that can
// observe the request the SDK actually sends.
func TestTransactionsListOpts_MetadataFilter(t *testing.T) {
	t.Run("both set is accepted", func(t *testing.T) {
		opts := TransactionsListOpts{Filters: TransactionsFilters{MetadataKey: "transferId", MetadataValue: "abc-123"}}
		require.NoError(t, opts.Validate())
	})

	t.Run("half-set is rejected", func(t *testing.T) {
		keyOnly := TransactionsListOpts{Filters: TransactionsFilters{MetadataKey: "transferId"}}
		require.Error(t, keyOnly.Validate(), "key without value must fail validation")

		valOnly := TransactionsListOpts{Filters: TransactionsFilters{MetadataValue: "abc-123"}}
		assert.Error(t, valOnly.Validate(), "value without key must fail validation")
	})

	t.Run("reserved key chars rejected", func(t *testing.T) {
		dotted := TransactionsListOpts{Filters: TransactionsFilters{MetadataKey: "a.b", MetadataValue: "x"}}
		require.Error(t, dotted.Validate(), "metadata key with '.' must be rejected (storage-layer reserved)")

		dollar := TransactionsListOpts{Filters: TransactionsFilters{MetadataKey: "$set", MetadataValue: "x"}}
		assert.Error(t, dollar.Validate(), "metadata key starting with '$' must be rejected")
	})

	t.Run("unset is valid", func(t *testing.T) {
		require.NoError(t, TransactionsListOpts{}.Validate())
	})
}

// TestTransactionsListOpts_ParentTransactionFilter pins the format check on the
// parent-transaction filter. It runs in Validate, which every transaction list
// and count calls first, so a value that is not a UUID is refused on every
// surface before anything is sent. Where the filter is honoured or refused is
// asserted against the facades in entities.
func TestTransactionsListOpts_ParentTransactionFilter(t *testing.T) {
	refused := []struct {
		name  string
		value string
	}{
		{"filtro-por-pai-invalido-recusado: abc", "abc"},
		{"filtro-por-pai-invalido-recusado: only spaces", "   "},
		{"filtro-por-pai-invalido-recusado: padded UUID", " 01a22d8c-33ec-7828-9b9b-85b4684bd764 "},
	}

	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			err := TransactionsListOpts{Filters: TransactionsFilters{ParentTransactionID: tt.value}}.Validate()
			require.Error(t, err)
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)
			assert.Contains(t, err.Error(), "ParentTransactionID", "the refusal must name the filter")
		})
	}

	accepted := []struct {
		name  string
		value string
	}{
		{"UUID", "01a22d8c-33ec-7828-9b9b-85b4684bd764"},
		{"upper-case UUID", "01A22D8C-33EC-7828-9B9B-85B4684BD764"},
		{"unset", ""},
	}

	for _, tt := range accepted {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, TransactionsListOpts{Filters: TransactionsFilters{ParentTransactionID: tt.value}}.Validate())
		})
	}
}

func TestTransactionRoutesListOpts_AliasFilter(t *testing.T) {
	t.Run("alias filter rendered", func(t *testing.T) {
		opts := TransactionRoutesListOpts{
			CursorListOpts: CursorListOpts{Limit: 10},
			Filters:        TransactionRoutesFilters{Alias: "pix_out"},
		}
		require.NoError(t, opts.Validate())
		assert.Equal(t, map[string]string{"limit": "10", "alias": "pix_out"}, opts.ToQueryParams())
	})

	t.Run("filtro-alias-vazio-omitido", func(t *testing.T) {
		opts := TransactionRoutesListOpts{
			CursorListOpts: CursorListOpts{Limit: 10},
			Filters:        TransactionRoutesFilters{Name: "transfer"},
		}
		require.NoError(t, opts.Validate())
		params := opts.ToQueryParams()
		assert.Equal(t, map[string]string{"limit": "10", "name": "transfer"}, params)
		assert.NotContains(t, params, "alias")
	})
}

// TestAccountOperationsListOpts_SortBy pins the sort-key check. The server
// compares the key case-insensitively and ignores surrounding whitespace, so
// Validate does the same and refuses only what the server would refuse. The
// value is not rewritten here; that it reaches the wire verbatim is asserted
// against the facades in entities. OperationsListOpts is an alias, so the same
// field and check apply to it.
func TestAccountOperationsListOpts_SortBy(t *testing.T) {
	refused := []struct {
		name  string
		value string
	}{
		{"ops-sort-invalido-recusado: amount", "amount"},
		{"ops-sort-invalido-recusado: only spaces", "   "},
		{"ops-sort-invalido-recusado: updated_at", "updated_at"},
	}

	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			err := AccountOperationsListOpts{SortBy: tt.value}.Validate()
			require.Error(t, err)
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)
			assert.Contains(t, err.Error(), "sort by must be empty, id, or created_at")
		})
	}

	accepted := []struct {
		name  string
		value string
	}{
		{"id constant", OperationsSortByID},
		{"created_at constant", OperationsSortByCreatedAt},
		{"ops-sort-caixa-alta-aceita: CREATED_AT", "CREATED_AT"},
		{"ops-sort-caixa-alta-aceita: Id", "Id"},
		{"surrounding whitespace", "  created_at "},
		{"unset", ""},
	}

	for _, tt := range accepted {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, AccountOperationsListOpts{SortBy: tt.value}.Validate())
			require.NoError(t, OperationsListOpts{SortBy: tt.value}.Validate())
		})
	}

	t.Run("cursor checks still run before the sort key", func(t *testing.T) {
		err := AccountOperationsListOpts{
			CursorListOpts: CursorListOpts{Limit: MaxLimit + 1},
			SortBy:         OperationsSortByCreatedAt,
		}.Validate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "limit exceeds maximum")
	})
}

// TestInstrumentsListOpts_RelatedPartyRoleFilter pins the role check. The
// server compares the role exactly and answers an unknown one with an empty
// list, which reads as "no instruments", so Validate refuses anything but the
// three known roles, without normalizing case or whitespace. The other five new
// filters are free text and are not validated.
func TestInstrumentsListOpts_RelatedPartyRoleFilter(t *testing.T) {
	refused := []struct {
		name  string
		value string
	}{
		{"instr-filtro-role-desconhecido-recusado: BOGUS", "BOGUS"},
		{"instr-filtro-role-minusculo-recusado: legal_representative", "legal_representative"},
		{"padded role", " LEGAL_REPRESENTATIVE "},
		{"only spaces", "   "},
	}

	for _, tt := range refused {
		t.Run(tt.name, func(t *testing.T) {
			err := InstrumentsListOpts{Filters: InstrumentFilters{RelatedPartyRole: tt.value}}.Validate()
			require.Error(t, err)
			assert.True(t, sdkerrors.IsValidationError(err), "want a validation error, got %v", err)
			assert.Contains(t, err.Error(), "Filters.RelatedPartyRole", "the refusal must name the filter")
		})
	}

	accepted := []struct {
		name  string
		value string
	}{
		{"primary holder", RelatedPartyRolePrimaryHolder},
		{"legal representative", RelatedPartyRoleLegalRepresentative},
		{"responsible party", RelatedPartyRoleResponsibleParty},
		{"unset", ""},
	}

	for _, tt := range accepted {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, InstrumentsListOpts{Filters: InstrumentFilters{RelatedPartyRole: tt.value}}.Validate())
		})
	}

	t.Run("free-text filters are not validated", func(t *testing.T) {
		require.NoError(t, InstrumentsListOpts{Filters: InstrumentFilters{
			BankingDetailsAccount:               " 111 111 ",
			BankingDetailsBranch:                "0002",
			BankingDetailsIBAN:                  "br18 0036",
			RegulatoryFieldsParticipantDocument: "22.222.222/0001-22",
			RelatedPartyDocument:                "913.150.260-15",
		}}.Validate())
	})

	t.Run("dates are still refused first", func(t *testing.T) {
		err := InstrumentsListOpts{
			CursorListOpts: CursorListOpts{StartDate: "2026-01-01"},
			Filters:        InstrumentFilters{RelatedPartyRole: "BOGUS"},
		}.Validate()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "date filtering is not supported")
	})
}
