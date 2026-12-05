package models

import (
	"time"

	"github.com/shopspring/decimal"
)

// DashboardWindow is the time window of a dashboard read. It is sent to the
// server as the period, start_date and end_date query parameters, each exactly
// as given; an empty field is left out of the query.
//
// Period and the dates are mutually exclusive: set either Period, or both
// StartDate and EndDate. A window that sets Period together with a date, or
// only one of the dates, is refused locally before any request. Every other
// value goes to the server unchanged, and the server refuses an invalid one
// (an unknown period, a malformed date or a window longer than 90 days).
//
// The zero value sends no window parameter, and the server answers for its
// default window, the last 30 days.
type DashboardWindow struct {
	// Period is a window relative to now. The server accepts "7d", "30d" and
	// "90d"; the SDK does not check the value.
	Period string
	// StartDate is the inclusive start of the window, in one of the formats the
	// server accepts: RFC3339 (2026-11-30T00:00:00-03:00), "yyyy-mm-dd"
	// (2026-11-30) or "yyyy-mm-dd hh:mm:ss" (2026-11-30 00:00:00), the last two
	// read in UTC. It requires EndDate.
	StartDate string
	// EndDate is the end of the window, in the same formats as StartDate. An end
	// at 00:00:00 or 23:59:59 covers that whole day in its own time zone, so
	// StartDate may equal EndDate. It requires StartDate, and the server refuses a window longer
	// than 90 days.
	EndDate string
}

// LedgerDashboardAssets is the SDK-native response type of the ledger
// dashboard assets read: the current position of the ledger in each asset,
// read from its balances. It has no window.
//
// Amounts are per asset and are never summed across assets.
type LedgerDashboardAssets struct {
	// Assets holds one position per asset. A ledger without balances, or one
	// that does not exist, is answered with no positions. A list the server
	// sends as null decodes as a nil slice.
	Assets []LedgerDashboardAssetPosition `json:"assets"`
	// UpdatedAt is when the server computed the answer. The server sends it
	// with Cache-Control max-age=60, so an answer may be up to 60 seconds old.
	UpdatedAt time.Time `json:"updatedAt"`
}

// LedgerDashboardAssetPosition is the current position of a ledger in one
// asset.
type LedgerDashboardAssetPosition struct {
	// Asset is the asset code.
	Asset string `json:"asset"`
	// Accounts is the number of distinct accounts that hold the asset.
	Accounts int64 `json:"accounts"`
	// Available is the summed available amount in the asset, decoded without
	// floating point.
	Available decimal.Decimal `json:"available"`
	// OnHold is the summed on-hold amount in the asset, decoded without
	// floating point.
	OnHold decimal.Decimal `json:"onHold"`
}

// LedgerDashboardMetrics is the SDK-native response type of the ledger
// dashboard metrics read: the transactions of a ledger inside a window.
//
// Amounts are per asset and are never summed across assets.
type LedgerDashboardMetrics struct {
	// Total is the number of transactions inside the window, in every status.
	Total int64 `json:"total"`
	// ByStatus is the number of transactions inside the window per status, keyed
	// by the status name the server sends. Every status the server sends is
	// kept, including ones the SDK does not know.
	ByStatus map[string]int64 `json:"byStatus"`
	// VolumeByAsset is the gross settled volume per asset (transactions in
	// status APPROVED), reversal legs included. A list the server sends as null
	// decodes as a nil slice.
	VolumeByAsset []LedgerDashboardAssetVolume `json:"volumeByAsset"`
	// ReversalsByAsset is the part of VolumeByAsset made of reversal legs, per
	// asset. A net volume cannot be derived from the two lists alone, because it
	// depends on whether each reversed original also falls inside the window. A
	// list the server sends as null decodes as a nil slice.
	ReversalsByAsset []LedgerDashboardAssetVolume `json:"reversalsByAsset"`
	// WindowStart is the start of the window the server answered for.
	WindowStart time.Time `json:"windowStart"`
	// WindowEnd is the end of the window the server answered for.
	WindowEnd time.Time `json:"windowEnd"`
	// UpdatedAt is when the server computed the answer. The server sends it
	// with Cache-Control max-age=60, so an answer may be up to 60 seconds old.
	UpdatedAt time.Time `json:"updatedAt"`
}

// LedgerDashboardAssetVolume is the settled volume of one asset in a ledger
// dashboard answer.
type LedgerDashboardAssetVolume struct {
	// Asset is the asset code.
	Asset string `json:"asset"`
	// Amount is the settled amount in the asset, decoded without floating
	// point.
	Amount decimal.Decimal `json:"amount"`
	// Transactions is the count the server reports alongside Amount.
	Transactions int64 `json:"transactions"`
}

// LedgerDashboardVolume is the SDK-native response type of the ledger
// dashboard volume read: a daily series of the transactions of a ledger inside
// a window.
type LedgerDashboardVolume struct {
	// Points holds one point per UTC calendar day the window touches, in the
	// order the server sent them, days without transactions included. Because
	// the window is not aligned to midnight, a 7d window may answer with eight
	// points. A list the server sends as null decodes as a nil slice.
	Points []LedgerDashboardVolumePoint `json:"points"`
	// WindowStart is the start of the window the server answered for.
	WindowStart time.Time `json:"windowStart"`
	// WindowEnd is the end of the window the server answered for.
	WindowEnd time.Time `json:"windowEnd"`
	// UpdatedAt is when the server computed the answer. The server sends it
	// with Cache-Control max-age=60, so an answer may be up to 60 seconds old.
	UpdatedAt time.Time `json:"updatedAt"`
}

// LedgerDashboardVolumePoint is one day of the ledger dashboard volume series.
type LedgerDashboardVolumePoint struct {
	// Date is the UTC calendar day of the point as the server sent it, such as
	// "2026-12-02". It is a day, not an instant, so it is kept as text.
	Date string `json:"date"`
	// Transactions is the number of transactions of the day, in every status.
	Transactions int64 `json:"transactions"`
	// ByAsset is the gross settled volume of the day per asset, under the same
	// rule as LedgerDashboardMetrics.VolumeByAsset. A day without settled
	// transactions has no entries.
	ByAsset []LedgerDashboardAssetVolume `json:"byAsset"`
}
