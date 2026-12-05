package models

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPolicyInputsValidate(t *testing.T) {
	blank, long, ok := " ", strings.Repeat("é", 256), strings.Repeat("é", 255)

	cases := []struct {
		name    string
		err     error
		wantErr bool
	}{
		{"create nil", (*CreatePolicyInput)(nil).Validate(), true},
		{"create blank name", (&CreatePolicyInput{Name: blank}).Validate(), true},
		{"create 256 characters", (&CreatePolicyInput{Name: long}).Validate(), true},
		{"create 255 characters", (&CreatePolicyInput{Name: ok}).Validate(), false},
		{"update nil", (*UpdatePolicyInput)(nil).Validate(), true},
		{"update empty", (&UpdatePolicyInput{}).Validate(), true},
		{"update blank name", (&UpdatePolicyInput{Name: &blank}).Validate(), true},
		{"update description only", (&UpdatePolicyInput{Description: &blank}).Validate(), false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wantErr {
				require.Error(t, tc.err)
			} else {
				require.NoError(t, tc.err)
			}
		})
	}
}
