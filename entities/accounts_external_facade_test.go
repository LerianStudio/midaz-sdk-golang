// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
)

const accountsExternalAlias = "@pi_12345678"

func newExternalAccountInput() *models.CreateAccountInput {
	return models.NewCreateAccountInput("Conta PI", "BRL", "external").
		WithAlias(accountsExternalAlias)
}

// externalCreateServer answers 201 and records the path and body it received.
func externalCreateServer(t *testing.T, gotPath *string, gotBody *map[string]any) *httptest.Server {
	t.Helper()

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*gotPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"` + accountsAcctID + `","type":"external","alias":"` + accountsExternalAlias + `"}`))
	}))
}

func assertExternalCreate(t *testing.T, wantPath, gotPath string, gotBody map[string]any, account *models.Account) {
	t.Helper()

	if gotPath != wantPath {
		t.Fatalf("path = %q, want %q", gotPath, wantPath)
	}

	if got := gotBody["type"]; got != "external" {
		t.Fatalf("body type = %v, want %q", got, "external")
	}

	if got := gotBody["alias"]; got != accountsExternalAlias {
		t.Fatalf("body alias = %v, want %q", got, accountsExternalAlias)
	}

	if account.Type != "external" {
		t.Fatalf("decoded type = %q, want %q", account.Type, "external")
	}
}

// TestAccountsV2Facade_CreateSendsAnExternalAccount proves the v2 create puts
// an external account with its own alias on the wire instead of refusing it.
func TestAccountsV2Facade_CreateSendsAnExternalAccount(t *testing.T) {
	var gotPath string

	var gotBody map[string]any

	srv := externalCreateServer(t, &gotPath, &gotBody)
	defer srv.Close()

	account, err := newAccountsV2Facade(newTestLedgerClient(t, srv), true).
		Create(context.Background(), accountsOrgID, accountsLedgerID, newExternalAccountInput())
	if err != nil {
		t.Fatalf("V2 Create: %v", err)
	}

	assertExternalCreate(t, "/v2/organizations/"+accountsOrgID+"/ledgers/"+accountsLedgerID+"/accounts", gotPath, gotBody, account)
}

// TestAccountsFacade_CreateSendsAnExternalAccountOnV1 proves the same on /v1.
func TestAccountsFacade_CreateSendsAnExternalAccountOnV1(t *testing.T) {
	var gotPath string

	var gotBody map[string]any

	srv := externalCreateServer(t, &gotPath, &gotBody)
	defer srv.Close()

	account, err := newTestAccountsFacade(t, srv).
		Create(context.Background(), accountsOrgID, accountsLedgerID, newExternalAccountInput())
	if err != nil {
		t.Fatalf("v1 Create: %v", err)
	}

	assertExternalCreate(t, "/v1/organizations/"+accountsOrgID+"/ledgers/"+accountsLedgerID+"/accounts", gotPath, gotBody, account)
}

// externalMissingAliasServer answers the way Midaz answers an external create
// without an alias (400, code 0009) and records the body it received.
func externalMissingAliasServer(t *testing.T, gotBody *map[string]any) *httptest.Server {
	t.Helper()

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, gotBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":"0009","title":"Missing Fields in Request","message":"Your request is missing one or more required fields: alias."}`))
	}))
}

// TestAccountsFacades_ExternalWithoutAliasIsLeftToTheServer proves the SDK
// sends an external create without an alias and hands the server's refusal
// (400, code 0009) back with a nil account, on /v1 and /v2.
func TestAccountsFacades_ExternalWithoutAliasIsLeftToTheServer(t *testing.T) {
	create := map[string]func(*httptest.Server) (*models.Account, error){
		"v1": func(srv *httptest.Server) (*models.Account, error) {
			return newTestAccountsFacade(t, srv).Create(context.Background(), accountsOrgID, accountsLedgerID,
				models.NewCreateAccountInput("Conta PI", "BRL", "external"))
		},
		"v2": func(srv *httptest.Server) (*models.Account, error) {
			return newAccountsV2Facade(newTestLedgerClient(t, srv), true).Create(context.Background(), accountsOrgID, accountsLedgerID,
				models.NewCreateAccountInput("Conta PI", "BRL", "external"))
		},
	}

	for name, run := range create {
		t.Run(name, func(t *testing.T) {
			var gotBody map[string]any

			srv := externalMissingAliasServer(t, &gotBody)
			defer srv.Close()

			account, err := run(srv)
			assertExternalMissingAliasRefusal(t, gotBody, account, err)
		})
	}
}

// assertExternalMissingAliasRefusal checks that the create reached the server
// without an alias and that the server's 400/0009 came back with no account.
func assertExternalMissingAliasRefusal(t *testing.T, gotBody map[string]any, account *models.Account, err error) {
	t.Helper()

	if err == nil {
		t.Fatal("Create returned no error, want the server's 400")
	}

	if account != nil {
		t.Fatalf("account = %+v, want nil", account)
	}

	if gotBody["type"] != "external" {
		t.Fatalf("body type = %v, want %q (the request must reach the server)", gotBody["type"], "external")
	}

	if _, ok := gotBody["alias"]; ok {
		t.Fatalf("body alias = %v, want no alias field", gotBody["alias"])
	}

	var sdkErr *sdkerrors.Error
	if !errors.As(err, &sdkErr) {
		t.Fatalf("error type = %T, want *errors.Error", err)
	}

	if got := sdkerrors.GetStatusCode(err); got != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", got, http.StatusBadRequest)
	}

	if sdkErr.APICode != "0009" {
		t.Fatalf("API code = %q, want %q", sdkErr.APICode, "0009")
	}
}
