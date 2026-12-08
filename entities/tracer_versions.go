// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"strconv"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// versionList is the {items:[...]} envelope of a rule or limit version history;
// the server answers it whole, with no pagination.
type versionList[T any] struct {
	Items []T `json:"items"`
}

// draftQuery renders the draft flag of an Update as the generated ?draft=true.
// A nil result leaves the query empty, the same request as before the flag.
func draftQuery(draft bool) *string {
	if !draft {
		return nil
	}

	return strPtr("true")
}

// publishDraftVersion renders the draft version a publish must name. The
// server refuses a publish without it (400), so a missing one fails locally.
func publishDraftVersion(operation string, opts *models.PublishVersionOpts) (string, error) {
	if opts == nil || opts.DraftVersion <= 0 {
		return "", errors.NewValidationError(operation,
			"PublishVersionOpts.DraftVersion is required: name the draft version you reviewed", nil)
	}

	return strconv.FormatInt(opts.DraftVersion, 10), nil
}

// editBaseQuery renders the optional version an edit was built on as ?draftVersion=N.
func editBaseQuery(version int64) *string {
	if version == 0 {
		return nil
	}

	return strPtr(strconv.FormatInt(version, 10))
}
