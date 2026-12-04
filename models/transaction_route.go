package models

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation/core"
	"github.com/google/uuid"
)

// TransactionRoute is the SDK-native transaction route response (Track 7E — audit 7.1).
type TransactionRoute struct {
	ID              uuid.UUID        `json:"id,omitempty" example:"01965ed9-7fa4-75b2-8872-fc9e8509ab0a"`
	OrganizationID  uuid.UUID        `json:"organizationId,omitempty" example:"01965ed9-7fa4-75b2-8872-fc9e8509ab0a"`
	LedgerID        uuid.UUID        `json:"ledgerId,omitempty" example:"01965ed9-7fa4-75b2-8872-fc9e8509ab0a"`
	Title           string           `json:"title,omitempty" example:"Charge Settlement"`
	Description     string           `json:"description,omitempty" example:"Settlement route for service charges"`
	Metadata        map[string]any   `json:"metadata,omitempty"`
	OperationRoutes []OperationRoute `json:"operationRoutes,omitempty"`
	CreatedAt       time.Time        `json:"createdAt" example:"2025-01-01T00:00:00Z"`
	UpdatedAt       time.Time        `json:"updatedAt" example:"2025-01-01T00:00:00Z"`
	DeletedAt       *time.Time       `json:"deletedAt" example:"2025-01-01T00:00:00Z"`

	// Alias is the transaction route's alias, served by the /v2 routes of
	// Midaz v4.5.0 or later. It is empty when the route has no alias, when the
	// server is older, and on every /v1 response: the /v1 surface does not
	// serve it and refuses it in a request body.
	Alias string `json:"alias,omitempty" example:"pix_out"`

	// OptionalOperationRoutes are the operation routes the transaction route
	// accepts but does not require, in the order the server serves them.
	// Served by the /v2 routes of Midaz v4.3.0 or later. It is empty when the
	// route has none, when the server is older, and on every /v1 response: the
	// /v1 surface does not serve it and refuses it in a request body.
	OptionalOperationRoutes []OperationRoute `json:"optionalOperationRoutes,omitempty"`
}

// operationRouteListsRule is the refusal text for an input that fills both
// lists of links.
const operationRouteListsRule = "cannot be set with OperationRoutes; set OperationRoutes or OperationRouteLinks, not both"

// appendRouteLinkErrors records, for each link with an alias, an alias that
// breaks the route-alias rule or repeats the alias of an earlier link. The
// field is operationRoutes[i].alias, the name the server uses, because the
// links are sent under operationRoutes.
func appendRouteLinkErrors(errs *validation.FieldErrors, links []TransactionRouteLink) {
	firstIndexByAlias := make(map[string]int, len(links))

	for i, link := range links {
		if link.Alias == "" {
			continue
		}

		field := fmt.Sprintf("operationRoutes[%d].alias", i)

		if !isValidRouteAlias(link.Alias) {
			errs.Append(field, routeAliasRule)
			continue
		}

		if first, seen := firstIndexByAlias[link.Alias]; seen {
			errs.Append(field, fmt.Sprintf("repeats alias %q of operationRoutes[%d]; each link needs its own alias", link.Alias, first))
			continue
		}

		firstIndexByAlias[link.Alias] = i
	}
}

// TransactionRouteLink is one link between a transaction route and an
// operation route, sent as an item of OperationRouteLinks. It is always sent
// as an object: ID always, Alias only when filled and Optional only when true.
// To send plain IDs, use OperationRoutes instead. Valid on /v2 only, from
// Midaz v4.5.0.
type TransactionRouteLink struct {
	// ID is the ID of the linked operation route.
	ID uuid.UUID `json:"id" format:"uuid" example:"01965ed9-7fa4-75b2-8872-fc9e8509ab0a"`

	// Alias is the optional alias of the link: 1 to 100 letters, digits, '_'
	// or '-', not read as a UUID, with or without hyphens, and not repeated by
	// another link of the same list. Validate refuses any other value; the
	// value is sent as typed. Empty means the link has no alias and is
	// omitted from the item.
	Alias string `json:"alias,omitempty" example:"src"`

	// Optional marks the link as accepted but not required by the transaction
	// route. False is omitted from the item, and the server then links the
	// operation route as required.
	Optional bool `json:"optional,omitempty" example:"true"`
}

// CreateTransactionRouteInput is the SDK-native transaction-route creation payload.
type CreateTransactionRouteInput struct {
	Title       string         `json:"title,omitempty" example:"Charge Settlement"`
	Description string         `json:"description,omitempty" example:"Settlement route for service charges"`
	Metadata    map[string]any `json:"metadata"`

	// OperationRoutes are the IDs of the operation routes the new transaction
	// route requires, sent as plain IDs. Fill it or OperationRouteLinks, not
	// both; Validate requires one of them.
	OperationRoutes []uuid.UUID `json:"operationRoutes,omitempty" format:"uuid"`

	// Alias is the optional alias of the new transaction route: 1 to 100
	// letters, digits, '_' or '-', and not read as a UUID, with or without
	// hyphens. Validate refuses any other value; the value is sent as typed.
	// Empty is omitted from the body. Valid on /v2 only, from Midaz v4.5.0;
	// the /v1 facade refuses a filled alias before sending, because the /v1
	// server rejects the field (code 0053).
	Alias string `json:"alias,omitempty" example:"pix_out"`

	// OptionalOperationRoutes are the IDs of the operation routes the new
	// transaction route accepts but does not require. An empty list is omitted
	// from the body, and the server then assumes none. Valid on /v2 only, from
	// Midaz v4.3.0; the /v1 facade refuses a non-empty list before sending,
	// because the /v1 server rejects the field (code 0053).
	OptionalOperationRoutes []uuid.UUID `json:"optionalOperationRoutes,omitempty" format:"uuid"`

	// OperationRouteLinks are the links of the new transaction route as
	// objects, each with the operation route ID, an optional alias and
	// whether the link is optional, sent in the given order under the JSON
	// key operationRoutes. When filled it is the whole list, and an empty
	// list is not sent. When filled, OperationRoutes is not sent, even if
	// Validate was not called. Fill it or OperationRoutes, not both; Validate
	// refuses both and checks each alias. Valid on /v2 only, from Midaz
	// v4.5.0; the /v1 facade refuses a non-empty list before sending, because
	// the /v1 server rejects objects in operationRoutes (code 0094).
	OperationRouteLinks []TransactionRouteLink `json:"-"`

	// parseErr stashes any UUID-parse failure from NewCreateTransactionRouteInput
	// so it can surface from Validate(). Unexported, deliberately tag-free.
	parseErr error
}

// Validate validates the CreateTransactionRouteInput fields.
func (input *CreateTransactionRouteInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	// parseErr from constructor takes precedence — caller passed
	// malformed UUIDs and the rest of validation is moot.
	if input.parseErr != nil {
		return input.parseErr
	}

	var errs validation.FieldErrors

	if input.Title == "" {
		errs.Append("title", "is required")
	} else {
		appendRouteTextLength(&errs, input.Title, maxRouteTitleLength, "title")
	}

	appendRouteTextLength(&errs, input.Description, maxRouteDescriptionLength, "description")

	switch {
	case len(input.OperationRoutes) == 0 && len(input.OperationRouteLinks) == 0:
		errs.Append("operationRoutes", "is required")
	case len(input.OperationRoutes) > 0 && len(input.OperationRouteLinks) > 0:
		errs.Append("operationRouteLinks", operationRouteListsRule)
	}

	appendRouteLinkErrors(&errs, input.OperationRouteLinks)

	if input.Alias != "" && !isValidRouteAlias(input.Alias) {
		errs.Append("alias", routeAliasRule)
	}

	if input.Metadata != nil {
		if err := core.ValidateMetadata(input.Metadata); err != nil {
			errs.Append("metadata", "invalid: "+err.Error())
		}
	}

	return errs.OrNil()
}

// MarshalJSON emits the creation body from the struct tags. When
// OperationRouteLinks is filled, its links are sent under operationRoutes in
// place of OperationRoutes; every other key keeps its position and value.
// Without links the body is the one the tags alone produce. The receiver is a
// value so the input encodes the same way by value and by pointer.
// The method always encodes with json.Marshal, so '<', '>' and '&' in
// strings are escaped as \u003c, \u003e and \u0026 even when the input is
// encoded by a json.Encoder with SetEscapeHTML(false).
func (input CreateTransactionRouteInput) MarshalJSON() ([]byte, error) {
	type plain CreateTransactionRouteInput

	body := plain(input)
	if len(body.OperationRouteLinks) == 0 {
		return json.Marshal(body)
	}

	// A placeholder keeps the operationRoutes key in its tag position; its
	// value is then swapped for the links.
	body.OperationRoutes = []uuid.UUID{uuid.Nil}

	return marshalWithOperationRouteLinks(body, body.OperationRouteLinks)
}

// UpdateTransactionRouteInput is the SDK-native transaction-route patch payload.
//
// All fields use omitempty so a zero-valued PATCH never sends accidental
// nullify directives. RFC 7396 merge-patch treats explicit null as "remove",
// so emitting metadata: null when the caller never set it would silently
// wipe server-side metadata.
type UpdateTransactionRouteInput struct {
	Title       string         `json:"title,omitempty" example:"Charge Settlement"`
	Description string         `json:"description,omitempty" example:"Settlement route for service charges"`
	Metadata    map[string]any `json:"metadata,omitempty"`

	// OperationRoutes replaces the IDs of the operation routes the transaction
	// route requires, sent as plain IDs. A nil pointer leaves them unchanged
	// and is omitted from the body. Set it or OperationRouteLinks, not both.
	OperationRoutes *[]uuid.UUID `json:"operationRoutes,omitempty" format:"uuid"`

	// Alias sets the alias of a transaction route that has none: 1 to 100
	// letters, digits, '_' or '-', and not read as a UUID, with or without
	// hyphens. Validate refuses any other value; the value is sent as typed.
	// Empty is omitted from the body, so the SDK never asks to remove an
	// alias; the server refuses to change or remove one already set (code
	// 0584). Valid on /v2 only, from Midaz v4.5.0; the /v1 facade refuses a
	// filled alias before sending, because the /v1 server rejects the field
	// (code 0053).
	Alias string `json:"alias,omitempty" example:"pix_out"`

	// OptionalOperationRoutes replaces the IDs of the operation routes the
	// transaction route accepts but does not require. A nil pointer leaves
	// them unchanged and is omitted from the body; a pointer to an empty list
	// is sent as [] and clears them. Valid on /v2 only, from Midaz v4.3.0; the
	// /v1 facade refuses any non-nil value before sending, the empty list
	// included, because the /v1 server rejects the field (code 0053).
	OptionalOperationRoutes *[]uuid.UUID `json:"optionalOperationRoutes,omitempty" format:"uuid"`

	// OperationRouteLinks replaces the links of the transaction route with
	// objects, each with the operation route ID, an optional alias and
	// whether the link is optional, sent in the given order under the JSON
	// key operationRoutes. A nil pointer leaves the links unchanged and is
	// omitted from the body; a pointer to an empty list is sent as []. When
	// set, it is the whole list and OperationRoutes is not sent, even if
	// Validate was not called. Set it or OperationRoutes, not both; Validate
	// refuses both and checks each alias. Observed on a local development
	// build of the ledger, not on the v4.5.0 release: a link sent without
	// alias keeps the alias it already has, and an optional link is not
	// removed from the route only because it is missing from this list.
	// Valid on /v2 only, from Midaz v4.5.0; the /v1 facade refuses any
	// non-nil value before sending, the empty list included, because the /v1
	// server rejects objects in operationRoutes (code 0094).
	OperationRouteLinks *[]TransactionRouteLink `json:"-"`
}

// Validate validates the UpdateTransactionRouteInput fields.
func (input *UpdateTransactionRouteInput) Validate() error {
	if input == nil {
		return errors.New("input cannot be nil")
	}

	if !input.hasChanges() {
		return errors.New("empty update payload not allowed")
	}

	var errs validation.FieldErrors

	appendRouteTextLength(&errs, input.Title, maxRouteTitleLength, "title")
	appendRouteTextLength(&errs, input.Description, maxRouteDescriptionLength, "description")

	if input.OperationRouteLinks != nil {
		if input.OperationRoutes != nil {
			errs.Append("operationRouteLinks", operationRouteListsRule)
		}

		appendRouteLinkErrors(&errs, *input.OperationRouteLinks)
	}

	if input.Alias != "" && !isValidRouteAlias(input.Alias) {
		errs.Append("alias", routeAliasRule)
	}

	if input.Metadata != nil {
		if err := core.ValidateMetadata(input.Metadata); err != nil {
			errs.Append("metadata", "invalid: "+err.Error())
		}
	}

	return errs.OrNil()
}

func (input *UpdateTransactionRouteInput) hasChanges() bool {
	if input == nil {
		return false
	}

	return input.Title != "" || input.Description != "" || input.Metadata != nil || input.OperationRoutes != nil ||
		input.Alias != "" || input.OptionalOperationRoutes != nil || input.OperationRouteLinks != nil
}

// MarshalJSON emits the patch body from the struct tags. When
// OperationRouteLinks is set, its links are sent under operationRoutes in
// place of OperationRoutes, a pointer to an empty list as []; every other key
// keeps its position and value. Without links the body is the one the tags
// alone produce. The receiver is a value so the input encodes the same way by
// value and by pointer.
// The method always encodes with json.Marshal, so '<', '>' and '&' in
// strings are escaped as \u003c, \u003e and \u0026 even when the input is
// encoded by a json.Encoder with SetEscapeHTML(false).
func (input UpdateTransactionRouteInput) MarshalJSON() ([]byte, error) {
	type plain UpdateTransactionRouteInput

	body := plain(input)
	if body.OperationRouteLinks == nil {
		return json.Marshal(body)
	}

	// A placeholder keeps the operationRoutes key in its tag position; its
	// value is then swapped for the links.
	body.OperationRoutes = &[]uuid.UUID{}

	return marshalWithOperationRouteLinks(body, *body.OperationRouteLinks)
}

// marshalWithOperationRouteLinks encodes body, whose operationRoutes key holds
// a placeholder, and swaps the value of that top-level key for links. The
// other keys keep their order and their encoded bytes.
func marshalWithOperationRouteLinks(body any, links []TransactionRouteLink) ([]byte, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	linksJSON, err := json.Marshal(links)
	if err != nil {
		return nil, err
	}

	decoder := json.NewDecoder(bytes.NewReader(encoded))

	if _, err := decoder.Token(); err != nil {
		return nil, err
	}

	// bytes.Buffer writes never fail; the results are discarded explicitly,
	// as the repository does for its strings.Builder writes.
	var out bytes.Buffer

	_ = out.WriteByte('{')

	for first := true; decoder.More(); first = false {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}

		key, ok := token.(string)
		if !ok {
			return nil, fmt.Errorf("unexpected token %v in transaction route body", token)
		}

		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}

		keyJSON, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}

		if !first {
			_ = out.WriteByte(',')
		}

		_, _ = out.Write(keyJSON)
		_ = out.WriteByte(':')

		if key == "operationRoutes" {
			_, _ = out.Write(linksJSON)
		} else {
			_, _ = out.Write(value)
		}
	}

	_ = out.WriteByte('}')

	return out.Bytes(), nil
}

// NewCreateTransactionRouteInput creates a new CreateTransactionRouteInput with required fields.
//
// Parameters:
//   - title: Short text summarizing the purpose of the transaction
//   - description: A description for the Transaction Route
//
// Returns:
//   - A pointer to the newly created CreateTransactionRouteInput
func NewCreateTransactionRouteInput(title, description string, operationRoutes []string) *CreateTransactionRouteInput {
	// Convert string UUIDs to uuid.UUID type
	var parseErr error

	uuidRoutes := make([]uuid.UUID, 0, len(operationRoutes))

	for i, routeStr := range operationRoutes {
		routeUUID, err := uuid.Parse(routeStr)
		if err != nil {
			parseErr = fmt.Errorf("operationRoutes[%d] must be a valid UUID: %w", i, err)
			uuidRoutes = nil

			break
		}

		uuidRoutes = append(uuidRoutes, routeUUID)
	}

	return &CreateTransactionRouteInput{
		Title:           title,
		Description:     description,
		OperationRoutes: uuidRoutes,
		parseErr:        parseErr,
	}
}

// WithMetadata sets the metadata for CreateTransactionRouteInput.
//
// Parameters:
//   - metadata: A map of key-value pairs to store as metadata
//
// Returns:
//   - A pointer to the modified CreateTransactionRouteInput for method chaining
func (input *CreateTransactionRouteInput) WithMetadata(metadata map[string]any) *CreateTransactionRouteInput {
	if input == nil {
		return nil
	}

	input.Metadata = cloneAnyMap(metadata)

	return input
}

// WithAlias sets the alias for CreateTransactionRouteInput. Valid on /v2 only,
// from Midaz v4.5.0; the /v1 facade refuses it. Validate checks the format.
//
// Parameters:
//   - alias: The alias of the new transaction route, sent as typed
//
// Returns:
//   - A pointer to the modified CreateTransactionRouteInput for method chaining
func (input *CreateTransactionRouteInput) WithAlias(alias string) *CreateTransactionRouteInput {
	if input == nil {
		return nil
	}

	input.Alias = alias

	return input
}

// WithOptionalOperationRoutes sets the optional operation routes for
// CreateTransactionRouteInput. The list is copied; an empty list is omitted
// from the body. Valid on /v2 only, from Midaz v4.3.0; the /v1 facade refuses
// a non-empty list.
//
// Parameters:
//   - routes: The IDs of the operation routes the route accepts but does not require
//
// Returns:
//   - A pointer to the modified CreateTransactionRouteInput for method chaining
func (input *CreateTransactionRouteInput) WithOptionalOperationRoutes(routes []uuid.UUID) *CreateTransactionRouteInput {
	if input == nil {
		return nil
	}

	input.OptionalOperationRoutes = slices.Clone(routes)

	return input
}

// WithOperationRouteLinks sets the links of CreateTransactionRouteInput as
// objects, sent under operationRoutes in the given order. The list is copied;
// an empty list is not sent. Fill it or OperationRoutes, not both. Valid on
// /v2 only, from Midaz v4.5.0; the /v1 facade refuses a non-empty list.
// Validate checks each alias.
//
// Parameters:
//   - links: The links to the operation routes, each with ID, optional alias and optionality
//
// Returns:
//   - A pointer to the modified CreateTransactionRouteInput for method chaining
func (input *CreateTransactionRouteInput) WithOperationRouteLinks(links []TransactionRouteLink) *CreateTransactionRouteInput {
	if input == nil {
		return nil
	}

	input.OperationRouteLinks = slices.Clone(links)

	return input
}

// NewUpdateTransactionRouteInput creates a new UpdateTransactionRouteInput.
//
// Returns:
//   - A pointer to the newly created UpdateTransactionRouteInput
func NewUpdateTransactionRouteInput() *UpdateTransactionRouteInput {
	return &UpdateTransactionRouteInput{}
}

// WithTitle sets the title for UpdateTransactionRouteInput.
//
// Parameters:
//   - title: The new title for the transaction route
//
// Returns:
//   - A pointer to the modified UpdateTransactionRouteInput for method chaining
func (input *UpdateTransactionRouteInput) WithTitle(title string) *UpdateTransactionRouteInput {
	if input == nil {
		return nil
	}

	input.Title = title

	return input
}

// WithDescription sets the description for UpdateTransactionRouteInput.
//
// Parameters:
//   - description: The new description for the transaction route
//
// Returns:
//   - A pointer to the modified UpdateTransactionRouteInput for method chaining
func (input *UpdateTransactionRouteInput) WithDescription(description string) *UpdateTransactionRouteInput {
	if input == nil {
		return nil
	}

	input.Description = description

	return input
}

// WithMetadata sets the metadata for UpdateTransactionRouteInput.
//
// Parameters:
//   - metadata: A map of key-value pairs to store as metadata
//
// Returns:
//   - A pointer to the modified UpdateTransactionRouteInput for method chaining
func (input *UpdateTransactionRouteInput) WithMetadata(metadata map[string]any) *UpdateTransactionRouteInput {
	if input == nil {
		return nil
	}

	input.Metadata = cloneAnyMap(metadata)

	return input
}

// WithAlias sets the alias for UpdateTransactionRouteInput, for a route that
// has none. Valid on /v2 only, from Midaz v4.5.0; the /v1 facade refuses it.
// Validate checks the format, and the server refuses to change an alias
// already set (code 0584).
//
// Parameters:
//   - alias: The alias of the transaction route, sent as typed
//
// Returns:
//   - A pointer to the modified UpdateTransactionRouteInput for method chaining
func (input *UpdateTransactionRouteInput) WithAlias(alias string) *UpdateTransactionRouteInput {
	if input == nil {
		return nil
	}

	input.Alias = alias

	return input
}

// WithOptionalOperationRoutes replaces the optional operation routes for
// UpdateTransactionRouteInput. The list is copied and always sent: an empty or
// nil list is sent as [] and clears the optional routes. Valid on /v2 only,
// from Midaz v4.3.0; the /v1 facade refuses it, the empty list included.
//
// Parameters:
//   - routes: The IDs of the operation routes the route accepts but does not require
//
// Returns:
//   - A pointer to the modified UpdateTransactionRouteInput for method chaining
func (input *UpdateTransactionRouteInput) WithOptionalOperationRoutes(routes []uuid.UUID) *UpdateTransactionRouteInput {
	if input == nil {
		return nil
	}

	cloned := slices.Clone(routes)
	if cloned == nil {
		cloned = []uuid.UUID{}
	}

	input.OptionalOperationRoutes = &cloned

	return input
}

// WithOperationRouteLinks replaces the links of UpdateTransactionRouteInput
// with objects, sent under operationRoutes in the given order. The list is
// copied and always sent: an empty or nil list is sent as []. Set it or
// OperationRoutes, not both. Valid on /v2 only, from Midaz v4.5.0; the /v1
// facade refuses it, the empty list included. Validate checks each alias.
//
// Parameters:
//   - links: The links to the operation routes, each with ID, optional alias and optionality
//
// Returns:
//   - A pointer to the modified UpdateTransactionRouteInput for method chaining
func (input *UpdateTransactionRouteInput) WithOperationRouteLinks(links []TransactionRouteLink) *UpdateTransactionRouteInput {
	if input == nil {
		return nil
	}

	cloned := slices.Clone(links)
	if cloned == nil {
		cloned = []TransactionRouteLink{}
	}

	input.OperationRouteLinks = &cloned

	return input
}
