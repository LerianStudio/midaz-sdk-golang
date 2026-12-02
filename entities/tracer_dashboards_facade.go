// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/gentracer"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
)

// tracerDashboardsFacade is the tracer-plane dashboards facade (a twin of
// rulesFacade/auditEventsFacade): the validation metrics of a window, the daily
// validation series, the rules that matched most and the flagged traffic per
// payment scheme. All four ops are read-only GETs with no path parameter — no
// writes, no money moved, no idempotency.
//
// It shares the window and the response check with the ledger dashboards
// ([dashboardsFacade], [dashboardsV2Facade]). It exposes only models.* +
// *errors.Error; the generated types never leak.
type tracerDashboardsFacade struct {
	tracer *gentracer.ClientWithResponses
}

// newTracerDashboardsFacade wires the facade over a tracer plane client.
func newTracerDashboardsFacade(tracer *gentracer.ClientWithResponses) *tracerDashboardsFacade {
	return &tracerDashboardsFacade{tracer: tracer}
}

// The top-level fields each Tracer dashboard read requires before its answer
// is delivered, taken from the required list of the contract. A required name
// must be present and not null; a list name must be present, and null is
// accepted. amountSaved and asset are optional and never required.
var (
	tracerDashboardMetricsRequired = []string{
		"transactionsProcessed", "allowed", "fraudsBlocked", "manualReviews",
		"approvalRate", "fraudDetectionRate", "manualReviewRate", "avgProcessingTimeMs",
		"activeRules", "activeLimits", "windowStart", "windowEnd", "updatedAt",
	}
	tracerDashboardMetricsLists       = []string{"amountSavedByAsset"}
	tracerDashboardSeriesRequired     = []string{"windowStart", "windowEnd", "updatedAt"}
	tracerDashboardVolumeLists        = []string{"points"}
	tracerDashboardTopRulesLists      = []string{"rules"}
	tracerDashboardFraudTypesRequired = []string{"totalFlagged", "windowStart", "windowEnd", "updatedAt"}
	tracerDashboardFraudTypesLists    = []string{"types"}
)

// GetMetrics returns the validations of a window: their number, the count and
// rate of each decision, the blocked value per asset, the mean decision
// latency, and the live count of active rules and limits.
//
//   - The window is sent as given. Its zero value sends no window, and the
//     server answers for its default, the last 30 days. Period ("7d", "30d" or
//     "90d") and the dates are mutually exclusive; a date is RFC3339,
//     "yyyy-mm-dd" or "yyyy-mm-dd hh:mm:ss" (the last two in UTC).
//   - A window with Period and a date, or with only one date, is refused here
//     with a validation error, before any request. Any other window goes to
//     the server, which refuses an unknown period with 400 and code 0498 (a
//     malformed date or more than 90 days is refused the same way on the
//     ledger; not captured on the Tracer).
//   - The rates are proportions between 0 and 1, delivered as the server sent
//     them, never as percentages.
//   - Blocked amounts are exact decimals per asset and are never summed across
//     assets. AmountSaved and Asset come only when exactly one asset carried
//     blocked value, and are nil otherwise.
//   - The server sends the answer with Cache-Control max-age=60, so it may be up
//     to 60 seconds old; UpdatedAt is the instant the server stamped on it.
//   - A 2xx missing any required field (every field but amountSaved and asset),
//     or carrying one other than amountSavedByAsset as null, is refused with a
//     response-decode error and a nil result, as is an empty body, null or {}.
//     A null amountSavedByAsset is delivered as a nil slice.
//   - A server refusal is returned with its status and code, and a 503 is
//     retried by the default read retry policy.
func (f *tracerDashboardsFacade) GetMetrics(ctx context.Context, window models.DashboardWindow) (*models.TracerDashboardMetrics, error) {
	const operation = "TracerDashboards.GetMetrics"

	if err := validateDashboardWindow(operation, window); err != nil {
		return nil, err
	}

	period, startDate, endDate := dashboardWindowParams(window)

	//nolint:bodyclose // readDashboard drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetDashboardMetrics(ctx,
		&gentracer.GetDashboardMetricsParams{Period: period, StartDate: startDate, EndDate: endDate})

	return readDashboard[models.TracerDashboardMetrics](operation, resp, err, tracerDashboardMetricsRequired, tracerDashboardMetricsLists)
}

// GetVolume returns the number of validations per day inside a window.
//
//   - The window is sent as given. Its zero value sends no window, and the
//     server answers for its default, the last 30 days. Period ("7d", "30d" or
//     "90d") and the dates are mutually exclusive; a date is RFC3339,
//     "yyyy-mm-dd" or "yyyy-mm-dd hh:mm:ss" (the last two in UTC).
//   - A window with Period and a date, or with only one date, is refused here
//     with a validation error, before any request. Any other window goes to
//     the server, which refuses an unknown period with 400 and code 0498 (a
//     malformed date or more than 90 days is refused the same way on the
//     ledger; not captured on the Tracer).
//   - The series carries only the days that had validations, in the order the
//     server sent them; days without validations are not sent, and the SDK
//     does not add them. A window without validations answers no points.
//   - The server sends the answer with Cache-Control max-age=60, so it may be up
//     to 60 seconds old; UpdatedAt is the instant the server stamped on it.
//   - A 2xx missing points, windowStart, windowEnd or updatedAt (or carrying one
//     other than points as null) is refused with a response-decode error and a
//     nil result, as is an empty body, null or {}. A null points list is
//     delivered as a nil slice.
//   - A server refusal is returned with its status and code, and a 503 is
//     retried by the default read retry policy.
func (f *tracerDashboardsFacade) GetVolume(ctx context.Context, window models.DashboardWindow) (*models.TracerDashboardVolume, error) {
	const operation = "TracerDashboards.GetVolume"

	if err := validateDashboardWindow(operation, window); err != nil {
		return nil, err
	}

	period, startDate, endDate := dashboardWindowParams(window)

	//nolint:bodyclose // readDashboard drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetDashboardVolume(ctx,
		&gentracer.GetDashboardVolumeParams{Period: period, StartDate: startDate, EndDate: endDate})

	return readDashboard[models.TracerDashboardVolume](operation, resp, err, tracerDashboardSeriesRequired, tracerDashboardVolumeLists)
}

// GetTopRules returns up to ten rules, ordered by how often they matched
// inside a window, each with its matches, executions, detection rate and mean
// latency.
//
//   - The window is sent as given. Its zero value sends no window, and the
//     server answers for its default, the last 30 days. Period ("7d", "30d" or
//     "90d") and the dates are mutually exclusive; a date is RFC3339,
//     "yyyy-mm-dd" or "yyyy-mm-dd hh:mm:ss" (the last two in UTC).
//   - A window with Period and a date, or with only one date, is refused here
//     with a validation error, before any request. Any other window goes to
//     the server, which refuses an unknown period with 400 and code 0498 (a
//     malformed date or more than 90 days is refused the same way on the
//     ledger; not captured on the Tracer).
//   - The rules come in the order the server sent them. DetectionRate is a
//     proportion between 0 and 1. ProductType is nil when the server does not
//     send it.
//   - The server sends the answer with Cache-Control max-age=60, so it may be up
//     to 60 seconds old; UpdatedAt is the instant the server stamped on it.
//   - A 2xx missing rules, windowStart, windowEnd or updatedAt (or carrying one
//     other than rules as null) is refused with a response-decode error and a
//     nil result, as is an empty body, null or {}. A null rules list is
//     delivered as a nil slice.
//   - A server refusal is returned with its status and code, and a 503 is
//     retried by the default read retry policy.
func (f *tracerDashboardsFacade) GetTopRules(ctx context.Context, window models.DashboardWindow) (*models.TracerDashboardTopRules, error) {
	const operation = "TracerDashboards.GetTopRules"

	if err := validateDashboardWindow(operation, window); err != nil {
		return nil, err
	}

	period, startDate, endDate := dashboardWindowParams(window)

	//nolint:bodyclose // readDashboard drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetDashboardTopRules(ctx,
		&gentracer.GetDashboardTopRulesParams{Period: period, StartDate: startDate, EndDate: endDate})

	return readDashboard[models.TracerDashboardTopRules](operation, resp, err, tracerDashboardSeriesRequired, tracerDashboardTopRulesLists)
}

// GetFraudTypes returns the flagged validations (decided DENY or REVIEW) of a
// window, broken down by payment scheme: the ten schemes that flag most, plus
// one OTHER slice summing the rest, and the total flagged.
//
//   - The window is sent as given. Its zero value sends no window, and the
//     server answers for its default, the last 30 days. Period ("7d", "30d" or
//     "90d") and the dates are mutually exclusive; a date is RFC3339,
//     "yyyy-mm-dd" or "yyyy-mm-dd hh:mm:ss" (the last two in UTC).
//   - A window with Period and a date, or with only one date, is refused here
//     with a validation error, before any request. Any other window goes to
//     the server, which refuses an unknown period with 400 and code 0498 (a
//     malformed date or more than 90 days is refused the same way on the
//     ledger; not captured on the Tracer).
//   - Percentage is a proportion between 0 and 1 despite its name: 1 means
//     all of the flagged traffic, and it is delivered as the server sent it.
//   - The server sends the answer with Cache-Control max-age=60, so it may be up
//     to 60 seconds old; UpdatedAt is the instant the server stamped on it.
//   - A 2xx missing types, totalFlagged, windowStart, windowEnd or updatedAt (or
//     carrying one other than types as null) is refused with a response-decode
//     error and a nil result, as is an empty body, null or {}. A null types
//     list is delivered as a nil slice.
//   - A server refusal is returned with its status and code, and a 503 is
//     retried by the default read retry policy.
func (f *tracerDashboardsFacade) GetFraudTypes(ctx context.Context, window models.DashboardWindow) (*models.TracerDashboardFraudTypes, error) {
	const operation = "TracerDashboards.GetFraudTypes"

	if err := validateDashboardWindow(operation, window); err != nil {
		return nil, err
	}

	period, startDate, endDate := dashboardWindowParams(window)

	//nolint:bodyclose // readDashboard drains and closes the body via readRawResponse.
	resp, err := f.tracer.GetDashboardFraudTypes(ctx,
		&gentracer.GetDashboardFraudTypesParams{Period: period, StartDate: startDate, EndDate: endDate})

	return readDashboard[models.TracerDashboardFraudTypes](operation, resp, err, tracerDashboardFraudTypesRequired, tracerDashboardFraudTypesLists)
}
