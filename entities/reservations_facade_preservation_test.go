// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// reservationsPreservationCase is one Reservations method with the request it
// sent before the facade was deprecated, recorded from the wire, the body a
// Tracer that still serves the route answers with, and the error message the
// SDK returned for a Tracer from 4.2.0 on, which answers 404 for the route.
type reservationsPreservationCase struct {
	name     string
	path     string
	body     string
	response string
	err404   string
	call     func(context.Context, *reservationsFacade) (any, error)
	check    func(t *testing.T, got any)
}

func reservationsPreservationCases() []reservationsPreservationCase {
	const (
		reserveBody = `{"transactionId":"` + reserveTxID + `","requestId":"` + valRequestID + `",` +
			`"amount":"` + bigMoney + `","asset":"USD","transactionTimestamp":"2026-01-01T00:00:00Z"}`
		reservationPath = "/v1/reservations/" + reservationID
		transactionPath = "/v1/reservations/transaction/" + reserveTxID
		err404Prefix    = "not_found error: API returned non-JSON error response with status code 404 and body length "
	)

	return []reservationsPreservationCase{
		{
			name: "Reserve", path: "/v1/reservations", body: reserveBody,
			response: reserveResponseJSON(), err404: err404Prefix + "28",
			call: func(ctx context.Context, f *reservationsFacade) (any, error) {
				return f.Reserve(ctx, validReserveInput())
			},
			check: func(t *testing.T, got any) {
				t.Helper()
				r, ok := got.(*models.ReserveResponse)
				if !ok || r.TransactionID != reserveTxID || r.Denied ||
					len(r.ReservationIDs) != 2 || r.ReservationIDs[0] != reserveResID1 || r.ReservationIDs[1] != reserveResID2 {
					t.Fatalf("Reserve = %#v", got)
				}
			},
		},
		{
			name: "Confirm", path: reservationPath + "/confirm",
			response: `{"reservationId":"` + reservationID + `","status":"CONFIRMED"}`, err404: err404Prefix + "73",
			call: func(ctx context.Context, f *reservationsFacade) (any, error) { return f.Confirm(ctx, reservationID) },
			check: func(t *testing.T, got any) {
				t.Helper()
				if r, ok := got.(*models.ReservationActionResponse); !ok || r.ReservationID != reservationID || r.Status != "CONFIRMED" {
					t.Fatalf("Confirm = %#v", got)
				}
			},
		},
		{
			name: "Release", path: reservationPath + "/release",
			response: `{"reservationId":"` + reservationID + `","status":"RELEASED"}`, err404: err404Prefix + "73",
			call: func(ctx context.Context, f *reservationsFacade) (any, error) { return f.Release(ctx, reservationID) },
			check: func(t *testing.T, got any) {
				t.Helper()
				if r, ok := got.(*models.ReservationActionResponse); !ok || r.ReservationID != reservationID || r.Status != "RELEASED" {
					t.Fatalf("Release = %#v", got)
				}
			},
		},
		{
			name: "ConfirmByTransaction", path: transactionPath + "/confirm",
			response: `{"transactionId":"` + reserveTxID + `","status":"CONFIRMED","flipped":2}`, err404: err404Prefix + "85",
			call: func(ctx context.Context, f *reservationsFacade) (any, error) {
				return f.ConfirmByTransaction(ctx, reserveTxID)
			},
			check: func(t *testing.T, got any) {
				t.Helper()
				if r, ok := got.(*models.TransactionActionResponse); !ok || r.TransactionID != reserveTxID || r.Status != "CONFIRMED" || r.Flipped != 2 {
					t.Fatalf("ConfirmByTransaction = %#v", got)
				}
			},
		},
		{
			name: "ReleaseByTransaction", path: transactionPath + "/release",
			response: `{"transactionId":"` + reserveTxID + `","status":"RELEASED","flipped":3}`, err404: err404Prefix + "85",
			call: func(ctx context.Context, f *reservationsFacade) (any, error) {
				return f.ReleaseByTransaction(ctx, reserveTxID)
			},
			check: func(t *testing.T, got any) {
				t.Helper()
				if r, ok := got.(*models.TransactionActionResponse); !ok || r.TransactionID != reserveTxID || r.Status != "RELEASED" || r.Flipped != 3 {
					t.Fatalf("ReleaseByTransaction = %#v", got)
				}
			},
		},
	}
}

// TestReservationsFacade_PreservedAfterDeprecation pins that deprecating the
// facade changed no behavior: each of the five methods sends the same method,
// path and body as before, decodes a Tracer that serves the route as before, and
// returns the same *errors.Error as before against a Tracer that answers 404 for
// the route, with one request and no version check in front of it.
//
//nolint:revive // cognitive-complexity: five methods times two servers, each subtest checking request, result and error; the complexity is the table, not branching logic. Matches the repo's per-test convention.
func TestReservationsFacade_PreservedAfterDeprecation(t *testing.T) {
	for _, tc := range reservationsPreservationCases() {
		for _, served := range []bool{true, false} {
			name := tc.name + "/route served"
			if !served {
				name = tc.name + "/route removed"
			}

			t.Run(name, func(t *testing.T) {
				var (
					requests     int
					method, path string
					body         []byte
				)
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					requests++
					method, path = r.Method, r.URL.Path
					body, _ = io.ReadAll(r.Body)

					if !served {
						w.Header().Set("Content-Type", "text/plain; charset=utf-8")
						w.WriteHeader(http.StatusNotFound)
						_, _ = w.Write([]byte("Cannot " + r.Method + " " + r.URL.Path))

						return
					}

					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(tc.response))
				}))
				defer srv.Close()

				got, err := tc.call(context.Background(), newTestReservationsFacade(t, srv))

				if requests != 1 || method != http.MethodPost || path != tc.path || !bytes.Equal(body, []byte(tc.body)) {
					t.Fatalf("request = %d x %s %s body %q, want 1 x POST %s body %q", requests, method, path, body, tc.path, tc.body)
				}

				if served {
					if err != nil {
						t.Fatalf("%s: %v", tc.name, err)
					}
					tc.check(t, got)

					return
				}

				var sdkErr *sdkerrors.Error
				if !errors.As(err, &sdkErr) || !sdkerrors.IsNotFoundError(err) || err.Error() != tc.err404 {
					t.Fatalf("err = %T %v, want *errors.Error not found %q", err, err, tc.err404)
				}
				if status, ok := sdkerrors.ActualHTTPStatus(err); !ok || status != http.StatusNotFound {
					t.Fatalf("upstream status = %d (%v), want 404", status, ok)
				}
			})
		}
	}
}
