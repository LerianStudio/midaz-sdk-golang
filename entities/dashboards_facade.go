// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/genledger"
	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// dashboardsFacade serves the /v1 ledger dashboard reads: the current position
// per asset, the transaction metrics of a window and the daily volume series of
// a window.
//
// /v1 is deprecated on the server and still served; [dashboardsV2Facade] reads
// the same dashboards over /v2.
//
// Amounts never pass through a float: they decode into shopspring decimals, per
// asset, and are never summed across assets. The public surface stays models.*
// + *errors.Error; the generated types never leak.
type dashboardsFacade struct {
	ledger *genledger.ClientWithResponses
}

// newDashboardsFacade wires the facade over a ledger plane client.
func newDashboardsFacade(ledger *genledger.ClientWithResponses) *dashboardsFacade {
	return &dashboardsFacade{ledger: ledger}
}

// The top-level fields each dashboard read requires before its answer is
// delivered, taken from the required list of the contract. A required name must
// be present and not null; a list name must be present, and null is accepted.
var (
	dashboardAssetsRequired  = []string{"updatedAt"}
	dashboardAssetsLists     = []string{"assets"}
	dashboardMetricsRequired = []string{"total", "byStatus", "windowStart", "windowEnd", "updatedAt"}
	dashboardMetricsLists    = []string{"volumeByAsset", "reversalsByAsset"}
	dashboardVolumeRequired  = []string{"windowStart", "windowEnd", "updatedAt"}
	dashboardVolumeLists     = []string{"points"}
)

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
func (f *dashboardsFacade) GetAssets(ctx context.Context, organizationID, ledgerID string) (*models.LedgerDashboardAssets, error) {
	const operation = "Dashboards.GetAssets"

	if err := requirePathIDs(operation, "organizationID", organizationID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	//nolint:bodyclose // readDashboard drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetLedgerDashboardAssets(ctx, organizationID, ledgerID)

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
func (f *dashboardsFacade) GetMetrics(ctx context.Context, organizationID, ledgerID string, window models.DashboardWindow) (*models.LedgerDashboardMetrics, error) {
	const operation = "Dashboards.GetMetrics"

	if err := requirePathIDs(operation, "organizationID", organizationID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if err := validateDashboardWindow(operation, window); err != nil {
		return nil, err
	}

	period, startDate, endDate := dashboardWindowParams(window)

	//nolint:bodyclose // readDashboard drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetLedgerDashboardMetrics(ctx, organizationID, ledgerID,
		&genledger.GetLedgerDashboardMetricsParams{Period: period, StartDate: startDate, EndDate: endDate})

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
func (f *dashboardsFacade) GetVolume(ctx context.Context, organizationID, ledgerID string, window models.DashboardWindow) (*models.LedgerDashboardVolume, error) {
	const operation = "Dashboards.GetVolume"

	if err := requirePathIDs(operation, "organizationID", organizationID, "ledgerID", ledgerID); err != nil {
		return nil, err
	}

	if err := validateDashboardWindow(operation, window); err != nil {
		return nil, err
	}

	period, startDate, endDate := dashboardWindowParams(window)

	//nolint:bodyclose // readDashboard drains and closes the body via readRawResponse.
	resp, err := f.ledger.GetLedgerDashboardVolume(ctx, organizationID, ledgerID,
		&genledger.GetLedgerDashboardVolumeParams{Period: period, StartDate: startDate, EndDate: endDate})

	return readDashboard[models.LedgerDashboardVolume](operation, resp, err, dashboardVolumeRequired, dashboardVolumeLists)
}

// validateDashboardWindow refuses an ambiguous window before the request leaves
// the SDK: Period together with any date, or exactly one of the two dates. The
// fields are compared with the empty string only. Every other value, an
// unknown period, a malformed date or a window longer than 90 days included,
// goes to the server, which refuses it with code 0498.
func validateDashboardWindow(operation string, window models.DashboardWindow) error {
	hasStart := window.StartDate != ""
	hasEnd := window.EndDate != ""

	if window.Period != "" && (hasStart || hasEnd) {
		return errors.NewValidationError(operation, "ambiguous dashboard window",
			stderrors.New("a Period cannot be combined with a StartDate or an EndDate"))
	}

	if hasStart != hasEnd {
		return errors.NewValidationError(operation, "ambiguous dashboard window",
			stderrors.New("a StartDate needs an EndDate and an EndDate needs a StartDate"))
	}

	return nil
}

// dashboardWindowParams renders a window into the period, start_date and
// end_date values of the generated params. An empty field stays nil, so it is
// left out of the query; a set field is sent exactly as given.
func dashboardWindowParams(window models.DashboardWindow) (*string, *string, *string) {
	var period, startDate, endDate *string

	if window.Period != "" {
		period = strPtr(window.Period)
	}

	if window.StartDate != "" {
		startDate = strPtr(window.StartDate)
	}

	if window.EndDate != "" {
		endDate = strPtr(window.EndDate)
	}

	return period, startDate, endDate
}

// readDashboard reads a dashboard answer through decodeOne and then refuses a
// 2xx object that lacks a top-level field the contract requires, as
// readBalanceTotals does for the totals.
//
// decodeOne already refuses an empty body, null and {}, but any other object
// without the expected fields decodes into zero counts, zero instants and no
// items with a nil error: a dashboard the server never stated. Each name in
// required must be present and not null; each name in lists must be present,
// and null is accepted, because the contract declares the lists as array or
// null. Only the top level is checked, not the fields of the list items.
func readDashboard[T any](operation string, resp *http.Response, err error, required, lists []string) (*T, error) {
	//nolint:bodyclose // readRawResponse closes resp.Body via defer before returning.
	httpResp, body, err := readRawResponse(resp, err)
	if err != nil {
		return nil, transportErr(operation, err)
	}

	out, err := decodeOne[T](operation, httpResp.StatusCode, body, httpResp)
	if err != nil {
		return nil, err
	}

	var fields map[string]json.RawMessage

	// decodeOne has already unmarshalled body into a struct, so body is a valid
	// JSON object and unmarshals into a map: this error path is defensive and
	// cannot be reached by a body decodeOne accepted. It still reports a
	// response-decode error rather than dropping the error.
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, errors.NewResponseDecodeError(operation, httpResp.StatusCode, err)
	}

	missing := make([]string, 0, len(required)+len(lists))

	for _, name := range required {
		value, ok := fields[name]
		if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			missing = append(missing, name)
		}
	}

	for _, name := range lists {
		if _, ok := fields[name]; !ok {
			missing = append(missing, name)
		}
	}

	if len(missing) > 0 {
		return nil, errors.NewResponseDecodeError(operation, httpResp.StatusCode,
			fmt.Errorf("2xx response carried an incomplete dashboard: missing %s", strings.Join(missing, ", ")))
	}

	return out, nil
}
