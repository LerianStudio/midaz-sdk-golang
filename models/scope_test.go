// Copyright 2025 Lerian Studio
// SPDX-License-Identifier: Elastic-2.0

package models

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// TestScope_RoundTrip proves the Scope wire shape matches the generated
// gentracer.Scope: camelCase keys, all fields omitempty. A server-issued scope
// decodes into the SDK struct and re-encodes byte-compatibly.
func TestScope_RoundTrip(t *testing.T) {
	const wire = `{"accountId":"acc-1","merchantId":"mer-1","portfolioId":"por-1","segmentId":"seg-1","subType":"PAYMENT","transactionType":"PIX"}`

	var s Scope
	if err := json.Unmarshal([]byte(wire), &s); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if s.AccountID == nil || *s.AccountID != "acc-1" {
		t.Fatalf("AccountID = %v, want acc-1", s.AccountID)
	}
	if s.TransactionType == nil || *s.TransactionType != "PIX" {
		t.Fatalf("TransactionType = %v, want PIX", s.TransactionType)
	}

	out, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	for _, key := range []string{"accountId", "merchantId", "portfolioId", "segmentId", "subType", "transactionType"} {
		if !strings.Contains(string(out), `"`+key+`"`) {
			t.Fatalf("marshaled scope missing camelCase key %q: %s", key, out)
		}
	}
}

// TestScope_EmptyOmitsEverything proves a zero-value scope encodes to {} — every
// field omitempty, so "match anything" carries no keys on the wire.
func TestScope_EmptyOmitsEverything(t *testing.T) {
	out, err := json.Marshal(Scope{})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	if string(out) != "{}" {
		t.Fatalf("empty scope = %s, want {}", out)
	}
}

// scopeBodyBeforeScheme is the Scope body develop encoded before Scheme existed,
// recorded from the wire with every other field set.
const scopeBodyBeforeScheme = `{"accountId":"acc-1","merchantId":"mer-1","portfolioId":"por-1","segmentId":"seg-1","subType":"PAYMENT","transactionType":"PIX"}`

func fullScopeWithoutScheme() Scope {
	s := func(v string) *string { return &v }

	return Scope{AccountID: s("acc-1"), MerchantID: s("mer-1"), PortfolioID: s("por-1"), SegmentID: s("seg-1"), SubType: s("PAYMENT"), TransactionType: s("PIX")}
}

// TestScope_SchemeBeforeAndAfter pins that a scope without Scheme encodes byte
// for byte as before the field existed, that a set Scheme reaches the wire under
// "scheme" in the generated key order, and that a server scope with scheme
// decodes into the field.
func TestScope_SchemeBeforeAndAfter(t *testing.T) {
	ted := "TED"
	withScheme := fullScopeWithoutScheme()
	withScheme.Scheme = &ted

	tests := []struct {
		name  string
		scope Scope
		want  string
	}{
		{"without scheme is unchanged", fullScopeWithoutScheme(), scopeBodyBeforeScheme},
		{"with scheme carries the key", withScheme, `{"accountId":"acc-1","merchantId":"mer-1","portfolioId":"por-1","scheme":"TED","segmentId":"seg-1","subType":"PAYMENT","transactionType":"PIX"}`},
		{"scheme alone", Scope{Scheme: &ted}, `{"scheme":"TED"}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := json.Marshal(tt.scope)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if !bytes.Equal(out, []byte(tt.want)) {
				t.Fatalf("scope body:\n got %s\nwant %s", out, tt.want)
			}
		})
	}

	var got Scope
	if err := json.Unmarshal([]byte(`{"scheme":"TED","transactionType":"PIX"}`), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Scheme == nil || *got.Scheme != "TED" || got.TransactionType == nil || *got.TransactionType != "PIX" {
		t.Fatalf("decoded scope = %+v, want scheme TED and transactionType PIX", got)
	}
}
