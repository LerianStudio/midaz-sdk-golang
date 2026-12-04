package models

import (
	"encoding/json"
	"slices"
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

// linkAliasTransactionRouteJSON is the response body of
// GET /v2/organizations/{id}/ledgers/{id}/transaction-routes/{id} (capture
// tr-ledger-get of the openspec change accept-transaction-route-link-object,
// capturas/): the required source link with alias "src", the required
// destination link without alias and the optional link with alias "fees".
const linkAliasTransactionRouteJSON = `{"id":"01a24263-74c8-7b87-b957-627bd681a186","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Pix out links","description":"Pix out route with links","createdAt":"2026-12-04T18:49:03.94475Z","updatedAt":"2026-12-04T18:49:03.94475Z","deletedAt":null,"operationRoutes":[` +
	`{"id":"01a24263-747b-76c9-8708-cd130f0b0f19","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link source","description":"Link source description","code":"LNK-SRC-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.867443Z","updatedAt":"2026-12-04T18:49:03.867443Z","deletedAt":null,"alias":"src"},` +
	`{"id":"01a24263-7490-70e6-9bd5-b18e6c43ea73","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link destination","description":"Link destination description","code":"LNK-DST-001","operationType":"destination","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.888049Z","updatedAt":"2026-12-04T18:49:03.888049Z","deletedAt":null}],` +
	`"optionalOperationRoutes":[{"id":"01a24263-749b-7992-a5e1-cd76ca7c6bb2","organizationId":"01a24263-7450-7af9-b470-8b4531c17339","ledgerId":"01a24263-7470-7348-9ea8-5e6300884316","title":"Link optional fee","description":"Link optional fee description","code":"LNK-FEE-001","operationType":"source","account":{"ruleType":"alias","validIf":"@cash"},"createdAt":"2026-12-04T18:49:03.899625Z","updatedAt":"2026-12-04T18:49:03.899625Z","deletedAt":null,"alias":"fees"}]}`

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
		assert.Nil(t, create.WithOperationRouteLinks([]TransactionRouteLink{{ID: capturedSourceRouteID, Alias: "src"}}))
		assert.Nil(t, update.WithOperationRouteLinks([]TransactionRouteLink{{ID: capturedSourceRouteID, Alias: "src"}}))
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

	links := []TransactionRouteLink{{ID: capturedSourceRouteID, Alias: "src"}, {ID: capturedOptionalRouteID, Alias: "fees", Optional: true}}
	expectedLinks := slices.Clone(links)

	linkedCreate := NewCreateTransactionRouteInput("Pix out", "Pix out route", nil)
	assert.Same(t, linkedCreate, linkedCreate.WithOperationRouteLinks(links))

	linkedUpdate := NewUpdateTransactionRouteInput()
	assert.Same(t, linkedUpdate, linkedUpdate.WithOperationRouteLinks(links))

	links[0] = TransactionRouteLink{ID: capturedDestinationRouteID, Alias: "dst"}

	assert.Equal(t, expectedLinks, linkedCreate.OperationRouteLinks)
	require.NotNil(t, linkedUpdate.OperationRouteLinks)
	assert.Equal(t, expectedLinks, *linkedUpdate.OperationRouteLinks)

	// The update builder always stores the pointer: nil and empty both mean an empty list.
	for _, emptyLinks := range [][]TransactionRouteLink{nil, {}} {
		emptied := NewUpdateTransactionRouteInput().WithOperationRouteLinks(emptyLinks)
		require.NotNil(t, emptied.OperationRouteLinks)
		assert.NotNil(t, *emptied.OperationRouteLinks)
		assert.Empty(t, *emptied.OperationRouteLinks)
	}
}

func TestTransactionRouteInputs_SerializedLinks(t *testing.T) {
	const (
		src = "01a23816-880d-7b1c-9b81-97ab3ad63228"
		dst = "01a23816-881e-7b9d-80c8-c9998d7fcf42"
		opt = "01a23816-8833-7057-9388-76cc64f4bb0d"
	)

	createLinks := []TransactionRouteLink{
		{ID: capturedSourceRouteID, Alias: "src"},
		{ID: capturedDestinationRouteID},
		{ID: capturedOptionalRouteID, Alias: "fees", Optional: true},
	}
	updateLinks := []TransactionRouteLink{{ID: capturedSourceRouteID}, {ID: capturedDestinationRouteID, Alias: "dst"}}
	emptyLinks := []TransactionRouteLink{}

	tests := []struct {
		name     string
		create   *CreateTransactionRouteInput
		update   *UpdateTransactionRouteInput
		expected string
	}{
		{
			name:     "item-so-com-id",
			create:   NewCreateTransactionRouteInput("Pix out", "", nil).WithOperationRouteLinks([]TransactionRouteLink{{ID: capturedSourceRouteID}}),
			expected: `{"title":"Pix out","metadata":null,"operationRoutes":[{"id":"` + src + `"}]}`,
		},
		{
			name: "item-completo",
			create: NewCreateTransactionRouteInput("Pix out", "", nil).
				WithOperationRouteLinks([]TransactionRouteLink{{ID: capturedOptionalRouteID, Alias: "fees", Optional: true}}),
			expected: `{"title":"Pix out","metadata":null,"operationRoutes":[{"id":"` + opt + `","alias":"fees","optional":true}]}`,
		},
		{
			// The links take the place of operationRoutes; every other key
			// keeps its position, "metadata":null included.
			name: "create-links: other keys keep their position",
			create: NewCreateTransactionRouteInput("Pix out", "Pix out route", nil).
				WithAlias("pix_out").WithOperationRouteLinks(createLinks),
			expected: `{"title":"Pix out","description":"Pix out route","metadata":null,` +
				`"operationRoutes":[{"id":"` + src + `","alias":"src"},{"id":"` + dst + `"},{"id":"` + opt + `","alias":"fees","optional":true}],` +
				`"alias":"pix_out"}`,
		},
		{
			name: "create-links: metadata and optional operation routes",
			create: NewCreateTransactionRouteInput("Pix out", "Pix out route", nil).
				WithMetadata(map[string]any{"channel": "<pix>"}).
				WithOperationRouteLinks(createLinks[:1]).
				WithOptionalOperationRoutes([]uuid.UUID{capturedOptionalRouteID}),
			expected: `{"title":"Pix out","description":"Pix out route","metadata":{"channel":"\u003cpix\u003e"},` +
				`"operationRoutes":[{"id":"` + src + `","alias":"src"}],"optionalOperationRoutes":["` + opt + `"]}`,
		},
		{
			name:     "create-links: empty list is not sent",
			create:   NewCreateTransactionRouteInput("Pix out", "", nil).WithOperationRouteLinks(emptyLinks),
			expected: `{"title":"Pix out","metadata":null}`,
		},
		{
			name:     "update-links-enviados",
			update:   NewUpdateTransactionRouteInput().WithOperationRouteLinks(updateLinks),
			expected: `{"operationRoutes":[{"id":"` + src + `"},{"id":"` + dst + `","alias":"dst"}]}`,
		},
		{
			name: "update-links-enviados: other keys keep their position",
			update: NewUpdateTransactionRouteInput().WithTitle("Pix out edited").WithMetadata(map[string]any{"channel": "pix"}).
				WithAlias("pix_out").WithOperationRouteLinks(updateLinks).WithOptionalOperationRoutes([]uuid.UUID{capturedOptionalRouteID}),
			expected: `{"title":"Pix out edited","metadata":{"channel":"pix"},` +
				`"operationRoutes":[{"id":"` + src + `"},{"id":"` + dst + `","alias":"dst"}],` +
				`"alias":"pix_out","optionalOperationRoutes":["` + opt + `"]}`,
		},
		{
			name:     "update-links-nao-definidos",
			update:   NewUpdateTransactionRouteInput().WithTitle("Pix out edited"),
			expected: `{"title":"Pix out edited"}`,
		},
		{
			name:     "update-links-lista-vazia: builder",
			update:   NewUpdateTransactionRouteInput().WithOperationRouteLinks(emptyLinks),
			expected: `{"operationRoutes":[]}`,
		},
		{
			name:     "update-links-lista-vazia: field set directly",
			update:   &UpdateTransactionRouteInput{OperationRouteLinks: &emptyLinks},
			expected: `{"operationRoutes":[]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var byPointer, byValue any

			if tt.create != nil {
				byPointer, byValue = tt.create, *tt.create
			} else {
				byPointer, byValue = tt.update, *tt.update
			}

			for kind, input := range map[string]any{"by pointer": byPointer, "by value": byValue} {
				data, err := json.Marshal(input)
				require.NoError(t, err, kind)
				assert.Equal(t, tt.expected, string(data), kind)
			}
		})
	}

	t.Run("nil pointer input encodes as null", func(t *testing.T) {
		for _, input := range []any{(*CreateTransactionRouteInput)(nil), (*UpdateTransactionRouteInput)(nil)} {
			data, err := json.Marshal(input)
			require.NoError(t, err)
			assert.Equal(t, "null", string(data))
		}
	})

	t.Run("input nested in a caller struct", func(t *testing.T) {
		data, err := json.Marshal(struct {
			Create CreateTransactionRouteInput  `json:"create"`
			Update *UpdateTransactionRouteInput `json:"update"`
		}{
			Create: *NewCreateTransactionRouteInput("Pix out", "", nil).WithOperationRouteLinks(createLinks[1:2]),
			Update: NewUpdateTransactionRouteInput().WithOperationRouteLinks(createLinks[1:2]),
		})
		require.NoError(t, err)

		expected := `{"create":{"title":"Pix out","metadata":null,"operationRoutes":[{"id":"` + dst + `"}]},` +
			`"update":{"operationRoutes":[{"id":"` + dst + `"}]}}`
		assert.Equal(t, expected, string(data))
	})

	t.Run("metadata key named operationRoutes is not swapped", func(t *testing.T) {
		metadata := map[string]any{"operationRoutes": "kept"}
		links := []TransactionRouteLink{{ID: capturedSourceRouteID, Alias: "src"}}

		create := NewCreateTransactionRouteInput("Pix out", "", nil).WithMetadata(metadata).WithOperationRouteLinks(links)
		update := NewUpdateTransactionRouteInput().WithMetadata(metadata).WithOperationRouteLinks(links)

		for _, tt := range []struct {
			input    any
			expected string
		}{
			{create, `{"title":"Pix out","metadata":{"operationRoutes":"kept"},"operationRoutes":[{"id":"` + src + `","alias":"src"}]}`},
			{update, `{"metadata":{"operationRoutes":"kept"},"operationRoutes":[{"id":"` + src + `","alias":"src"}]}`},
		} {
			data, err := json.Marshal(tt.input)
			require.NoError(t, err)
			assert.Equal(t, tt.expected, string(data))
		}
	})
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

func TestTransactionRouteInputs_ValidateLinkLists(t *testing.T) {
	links := []TransactionRouteLink{{ID: capturedSourceRouteID, Alias: "src"}, {ID: capturedOptionalRouteID, Alias: "fees", Optional: true}}
	routes := []uuid.UUID{capturedDestinationRouteID}

	assertBothListsRefused := func(t *testing.T, err error) {
		t.Helper()

		require.Error(t, err)
		assert.Equal(t, []string{"operationRouteLinks"}, accountPlanFieldErrors(t, err))
		assert.Contains(t, err.Error(), "OperationRoutes")
		assert.Contains(t, err.Error(), "OperationRouteLinks")
	}

	t.Run("create-duas-listas-recusado", func(t *testing.T) {
		input := NewCreateTransactionRouteInput("Pix out", "", []string{capturedDestinationRouteID.String()}).WithOperationRouteLinks(links)

		assertBothListsRefused(t, input.Validate())
	})

	t.Run("update-duas-listas-recusado", func(t *testing.T) {
		input := NewUpdateTransactionRouteInput().WithOperationRouteLinks(links)
		input.OperationRoutes = &routes

		assertBothListsRefused(t, input.Validate())
	})

	t.Run("update-duas-listas-recusado: both empty lists", func(t *testing.T) {
		emptyRoutes := []uuid.UUID{}
		input := NewUpdateTransactionRouteInput().WithOperationRouteLinks(nil)
		input.OperationRoutes = &emptyRoutes

		assertBothListsRefused(t, input.Validate())
	})

	t.Run("create-so-com-links-aceito", func(t *testing.T) {
		require.NoError(t, NewCreateTransactionRouteInput("Pix out", "", nil).WithOperationRouteLinks(links).Validate())
	})

	t.Run("create-so-com-links-aceito: an empty plain list is not a second list", func(t *testing.T) {
		input := NewCreateTransactionRouteInput("Pix out", "", nil).WithOperationRouteLinks(links)
		input.OperationRoutes = []uuid.UUID{}

		require.NoError(t, input.Validate())
	})

	t.Run("create-sem-nenhuma-lista-recusado", func(t *testing.T) {
		for _, input := range []*CreateTransactionRouteInput{
			NewCreateTransactionRouteInput("Pix out", "", nil),
			NewCreateTransactionRouteInput("Pix out", "", nil).WithOperationRouteLinks([]TransactionRouteLink{}),
		} {
			err := input.Validate()
			require.EqualError(t, err, "validation failed: operationRoutes is required")
			assert.Equal(t, []string{"operationRoutes"}, accountPlanFieldErrors(t, err))
		}
	})

	t.Run("update-links-enviados: links alone are a change", func(t *testing.T) {
		require.NoError(t, NewUpdateTransactionRouteInput().WithOperationRouteLinks(links).Validate())
		require.NoError(t, NewUpdateTransactionRouteInput().WithOperationRouteLinks(nil).Validate())
	})
}

func TestTransactionRouteInputs_ValidateLinkAlias(t *testing.T) {
	const uuidAlias = "01a23816-8844-795e-9373-10d20c05b20c"

	// validacao-vale-para-create-e-update: every refused list runs on both inputs.
	refused := []struct {
		name    string
		links   []TransactionRouteLink
		fields  []string
		message string
	}{
		{
			name:    "alias-formato-invalido: space",
			links:   []TransactionRouteLink{{ID: capturedSourceRouteID, Alias: "src"}, {ID: capturedDestinationRouteID, Alias: "a b"}},
			fields:  []string{"operationRoutes[1].alias"},
			message: routeAliasRule,
		},
		{
			name:    "alias-formato-invalido: 101 characters",
			links:   []TransactionRouteLink{{ID: capturedSourceRouteID, Alias: strings.Repeat("a", 101)}},
			fields:  []string{"operationRoutes[0].alias"},
			message: routeAliasRule,
		},
		{
			name:    "alias-com-formato-de-uuid: hyphenated",
			links:   []TransactionRouteLink{{ID: capturedSourceRouteID}, {ID: capturedDestinationRouteID, Alias: uuidAlias}},
			fields:  []string{"operationRoutes[1].alias"},
			message: routeAliasRule,
		},
		{
			name:    "alias-com-formato-de-uuid: 32 hexadecimal digits",
			links:   []TransactionRouteLink{{ID: capturedSourceRouteID, Alias: strings.ReplaceAll(uuidAlias, "-", ""), Optional: true}},
			fields:  []string{"operationRoutes[0].alias"},
			message: routeAliasRule,
		},
		{
			name: "alias-repetido-na-lista",
			links: []TransactionRouteLink{
				{ID: capturedSourceRouteID, Alias: "x"},
				{ID: capturedDestinationRouteID},
				{ID: capturedOptionalRouteID, Alias: "x", Optional: true},
			},
			fields:  []string{"operationRoutes[2].alias"},
			message: `repeats alias "x" of operationRoutes[0]`,
		},
		{
			name:    "alias-repetido-na-lista: every repeat after the first",
			links:   []TransactionRouteLink{{ID: capturedSourceRouteID, Alias: "x"}, {ID: capturedDestinationRouteID, Alias: "x"}, {ID: capturedOptionalRouteID, Alias: "x"}},
			fields:  []string{"operationRoutes[1].alias", "operationRoutes[2].alias"},
			message: `repeats alias "x" of operationRoutes[0]`,
		},
	}

	for _, tt := range refused {
		inputs := map[string]interface{ Validate() error }{
			"create": NewCreateTransactionRouteInput("Pix out", "", nil).WithOperationRouteLinks(tt.links),
			"update": NewUpdateTransactionRouteInput().WithOperationRouteLinks(tt.links),
		}

		for kind, input := range inputs {
			t.Run(tt.name+" on "+kind, func(t *testing.T) {
				err := input.Validate()
				require.Error(t, err)
				assert.Equal(t, tt.fields, accountPlanFieldErrors(t, err))
				assert.Contains(t, err.Error(), tt.message)
			})
		}
	}

	t.Run("alias-nos-limites-aceito", func(t *testing.T) {
		longAlias := strings.Repeat("A1_-", 25)
		links := []TransactionRouteLink{
			{ID: capturedSourceRouteID, Alias: "a"},
			{ID: capturedDestinationRouteID, Alias: longAlias},
			{ID: capturedOptionalRouteID, Optional: true},
		}

		create := NewCreateTransactionRouteInput("Pix out", "", nil).WithOperationRouteLinks(links)
		require.NoError(t, create.Validate())

		update := NewUpdateTransactionRouteInput().WithOperationRouteLinks(links)
		require.NoError(t, update.Validate())

		expected := `"operationRoutes":[{"id":"` + capturedSourceRouteID.String() + `","alias":"a"},` +
			`{"id":"` + capturedDestinationRouteID.String() + `","alias":"` + longAlias + `"},` +
			`{"id":"` + capturedOptionalRouteID.String() + `","optional":true}]`

		for _, input := range []any{create, update} {
			data, err := json.Marshal(input)
			require.NoError(t, err)
			assert.Contains(t, string(data), expected)
		}

		assert.Equal(t, links, create.OperationRouteLinks, "the values must not be rewritten")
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
		var route TransactionRoute
		require.NoError(t, json.Unmarshal([]byte(linkAliasTransactionRouteJSON), &route))

		assert.Equal(t, uuid.MustParse("01a24263-74c8-7b87-b957-627bd681a186"), route.ID)
		assert.Equal(t, uuid.MustParse("01a24263-7470-7348-9ea8-5e6300884316"), route.LedgerID)
		assert.Equal(t, "Pix out links", route.Title)
		assert.Empty(t, route.Alias)

		require.Len(t, route.OperationRoutes, 2)
		source := route.OperationRoutes[0]
		assert.Equal(t, uuid.MustParse("01a24263-747b-76c9-8708-cd130f0b0f19"), source.ID)
		assert.Equal(t, "src", source.Alias)
		assert.Equal(t, "Link source", source.Title)
		assert.Equal(t, "LNK-SRC-001", source.Code)
		assert.Equal(t, "source", source.OperationType)
		require.NotNil(t, source.Account)
		assert.Equal(t, "alias", source.Account.RuleType)
		assert.Equal(t, "@cash", source.Account.ValidIf)

		destination := route.OperationRoutes[1]
		assert.Equal(t, uuid.MustParse("01a24263-7490-70e6-9bd5-b18e6c43ea73"), destination.ID)
		assert.Empty(t, destination.Alias)
		assert.Equal(t, "Link destination", destination.Title)
		assert.Equal(t, "LNK-DST-001", destination.Code)
		assert.Equal(t, "destination", destination.OperationType)

		require.Len(t, route.OptionalOperationRoutes, 1)
		optional := route.OptionalOperationRoutes[0]
		assert.Equal(t, uuid.MustParse("01a24263-749b-7992-a5e1-cd76ca7c6bb2"), optional.ID)
		assert.Equal(t, "fees", optional.Alias)
		assert.Equal(t, "Link optional fee", optional.Title)
		assert.Equal(t, "LNK-FEE-001", optional.Code)
	})
}
