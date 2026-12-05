package models

import (
	"time"

	"github.com/shopspring/decimal"
)

// TracerDashboardMetrics is the SDK-native response type of the Tracer
// dashboard metrics read: the validations of a window, their decisions and
// rates, the blocked value per asset, the mean decision latency and the live
// count of active rules and limits.
//
// The rates are proportions between 0 and 1, delivered as the server sent
// them: 0.4 means 40%, and is never converted to a percentage.
type TracerDashboardMetrics struct {
	// TransactionsProcessed is the number of validations inside the window.
	TransactionsProcessed int64 `json:"transactionsProcessed"`
	// Allowed is the number of validations decided ALLOW.
	Allowed int64 `json:"allowed"`
	// FraudsBlocked is the number of validations decided DENY.
	FraudsBlocked int64 `json:"fraudsBlocked"`
	// ManualReviews is the number of validations decided REVIEW.
	ManualReviews int64 `json:"manualReviews"`
	// ApprovalRate is the share of validations decided ALLOW, a proportion
	// between 0 and 1.
	ApprovalRate float64 `json:"approvalRate"`
	// FraudDetectionRate is the share of validations decided DENY, a proportion
	// between 0 and 1.
	FraudDetectionRate float64 `json:"fraudDetectionRate"`
	// ManualReviewRate is the share of validations decided REVIEW, a proportion
	// between 0 and 1.
	ManualReviewRate float64 `json:"manualReviewRate"`
	// AmountSaved is the blocked amount of the single asset that carried
	// blocked value in the window, decoded without floating point. The server
	// sends it only when exactly one asset carried blocked value; it is nil
	// otherwise. AmountSavedByAsset holds the general case.
	AmountSaved *decimal.Decimal `json:"amountSaved,omitempty"`
	// Asset is the asset AmountSaved is expressed in. The server sends it only
	// when exactly one asset carried blocked value; it is nil otherwise.
	Asset *string `json:"asset,omitempty"`
	// AmountSavedByAsset is the blocked amount per asset. Amounts are never
	// summed across assets. A list the server sends as null decodes as a nil
	// slice.
	AmountSavedByAsset []TracerDashboardAssetAmount `json:"amountSavedByAsset"`
	// AvgProcessingTimeMs is the mean decision latency of the validations, in
	// milliseconds.
	AvgProcessingTimeMs float64 `json:"avgProcessingTimeMs"`
	// ActiveRules is the live count of active rules the server reports for the
	// window.
	ActiveRules int64 `json:"activeRules"`
	// ActiveLimits is the live count of active limits the server reports for
	// the window.
	ActiveLimits int64 `json:"activeLimits"`
	// WindowStart is the start of the window the server answered for.
	WindowStart time.Time `json:"windowStart"`
	// WindowEnd is the end of the window the server answered for.
	WindowEnd time.Time `json:"windowEnd"`
	// UpdatedAt is the instant the server stamped on the answer. The server
	// sends the answer with Cache-Control max-age=60, so it may be up to 60
	// seconds old.
	UpdatedAt time.Time `json:"updatedAt"`
}

// TracerDashboardAssetAmount is the blocked amount of one asset in the Tracer
// dashboard metrics.
type TracerDashboardAssetAmount struct {
	// Asset is the asset code.
	Asset string `json:"asset"`
	// Amount is the blocked amount in the asset, decoded without floating
	// point.
	Amount decimal.Decimal `json:"amount"`
}

// TracerDashboardVolume is the SDK-native response type of the Tracer
// dashboard volume read: the number of validations per day inside a window.
type TracerDashboardVolume struct {
	// Points holds one point per day that had validations, in the order the
	// server sent them. Days without validations are not sent, so the series
	// may have fewer points than the window has days, or none. A list the
	// server sends as null decodes as a nil slice.
	Points []TracerDashboardVolumePoint `json:"points"`
	// WindowStart is the start of the window the server answered for.
	WindowStart time.Time `json:"windowStart"`
	// WindowEnd is the end of the window the server answered for.
	WindowEnd time.Time `json:"windowEnd"`
	// UpdatedAt is the instant the server stamped on the answer. The server
	// sends the answer with Cache-Control max-age=60, so it may be up to 60
	// seconds old.
	UpdatedAt time.Time `json:"updatedAt"`
}

// TracerDashboardVolumePoint is one day of the Tracer dashboard volume series.
type TracerDashboardVolumePoint struct {
	// Date is the calendar day of the point as the server sent it, such as
	// "2026-12-02". It is a day, not an instant, so it is kept as text.
	Date string `json:"date"`
	// Volume is the number of validations of the day.
	Volume int64 `json:"volume"`
}

// TracerDashboardTopRules is the SDK-native response type of the Tracer
// dashboard top-rules read: up to ten rules, ordered by how often they matched
// inside a window.
type TracerDashboardTopRules struct {
	// Rules holds the rules in the order the server sent them. A list the
	// server sends as null decodes as a nil slice.
	Rules []TracerDashboardTopRule `json:"rules"`
	// WindowStart is the start of the window the server answered for.
	WindowStart time.Time `json:"windowStart"`
	// WindowEnd is the end of the window the server answered for.
	WindowEnd time.Time `json:"windowEnd"`
	// UpdatedAt is the instant the server stamped on the answer. The server
	// sends the answer with Cache-Control max-age=60, so it may be up to 60
	// seconds old.
	UpdatedAt time.Time `json:"updatedAt"`
}

// TracerDashboardTopRule is one rule of the Tracer dashboard top-rules read.
type TracerDashboardTopRule struct {
	// Name is the rule name.
	Name string `json:"name"`
	// Matches is the number of validations the rule matched inside the window.
	Matches int64 `json:"matches"`
	// Executions is the number of validations that evaluated the rule inside
	// the window.
	Executions int64 `json:"executions"`
	// DetectionRate is the rule's detection rate, a proportion between 0 and 1
	// as the server sent it.
	DetectionRate float64 `json:"detectionRate"`
	// AvgProcessingMs is the mean end-to-end latency, in milliseconds, of the
	// validations the rule matched.
	AvgProcessingMs float64 `json:"avgProcessingMs"`
	// ProductType is the product type reported for the rule. The contract
	// marks it optional; it is nil when the server does not send it.
	ProductType *string `json:"productType,omitempty"`
}

// TracerDashboardFraudTypes is the SDK-native response type of the Tracer
// dashboard fraud-types read: the flagged validations (decided DENY or REVIEW)
// of a window, broken down by payment scheme.
type TracerDashboardFraudTypes struct {
	// Types holds one slice per payment scheme, in the order the server sent
	// them: the ten schemes that flag most plus, when there are more, one OTHER
	// slice summing the rest. A list the server sends as null decodes as a nil
	// slice.
	Types []TracerDashboardFraudType `json:"types"`
	// TotalFlagged is the number of flagged validations inside the window.
	TotalFlagged int64 `json:"totalFlagged"`
	// WindowStart is the start of the window the server answered for.
	WindowStart time.Time `json:"windowStart"`
	// WindowEnd is the end of the window the server answered for.
	WindowEnd time.Time `json:"windowEnd"`
	// UpdatedAt is the instant the server stamped on the answer. The server
	// sends the answer with Cache-Control max-age=60, so it may be up to 60
	// seconds old.
	UpdatedAt time.Time `json:"updatedAt"`
}

// TracerDashboardFraudType is the flagged traffic of one payment scheme in the
// Tracer dashboard fraud-types read.
type TracerDashboardFraudType struct {
	// Type is the payment scheme, or OTHER for the slice summing the schemes
	// outside the top ten.
	Type string `json:"type"`
	// Count is the number of flagged validations of the scheme.
	Count int64 `json:"count"`
	// Percentage is the scheme's share of the flagged traffic, a proportion
	// between 0 and 1 as the server sent it, despite its name: 1 means all of
	// it, not 1%.
	Percentage float64 `json:"percentage"`
	// Total is a count the server reports beside Count for the scheme. The
	// contract does not describe it further.
	Total int64 `json:"total"`
}
