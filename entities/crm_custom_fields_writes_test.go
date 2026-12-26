// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// Routes of the existing CRM writes that gained customFields.
const (
	cfwHolderID       = "01a21dd0-0010-7000-8000-000000000010"
	cfwInstrumentID   = "01a21dd0-0011-7000-8000-000000000011"
	cfwLedgerID       = "01a21dd0-0012-7000-8000-000000000012"
	cfwAccountID      = "01a21dd0-0013-7000-8000-000000000013"
	cfwHoldersURL     = "/v2/organizations/" + cfdOrgID + "/holders"
	cfwHolderURL      = cfwHoldersURL + "/" + cfwHolderID
	cfwInstrumentsURL = cfwHolderURL + "/instruments"
	cfwInstrumentURL  = cfwInstrumentsURL + "/" + cfwInstrumentID
	cfwCompositionURL = "/v2/organizations/" + cfdOrgID + "/ledgers/" + cfwLedgerID + "/holders/" + cfwHolderID + "/accounts"

	// The customFields member the writes below must put on the wire, bytes
	// exact: the two numbers a float64 cannot carry, and 0, false and "" as the
	// values they are. encoding/json writes the keys sorted.
	cfwExactMember = `{"big":9007199254740993,"decimal":12345678901234567890.123456789,"empty":"","flag":false,"zero":0}`
)

// cfwValues is the map every write below sends.
func cfwValues() map[string]any {
	return map[string]any{
		"big":     json.Number(cfvBigInt),
		"decimal": json.Number(cfvBigDecimal),
		"zero":    json.Number("0"),
		"flag":    false,
		"empty":   "",
	}
}

// cfwResponseMember is the customFields a response carries back: the same two
// numbers and the three zero values, one more key, in server order.
const cfwResponseMember = `{"big":9007199254740993,"decimal":12345678901234567890.123456789,"zero":0,"flag":false,"empty":"","ref":"abc"}`

// assertCustomFieldsDecoded checks a decoded response carries the exact
// numbers as json.Number and the zero values as values.
func assertCustomFieldsDecoded(t *testing.T, got models.CustomFields) {
	t.Helper()

	assert.Equal(t, json.Number(cfvBigInt), got["big"])
	assert.Equal(t, json.Number(cfvBigDecimal), got["decimal"])
	assert.Equal(t, json.Number("0"), got["zero"])
	assert.Equal(t, false, got["flag"])
	assert.IsType(t, "", got["empty"])
	assert.Empty(t, got["empty"])
	assert.Equal(t, "abc", got["ref"])
}

// customFieldsMember returns the raw bytes of the customFields member of a
// request body and whether it is there.
func customFieldsMember(t *testing.T, body string) (string, bool) {
	t.Helper()

	var members map[string]json.RawMessage

	require.NoError(t, json.Unmarshal([]byte(body), &members))

	raw, ok := members["customFields"]

	return string(raw), ok
}

// TestCRMWrites_CustomFieldsOnTheWire pins, at the facade, the customFields
// member of Holders and Instruments Create and Update: exact bytes, nothing lost
// to a float, 0, false and "" present, and the response decoded exactly.
func TestCRMWrites_CustomFieldsOnTheWire(t *testing.T) {
	ctx := context.Background()

	holderBody := `{"id":"` + cfwHolderID + `","name":"Alice","customFields":` + cfwResponseMember + `}`
	instrumentBody := `{"id":"` + cfwInstrumentID + `","holderId":"` + cfwHolderID + `","customFields":` + cfwResponseMember + `}`

	tests := []struct {
		name       string
		status     int
		response   string
		wantMethod string
		wantPath   string
		call       func(t *testing.T, srv *httptest.Server) (models.CustomFields, error)
	}{
		{
			name: "Holders.Create", status: http.StatusCreated, response: holderBody, wantMethod: http.MethodPost, wantPath: cfwHoldersURL,
			call: func(t *testing.T, srv *httptest.Server) (models.CustomFields, error) {
				t.Helper()

				got, err := newTestHoldersFacade(t, srv).Create(ctx, cfdOrgID,
					models.NewCreateHolderInput(models.HolderTypeNaturalPerson, "Alice", "123").WithCustomFields(cfwValues()))
				if err != nil {
					return nil, err
				}

				return got.CustomFields, nil
			},
		},
		{
			name: "Holders.Update", status: http.StatusOK, response: holderBody, wantMethod: http.MethodPatch, wantPath: cfwHolderURL,
			call: func(t *testing.T, srv *httptest.Server) (models.CustomFields, error) {
				t.Helper()

				got, err := newTestHoldersFacade(t, srv).Update(ctx, cfdOrgID, cfwHolderID,
					models.NewUpdateHolderInput().WithCustomFields(cfwValues()))
				if err != nil {
					return nil, err
				}

				return got.CustomFields, nil
			},
		},
		{
			name: "Instruments.Create", status: http.StatusCreated, response: instrumentBody, wantMethod: http.MethodPost, wantPath: cfwInstrumentsURL,
			call: func(t *testing.T, srv *httptest.Server) (models.CustomFields, error) {
				t.Helper()

				got, err := newTestInstrumentsFacade(t, srv).Create(ctx, cfdOrgID, cfwHolderID,
					validCreateInstrumentInput().WithCustomFields(cfwValues()))
				if err != nil {
					return nil, err
				}

				return got.CustomFields, nil
			},
		},
		{
			name: "Instruments.Update", status: http.StatusOK, response: instrumentBody, wantMethod: http.MethodPatch, wantPath: cfwInstrumentURL,
			call: func(t *testing.T, srv *httptest.Server) (models.CustomFields, error) {
				t.Helper()

				got, err := newTestInstrumentsFacade(t, srv).Update(ctx, cfdOrgID, cfwHolderID, cfwInstrumentID,
					validUpdateInstrumentInput().WithCustomFields(cfwValues()))
				if err != nil {
					return nil, err
				}

				return got.CustomFields, nil
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, tt.status, tt.response)

			got, err := tt.call(t, srv)
			require.NoError(t, err)
			assertCustomFieldsDecoded(t, got)

			req := rec.only(t)
			assert.Equal(t, tt.wantMethod, req.method)
			assert.Equal(t, tt.wantPath, req.path)

			member, ok := customFieldsMember(t, req.body)
			require.True(t, ok, "customFields is sent when set")
			assert.Equal(t, cfwExactMember, member)
		})
	}
}

// TestCRMWrites_PatchPresence pins the JSON Merge Patch presence of the two
// updates: a nil value is null for that key alone, and the member is left out
// when customFields is not set.
func TestCRMWrites_PatchPresence(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name       string
		response   string
		call       func(t *testing.T, srv *httptest.Server) error
		wantMember string
		wantSent   bool
	}{
		{
			name: "Holders.Update/null removes one key", response: `{"id":"` + cfwHolderID + `"}`,
			call: func(t *testing.T, srv *httptest.Server) error {
				t.Helper()

				_, err := newTestHoldersFacade(t, srv).Update(ctx, cfdOrgID, cfwHolderID,
					models.NewUpdateHolderInput().WithCustomFields(map[string]any{"rg": nil, "keep": "x", "flag": false}))

				return err
			},
			wantMember: `{"flag":false,"keep":"x","rg":null}`, wantSent: true,
		},
		{
			name: "Holders.Update/not set", response: `{"id":"` + cfwHolderID + `"}`,
			call: func(t *testing.T, srv *httptest.Server) error {
				t.Helper()

				_, err := newTestHoldersFacade(t, srv).Update(ctx, cfdOrgID, cfwHolderID, models.NewUpdateHolderInput().WithName("Renamed"))

				return err
			},
		},
		{
			name: "Instruments.Update/null removes one key", response: `{"id":"` + cfwInstrumentID + `","holderId":"` + cfwHolderID + `"}`,
			call: func(t *testing.T, srv *httptest.Server) error {
				t.Helper()

				_, err := newTestInstrumentsFacade(t, srv).Update(ctx, cfdOrgID, cfwHolderID, cfwInstrumentID,
					validUpdateInstrumentInput().WithCustomFields(map[string]any{"ref": nil, "keep": json.Number("0")}))

				return err
			},
			wantMember: `{"keep":0,"ref":null}`, wantSent: true,
		},
		{
			name: "Instruments.Update/not set", response: `{"id":"` + cfwInstrumentID + `","holderId":"` + cfwHolderID + `"}`,
			call: func(t *testing.T, srv *httptest.Server) error {
				t.Helper()

				_, err := newTestInstrumentsFacade(t, srv).Update(ctx, cfdOrgID, cfwHolderID, cfwInstrumentID, validUpdateInstrumentInput())

				return err
			},
		},
		{
			name: "Holders.Create/not set", response: `{"id":"` + cfwHolderID + `"}`,
			call: func(t *testing.T, srv *httptest.Server) error {
				t.Helper()

				_, err := newTestHoldersFacade(t, srv).Create(ctx, cfdOrgID, models.NewCreateHolderInput(models.HolderTypeNaturalPerson, "Alice", "123"))

				return err
			},
		},
		{
			name: "Instruments.Create/not set", response: `{"id":"` + cfwInstrumentID + `","holderId":"` + cfwHolderID + `"}`,
			call: func(t *testing.T, srv *httptest.Server) error {
				t.Helper()

				_, err := newTestInstrumentsFacade(t, srv).Create(ctx, cfdOrgID, cfwHolderID, validCreateInstrumentInput())

				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, tt.response)

			require.NoError(t, tt.call(t, srv))

			member, sent := customFieldsMember(t, rec.only(t).body)
			assert.Equal(t, tt.wantSent, sent)

			if tt.wantSent {
				assert.Equal(t, tt.wantMember, member)
			}
		})
	}
}

// TestCRMWrites_RefusedLocally pins that a value the contract cannot carry is
// refused before any request, and that the refusal names no value.
func TestCRMWrites_RefusedLocally(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name string
		call func(t *testing.T, srv *httptest.Server) error
	}{
		{"Holders.Create/nil value", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestHoldersFacade(t, srv).Create(ctx, cfdOrgID,
				models.NewCreateHolderInput(models.HolderTypeNaturalPerson, "Alice", "123").WithCustomFields(map[string]any{"rg": nil, "badge": cfdSecret}))
			return err
		}},
		{"Holders.Create/float", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestHoldersFacade(t, srv).Create(ctx, cfdOrgID,
				models.NewCreateHolderInput(models.HolderTypeNaturalPerson, "Alice", "123").WithCustomFields(map[string]any{"rg": 4242.5}))
			return err
		}},
		{"Instruments.Create/nil value", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestInstrumentsFacade(t, srv).Create(ctx, cfdOrgID, cfwHolderID, validCreateInstrumentInput().WithCustomFields(map[string]any{"ref": nil, "badge": cfdSecret}))
			return err
		}},
		{"Instruments.Update/float", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestInstrumentsFacade(t, srv).Update(ctx, cfdOrgID, cfwHolderID, cfwInstrumentID, validUpdateInstrumentInput().WithCustomFields(map[string]any{"ref": 4242.5}))
			return err
		}},
		{"Holders.Update/customFields in NullFields", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestHoldersFacade(t, srv).Update(ctx, cfdOrgID, cfwHolderID, models.NewUpdateHolderInput().WithNullField("customFields"))
			return err
		}},
		{"Composition/nil value", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestCompositionFacade(t, srv).CreateHolderAccount(ctx, cfdOrgID, cfwLedgerID, cfwHolderID,
				models.NewCreateHolderAccountInput("USD", "deposit").WithCustomFields(map[string]any{"ref": nil, "badge": cfdSecret}))
			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, `{}`)

			err := tt.call(t, srv)
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "4242", "no submitted value is echoed")
			assert.Empty(t, rec.all(), "a refused call sends no request")
		})
	}
}

// TestCRMWrites_ValueServerErrors pins that the value errors of the CRM writes
// reach the caller with their code intact and that nothing the caller sent comes
// back in the message. The codes are literal fixtures: naming them is not part
// of this layer.
func TestCRMWrites_ValueServerErrors(t *testing.T) {
	ctx := context.Background()
	secret := map[string]any{"rg": cfdSecret}

	calls := map[string]func(t *testing.T, srv *httptest.Server) error{
		"Holders.Create": func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestHoldersFacade(t, srv).Create(ctx, cfdOrgID,
				models.NewCreateHolderInput(models.HolderTypeNaturalPerson, "Alice", "123").WithCustomFields(secret))

			return err
		},
		"Holders.Update": func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestHoldersFacade(t, srv).Update(ctx, cfdOrgID, cfwHolderID, models.NewUpdateHolderInput().WithCustomFields(secret))

			return err
		},
		"Instruments.Create": func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestInstrumentsFacade(t, srv).Create(ctx, cfdOrgID, cfwHolderID, validCreateInstrumentInput().WithCustomFields(secret))

			return err
		},
		"Instruments.Update": func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestInstrumentsFacade(t, srv).Update(ctx, cfdOrgID, cfwHolderID, cfwInstrumentID, validUpdateInstrumentInput().WithCustomFields(secret))

			return err
		},
	}

	codes := []struct {
		status   int
		code     string
		title    string
		detail   string
		category sdkerrors.ErrorCategory
	}{
		{http.StatusForbidden, "0043", "Forbidden", "The caller is not allowed to write custom field values.", sdkerrors.CategoryAuthorization},
		{http.StatusConflict, "0626", "Custom Field Catalog Revision Obsolete", "The catalog changed during the write. Please try again.", sdkerrors.CategoryConflict},
		{http.StatusConflict, "0637", "Custom Field Write Conflict", "The write lost a race and nothing was stored. Please try again.", sdkerrors.CategoryConflict},
		{http.StatusUnprocessableEntity, "0635", "Custom Field Value Rejected", "Key rg: unknown key.", sdkerrors.CategoryUnprocessable},
		{http.StatusUnprocessableEntity, "0636", "Custom Field Map Invalid", "The custom fields map is invalid: more than 100 keys.", sdkerrors.CategoryUnprocessable},
		{http.StatusInternalServerError, "0638", "Custom Fields Unavailable", "Custom fields are not available in this installation.", sdkerrors.CategoryInternal},
	}

	for name, call := range calls {
		for _, tt := range codes {
			t.Run(name+"/"+tt.code, func(t *testing.T) {
				rec, srv := newAPServer(t, tt.status, cfdError(tt.status, tt.code, tt.title, tt.detail))

				err := call(t, srv)
				require.Error(t, err)

				var sdkErr *sdkerrors.Error
				require.ErrorAs(t, err, &sdkErr)
				assert.Equal(t, tt.code, sdkErr.APICode)
				assert.Equal(t, tt.status, sdkErr.StatusCode)
				assert.Equal(t, tt.category, sdkErr.Category)
				assert.NotContains(t, err.Error(), cfdSecret)
				assert.Len(t, rec.all(), 1)
			})
		}

		t.Run(name+"/500 without a code", func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusInternalServerError, `{"title":"Internal Server Error","message":"Custom field record persistence is unavailable"}`)

			err := call(t, srv)
			require.Error(t, err)
			assert.Equal(t, http.StatusInternalServerError, sdkerrors.GetStatusCode(err))
			assert.NotContains(t, err.Error(), cfdSecret)
		})
	}
}

// TestCompositionFacade_CustomFields pins the composition with customFields: the
// body carries the instrument values exactly, a full 201 decodes the numbers
// exactly, and a 201 with instrumentError is a partial success, not an error.
func TestCompositionFacade_CustomFields(t *testing.T) {
	ctx := context.Background()
	account := `"account":{"id":"` + cfwAccountID + `","name":"Ops Cash","assetCode":"USD"}`
	input := func() *models.CreateHolderAccountInput {
		return models.NewCreateHolderAccountInput("USD", "deposit").WithName("Ops Cash").WithCustomFields(cfwValues())
	}

	t.Run("full success decodes the instrument values exactly", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, `{`+account+`,"instrument":{"id":"`+cfwInstrumentID+`","holderId":"`+cfwHolderID+`","customFields":`+cfwResponseMember+`}}`)

		got, err := newTestCompositionFacade(t, srv).CreateHolderAccount(ctx, cfdOrgID, cfwLedgerID, cfwHolderID, input())
		require.NoError(t, err)
		require.NotNil(t, got.Instrument)
		assert.Nil(t, got.InstrumentError)
		assertCustomFieldsDecoded(t, got.Instrument.CustomFields)

		req := rec.only(t)
		assert.Equal(t, http.MethodPost, req.method)
		assert.Equal(t, cfwCompositionURL, req.path)

		member, ok := customFieldsMember(t, req.body)
		require.True(t, ok)
		assert.Equal(t, cfwExactMember, member)
	})

	t.Run("a 201 with instrumentError is a partial success", func(t *testing.T) {
		for _, reason := range []string{"0635", "0636", "0637"} {
			_, srv := newAPServer(t, http.StatusCreated, `{`+account+`,"instrument":null,"instrumentError":{"status":"FAILED","reason":"`+reason+`"}}`)

			got, err := newTestCompositionFacade(t, srv).CreateHolderAccount(ctx, cfdOrgID, cfwLedgerID, cfwHolderID, input())
			require.NoError(t, err, "the account committed: the response is a success")
			require.NotNil(t, got.Account)
			assert.Nil(t, got.Instrument)
			require.NotNil(t, got.InstrumentError)
			assert.Equal(t, "FAILED", got.InstrumentError.Status)
			assert.Equal(t, reason, got.InstrumentError.Reason)
		}
	})

	t.Run("an account-only request sends no customFields", func(t *testing.T) {
		rec, srv := newAPServer(t, http.StatusCreated, `{`+account+`}`)

		_, err := newTestCompositionFacade(t, srv).CreateHolderAccount(ctx, cfdOrgID, cfwLedgerID, cfwHolderID, models.NewCreateHolderAccountInput("USD", "deposit"))
		require.NoError(t, err)

		_, ok := customFieldsMember(t, rec.only(t).body)
		assert.False(t, ok)
	})
}
