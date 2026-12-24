// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// States of a per-key read of a custom field value.
const (
	// CustomFieldValueStateAbsent means the record has no value for the key. It
	// is a successful answer, not an error.
	CustomFieldValueStateAbsent = "absent"

	// CustomFieldValueStatePresent means the record has a value for the key.
	CustomFieldValueStatePresent = "present"
)

// Operations of a custom field value change.
const (
	// CustomFieldValueOperationAssign assigned a value.
	CustomFieldValueOperationAssign = "assign"

	// CustomFieldValueOperationRemove removed the value.
	CustomFieldValueOperationRemove = "remove"
)

// decodeCustomFieldValue decodes one JSON value keeping every number as a
// json.Number, so no digit is lost to float64. Absent and null yield nil.
func decodeCustomFieldValue(raw json.RawMessage, member string) (value any, err error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()

	if err = dec.Decode(&value); err != nil {
		return nil, fmt.Errorf("decode %s: %w", member, err)
	}

	return value, nil
}

// CustomFieldValue is the answer of a per-key read of a custom field value of a
// Holder or an Instrument.
//
// State is what tells a value from no value: a present value of 0, false or ""
// is a value and decodes with State "present", distinct from "absent" (where
// Value is nil). A number is a json.Number holding the server's exact text,
// even after a plain json.Unmarshal; it can arrive in scientific notation, so
// compare numbers as decimals, not as text.
type CustomFieldValue struct {
	// State is CustomFieldValueStateAbsent or CustomFieldValueStatePresent.
	State string `json:"state"`

	// Value is the stored value in the type of the field (string, bool or
	// json.Number). Set only when State is present.
	Value any `json:"value,omitempty"`
}

// IsPresent reports whether the record has a value for the key.
func (v CustomFieldValue) IsPresent() bool {
	return v.State == CustomFieldValueStatePresent
}

// UnmarshalJSON decodes the value member keeping its number exact; the state
// decodes as usual.
func (v *CustomFieldValue) UnmarshalJSON(data []byte) error {
	if v == nil {
		return errors.New("custom field value receiver cannot be nil")
	}

	var aux struct {
		State string          `json:"state"`
		Value json.RawMessage `json:"value"`
	}

	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}

	value, err := decodeCustomFieldValue(aux.Value, "value")
	if err != nil {
		return err
	}

	v.State = aux.State
	v.Value = value

	return nil
}

// CustomFieldValueChange is one confirmed change of a custom field value of a
// record.
//
// Before is absent on the first assignment and After on a removal. Numbers are
// json.Number, exact even after a plain json.Unmarshal.
type CustomFieldValueChange struct {
	// ID is the identifier of the change.
	ID string `json:"id"`

	// Operation is CustomFieldValueOperationAssign or
	// CustomFieldValueOperationRemove.
	Operation string `json:"operation"`

	// DefinitionVersion is the revision of the definition rule in effect when
	// the value changed.
	DefinitionVersion uint64 `json:"definitionVersion"`

	// Actor is who made the change.
	Actor CustomFieldDefinitionParty `json:"actor"`

	// At is when the change was confirmed.
	At time.Time `json:"at"`

	// Before is the value before the change; nil on the first assignment.
	Before any `json:"before,omitempty"`

	// After is the value after the change; nil on a removal.
	After any `json:"after,omitempty"`
}

// UnmarshalJSON decodes before and after keeping their numbers exact; every
// other member decodes as usual.
func (c *CustomFieldValueChange) UnmarshalJSON(data []byte) error {
	if c == nil {
		return errors.New("custom field value change receiver cannot be nil")
	}

	type plain CustomFieldValueChange

	aux := struct {
		*plain

		Before json.RawMessage `json:"before"`
		After  json.RawMessage `json:"after"`
	}{plain: (*plain)(c)}

	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}

	before, err := decodeCustomFieldValue(aux.Before, "before")
	if err != nil {
		return err
	}

	after, err := decodeCustomFieldValue(aux.After, "after")
	if err != nil {
		return err
	}

	c.Before = before
	c.After = after

	return nil
}

// CustomFieldValueChangesListOpts is the typed options struct for listing the
// value changes of one key of one record, oldest first. It emits only limit and
// cursor. A value type, like CustomFieldDefinitionsListOpts.
type CustomFieldValueChangesListOpts struct {
	// Limit is the maximum number of items per page. Zero falls back to the
	// server default (10); values above MaxLimit are refused by Validate.
	Limit int

	// Cursor is the server-issued opaque pagination token. Empty means the first
	// page.
	Cursor string
}

// Validate enforces a limit from 0 to MaxLimit.
func (o CustomFieldValueChangesListOpts) Validate() error {
	return validateCursorLimitSort("CustomFieldValueChangesListOpts.Validate", CursorListOpts{Limit: o.Limit})
}

// ToQueryParams renders the options into the wire query map: limit and cursor.
//
// Exported because the entity layer in package entities calls it. Treat as an
// internal contract; not part of the user-facing API.
func (o CustomFieldValueChangesListOpts) ToQueryParams() map[string]string {
	params := make(map[string]string)

	addCustomFieldPageParams(params, o.Limit, o.Cursor)

	return params
}
