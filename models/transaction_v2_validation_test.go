// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/validation"
)

// TestValidationJudgesTheBytesThatLeave pins the rule that local validation and
// the wire must agree.
//
// A padded money string used to pass here and travel to the ledger verbatim,
// where it fails as a malformed decimal. The SDK does not rewrite money text, so
// the only way for the local answer to mean anything is to judge the exact bytes
// that go out.
func TestValidationJudgesTheBytesThatLeave(t *testing.T) {
	tests := []struct {
		name    string
		amount  any
		wantErr bool
	}{
		{name: "clean decimal string", amount: "100"},
		{name: "clean decimal with fraction", amount: "100.55"},
		{name: "leading and trailing spaces", amount: "  100  ", wantErr: true},
		{name: "leading space", amount: " 100", wantErr: true},
		{name: "trailing newline", amount: "100\n", wantErr: true},
		{name: "not a decimal", amount: "abc", wantErr: true},
		{name: "zero", amount: "0", wantErr: true},
		{name: "negative", amount: "-1", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validatePositiveDecimalString(tt.amount)
			if tt.wantErr && err == nil {
				t.Fatalf("%q must be refused locally; sending it verbatim earns a server 400", tt.amount)
			}

			if !tt.wantErr && err != nil {
				t.Fatalf("%q must be accepted, got %v", tt.amount, err)
			}
		})
	}
}

// TestV2LegRefusesCompositeAlias mirrors the ledger's own v2 alias guard.
//
// The ledger rewrites an accepted alias into a composite "index#alias#balanceKey"
// form and keys its per-entry maps on it, leaving an alias that already looks
// composite spelled as the client sent it. A client-supplied '#' therefore
// reaches those maps unmutated, where it collides with another entry's key or
// matches none — and a transaction that loses one side's entry moves value in
// one direction only.
func TestV2LegRefusesCompositeAlias(t *testing.T) {
	tests := []struct {
		name    string
		alias   string
		wantErr bool
	}{
		{name: "plain alias", alias: "@person1"},
		{name: "external account keeps its slash", alias: "@external/USD"},
		{name: "colon and dash stay legal", alias: "@acct:main-1"},
		{name: "separator in the middle", alias: "@person1#default", wantErr: true},
		{name: "separator leading", alias: "#person1", wantErr: true},
		{name: "separator trailing", alias: "@person1#", wantErr: true},
		{name: "forged composite entry key", alias: "0#@person1#default", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			leg := TransactionV2Leg{
				Alias:          tt.alias,
				OrganizationID: "org",
				LedgerID:       "ledger",
				Amount:         "100",
			}

			err := leg.validate()
			if tt.wantErr && err == nil {
				t.Fatalf("alias %q must be refused: the ledger refuses it and a lost leg moves value one way", tt.alias)
			}

			if !tt.wantErr && err != nil {
				t.Fatalf("alias %q must be accepted, got %v", tt.alias, err)
			}
		})
	}
}

// TestV2LegDescriptionBound pins the per-leg description against the ledger's
// own "max=256". The leg description is optional, so the interesting cases are
// the two ends: absent must stay valid, and one character over must be refused
// here rather than travelling out to earn a 400 on a money-moving request.
func TestV2LegDescriptionBound(t *testing.T) {
	newLeg := func(description string) TransactionV2Leg {
		return TransactionV2Leg{
			Alias:          "@person1",
			OrganizationID: "org",
			LedgerID:       "ledger",
			Amount:         "100",
			Description:    description,
		}
	}

	tests := []struct {
		name        string
		description string
		wantErr     bool
	}{
		{name: "absent"},
		{name: "short", description: "card settlement"},
		{name: "at the limit", description: strings.Repeat("x", maxTransactionDescriptionLength)},
		{name: "one over the limit", description: strings.Repeat("x", maxTransactionDescriptionLength+1), wantErr: true},
		// The ledger counts RUNES, not bytes. A Portuguese description of 256
		// accented characters is 512 bytes on the wire and legal on the server;
		// counting bytes here would refuse a money-moving request the ledger
		// would have accepted.
		{name: "at the limit in multi-byte characters", description: strings.Repeat("ç", maxTransactionDescriptionLength)},
		{name: "one over the limit in multi-byte characters", description: strings.Repeat("ç", maxTransactionDescriptionLength+1), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := newLeg(tt.description).validate()
			if tt.wantErr && err == nil {
				t.Fatalf("a %d-character leg description must be refused locally; the ledger caps it at %d",
					utf8.RuneCountInString(tt.description), maxTransactionDescriptionLength)
			}

			if !tt.wantErr && err != nil {
				t.Fatalf("a %d-character (%d-byte) leg description must be accepted, got %v",
					utf8.RuneCountInString(tt.description), len(tt.description), err)
			}
		})
	}
}

// TestUpdateTransactionDescriptionBoundIsTheSameOnBothSurfaces: /v1 refused a
// description over 256 characters and /v2 did not, so the same patch was
// refused locally on one surface and rejected by the server on the other. One
// server-side struct with one "max=256" validator serves both.
func TestUpdateTransactionDescriptionBoundIsTheSameOnBothSurfaces(t *testing.T) {
	tooLong := strings.Repeat("x", maxTransactionDescriptionLength+1)
	atLimit := strings.Repeat("x", maxTransactionDescriptionLength)

	t.Run("v2 refuses an over-long description", func(t *testing.T) {
		if err := (&UpdateTransactionV2Input{Description: tooLong}).Validate(); err == nil {
			t.Fatal("a description over the server bound must be refused locally, as /v1 does")
		}
	})

	t.Run("v1 refuses an over-long description", func(t *testing.T) {
		if err := (&UpdateTransactionInput{Description: tooLong}).Validate(); err == nil {
			t.Fatal("v1 lost its description bound")
		}
	})

	t.Run("both accept the limit exactly", func(t *testing.T) {
		if err := (&UpdateTransactionV2Input{Description: atLimit}).Validate(); err != nil {
			t.Fatalf("v2 must accept a description at the bound: %v", err)
		}

		if err := (&UpdateTransactionInput{Description: atLimit}).Validate(); err != nil {
			t.Fatalf("v1 must accept a description at the bound: %v", err)
		}
	})

	// The ledger spec marks description AND metadata required on the shared
	// update schema, but both routes register SkipValidateBody and decode
	// imperatively into a struct with no required tag on either field, so a
	// description-only patch is accepted. The SDK must not invent a stricter rule
	// than the handler enforces.
	t.Run("a description-only patch is accepted on both", func(t *testing.T) {
		if err := (&UpdateTransactionV2Input{Description: "settled"}).Validate(); err != nil {
			t.Fatalf("v2 must accept a description-only patch: %v", err)
		}

		if err := (&UpdateTransactionInput{Description: "settled"}).Validate(); err != nil {
			t.Fatalf("v1 must accept a description-only patch: %v", err)
		}
	})
}

// TestCreateTransactionV2Input_ContractFieldsValidation pins the local checks on
// the optional /v2 create contract fields: one row per violation, plus the rows
// the server is known to accept and the SDK therefore must not refuse.
//
// A refusal row asserts the WHOLE result: exactly one field error, on the field
// it must point at (on a leg, the side and index), carrying a fragment only the
// intended rule writes. Matching the field name alone would pass when a
// different rule fired on the same field, or when a second, unwanted error rode
// along on another one.
//
// Every row also asserts that Validate leaves the input as it found it: scheme
// and subType are judged in their normalized form, but that form is a local copy
// and the body carries the caller's value.
func TestCreateTransactionV2Input_ContractFieldsValidation(t *testing.T) {
	const (
		routeUUID = "01a22d59-360f-7101-a5ab-f40526959073"

		// Fragments each rule writes and no other rule on the same field does.
		ruleScheme      = "after trimming and upper-casing"
		ruleSubType     = "bytes after trimming and lower-casing"
		ruleNotBoth     = "not both"
		ruleAliasFormat = "must not be a UUID, with or without hyphens"
		ruleNeedsRoute  = "requires routeId or routeAlias"
		ruleMetadata    = "metadata invalid"
		ruleUUID        = "must be a valid UUID"
	)

	tests := []struct {
		name      string
		mut       func(*CreateTransactionV2Input)
		wantField string // empty means Validate must accept the input
		wantRule  string
	}{
		{
			name:      "scheme-invalido-recusado: space inside",
			mut:       func(in *CreateTransactionV2Input) { in.Scheme = "pix br" },
			wantField: "scheme", wantRule: ruleScheme,
		},
		{
			name:      "scheme-invalido-recusado: 51 characters",
			mut:       func(in *CreateTransactionV2Input) { in.Scheme = strings.Repeat("A", 51) },
			wantField: "scheme", wantRule: ruleScheme,
		},
		{
			name:      "subtype-longo-recusado: 51 bytes",
			mut:       func(in *CreateTransactionV2Input) { in.SubType = strings.Repeat("a", 51) },
			wantField: "subType", wantRule: ruleSubType,
		},
		{
			name:      "subtype-longo-recusado: 51 bytes after trimming",
			mut:       func(in *CreateTransactionV2Input) { in.SubType = "  " + strings.Repeat("a", 51) + "  " },
			wantField: "subType", wantRule: ruleSubType,
		},
		{
			// U+023A is 2 bytes and lower-cases to U+2C65, 3 bytes: 50 bytes as
			// typed, 75 once lower-cased, which is the form the bound applies to.
			name:      "subtype-longo-recusado: grows past 50 bytes when lower-cased",
			mut:       func(in *CreateTransactionV2Input) { in.SubType = strings.Repeat("\u023A", 25) },
			wantField: "subType", wantRule: ruleSubType,
		},
		{
			name: "id-e-alias-juntos-recusados: routeId and routeAlias",
			mut: func(in *CreateTransactionV2Input) {
				in.RouteID = routeUUID
				in.RouteAlias = "pix-in"
			},
			wantField: "routeAlias", wantRule: ruleNotBoth,
		},
		{
			name: "id-e-alias-juntos-recusados: operationRouteId and operationRouteAlias on the transaction",
			mut: func(in *CreateTransactionV2Input) {
				in.RouteAlias = "pix-in"
				in.OperationRouteID = routeUUID
				in.OperationRouteAlias = "src"
			},
			wantField: "operationRouteAlias", wantRule: ruleNotBoth,
		},
		{
			name: "id-e-alias-juntos-recusados: operationRouteId and operationRouteAlias on a leg",
			mut: func(in *CreateTransactionV2Input) {
				in.RouteID = routeUUID
				in.Debits[0].OperationRouteID = routeUUID
				in.Debits[0].OperationRouteAlias = "src"
			},
			wantField: "debits[0]", wantRule: "operationRouteAlias cannot be sent with operationRouteId",
		},
		{
			name:      "alias-fora-do-formato-recusado: space inside",
			mut:       func(in *CreateTransactionV2Input) { in.RouteAlias = "pix in" },
			wantField: "routeAlias", wantRule: ruleAliasFormat,
		},
		{
			name:      "alias-fora-do-formato-recusado: shaped as a UUID",
			mut:       func(in *CreateTransactionV2Input) { in.RouteAlias = routeUUID },
			wantField: "routeAlias", wantRule: ruleAliasFormat,
		},
		{
			name:      "alias-fora-do-formato-recusado: shaped as an upper-case UUID",
			mut:       func(in *CreateTransactionV2Input) { in.RouteAlias = strings.ToUpper(routeUUID) },
			wantField: "routeAlias", wantRule: ruleAliasFormat,
		},
		{
			// uuid.Parse, which the server uses, reads 32 bare hex digits as a UUID.
			name:      "alias-fora-do-formato-recusado: 32 hexadecimal digits without hyphens",
			mut:       func(in *CreateTransactionV2Input) { in.RouteAlias = "01a22d59360f7101a5abf40526959073" },
			wantField: "routeAlias", wantRule: ruleAliasFormat,
		},
		{
			// uuid.Parse also reads 38 bytes whose middle 36 are a hyphenated
			// UUID, without checking the first and last byte, so the server reads
			// this as a UUID even though both ends are letters the alias allows.
			name:      "alias-fora-do-formato-recusado: 38 characters wrapping a hyphenated UUID",
			mut:       func(in *CreateTransactionV2Input) { in.RouteAlias = "x01a22d59-360f-7101-a5ab-f40526959073x" },
			wantField: "routeAlias", wantRule: ruleAliasFormat,
		},
		{
			name:      "alias-fora-do-formato-recusado: 32 upper-case hexadecimal digits without hyphens",
			mut:       func(in *CreateTransactionV2Input) { in.RouteAlias = "01A22D59360F7101A5ABF40526959073" },
			wantField: "routeAlias", wantRule: ruleAliasFormat,
		},
		{
			name:      "alias-fora-do-formato-recusado: 101 characters",
			mut:       func(in *CreateTransactionV2Input) { in.RouteAlias = strings.Repeat("a", 101) },
			wantField: "routeAlias", wantRule: ruleAliasFormat,
		},
		{
			// Filled is tested without trimming: spaces are a value the caller set.
			name:      "alias-fora-do-formato-recusado: only spaces",
			mut:       func(in *CreateTransactionV2Input) { in.RouteAlias = "   " },
			wantField: "routeAlias", wantRule: ruleAliasFormat,
		},
		{
			name: "alias-fora-do-formato-recusado: operationRouteAlias on the transaction",
			mut: func(in *CreateTransactionV2Input) {
				in.RouteID = routeUUID
				in.OperationRouteAlias = "a b"
			},
			wantField: "operationRouteAlias", wantRule: ruleAliasFormat,
		},
		{
			name: "alias-fora-do-formato-recusado: operationRouteAlias on a leg",
			mut: func(in *CreateTransactionV2Input) {
				in.RouteID = routeUUID
				in.Credits[0].OperationRouteAlias = "a b"
			},
			wantField: "credits[0]", wantRule: ruleAliasFormat,
		},
		{
			// The debit leg names no operation route of its own, so it inherits
			// the transaction-level alias, which then needs a route to resolve in.
			name: "alias-de-operacao-sem-rota-recusado: on the transaction, inherited by a leg",
			mut: func(in *CreateTransactionV2Input) {
				in.OperationRouteAlias = "src"
				in.Credits[0].OperationRouteID = routeUUID
			},
			wantField: "operationRouteAlias", wantRule: ruleNeedsRoute,
		},
		{
			name:      "alias-de-operacao-sem-rota-recusado: on a leg",
			mut:       func(in *CreateTransactionV2Input) { in.Credits[0].OperationRouteAlias = "dst" },
			wantField: "credits[0]", wantRule: ruleNeedsRoute,
		},
		{
			name: "metadata-de-perna-aninhada-recusada",
			mut: func(in *CreateTransactionV2Input) {
				in.Debits[0].Metadata = map[string]any{"a": map[string]any{"b": 1}}
			},
			wantField: "debits[0]", wantRule: ruleMetadata,
		},
		{
			name:      "excecao-de-bloqueio-invalida-recusada",
			mut:       func(in *CreateTransactionV2Input) { in.AccountBlockExceptionID = "abc" },
			wantField: "accountBlockExceptionId", wantRule: ruleUUID,
		},
		{
			name: "classificacao-em-caixa-livre-aceita",
			mut: func(in *CreateTransactionV2Input) {
				in.Scheme = " pix "
				in.SubType = "Estorno Ção"
			},
		},
		{
			// U+0131 (dotless i) upper-cases to "I" under the same Go
			// normalization the server applies, so this reaches it as "PIX".
			name: "classificacao-em-caixa-livre-aceita: dotless i upper-cases into the charset",
			mut:  func(in *CreateTransactionV2Input) { in.Scheme = "p\u0131x" },
		},
		{
			name: "classificacao-em-caixa-livre-aceita: 50-character scheme padded with spaces",
			mut:  func(in *CreateTransactionV2Input) { in.Scheme = "  " + strings.Repeat("A", 50) + "  " },
		},
		{
			// U+212A (Kelvin sign) is 3 bytes and lower-cases to "k", 1 byte: 51
			// bytes as typed, 17 once lower-cased, so the bound is met.
			name: "classificacao-em-caixa-livre-aceita: subType shrinks under 50 bytes when lower-cased",
			mut:  func(in *CreateTransactionV2Input) { in.SubType = strings.Repeat("\u212A", 17) },
		},
		{
			// U+0130 is 2 bytes and lower-cases to "i", 1 byte, under Go's
			// strings.ToLower: 52 bytes as typed, 26 once lower-cased.
			name: "classificacao-em-caixa-livre-aceita: subType of U+0130 shrinks when lower-cased",
			mut:  func(in *CreateTransactionV2Input) { in.SubType = strings.Repeat("\u0130", 26) },
		},
		{
			name: "classificacao-em-branco-aceita",
			mut: func(in *CreateTransactionV2Input) {
				in.Scheme = "   "
				in.SubType = "   "
			},
		},
		{
			// 32 characters, but not all hexadecimal, so not a UUID to uuid.Parse.
			name: "alias de 32 caracteres que nao sao todos hex aceito",
			mut:  func(in *CreateTransactionV2Input) { in.RouteAlias = "01a22d59360f7101a5abf4052695907g" },
		},
		{
			// 38 characters whose middle 36 are not a UUID, so uuid.Parse refuses
			// it and the server takes it as an alias.
			name: "alias de 38 caracteres que nao embrulha um UUID aceito",
			mut:  func(in *CreateTransactionV2Input) { in.RouteAlias = "pix-in-route-alias-with-38-characters1" },
		},
		{
			name: "alias-de-operacao-com-rota-aceito: routeId with a leg alias",
			mut: func(in *CreateTransactionV2Input) {
				in.RouteID = routeUUID
				in.Debits[0].OperationRouteAlias = "src"
			},
		},
		{
			name: "alias-de-operacao-com-rota-aceito: routeAlias with transaction and leg aliases",
			mut: func(in *CreateTransactionV2Input) {
				in.RouteAlias = "pix-in"
				in.OperationRouteAlias = "src"
				in.Credits[0].OperationRouteAlias = "dst"
			},
		},
		{
			// No route, but every leg names its own operation route, so no leg
			// inherits the transaction-level alias and the server discards it.
			name: "alias-de-operacao-nao-herdado-aceito",
			mut: func(in *CreateTransactionV2Input) {
				in.OperationRouteAlias = "src"
				in.Debits[0].OperationRouteID = routeUUID
				in.Credits[0].OperationRouteID = routeUUID
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input, untouched := validV2Input(), validV2Input()
			tt.mut(input)
			tt.mut(untouched)

			err := input.Validate()

			if !reflect.DeepEqual(input, untouched) {
				t.Fatalf("Validate rewrote the input:\n got %+v\nwant %+v", input, untouched)
			}

			assertSingleFieldError(t, err, tt.wantField, tt.wantRule)
		})
	}
}

// assertSingleFieldError checks a Validate result: nil when wantField is empty,
// otherwise exactly one field error, on wantField, carrying wantRule.
func assertSingleFieldError(t *testing.T, err error, wantField, wantRule string) {
	t.Helper()

	if wantField == "" {
		if err != nil {
			t.Fatalf("Validate() = %v, want nil: the server accepts this body", err)
		}

		return
	}

	var fieldErrs *validation.FieldErrors
	if !errors.As(err, &fieldErrs) {
		t.Fatalf("Validate() = %v (%T), want *validation.FieldErrors naming %q", err, err, wantField)
	}

	got := fieldErrs.Errs()
	if len(got) != 1 {
		t.Fatalf("Validate() = %v, want exactly one error, on %q", err, wantField)
	}

	if got[0].Field != wantField || !strings.Contains(got[0].Message, wantRule) {
		t.Fatalf("Validate() = %q %q, want field %q with %q", got[0].Field, got[0].Message, wantField, wantRule)
	}
}
