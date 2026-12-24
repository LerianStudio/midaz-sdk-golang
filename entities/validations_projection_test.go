// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package entities

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LerianStudio/midaz-sdk-golang/v6/models"
	"github.com/shopspring/decimal"
)

const (
	evaluateBodyChecksLedger = `{"requestId":"eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee","amount":"79228162514264337593543950335.75",` +
		`"asset":"USD","transactionTimestamp":"2026-01-01T00:00:00Z",` +
		`"account":{"accountId":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","status":"ACTIVE","type":"deposit"},` +
		`"checks":["rules","limits"],"ledgerId":"1b1b1b1b-1b1b-4b1b-8b1b-1b1b1b1b1b1b","organizationId":"0a0a0a0a-0a0a-4a0a-8a0a-0a0a0a0a0a0a"}`
	evaluateBodyProjection = `{"requestId":"eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee",` +
		`"transaction":{"amount":"100.5","asset":"BRL","scheme":"PIX","timestamp":"2026-01-01T00:00:00Z","subType":"p2p"},` +
		`"operations":[{"direction":"source","account":{"id":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","type":"deposit",` +
		`"segment":{"segmentId":"11111111-2222-3333-4444-555555555555"}},"amount":"100.5"},` +
		`{"direction":"destination","account":{"alias":"@merchant"}}],` +
		`"unavailableFields":["transaction.description"],"checks":["rules"],"ledgerId":"1b1b1b1b-1b1b-4b1b-8b1b-1b1b1b1b1b1b"}`
)

// v47InconclusiveJSON is the Midaz 4.7.0 block of a verdict a rule could not reach.
func v47InconclusiveJSON() string {
	return `"conclusive":false,"inconclusiveRuleIds":["` + valMatchedID + `"],` +
		`"missingFields":["operations[0].account.segment"],"unavailableFields":["transaction.description"],` +
		`"instructionSource":"FALLBACK","organizationId":"` + v46OrgID + `","ledgerId":"` + v46LedgerID + `",` +
		`"policies":[{"policyId":"` + v46PolicyID + `","revision":4,"controls":[` +
		`{"control":"RULES","verdict":"NOT_EVALUATED","instruction":"ENFORCE","effect":"PROCEED","decidedBy":[]}]}]`
}

func projectionInput() *models.ValidateProjectionInput {
	amount := decimal.RequireFromString("100.5")
	subType := "p2p"

	return models.NewValidateProjectionInput(valRequestID,
		models.ValidationQueryTransaction{
			Amount: amount, Asset: "BRL", Scheme: "PIX", Timestamp: "2026-01-01T00:00:00Z", SubType: &subType,
		},
		models.ValidationQueryOperation{
			Direction: models.ValidationDirectionSource, Amount: &amount,
			Account: models.ValidationQueryAccount{
				ID: valAccountID, Type: "deposit", Segment: &models.SegmentContext{SegmentID: valSegmentID},
			},
		},
		models.ValidationQueryOperation{
			Direction: models.ValidationDirectionDestination, Account: models.ValidationQueryAccount{Alias: "@merchant"},
		},
	).WithChecks(models.ValidationCheckRules).WithLedgerID(v46LedgerID)
}

// TestValidationsFacade_EvaluateWireBodies pins the exact body of the Midaz 4.7.0
// draft options and of the full projection, and decodes the 4.7.0 response block.
func TestValidationsFacade_EvaluateWireBodies(t *testing.T) {
	cases := []struct {
		name string
		call func(*validationsFacade) (*models.ValidationResponse, error)
		want string
	}{
		{"draft checks and ledgerId", func(f *validationsFacade) (*models.ValidationResponse, error) {
			in := validInput().WithChecks(models.ValidationCheckRules, models.ValidationCheckLimits).WithLedgerID(v46LedgerID).
				WithOrganizationID(v46OrgID)
			return f.Evaluate(context.Background(), in)
		}, evaluateBodyChecksLedger},
		{"projection", func(f *validationsFacade) (*models.ValidationResponse, error) {
			in := projectionInput()
			in.UnavailableFields = []string{"transaction.description"}

			return f.EvaluateProjection(context.Background(), in)
		}, evaluateBodyProjection},
		{"projection for one organization", func(f *validationsFacade) (*models.ValidationResponse, error) {
			in := projectionInput().WithOrganizationID(v46OrgID)
			in.UnavailableFields = []string{"transaction.description"}

			return f.EvaluateProjection(context.Background(), in)
		}, strings.TrimSuffix(evaluateBodyProjection, "}") + `,"organizationId":"` + v46OrgID + `"}`},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			var method, path string
			var body []byte
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				method, path = r.Method, r.URL.Path
				body, _ = io.ReadAll(r.Body)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(withV47Block(validationResponseJSON("ALLOW"))))
			}))
			defer srv.Close()

			resp, err := tt.call(newTestValidationsFacade(t, srv))
			if err != nil {
				t.Fatal(err)
			}
			if method != http.MethodPost || path != "/v1/validations" {
				t.Fatalf("req = %s %s, want POST /v1/validations", method, path)
			}
			if !bytes.Equal(body, []byte(tt.want)) {
				t.Fatalf("request body:\n got %s\nwant %s", body, tt.want)
			}
			assertV47Response(t, resp)
		})
	}
}

func withV47Block(body string) string {
	return body[:len(body)-1] + "," + v47InconclusiveJSON() + "}"
}

func assertV47Response(t *testing.T, r *models.ValidationResponse) {
	t.Helper()

	if r.Conclusive == nil || *r.Conclusive {
		t.Fatalf("Conclusive = %v, want false", r.Conclusive)
	}
	if len(r.InconclusiveRuleIDs) != 1 || r.InconclusiveRuleIDs[0] != valMatchedID {
		t.Fatalf("InconclusiveRuleIDs = %v", r.InconclusiveRuleIDs)
	}
	if len(r.MissingFields) != 1 || r.MissingFields[0] != "operations[0].account.segment" {
		t.Fatalf("MissingFields = %v", r.MissingFields)
	}
	if len(r.UnavailableFields) != 1 || r.UnavailableFields[0] != "transaction.description" {
		t.Fatalf("UnavailableFields = %v", r.UnavailableFields)
	}
	if r.InstructionSource == nil || *r.InstructionSource != "FALLBACK" {
		t.Fatalf("InstructionSource = %v", r.InstructionSource)
	}
	if r.OrganizationID == nil || *r.OrganizationID != v46OrgID {
		t.Fatalf("OrganizationID = %v", r.OrganizationID)
	}
	if r.LedgerID == nil || *r.LedgerID != v46LedgerID {
		t.Fatalf("LedgerID = %v", r.LedgerID)
	}
	if len(r.Policies) != 1 || r.Policies[0].PolicyID != v46PolicyID || r.Policies[0].Controls[0].Verdict != "NOT_EVALUATED" {
		t.Fatalf("Policies = %+v", r.Policies)
	}
}

// TestValidationsFacade_EvaluateProjectionSendsEmptyMetadata pins that an empty
// metadata map reaches the Tracer as {}: an absent one is unknown to the rules.
func TestValidationsFacade_EvaluateProjectionSendsEmptyMetadata(t *testing.T) {
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(withV47Block(validationResponseJSON("ALLOW"))))
	}))
	defer srv.Close()

	in := projectionInput()
	in.Transaction.Metadata = map[string]any{}
	in.Operations[0].Account.Metadata = map[string]any{}

	if _, err := newTestValidationsFacade(t, srv).EvaluateProjection(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(body, []byte(`"metadata":{}`)); n != 2 {
		t.Fatalf("empty metadata sent %d times, want 2: %s", n, body)
	}
}

// TestValidationsFacade_EvaluateProjectionValidateBeforeWire pins that a projection
// missing a required field never reaches the server.
func TestValidationsFacade_EvaluateProjectionValidateBeforeWire(t *testing.T) {
	var hit bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hit = true
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	mutations := map[string]func(*models.ValidateProjectionInput){
		"empty requestId":    func(in *models.ValidateProjectionInput) { in.RequestID = " " },
		"blank organization": func(in *models.ValidateProjectionInput) { in.WithOrganizationID(" ") },
		"zero amount":        func(in *models.ValidateProjectionInput) { in.Transaction.Amount = decimal.Zero },
		"missing asset":      func(in *models.ValidateProjectionInput) { in.Transaction.Asset = "" },
		"missing scheme":     func(in *models.ValidateProjectionInput) { in.Transaction.Scheme = "" },
		"missing time":       func(in *models.ValidateProjectionInput) { in.Transaction.Timestamp = "" },
		"no operations":      func(in *models.ValidateProjectionInput) { in.Operations = nil },
	}

	for name, mutate := range mutations {
		in := projectionInput()
		mutate(in)

		if _, err := newTestValidationsFacade(t, srv).EvaluateProjection(context.Background(), in); err == nil {
			t.Fatalf("%s: want validation error before the wire", name)
		}
	}

	if hit {
		t.Fatal("validation failures must not contact the server")
	}
}
