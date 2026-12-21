package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation/core"
)

const (
	// HolderTypeNaturalPerson identifies an individual CRM holder.
	HolderTypeNaturalPerson = "NATURAL_PERSON"
	// HolderTypeLegalPerson identifies a company CRM holder.
	HolderTypeLegalPerson = "LEGAL_PERSON"
)

// CreateHolderInput is the payload for creating a CRM holder.
//
// Optional fields use json:"...,omitempty"; absent ≡ null per RFC 7396 (compatible with Midaz CRM decoder).
//
// CustomFields carries the values of the organization's holder custom field
// definitions, keyed by field key. A value is a string (text, date, enum), a
// bool or a json.Number (number); a nil or empty map is omitted from the wire.
// Use WithCustomFields to set it. Validate refuses any other value type
// (float64 included, which cannot carry an exact number) and a nil value.
type CreateHolderInput struct {
	ExternalID    *string        `json:"externalId,omitempty"`
	Type          *string        `json:"type"`
	Name          string         `json:"name"`
	Document      string         `json:"document"`
	Addresses     *Addresses     `json:"addresses,omitempty"`
	Contact       *Contact       `json:"contact,omitempty"`
	NaturalPerson *NaturalPerson `json:"naturalPerson,omitempty"`
	LegalPerson   *LegalPerson   `json:"legalPerson,omitempty"`
	Metadata      map[string]any `json:"metadata,omitempty"`
	CustomFields  map[string]any `json:"customFields,omitempty"`
}

// UpdateHolderInput is the payload for updating a CRM holder.
//
// An empty update payload (no setters AND no NullFields) is rejected by
// Validate() with an "empty update payload not allowed" error. An empty
// PATCH would be a no-op round trip; the source of truth lives in
// Validate(). MarshalJSON itself does not enforce the rule — it trusts
// that the entity layer called Validate() first. To explicitly null out
// a field, use WithNullFields.
//
// CustomFields follows JSON Merge Patch per key: a key that is omitted is
// preserved, a key with a value is replaced and a key with a nil value is
// removed (sent as null for that key). A nil or empty map is omitted from the
// wire and is not a change. The member as a whole can never be sent as null,
// and "customFields" is not accepted in NullFields. Values are string, bool or
// json.Number, as in CreateHolderInput.
type UpdateHolderInput struct {
	ExternalID    *string        `json:"externalId,omitempty"`
	Name          *string        `json:"name,omitempty"`
	Addresses     *Addresses     `json:"addresses,omitempty"`
	Contact       *Contact       `json:"contact,omitempty"`
	NaturalPerson *NaturalPerson `json:"naturalPerson,omitempty"`
	LegalPerson   *LegalPerson   `json:"legalPerson,omitempty"`
	Metadata      map[string]any `json:"metadata,omitempty"`
	CustomFields  map[string]any `json:"customFields,omitempty"`
	NullFields    []string       `json:"-"`
}

// NewCreateHolderInput creates a holder create payload with required fields set.
func NewCreateHolderInput(holderType, name, document string) *CreateHolderInput {
	return &CreateHolderInput{
		Type:     holderStringPtr(holderType),
		Name:     name,
		Document: document,
	}
}

// WithExternalID sets the holder external identifier.
func (input *CreateHolderInput) WithExternalID(externalID string) *CreateHolderInput {
	if input == nil {
		return nil
	}

	input.ExternalID = holderStringPtr(externalID)

	return input
}

// WithAddresses sets holder addresses.
func (input *CreateHolderInput) WithAddresses(addresses *Addresses) *CreateHolderInput {
	if input == nil {
		return nil
	}

	input.Addresses = addresses

	return input
}

// WithContact sets holder contact data.
func (input *CreateHolderInput) WithContact(contact *Contact) *CreateHolderInput {
	if input == nil {
		return nil
	}

	input.Contact = contact

	return input
}

// WithNaturalPerson sets natural-person holder details.
func (input *CreateHolderInput) WithNaturalPerson(naturalPerson *NaturalPerson) *CreateHolderInput {
	if input == nil {
		return nil
	}

	input.NaturalPerson = naturalPerson

	return input
}

// WithLegalPerson sets legal-person holder details.
func (input *CreateHolderInput) WithLegalPerson(legalPerson *LegalPerson) *CreateHolderInput {
	if input == nil {
		return nil
	}

	input.LegalPerson = legalPerson

	return input
}

// WithMetadata sets holder metadata.
func (input *CreateHolderInput) WithMetadata(metadata map[string]any) *CreateHolderInput {
	if input == nil {
		return nil
	}

	input.Metadata = cloneAnyMap(metadata)

	return input
}

// WithCustomFields sets the holder custom field values.
//
// Values must be string, bool or json.Number (see CreateHolderInput.Validate).
func (input *CreateHolderInput) WithCustomFields(customFields map[string]any) *CreateHolderInput {
	if input == nil {
		return nil
	}

	input.CustomFields = cloneAnyMap(customFields)

	return input
}

// NewUpdateHolderInput creates an empty holder update payload.
func NewUpdateHolderInput() *UpdateHolderInput {
	return &UpdateHolderInput{}
}

// WithExternalID sets the holder external identifier for update.
func (input *UpdateHolderInput) WithExternalID(externalID string) *UpdateHolderInput {
	if input == nil {
		return nil
	}

	input.ExternalID = holderStringPtr(externalID)

	return input
}

// WithName sets the holder name for update.
func (input *UpdateHolderInput) WithName(name string) *UpdateHolderInput {
	if input == nil {
		return nil
	}

	input.Name = holderStringPtr(name)

	return input
}

// WithAddresses sets holder addresses for update.
func (input *UpdateHolderInput) WithAddresses(addresses *Addresses) *UpdateHolderInput {
	if input == nil {
		return nil
	}

	input.Addresses = addresses

	return input
}

// WithContact sets holder contact data for update.
func (input *UpdateHolderInput) WithContact(contact *Contact) *UpdateHolderInput {
	if input == nil {
		return nil
	}

	input.Contact = contact

	return input
}

// WithNaturalPerson sets natural-person holder details for update.
func (input *UpdateHolderInput) WithNaturalPerson(naturalPerson *NaturalPerson) *UpdateHolderInput {
	if input == nil {
		return nil
	}

	input.NaturalPerson = naturalPerson

	return input
}

// WithLegalPerson sets legal-person holder details for update.
func (input *UpdateHolderInput) WithLegalPerson(legalPerson *LegalPerson) *UpdateHolderInput {
	if input == nil {
		return nil
	}

	input.LegalPerson = legalPerson

	return input
}

// WithMetadata sets holder metadata for update.
func (input *UpdateHolderInput) WithMetadata(metadata map[string]any) *UpdateHolderInput {
	if input == nil {
		return nil
	}

	input.Metadata = cloneAnyMap(metadata)

	return input
}

// WithCustomFields sets the holder custom field values for update. A key whose
// value is nil is removed (sent as null for that key); keys left out are
// preserved.
func (input *UpdateHolderInput) WithCustomFields(customFields map[string]any) *UpdateHolderInput {
	if input == nil {
		return nil
	}

	input.CustomFields = cloneAnyMap(customFields)

	return input
}

// WithNullField marks one field for explicit null removal.
func (input *UpdateHolderInput) WithNullField(field string) *UpdateHolderInput {
	return input.WithNullFields(field)
}

func holderStringPtr(value string) *string {
	return &value
}

// Validate validates the CreateHolderInput fields.
func (input *CreateHolderInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	var errs validation.FieldErrors

	switch {
	case input.Type == nil || *input.Type == "":
		errs.Append("type", "is required")
	case !isValidHolderType(*input.Type):
		errs.Append("type", "must be NATURAL_PERSON or LEGAL_PERSON")
	}

	if strings.TrimSpace(input.Name) == "" {
		errs.Append("name", "is required")
	}

	if strings.TrimSpace(input.Document) == "" {
		errs.Append("document", "is required")
	}

	validateHolderFigures(&errs, input.NaturalPerson, input.LegalPerson)

	if len(input.Metadata) > 0 {
		if err := core.ValidateMetadata(input.Metadata); err != nil {
			errs.Append("metadata", "invalid: "+err.Error())
		}
	}

	validateCustomFieldValues(&errs, input.CustomFields, false)

	return errs.OrNil()
}

// WithNullFields marks fields that should be sent as explicit JSON null in PATCH requests.
func (input *UpdateHolderInput) WithNullFields(fields ...string) *UpdateHolderInput {
	if input == nil {
		return nil
	}

	input.NullFields = append(input.NullFields, fields...)

	return input
}

// MarshalJSON emits only set fields plus fields explicitly marked for null removal.
func (input *UpdateHolderInput) MarshalJSON() ([]byte, error) {
	if input == nil {
		return []byte("null"), nil
	}

	if err := input.validateNullFieldConflicts(); err != nil {
		return nil, err
	}

	payload := map[string]any{}
	if input.ExternalID != nil {
		payload["externalId"] = input.ExternalID
	}

	if input.Name != nil {
		payload["name"] = input.Name
	}

	if input.Addresses != nil {
		payload["addresses"] = input.Addresses
	}

	if input.Contact != nil {
		payload["contact"] = input.Contact
	}

	if input.NaturalPerson != nil {
		payload["naturalPerson"] = input.NaturalPerson
	}

	if input.LegalPerson != nil {
		payload["legalPerson"] = input.LegalPerson
	}

	if input.Metadata != nil {
		payload["metadata"] = input.Metadata
	}

	if len(input.CustomFields) > 0 {
		payload[customFieldsField] = input.CustomFields
	}

	for _, field := range input.NullFields {
		field = strings.TrimSpace(field)
		if !validHolderNullFields[field] {
			return nil, fmt.Errorf("unsupported null field %q", field)
		}

		if parent, child, nested := strings.Cut(field, "."); nested {
			if err := nestNullField(payload, parent, child); err != nil {
				return nil, err
			}

			continue
		}

		payload[field] = nil
	}

	// NOTE: empty-payload rejection lives in Validate(), not here. MarshalJSON
	// trusts that the entity layer called Validate() first; reaching this
	// function with len(payload) == 0 indicates the entity skipped Validate(),
	// which is itself a bug. We intentionally let an empty `{}` go through
	// rather than emit a duplicate error message that fragments the source
	// of truth across two functions.
	return json.Marshal(payload)
}

// nestNullField writes "child": null inside the parent object, merged with the parent's
// set fields. A parent that is itself cleared already removes the child, so it wins.
func nestNullField(payload map[string]any, parent, child string) error {
	current, present := payload[parent]
	if present && current == nil {
		return nil
	}

	fields, merged := current.(map[string]json.RawMessage)
	if !merged {
		fields = map[string]json.RawMessage{}
	}

	if present && !merged {
		data, err := json.Marshal(current)
		if err != nil {
			return fmt.Errorf("marshal %s: %w", parent, err)
		}

		if err := json.Unmarshal(data, &fields); err != nil {
			return fmt.Errorf("merge null field into %s: %w", parent, err)
		}
	}

	fields[child] = json.RawMessage("null")
	payload[parent] = fields

	return nil
}

func (input *UpdateHolderInput) hasChanges() bool {
	if input == nil {
		return false
	}

	return input.ExternalID != nil ||
		input.Name != nil ||
		input.Addresses != nil ||
		input.Contact != nil ||
		input.NaturalPerson != nil ||
		input.LegalPerson != nil ||
		input.Metadata != nil ||
		len(input.CustomFields) > 0 ||
		len(input.NullFields) > 0
}

func (input *UpdateHolderInput) validateNullFieldConflicts() error {
	if input == nil {
		return nil
	}

	setFields := map[string]bool{
		"externalId":    input.ExternalID != nil,
		"name":          input.Name != nil,
		"addresses":     input.Addresses != nil,
		"contact":       input.Contact != nil,
		"naturalPerson": input.NaturalPerson != nil,
		"legalPerson":   input.LegalPerson != nil,
		"metadata":      input.Metadata != nil,
	}

	if np := input.NaturalPerson; np != nil {
		setFields["naturalPerson.monthlyGrossIncome"] = np.MonthlyGrossIncome != nil
	}

	if lp := input.LegalPerson; lp != nil {
		setFields["legalPerson.annualGrossRevenue"] = lp.AnnualGrossRevenue != nil
		setFields["legalPerson.totalAssets"] = lp.TotalAssets != nil
		setFields["legalPerson.soleProprietor"] = lp.SoleProprietor != nil
	}

	for _, field := range input.NullFields {
		field = strings.TrimSpace(field)
		if setFields[field] {
			return fmt.Errorf("field %q cannot be set and cleared in the same request", field)
		}
	}

	return nil
}

var validHolderNullFields = map[string]bool{
	"externalId":    true,
	"name":          true,
	"addresses":     true,
	"contact":       true,
	"naturalPerson": true,
	"legalPerson":   true,
	"metadata":      true,

	"naturalPerson.monthlyGrossIncome": true,
	"legalPerson.annualGrossRevenue":   true,
	"legalPerson.totalAssets":          true,
	"legalPerson.soleProprietor":       true,
}

func isValidHolderType(holderType string) bool {
	switch holderType {
	case HolderTypeNaturalPerson, HolderTypeLegalPerson:
		return true
	default:
		return false
	}
}

func validateCRMNullFields(fields []string, allowed map[string]bool) error {
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field == "" {
			return errors.New("null field cannot be empty")
		}

		if !allowed[field] {
			return fmt.Errorf("unsupported null field %q", field)
		}
	}

	return nil
}

// Validate validates the UpdateHolderInput fields.
func (input *UpdateHolderInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	if !input.hasChanges() {
		return errors.New("empty update payload not allowed")
	}

	var errs validation.FieldErrors

	validateHolderFigures(&errs, input.NaturalPerson, input.LegalPerson)

	if len(input.Metadata) > 0 {
		if err := core.ValidateMetadata(input.Metadata); err != nil {
			errs.Append("metadata", "invalid: "+err.Error())
		}
	}

	validateCustomFieldValues(&errs, input.CustomFields, true)

	if err := validateCRMNullFields(input.NullFields, validHolderNullFields); err != nil {
		errs.Append("nullFields", err.Error())
	}

	if err := input.validateNullFieldConflicts(); err != nil {
		errs.Append("nullFields", err.Error())
	}

	return errs.OrNil()
}

// UnmarshalJSON decodes a holder keeping every customFields number as a
// json.Number. Only that member is read with UseNumber; every other field
// decodes exactly as before.
func (h *Holder) UnmarshalJSON(data []byte) error {
	type plain Holder

	aux := struct {
		*plain

		CustomFields json.RawMessage `json:"customFields"`
	}{plain: (*plain)(h)}

	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}

	if aux.CustomFields == nil {
		return nil
	}

	values, err := decodeCustomFields(aux.CustomFields)
	if err != nil {
		return err
	}

	h.CustomFields = values

	return nil
}

// Holder represents a CRM holder.
//
// CustomFields holds the values the caller is authorized to read, keyed by
// field key; it is nil when the response carries none. Every number is a
// json.Number, even when the holder is decoded with a plain json.Unmarshal, so
// no digit is lost to float64. Dates are strings and booleans are bool.
type Holder struct {
	ID            *uuid.UUID     `json:"id,omitempty"`
	ExternalID    *string        `json:"externalId,omitempty"`
	Type          *string        `json:"type,omitempty"`
	Name          *string        `json:"name,omitempty"`
	Document      *string        `json:"document,omitempty"`
	Addresses     *Addresses     `json:"addresses,omitempty"`
	Contact       *Contact       `json:"contact,omitempty"`
	NaturalPerson *NaturalPerson `json:"naturalPerson,omitempty"`
	LegalPerson   *LegalPerson   `json:"legalPerson,omitempty"`
	Metadata      map[string]any `json:"metadata,omitempty"`
	CustomFields  map[string]any `json:"customFields,omitempty"`
	CreatedAt     time.Time      `json:"createdAt"`
	UpdatedAt     time.Time      `json:"updatedAt"`
	DeletedAt     *time.Time     `json:"deletedAt"`
}

// Addresses stores primary and additional holder addresses.
type Addresses struct {
	Primary     *Address `json:"primary,omitempty"`
	Additional1 *Address `json:"additional1,omitempty"`
	Additional2 *Address `json:"additional2,omitempty"`
}

// Contact stores holder contact information.
type Contact struct {
	PrimaryEmail   *string `json:"primaryEmail,omitempty"`
	SecondaryEmail *string `json:"secondaryEmail,omitempty"`
	MobilePhone    *string `json:"mobilePhone,omitempty"`
	OtherPhone     *string `json:"otherPhone,omitempty"`
}

// NaturalPerson stores natural-person holder details.
type NaturalPerson struct {
	FavoriteName *string `json:"favoriteName,omitempty"`
	SocialName   *string `json:"socialName,omitempty"`
	Gender       *string `json:"gender,omitempty"`
	BirthDate    *string `json:"birthDate,omitempty"`
	CivilStatus  *string `json:"civilStatus,omitempty"`
	Nationality  *string `json:"nationality,omitempty"`
	MotherName   *string `json:"motherName,omitempty"`
	FatherName   *string `json:"fatherName,omitempty"`
	Status       *string `json:"status,omitempty"`
	// MonthlyGrossIncome is the person's gross income per month.
	MonthlyGrossIncome *MonetaryAmount `json:"monthlyGrossIncome,omitempty"`
}

// LegalPerson stores legal-person holder details.
type LegalPerson struct {
	TradeName      *string         `json:"tradeName,omitempty"`
	Activity       *string         `json:"activity,omitempty"`
	Type           *string         `json:"type,omitempty"`
	FoundingDate   *string         `json:"foundingDate,omitempty"`
	Size           *string         `json:"size,omitempty"`
	Status         *string         `json:"status,omitempty"`
	Representative *Representative `json:"representative,omitempty"`
	// AnnualGrossRevenue is the company's gross revenue per year.
	AnnualGrossRevenue *MonetaryAmount `json:"annualGrossRevenue,omitempty"`
	// TotalAssets is the company's total assets.
	TotalAssets *MonetaryAmount `json:"totalAssets,omitempty"`
	// SoleProprietor marks the holder as a sole proprietor. Only meaningful on a
	// legal-person holder. Nil is absent from the wire: on an update the stored
	// value is kept; false and true overwrite it.
	SoleProprietor *bool `json:"soleProprietor,omitempty"`
}

// MonetaryAmount is a declared financial figure: an amount in one currency as of a
// reference date. The period it covers lives in the name of the field carrying it.
type MonetaryAmount struct {
	// Value is the non-negative amount, at most 20 integer and 10 fraction digits; Midaz
	// carries it as a decimal string. Round to at most 10 decimal places before setting.
	//
	// The scale of the decimal is sent as is, trailing zeros included: a value built from
	// "1500.10", or rounded to 2 places, is sent as "1500.10", and a value read from Midaz
	// is sent back with the scale it was received with. Value.String() omits trailing
	// zeros ("1500.1"); use Value.StringFixed(-Value.Exponent()) when the exponent is
	// negative to get the text with its scale. Leading zeros ("0015.10") are not preserved.
	Value *decimal.Decimal `json:"value"`
	// Currency is the ISO 4217 code of the amount.
	Currency string `json:"currency"`
	// ReferenceDate is the date the amount refers to, formatted as YYYY-MM-DD.
	ReferenceDate string `json:"referenceDate"`
}

// MarshalJSON emits the amount with the scale its decimal carries: value has as many
// fraction digits as the negative exponent says, and none when the exponent is zero or
// positive, so "1500.10" is sent as "1500.10" and not "1500.1". A nil Value is emitted
// as null. The receiver is a value so a MonetaryAmount marshals like a pointer to it.
func (amount MonetaryAmount) MarshalJSON() ([]byte, error) {
	var value json.RawMessage

	if amount.Value != nil {
		// StringFixed at the decimal's own scale never rounds and, unlike String(), never
		// writes scientific notation or trims zeros, whatever the decimal package's options
		// say. A negative exponent is kept as is (math.MinInt32 negates to itself, which
		// still matches); a zero or positive one is rescaled exactly to an integer.
		places := int32(0)
		if exponent := amount.Value.Exponent(); exponent < 0 {
			places = -exponent
		}

		text := amount.Value.StringFixed(places)

		// Follow the decimal package's own JSON switch, as the default encoding did.
		if !decimal.MarshalJSONWithoutQuotes {
			text = `"` + text + `"`
		}

		value = json.RawMessage(text)
	}

	return json.Marshal(struct {
		Value         json.RawMessage `json:"value"`
		Currency      string          `json:"currency"`
		ReferenceDate string          `json:"referenceDate"`
	}{
		Value:         value,
		Currency:      amount.Currency,
		ReferenceDate: amount.ReferenceDate,
	})
}

func validateHolderFigures(errs *validation.FieldErrors, naturalPerson *NaturalPerson, legalPerson *LegalPerson) {
	if naturalPerson != nil {
		naturalPerson.MonthlyGrossIncome.validate(errs, "naturalPerson.monthlyGrossIncome")
	}

	if legalPerson != nil {
		legalPerson.AnnualGrossRevenue.validate(errs, "legalPerson.annualGrossRevenue")
		legalPerson.TotalAssets.validate(errs, "legalPerson.totalAssets")
	}
}

// validate applies the Midaz boundary rules to a figure; an absent (nil) figure is valid.
func (amount *MonetaryAmount) validate(errs *validation.FieldErrors, field string) {
	if amount == nil {
		return
	}

	// Midaz accepts at most 20 integer and 10 fraction digits. NumDigits and Exponent read
	// the coefficient and scale without formatting the number.
	switch value := amount.Value; {
	case value == nil:
		errs.Append(field+".value", "is required")
	case value.IsNegative() || value.NumDigits()+int(value.Exponent()) > 20 || value.Exponent() < -10:
		errs.Append(field+".value", "must be a non-negative decimal with at most 20 integer and 10 fraction digits")
	}

	if core.ValidateCurrencyCode(amount.Currency) != nil {
		errs.Append(field+".currency", "must be an ISO 4217 currency code")
	}

	if _, err := time.Parse(time.DateOnly, amount.ReferenceDate); err != nil {
		errs.Append(field+".referenceDate", "must be a date in YYYY-MM-DD format")
	}
}

// Representative stores legal-person representative data.
type Representative struct {
	Name     *string `json:"name,omitempty"`
	Document *string `json:"document,omitempty"`
	Email    *string `json:"email,omitempty"`
	Role     *string `json:"role,omitempty"`
}
