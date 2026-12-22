// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/LerianStudio/midaz-sdk-golang/v6/pkg/sdkctx"
)

// Identifiers and routes of the custom field definition exchanges below.
const (
	cfdOrgID      = "01a21da6-a657-7c9a-a4e5-1d488031102e"
	cfdDefID      = "01a21dd0-0001-7000-8000-000000000001"
	cfdBaseURL    = "/v2/organizations/" + cfdOrgID + "/custom-field-definitions"
	cfdValidate   = cfdBaseURL + "/validate"
	cfdDefURL     = cfdBaseURL + "/" + cfdDefID
	cfdHistoryURL = cfdDefURL + "/history"

	// cfdSecret is a value that must never come back in an error: it travels in
	// the label, the pattern, the options and the sample of the requests below.
	cfdSecret = "SECRET-VALUE-4242"
)

// Request and response bodies of the custom field definition routes, in the
// compact form and key order of the Midaz DTOs. Tests compare bytes against
// them; none is produced by the SDK's own marshal.
const (
	// POST custom-field-definitions: required and sensitive set to true.
	cfdCreateRequest = `{"entity":"holder","key":"rg","label":"RG","type":"string","required":true,"sensitive":true,"pattern":"^[0-9]{4,5}$"}`
	// A definition as the server returns it; sensitivityLocked present and false.
	cfdDefinition = `{"id":"01a21dd0-0001-7000-8000-000000000001","organizationId":"01a21da6-a657-7c9a-a4e5-1d488031102e","entity":"holder","key":"rg","label":"RG","type":"string","required":true,"sensitive":true,"pattern":"^[0-9]{4,5}$","state":"writable","version":3,"owner":{"kind":"application","id":"01a21dd0-0002-7000-8000-000000000002"},"sensitivityLocked":false}`
	// The same definition for a caller who cannot manage it: no sensitivityLocked.
	cfdDefinitionUnmanaged = `{"id":"01a21dd0-0001-7000-8000-000000000001","organizationId":"01a21da6-a657-7c9a-a4e5-1d488031102e","entity":"holder","key":"rg","label":"RG","type":"string","required":false,"sensitive":true,"state":"read_only","version":4,"owner":{"kind":"person","id":"01a21dd0-0002-7000-8000-000000000002"}}`
	// PATCH: required false is a value, expectedVersion leads.
	cfdUpdateRequest = `{"expectedVersion":3,"label":"RG do titular","required":false,"sensitive":false,"state":"read_only"}`
	// PATCH removing the regex.
	cfdUpdateRemoveRequest = `{"expectedVersion":3,"pattern":""}`
	// POST custom-field-definitions/validate.
	cfdValidateRequest      = `{"entity":"holder","type":"string","required":true,"pattern":"^[0-9]{4,5}$","sample":"01234"}`
	cfdValidateZeroRequest  = `{"entity":"instrument","type":"number","required":false,"sample":0}`
	cfdValidateFalseRequest = `{"entity":"instrument","type":"boolean","required":false,"sample":false}`
	// A page of definitions with the cursor of the next one.
	cfdListPage1 = `{"items":[` + cfdDefinition + `],"limit":1,"next_cursor":"c2"}`
	cfdListPage2 = `{"items":[` + cfdDefinitionUnmanaged + `],"limit":1}`
	// A page of revisions, oldest first; the second drops the regex.
	cfdRevisionsPage1 = `{"items":[{"definitionId":"01a21dd0-0001-7000-8000-000000000001","version":1,"operation":"created","label":"RG","required":true,"sensitive":true,"pattern":"^[0-9]{4,5}$","state":"writable","author":{"kind":"application","id":"01a21dd0-0002-7000-8000-000000000002"},"revisedAt":"2026-12-21T10:00:00Z"}],"limit":1,"next_cursor":"r2"}`
	cfdRevisionsPage2 = `{"items":[{"definitionId":"01a21dd0-0001-7000-8000-000000000001","version":2,"operation":"updated","label":"RG","required":false,"sensitive":true,"state":"read_only","author":{"kind":"person","id":"01a21dd0-0003-7000-8000-000000000003"},"revisedAt":"2026-12-21T11:00:00Z"}],"limit":1}`
)

// cfdError builds a problem body the way the server writes one: the key and a
// safe reason, never a value.
func cfdError(status int, code, title, detail string) string {
	return `{"type":"https://errors.lerian.studio/v1/` + code + `","title":"` + title + `","status":` + strconv.Itoa(status) +
		`,"detail":"` + detail + `","code":"` + code + `"}`
}

func newTestCustomFieldDefinitionsFacade(t *testing.T, srv *httptest.Server) *customFieldDefinitionsFacade {
	t.Helper()

	return newCustomFieldDefinitionsFacade(newTestLedgerClient(t, srv), false)
}

func cfdCreateInput() *models.CreateCustomFieldDefinitionInput {
	return models.NewCreateCustomFieldDefinitionInput(models.CustomFieldEntityHolder, "rg", "RG", models.CustomFieldTypeString).
		WithRequired(true).WithSensitive(true).WithPattern("^[0-9]{4,5}$")
}

func cfdUpdateInput() *models.UpdateCustomFieldDefinitionInput {
	return models.NewUpdateCustomFieldDefinitionInput(3).WithLabel("RG do titular").
		WithRequired(false).WithSensitive(false).WithState(models.CustomFieldStateReadOnly)
}

func cfdValidateInput() *models.ValidateCustomFieldRuleInput {
	return models.NewValidateCustomFieldRuleInput(models.CustomFieldEntityHolder, models.CustomFieldTypeString, json.RawMessage(`"01234"`)).
		WithRequired(true).WithPattern("^[0-9]{4,5}$")
}

// TestCustomFieldDefinitionsFacade_Wire pins method, path, query, body bytes
// and the decoded result of the six operations.
func TestCustomFieldDefinitionsFacade_Wire(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name       string
		status     int
		response   string
		wantMethod string
		wantPath   string
		wantQuery  url.Values
		wantBody   string
		call       func(t *testing.T, f *customFieldDefinitionsFacade)
	}{
		{
			name: "Create", status: http.StatusCreated, response: cfdDefinition,
			wantMethod: http.MethodPost, wantPath: cfdBaseURL, wantBody: cfdCreateRequest,
			call: func(t *testing.T, f *customFieldDefinitionsFacade) {
				t.Helper()

				got, err := f.Create(ctx, cfdOrgID, cfdCreateInput())
				require.NoError(t, err)
				assert.Equal(t, cfdDefID, got.ID)
				assert.Equal(t, "rg", got.Key)
				assert.True(t, got.Required)
				assert.True(t, got.Sensitive)
				assert.Equal(t, uint64(3), got.Version)
				assert.Equal(t, models.CustomFieldDefinitionParty{Kind: "application", ID: "01a21dd0-0002-7000-8000-000000000002"}, got.Owner)
				require.NotNil(t, got.SensitivityLocked)
				assert.False(t, *got.SensitivityLocked)
			},
		},
		{
			name: "Get", status: http.StatusOK, response: cfdDefinitionUnmanaged,
			wantMethod: http.MethodGet, wantPath: cfdDefURL,
			call: func(t *testing.T, f *customFieldDefinitionsFacade) {
				t.Helper()

				got, err := f.Get(ctx, cfdOrgID, cfdDefID)
				require.NoError(t, err)
				assert.Equal(t, models.CustomFieldStateReadOnly, got.State)
				assert.False(t, got.Required)
				assert.True(t, got.Sensitive)
				assert.Nil(t, got.SensitivityLocked, "absent is not false: the caller does not manage the definition")
			},
		},
		{
			name: "Update", status: http.StatusOK, response: cfdDefinitionUnmanaged,
			wantMethod: http.MethodPatch, wantPath: cfdDefURL, wantBody: cfdUpdateRequest,
			call: func(t *testing.T, f *customFieldDefinitionsFacade) {
				t.Helper()

				got, err := f.Update(ctx, cfdOrgID, cfdDefID, cfdUpdateInput())
				require.NoError(t, err)
				assert.Equal(t, uint64(4), got.Version)
			},
		},
		{
			name: "Update/remove pattern", status: http.StatusOK, response: cfdDefinition,
			wantMethod: http.MethodPatch, wantPath: cfdDefURL, wantBody: cfdUpdateRemoveRequest,
			call: func(t *testing.T, f *customFieldDefinitionsFacade) {
				t.Helper()

				_, err := f.Update(ctx, cfdOrgID, cfdDefID, models.NewUpdateCustomFieldDefinitionInput(3).RemovePattern())
				require.NoError(t, err)
			},
		},
		{
			name: "Validate", status: http.StatusOK, response: `{"matches":true}`,
			wantMethod: http.MethodPost, wantPath: cfdValidate, wantBody: cfdValidateRequest,
			call: func(t *testing.T, f *customFieldDefinitionsFacade) {
				t.Helper()

				got, err := f.Validate(ctx, cfdOrgID, cfdValidateInput())
				require.NoError(t, err)
				assert.True(t, got.Matches)
			},
		},
		{
			name: "Validate/zero sample", status: http.StatusOK, response: `{"matches":false}`,
			wantMethod: http.MethodPost, wantPath: cfdValidate, wantBody: cfdValidateZeroRequest,
			call: func(t *testing.T, f *customFieldDefinitionsFacade) {
				t.Helper()

				got, err := f.Validate(ctx, cfdOrgID, models.NewValidateCustomFieldRuleInput(models.CustomFieldEntityInstrument, models.CustomFieldTypeNumber, json.RawMessage(`0`)))
				require.NoError(t, err, "matches false is an answer, not an error")
				require.NotNil(t, got)
				assert.False(t, got.Matches)
			},
		},
		{
			name: "Validate/false sample", status: http.StatusOK, response: `{"matches":true}`,
			wantMethod: http.MethodPost, wantPath: cfdValidate, wantBody: cfdValidateFalseRequest,
			call: func(t *testing.T, f *customFieldDefinitionsFacade) {
				t.Helper()

				_, err := f.Validate(ctx, cfdOrgID, models.NewValidateCustomFieldRuleInput(models.CustomFieldEntityInstrument, models.CustomFieldTypeBoolean, json.RawMessage(`false`)))
				require.NoError(t, err)
			},
		},
		{
			name: "List", status: http.StatusOK, response: cfdListPage1,
			wantMethod: http.MethodGet, wantPath: cfdBaseURL,
			wantQuery: url.Values{"entity": {"instrument"}, "limit": {"1"}, "cursor": {"abc"}},
			call: func(t *testing.T, f *customFieldDefinitionsFacade) {
				t.Helper()

				got, err := f.List(ctx, cfdOrgID, models.CustomFieldDefinitionsListOpts{Entity: models.CustomFieldEntityInstrument, Limit: 1, Cursor: "abc"})
				require.NoError(t, err)
				require.Len(t, got.Items, 1)
				assert.Equal(t, "rg", got.Items[0].Key)
				assert.Equal(t, "c2", got.Pagination.NextCursor)
			},
		},
		{
			name: "List/entity only", status: http.StatusOK, response: cfdListPage2,
			wantMethod: http.MethodGet, wantPath: cfdBaseURL, wantQuery: url.Values{"entity": {"holder"}},
			call: func(t *testing.T, f *customFieldDefinitionsFacade) {
				t.Helper()

				_, err := f.List(ctx, cfdOrgID, models.CustomFieldDefinitionsListOpts{Entity: models.CustomFieldEntityHolder})
				require.NoError(t, err)
			},
		},
		{
			name: "ListRevisions", status: http.StatusOK, response: cfdRevisionsPage1,
			wantMethod: http.MethodGet, wantPath: cfdHistoryURL, wantQuery: url.Values{"limit": {"1"}, "cursor": {"abc"}},
			call: func(t *testing.T, f *customFieldDefinitionsFacade) {
				t.Helper()

				got, err := f.ListRevisions(ctx, cfdOrgID, cfdDefID, models.CustomFieldDefinitionRevisionsListOpts{Limit: 1, Cursor: "abc"})
				require.NoError(t, err)
				require.Len(t, got.Items, 1)
				assert.Equal(t, uint64(1), got.Items[0].Version)
				assert.Equal(t, "created", got.Items[0].Operation)
				assert.True(t, got.Items[0].Required)
				assert.Equal(t, "r2", got.Pagination.NextCursor)
			},
		},
		{
			name: "ListRevisions/no options", status: http.StatusOK, response: cfdRevisionsPage2,
			wantMethod: http.MethodGet, wantPath: cfdHistoryURL,
			call: func(t *testing.T, f *customFieldDefinitionsFacade) {
				t.Helper()

				_, err := f.ListRevisions(ctx, cfdOrgID, cfdDefID, models.CustomFieldDefinitionRevisionsListOpts{})
				require.NoError(t, err)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, tt.status, tt.response)

			tt.call(t, newTestCustomFieldDefinitionsFacade(t, srv))

			req := rec.only(t)
			assert.Equal(t, tt.wantMethod, req.method)
			assert.Equal(t, tt.wantPath, req.path)

			wantQuery := tt.wantQuery
			if wantQuery == nil {
				wantQuery = url.Values{}
			}

			assert.Equal(t, wantQuery, req.query)

			if tt.wantBody != "" {
				assert.Equal(t, tt.wantBody, req.body)
			} else {
				assert.Empty(t, req.body)
			}
		})
	}
}

// TestCustomFieldDefinitionsFacade_Iterators follows next_cursor over two pages
// of each listing and checks the cursor travels as the query string.
func TestCustomFieldDefinitionsFacade_Iterators(t *testing.T) {
	ctx := context.Background()

	t.Run("definitions", func(t *testing.T) {
		rec, srv := newAPServerFunc(t, func(r *http.Request) (int, string) {
			if r.URL.Query().Get("cursor") == "c2" {
				return http.StatusOK, cfdListPage2
			}

			return http.StatusOK, cfdListPage1
		})
		f := newTestCustomFieldDefinitionsFacade(t, srv)
		opts := models.CustomFieldDefinitionsListOpts{Entity: models.CustomFieldEntityHolder, Limit: 1}

		var pages int

		for page, err := range f.Pages(ctx, cfdOrgID, opts) {
			require.NoError(t, err)
			require.Len(t, page.Items, 1)

			pages++
		}

		assert.Equal(t, 2, pages)

		reqs := rec.all()
		require.Len(t, reqs, 2)
		assert.Equal(t, url.Values{"entity": {"holder"}, "limit": {"1"}}, reqs[0].query)
		assert.Equal(t, url.Values{"entity": {"holder"}, "limit": {"1"}, "cursor": {"c2"}}, reqs[1].query)

		var keys []string

		for def, err := range f.All(ctx, cfdOrgID, opts) {
			require.NoError(t, err)

			keys = append(keys, def.Key+":"+strconv.FormatUint(def.Version, 10))
		}

		assert.Equal(t, []string{"rg:3", "rg:4"}, keys)
		assert.Equal(t, models.CustomFieldDefinitionsListOpts{Entity: models.CustomFieldEntityHolder, Limit: 1}, opts, "the caller's opts are never mutated")
	})

	t.Run("revisions", func(t *testing.T) {
		rec, srv := newAPServerFunc(t, func(r *http.Request) (int, string) {
			if r.URL.Query().Get("cursor") == "r2" {
				return http.StatusOK, cfdRevisionsPage2
			}

			return http.StatusOK, cfdRevisionsPage1
		})
		f := newTestCustomFieldDefinitionsFacade(t, srv)
		opts := models.CustomFieldDefinitionRevisionsListOpts{Limit: 1}

		var versions []uint64

		for rev, err := range f.AllRevisions(ctx, cfdOrgID, cfdDefID, opts) {
			require.NoError(t, err)

			versions = append(versions, rev.Version)
		}

		assert.Equal(t, []uint64{1, 2}, versions, "oldest first, as served")

		reqs := rec.all()
		require.Len(t, reqs, 2)
		assert.Equal(t, cfdHistoryURL, reqs[1].path)
		assert.Equal(t, url.Values{"limit": {"1"}, "cursor": {"r2"}}, reqs[1].query)

		var pages int

		for _, err := range f.RevisionPages(ctx, cfdOrgID, cfdDefID, opts) {
			require.NoError(t, err)

			pages++
		}

		assert.Equal(t, 2, pages)
	})
}

// TestCustomFieldDefinitionsFacade_EmptyPages pins that a null or empty items
// array is an empty page on both listings, not an error.
func TestCustomFieldDefinitionsFacade_EmptyPages(t *testing.T) {
	ctx := context.Background()

	for _, body := range []string{`{"items":null,"limit":10}`, `{"items":[],"limit":10}`} {
		t.Run(body, func(t *testing.T) {
			_, srv := newAPServer(t, http.StatusOK, body)
			f := newTestCustomFieldDefinitionsFacade(t, srv)

			page, err := f.List(ctx, cfdOrgID, models.CustomFieldDefinitionsListOpts{Entity: models.CustomFieldEntityHolder})
			require.NoError(t, err)
			assert.Empty(t, page.Items)

			revs, err := f.ListRevisions(ctx, cfdOrgID, cfdDefID, models.CustomFieldDefinitionRevisionsListOpts{})
			require.NoError(t, err)
			assert.Empty(t, revs.Items)

			var count int

			for _, err := range f.All(ctx, cfdOrgID, models.CustomFieldDefinitionsListOpts{Entity: models.CustomFieldEntityHolder}) {
				require.NoError(t, err)

				count++
			}

			for _, err := range f.AllRevisions(ctx, cfdOrgID, cfdDefID, models.CustomFieldDefinitionRevisionsListOpts{}) {
				require.NoError(t, err)

				count++
			}

			assert.Zero(t, count)
		})
	}
}

// TestCustomFieldDefinitionsFacade_RefusesLocally pins that a bad id, a nil
// input and an invalid input or option are refused before any request, without
// echoing what the caller sent.
func TestCustomFieldDefinitionsFacade_RefusesLocally(t *testing.T) {
	ctx := context.Background()
	holder := models.CustomFieldEntityHolder

	tests := []struct {
		name string
		call func(f *customFieldDefinitionsFacade) error
	}{
		{"List/empty org", func(f *customFieldDefinitionsFacade) error {
			_, err := f.List(ctx, "", models.CustomFieldDefinitionsListOpts{Entity: holder})
			return err
		}},
		{"List/no entity", func(f *customFieldDefinitionsFacade) error {
			_, err := f.List(ctx, cfdOrgID, models.CustomFieldDefinitionsListOpts{})
			return err
		}},
		{"List/bad entity", func(f *customFieldDefinitionsFacade) error {
			_, err := f.List(ctx, cfdOrgID, models.CustomFieldDefinitionsListOpts{Entity: "account"})
			return err
		}},
		{"List/limit above the maximum", func(f *customFieldDefinitionsFacade) error {
			_, err := f.List(ctx, cfdOrgID, models.CustomFieldDefinitionsListOpts{Entity: holder, Limit: 101})
			return err
		}},
		{"Create/empty org", func(f *customFieldDefinitionsFacade) error {
			_, err := f.Create(ctx, "", cfdCreateInput())
			return err
		}},
		{"Create/nil input", func(f *customFieldDefinitionsFacade) error {
			_, err := f.Create(ctx, cfdOrgID, nil)
			return err
		}},
		{"Create/invalid input", func(f *customFieldDefinitionsFacade) error {
			_, err := f.Create(ctx, cfdOrgID, models.NewCreateCustomFieldDefinitionInput("account", "rg", cfdSecret, "color").WithPattern(cfdSecret).WithOptions(cfdSecret))
			return err
		}},
		{"Get/empty org", func(f *customFieldDefinitionsFacade) error {
			_, err := f.Get(ctx, "", cfdDefID)
			return err
		}},
		{"Get/empty id", func(f *customFieldDefinitionsFacade) error {
			_, err := f.Get(ctx, cfdOrgID, "")
			return err
		}},
		{"Update/empty id", func(f *customFieldDefinitionsFacade) error {
			_, err := f.Update(ctx, cfdOrgID, "", cfdUpdateInput())
			return err
		}},
		{"Update/nil input", func(f *customFieldDefinitionsFacade) error {
			_, err := f.Update(ctx, cfdOrgID, cfdDefID, nil)
			return err
		}},
		{"Update/no expected version", func(f *customFieldDefinitionsFacade) error {
			_, err := f.Update(ctx, cfdOrgID, cfdDefID, models.NewUpdateCustomFieldDefinitionInput(0).WithLabel(cfdSecret))
			return err
		}},
		{"Update/nothing to change", func(f *customFieldDefinitionsFacade) error {
			_, err := f.Update(ctx, cfdOrgID, cfdDefID, models.NewUpdateCustomFieldDefinitionInput(1))
			return err
		}},
		{"Update/bad state", func(f *customFieldDefinitionsFacade) error {
			_, err := f.Update(ctx, cfdOrgID, cfdDefID, models.NewUpdateCustomFieldDefinitionInput(1).WithState(cfdSecret))
			return err
		}},
		{"Validate/empty org", func(f *customFieldDefinitionsFacade) error {
			_, err := f.Validate(ctx, "", cfdValidateInput())
			return err
		}},
		{"Validate/nil input", func(f *customFieldDefinitionsFacade) error {
			_, err := f.Validate(ctx, cfdOrgID, nil)
			return err
		}},
		{"Validate/sample is not JSON", func(f *customFieldDefinitionsFacade) error {
			_, err := f.Validate(ctx, cfdOrgID, models.NewValidateCustomFieldRuleInput(holder, models.CustomFieldTypeString, json.RawMessage(cfdSecret)).WithPattern(cfdSecret))
			return err
		}},
		{"Validate/no sample", func(f *customFieldDefinitionsFacade) error {
			_, err := f.Validate(ctx, cfdOrgID, models.NewValidateCustomFieldRuleInput(holder, models.CustomFieldTypeString, nil))
			return err
		}},
		{"ListRevisions/empty org", func(f *customFieldDefinitionsFacade) error {
			_, err := f.ListRevisions(ctx, "", cfdDefID, models.CustomFieldDefinitionRevisionsListOpts{})
			return err
		}},
		{"ListRevisions/empty id", func(f *customFieldDefinitionsFacade) error {
			_, err := f.ListRevisions(ctx, cfdOrgID, "", models.CustomFieldDefinitionRevisionsListOpts{})
			return err
		}},
		{"ListRevisions/limit above the maximum", func(f *customFieldDefinitionsFacade) error {
			_, err := f.ListRevisions(ctx, cfdOrgID, cfdDefID, models.CustomFieldDefinitionRevisionsListOpts{Limit: 101})
			return err
		}},
		{"Pages/refused on the first step", func(f *customFieldDefinitionsFacade) error {
			for _, err := range f.Pages(ctx, cfdOrgID, models.CustomFieldDefinitionsListOpts{}) {
				return err
			}

			return nil
		}},
		{"RevisionPages/refused on the first step", func(f *customFieldDefinitionsFacade) error {
			for _, err := range f.RevisionPages(ctx, cfdOrgID, "", models.CustomFieldDefinitionRevisionsListOpts{}) {
				return err
			}

			return nil
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, `{}`)

			err := tt.call(newTestCustomFieldDefinitionsFacade(t, srv))
			require.Error(t, err)
			assert.NotContains(t, err.Error(), cfdSecret, "a refusal never echoes a label, pattern, option or sample")
			assert.Empty(t, rec.all(), "a refused call sends no request")
		})
	}
}

// TestCustomFieldDefinitionsFacade_ServerErrors pins that the codes of the
// definition routes reach the caller intact, with the status and category, and
// that nothing the caller sent comes back in the message. The codes are literal
// fixtures: naming them is not part of this layer.
func TestCustomFieldDefinitionsFacade_ServerErrors(t *testing.T) {
	ctx := context.Background()

	calls := map[string]func(f *customFieldDefinitionsFacade) error{
		"Create": func(f *customFieldDefinitionsFacade) error {
			_, err := f.Create(ctx, cfdOrgID, cfdCreateInput().WithPattern(cfdSecret))
			return err
		},
		"Update": func(f *customFieldDefinitionsFacade) error {
			_, err := f.Update(ctx, cfdOrgID, cfdDefID, cfdUpdateInput().WithLabel(cfdSecret))
			return err
		},
		"Validate": func(f *customFieldDefinitionsFacade) error {
			_, err := f.Validate(ctx, cfdOrgID, cfdValidateInput().WithSample(json.RawMessage(`"`+cfdSecret+`"`)))
			return err
		},
		"Get": func(f *customFieldDefinitionsFacade) error {
			_, err := f.Get(ctx, cfdOrgID, cfdDefID)
			return err
		},
		"List": func(f *customFieldDefinitionsFacade) error {
			_, err := f.List(ctx, cfdOrgID, models.CustomFieldDefinitionsListOpts{Entity: models.CustomFieldEntityHolder})
			return err
		},
		"ListRevisions": func(f *customFieldDefinitionsFacade) error {
			_, err := f.ListRevisions(ctx, cfdOrgID, cfdDefID, models.CustomFieldDefinitionRevisionsListOpts{})
			return err
		},
	}

	tests := []struct {
		op       string
		status   int
		code     string
		title    string
		category sdkerrors.ErrorCategory
	}{
		{"Create", http.StatusBadRequest, "0009", "Missing Fields in Request", sdkerrors.CategoryValidation},
		{"Create", http.StatusBadRequest, "0053", "Unexpected Fields in the Request", sdkerrors.CategoryValidation},
		{"Create", http.StatusBadRequest, "0094", "Invalid Request Body", sdkerrors.CategoryValidation},
		{"Create", http.StatusForbidden, "0043", "Forbidden", sdkerrors.CategoryAuthorization},
		{"Create", http.StatusConflict, "0622", "Custom Field Key Already Registered", sdkerrors.CategoryConflict},
		{"Create", http.StatusConflict, "0626", "Custom Field Catalog Revision Obsolete", sdkerrors.CategoryConflict},
		{"Create", http.StatusUnprocessableEntity, "0620", "Custom Field Key Invalid", sdkerrors.CategoryUnprocessable},
		{"Create", http.StatusUnprocessableEntity, "0621", "Custom Field Key Reserved", sdkerrors.CategoryUnprocessable},
		{"Create", http.StatusUnprocessableEntity, "0624", "Custom Field Owner Not Assignable", sdkerrors.CategoryUnprocessable},
		{"Create", http.StatusUnprocessableEntity, "0630", "Custom Field Type Invalid", sdkerrors.CategoryUnprocessable},
		{"Create", http.StatusUnprocessableEntity, "0631", "Custom Field Pattern Invalid", sdkerrors.CategoryUnprocessable},
		{"Create", http.StatusUnprocessableEntity, "0632", "Custom Field Options Invalid", sdkerrors.CategoryUnprocessable},
		{"Create", http.StatusUnprocessableEntity, "0634", "Custom Field Required Limit Exceeded", sdkerrors.CategoryUnprocessable},
		{"Create", http.StatusInternalServerError, "0638", "Custom Fields Unavailable", sdkerrors.CategoryInternal},
		{"Update", http.StatusBadRequest, "0009", "Missing Fields in Request", sdkerrors.CategoryValidation},
		{"Update", http.StatusBadRequest, "0094", "Invalid Request Body", sdkerrors.CategoryValidation},
		{"Update", http.StatusForbidden, "0043", "Forbidden", sdkerrors.CategoryAuthorization},
		{"Update", http.StatusNotFound, "0007", "Entity Not Found", sdkerrors.CategoryNotFound},
		{"Update", http.StatusConflict, "0625", "Custom Field Definition Version Obsolete", sdkerrors.CategoryConflict},
		{"Update", http.StatusConflict, "0626", "Custom Field Catalog Revision Obsolete", sdkerrors.CategoryConflict},
		{"Update", http.StatusConflict, "0627", "Custom Field Sensitivity Locked", sdkerrors.CategoryConflict},
		{"Update", http.StatusConflict, "0628", "Custom Field Rule Incompatible", sdkerrors.CategoryConflict},
		{"Update", http.StatusConflict, "0637", "Custom Field Write Conflict", sdkerrors.CategoryConflict},
		{"Update", http.StatusUnprocessableEntity, "0623", "Custom Field Identity Immutable", sdkerrors.CategoryUnprocessable},
		{"Update", http.StatusUnprocessableEntity, "0631", "Custom Field Pattern Invalid", sdkerrors.CategoryUnprocessable},
		{"Update", http.StatusUnprocessableEntity, "0632", "Custom Field Options Invalid", sdkerrors.CategoryUnprocessable},
		{"Update", http.StatusUnprocessableEntity, "0633", "Custom Field Write State Invalid", sdkerrors.CategoryUnprocessable},
		{"Update", http.StatusUnprocessableEntity, "0634", "Custom Field Required Limit Exceeded", sdkerrors.CategoryUnprocessable},
		{"Update", http.StatusInternalServerError, "0629", "Custom Field Rule Verification Failed", sdkerrors.CategoryInternal},
		{"Update", http.StatusInternalServerError, "0638", "Custom Fields Unavailable", sdkerrors.CategoryInternal},
		{"Validate", http.StatusBadRequest, "0094", "Invalid Request Body", sdkerrors.CategoryValidation},
		{"Validate", http.StatusForbidden, "0043", "Forbidden", sdkerrors.CategoryAuthorization},
		{"Validate", http.StatusUnprocessableEntity, "0630", "Custom Field Type Invalid", sdkerrors.CategoryUnprocessable},
		{"Validate", http.StatusUnprocessableEntity, "0631", "Custom Field Pattern Invalid", sdkerrors.CategoryUnprocessable},
		{"Validate", http.StatusUnprocessableEntity, "0632", "Custom Field Options Invalid", sdkerrors.CategoryUnprocessable},
		{"Validate", http.StatusInternalServerError, "0638", "Custom Fields Unavailable", sdkerrors.CategoryInternal},
		{"Get", http.StatusNotFound, "0007", "Entity Not Found", sdkerrors.CategoryNotFound},
		{"Get", http.StatusForbidden, "0043", "Forbidden", sdkerrors.CategoryAuthorization},
		{"Get", http.StatusInternalServerError, "0638", "Custom Fields Unavailable", sdkerrors.CategoryInternal},
		{"List", http.StatusBadRequest, "0082", "Invalid Query Parameter", sdkerrors.CategoryValidation},
		{"List", http.StatusBadRequest, "0080", "Invalid Pagination Limit", sdkerrors.CategoryValidation},
		{"List", http.StatusInternalServerError, "0638", "Custom Fields Unavailable", sdkerrors.CategoryInternal},
		{"ListRevisions", http.StatusNotFound, "0007", "Entity Not Found", sdkerrors.CategoryNotFound},
		{"ListRevisions", http.StatusBadRequest, "0082", "Invalid Query Parameter", sdkerrors.CategoryValidation},
	}

	for _, tt := range tests {
		t.Run(tt.op+"/"+tt.code, func(t *testing.T) {
			rec, srv := newAPServer(t, tt.status, cfdError(tt.status, tt.code, tt.title, "The request was refused. Please review it and try again."))

			err := calls[tt.op](newTestCustomFieldDefinitionsFacade(t, srv))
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
}

// TestCustomFieldDefinitionsFacade_WritesGoOutOnce pins the retry and
// idempotency rule of the three writes: none is resent after a 5xx, Create
// follows the create rule for the key, Update and Validate never send one.
func TestCustomFieldDefinitionsFacade_WritesGoOutOnce(t *testing.T) {
	ctx := context.Background()

	t.Run("Create follows the create rule and is sent once", assertCreateSentOnce)

	configs := []struct {
		name string
		ctx  context.Context //nolint:containedctx // table-driven test
		gate bool
	}{
		{"default", ctx, false},
		{"idempotency option on", ctx, true},
		{"context key", sdkctx.WithIdempotencyTTL(sdkctx.WithIdempotencyKey(ctx, "caller-key-1"), 600), true},
	}

	writes := map[string]func(ctx context.Context, v2 V2Services) error{
		"Update": func(ctx context.Context, v2 V2Services) error {
			_, err := v2.CustomFieldDefinitions.Update(ctx, cfdOrgID, cfdDefID, cfdUpdateInput())
			return err
		},
		"Validate": func(ctx context.Context, v2 V2Services) error {
			_, err := v2.CustomFieldDefinitions.Validate(ctx, cfdOrgID, cfdValidateInput())
			return err
		},
	}

	for name, call := range writes {
		for _, cfg := range configs {
			for _, status := range []int{http.StatusServiceUnavailable, http.StatusInternalServerError} {
				t.Run(name+"/"+cfg.name+"/"+strconv.Itoa(status), func(t *testing.T) {
					assertKeylessOnce(cfg.ctx, t, name, cfg.gate, status, call)
				})
			}
		}
	}
}

// assertKeylessOnce pins that a write is sent once, with no X-Idempotency or
// X-TTL, whatever the context and the idempotency option say.
func assertKeylessOnce(ctx context.Context, t *testing.T, name string, gate bool, status int, call func(ctx context.Context, v2 V2Services) error) {
	t.Helper()

	rec, srv := newAPServer(t, status, `{"code":"0046","title":"Server Error","status":`+strconv.Itoa(status)+`}`)

	err := call(ctx, retryingV2Services(t, srv, gate))
	require.Error(t, err)
	assert.Equal(t, status, sdkerrors.GetStatusCode(err))

	req := rec.only(t)
	assert.Empty(t, req.header.Values("X-Idempotency"), "%s never sends X-Idempotency", name)
	assert.Empty(t, req.header.Values("X-TTL"))
}

// assertCreateSentOnce pins that Create follows the create rule for the key and
// is not resent after a 5xx.
func assertCreateSentOnce(t *testing.T) {
	t.Helper()

	for _, cfg := range keyOnceConfigs() {
		for _, status := range []int{http.StatusServiceUnavailable, http.StatusInternalServerError} {
			t.Run(cfg.name+"/"+strconv.Itoa(status), func(t *testing.T) {
				assertKeyOnce(t, cfg, status, func(ctx context.Context, v2 V2Services) error {
					_, err := v2.CustomFieldDefinitions.Create(ctx, cfdOrgID, cfdCreateInput())
					return err
				})
			})
		}
	}
}
