// SPDX-License-Identifier: Elastic-2.0

package contract

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	v4model "github.com/LerianStudio/midaz/v4/components/tracer/pkg/model"
	v4mmodel "github.com/LerianStudio/midaz/v4/pkg/mmodel"
	v4mtransaction "github.com/LerianStudio/midaz/v4/pkg/mtransaction"
)

// serverModulePrefix marks the server types whose nested objects the
// every-key check walks into.
const serverModulePrefix = "github.com/LerianStudio/midaz/v4/"

// readFieldsBalanceJSON sets every json-visible field of the pinned
// v4mmodel.Balance and v4mmodel.BalanceHistory, with non-zero values. The
// overdraft is limited, so the server's position block carries
// overdraftLimitAvailable.
const readFieldsBalanceJSON = `{"id":"0190a5f5-7081-7293-8e45-56789abcdef0","organizationId":"0190a5f5-8192-73a4-8f56-6789abcdef01",` +
	`"ledgerId":"0190a5f5-5e6f-7071-8c23-3456789abcde","accountId":"0190a5f5-6f70-7182-8d34-456789abcdef",` +
	`"alias":"@ana","key":"asset-freeze","assetCode":"BRL","available":"1500","onHold":"100","version":7,` +
	`"accountType":"deposit","allowSending":true,"allowReceiving":true,"direction":"credit","overdraftUsed":"37.5",` +
	`"settings":{"balanceScope":"transactional","allowOverdraft":true,"overdraftLimitEnabled":true,"overdraftLimit":"500"},` +
	`"createdAt":"2025-01-01T00:00:00Z","updatedAt":"2025-01-02T00:00:00Z","deletedAt":"2026-01-02T03:04:05Z",` +
	`"metadata":{"k":"v"}}`

// readFieldsLegJSON sets every field of the pinned v4mtransaction.FromTo,
// the leg the fee estimate answers with, with non-zero values.
const readFieldsLegJSON = `{"accountAlias":"@ana","balanceKey":"asset-freeze",` +
	`"amount":{"asset":"BRL","value":"100","operation":"DEBIT","transactionType":"CREATED","direction":"debit",` +
	`"routeValidationEnabled":true,"overdraftAmount":"5"},` +
	`"share":{"percentage":50,"percentageOfPercentage":10},"remaining":"remaining",` +
	`"rate":{"from":"BRL","to":"USD","value":"5.2","externalId":"0190a5f5-92a3-74b5-8a67-789abcdef012"},` +
	`"description":"leg","chartOfAccounts":"1000","metadata":{"k":"v"},"isFrom":true,"route":"route-1",` +
	`"routeId":"0190a5f5-a3b4-75c6-8b78-89abcdef0123"}`

// readFieldsReceivedFundsConfigJSON and the fixtures after it set every json-visible field of the pinned Tracer
// RECEIVED_FUNDS types, with non-zero values. The guard does not walk arrays, so
// the account line of the usage detail has its own fixture.
const readFieldsReceivedFundsConfigJSON = `{"offHoursStart":"20:00","offHoursEnd":"06:00","includeCarnival":true,` +
	`"includeCorpusChristi":true,"extraHolidays":["2027-12-24"],` +
	`"excludedScopes":[{"scheme":"PIX-CAUTELAR","transactionType":"PIX-CAUTELAR","subType":"devolucao"}],` +
	`"caps":{"naturalPerson":"1000","soleProprietor":"2000","legalPerson":"3000","noHolder":"500"},` +
	`"mandatoryFrom":"2027-01-01T00:00:00Z"}`

const readFieldsReceivedFundsUsageJSON = `{"blockKey":"2027-03-05T20:00","openingBalance":"3000.00","credited":"10000.00",` +
	`"paid":"9000.00","paidToRegistered":"1.00","used":"6000.00"}`

const readFieldsReceivedFundsDetailJSON = `{"blockKey":"2027-01-12T20:00","accounts":[` +
	`{"accountId":"0190a5f5-6f70-7182-8d34-456789abcdef","used":"3500.00","cap":"7000.00"}]}`

const readFieldsReceivedFundsAccountJSON = `{"accountId":"0190a5f5-6f70-7182-8d34-456789abcdef","used":"3500.00","cap":"7000.00"}`

const readFieldsLimitSubjectJSON = `{"id":"0190a5f5-1111-7182-8d34-456789abcdef","limitId":"0190a5f5-2222-7182-8d34-456789abcdef",` +
	`"subjectKind":"ACCOUNT","subjectId":"0190a5f5-3333-7182-8d34-456789abcdef","state":"ACTIVE","origin":"BANK","createdBy":"user:x",` +
	`"maxAmount":"100.25","uncapped":true,"justification":"j","reviewDueAt":"2027-02-01T00:00:00Z","effectiveFrom":"2027-01-01T00:00:00Z",` +
	`"destinationKey":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","supersededAt":"2027-01-05T00:00:00Z","createdAt":"2026-12-30T00:00:00Z"}`

// readFieldsOffModel lists, per SDK model, the served keys the model leaves out
// on purpose, with the reason. Each entry MUST still be served: an entry the
// server stops sending is reported as stale.
var readFieldsOffModel = map[string]map[string]string{
	"models.Balance":                   {},
	"models.BalanceHistory":            {},
	"models.ReceivedFundsConfig":       {},
	"models.ReceivedFundsUsage":        {},
	"models.ReceivedFundsUsageDetail":  {},
	"models.ReceivedFundsAccountUsage": {},
	"models.LimitSubject":              {},
	"models.FeeAdjustedFromTo": {
		"balanceKey": "not asked for, and no estimate response captured from the ledger carries it",
		"isFrom":     "not asked for, and no estimate response captured from the ledger carries it",
		"route":      "not asked for, never seen in a captured estimate, and deprecated by the server in favour of routeId, which the SDK reads",
		"amount.operation": "internal to transaction processing, declared by the server outside the API contract; " +
			"omitempty, and no captured estimate carries it",
		"amount.transactionType": "internal to transaction processing, declared by the server outside the API contract; " +
			"omitempty, and no captured estimate carries it",
		"amount.direction": "internal to transaction processing, declared by the server outside the API contract; " +
			"omitempty, and no captured estimate carries it",
		"amount.routeValidationEnabled": "internal to transaction processing, declared by the server outside the API contract; " +
			"omitempty, and no captured estimate carries it",
		"amount.overdraftAmount": "served on every leg (a decimal value omitempty cannot drop; \"0\" on a captured estimate), " +
			"an overdraft delta for state-transition reversals the estimate does not use; deliberately not exposed by the SDK",
	},
}

var jsonUnmarshalerType = reflect.TypeFor[json.Unmarshaler]()

// TestReadFieldsGuard covers the contract guard on the response models the
// read-fields change touched: a key the pinned server serializes for a balance,
// a balance history or a fee estimate leg MUST have a field in the SDK model,
// unless readFieldsOffModel declares it left out.
func TestReadFieldsGuard(t *testing.T) {
	var balance v4mmodel.Balance
	require.NoError(t, json.Unmarshal([]byte(readFieldsBalanceJSON), &balance))

	var history v4mmodel.BalanceHistory
	require.NoError(t, json.Unmarshal([]byte(readFieldsBalanceJSON), &history))

	var leg v4mtransaction.FromTo
	require.NoError(t, json.Unmarshal([]byte(readFieldsLegJSON), &leg))

	position := map[string]reflect.Type{"position": reflect.TypeFor[v4mmodel.Position]()}

	t.Run("guarda-saldo-sem-deriva", func(t *testing.T) {
		for _, tt := range []struct {
			server any
			sdk    any
		}{
			{balance, models.Balance{}},
			{history, models.BalanceHistory{}},
		} {
			served := serveAllKeys(t, tt.server, position)
			require.NoError(t, checkServedKeys(tt.sdk, served))
		}
	})

	t.Run("guarda-perna-estimativa-sem-deriva", func(t *testing.T) {
		served := serveAllKeys(t, leg, nil)
		require.NoError(t, checkServedKeys(models.FeeAdjustedFromTo{}, served))
	})

	t.Run("guarda-received-funds-sem-deriva", func(t *testing.T) {
		var cfg v4model.ReceivedFundsConfig
		require.NoError(t, json.Unmarshal([]byte(readFieldsReceivedFundsConfigJSON), &cfg))

		var usage v4model.ReceivedFundsUsage
		require.NoError(t, json.Unmarshal([]byte(readFieldsReceivedFundsUsageJSON), &usage))

		var detail v4model.ReceivedFundsUsageDetail
		require.NoError(t, json.Unmarshal([]byte(readFieldsReceivedFundsDetailJSON), &detail))

		var account v4model.ReceivedFundsAccountUsage
		require.NoError(t, json.Unmarshal([]byte(readFieldsReceivedFundsAccountJSON), &account))

		var line v4model.LimitSubject
		require.NoError(t, json.Unmarshal([]byte(readFieldsLimitSubjectJSON), &line))

		for _, tt := range []struct {
			server any
			sdk    any
		}{
			{line, models.LimitSubject{}},
			{cfg, models.ReceivedFundsConfig{}},
			{usage, models.ReceivedFundsUsage{}},
			{detail, models.ReceivedFundsUsageDetail{}},
			// Direct pair: the guard does not walk arrays, so accounts[] is checked on its own.
			{account, models.ReceivedFundsAccountUsage{}},
		} {
			served := serveAllKeys(t, tt.server, nil)
			require.NoError(t, checkServedKeys(tt.sdk, served))
		}
	})

	t.Run("guarda-acusa-chave-nova", func(t *testing.T) {
		served := serveAllKeys(t, balance, position)

		var obj map[string]any
		require.NoError(t, json.Unmarshal(served, &obj))

		obj["inventedKey"] = "x"
		obj["position"].(map[string]any)["inventedNestedKey"] = "y"

		injected, err := json.Marshal(obj)
		require.NoError(t, err)

		err = checkServedKeys(models.Balance{}, injected)
		require.Error(t, err)
		require.ErrorContains(t, err, "models.Balance")
		require.ErrorContains(t, err, "inventedKey")
		require.ErrorContains(t, err, "position.inventedNestedKey")
	})
}

// serveAllKeys marshals server as the server does and fails the test when a
// json key of the server type, or of a nested server type, is missing from the
// output: a field left zero and omitted would hide a field the SDK lacks.
// injected names the keys the server's own MarshalJSON adds beside the struct
// fields, with their types.
func serveAllKeys(t *testing.T, server any, injected map[string]reflect.Type) []byte {
	t.Helper()

	served, err := json.Marshal(server)
	require.NoError(t, err)

	var obj map[string]any
	require.NoError(t, json.Unmarshal(served, &obj))

	missing := missingServerKeys(reflect.TypeOf(server), obj, "")

	for key, typ := range injected {
		nested, ok := obj[key].(map[string]any)
		if !ok {
			missing = append(missing, key)

			continue
		}

		missing = append(missing, missingServerKeys(typ, nested, key+".")...)
	}

	sort.Strings(missing)
	require.Empty(t, missing, "%T: fixture leaves these server keys out of the JSON; set them", server)

	return served
}

// missingServerKeys returns the json keys of typ that obj does not carry,
// walking into nested server types.
func missingServerKeys(typ reflect.Type, obj map[string]any, prefix string) []string {
	var missing []string

	for name, field := range jsonFields(typ) {
		value, ok := obj[name]
		if !ok {
			missing = append(missing, prefix+name)

			continue
		}

		nested, isObject := value.(map[string]any)
		fieldType := derefType(field.Type)

		if isObject && fieldType.Kind() == reflect.Struct && strings.HasPrefix(fieldType.PkgPath(), serverModulePrefix) {
			missing = append(missing, missingServerKeys(fieldType, nested, prefix+name+".")...)
		}
	}

	return missing
}

// checkServedKeys reports the keys of served, at every nesting level, that no
// field of the SDK model receives, leaving out the keys readFieldsOffModel
// declares, and the declared keys the server no longer serves. The error names
// the SDK type and each key.
func checkServedKeys(sdkModel any, served []byte) error {
	typeName := fmt.Sprintf("%T", sdkModel)

	target := reflect.New(reflect.TypeOf(sdkModel)).Interface()
	if err := json.Unmarshal(served, target); err != nil {
		return fmt.Errorf("%s: served JSON does not decode: %w", typeName, err)
	}

	var obj map[string]any
	if err := json.Unmarshal(served, &obj); err != nil {
		return fmt.Errorf("%s: served JSON is not an object: %w", typeName, err)
	}

	offModel := readFieldsOffModel[typeName]

	var unknown, stale []string

	keys := unknownKeys(reflect.TypeOf(sdkModel), obj, "")
	for _, key := range keys {
		if _, declared := offModel[key]; !declared {
			unknown = append(unknown, key)
		}
	}

	for key := range offModel {
		if !slices.Contains(keys, key) {
			stale = append(stale, key)
		}
	}

	sort.Strings(stale)

	var problems []string

	if len(unknown) > 0 {
		problems = append(problems, "served keys without a field in the SDK model: "+strings.Join(unknown, ", "))
	}

	if len(stale) > 0 {
		problems = append(problems, "keys declared as left out that the server no longer serves: "+strings.Join(stale, ", "))
	}

	if len(problems) > 0 {
		return fmt.Errorf("%s: %s", typeName, strings.Join(problems, "; "))
	}

	return nil
}

// unknownKeys returns the keys of obj, at every nesting level, that typ has no
// field for, matched as encoding/json matches them (exact name first, then
// ignoring case). A nested object decoded by a custom UnmarshalJSON is reported
// too, since the guard cannot see which keys it reads.
func unknownKeys(typ reflect.Type, obj map[string]any, prefix string) []string {
	fields := jsonFields(typ)

	var unknown []string

	for key, value := range obj {
		field, ok := lookupJSONField(fields, key)
		if !ok {
			unknown = append(unknown, prefix+key)

			continue
		}

		nested, isObject := value.(map[string]any)
		fieldType := derefType(field.Type)

		if !isObject || fieldType.Kind() != reflect.Struct {
			continue
		}

		if reflect.PointerTo(fieldType).Implements(jsonUnmarshalerType) {
			unknown = append(unknown, prefix+key+" (custom UnmarshalJSON, keys not checked)")

			continue
		}

		unknown = append(unknown, unknownKeys(fieldType, nested, prefix+key+".")...)
	}

	sort.Strings(unknown)

	return unknown
}

// jsonFields maps each json key of typ to its field, skipping unexported and
// "-" fields.
func jsonFields(typ reflect.Type) map[string]reflect.StructField {
	fields := make(map[string]reflect.StructField)

	for i := range typ.NumField() {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}

		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")

		switch name {
		case "-":
			continue
		case "":
			name = field.Name
		}

		fields[name] = field
	}

	return fields
}

// lookupJSONField finds the field encoding/json would decode key into.
func lookupJSONField(fields map[string]reflect.StructField, key string) (reflect.StructField, bool) {
	if field, ok := fields[key]; ok {
		return field, true
	}

	for name, field := range fields {
		if strings.EqualFold(name, key) {
			return field, true
		}
	}

	return reflect.StructField{}, false
}

// derefType strips pointers from typ.
func derefType(typ reflect.Type) reflect.Type {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}

	return typ
}
