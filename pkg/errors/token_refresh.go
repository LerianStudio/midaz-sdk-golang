// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package errors

import (
	"errors"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/errordiagnostics"
)

func init() {
	errordiagnostics.SetTokenRefreshCause = setTokenRefreshCause
	errordiagnostics.MarkNotRetryable = markNotRetryable
}

func markNotRetryable(err error) {
	var e *Error
	if errors.As(err, &e) && e != nil {
		e.notRetryable = true
	}
}

func setTokenRefreshCause(err, cause error) {
	var e *Error
	if !IsNilInterfaceValue(cause) && errors.As(err, &e) && e != nil {
		e.tokenRefreshCause = cause
	}
}

// TokenRefreshCause reports the cause of a Bearer token refresh failure
// associated with a Ledger or Tracer operation error. The cause is reported
// for a definitive refusal, where the operation error keeps the resource's
// 401. A transient Access Manager failure (a status in
// retry.DefaultRetryableHTTPCodes, or no answer) returns the token error
// instead, so no cause is associated with it; the caller's configured
// RetryableHTTPCodes do not change this split. A cause is also associated when
// the refresh fails for a reason other than an Access Manager status: a
// CredentialSource error, a local validation failure of the Access Manager
// configuration, or the refresh's own time limit. It accepts a wrapped
// operation error and returns (nil, false) when no cause is associated. The
// refresh cause is kept separate from the operation error's chain.
//
//revive:disable-next-line:error-return The error is the value retrieved by this lookup.
func TokenRefreshCause(err error) (error, bool) {
	if IsNilInterfaceValue(err) {
		return nil, false
	}

	var e *Error
	if !errors.As(err, &e) || e == nil || e.tokenRefreshCause == nil {
		return nil, false
	}

	return e.tokenRefreshCause, true
}
