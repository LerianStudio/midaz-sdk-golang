// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
)

// maxCustomFieldWriteKeys is the number of keys the server accepts in one
// customFields write; a larger map is refused there with 422 0631.
const maxCustomFieldWriteKeys = 100

// customFieldsField is the JSON member name shared by every DTO that carries
// CRM custom field values.
const customFieldsField = "customFields"

// validateCustomFieldValues validates a customFields map for a write.
//
// Per key it accepts only string, bool and json.Number. With allowRemoval set
// (PATCH only) a nil value is accepted too: it is sent as null for that key and
// removes it. Every other dynamic type (float32, float64, Go integers, maps,
// slices, structs) is refused, because a float cannot carry an exact number.
// The zero values 0, false and "" are values and are accepted.
//
// Messages name the key and the reason only; a value is never echoed.
func validateCustomFieldValues(errs *validation.FieldErrors, values map[string]any, allowRemoval bool) {
	if len(values) == 0 {
		return
	}

	if len(values) > maxCustomFieldWriteKeys {
		errs.Append(customFieldsField, fmt.Sprintf("must not have more than %d keys", maxCustomFieldWriteKeys))
	}

	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	for _, key := range keys {
		if reason := customFieldValueProblem(values[key], allowRemoval); reason != "" {
			errs.Append(customFieldsField+"."+key, reason)
		}
	}
}

// customFieldValueProblem returns why a value cannot be written, or "" when it
// can. It never includes the value itself.
func customFieldValueProblem(value any, allowRemoval bool) string {
	switch typed := value.(type) {
	case nil:
		if allowRemoval {
			return ""
		}

		return "null is not allowed on create"
	case string, bool:
		return ""
	case json.Number:
		if !isJSONNumber(string(typed)) {
			return "is not a valid JSON number"
		}

		return ""
	default:
		return "must be a string, bool or json.Number"
	}
}

// isJSONNumber reports whether text is a JSON number literal.
func isJSONNumber(text string) bool {
	if text == "" || !json.Valid([]byte(text)) {
		return false
	}

	first := text[0]

	return first == '-' || (first >= '0' && first <= '9')
}

// decodeCustomFields decodes a customFields object keeping every number as
// json.Number, so no digit is lost to float64. A null or absent member yields
// nil, like the standard decoder does for a map.
func decodeCustomFields(raw json.RawMessage) (map[string]any, error) {
	var values map[string]any

	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return values, nil
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	if err := dec.Decode(&values); err != nil {
		return nil, fmt.Errorf("decode %s: %w", customFieldsField, err)
	}

	return values, nil
}
