// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
)

// CRM entities a custom field can belong to.
const (
	// CustomFieldEntityHolder declares a field of the Holder.
	CustomFieldEntityHolder = "holder"

	// CustomFieldEntityInstrument declares a field of the Instrument.
	CustomFieldEntityInstrument = "instrument"
)

// Value types of a custom field.
const (
	// CustomFieldTypeString is a UTF-8 text, optionally matched by a pattern.
	CustomFieldTypeString = "string"

	// CustomFieldTypeNumber is an exact decimal number.
	CustomFieldTypeNumber = "number"

	// CustomFieldTypeDate is a civil date, YYYY-MM-DD.
	CustomFieldTypeDate = "date"

	// CustomFieldTypeBoolean is a JSON boolean.
	CustomFieldTypeBoolean = "boolean"

	// CustomFieldTypeEnum is one of the declared options.
	CustomFieldTypeEnum = "enum"
)

// Write states of a custom field definition.
const (
	// CustomFieldStateWritable accepts writes of the field.
	CustomFieldStateWritable = "writable"

	// CustomFieldStateReadOnly keeps the stored values and rejects every write.
	CustomFieldStateReadOnly = "read_only"
)

// Kinds of the party that owns or authored a custom field definition, or that
// made a value change.
const (
	// CustomFieldPartyKindApplication is a plugin or integration, identified by
	// its client ID.
	CustomFieldPartyKindApplication = "application"

	// CustomFieldPartyKindPerson is an authenticated user.
	CustomFieldPartyKindPerson = "person"

	// CustomFieldPartyKindOrganization is the organization itself, owner of a
	// definition an administrator created.
	CustomFieldPartyKindOrganization = "organization"
)

// Operations a definition revision records. The server types this member as a
// free string, so a value a newer server adds reads as its raw text.
const (
	// CustomFieldRevisionOperationCreated is the revision that declared the field.
	CustomFieldRevisionOperationCreated = "created"

	// CustomFieldRevisionOperationUpdated is a revision that changed the rule.
	CustomFieldRevisionOperationUpdated = "updated"

	// CustomFieldRevisionOperationDisabled is a revision that made the field
	// read-only.
	CustomFieldRevisionOperationDisabled = "disabled"

	// CustomFieldRevisionOperationReactivated is a revision that made the field
	// writable again.
	CustomFieldRevisionOperationReactivated = "reactivated"
)

// isCustomFieldEntity reports whether entity is a CRM entity that takes custom
// fields.
func isCustomFieldEntity(entity string) bool {
	return entity == CustomFieldEntityHolder || entity == CustomFieldEntityInstrument
}

// isCustomFieldType reports whether fieldType is one of the five value types.
func isCustomFieldType(fieldType string) bool {
	switch fieldType {
	case CustomFieldTypeString, CustomFieldTypeNumber, CustomFieldTypeDate,
		CustomFieldTypeBoolean, CustomFieldTypeEnum:
		return true
	default:
		return false
	}
}

// validateCustomFieldEntity records the entity problem of a field, if any.
func validateCustomFieldEntity(errs *validation.FieldErrors, entity string) {
	switch {
	case entity == "":
		errs.Append("entity", "is required")
	case !isCustomFieldEntity(entity):
		errs.Append("entity", "must be holder or instrument")
	}
}

// validateCustomFieldType records the type problem of a field, if any.
func validateCustomFieldType(errs *validation.FieldErrors, fieldType string) {
	switch {
	case fieldType == "":
		errs.Append("type", "is required")
	case !isCustomFieldType(fieldType):
		errs.Append("type", "must be string, number, date, boolean or enum")
	}
}

// CustomFieldDefinitionParty identifies who owns or authored a custom field
// definition, or who made a value change. The CRM sets it from the verified
// caller: it is never read from a request, so no input of this package carries
// it.
type CustomFieldDefinitionParty struct {
	// Kind is the kind of the party: CustomFieldPartyKindApplication,
	// CustomFieldPartyKindPerson or CustomFieldPartyKindOrganization.
	Kind string `json:"kind"`

	// ID identifies the party: the client ID of an application, the subject of a
	// person, or the organization ID for an organization-owned definition.
	ID string `json:"id"`
}

// CreateCustomFieldDefinitionInput declares a custom field of the Holder or of
// the Instrument (POST /v2 custom-field-definitions).
//
// The owner is always the verified caller, so the input has no Owner member:
// the server refuses a body that names one. The key syntax, the reserved
// names and the size limits are the server's to enforce and are not mirrored
// here.
//
// Pattern and Options are optional; a regular expression is the author's
// business data, so it is never echoed in an error, a log or String().
type CreateCustomFieldDefinitionInput struct {
	// Entity is the CRM entity the field belongs to: CustomFieldEntityHolder or
	// CustomFieldEntityInstrument. Required.
	Entity string `json:"entity"`

	// Key is the name of the field in the customFields map. Required; immutable
	// once created and unique in the organization and entity.
	Key string `json:"key"`

	// Label is the display name of the field. Required.
	Label string `json:"label"`

	// Type is the value type: one of the CustomFieldType* constants. Required;
	// immutable once created.
	Type string `json:"type"`

	// Required makes a new record of the entity carry a value for the field.
	Required bool `json:"required"`

	// Sensitive restricts the values to callers with the sensitive read
	// permission. The first stored value locks the classification.
	Sensitive bool `json:"sensitive"`

	// Pattern is the regular expression a string value must match in full
	// (Go regexp syntax). Empty means no pattern.
	Pattern string `json:"pattern,omitempty"`

	// Options are the allowed values of an enum field. Empty means no options.
	Options []string `json:"options,omitempty"`
}

// NewCreateCustomFieldDefinitionInput builds the payload to declare a custom
// field with its four required members.
func NewCreateCustomFieldDefinitionInput(entity, key, label, fieldType string) *CreateCustomFieldDefinitionInput {
	return &CreateCustomFieldDefinitionInput{Entity: entity, Key: key, Label: label, Type: fieldType}
}

// WithRequired sets whether a new record must carry a value for the field.
func (input *CreateCustomFieldDefinitionInput) WithRequired(required bool) *CreateCustomFieldDefinitionInput {
	if input == nil {
		return nil
	}

	input.Required = required

	return input
}

// WithSensitive sets whether the values of the field are sensitive.
func (input *CreateCustomFieldDefinitionInput) WithSensitive(sensitive bool) *CreateCustomFieldDefinitionInput {
	if input == nil {
		return nil
	}

	input.Sensitive = sensitive

	return input
}

// WithPattern sets the regular expression a string value must match in full.
func (input *CreateCustomFieldDefinitionInput) WithPattern(pattern string) *CreateCustomFieldDefinitionInput {
	if input == nil {
		return nil
	}

	input.Pattern = pattern

	return input
}

// WithOptions sets the allowed values of an enum field.
func (input *CreateCustomFieldDefinitionInput) WithOptions(options ...string) *CreateCustomFieldDefinitionInput {
	if input == nil {
		return nil
	}

	input.Options = append([]string(nil), options...)

	return input
}

// Validate enforces what the neighboring models enforce for the same kind of
// member: the required members and the closed values of entity and type. The
// key syntax, the reserved names, the size limits and the rule's own
// consistency are the server's; its refusal is decoded by the error layer.
//
// Messages name the field and the reason only.
func (input *CreateCustomFieldDefinitionInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	validateCustomFieldEntity(&errs, input.Entity)

	if input.Key == "" {
		errs.Append("key", "is required")
	}

	if input.Label == "" {
		errs.Append("label", "is required")
	}

	validateCustomFieldType(&errs, input.Type)

	return errs.OrNil()
}

// String describes the input without its pattern or options.
func (input CreateCustomFieldDefinitionInput) String() string {
	return fmt.Sprintf("CreateCustomFieldDefinitionInput{entity:%s key:%s type:%s}", input.Entity, input.Key, input.Type)
}

// UpdateCustomFieldDefinitionInput is the partial change of a definition
// (PATCH /v2 custom-field-definitions/{id}). Only the members that are set go
// to the wire, and none is ever sent as null (the server answers 400 0094): a
// nil pointer is "leave as is". The shape mirrors Midaz: pointers for the
// members whose zero value is a value, and ExpectedVersion as uint64.
//
// The entity, the key, the type, the owner and the ids are immutable: the input
// has no member for them, because the server refuses a body that carries any.
//
// Removing the pattern is Pattern pointing at "" and removing the options is
// Options pointing at an empty list; the RemovePattern and RemoveOptions
// builders say so. Both are distinct from leaving the member nil.
type UpdateCustomFieldDefinitionInput struct {
	// ExpectedVersion is the Version of the definition the change was prepared
	// against; a stale one is refused with 409 0620. Required and at least 1.
	ExpectedVersion uint64 `json:"expectedVersion"`

	// Label is the new display name.
	Label *string `json:"label,omitempty"`

	// Required is the new requiredness for new records; false is a value.
	Required *bool `json:"required,omitempty"`

	// Sensitive is the new classification; false is a value. The server refuses
	// it with 409 0622 once a value was stored.
	Sensitive *bool `json:"sensitive,omitempty"`

	// State is the new write state: CustomFieldStateWritable or
	// CustomFieldStateReadOnly.
	State *string `json:"state,omitempty"`

	// Pattern is the new regular expression; pointing at "" removes it.
	Pattern *string `json:"pattern,omitempty"`

	// Options is the new complete list of enum options; pointing at an empty
	// list removes them.
	Options *[]string `json:"options,omitempty"`
}

// NewUpdateCustomFieldDefinitionInput builds an update prepared against the
// given Version of the definition.
func NewUpdateCustomFieldDefinitionInput(expectedVersion uint64) *UpdateCustomFieldDefinitionInput {
	return &UpdateCustomFieldDefinitionInput{ExpectedVersion: expectedVersion}
}

// WithExpectedVersion sets the version of the definition the change was
// prepared against.
func (input *UpdateCustomFieldDefinitionInput) WithExpectedVersion(version uint64) *UpdateCustomFieldDefinitionInput {
	if input == nil {
		return nil
	}

	input.ExpectedVersion = version

	return input
}

// WithLabel changes the display name.
func (input *UpdateCustomFieldDefinitionInput) WithLabel(label string) *UpdateCustomFieldDefinitionInput {
	if input == nil {
		return nil
	}

	input.Label = &label

	return input
}

// WithRequired changes whether a new record must carry a value; false is sent.
func (input *UpdateCustomFieldDefinitionInput) WithRequired(required bool) *UpdateCustomFieldDefinitionInput {
	if input == nil {
		return nil
	}

	input.Required = &required

	return input
}

// WithSensitive changes the sensitivity classification; false is sent.
func (input *UpdateCustomFieldDefinitionInput) WithSensitive(sensitive bool) *UpdateCustomFieldDefinitionInput {
	if input == nil {
		return nil
	}

	input.Sensitive = &sensitive

	return input
}

// WithState changes the write state: CustomFieldStateWritable or
// CustomFieldStateReadOnly.
func (input *UpdateCustomFieldDefinitionInput) WithState(state string) *UpdateCustomFieldDefinitionInput {
	if input == nil {
		return nil
	}

	input.State = &state

	return input
}

// WithPattern replaces the regular expression. An empty text removes it, like
// RemovePattern.
func (input *UpdateCustomFieldDefinitionInput) WithPattern(pattern string) *UpdateCustomFieldDefinitionInput {
	if input == nil {
		return nil
	}

	input.Pattern = &pattern

	return input
}

// RemovePattern removes the regular expression (sent as "pattern":"").
func (input *UpdateCustomFieldDefinitionInput) RemovePattern() *UpdateCustomFieldDefinitionInput {
	return input.WithPattern("")
}

// WithOptions replaces the complete list of enum options. No option removes
// them, like RemoveOptions.
func (input *UpdateCustomFieldDefinitionInput) WithOptions(options ...string) *UpdateCustomFieldDefinitionInput {
	if input == nil {
		return nil
	}

	copied := append([]string{}, options...)

	input.Options = &copied

	return input
}

// RemoveOptions removes the enum options (sent as "options":[]).
func (input *UpdateCustomFieldDefinitionInput) RemoveOptions() *UpdateCustomFieldDefinitionInput {
	return input.WithOptions()
}

// hasChanges reports whether any member besides ExpectedVersion is set.
// ExpectedVersion is a precondition, not a change.
func (input *UpdateCustomFieldDefinitionInput) hasChanges() bool {
	return input.Label != nil || input.Required != nil || input.Sensitive != nil ||
		input.State != nil || input.Pattern != nil || input.Options != nil
}

// Validate enforces the precondition and the closed state values: an update
// that changes nothing is refused, as on the neighboring update inputs, and so
// is an ExpectedVersion below 1. Messages never echo the pattern.
func (input *UpdateCustomFieldDefinitionInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	if !input.hasChanges() {
		return errors.New("empty update payload not allowed")
	}

	var errs validation.FieldErrors

	if input.ExpectedVersion < 1 {
		errs.Append("expectedVersion", "must be at least 1")
	}

	if input.State != nil && *input.State != CustomFieldStateWritable && *input.State != CustomFieldStateReadOnly {
		errs.Append("state", "must be writable or read_only")
	}

	return errs.OrNil()
}

// MarshalJSON writes ExpectedVersion and only the members that are set. A
// non-nil Options that points at a nil list is written as [], never null: the
// server refuses a null member.
func (input UpdateCustomFieldDefinitionInput) MarshalJSON() ([]byte, error) {
	type plain UpdateCustomFieldDefinitionInput

	out := plain(input)

	if out.Options != nil && *out.Options == nil {
		empty := []string{}
		out.Options = &empty
	}

	return json.Marshal(out)
}

// String describes the input without its label, pattern or options.
func (input UpdateCustomFieldDefinitionInput) String() string {
	return fmt.Sprintf("UpdateCustomFieldDefinitionInput{expectedVersion:%d}", input.ExpectedVersion)
}

// ValidateCustomFieldRuleInput previews a proposed rule against a sample with
// the validator the writes use (POST /v2 custom-field-definitions/validate).
// Nothing is stored.
//
// Sample is raw JSON and is written even when it is 0, false or "": those are
// valid samples. It is never echoed in an error, a log or String().
type ValidateCustomFieldRuleInput struct {
	// Entity is the CRM entity the rule is meant for. Required.
	Entity string `json:"entity"`

	// Type is the value type of the proposed field. Required.
	Type string `json:"type"`

	// Required is whether the proposed field is required.
	Required bool `json:"required"`

	// Pattern is the proposed regular expression.
	Pattern string `json:"pattern,omitempty"`

	// Options are the proposed enum options.
	Options []string `json:"options,omitempty"`

	// Sample is the JSON value to test, for example `"01234"`, `0` or `false`.
	// Required, and never omitted from the wire.
	Sample json.RawMessage `json:"sample"`

	// sampleProblem is why WithSampleValue could not encode its argument.
	sampleProblem string
}

// NewValidateCustomFieldRuleInput builds a preview for the entity and type,
// tested against sample, which MUST be a valid JSON document.
func NewValidateCustomFieldRuleInput(entity, fieldType string, sample json.RawMessage) *ValidateCustomFieldRuleInput {
	return &ValidateCustomFieldRuleInput{Entity: entity, Type: fieldType, Sample: append(json.RawMessage(nil), sample...)}
}

// WithRequired sets whether the proposed field is required.
func (input *ValidateCustomFieldRuleInput) WithRequired(required bool) *ValidateCustomFieldRuleInput {
	if input == nil {
		return nil
	}

	input.Required = required

	return input
}

// WithPattern sets the proposed regular expression.
func (input *ValidateCustomFieldRuleInput) WithPattern(pattern string) *ValidateCustomFieldRuleInput {
	if input == nil {
		return nil
	}

	input.Pattern = pattern

	return input
}

// WithOptions sets the proposed enum options.
func (input *ValidateCustomFieldRuleInput) WithOptions(options ...string) *ValidateCustomFieldRuleInput {
	if input == nil {
		return nil
	}

	input.Options = append([]string(nil), options...)

	return input
}

// WithSample sets the raw JSON sample.
func (input *ValidateCustomFieldRuleInput) WithSample(sample json.RawMessage) *ValidateCustomFieldRuleInput {
	if input == nil {
		return nil
	}

	input.Sample = append(json.RawMessage(nil), sample...)
	input.sampleProblem = ""

	return input
}

// WithSampleValue encodes a string, bool, json.Number or nil as the sample. A
// json.Number keeps its exact text. Any other type (float32, float64, Go
// integers, maps) is refused by Validate, as on a value write, because a float
// cannot carry an exact number.
func (input *ValidateCustomFieldRuleInput) WithSampleValue(value any) *ValidateCustomFieldRuleInput {
	if input == nil {
		return nil
	}

	if reason := customFieldValueProblem(value, true); reason != "" {
		input.Sample = nil
		input.sampleProblem = reason

		return input
	}

	encoded, err := json.Marshal(value)
	if err != nil {
		input.Sample = nil
		input.sampleProblem = "cannot be encoded as JSON"

		return input
	}

	input.Sample = encoded
	input.sampleProblem = ""

	return input
}

// Validate enforces the required members, the closed entity and type values and
// a sample that is a valid, non-empty JSON document. Messages never echo the
// sample or the pattern.
func (input *ValidateCustomFieldRuleInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	validateCustomFieldEntity(&errs, input.Entity)
	validateCustomFieldType(&errs, input.Type)

	switch {
	case len(input.Sample) == 0 && input.sampleProblem != "":
		// Only while Sample is still empty: a Sample assigned afterwards on the
		// exported field supersedes the problem WithSampleValue recorded.
		errs.Append("sample", input.sampleProblem)
	case len(input.Sample) == 0:
		errs.Append("sample", "is required")
	case !json.Valid(input.Sample):
		errs.Append("sample", "must be valid JSON")
	}

	return errs.OrNil()
}

// String describes the input without its sample, pattern or options.
func (input ValidateCustomFieldRuleInput) String() string {
	return fmt.Sprintf("ValidateCustomFieldRuleInput{entity:%s type:%s}", input.Entity, input.Type)
}

// CustomFieldRuleValidation is the result of a rule preview. Matches false is a
// valid answer, not an error.
type CustomFieldRuleValidation struct {
	// Matches is whether the sample satisfies the proposed rule.
	Matches bool `json:"matches"`
}

// CustomFieldDefinition is a custom field definition as the API returns it.
type CustomFieldDefinition struct {
	// ID is the stable identifier of the definition.
	ID string `json:"id"`

	// OrganizationID is the organization the definition belongs to.
	OrganizationID string `json:"organizationId"`

	// Entity is the CRM entity the field belongs to.
	Entity string `json:"entity"`

	// Key is the name of the field in the customFields map.
	Key string `json:"key"`

	// Label is the display name of the field.
	Label string `json:"label"`

	// Type is the value type of the field.
	Type string `json:"type"`

	// Required is whether a new record must carry a value.
	Required bool `json:"required"`

	// Sensitive is whether the values are sensitive.
	Sensitive bool `json:"sensitive"`

	// Pattern is the regular expression of a string field, when it has one.
	Pattern string `json:"pattern,omitempty"`

	// Options are the allowed values of an enum field.
	Options []string `json:"options,omitempty"`

	// State is the write state: a read-only definition keeps its values and
	// rejects writes.
	State string `json:"state"`

	// Version is the revision of the definition; send it back as
	// ExpectedVersion to change it.
	Version uint64 `json:"version"`

	// Owner is the owner of the definition.
	Owner CustomFieldDefinitionParty `json:"owner"`

	// SensitivityLocked says whether a stored value locks the sensitivity
	// classification. The server sends it only to a caller that may manage the
	// definition: nil means the caller does not manage it, which is not the same
	// as false.
	SensitivityLocked *bool `json:"sensitivityLocked,omitempty"`
}

// CustomFieldDefinitionRevision is one published revision of a definition.
type CustomFieldDefinitionRevision struct {
	// DefinitionID is the identifier of the definition.
	DefinitionID string `json:"definitionId"`

	// Version is the revision number.
	Version uint64 `json:"version"`

	// Operation is what the revision did, one of the
	// CustomFieldRevisionOperation* constants.
	Operation string `json:"operation"`

	// Label is the display name in this revision.
	Label string `json:"label"`

	// Required is whether the field was required in this revision.
	Required bool `json:"required"`

	// Sensitive is whether the field was sensitive in this revision.
	Sensitive bool `json:"sensitive"`

	// Pattern is the pattern in this revision, when it had one.
	Pattern string `json:"pattern,omitempty"`

	// Options are the enum options in this revision.
	Options []string `json:"options,omitempty"`

	// State is the write state in this revision.
	State string `json:"state"`

	// Author is who published the revision.
	Author CustomFieldDefinitionParty `json:"author"`

	// RevisedAt is when the revision was published.
	RevisedAt time.Time `json:"revisedAt"`
}

// CustomFieldDefinitionsListOpts is the typed options struct for listing the
// custom field definition catalog of an entity.
//
// The catalog is CURSOR-paginated, in ID order, with no sort, page or date
// range, which is why this type does not embed CursorListOpts. The query it
// emits carries only entity, limit and cursor.
//
// CustomFieldDefinitionsListOpts is a value type. Concurrent-safe by
// construction: the entity layer never mutates a caller's opts.
type CustomFieldDefinitionsListOpts struct {
	// Entity is the CRM entity whose definitions to list: CustomFieldEntityHolder
	// or CustomFieldEntityInstrument. Required.
	Entity string

	// Limit is the maximum number of items per page. Zero falls back to the
	// server default (10); values above MaxLimit are refused by Validate.
	Limit int

	// Cursor is the server-issued opaque pagination token. Empty means the first
	// page.
	Cursor string
}

// Validate enforces SDK-side preconditions: an Entity of holder or instrument,
// which the listing requires, and a limit from 0 to MaxLimit.
func (o CustomFieldDefinitionsListOpts) Validate() error {
	const operation = "CustomFieldDefinitionsListOpts.Validate"

	switch {
	case o.Entity == "":
		return sdkerrors.NewValidationError(operation, "entity is required", nil)
	case !isCustomFieldEntity(o.Entity):
		return sdkerrors.NewValidationError(operation, "entity must be holder or instrument", nil)
	}

	return validateCursorLimitSort(operation, CursorListOpts{Limit: o.Limit})
}

// ToQueryParams renders the options into the wire query map: entity, limit and
// cursor, and nothing else.
//
// Exported because the entity layer in package entities calls it. Treat as an
// internal contract; not part of the user-facing API.
func (o CustomFieldDefinitionsListOpts) ToQueryParams() map[string]string {
	params := make(map[string]string)

	if o.Entity != "" {
		params["entity"] = o.Entity
	}

	addCustomFieldPageParams(params, o.Limit, o.Cursor)

	return params
}

// CustomFieldDefinitionRevisionsListOpts is the typed options struct for listing
// the revisions of one definition, oldest first. It emits only limit and
// cursor. A value type, like CustomFieldDefinitionsListOpts.
type CustomFieldDefinitionRevisionsListOpts struct {
	// Limit is the maximum number of items per page. Zero falls back to the
	// server default (10); values above MaxLimit are refused by Validate.
	Limit int

	// Cursor is the server-issued opaque pagination token. Empty means the first
	// page.
	Cursor string
}

// Validate enforces a limit from 0 to MaxLimit.
func (o CustomFieldDefinitionRevisionsListOpts) Validate() error {
	return validateCursorLimitSort("CustomFieldDefinitionRevisionsListOpts.Validate", CursorListOpts{Limit: o.Limit})
}

// ToQueryParams renders the options into the wire query map: limit and cursor.
//
// Exported because the entity layer in package entities calls it. Treat as an
// internal contract; not part of the user-facing API.
func (o CustomFieldDefinitionRevisionsListOpts) ToQueryParams() map[string]string {
	params := make(map[string]string)

	addCustomFieldPageParams(params, o.Limit, o.Cursor)

	return params
}

// addCustomFieldPageParams writes the limit and cursor query members.
func addCustomFieldPageParams(params map[string]string, limit int, cursor string) {
	if limit > 0 {
		params[QueryParamLimit] = strconv.Itoa(limit)
	}

	if cursor != "" {
		params[QueryParamCursor] = cursor
	}
}
