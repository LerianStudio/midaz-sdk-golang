// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"strconv"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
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

// draftVersionQuery renders PublishVersionOpts.DraftVersion as ?draftVersion=N.
func draftVersionQuery(opts *models.PublishVersionOpts) *string {
	if opts == nil || opts.DraftVersion <= 0 {
		return nil
	}

	return strPtr(strconv.FormatInt(opts.DraftVersion, 10))
}
