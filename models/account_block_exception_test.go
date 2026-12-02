// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// capturedBlockExceptionsAccepted is the 201 body of the exchange
// lote-aceito-com-e-sem-ttl, captured from a local Midaz ledger (develop,
// contract of 4.6.0) and copied in compact form with the server's key order:
// the first exception was sent with a ttl of 60 seconds, the second without.
const capturedBlockExceptionsAccepted = `{"exceptions":[{"accountBlockExceptionId":"01a23397-ddde-727a-b2ff-91f3e34e4782","accountAlias":"@saldo-11068","amount":"10.00","expiresAt":"2026-12-01T21:53:00.478159299Z"},{"accountBlockExceptionId":"01a23397-ddde-727e-9e06-8781f8827f00","accountAlias":"@saldo-11068","amount":"5","expiresAt":"2026-12-01T21:57:00.478159299Z"}]}`

const capturedBlockExceptionAlias = "@saldo-11068"

func TestAccountBlockExceptions_DecodesCaptured(t *testing.T) {
	t.Run("lote-de-excecoes-aceito", func(t *testing.T) {
		result := decodeCaptured[AccountBlockExceptions](t, capturedBlockExceptionsAccepted)

		assert.Equal(t, AccountBlockExceptions{
			Exceptions: []AccountBlockException{
				{
					AccountBlockExceptionID: "01a23397-ddde-727a-b2ff-91f3e34e4782",
					AccountAlias:            capturedBlockExceptionAlias,
					Amount:                  "10.00",
					ExpiresAt:               mustTime(t, "2026-12-01T21:53:00.478159299Z"),
				},
				{
					AccountBlockExceptionID: "01a23397-ddde-727e-9e06-8781f8827f00",
					AccountAlias:            capturedBlockExceptionAlias,
					Amount:                  "5",
					ExpiresAt:               mustTime(t, "2026-12-01T21:57:00.478159299Z"),
				},
			},
		}, result)
	})

	t.Run("valor-enviado-como-digitado", func(t *testing.T) {
		result := decodeCaptured[AccountBlockExceptions](t, capturedBlockExceptionsAccepted)

		require.Len(t, result.Exceptions, 2)
		assert.Equal(t, "10.00", result.Exceptions[0].Amount, "the served amount is kept as a string, without numeric conversion")
		assert.Equal(t, "5", result.Exceptions[1].Amount)
	})
}

func TestCreateAccountBlockExceptionsInput_JSON(t *testing.T) {
	tests := []struct {
		name  string
		input *CreateAccountBlockExceptionsInput
		want  string
	}{
		{
			"lote-de-excecoes-aceito",
			NewCreateAccountBlockExceptionsInput().
				WithExceptionTTL(capturedBlockExceptionAlias, "10.00", 60).
				WithException(capturedBlockExceptionAlias, "5"),
			`{"exceptions":[{"accountAlias":"@saldo-11068","amount":"10.00","ttl":60},{"accountAlias":"@saldo-11068","amount":"5"}]}`,
		},
		{
			"ttl-ausente-omitido",
			NewCreateAccountBlockExceptionsInput().WithException(capturedBlockExceptionAlias, "1"),
			`{"exceptions":[{"accountAlias":"@saldo-11068","amount":"1"}]}`,
		},
		{
			"ttl zero is omitted",
			NewCreateAccountBlockExceptionsInput().WithExceptionTTL(capturedBlockExceptionAlias, "1", 0),
			`{"exceptions":[{"accountAlias":"@saldo-11068","amount":"1"}]}`,
		},
		{
			"valor-enviado-como-digitado",
			NewCreateAccountBlockExceptionsInput().WithException(capturedBlockExceptionAlias, "10.00"),
			`{"exceptions":[{"accountAlias":"@saldo-11068","amount":"10.00"}]}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, err := json.Marshal(tt.input)
			require.NoError(t, err)

			// Compared as text, not JSONEq, so key order and the amount as a
			// string are checked byte for byte.
			assert.Equal(t, tt.want, string(body))
		})
	}
}

func TestCreateAccountBlockExceptionsInput_BuildersOnNil(t *testing.T) {
	var input *CreateAccountBlockExceptionsInput

	assert.NotPanics(t, func() {
		assert.Nil(t, input.WithException(capturedBlockExceptionAlias, "1"))
		assert.Nil(t, input.WithExceptionTTL(capturedBlockExceptionAlias, "1", 60))
	})
}

func TestCreateAccountBlockExceptionsInput_BuildersReturnReceiver(t *testing.T) {
	input := NewCreateAccountBlockExceptionsInput()

	assert.Same(t, input, input.WithException(capturedBlockExceptionAlias, "1"))
	assert.Same(t, input, input.WithExceptionTTL(capturedBlockExceptionAlias, "2", 60))
	assert.Equal(t, []AccountBlockExceptionInput{
		{AccountAlias: capturedBlockExceptionAlias, Amount: "1"},
		{AccountAlias: capturedBlockExceptionAlias, Amount: "2", TTL: 60},
	}, input.Exceptions)
}

func TestCreateAccountBlockExceptionsInput_ValidateRejectsNil(t *testing.T) {
	// input-nulo-recusado
	var input *CreateAccountBlockExceptionsInput

	require.EqualError(t, input.Validate(), "input cannot be nil")
}

// blockExceptionsBatch builds a batch of n valid exceptions.
func blockExceptionsBatch(n int) *CreateAccountBlockExceptionsInput {
	input := NewCreateAccountBlockExceptionsInput()
	for range n {
		input.WithException(capturedBlockExceptionAlias, "1")
	}

	return input
}

// blockExceptionsBatchAtTheLimits builds one batch of 100 exceptions that also
// carries an alias of 100 characters and the ttls 1 and 86400.
func blockExceptionsBatchAtTheLimits() *CreateAccountBlockExceptionsInput {
	input := NewCreateAccountBlockExceptionsInput().
		WithException("@"+strings.Repeat("a", 99), "1").
		WithExceptionTTL(capturedBlockExceptionAlias, "1", 1).
		WithExceptionTTL(capturedBlockExceptionAlias, "1", 86400)
	for range 97 {
		input.WithException(capturedBlockExceptionAlias, "1")
	}

	return input
}

func TestCreateAccountBlockExceptionsInput_Validate(t *testing.T) {
	tests := []struct {
		name      string
		input     *CreateAccountBlockExceptionsInput
		wantField string
	}{
		{"lote-vazio-recusado", NewCreateAccountBlockExceptionsInput(), "exceptions"},
		{"lote-vazio-recusado/empty slice", &CreateAccountBlockExceptionsInput{Exceptions: []AccountBlockExceptionInput{}}, "exceptions"},
		{"lote-acima-de-100-recusado", blockExceptionsBatch(101), "exceptions"},
		{"alias-invalido-recusado/empty", NewCreateAccountBlockExceptionsInput().WithException("", "1"), "exceptions[0].accountAlias"},
		{"alias-invalido-recusado/101 characters", NewCreateAccountBlockExceptionsInput().WithException("@"+strings.Repeat("a", 100), "1"), "exceptions[0].accountAlias"},
		{"alias-invalido-recusado/101 multibyte characters", NewCreateAccountBlockExceptionsInput().WithException(strings.Repeat("é", 101), "1"), "exceptions[0].accountAlias"},
		{"valor-invalido-recusado/empty", NewCreateAccountBlockExceptionsInput().WithException(capturedBlockExceptionAlias, ""), "exceptions[0].amount"},
		{"valor-invalido-recusado/not decimal", NewCreateAccountBlockExceptionsInput().WithException(capturedBlockExceptionAlias, "abc"), "exceptions[0].amount"},
		{"valor-invalido-recusado/leading space", NewCreateAccountBlockExceptionsInput().WithException(capturedBlockExceptionAlias, " 5"), "exceptions[0].amount"},
		{"valor-invalido-recusado/NaN", NewCreateAccountBlockExceptionsInput().WithException(capturedBlockExceptionAlias, "NaN"), "exceptions[0].amount"},
		{"valor-invalido-recusado/zero", NewCreateAccountBlockExceptionsInput().WithException(capturedBlockExceptionAlias, "0"), "exceptions[0].amount"},
		{"valor-invalido-recusado/zero with decimals", NewCreateAccountBlockExceptionsInput().WithException(capturedBlockExceptionAlias, "0.00"), "exceptions[0].amount"},
		{"valor-invalido-recusado/negative", NewCreateAccountBlockExceptionsInput().WithException(capturedBlockExceptionAlias, "-1"), "exceptions[0].amount"},
		{"ttl-fora-da-faixa-recusado/negative", NewCreateAccountBlockExceptionsInput().WithExceptionTTL(capturedBlockExceptionAlias, "1", -5), "exceptions[0].ttl"},
		{"ttl-fora-da-faixa-recusado/86401", NewCreateAccountBlockExceptionsInput().WithExceptionTTL(capturedBlockExceptionAlias, "1", 86401), "exceptions[0].ttl"},
		{
			"item-invalido-identificado",
			NewCreateAccountBlockExceptionsInput().
				WithException(capturedBlockExceptionAlias, "1").
				WithException(capturedBlockExceptionAlias, "-1"),
			"exceptions[1].amount",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.input.Validate()
			require.Error(t, err)
			assert.Equal(t, []string{tt.wantField}, accountPlanFieldErrors(t, err))
		})
	}
}

func TestCreateAccountBlockExceptionsInput_ValidateNamesEveryInvalidItem(t *testing.T) {
	input := NewCreateAccountBlockExceptionsInput().
		WithExceptionTTL("", "abc", -1).
		WithException(capturedBlockExceptionAlias, "1").
		WithExceptionTTL(capturedBlockExceptionAlias, "0", 86401)

	err := input.Validate()
	require.Error(t, err)
	assert.Equal(t, []string{
		"exceptions[0].accountAlias",
		"exceptions[0].amount",
		"exceptions[0].ttl",
		"exceptions[2].amount",
		"exceptions[2].ttl",
	}, accountPlanFieldErrors(t, err))
}

func TestCreateAccountBlockExceptionsInput_ValidateAccepts(t *testing.T) {
	tests := []struct {
		name  string
		input *CreateAccountBlockExceptionsInput
	}{
		{"limites-aceitos", blockExceptionsBatchAtTheLimits()},
		{"limites-aceitos/100 items", blockExceptionsBatch(100)},
		{"limites-aceitos/alias of 100 characters", NewCreateAccountBlockExceptionsInput().WithException("@"+strings.Repeat("a", 99), "1")},
		{"limites-aceitos/alias of 100 multibyte characters", NewCreateAccountBlockExceptionsInput().WithException(strings.Repeat("é", 100), "1")},
		{"limites-aceitos/ttl 1", NewCreateAccountBlockExceptionsInput().WithExceptionTTL(capturedBlockExceptionAlias, "1", 1)},
		{"limites-aceitos/ttl 86400", NewCreateAccountBlockExceptionsInput().WithExceptionTTL(capturedBlockExceptionAlias, "1", 86400)},
		{"ttl omitted", NewCreateAccountBlockExceptionsInput().WithException(capturedBlockExceptionAlias, "1")},
		{"one item", NewCreateAccountBlockExceptionsInput().WithException(capturedBlockExceptionAlias, "10.00")},
		{"fractional amount", NewCreateAccountBlockExceptionsInput().WithException(capturedBlockExceptionAlias, "0.01")},
		{"alias existence left to the server", NewCreateAccountBlockExceptionsInput().WithException("@naoexiste", "1")},
		{"alias format left to the server", NewCreateAccountBlockExceptionsInput().WithException("no-at-sign", "1")},
		// Only an empty alias is refused locally; a blank one is the server's call.
		{"blank alias left to the server", NewCreateAccountBlockExceptionsInput().WithException("   ", "1")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NoError(t, tt.input.Validate())
		})
	}
}

func TestCreateAccountBlockExceptionsInput_ValidateDoesNotRewrite(t *testing.T) {
	input := NewCreateAccountBlockExceptionsInput().
		WithExceptionTTL(" @saldo-11068 ", "10.00", 60).
		WithException(capturedBlockExceptionAlias, "-0.50").
		WithExceptionTTL("", "", 86401)

	want := []AccountBlockExceptionInput{
		{AccountAlias: " @saldo-11068 ", Amount: "10.00", TTL: 60},
		{AccountAlias: capturedBlockExceptionAlias, Amount: "-0.50"},
		{AccountAlias: "", Amount: "", TTL: 86401},
	}

	_ = input.Validate()

	assert.Equal(t, want, input.Exceptions)
}
