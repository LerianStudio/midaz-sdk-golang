package models

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Operation route IDs served by the local ledger in the captured exchanges
// (openspec change expose-organization-accounting-routes, capturas/).
var (
	capturedSourceRouteID      = uuid.MustParse("01a23816-880d-7b1c-9b81-97ab3ad63228")
	capturedDestinationRouteID = uuid.MustParse("01a23816-881e-7b9d-80c8-c9998d7fcf42")
	capturedOptionalRouteID    = uuid.MustParse("01a23816-8833-7057-9388-76cc64f4bb0d")
)

// capturedCreatedTransactionRouteJSON is the response body of
// POST /v2/organizations/{id}/transaction-routes with alias "pix_out" and one
// optional operation route (capture tr-org-criacao-com-alias-e-opcional). The
// route was created on the organization, so it carries no ledgerId.
const capturedCreatedTransactionRouteJSON = `{"id":"01a23816-8844-795e-9373-10d20c05b20c","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"Pix out","description":"Pix out route","metadata":{"channel":"pix"},"createdAt":"2026-12-02T18:48:50.50061Z","updatedAt":"2026-12-02T18:48:50.50061Z","deletedAt":null,"alias":"pix_out",` +
	`"operationRoutes":[{"id":"01a23816-881e-7b9d-80c8-c9998d7fcf42","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR destination","description":"TR destination description","code":"TR-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.462759Z","updatedAt":"2026-12-02T18:48:50.462759Z","deletedAt":null},` +
	`{"id":"01a23816-880d-7b1c-9b81-97ab3ad63228","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR source","description":"TR source description","code":"TR-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.445725Z","updatedAt":"2026-12-02T18:48:50.445725Z","deletedAt":null}],` +
	`"optionalOperationRoutes":[{"id":"01a23816-8833-7057-9388-76cc64f4bb0d","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR optional fee","description":"TR optional fee description","code":"TR-OPT-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.483018Z","updatedAt":"2026-12-02T18:48:50.483018Z","deletedAt":null}]}`

// capturedClearedTransactionRouteJSON is the response body of
// PATCH /v2/organizations/{id}/transaction-routes/{id} with
// "optionalOperationRoutes":[] (capture tr-org-edicao-limpa-opcionais).
const capturedClearedTransactionRouteJSON = `{"id":"01a23816-8844-795e-9373-10d20c05b20c","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"Pix out edited","description":"Pix out route","metadata":{"channel":"pix"},"createdAt":"2026-12-02T18:48:50.50061Z","updatedAt":"2026-12-02T18:48:50.607544Z","deletedAt":null,"alias":"pix_out",` +
	`"operationRoutes":[{"id":"01a23816-881e-7b9d-80c8-c9998d7fcf42","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR destination","description":"TR destination description","code":"TR-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.462759Z","updatedAt":"2026-12-02T18:48:50.462759Z","deletedAt":null},` +
	`{"id":"01a23816-880d-7b1c-9b81-97ab3ad63228","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR source","description":"TR source description","code":"TR-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.445725Z","updatedAt":"2026-12-02T18:48:50.445725Z","deletedAt":null}],` +
	`"optionalOperationRoutes":[]}`

// capturedV1TransactionRouteJSON is the first item of
// GET /v1/organizations/{id}/ledgers/{id}/transaction-routes (capture
// tr-v1-listagem-ignora-alias): the same route as above, served by /v1 without
// alias and without optionalOperationRoutes.
const capturedV1TransactionRouteJSON = `{"id":"01a23816-8844-795e-9373-10d20c05b20c","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"Pix out","description":"Pix out route","metadata":{"channel":"pix"},` +
	`"operationRoutes":[{"id":"01a23816-880d-7b1c-9b81-97ab3ad63228","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR source","description":"TR source description","code":"TR-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.445725Z","updatedAt":"2026-12-02T18:48:50.445725Z","deletedAt":null},` +
	`{"id":"01a23816-881e-7b9d-80c8-c9998d7fcf42","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR destination","description":"TR destination description","code":"TR-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.462759Z","updatedAt":"2026-12-02T18:48:50.462759Z","deletedAt":null},` +
	`{"id":"01a23816-8833-7057-9388-76cc64f4bb0d","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR optional fee","description":"TR optional fee description","code":"TR-OPT-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.483018Z","updatedAt":"2026-12-02T18:48:50.483018Z","deletedAt":null}],` +
	`"createdAt":"2026-12-02T18:48:50.50061Z","updatedAt":"2026-12-02T18:48:50.50061Z","deletedAt":null}`

// linkAliasTransactionRouteJSON is a /v2 transaction route response whose
// links carry aliases: the required source link with alias "src", the
// required destination link without alias and the optional link with alias
// "fees". Derived from capturedCreatedTransactionRouteJSON by adding the
// alias of each link, the shape the local ledger serves.
const linkAliasTransactionRouteJSON = `{"id":"01a23816-8844-795e-9373-10d20c05b20c","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"Pix out","description":"Pix out route","metadata":{"channel":"pix"},"createdAt":"2026-12-02T18:48:50.50061Z","updatedAt":"2026-12-02T18:48:50.50061Z","deletedAt":null,"alias":"pix_out",` +
	`"operationRoutes":[{"id":"01a23816-881e-7b9d-80c8-c9998d7fcf42","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR destination","description":"TR destination description","code":"TR-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.462759Z","updatedAt":"2026-12-02T18:48:50.462759Z","deletedAt":null},` +
	`{"id":"01a23816-880d-7b1c-9b81-97ab3ad63228","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR source","description":"TR source description","code":"TR-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.445725Z","updatedAt":"2026-12-02T18:48:50.445725Z","deletedAt":null,"alias":"src"}],` +
	`"optionalOperationRoutes":[{"id":"01a23816-8833-7057-9388-76cc64f4bb0d","organizationId":"01a23816-8781-7382-bf7d-7e22c431aa11","title":"TR optional fee","description":"TR optional fee description","code":"TR-OPT-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-02T18:48:50.483018Z","updatedAt":"2026-12-02T18:48:50.483018Z","deletedAt":null,"alias":"fees"}]}`

func TestTransactionRouteInputs_NewBuildersNilSafe(t *testing.T) {
	var (
		create *CreateTransactionRouteInput
		update *UpdateTransactionRouteInput
	)

	require.NotPanics(t, func() {
		assert.Nil(t, create.WithAlias("pix_out"))
		assert.Nil(t, create.WithOptionalOperationRoutes([]uuid.UUID{capturedOptionalRouteID}))
		assert.Nil(t, update.WithAlias("pix_out"))
		assert.Nil(t, update.WithOptionalOperationRoutes([]uuid.UUID{capturedOptionalRouteID}))
	})
}

func TestTransactionRouteInputs_NewBuildersReturnReceiverAndCopy(t *testing.T) {
	routes := []uuid.UUID{capturedOptionalRouteID}

	create := NewCreateTransactionRouteInput("Pix out", "Pix out route", nil)
	assert.Same(t, create, create.WithAlias("pix_out"))
	assert.Same(t, create, create.WithOptionalOperationRoutes(routes))

	update := NewUpdateTransactionRouteInput()
	assert.Same(t, update, update.WithAlias("pix_out"))
	assert.Same(t, update, update.WithOptionalOperationRoutes(routes))

	routes[0] = capturedSourceRouteID

	assert.Equal(t, "pix_out", create.Alias)
	assert.Equal(t, []uuid.UUID{capturedOptionalRouteID}, create.OptionalOperationRoutes)
	assert.Equal(t, "pix_out", update.Alias)
	require.NotNil(t, update.OptionalOperationRoutes)
	assert.Equal(t, []uuid.UUID{capturedOptionalRouteID}, *update.OptionalOperationRoutes)

	// The update builder always stores the pointer: nil and empty both mean clear.
	for _, emptyRoutes := range [][]uuid.UUID{nil, {}} {
		cleared := NewUpdateTransactionRouteInput().WithOptionalOperationRoutes(emptyRoutes)
		require.NotNil(t, cleared.OptionalOperationRoutes)
		assert.NotNil(t, *cleared.OptionalOperationRoutes)
		assert.Empty(t, *cleared.OptionalOperationRoutes)
	}
}

func TestTransactionRouteInputs_SerializedBody(t *testing.T) {
	requiredRoutes := []string{capturedSourceRouteID.String(), capturedDestinationRouteID.String()}
	optionalRoutes := []uuid.UUID{capturedOptionalRouteID}
	requiredRouteIDs := []uuid.UUID{capturedSourceRouteID, capturedDestinationRouteID}

	tests := []struct {
		name     string
		input    any
		expected string
	}{
		{
			name:  "opcionais-na-criacao",
			input: NewCreateTransactionRouteInput("Pix out", "Pix out route", requiredRoutes).WithOptionalOperationRoutes(optionalRoutes),
			expected: `{"title":"Pix out","description":"Pix out route","metadata":null,` +
				`"operationRoutes":["01a23816-880d-7b1c-9b81-97ab3ad63228","01a23816-881e-7b9d-80c8-c9998d7fcf42"],` +
				`"optionalOperationRoutes":["01a23816-8833-7057-9388-76cc64f4bb0d"]}`,
		},
		{
			name:  "opcionais-omitidas-na-criacao: not set",
			input: NewCreateTransactionRouteInput("Pix out", "Pix out route", requiredRoutes),
			expected: `{"title":"Pix out","description":"Pix out route","metadata":null,` +
				`"operationRoutes":["01a23816-880d-7b1c-9b81-97ab3ad63228","01a23816-881e-7b9d-80c8-c9998d7fcf42"]}`,
		},
		{
			name:  "opcionais-omitidas-na-criacao: empty list",
			input: NewCreateTransactionRouteInput("Pix out", "Pix out route", requiredRoutes).WithOptionalOperationRoutes([]uuid.UUID{}),
			expected: `{"title":"Pix out","description":"Pix out route","metadata":null,` +
				`"operationRoutes":["01a23816-880d-7b1c-9b81-97ab3ad63228","01a23816-881e-7b9d-80c8-c9998d7fcf42"]}`,
		},
		{
			name:     "opcionais-nao-informadas-na-edicao",
			input:    NewUpdateTransactionRouteInput().WithTitle("Pix out edited"),
			expected: `{"title":"Pix out edited"}`,
		},
		{
			name:     "opcionais-limpas-na-edicao: empty list",
			input:    NewUpdateTransactionRouteInput().WithOptionalOperationRoutes([]uuid.UUID{}),
			expected: `{"optionalOperationRoutes":[]}`,
		},
		{
			name:     "opcionais-limpas-na-edicao: nil list",
			input:    NewUpdateTransactionRouteInput().WithOptionalOperationRoutes(nil),
			expected: `{"optionalOperationRoutes":[]}`,
		},
		{
			name:     "opcionais-limpas-na-edicao: field set directly",
			input:    &UpdateTransactionRouteInput{Title: "Pix out edited", OptionalOperationRoutes: &[]uuid.UUID{}},
			expected: `{"title":"Pix out edited","optionalOperationRoutes":[]}`,
		},
		{
			name:     "opcionais-substituidas-na-edicao",
			input:    NewUpdateTransactionRouteInput().WithOptionalOperationRoutes(optionalRoutes),
			expected: `{"optionalOperationRoutes":["01a23816-8833-7057-9388-76cc64f4bb0d"]}`,
		},
		{
			name: "alias-na-criacao",
			input: NewCreateTransactionRouteInput("Pix out", "Pix out route", requiredRoutes).
				WithAlias("pix_out").WithOptionalOperationRoutes(optionalRoutes).WithMetadata(map[string]any{"channel": "pix"}),
			expected: `{"title":"Pix out","description":"Pix out route","metadata":{"channel":"pix"},` +
				`"operationRoutes":["01a23816-880d-7b1c-9b81-97ab3ad63228","01a23816-881e-7b9d-80c8-c9998d7fcf42"],` +
				`"alias":"pix_out","optionalOperationRoutes":["01a23816-8833-7057-9388-76cc64f4bb0d"]}`,
		},
		{
			name:     "alias-na-edicao",
			input:    NewUpdateTransactionRouteInput().WithAlias("pix_out"),
			expected: `{"alias":"pix_out"}`,
		},
		{
			name:  "alias-omitido: create",
			input: NewCreateTransactionRouteInput("Pix out", "Pix out route", requiredRoutes).WithAlias(""),
			expected: `{"title":"Pix out","description":"Pix out route","metadata":null,` +
				`"operationRoutes":["01a23816-880d-7b1c-9b81-97ab3ad63228","01a23816-881e-7b9d-80c8-c9998d7fcf42"]}`,
		},
		{
			name:     "alias-omitido: update",
			input:    NewUpdateTransactionRouteInput().WithDescription("Pix out route").WithAlias(""),
			expected: `{"description":"Pix out route"}`,
		},
		{
			// Literal produced by origin/develop for the same input.
			name: "corpo-de-criacao-inalterado",
			input: NewCreateTransactionRouteInput("Pix out", "Pix out route", requiredRoutes).
				WithMetadata(map[string]any{"channel": "pix"}),
			expected: `{"title":"Pix out","description":"Pix out route","metadata":{"channel":"pix"},` +
				`"operationRoutes":["01a23816-880d-7b1c-9b81-97ab3ad63228","01a23816-881e-7b9d-80c8-c9998d7fcf42"]}`,
		},
		{
			// Literal produced by origin/develop for the same input.
			name: "corpo-de-edicao-inalterado",
			input: &UpdateTransactionRouteInput{
				Title:           "Pix out edited",
				Description:     "Pix out route",
				Metadata:        map[string]any{"channel": "pix"},
				OperationRoutes: &requiredRouteIDs,
			},
			expected: `{"title":"Pix out edited","description":"Pix out route","metadata":{"channel":"pix"},` +
				`"operationRoutes":["01a23816-880d-7b1c-9b81-97ab3ad63228","01a23816-881e-7b9d-80c8-c9998d7fcf42"]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.input)
			require.NoError(t, err)

			assert.Equal(t, tt.expected, string(data))
		})
	}
}

func TestTransactionRouteInputs_ValidateAlias(t *testing.T) {
	const uuidAlias = "01a23816-8844-795e-9373-10d20c05b20c"

	refused := []struct {
		name  string
		alias string
	}{
		{"alias-invalido-recusado: space", "pix out"},
		{"alias-invalido-recusado: character outside the set", "pix.out"},
		{"alias-invalido-recusado: 101 characters", strings.Repeat("a", 101)},
		{"alias-em-formato-de-uuid-recusado: hyphenated", uuidAlias},
		{"alias-em-formato-de-uuid-recusado: without hyphens", strings.ReplaceAll(uuidAlias, "-", "")},
	}

	for _, tt := range refused {
		t.Run(tt.name+" on create", func(t *testing.T) {
			input := NewCreateTransactionRouteInput("Pix out", "", []string{capturedSourceRouteID.String()}).WithAlias(tt.alias)

			err := input.Validate()
			require.Error(t, err)
			assert.Equal(t, []string{"alias"}, accountPlanFieldErrors(t, err))
			assert.Contains(t, err.Error(), routeAliasRule)
			assert.Equal(t, tt.alias, input.Alias, "the value must not be rewritten")
		})

		t.Run(tt.name+" on update", func(t *testing.T) {
			input := NewUpdateTransactionRouteInput().WithAlias(tt.alias)

			err := input.Validate()
			require.Error(t, err)
			assert.Equal(t, []string{"alias"}, accountPlanFieldErrors(t, err))
			assert.Equal(t, tt.alias, input.Alias, "the value must not be rewritten")
		})
	}

	accepted := []struct {
		name  string
		alias string
	}{
		{"alias-no-limite-aceito: 1 character", "a"},
		{"alias-no-limite-aceito: 100 characters", strings.Repeat("A1_-", 25)},
	}

	for _, tt := range accepted {
		t.Run(tt.name, func(t *testing.T) {
			create := NewCreateTransactionRouteInput("Pix out", "", []string{capturedSourceRouteID.String()}).WithAlias(tt.alias)
			require.NoError(t, create.Validate())

			update := NewUpdateTransactionRouteInput().WithAlias(tt.alias)
			require.NoError(t, update.Validate())

			for _, input := range []any{create, update} {
				data, err := json.Marshal(input)
				require.NoError(t, err)
				assert.Contains(t, string(data), `"alias":"`+tt.alias+`"`)
			}
		})
	}

	t.Run("edicao-so-de-opcionais-aceita", func(t *testing.T) {
		require.NoError(t, NewUpdateTransactionRouteInput().WithOptionalOperationRoutes([]uuid.UUID{capturedOptionalRouteID}).Validate())
		require.NoError(t, NewUpdateTransactionRouteInput().WithOptionalOperationRoutes([]uuid.UUID{}).Validate())
	})

	t.Run("edicao-so-de-alias-aceita", func(t *testing.T) {
		require.NoError(t, NewUpdateTransactionRouteInput().WithAlias("pix_out").Validate())
	})

	t.Run("empty update still refused", func(t *testing.T) {
		require.EqualError(t, NewUpdateTransactionRouteInput().Validate(), "empty update payload not allowed")
		require.EqualError(t, NewUpdateTransactionRouteInput().WithAlias("").Validate(), "empty update payload not allowed")
	})
}

func TestTransactionRoute_DecodesCapturedResponses(t *testing.T) {
	routeID := uuid.MustParse("01a23816-8844-795e-9373-10d20c05b20c")
	organizationID := uuid.MustParse("01a23816-8781-7382-bf7d-7e22c431aa11")

	decode := func(t *testing.T, body string) TransactionRoute {
		t.Helper()

		var route TransactionRoute
		require.NoError(t, json.Unmarshal([]byte(body), &route))
		assert.Equal(t, routeID, route.ID)
		assert.Equal(t, organizationID, route.OrganizationID)

		return route
	}

	t.Run("opcionais-lidas", func(t *testing.T) {
		route := decode(t, capturedCreatedTransactionRouteJSON)

		require.Len(t, route.OptionalOperationRoutes, 1)
		optional := route.OptionalOperationRoutes[0]
		assert.Equal(t, capturedOptionalRouteID, optional.ID)
		assert.Equal(t, "TR optional fee", optional.Title)
		assert.Equal(t, "TR-OPT-001", optional.Code)
		assert.Equal(t, "source", optional.OperationType)

		require.Len(t, route.OperationRoutes, 2)
		assert.Equal(t, capturedDestinationRouteID, route.OperationRoutes[0].ID)
		assert.Equal(t, capturedSourceRouteID, route.OperationRoutes[1].ID)
	})

	t.Run("alias-lido", func(t *testing.T) {
		assert.Equal(t, "pix_out", decode(t, capturedCreatedTransactionRouteJSON).Alias)
	})

	t.Run("org-rota-sem-ledger", func(t *testing.T) {
		route := decode(t, capturedCreatedTransactionRouteJSON)

		assert.Equal(t, uuid.Nil, route.LedgerID)
		assert.Equal(t, "Pix out", route.Title)
		assert.Equal(t, map[string]any{"channel": "pix"}, route.Metadata)
	})

	optionalCases := []struct {
		name string
		body string
	}{
		{"opcionais-vazias-ou-ausentes: empty", capturedClearedTransactionRouteJSON},
		// Derived from the captured cleared body: the server was not observed
		// serving null, but the SDK must accept it.
		{"opcionais-vazias-ou-ausentes: null", strings.Replace(capturedClearedTransactionRouteJSON,
			`"optionalOperationRoutes":[]`, `"optionalOperationRoutes":null`, 1)},
		{"opcionais-vazias-ou-ausentes: absent (/v1)", capturedV1TransactionRouteJSON},
	}

	for _, tt := range optionalCases {
		t.Run(tt.name, func(t *testing.T) {
			if strings.Contains(tt.name, "null") {
				require.Contains(t, tt.body, `"optionalOperationRoutes":null`)
			}

			assert.Empty(t, decode(t, tt.body).OptionalOperationRoutes)
		})
	}

	t.Run("alias-ausente-na-resposta", func(t *testing.T) {
		route := decode(t, capturedV1TransactionRouteJSON)

		assert.Empty(t, route.Alias)
		assert.Len(t, route.OperationRoutes, 3)
	})

	t.Run("leitura-alias-links-obrigatorios-e-opcionais", func(t *testing.T) {
		route := decode(t, linkAliasTransactionRouteJSON)

		assert.Equal(t, "pix_out", route.Alias)

		require.Len(t, route.OperationRoutes, 2)
		destination := route.OperationRoutes[0]
		assert.Equal(t, capturedDestinationRouteID, destination.ID)
		assert.Empty(t, destination.Alias)
		assert.Equal(t, "TR destination", destination.Title)
		assert.Equal(t, "TR-DST-001", destination.Code)
		assert.Equal(t, "destination", destination.OperationType)

		source := route.OperationRoutes[1]
		assert.Equal(t, capturedSourceRouteID, source.ID)
		assert.Equal(t, "src", source.Alias)
		assert.Equal(t, "TR source", source.Title)
		assert.Equal(t, "TR-SRC-001", source.Code)
		assert.Equal(t, "source", source.OperationType)
		require.NotNil(t, source.Account)
		assert.Equal(t, "alias", source.Account.RuleType)
		assert.Equal(t, "@cash", source.Account.ValidIf)

		require.Len(t, route.OptionalOperationRoutes, 1)
		optional := route.OptionalOperationRoutes[0]
		assert.Equal(t, capturedOptionalRouteID, optional.ID)
		assert.Equal(t, "fees", optional.Alias)
		assert.Equal(t, "TR optional fee", optional.Title)
		assert.Equal(t, "TR-OPT-001", optional.Code)
	})
}
