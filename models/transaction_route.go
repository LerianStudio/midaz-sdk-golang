package models

import (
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

// CreateTransactionRouteInput is the SDK-native transaction-route creation payload.
type CreateTransactionRouteInput struct {
	Title           string         `json:"title,omitempty" example:"Charge Settlement"`
	Description     string         `json:"description,omitempty" example:"Settlement route for service charges"`
	Metadata        map[string]any `json:"metadata"`
	OperationRoutes []uuid.UUID    `json:"operationRoutes,omitempty" format:"uuid"`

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

	if len(input.OperationRoutes) == 0 {
		errs.Append("operationRoutes", "is required")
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

// UpdateTransactionRouteInput is the SDK-native transaction-route patch payload.
//
// All fields use omitempty so a zero-valued PATCH never sends accidental
// nullify directives. RFC 7396 merge-patch treats explicit null as "remove",
// so emitting metadata: null when the caller never set it would silently
// wipe server-side metadata.
type UpdateTransactionRouteInput struct {
	Title           string         `json:"title,omitempty" example:"Charge Settlement"`
	Description     string         `json:"description,omitempty" example:"Settlement route for service charges"`
	Metadata        map[string]any `json:"metadata,omitempty"`
	OperationRoutes *[]uuid.UUID   `json:"operationRoutes,omitempty" format:"uuid"`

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
		input.Alias != "" || input.OptionalOperationRoutes != nil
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
