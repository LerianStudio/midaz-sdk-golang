// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package errordiagnostics_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/LerianStudio/midaz-sdk-golang/v6/internal/errordiagnostics"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

func TestSetTokenRefreshCauseIgnoresTypedNil(t *testing.T) {
	var typedNil *sdkerrors.Error
	err := sdkerrors.DecodeProblemJSON(http.StatusUnauthorized, nil, "")
	errordiagnostics.SetTokenRefreshCause(err, typedNil)

	cause, ok := sdkerrors.TokenRefreshCause(err)
	assert.False(t, ok)
	assert.NoError(t, cause)
}
