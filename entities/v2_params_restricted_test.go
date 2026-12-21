// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"testing"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/stretchr/testify/assert"
)

func TestListTransactionsV2Params_Restricted(t *testing.T) {
	yes, no := true, false

	tests := []struct {
		name string
		in   *bool
		want *string
	}{
		{"nil sends nothing", nil, nil},
		{"true", &yes, strPtr("true")},
		{"false", &no, strPtr("false")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := models.TransactionsListOpts{Filters: models.TransactionsFilters{Restricted: tt.in}}

			assert.Equal(t, tt.want, listTransactionsV2Params(opts).Restricted)
		})
	}
}
