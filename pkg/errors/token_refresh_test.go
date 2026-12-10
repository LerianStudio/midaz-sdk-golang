// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package errors_test

import (
	"bytes"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/errordiagnostics"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/auth"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/retry"
)

func TestTokenRefreshCause(t *testing.T) {
	var typedNil *sdkerrors.Error
	cause := stderrors.New("refresh credential unavailable")
	attached := sdkerrors.DecodeProblemJSON(http.StatusUnauthorized, nil, "request-401")
	errordiagnostics.SetTokenRefreshCause(attached, cause)
	unattached := sdkerrors.DecodeProblemJSON(http.StatusUnauthorized, nil, "request-401")

	cases := []struct {
		name string
		err  error
		want error
	}{
		{name: "direct", err: attached, want: cause},
		{name: "wrapped", err: fmt.Errorf("operation failed: %w", attached), want: cause},
		{name: "nil"},
		{name: "typed nil", err: typedNil},
		{name: "wrapped typed nil", err: fmt.Errorf("operation failed: %w", typedNil)},
		{name: "foreign", err: cause},
		{name: "initial token failure", err: auth.WrapAccessManagerTokenFetchError(cause)},
		{name: "same operation without refresh failure", err: unattached},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := sdkerrors.TokenRefreshCause(tc.err)
			require.Equal(t, tc.want != nil, ok)
			if ok {
				assert.Same(t, tc.want, got)
			} else {
				assert.NoError(t, got)
			}
		})
	}
}

func TestTokenRefreshCausePreservesDecodedError(t *testing.T) {
	body := []byte(`{"status":401,"code":"UNAUTHORIZED","detail":"resource refused","title":"Auth required"}`)
	baseline := sdkerrors.DecodeProblemJSON(http.StatusUnauthorized, body, "request-401")
	err := sdkerrors.DecodeProblemJSON(http.StatusUnauthorized, body, "request-401")
	tokenErr := &auth.AccessManagerTokenRequestError{StatusCodeValue: http.StatusServiceUnavailable}
	cause := auth.WrapAccessManagerTokenFetchError(tokenErr)
	errordiagnostics.SetTokenRefreshCause(err, cause)

	t.Run("public representation", func(t *testing.T) {
		var want, got *sdkerrors.Error
		require.Equal(t, reflect.TypeFor[*sdkerrors.Error](), reflect.TypeOf(baseline))
		require.Equal(t, reflect.TypeFor[*sdkerrors.Error](), reflect.TypeOf(err))
		require.ErrorAs(t, baseline, &want)
		require.ErrorAs(t, err, &got)
		assert.NoError(t, want.Err)
		assert.NoError(t, got.Err)
		assert.Equal(t, want.Code, got.Code)
		assert.Equal(t, want.APICode, got.APICode)
		assert.Equal(t, want.Category, got.Category)
		assert.Equal(t, want.StatusCode, got.StatusCode)
		assert.Equal(t, want.RequestID, got.RequestID)
		assert.Equal(t, want.Message, got.Message)
		assert.Equal(t, want.Error(), got.Error())
		assert.Equal(t, fmt.Sprint(want), fmt.Sprint(got))
		assert.Equal(t, fmt.Sprintf("%+v", want), fmt.Sprintf("%+v", got))
		wantJSON, jsonErr := json.Marshal(want)
		require.NoError(t, jsonErr)
		gotJSON, jsonErr := json.Marshal(got)
		require.NoError(t, jsonErr)
		assert.True(t, bytes.Equal(wantJSON, gotJSON), "got JSON %s, want %s", gotJSON, wantJSON)
	})

	t.Run("classification and retry", func(t *testing.T) {
		wantStatus, wantHasStatus := sdkerrors.ActualHTTPStatus(baseline)
		gotStatus, gotHasStatus := sdkerrors.ActualHTTPStatus(err)
		assert.Equal(t, wantStatus, gotStatus)
		assert.Equal(t, wantHasStatus, gotHasStatus)
		assert.Equal(t, sdkerrors.IsAuthError(baseline), sdkerrors.IsAuthError(err))
		assert.Equal(t, sdkerrors.IsAuthenticationError(baseline), sdkerrors.IsAuthenticationError(err))
		assert.Equal(t, sdkerrors.IsNotFoundError(baseline), sdkerrors.IsNotFoundError(err))
		assert.Equal(t, sdkerrors.IsBootstrapError(baseline), sdkerrors.IsBootstrapError(err))
		options := &retry.Options{RetryableHTTPCodes: []int{http.StatusServiceUnavailable}}
		assert.False(t, retry.IsRetryableError(baseline, options))
		assert.False(t, retry.IsRetryableError(err, options))
		assert.True(t, retry.IsRetryableError(cause, options))
	})

	t.Run("Go error chain", func(t *testing.T) {
		assert.NoError(t, stderrors.Unwrap(baseline))
		assert.NoError(t, stderrors.Unwrap(err))
		assert.Equal(t, stderrors.Is(baseline, sdkerrors.ErrAuth), stderrors.Is(err, sdkerrors.ErrAuth))
		assert.Equal(t, stderrors.Is(baseline, auth.ErrAccessManagerTokenFetch), stderrors.Is(err, auth.ErrAccessManagerTokenFetch))
		assert.Equal(t, stderrors.Is(baseline, tokenErr), stderrors.Is(err, tokenErr))

		var native *auth.AccessManagerTokenRequestError
		assert.Equal(t, stderrors.As(baseline, &native), stderrors.As(err, &native))
		var status interface{ StatusCode() int }
		assert.Equal(t, stderrors.As(baseline, &status), stderrors.As(err, &status))
	})

	t.Run("explicit diagnostic", func(t *testing.T) {
		got, ok := sdkerrors.TokenRefreshCause(err)
		require.True(t, ok)
		assert.True(t, auth.IsAccessManagerTokenFetchError(got))
		var native *auth.AccessManagerTokenRequestError
		require.ErrorAs(t, got, &native)
		assert.Same(t, tokenErr, native)
		assert.Equal(t, http.StatusServiceUnavailable, native.StatusCode())
	})
}
