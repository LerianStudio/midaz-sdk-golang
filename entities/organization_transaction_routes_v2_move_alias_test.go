// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

const (
	moveAliasSourceID = "01a23816-8855-7a3e-8b1d-5c2f0e9d7a10"
	moveAliasPath     = organizationTransactionRoutesPath + "/" + capturedTransactionRouteID + "/alias"
)

// moveAliasMovedJSON is the answer of a move that changed the name: the source
// lost its alias, the receiving route holds it.
const moveAliasMovedJSON = `{"moved":true,` +
	`"from":{"id":"` + moveAliasSourceID + `","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"Old","createdAt":"2026-12-02T18:48:50Z","updatedAt":"2026-12-02T18:50:00Z","deletedAt":null},` +
	`"to":{"id":"` + capturedTransactionRouteID + `","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"New","alias":"pix_out","createdAt":"2026-12-02T18:48:50Z","updatedAt":"2026-12-02T18:50:00Z","deletedAt":null}}`

func newMoveAliasInput() *models.MoveTransactionRouteAliasInput {
	return &models.MoveTransactionRouteAliasInput{Alias: "pix_out", FromTransactionRouteID: uuid.MustParse(moveAliasSourceID)}
}

func TestOrganizationTransactionRoutesV2_MoveAlias(t *testing.T) {
	const wantBody = `{"alias":"pix_out","fromTransactionRouteId":"` + moveAliasSourceID + `"}`

	var method, path, body string

	srv := routeWriteServer(t, &method, &path, &body, "application/json", http.StatusOK, moveAliasMovedJSON)

	got, err := newOrgTransactionRoutesFacade(t, srv, false).MoveAlias(context.Background(), capturedRoutesOrgID, capturedTransactionRouteID, newMoveAliasInput())
	if err != nil {
		t.Fatalf("MoveAlias: %v", err)
	}

	if method != http.MethodPatch || path != moveAliasPath || body != wantBody {
		t.Fatalf("req = %s %s %s, want PATCH %s %s", method, path, body, moveAliasPath, wantBody)
	}

	if !got.Moved || got.From.ID.String() != moveAliasSourceID || got.From.Alias != "" ||
		got.To.ID.String() != capturedTransactionRouteID || got.To.Alias != "pix_out" {
		t.Fatalf("result = %+v, want moved=true, source without alias, receiving route holding pix_out", got)
	}
}

func TestOrganizationTransactionRoutesV2_MoveAlias_Idempotency(t *testing.T) {
	for _, policy := range linkIdempotencyPolicies() {
		t.Run(policy.name, func(t *testing.T) {
			var calls atomic.Int32

			rec, srv := newAPServerFunc(t, func(*http.Request) (int, string) {
				if calls.Add(1) == 1 {
					return http.StatusServiceUnavailable, ""
				}

				return http.StatusOK, moveAliasMovedJSON
			})
			routes := retryingV2Services(t, srv, policy.enable).OrganizationTransactionRoutes
			got, err := routes.MoveAlias(policy.ctx, capturedRoutesOrgID, capturedTransactionRouteID, newMoveAliasInput())
			requests := rec.all()
			require.NotEmpty(t, requests)
			keys := requests[0].header.Values(idempotencyHeader)
			require.True(t, policy.keysOK(keys), policy.want)

			if len(keys) == 0 {
				require.Len(t, requests, 1)
				require.Equal(t, http.StatusServiceUnavailable, sdkerrors.GetStatusCode(err))

				return
			}

			require.NoError(t, err)
			require.NotNil(t, got)
			require.True(t, got.Moved)
			require.Len(t, requests, 2)
			require.Equal(t, requests[0].body, requests[1].body)
			require.Equal(t, keys, requests[1].header.Values(idempotencyHeader))
		})
	}
}

func TestOrganizationTransactionRoutesV2_MoveAlias_InvalidInputBeforeIO(t *testing.T) {
	src := uuid.MustParse(moveAliasSourceID)

	for _, tt := range []struct {
		name, orgID, id string
		input           *models.MoveTransactionRouteAliasInput
	}{
		{"nil input", capturedRoutesOrgID, capturedTransactionRouteID, nil},
		{"empty alias", capturedRoutesOrgID, capturedTransactionRouteID, &models.MoveTransactionRouteAliasInput{FromTransactionRouteID: src}},
		{"alias with a space", capturedRoutesOrgID, capturedTransactionRouteID, &models.MoveTransactionRouteAliasInput{Alias: "pix out", FromTransactionRouteID: src}},
		{"nil source", capturedRoutesOrgID, capturedTransactionRouteID, &models.MoveTransactionRouteAliasInput{Alias: "pix_out"}},
		{"empty org", "", capturedTransactionRouteID, newMoveAliasInput()},
		{"empty route", capturedRoutesOrgID, "", newMoveAliasInput()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32

			srv := countingServer(t, &requests, http.StatusOK, moveAliasMovedJSON)

			if _, err := newOrgTransactionRoutesFacade(t, srv, true).MoveAlias(context.Background(), tt.orgID, tt.id, tt.input); err == nil {
				t.Fatal("err = nil, want a validation error")
			}

			if got := requests.Load(); got != 0 {
				t.Fatalf("requests = %d, want 0", got)
			}
		})
	}
}
