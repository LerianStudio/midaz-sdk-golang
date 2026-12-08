// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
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
