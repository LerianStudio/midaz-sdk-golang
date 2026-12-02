// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
)

// dashboardsV2Facade serves the /v2 ledger dashboard reads: the current
// position per asset, the transaction metrics of a window and the daily volume
// series of a window.
//
// It reads the same dashboards as [dashboardsFacade], which serves them over
// /v1: deprecated on the server and still served. The answers, the window and
// the refusals are the same on both versions; only the error shape differs
// (application/problem+json here, the legacy shape on /v1), and both decode
// into an error carrying the status and the Midaz code.
//
// Amounts never pass through a float: they decode into shopspring decimals, per
// asset, and are never summed across assets. The public surface stays models.*
// + *errors.Error; the generated types never leak.
type dashboardsV2Facade struct {
	ledger *genledger.ClientWithResponses
}

// newDashboardsV2Facade wires the facade over a ledger plane client.
func newDashboardsV2Facade(ledger *genledger.ClientWithResponses) *dashboardsV2Facade {
	return &dashboardsV2Facade{ledger: ledger}
}

// GetAssets returns the current position of a ledger in each asset: how many
// accounts hold it and the summed available and on-hold amounts.
//
//   - It is the position now, read from the balances, and takes no window: the
//     request carries no query parameter.
//   - Amounts are exact decimals per asset and are never summed across assets.
//   - A ledger without balances, or one that does not exist, answers with no
//     positions, not an error.
//   - The server sends the answer with Cache-Control max-age=60, so it may be up
//     to 60 seconds old; UpdatedAt says when it was computed.
//   - A 2xx without assets or updatedAt (an empty body, null, {}, or an object
//     missing either, or carrying updatedAt as null) is refused with a
//     response-decode error and a nil result. A null assets list is delivered
//     as a nil slice.
//   - A server refusal is returned with its status and Midaz code, and a 503 is
//     retried by the default read retry policy.
func (f *dashboardsV2Facade) GetAssets(ctx context.Context, orgID, ledgerID string) (*models.LedgerDashboardAssets, error) {
	const operation = "V2.Dashboards.GetAssets"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readDashboard drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetLedgerDashboardAssetsV2(ctx, orgID, ledgerID)

	return readDashboard[models.LedgerDashboardAssets](operation, resp, err, dashboardAssetsRequired, dashboardAssetsLists)
}

// GetMetrics returns the transactions of a ledger inside a window: the total,
// the count per status, and the settled volume and the reversals per asset.
//
//   - The window is sent as given. Its zero value sends no window, and the
//     server answers for its default, the last 30 days. Period ("7d", "30d" or
//     "90d") and the dates are mutually exclusive; a date is RFC3339,
//     "yyyy-mm-dd" or "yyyy-mm-dd hh:mm:ss" (the last two in UTC).
//   - A window with Period and a date, or with only one date, is refused here
//     with a validation error, before any request. Any other invalid window (an
//     unknown period, a malformed date, more than 90 days) is refused by the
//     server with 400 and code 0498.
//   - VolumeByAsset is the gross settled volume, reversal legs included;
//     ReversalsByAsset is the part of it made of reversals. Amounts are exact
//     decimals per asset and are never summed across assets.
//   - A ledger that does not exist answers zeros and empty lists, not an error.
//   - The server sends the answer with Cache-Control max-age=60, so it may be up
//     to 60 seconds old; UpdatedAt says when it was computed.
//   - A 2xx missing total, byStatus, volumeByAsset, reversalsByAsset,
//     windowStart, windowEnd or updatedAt (or carrying one other than the lists
//     as null) is refused with a response-decode error and a nil result. A null
//     list is delivered as a nil slice, and zeros are delivered.
//   - A server refusal is returned with its status and Midaz code, and a 503 is
//     retried by the default read retry policy.
func (f *dashboardsV2Facade) GetMetrics(ctx context.Context, orgID, ledgerID string, window models.DashboardWindow) (*models.LedgerDashboardMetrics, error) {
	const operation = "V2.Dashboards.GetMetrics"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if err := validateDashboardWindow(operation, window); err != nil {
		return nil, err
	}

	period, startDate, endDate := dashboardWindowParams(window)

	//nolint:bodyclose // readDashboard drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetLedgerDashboardMetricsV2(ctx, orgID, ledgerID,
		&genledger.GetLedgerDashboardMetricsV2Params{Period: period, StartDate: startDate, EndDate: endDate})

	return readDashboard[models.LedgerDashboardMetrics](operation, resp, err, dashboardMetricsRequired, dashboardMetricsLists)
}

// GetVolume returns the daily series of the transactions of a ledger inside a
// window: per day, the number of transactions and the settled volume per asset.
//
//   - The window is sent as given. Its zero value sends no window, and the
//     server answers for its default, the last 30 days. Period ("7d", "30d" or
//     "90d") and the dates are mutually exclusive; a date is RFC3339,
//     "yyyy-mm-dd" or "yyyy-mm-dd hh:mm:ss" (the last two in UTC).
//   - A window with Period and a date, or with only one date, is refused here
//     with a validation error, before any request. Any other invalid window (an
//     unknown period, a malformed date, more than 90 days) is refused by the
//     server with 400 and code 0498.
//   - The series has one point per UTC day the window touches, days without
//     transactions included, in the order the server sent them. The window is
//     not aligned to midnight, so it may answer one point more than the period
//     (eight points for 7d).
//   - The volume is gross, reversal legs included. Amounts are exact decimals
//     per asset and are never summed across assets.
//   - The server sends the answer with Cache-Control max-age=60, so it may be up
//     to 60 seconds old; UpdatedAt says when it was computed.
//   - A 2xx missing points, windowStart, windowEnd or updatedAt (or carrying one
//     other than points as null) is refused with a response-decode error and a
//     nil result. A null points list is delivered as a nil slice.
//   - A server refusal is returned with its status and Midaz code, and a 503 is
//     retried by the default read retry policy.
func (f *dashboardsV2Facade) GetVolume(ctx context.Context, orgID, ledgerID string, window models.DashboardWindow) (*models.LedgerDashboardVolume, error) {
	const operation = "V2.Dashboards.GetVolume"

	if err := requirePathIDs(operation, "orgID", orgID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if err := validateDashboardWindow(operation, window); err != nil {
		return nil, err
	}

	period, startDate, endDate := dashboardWindowParams(window)

	//nolint:bodyclose // readDashboard drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetLedgerDashboardVolumeV2(ctx, orgID, ledgerID,
		&genledger.GetLedgerDashboardVolumeV2Params{Period: period, StartDate: startDate, EndDate: endDate})

	return readDashboard[models.LedgerDashboardVolume](operation, resp, err, dashboardVolumeRequired, dashboardVolumeLists)
}
