// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package errors

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestErrorDecoder covers the decode of BOTH live server error shapes into
// *Error — the RFC 9457 problem+json envelope (/v2 + Tracer) and the legacy /v1
// shape (code/message/title/entityType/fields) — including field mapping,
// retryability keyed on Status, and the Code suffix override the status cannot
// express.
func TestErrorDecoder(t *testing.T) {
	tests := []struct {
		name           string
		httpStatus     int
		body           string
		wantCategory   ErrorCategory
		wantAPICode    string
		wantTitle      string
		wantMessage    string
		wantEntityType string
		wantStatus     int
		wantRetryable  bool
		wantFields     []string
		checkDetails   func(t *testing.T, e *Error)
	}{
		{
			name:       "422 unprocessable without errors[] is non-retryable",
			httpStatus: http.StatusUnprocessableEntity,
			body: `{
				"code":"LEDGER-0042",
				"title":"Unprocessable",
				"detail":"business rule violated",
				"status":422
			}`,
			wantCategory:  CategoryUnprocessable,
			wantAPICode:   "LEDGER-0042",
			wantTitle:     "Unprocessable",
			wantMessage:   "business rule violated",
			wantStatus:    422,
			wantRetryable: false,
		},
		{
			name:       "503 service unavailable is retryable by status",
			httpStatus: http.StatusServiceUnavailable,
			body: `{
				"code":"LEDGER-9999",
				"title":"Service Unavailable",
				"detail":"upstream is down",
				"status":503
			}`,
			wantCategory:  CategoryNetwork,
			wantAPICode:   "LEDGER-9999",
			wantTitle:     "Service Unavailable",
			wantStatus:    503,
			wantRetryable: true,
		},
		{
			name:       "errors[] maps to field-errors",
			httpStatus: http.StatusBadRequest,
			body: `{
				"code":"LEDGER-0001",
				"title":"Validation failed",
				"detail":"invalid payload",
				"status":400,
				"errors":[
					{"location":"body.name","message":"is required"},
					{"location":"path.id","message":"malformed"}
				]
			}`,
			wantCategory:  CategoryValidation,
			wantAPICode:   "LEDGER-0001",
			wantTitle:     "Validation failed",
			wantStatus:    400,
			wantRetryable: false,
			wantFields:    []string{"body.name", "path.id"},
			checkDetails: func(t *testing.T, e *Error) {
				t.Helper()
				fieldErrs, ok := e.Details["errors"].([]any)
				require.True(t, ok, "Details[errors] should be a slice")
				require.Len(t, fieldErrs, 2)
			},
		},
		{
			name:       "code suffix 0178 overrides to retryable despite non-retryable status",
			httpStatus: http.StatusUnprocessableEntity,
			body: `{
				"code":"TRACER-0178",
				"title":"Temporarily unavailable",
				"detail":"try again",
				"status":422
			}`,
			wantCategory:  CategoryNetwork,
			wantAPICode:   "TRACER-0178",
			wantStatus:    422,
			wantRetryable: true,
		},
		{
			name: "envelope status wins over divergent transport status for category and retryability",
			// Transport observed 200 (a lie / proxy rewrite); the envelope
			// declares 503. Category and retryability must derive from the
			// envelope's 503 (CategoryNetwork, retryable), not the transport 200.
			httpStatus: http.StatusOK,
			body: `{
				"code":"LEDGER-9999",
				"title":"Service Unavailable",
				"detail":"upstream is down",
				"status":503
			}`,
			wantCategory:  CategoryNetwork,
			wantAPICode:   "LEDGER-9999",
			wantStatus:    503,
			wantRetryable: true,
		},
		{
			name:       "prefixed idempotency code 0084 maps to CodeIdempotency, conflict stays non-retryable",
			httpStatus: http.StatusConflict,
			body: `{
				"code":"LEDGER-0084",
				"title":"Idempotency conflict",
				"detail":"duplicate request",
				"status":409
			}`,
			wantCategory:  CategoryConflict,
			wantAPICode:   "LEDGER-0084",
			wantStatus:    409,
			wantRetryable: false,
			checkDetails: func(t *testing.T, e *Error) {
				t.Helper()
				assert.Equal(t, CodeIdempotency, e.Code, "prefixed 0084 must classify as idempotency")
			},
		},
		{
			name:       "midaz insufficient funds 0018 maps to CodeInsufficientBalance, unprocessable stays non-retryable",
			httpStatus: http.StatusUnprocessableEntity,
			body: `{
				"code":"0018",
				"title":"Insufficient Funds Error",
				"detail":"The transaction could not be completed due to insufficient funds in the account.",
				"status":422
			}`,
			wantCategory:  CategoryUnprocessable,
			wantAPICode:   "0018",
			wantStatus:    422,
			wantRetryable: false,
			checkDetails: func(t *testing.T, e *Error) {
				t.Helper()
				assert.True(t, IsInsufficientBalanceError(e), "0018 must satisfy IsInsufficientBalanceError")
				assert.ErrorIs(t, e, ErrInsufficientBalance, "0018 must match ErrInsufficientBalance")
			},
		},
		{
			name:          "midaz overdraft limit exceeded 0167 reads as insufficient balance",
			httpStatus:    http.StatusUnprocessableEntity,
			body:          `{"code":"0167","title":"Overdraft Limit Exceeded Error","status":422}`,
			wantCategory:  CategoryUnprocessable,
			wantAPICode:   "0167",
			wantStatus:    422,
			wantRetryable: false,
			checkDetails: func(t *testing.T, e *Error) {
				t.Helper()
				assert.True(t, IsInsufficientBalanceError(e), "0167 must satisfy IsInsufficientBalanceError")
			},
		},
		{
			name:          "midaz account ineligibility 0019 maps to CodeAccountEligibility",
			httpStatus:    http.StatusUnprocessableEntity,
			body:          `{"code":"0019","title":"Account Ineligibility Error","status":422}`,
			wantCategory:  CategoryValidation,
			wantAPICode:   "0019",
			wantStatus:    422,
			wantRetryable: false,
			checkDetails: func(t *testing.T, e *Error) {
				t.Helper()
				assert.True(t, IsAccountEligibilityError(e), "0019 must satisfy IsAccountEligibilityError")
				assert.ErrorIs(t, e, ErrAccountEligibility, "0019 must match ErrAccountEligibility")
			},
		},
		{
			name:       "prefixed CRM-0019 is not account ineligibility: 0019 maps on an exact match only",
			httpStatus: http.StatusBadRequest,
			body: `{
				"code":"CRM-0019",
				"title":"Invalid Metadata Query Format",
				"detail":"the metadata query is malformed",
				"status":400
			}`,
			wantCategory:  CategoryValidation,
			wantAPICode:   "CRM-0019",
			wantStatus:    400,
			wantRetryable: false,
			checkDetails: func(t *testing.T, e *Error) {
				t.Helper()
				assert.False(t, IsAccountEligibilityError(e), "a prefixed 0019 must not read as account ineligibility")
			},
		},
		{
			name:          "empty body falls back to http status",
			httpStatus:    http.StatusServiceUnavailable,
			body:          ``,
			wantCategory:  CategoryNetwork,
			wantStatus:    503,
			wantRetryable: true,
		},
		{
			name:          "non-json body falls back to http status",
			httpStatus:    http.StatusUnprocessableEntity,
			body:          `<html>gateway error</html>`,
			wantCategory:  CategoryUnprocessable,
			wantStatus:    422,
			wantRetryable: false,
		},
		{
			// The whole /v1 surface emits this shape (application/json, LegacyError).
			// Before it was decoded, every /v1 error read "API error with status
			// code 400" and dropped the per-field detail entirely.
			name:       "v1 legacy body maps message, entityType and fields",
			httpStatus: http.StatusBadRequest,
			body: `{
					"code":"0065",
					"title":"Invalid Path Parameter",
					"message":"the account id is not a valid UUID",
					"entityType":"Account",
					"fields":{"name":"is required","chartOfAccounts":"unexpected field"}
				}`,
			wantCategory:   CategoryValidation,
			wantAPICode:    "0065",
			wantTitle:      "Invalid Path Parameter",
			wantMessage:    "the account id is not a valid UUID",
			wantEntityType: "Account",
			wantStatus:     400,
			wantRetryable:  false,
			// Sorted, so the slice is deterministic across map iterations.
			wantFields: []string{"chartOfAccounts", "name"},
			checkDetails: func(t *testing.T, e *Error) {
				t.Helper()
				legacyFields, ok := e.Details["fields"].(map[string]any)
				require.True(t, ok, "Details[fields] should carry the raw legacy map")
				assert.Equal(t, "is required", legacyFields["name"])
			},
		},
		{
			name:       "v1 legacy body without fields still carries the message",
			httpStatus: http.StatusConflict,
			body: `{
					"code":"0072",
					"title":"Duplicate Ledger",
					"message":"a ledger with this name already exists"
				}`,
			wantCategory:  CategoryConflict,
			wantAPICode:   "0072",
			wantTitle:     "Duplicate Ledger",
			wantMessage:   "a ledger with this name already exists",
			wantStatus:    409,
			wantRetryable: false,
			checkDetails: func(t *testing.T, e *Error) {
				t.Helper()
				assert.Nil(t, e.Fields, "no fields object means no field-errors")
			},
		},
		{
			// A body carrying both members reads as RFC 9457: "detail" and
			// "errors" win so a server mid-migration is never downgraded.
			name:       "rfc 9457 members win over the legacy ones",
			httpStatus: http.StatusBadRequest,
			body: `{
					"code":"LEDGER-0001",
					"title":"Validation failed",
					"detail":"rfc detail",
					"message":"legacy message",
					"errors":[{"location":"body.name","message":"is required"}],
					"fields":{"legacyOnly":"ignored"}
				}`,
			wantCategory:  CategoryValidation,
			wantAPICode:   "LEDGER-0001",
			wantTitle:     "Validation failed",
			wantMessage:   "rfc detail",
			wantStatus:    400,
			wantRetryable: false,
			wantFields:    []string{"body.name"},
			checkDetails: func(t *testing.T, e *Error) {
				t.Helper()
				assert.NotContains(t, e.Details, "fields", "legacy fields must not shadow errors[]")
			},
		},
		{
			name:          "legacy body with an empty message falls back to http status",
			httpStatus:    http.StatusInternalServerError,
			body:          `{"code":"0500","title":"Internal","message":""}`,
			wantCategory:  CategoryInternal,
			wantAPICode:   "0500",
			wantMessage:   "API error with status code 500",
			wantStatus:    500,
			wantRetryable: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			decoded := DecodeProblemJSON(tt.httpStatus, []byte(tt.body), "req-test")

			var sdkErr *Error
			require.ErrorAs(t, decoded, &sdkErr)

			assert.Equal(t, tt.wantCategory, sdkErr.Category, "category")
			assert.Equal(t, tt.wantStatus, sdkErr.StatusCode, "status code")
			assert.Equal(t, tt.wantRetryable, sdkErr.Retryable(), "retryable")

			if tt.wantAPICode != "" {
				assert.Equal(t, tt.wantAPICode, sdkErr.APICode, "api code")
			}

			if tt.wantTitle != "" {
				assert.Equal(t, tt.wantTitle, sdkErr.Title, "title")
			}

			if tt.wantMessage != "" {
				assert.Equal(t, tt.wantMessage, sdkErr.Message, "message")
			}

			if tt.wantEntityType != "" {
				assert.Equal(t, tt.wantEntityType, sdkErr.EntityType, "entity type")
			}

			if tt.wantFields != nil {
				assert.Equal(t, tt.wantFields, sdkErr.Fields, "fields")
			}

			if tt.checkDetails != nil {
				tt.checkDetails(t, sdkErr)
			}
		})
	}
}

// TestDecodeProblemJSON_Upstream covers the RFC 9457 "upstream" extension member
// the server planes emit for a proxied third-party failure.
//
// It matters most exactly where nothing else survives: lib-commons scrubs detail,
// errors[] and code at status >= 500, and lifts "upstream" through that scrub as
// the single exception. Dropping it there leaves the caller a generic 5xx message
// and no provider code to act on.
func TestDecodeProblemJSON_Upstream(t *testing.T) {
	tests := []struct {
		name        string
		httpStatus  int
		body        string
		wantPresent bool
		wantCode    string
		wantMessage string
	}{
		{
			name:       "scrubbed 502 still carries the provider code and message",
			httpStatus: http.StatusBadGateway,
			body: `{
				"title":"Internal Server Error",
				"detail":"An internal server error occurred.",
				"status":502,
				"upstream":{"code":"E4001","message":"account not found at provider"}
			}`,
			wantPresent: true,
			wantCode:    "E4001",
			wantMessage: "account not found at provider",
		},
		{
			name:        "partial upstream carries only what the provider sent",
			httpStatus:  http.StatusBadGateway,
			body:        `{"detail":"upstream failed","upstream":{"code":"E9"}}`,
			wantPresent: true,
			wantCode:    "E9",
		},
		{
			name:        "absent member adds no Details key",
			httpStatus:  http.StatusBadRequest,
			body:        `{"code":"LEDGER-0001","detail":"bad request"}`,
			wantPresent: false,
		},
		{
			name:        "empty member adds no Details key",
			httpStatus:  http.StatusBadGateway,
			body:        `{"detail":"upstream failed","upstream":{}}`,
			wantPresent: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := DecodeProblemJSON(tt.httpStatus, []byte(tt.body), "req-upstream")

			var e *Error
			require.ErrorAs(t, err, &e)

			upstream, ok := e.Details["upstream"].(map[string]any)
			if !tt.wantPresent {
				require.False(t, ok, "Details[upstream] must be absent, got %v", e.Details["upstream"])

				return
			}

			require.True(t, ok, "Details[upstream] should carry the provider error")
			assert.Equal(t, tt.wantCode, upstream["code"])

			if tt.wantMessage == "" {
				assert.NotContains(t, upstream, "message")
			} else {
				assert.Equal(t, tt.wantMessage, upstream["message"])
			}
		})
	}
}

// A four-eyes conflict applied nothing, so it must not read as "already exists".
func TestDecodeProblemJSON_FourEyesConflictIsNotAlreadyExists(t *testing.T) {
	for apiCode, want := range map[string]ErrorCode{
		"0642": CodeChangeRequestOpened,
		"0644": CodeStaleChange,
		"0645": CodeStaleChange,
	} {
		t.Run(apiCode, func(t *testing.T) {
			err := DecodeProblemJSON(409, []byte(`{"code":"`+apiCode+`","status":409,"detail":"not applied"}`), "")

			require.NotErrorIs(t, err, ErrAlreadyExists)
			assert.Equal(t, apiCode == "0642", IsTracerChangeRequestOpened(err))

			var sdkErr *Error
			require.ErrorAs(t, err, &sdkErr)
			assert.Equal(t, want, sdkErr.Code)
			assert.Equal(t, CategoryConflict, sdkErr.Category)
			assert.False(t, sdkErr.Retryable())
		})
	}
}

// The "details" member of an opened change request names people under keys the
// redactor does not know, so none of it reaches Details.
func TestDecodeProblemJSON_DetailsMember(t *testing.T) {
	const sent = `{"id":"c1","requester":{"name":"Ana Souza","subject":"ana@example.com"},"decidedByName":"Bia Lima"}`

	err := DecodeProblemJSON(409, []byte(`{"code":"0642","status":409,"detail":"not applied",`+
		`"details":{"changeRequest":`+sent+`}}`), "")

	logged := fmt.Sprint(GetErrorDetails(err).Details)
	for _, personal := range []string{"Ana Souza", "ana@example.com", "Bia Lima"} {
		assert.NotContains(t, logged, personal)
	}

	raw, ok := TracerChangeRequestJSON(err)
	require.True(t, ok)
	assert.JSONEq(t, sent, string(raw))
}

func TestDecodeProblemJSON_DetailsMemberThatIsNotAnObject(t *testing.T) {
	err := DecodeProblemJSON(409, []byte(`{"code":"0642","status":409,"detail":"not applied","details":["x"]}`), "")

	var sdkErr *Error
	require.ErrorAs(t, err, &sdkErr)
	assert.Equal(t, "not applied", sdkErr.Message)
	assert.Nil(t, sdkErr.Details)

	_, ok := TracerChangeRequestJSON(err)
	assert.False(t, ok)
}
