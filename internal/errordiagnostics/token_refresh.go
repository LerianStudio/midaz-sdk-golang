// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

// Package errordiagnostics gives response mappers access to private error metadata.
package errordiagnostics

// SetTokenRefreshCause associates cause with an error freshly decoded by pkg/errors.
// Package pkg/errors initializes this hook before a response mapper can use it.
var SetTokenRefreshCause func(err, cause error)

// MarkFencedWrite marks an error freshly decoded by pkg/errors as not retryable.
// Package pkg/errors initializes this hook before a response mapper can use it.
var MarkFencedWrite func(err error)
