package models

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func countLimitInput(limitType string) *CreateLimitInput {
	return NewCreateLimitInput("cap", limitType, decimal.RequireFromString("10"), "BRL").
		WithScope(Scope{AccountID: strPtrLimitTest("acc-1")})
}

func TestCreateLimitInput_CountPer(t *testing.T) {
	body, err := json.Marshal(countLimitInput(LimitTypeDaily).WithCountPer(LimitCountPerAccount))
	if err != nil || !strings.Contains(string(body), `"countPer":"ACCOUNT"`) {
		t.Fatalf("body = %s, err = %v", body, err)
	}

	body, err = json.Marshal(countLimitInput(LimitTypeDaily))
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(body), "countPer") || strings.Contains(string(body), "intervalMinutes") {
		t.Fatalf("unset fields must stay off the wire: %s", body)
	}

	for _, per := range []string{LimitCountPerScope, LimitCountPerAccount, LimitCountPerCounterparty} {
		if err := countLimitInput(LimitTypeDaily).WithCountPer(per).Validate(); err != nil {
			t.Fatalf("%s: %v", per, err)
		}
	}

	if err := countLimitInput(LimitTypeDaily).WithCountPer("DEVICE").Validate(); err == nil || !strings.Contains(err.Error(), "countPer") {
		t.Fatalf("DEVICE err = %v, want countPer field error", err)
	}
}

func TestCreateLimitInput_Interval(t *testing.T) {
	in := countLimitInput(LimitTypeInterval).WithCountPer(LimitCountPerAccount).WithIntervalMinutes(5)
	if err := in.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}

	body, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(body), `"limitType":"INTERVAL"`) || !strings.Contains(string(body), `"intervalMinutes":5`) {
		t.Fatalf("body = %s", body)
	}

	var l Limit
	if err := json.Unmarshal([]byte(`{"limitType":"INTERVAL","countPer":"SCOPE","intervalMinutes":5}`), &l); err != nil {
		t.Fatal(err)
	}

	if l.CountPer == nil || *l.CountPer != LimitCountPerScope || l.IntervalMinutes == nil || *l.IntervalMinutes != 5 {
		t.Fatalf("decoded = %+v", l)
	}

	if err := json.Unmarshal([]byte(`{"limitType":"DAILY"}`), &l); err != nil {
		t.Fatal(err)
	}
}
