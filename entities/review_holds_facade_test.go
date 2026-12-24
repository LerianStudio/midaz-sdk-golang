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

func TestReviewHoldsFacade_Get(t *testing.T) {
	srv, seen := policyServer(t, 200, `{"pix":true,"str":false}`)

	got, err := newReviewHoldsFacade(newTestTracerClient(t, srv)).Get(context.Background())
	require.NoError(t, err)
	assert.Equal(t, &models.ReviewHoldRails{Pix: true}, got)
	assert.Equal(t, []policySeenRequest{{"GET", "/v1/review-holds", "", ""}}, seen())
}

// A rail left unset keeps its value, so it must not reach the wire; false must.
func TestReviewHoldsFacade_Update(t *testing.T) {
	srv, seen := policyServer(t, 200, `{"pix":false,"str":true}`)
	off := false

	got, err := newReviewHoldsFacade(newTestTracerClient(t, srv)).
		Update(context.Background(), &models.UpdateReviewHoldsInput{Pix: &off})
	require.NoError(t, err)
	assert.Equal(t, &models.ReviewHoldRails{Str: true}, got)
	assert.Equal(t, []policySeenRequest{{"PATCH", "/v1/review-holds", "", `{"pix":false}`}}, seen())
}

func TestReviewHoldsFacade_UpdateRefusesAnEmptyChange(t *testing.T) {
	srv, seen := policyServer(t, 200, `{"pix":false,"str":false}`)
	facade := newReviewHoldsFacade(newTestTracerClient(t, srv))

	for _, input := range []*models.UpdateReviewHoldsInput{nil, {}} {
		_, err := facade.Update(context.Background(), input)
		require.Error(t, err)
		assert.True(t, sdkerrors.IsValidationError(err), "got %v", err)
	}

	assert.Empty(t, seen())
}

func TestReviewHoldsFacade_UpdateReturnsTheOpenedChangeRequest(t *testing.T) {
	srv, _ := policyServer(t, 409, `{"code":"0642","title":"Change Request Opened","status":409,"detail":"not applied",`+
		`"details":{"changeRequest":{"id":"`+changeRequestID+`","resource":"reviewHold","operation":"updateReviewHolds",`+
		`"state":"PENDING","requester":{"subject":"ana","name":"Ana Souza","kind":"person","origin":"client","signed":false}}}}`)
	on := true

	_, err := newReviewHoldsFacade(newTestTracerClient(t, srv)).
		Update(context.Background(), &models.UpdateReviewHoldsInput{Str: &on})
	require.True(t, sdkerrors.IsTracerChangeRequestOpened(err), "got %v", err)

	got, ok := models.ChangeRequestFrom(err)
	require.True(t, ok)
	assert.Equal(t, models.ApprovalResourceReviewHold, got.Resource)
	assert.Equal(t, "Ana Souza", got.Requester.Name)
}
