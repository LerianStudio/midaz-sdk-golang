// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

const (
	changeRequestID   = "0199a000-0000-7000-8000-000000000001"
	changeRequestBody = `{"id":"` + changeRequestID + `","resource":"policies","operation":"publishPolicy","targetId":"` + policyID + `",` +
		`"targetVersion":2,"input":{"path":{"policy_id":"` + policyID + `"},"query":{},"body":null},"h":"ab12",` +
		`"pins":{"rules":[{"ruleId":"` + ruleID + `","version":4,"position":1}],"limits":[]},"state":"REJECTED",` +
		`"requester":{"subject":"ana","kind":"person","origin":"client","signed":false},` +
		`"decidedBy":"bia","decidedAt":"2026-12-24T11:00:00Z","createdAt":"2026-12-24T10:00:00Z"}`
)

func TestApprovalSettingsFacade_Get(t *testing.T) {
	srv, seen := policyServer(t, 200, `{"rules":true,"limits":false,"policies":false,"bindings":true,"reviewHold":false}`)

	got, err := newApprovalSettingsFacade(newTestTracerClient(t, srv)).Get(context.Background())
	require.NoError(t, err)
	assert.Equal(t, &models.ApprovalSettings{Rules: true, Bindings: true}, got)
	assert.Equal(t, []policySeenRequest{{"GET", "/v1/approval-settings", "", ""}}, seen())
}

func TestChangeRequestsFacade_Get(t *testing.T) {
	srv, seen := policyServer(t, 200, changeRequestBody)

	got, err := newChangeRequestsFacade(newTestTracerClient(t, srv)).Get(context.Background(), changeRequestID)
	require.NoError(t, err)
	assert.Equal(t, changeRequestID, got.ID)
	assert.Equal(t, models.ChangeRequestRejected, got.State)
	assert.Equal(t, "bia", *got.DecidedBy)
	assert.Equal(t, int64(4), got.Pins.Rules[0].Version)
	assert.Equal(t, []policySeenRequest{{"GET", "/v1/change-requests/" + changeRequestID, "", ""}}, seen())
}

func TestChangeRequestsFacade_List(t *testing.T) {
	srv, seen := policyServer(t, 200, `{"changeRequests":[`+changeRequestBody+`],"hasMore":true,"nextCursor":"next"}`)

	page, err := newChangeRequestsFacade(newTestTracerClient(t, srv)).List(context.Background(), models.ChangeRequestsListOpts{
		CursorListOpts: models.CursorListOpts{Limit: 5, Cursor: "c0"},
		State:          models.ChangeRequestPending,
		Resource:       models.ApprovalResourceLimits,
	})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	assert.Equal(t, "next", page.Pagination.NextCursor)
	assert.Equal(t, []policySeenRequest{{"GET", "/v1/change-requests", "state=PENDING&resource=limits&limit=5&cursor=c0", ""}}, seen())
}

func TestChangeRequestsFacade_ListRefusesWhatTheRouteDoesNotRead(t *testing.T) {
	srv, seen := policyServer(t, 200, `{}`)
	facade := newChangeRequestsFacade(newTestTracerClient(t, srv))

	for _, opts := range []models.CursorListOpts{{StartDate: "2026-12-01"}, {SortDirection: "asc"}} {
		_, err := facade.List(context.Background(), models.ChangeRequestsListOpts{CursorListOpts: opts})
		require.Error(t, err)
	}

	assert.Empty(t, seen())
}

// A covered write that became a change request comes back as the typed error
// carrying the request, on every response path a facade uses.
func TestCoveredWrites_ReturnTheOpenedChangeRequest(t *testing.T) {
	srv, _ := policyServer(t, 409, `{"code":"0642","title":"Change Request Opened","status":409,"detail":"not applied",`+
		`"details":{"changeRequest":`+changeRequestBody+`}}`)
	tracer := newTestTracerClient(t, srv)
	ctx := context.Background()

	rules, limits := newRulesFacade(tracer, false), newLimitsFacade(tracer, false)
	policies, bindings := newPoliciesFacade(tracer, false), newBindingsFacade(tracer, false)

	for name, write := range map[string]func() error{
		"rules activate": func() error { _, err := rules.Activate(ctx, ruleID); return err },
		"rules delete":   func() error { return rules.Delete(ctx, ruleID) },
		"limits subject": func() error { return limits.DeleteSubject(ctx, policyID, ruleID, "") },
		"policy publish": func() error { _, err := policies.Publish(ctx, policyID, 2); return err },
		"binding reorder": func() error {
			_, err := bindings.Reorder(ctx, &models.ReorderBindingsInput{LedgerID: policyID, PolicyID: policyID, BindingIDs: []string{ruleID}})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := write()
			require.True(t, sdkerrors.IsTracerChangeRequestOpened(err), "got %v", err)

			got, ok := models.ChangeRequestFrom(err)
			require.True(t, ok)
			assert.Equal(t, changeRequestID, got.ID)
		})
	}
}
