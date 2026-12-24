package models_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// The input carries names the error redactor masks, to pin that the typed
// accessor hands back what the server sent.
const openedChangeRequest = `{"id":"0199a000-0000-7000-8000-000000000001","resource":"limits","operation":"putLimitSubject",` +
	`"targetId":"l1/a1","targetVersion":3,"input":{"path":{"account_id":"a1","limit_id":"l1"},"query":{},"body":{"accountId":"a1","ceiling":"10.00"},"organizationId":"o1"},` +
	`"h":"ab12","state":"PENDING","requester":{"subject":"ana@example.com","kind":"person","origin":"client","signed":true},` +
	`"createdAt":"2026-12-24T10:00:00Z"}`

func openedProblem(code string) []byte {
	return fmt.Appendf(nil, `{"code":%q,"title":"Change Request Opened","status":409,"detail":"not applied","details":{"changeRequest":%s}}`,
		code, openedChangeRequest)
}

func TestChangeRequestFrom(t *testing.T) {
	err := sdkerrors.DecodeProblemJSON(409, openedProblem("0642"), "req-1")

	got, ok := models.ChangeRequestFrom(fmt.Errorf("wrapped: %w", err))
	require.True(t, ok)

	raw, marshalErr := json.Marshal(got)
	require.NoError(t, marshalErr)
	assert.JSONEq(t, openedChangeRequest, string(raw))
}

func TestChangeRequestFrom_NotAnOpenedRequest(t *testing.T) {
	for name, err := range map[string]error{
		"nil":             nil,
		"other code":      sdkerrors.DecodeProblemJSON(409, openedProblem("0645"), ""),
		"no details":      sdkerrors.DecodeProblemJSON(409, []byte(`{"code":"0642","status":409}`), ""),
		"not a sdk error": fmt.Errorf("boom"),
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := models.ChangeRequestFrom(err)
			assert.False(t, ok)
			assert.Nil(t, got)
		})
	}
}

func TestRuleStopMark(t *testing.T) {
	var rule models.Rule

	require.NoError(t, json.Unmarshal([]byte(`{"ruleId":"r1","stop":true}`), &rule))
	assert.True(t, rule.Stop)

	var unmarked models.Rule

	require.NoError(t, json.Unmarshal([]byte(`{"ruleId":"r2"}`), &unmarked))
	assert.False(t, unmarked.Stop)
}

func TestChangeRequest_DecodesDisplayNames(t *testing.T) {
	var got models.ChangeRequest
	require.NoError(t, json.Unmarshal([]byte(`{"requester":{"name":"Ana Souza"},"decidedByName":"Bia Lima"}`), &got))

	assert.Equal(t, "Ana Souza", got.Requester.Name)
	require.NotNil(t, got.DecidedByName)
	assert.Equal(t, "Bia Lima", *got.DecidedByName)
}
