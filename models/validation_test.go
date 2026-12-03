// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	sdkerrors "github.com/LerianStudio/midaz-sdk-golang/v6/pkg/errors"
	"github.com/shopspring/decimal"
)

// validationMoney is an 18-fractional-digit value a float64 cannot hold exactly.
const validationMoney = "100.333333333333333333"

func testAccount() AccountContext {
	return AccountContext{AccountID: "acct-1", Status: "ACTIVE", Type: "deposit"}
}

// TestValidateTransactionInput_MoneyIsQuotedString is the MONEY-PATH red: Amount
// is a shopspring/decimal.Decimal, and the request body must carry it as a quoted
// string (swaggertype:"string" on the server) with zero precision loss. A float64
// field would truncate to ~15-16 digits and emit an unquoted number.
func TestValidateTransactionInput_MoneyIsQuotedString(t *testing.T) {
	in := NewValidateTransactionInput("req-1", decimal.RequireFromString(validationMoney), "USD", "2026-01-01T00:00:00Z", testAccount())

	body, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal ValidateTransactionInput: %v", err)
	}
	if !strings.Contains(string(body), `"amount":"`+validationMoney+`"`) {
		t.Fatalf("body = %s, want amount quoted string %q with no loss", body, validationMoney)
	}
}

// TestLimitUsageDetail_MoneyTripleRoundTrip proves the money triple decodes into
// exact decimals and the outcome flags decode alongside.
func TestLimitUsageDetail_MoneyTripleRoundTrip(t *testing.T) {
	var d LimitUsageDetail
	if err := json.Unmarshal([]byte(`{"limitId":"L1","limitAmount":"`+validationMoney+`",`+
		`"currentUsage":"200.5","attemptedAmount":"0.000000001","exceeded":true,`+
		`"period":"DAILY","scope":"account"}`), &d); err != nil {
		t.Fatalf("unmarshal LimitUsageDetail: %v", err)
	}
	if d.LimitAmount.String() != validationMoney {
		t.Fatalf("LimitAmount = %s, want %s", d.LimitAmount, validationMoney)
	}
	if !d.CurrentUsage.Equal(decimal.RequireFromString("200.5")) || !d.AttemptedAmount.Equal(decimal.RequireFromString("0.000000001")) {
		t.Fatalf("triple lost precision: %+v", d)
	}
	if !d.Exceeded {
		t.Fatalf("Exceeded = false, want true")
	}
}

// TestValidateTransactionInput_Builders proves the fluent builders set every
// optional context and field, and that the optional contexts marshal under their
// wire keys while unset ones stay absent.
func TestValidateTransactionInput_Builders(t *testing.T) {
	in := NewValidateTransactionInput("req-1", decimal.NewFromInt(10), "USD", "2026-01-01T00:00:00Z", testAccount()).
		WithSegment(SegmentContext{SegmentID: "seg-1"}).
		WithPortfolio(PortfolioContext{PortfolioID: "pf-1"}).
		WithMerchant(MerchantContext{MerchantID: "m-1", Category: "5411", Country: "BR", Name: "Padaria"}).
		WithTransactionType("PIX").
		WithSubType("INSTANT").
		WithMetadata(map[string]any{"channel": "mobile"})

	if in.Segment == nil || in.Portfolio == nil || in.Merchant == nil ||
		in.TransactionType == nil || in.SubType == nil || in.Metadata == nil {
		t.Fatalf("builders left an optional field unset: %+v", in)
	}

	body, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	s := string(body)
	for _, key := range []string{`"segmentId":"seg-1"`, `"portfolioId":"pf-1"`, `"merchantId":"m-1"`, `"transactionType":"PIX"`, `"subType":"INSTANT"`, `"channel":"mobile"`} {
		if !strings.Contains(s, key) {
			t.Fatalf("body missing %s: %s", key, s)
		}
	}

	// A bare input omits the optional contexts entirely.
	bare, err := json.Marshal(NewValidateTransactionInput("req-2", decimal.NewFromInt(1), "USD", "2026-01-01T00:00:00Z", testAccount()))
	if err != nil {
		t.Fatalf("marshal bare: %v", err)
	}
	if strings.Contains(string(bare), "segment") || strings.Contains(string(bare), "merchant") {
		t.Fatalf("bare input leaked an unset optional context: %s", bare)
	}
}

// TestValidateTransactionInput_Validate covers the required-field preconditions:
// RequestID non-empty, Amount > 0, Asset exactly 3, timestamp non-empty,
// Account present.
func TestValidateTransactionInput_Validate(t *testing.T) {
	acct := testAccount()
	pos := decimal.NewFromInt(1)

	tests := []struct {
		name    string
		input   *ValidateTransactionInput
		wantErr bool
	}{
		{"valid", NewValidateTransactionInput("req-1", pos, "USD", "2026-01-01T00:00:00Z", acct), false},
		{"empty requestId", NewValidateTransactionInput("  ", pos, "USD", "2026-01-01T00:00:00Z", acct), true},
		{"zero amount", NewValidateTransactionInput("req-1", decimal.Zero, "USD", "2026-01-01T00:00:00Z", acct), true},
		{"negative amount", NewValidateTransactionInput("req-1", decimal.RequireFromString("-1"), "USD", "2026-01-01T00:00:00Z", acct), true},
		{"two-char asset", NewValidateTransactionInput("req-1", pos, "US", "2026-01-01T00:00:00Z", acct), true},
		{"empty timestamp", NewValidateTransactionInput("req-1", pos, "USD", "  ", acct), true},
		{"missing account", NewValidateTransactionInput("req-1", pos, "USD", "2026-01-01T00:00:00Z", AccountContext{}), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if (tt.input.Validate() != nil) != tt.wantErr {
				t.Fatalf("Validate() wantErr = %v", tt.wantErr)
			}
		})
	}

	if (&ValidateTransactionInput{}).Validate() == nil {
		t.Fatalf("zero-value input must be rejected")
	}
	var nilInput *ValidateTransactionInput
	if nilInput.Validate() == nil {
		t.Fatalf("nil input must be rejected")
	}
}

// TestValidationsListOpts_DatesMustBeRFC3339 pins the tracer contract: the
// validations-list server strict-parses start_date/end_date as RFC3339
// (midaz components/tracer/.../transaction_validation_handler.go:355,
// time.Parse(time.RFC3339, ...) with a 400 on failure), NOT the ledger plane's
// YYYY-MM-DD. So an RFC3339 range is accepted, a bare YYYY-MM-DD value is
// rejected before the wire (the SDK's ONLY previously-accepted format the server
// would 400), and an inverted RFC3339 range is rejected. Shared limit/sort
// checks still apply.
func TestValidationsListOpts_DatesMustBeRFC3339(t *testing.T) {
	tests := []struct {
		name    string
		opts    ValidationsListOpts
		wantErr bool
	}{
		{"empty is valid", ValidationsListOpts{}, false},
		{"RFC3339 range accepted", ValidationsListOpts{CursorListOpts: CursorListOpts{StartDate: "2026-01-01T00:00:00Z", EndDate: "2026-01-31T23:59:59Z"}}, false},
		{"RFC3339 start only accepted", ValidationsListOpts{CursorListOpts: CursorListOpts{StartDate: "2026-01-01T00:00:00Z"}}, false},
		{"YYYY-MM-DD start rejected", ValidationsListOpts{CursorListOpts: CursorListOpts{StartDate: "2026-01-01"}}, true},
		{"YYYY-MM-DD end rejected", ValidationsListOpts{CursorListOpts: CursorListOpts{EndDate: "2026-01-31"}}, true},
		{"inverted RFC3339 range rejected", ValidationsListOpts{CursorListOpts: CursorListOpts{StartDate: "2026-02-01T00:00:00Z", EndDate: "2026-01-01T00:00:00Z"}}, true},
		{"limit over max rejected", ValidationsListOpts{CursorListOpts: CursorListOpts{Limit: MaxLimit + 1}}, true},
		{"bad sort direction rejected", ValidationsListOpts{CursorListOpts: CursorListOpts{SortDirection: "weird"}}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.opts.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() err = %v, wantErr = %v", err, tt.wantErr)
			}
			if !tt.wantErr {
				return
			}
			var sdkErr *sdkerrors.Error
			if !errors.As(err, &sdkErr) || sdkErr.Code != sdkerrors.CodeValidation {
				t.Fatalf("want *errors.Error code %q, got %v", sdkerrors.CodeValidation, err)
			}
		})
	}
}

// Wire ids for the Tracer 4.6.0 validation fields. Each is distinct and non-zero
// so a field decoded into the wrong slot, or dropped, cannot pass as deliberate.
const (
	v46OrgID         = "0a0a0a0a-0a0a-4a0a-8a0a-0a0a0a0a0a0a"
	v46LedgerID      = "1b1b1b1b-1b1b-4b1b-8b1b-1b1b1b1b1b1b"
	v46TransactionID = "2c2c2c2c-2c2c-4c2c-8c2c-2c2c2c2c2c2c"
	v46PolicyID      = "3d3d3d3d-3d3d-4d3d-8d3d-3d3d3d3d3d3d"
	v46RuleID        = "4e4e4e4e-4e4e-4e4e-8e4e-4e4e4e4e4e4e"
	v46LimitID       = "5f5f5f5f-5f5f-4f5f-8f5f-5f5f5f5f5f5f"
	v46BindingID     = "6a6a6a6a-6a6a-4a6a-8a6a-6a6a6a6a6a6a"
	v46AccountID     = "7b7b7b7b-7b7b-4b7b-8b7b-7b7b7b7b7b7b"
	v46SegmentID     = "8c8c8c8c-8c8c-4c8c-8c8c-8c8c8c8c8c8c"
	v46PortfolioID   = "9d9d9d9d-9d9d-4d9d-8d9d-9d9d9d9d9d9d"
)

// v46DecisionFieldsJSON is the 4.6.0 decision block shared by the stored record
// and the list item, without the surrounding braces.
const v46DecisionFieldsJSON = `"organizationId":"` + v46OrgID + `","ledgerId":"` + v46LedgerID + `",` +
	`"transactionId":"` + v46TransactionID + `","outcome":"REFUSE","instructionSource":"FALLBACK",` +
	`"scheme":"TED",` +
	`"policies":[{"policyId":"` + v46PolicyID + `","revision":7,"controls":[` +
	`{"control":"RULES","verdict":"DENY","instruction":"ENFORCE","effect":"REFUSE",` +
	`"decidedBy":["` + v46RuleID + `"],"bindingId":"` + v46BindingID + `"},` +
	`{"control":"LIMITS","verdict":"REVIEW","instruction":"ADVISORY","effect":"PROCEED",` +
	`"decidedBy":["` + v46LimitID + `"]}]}],` +
	`"sources":[{"accountId":"` + v46AccountID + `","accountType":"deposit","segmentId":"` + v46SegmentID + `",` +
	`"portfolioId":"` + v46PortfolioID + `","amount":"` + validationMoney + `","decision":"DENY",` +
	`"matchedRuleIds":["` + v46RuleID + `"],"exceededLimitIds":["` + v46LimitID + `"]},` +
	`{"accountId":"","amount":"0.5"}]`

// v46DecisionFields is the read side of the 4.6.0 decision block, shared by the
// two record shapes so the assertions run once.
type v46DecisionFields struct {
	OrganizationID, LedgerID, TransactionID, Outcome, InstructionSource *string
	Scheme                                                              string
	Policies                                                            []PolicyEvaluation
	Sources                                                             []ValidationSource
}

func transactionValidationDecision(v TransactionValidation) v46DecisionFields {
	return v46DecisionFields{v.OrganizationID, v.LedgerID, v.TransactionID, v.Outcome, v.InstructionSource, v.Scheme, v.Policies, v.Sources}
}

func validationSummaryDecision(v ValidationSummary) v46DecisionFields {
	return v46DecisionFields{v.OrganizationID, v.LedgerID, v.TransactionID, v.Outcome, v.InstructionSource, v.Scheme, v.Policies, v.Sources}
}

// assertV46DecisionFields checks every 4.6.0 field against the fixture value.
func assertV46DecisionFields(t *testing.T, got v46DecisionFields) {
	t.Helper()

	for name, pair := range map[string][2]*string{
		"organizationId":    {got.OrganizationID, strPtrModel(v46OrgID)},
		"ledgerId":          {got.LedgerID, strPtrModel(v46LedgerID)},
		"transactionId":     {got.TransactionID, strPtrModel(v46TransactionID)},
		"outcome":           {got.Outcome, strPtrModel("REFUSE")},
		"instructionSource": {got.InstructionSource, strPtrModel("FALLBACK")},
	} {
		if pair[0] == nil || *pair[0] != *pair[1] {
			t.Fatalf("%s = %v, want %q", name, pair[0], *pair[1])
		}
	}

	if got.Scheme != "TED" {
		t.Fatalf("scheme = %q, want TED", got.Scheme)
	}

	if len(got.Policies) != 1 || got.Policies[0].PolicyID != v46PolicyID || got.Policies[0].Revision != 7 {
		t.Fatalf("policies = %+v, want one policy %s revision 7", got.Policies, v46PolicyID)
	}

	controls := got.Policies[0].Controls
	if len(controls) != 2 {
		t.Fatalf("controls = %+v, want 2", controls)
	}

	rules, limits := controls[0], controls[1]
	if rules.Control != "RULES" || rules.Verdict != "DENY" || rules.Instruction != "ENFORCE" || rules.Effect != "REFUSE" ||
		len(rules.DecidedBy) != 1 || rules.DecidedBy[0] != v46RuleID || rules.BindingID == nil || *rules.BindingID != v46BindingID {
		t.Fatalf("RULES control = %+v", rules)
	}

	if limits.Control != "LIMITS" || limits.Verdict != "REVIEW" || limits.Instruction != "ADVISORY" || limits.Effect != "PROCEED" ||
		len(limits.DecidedBy) != 1 || limits.DecidedBy[0] != v46LimitID || limits.BindingID != nil {
		t.Fatalf("LIMITS control = %+v", limits)
	}

	if len(got.Sources) != 2 {
		t.Fatalf("sources = %+v, want 2", got.Sources)
	}

	src := got.Sources[0]
	if src.AccountID != v46AccountID || src.AccountType == nil || *src.AccountType != "deposit" ||
		src.SegmentID == nil || *src.SegmentID != v46SegmentID || src.PortfolioID == nil || *src.PortfolioID != v46PortfolioID ||
		src.Amount.String() != validationMoney || src.Decision == nil || *src.Decision != "DENY" ||
		len(src.MatchedRuleIDs) != 1 || src.MatchedRuleIDs[0] != v46RuleID ||
		len(src.ExceededLimitIDs) != 1 || src.ExceededLimitIDs[0] != v46LimitID {
		t.Fatalf("sources[0] = %+v", src)
	}

	external := got.Sources[1]
	if external.AccountID != "" || !external.Amount.Equal(decimal.RequireFromString("0.5")) ||
		external.Decision != nil || external.MatchedRuleIDs != nil {
		t.Fatalf("sources[1] (external legs) = %+v", external)
	}
}

// assertV46DecisionFieldsZero checks a record from a server before 4.6.0 leaves
// every new field at its zero value.
func assertV46DecisionFieldsZero(t *testing.T, got v46DecisionFields) {
	t.Helper()

	if got.OrganizationID != nil || got.LedgerID != nil || got.TransactionID != nil ||
		got.Outcome != nil || got.InstructionSource != nil || got.Scheme != "" ||
		got.Policies != nil || got.Sources != nil {
		t.Fatalf("pre-4.6.0 record decoded non-zero 4.6.0 fields: %+v", got)
	}
}

func strPtrModel(s string) *string { return &s }

// TestValidationRecords_V46DecisionFieldsJSON decodes the Tracer 4.6.0 decision
// fields on both record shapes, decodes a pre-4.6.0 body with them absent, and
// round-trips the full record through Marshal and Unmarshal with nothing lost.
//
//nolint:revive // cognitive-complexity: two record shapes times two bodies, each subtest decoding, asserting and re-marshaling; the complexity is the table, not branching logic. Matches the repo's per-test convention.
func TestValidationRecords_V46DecisionFieldsJSON(t *testing.T) {
	const recordBase = `"validationId":"val-1","requestId":"req-1","decision":"DENY","reason":"limit exceeded",` +
		`"amount":"` + validationMoney + `","asset":"BRL","transactionType":"PIX",` +
		`"account":{"accountId":"acct-1","status":"ACTIVE","type":"deposit"},` +
		`"processingTimeMs":2.5,"totalRulesLoaded":3,"truncated":true,` +
		`"transactionTimestamp":"2026-01-01T00:00:00Z","createdAt":"2026-01-02T00:00:00Z"`
	const summaryBase = `"validationId":"val-1","accountId":"acct-1","amount":"` + validationMoney + `",` +
		`"asset":"BRL","decision":"DENY","reason":"limit exceeded","transactionType":"PIX",` +
		`"processingTimeMs":2.5,"createdAt":"2026-01-02T00:00:00Z"`

	type shape struct {
		name   string
		base   string
		decode func(t *testing.T, body []byte) (v46DecisionFields, func() ([]byte, error), func(t *testing.T))
	}

	shapes := []shape{
		{"TransactionValidation", recordBase, func(t *testing.T, body []byte) (v46DecisionFields, func() ([]byte, error), func(t *testing.T)) {
			t.Helper()

			var v TransactionValidation
			if err := json.Unmarshal(body, &v); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			legacy := func(t *testing.T) {
				t.Helper()
				if v.ValidationID != "val-1" || v.Decision != "DENY" || v.TransactionType != "PIX" || !v.Truncated ||
					v.Account.AccountID != "acct-1" || v.Amount.String() != validationMoney {
					t.Fatalf("existing fields lost: %+v", v)
				}
			}
			return transactionValidationDecision(v), func() ([]byte, error) { return json.Marshal(v) }, legacy
		}},
		{"ValidationSummary", summaryBase, func(t *testing.T, body []byte) (v46DecisionFields, func() ([]byte, error), func(t *testing.T)) {
			t.Helper()

			var v ValidationSummary
			if err := json.Unmarshal(body, &v); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			legacy := func(t *testing.T) {
				t.Helper()
				if v.ValidationID != "val-1" || v.Decision != "DENY" || v.TransactionType != "PIX" ||
					v.AccountID != "acct-1" || v.Amount.String() != validationMoney {
					t.Fatalf("existing fields lost: %+v", v)
				}
			}
			return validationSummaryDecision(v), func() ([]byte, error) { return json.Marshal(v) }, legacy
		}},
	}

	for _, s := range shapes {
		t.Run(s.name+"/all 4.6.0 fields", func(t *testing.T) {
			got, marshal, legacy := s.decode(t, []byte(`{`+s.base+`,`+v46DecisionFieldsJSON+`}`))
			assertV46DecisionFields(t, got)
			legacy(t)

			out, err := marshal()
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			again, _, legacyAgain := s.decode(t, out)
			assertV46DecisionFields(t, again)
			legacyAgain(t)
		})

		t.Run(s.name+"/pre-4.6.0 body", func(t *testing.T) {
			got, marshal, legacy := s.decode(t, []byte(`{`+s.base+`}`))
			assertV46DecisionFieldsZero(t, got)
			legacy(t)

			out, err := marshal()
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			for _, key := range []string{"organizationId", "ledgerId", "transactionId", "outcome", "instructionSource", "policies", "sources"} {
				if strings.Contains(string(out), `"`+key+`"`) {
					t.Fatalf("absent optional %s was re-emitted: %s", key, out)
				}
			}
		})
	}
}

// TestValidationsListOpts_TransactionIDMustBeUUID pins the local refusal of a
// transaction_id filter that is not a UUID in its 36-character hyphenated form
// (either letter case), and that an empty one means no filter.
func TestValidationsListOpts_TransactionIDMustBeUUID(t *testing.T) {
	const txID = "2c2c2c2c-2c2c-4c2c-8c2c-2c2c2c2c2c2c"

	tests := []struct {
		name    string
		id      string
		wantErr bool
	}{
		{"empty is no filter", "", false},
		{"lower-case UUID accepted", txID, false},
		{"upper-case UUID accepted", strings.ToUpper(txID), false},
		{"not a UUID rejected", "not-a-uuid", true},
		{"32 digits without hyphens rejected", strings.ReplaceAll(txID, "-", ""), true},
		{"only spaces rejected", "   ", true},
		{"padded UUID rejected", " " + txID, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidationsListOpts{Filters: ValidationsFilters{TransactionID: tt.id}}.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() err = %v, wantErr = %v", err, tt.wantErr)
			}
			if !tt.wantErr {
				return
			}
			var sdkErr *sdkerrors.Error
			if !errors.As(err, &sdkErr) || sdkErr.Code != sdkerrors.CodeValidation {
				t.Fatalf("want *errors.Error code %q, got %v", sdkerrors.CodeValidation, err)
			}
		})
	}
}
