// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

// Identifiers and routes of the custom field value exchanges below.
const (
	cfvHolderID     = "01a21dd0-0010-7000-8000-000000000010"
	cfvInstrumentID = "01a21dd0-0011-7000-8000-000000000011"
	cfvKey          = "rg"

	cfvHolderURL            = "/v2/organizations/" + cfdOrgID + "/holders/" + cfvHolderID + "/custom-fields/" + cfvKey
	cfvHolderHistoryURL     = cfvHolderURL + "/history"
	cfvInstrumentURL        = "/v2/organizations/" + cfdOrgID + "/holders/" + cfvHolderID + "/instruments/" + cfvInstrumentID + "/custom-fields/" + cfvKey
	cfvInstrumentHistoryURL = cfvInstrumentURL + "/history"

	// The two numbers a float64 cannot carry: 2^53+1 and a 29-digit decimal.
	cfvBigInt     = "9007199254740993"
	cfvBigDecimal = "12345678901234567890.123456789"
)

// Bodies of the value routes, in the compact form of the Midaz DTOs.
const (
	cfvAbsent = `{"state":"absent"}`

	// A page of changes, oldest first: the first assignment has no before, the
	// removal has no after.
	cfvChangesPage1 = `{"items":[` +
		`{"id":"01a21dd0-0020-7000-8000-000000000020","operation":"assign","definitionVersion":1,"actor":{"kind":"person","id":"01a21dd0-0003-7000-8000-000000000003"},"at":"2026-12-21T10:00:00Z","after":` + cfvBigInt + `},` +
		`{"id":"01a21dd0-0021-7000-8000-000000000021","operation":"assign","definitionVersion":2,"actor":{"kind":"application","id":"01a21dd0-0002-7000-8000-000000000002"},"at":"2026-12-21T11:00:00Z","before":` + cfvBigInt + `,"after":` + cfvBigDecimal + `}` +
		`],"limit":2,"next_cursor":"h2"}`
	cfvChangesPage2 = `{"items":[` +
		`{"id":"01a21dd0-0022-7000-8000-000000000022","operation":"assign","definitionVersion":2,"actor":{"kind":"person","id":"01a21dd0-0003-7000-8000-000000000003"},"at":"2026-12-21T12:00:00Z","before":` + cfvBigDecimal + `,"after":false},` +
		`{"id":"01a21dd0-0023-7000-8000-000000000023","operation":"remove","definitionVersion":3,"actor":{"kind":"person","id":"01a21dd0-0003-7000-8000-000000000003"},"at":"2026-12-21T13:00:00Z","before":""}` +
		`],"limit":2}`
)

// cfvTarget is one of the two records a value is read from: the same four
// operations on two facades that spell them differently. Each closure builds
// the facade over srv and calls the method under test with the identifiers of
// the target and the key it is given.
type cfvTarget struct {
	name      string
	valuePath string
	histPath  string
	get       func(t *testing.T, srv *httptest.Server, key string) (*models.CustomFieldValue, error)
	list      func(t *testing.T, srv *httptest.Server, key string, opts models.CustomFieldValueChangesListOpts) (*models.ListResponse[models.CustomFieldValueChange], error)
	pages     func(t *testing.T, srv *httptest.Server, opts models.CustomFieldValueChangesListOpts) iter.Seq2[*models.ListResponse[models.CustomFieldValueChange], error]
	all       func(t *testing.T, srv *httptest.Server, opts models.CustomFieldValueChangesListOpts) iter.Seq2[models.CustomFieldValueChange, error]
}

func cfvTargets() []cfvTarget {
	ctx := context.Background()

	return []cfvTarget{
		{
			name: "Holders", valuePath: cfvHolderURL, histPath: cfvHolderHistoryURL,
			get: func(t *testing.T, srv *httptest.Server, key string) (*models.CustomFieldValue, error) {
				t.Helper()

				return newTestHoldersFacade(t, srv).GetCustomFieldValue(ctx, cfdOrgID, cfvHolderID, key)
			},
			list: func(t *testing.T, srv *httptest.Server, key string, opts models.CustomFieldValueChangesListOpts) (*models.ListResponse[models.CustomFieldValueChange], error) {
				t.Helper()

				return newTestHoldersFacade(t, srv).ListCustomFieldValueChanges(ctx, cfdOrgID, cfvHolderID, key, opts)
			},
			pages: func(t *testing.T, srv *httptest.Server, opts models.CustomFieldValueChangesListOpts) iter.Seq2[*models.ListResponse[models.CustomFieldValueChange], error] {
				t.Helper()

				return newTestHoldersFacade(t, srv).CustomFieldValueChangePages(ctx, cfdOrgID, cfvHolderID, cfvKey, opts)
			},
			all: func(t *testing.T, srv *httptest.Server, opts models.CustomFieldValueChangesListOpts) iter.Seq2[models.CustomFieldValueChange, error] {
				t.Helper()

				return newTestHoldersFacade(t, srv).AllCustomFieldValueChanges(ctx, cfdOrgID, cfvHolderID, cfvKey, opts)
			},
		},
		{
			name: "Instruments", valuePath: cfvInstrumentURL, histPath: cfvInstrumentHistoryURL,
			get: func(t *testing.T, srv *httptest.Server, key string) (*models.CustomFieldValue, error) {
				t.Helper()

				return newTestInstrumentsFacade(t, srv).GetCustomFieldValue(ctx, cfdOrgID, cfvHolderID, cfvInstrumentID, key)
			},
			list: func(t *testing.T, srv *httptest.Server, key string, opts models.CustomFieldValueChangesListOpts) (*models.ListResponse[models.CustomFieldValueChange], error) {
				t.Helper()

				return newTestInstrumentsFacade(t, srv).ListCustomFieldValueChanges(ctx, cfdOrgID, cfvHolderID, cfvInstrumentID, key, opts)
			},
			pages: func(t *testing.T, srv *httptest.Server, opts models.CustomFieldValueChangesListOpts) iter.Seq2[*models.ListResponse[models.CustomFieldValueChange], error] {
				t.Helper()

				return newTestInstrumentsFacade(t, srv).ListCustomFieldValueChangesPages(ctx, cfdOrgID, cfvHolderID, cfvInstrumentID, cfvKey, opts)
			},
			all: func(t *testing.T, srv *httptest.Server, opts models.CustomFieldValueChangesListOpts) iter.Seq2[models.CustomFieldValueChange, error] {
				t.Helper()

				return newTestInstrumentsFacade(t, srv).ListCustomFieldValueChangesAll(ctx, cfdOrgID, cfvHolderID, cfvInstrumentID, cfvKey, opts)
			},
		},
	}
}

// assertReadOnlyRequest pins what a read of the value routes puts on the wire:
// a GET at path with exactly the query, no body and no X-Idempotency.
func assertReadOnlyRequest(t *testing.T, req apRequest, path string, query url.Values) {
	t.Helper()

	assert.Equal(t, http.MethodGet, req.method)
	assert.Equal(t, path, req.path)

	if query == nil {
		query = url.Values{}
	}

	assert.Equal(t, query, req.query)
	assert.Empty(t, req.body)
	assert.Empty(t, req.header.Values("X-Idempotency"), "a read never sends X-Idempotency")
	assert.Empty(t, req.header.Values("X-TTL"))
}

// TestCustomFieldValueReads_Get pins the wire of the per-key read and the
// decode of every shape of answer: a present value keeps its type, the exact
// number and the zero values; absent is a successful answer.
func TestCustomFieldValueReads_Get(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		wantState   string
		wantValue   any
		wantPresent bool
	}{
		{"present/integer above 2^53", `{"state":"present","value":` + cfvBigInt + `}`, models.CustomFieldValueStatePresent, json.Number(cfvBigInt), true},
		{"present/decimal beyond float64", `{"state":"present","value":` + cfvBigDecimal + `}`, models.CustomFieldValueStatePresent, json.Number(cfvBigDecimal), true},
		{"present/zero", `{"state":"present","value":0}`, models.CustomFieldValueStatePresent, json.Number("0"), true},
		{"present/false", `{"state":"present","value":false}`, models.CustomFieldValueStatePresent, false, true},
		{"present/true", `{"state":"present","value":true}`, models.CustomFieldValueStatePresent, true, true},
		{"present/empty string", `{"state":"present","value":""}`, models.CustomFieldValueStatePresent, "", true},
		{"present/leading zeros", `{"state":"present","value":"01234"}`, models.CustomFieldValueStatePresent, "01234", true},
		{"present/scientific notation", `{"state":"present","value":1.5E+3}`, models.CustomFieldValueStatePresent, json.Number("1.5E+3"), true},
		{"absent", cfvAbsent, models.CustomFieldValueStateAbsent, nil, false},
	}

	for _, target := range cfvTargets() {
		for _, tt := range tests {
			t.Run(target.name+"/"+tt.name, func(t *testing.T) {
				rec, srv := newAPServer(t, http.StatusOK, tt.body)

				got, err := target.get(t, srv, cfvKey)
				require.NoError(t, err, "absent is a 200 answer, not an error")
				require.NotNil(t, got)

				assert.Equal(t, tt.wantState, got.State)
				assert.Equal(t, tt.wantPresent, got.IsPresent())
				assert.Equal(t, tt.wantValue, got.Value)

				assertReadOnlyRequest(t, rec.only(t), target.valuePath, nil)
			})
		}
	}
}

// TestCustomFieldValueReads_List pins the wire of the history read and the
// decode of a page: the exact numbers in before and after, and the members that
// are absent on the first assignment and on the removal.
func TestCustomFieldValueReads_List(t *testing.T) {
	for _, target := range cfvTargets() {
		t.Run(target.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, cfvChangesPage1)

			got, err := target.list(t, srv, cfvKey, models.CustomFieldValueChangesListOpts{Limit: 2, Cursor: "abc"})
			require.NoError(t, err)
			require.Len(t, got.Items, 2)
			assert.Equal(t, "h2", got.Pagination.NextCursor)

			first, second := got.Items[0], got.Items[1]

			assert.Equal(t, models.CustomFieldValueOperationAssign, first.Operation)
			assert.Equal(t, uint64(1), first.DefinitionVersion)
			assert.Equal(t, models.CustomFieldDefinitionParty{Kind: "person", ID: "01a21dd0-0003-7000-8000-000000000003"}, first.Actor)
			assert.Nil(t, first.Before, "the first assignment has no before")
			assert.Equal(t, json.Number(cfvBigInt), first.After)

			assert.Equal(t, uint64(2), second.DefinitionVersion)
			assert.Equal(t, json.Number(cfvBigInt), second.Before)
			assert.Equal(t, json.Number(cfvBigDecimal), second.After)

			assertReadOnlyRequest(t, rec.only(t), target.histPath, url.Values{"limit": {"2"}, "cursor": {"abc"}})
		})

		t.Run(target.name+"/no options sends no query", func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, cfvChangesPage2)

			got, err := target.list(t, srv, cfvKey, models.CustomFieldValueChangesListOpts{})
			require.NoError(t, err)
			require.Len(t, got.Items, 2)

			assert.Equal(t, false, got.Items[0].After, "false is a value")
			assert.Equal(t, json.Number(cfvBigDecimal), got.Items[0].Before)

			removal := got.Items[1]

			assert.Equal(t, models.CustomFieldValueOperationRemove, removal.Operation)
			assert.IsType(t, "", removal.Before, "an empty string is a value")
			assert.Empty(t, removal.Before, "an empty string is a value")
			assert.Nil(t, removal.After, "a removal has no after")

			assertReadOnlyRequest(t, rec.only(t), target.histPath, nil)
		})
	}
}

// TestCustomFieldValueReads_Iterators follows next_cursor over two pages and
// checks the cursor travels as the query string and the opts are not mutated.
func TestCustomFieldValueReads_Iterators(t *testing.T) {
	for _, target := range cfvTargets() {
		t.Run(target.name, func(t *testing.T) {
			respond := func(r *http.Request) (int, string) {
				if r.URL.Query().Get("cursor") == "h2" {
					return http.StatusOK, cfvChangesPage2
				}

				return http.StatusOK, cfvChangesPage1
			}
			opts := models.CustomFieldValueChangesListOpts{Limit: 2}

			rec, srv := newAPServerFunc(t, respond)

			var pages int

			for page, err := range target.pages(t, srv, opts) {
				require.NoError(t, err)
				require.Len(t, page.Items, 2)

				pages++
			}

			assert.Equal(t, 2, pages)

			reqs := rec.all()
			require.Len(t, reqs, 2)
			assertReadOnlyRequest(t, reqs[0], target.histPath, url.Values{"limit": {"2"}})
			assertReadOnlyRequest(t, reqs[1], target.histPath, url.Values{"limit": {"2"}, "cursor": {"h2"}})

			rec, srv = newAPServerFunc(t, respond)

			var operations []string

			for change, err := range target.all(t, srv, opts) {
				require.NoError(t, err)

				operations = append(operations, change.Operation)
			}

			assert.Equal(t, []string{"assign", "assign", "assign", "remove"}, operations, "oldest first, as served")
			assert.Len(t, rec.all(), 2)
			assert.Equal(t, models.CustomFieldValueChangesListOpts{Limit: 2}, opts, "the caller's opts are never mutated")
		})
	}
}

// TestCustomFieldValueReads_EmptyPages pins that a null or empty items array is
// an empty page on the listing and on both iterators, not an error.
func TestCustomFieldValueReads_EmptyPages(t *testing.T) {
	for _, target := range cfvTargets() {
		for _, body := range []string{`{"items":null,"limit":10}`, `{"items":[],"limit":10}`} {
			t.Run(target.name+"/"+body, func(t *testing.T) {
				_, srv := newAPServer(t, http.StatusOK, body)

				page, err := target.list(t, srv, cfvKey, models.CustomFieldValueChangesListOpts{})
				require.NoError(t, err)
				require.NotNil(t, page)
				assert.Empty(t, page.Items)

				var count int

				for _, err := range target.all(t, srv, models.CustomFieldValueChangesListOpts{}) {
					require.NoError(t, err)

					count++
				}

				for _, err := range target.pages(t, srv, models.CustomFieldValueChangesListOpts{}) {
					require.NoError(t, err)

					count++
				}

				assert.Equal(t, 1, count, "the page iterator yields the one empty page, the item iterator nothing")
			})
		}
	}
}

// TestCustomFieldValueReads_RefusesLocally pins that an empty identifier or key
// and a limit outside 1 to 100 are refused before any request.
func TestCustomFieldValueReads_RefusesLocally(t *testing.T) {
	ctx := context.Background()
	tooMany := models.CustomFieldValueChangesListOpts{Limit: 101}
	none := models.CustomFieldValueChangesListOpts{}

	tests := []struct {
		name string
		call func(t *testing.T, srv *httptest.Server) error
	}{
		{"Holders.Get/empty org", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestHoldersFacade(t, srv).GetCustomFieldValue(ctx, "", cfvHolderID, cfvKey)
			return err
		}},
		{"Holders.Get/empty holder", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestHoldersFacade(t, srv).GetCustomFieldValue(ctx, cfdOrgID, "", cfvKey)
			return err
		}},
		{"Holders.Get/empty key", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestHoldersFacade(t, srv).GetCustomFieldValue(ctx, cfdOrgID, cfvHolderID, "")
			return err
		}},
		{"Holders.List/empty org", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestHoldersFacade(t, srv).ListCustomFieldValueChanges(ctx, "", cfvHolderID, cfvKey, none)
			return err
		}},
		{"Holders.List/empty holder", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestHoldersFacade(t, srv).ListCustomFieldValueChanges(ctx, cfdOrgID, "", cfvKey, none)
			return err
		}},
		{"Holders.List/empty key", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestHoldersFacade(t, srv).ListCustomFieldValueChanges(ctx, cfdOrgID, cfvHolderID, "", none)
			return err
		}},
		{"Holders.List/limit above the maximum", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestHoldersFacade(t, srv).ListCustomFieldValueChanges(ctx, cfdOrgID, cfvHolderID, cfvKey, tooMany)
			return err
		}},
		{"Holders.List/negative limit", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestHoldersFacade(t, srv).ListCustomFieldValueChanges(ctx, cfdOrgID, cfvHolderID, cfvKey, models.CustomFieldValueChangesListOpts{Limit: -1})
			return err
		}},
		{"Holders.Pages/refused on the first step", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			for _, err := range newTestHoldersFacade(t, srv).CustomFieldValueChangePages(ctx, cfdOrgID, cfvHolderID, "", none) {
				return err
			}

			return nil
		}},
		{"Holders.All/refused on the first step", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			for _, err := range newTestHoldersFacade(t, srv).AllCustomFieldValueChanges(ctx, cfdOrgID, cfvHolderID, cfvKey, tooMany) {
				return err
			}

			return nil
		}},
		{"Instruments.Get/empty org", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestInstrumentsFacade(t, srv).GetCustomFieldValue(ctx, "", cfvHolderID, cfvInstrumentID, cfvKey)
			return err
		}},
		{"Instruments.Get/empty holder", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestInstrumentsFacade(t, srv).GetCustomFieldValue(ctx, cfdOrgID, "", cfvInstrumentID, cfvKey)
			return err
		}},
		{"Instruments.Get/empty instrument", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestInstrumentsFacade(t, srv).GetCustomFieldValue(ctx, cfdOrgID, cfvHolderID, "", cfvKey)
			return err
		}},
		{"Instruments.Get/empty key", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestInstrumentsFacade(t, srv).GetCustomFieldValue(ctx, cfdOrgID, cfvHolderID, cfvInstrumentID, "")
			return err
		}},
		{"Instruments.List/empty org", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestInstrumentsFacade(t, srv).ListCustomFieldValueChanges(ctx, "", cfvHolderID, cfvInstrumentID, cfvKey, none)
			return err
		}},
		{"Instruments.List/empty holder", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestInstrumentsFacade(t, srv).ListCustomFieldValueChanges(ctx, cfdOrgID, "", cfvInstrumentID, cfvKey, none)
			return err
		}},
		{"Instruments.List/empty instrument", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestInstrumentsFacade(t, srv).ListCustomFieldValueChanges(ctx, cfdOrgID, cfvHolderID, "", cfvKey, none)
			return err
		}},
		{"Instruments.List/empty key", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestInstrumentsFacade(t, srv).ListCustomFieldValueChanges(ctx, cfdOrgID, cfvHolderID, cfvInstrumentID, "", none)
			return err
		}},
		{"Instruments.List/limit above the maximum", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			_, err := newTestInstrumentsFacade(t, srv).ListCustomFieldValueChanges(ctx, cfdOrgID, cfvHolderID, cfvInstrumentID, cfvKey, tooMany)
			return err
		}},
		{"Instruments.Pages/refused on the first step", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			for _, err := range newTestInstrumentsFacade(t, srv).ListCustomFieldValueChangesPages(ctx, cfdOrgID, cfvHolderID, "", cfvKey, none) {
				return err
			}

			return nil
		}},
		{"Instruments.All/refused on the first step", func(t *testing.T, srv *httptest.Server) error {
			t.Helper()

			for _, err := range newTestInstrumentsFacade(t, srv).ListCustomFieldValueChangesAll(ctx, cfdOrgID, cfvHolderID, cfvInstrumentID, cfvKey, tooMany) {
				return err
			}

			return nil
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, srv := newAPServer(t, http.StatusOK, cfvAbsent)

			require.Error(t, tt.call(t, srv))
			assert.Empty(t, rec.all(), "a refused call sends no request")
		})
	}
}

// TestCustomFieldValueReads_ServerErrors pins that the codes of the value routes
// reach the caller intact, with the status and category: 403/0043 for a field
// the caller may not read, 404/0007 for a key that is not declared or a record
// that does not exist, and the 400s of the pagination. The codes are literal
// fixtures: naming them is not part of this layer.
func TestCustomFieldValueReads_ServerErrors(t *testing.T) {
	tests := []struct {
		op       string
		status   int
		code     string
		title    string
		category sdkerrors.ErrorCategory
	}{
		{"get", http.StatusForbidden, "0043", "Forbidden", sdkerrors.CategoryAuthorization},
		{"get", http.StatusNotFound, "0007", "Entity Not Found", sdkerrors.CategoryNotFound},
		{"list", http.StatusForbidden, "0043", "Forbidden", sdkerrors.CategoryAuthorization},
		{"list", http.StatusNotFound, "0007", "Entity Not Found", sdkerrors.CategoryNotFound},
		{"list", http.StatusBadRequest, "0082", "Invalid Query Parameter", sdkerrors.CategoryValidation},
		{"list", http.StatusBadRequest, "0080", "Invalid Pagination Limit", sdkerrors.CategoryValidation},
	}

	for _, target := range cfvTargets() {
		for _, tt := range tests {
			t.Run(target.name+"/"+tt.op+"/"+tt.code, func(t *testing.T) {
				rec, srv := newAPServer(t, tt.status, cfdError(tt.status, tt.code, tt.title, "The request was refused. Please review it and try again."))

				var err error

				if tt.op == "get" {
					_, err = target.get(t, srv, cfvKey)
				} else {
					_, err = target.list(t, srv, cfvKey, models.CustomFieldValueChangesListOpts{})
				}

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
}
