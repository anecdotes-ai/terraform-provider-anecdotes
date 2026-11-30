// Copyright (c) Anecdotes AI
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/anecdotes-ai/terraform-provider-anecdotes/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestCheckEvidenceViewFilter(t *testing.T) {
	tests := []struct {
		name    string
		filter  string
		wantMsg string // substring of the complaint, "" when accepted
	}{
		{"string value", `{"left":"Severity","operator":"Is","right":"High"}`, ""},
		{"list value", `{"left":"Severity","operator":"IsIn","right":["High","Critical"]}`, ""},
		{"key order is free", `{"right":"High","operator":"Is","left":"Severity"}`, ""},
		{"no right, as for IsEmpty", `{"left":"a","operator":"IsEmpty"}`, ""},
		{"null right, as the platform reads it back", `{"left":"a","operator":"IsEmpty","right":null}`, ""},
		{"conjunction of two conditions", `{"left":{"left":"a","operator":"IsIn","right":["x"]},"operator":"And","right":{"left":"b","operator":"Contains","right":"y"}}`, ""},
		{"extra key is discarded", `{"left":"a","operator":"Is","right":"b","note":"x"}`, `"note"`},
		{"extra key inside a nested condition", `{"left":{"left":"a","operator":"Is","right":"x","zz":1},"operator":"And","right":{"left":"b","operator":"Is","right":"y"}}`, `"zz"`},
		{"missing operator", `{"left":"a","right":"b"}`, "operator"},
		{"missing left", `{"operator":"Is","right":"b"}`, `"left"`},
		{"number is stored as a string", `{"left":"a","operator":"GreaterThanEq","right":5}`, "write it as one"},
		{"boolean is stored as a string", `{"left":"a","operator":"Is","right":true}`, "write it as one"},
		{"number inside a list", `{"left":"a","operator":"IsIn","right":["x",1]}`, "list of strings"},
		{"list as left", `{"left":["a"],"operator":"Is","right":"b"}`, "left"},
		{"not an object", `["a"]`, "JSON object"},
		{"malformed json is left to the type", `{`, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := checkEvidenceViewFilter(tc.filter)
			if tc.wantMsg == "" {
				if got != "" {
					t.Errorf("unexpected complaint: %s", got)
				}
				return
			}
			if !strings.Contains(got, tc.wantMsg) {
				t.Errorf("complaint %q does not mention %q", got, tc.wantMsg)
			}
		})
	}
}

func TestCheckEvidenceViewExtFilter(t *testing.T) {
	ok := `{"filters":{"left":"a","operator":"IsIn","right":["x"]},"manipulations":[{"column_name":"a","operator_name":"HideColumn"}]}`
	if got := checkEvidenceViewExtFilter(ok); got != "" {
		t.Errorf("unexpected complaint: %s", got)
	}
	if got := checkEvidenceViewExtFilter(`{"manipulations":[{"column_name":"a","operator_name":"HideColumn"}]}`); got != "" {
		t.Errorf("an extended filter of manipulations alone is fine, got: %s", got)
	}
	for _, empty := range []string{`{}`, `{"manipulations":[]}`, `{"base":null,"filters":null,"manipulations":[]}`} {
		if got := checkEvidenceViewExtFilter(empty); !strings.Contains(got, "clears the filter") {
			t.Errorf("%s clears the filter on the platform and must be rejected, got %q", empty, got)
		}
	}
	if got := checkEvidenceViewExtFilter(`{"filters":{"left":"a","operator":"Is","right":5}}`); !strings.Contains(got, "write it as one") {
		t.Errorf("the condition under filters is checked, got %q", got)
	}
	if got := checkEvidenceViewExtFilter(`[]`); !strings.Contains(got, "JSON object") {
		t.Errorf("want a JSON object complaint, got %q", got)
	}
}

func TestJSONSemanticallyEqual(t *testing.T) {
	if !jsonSemanticallyEqual(`{"a":1,"b":["x"]}`, "{ \"b\": [\"x\"],\n \"a\": 1 }") {
		t.Error("key order and spacing must not matter")
	}
	if !jsonSemanticallyEqual(`{"left":"a","operator":"IsEmpty"}`, `{"left":"a","operator":"IsEmpty","right":null}`) {
		t.Error("a key the platform adds as null must not matter")
	}
	if !jsonSemanticallyEqual(`{"filters":{"left":"a"}}`, `{"base":null,"filters":{"left":"a","right":null}}`) {
		t.Error("null keys must not matter at any depth")
	}
	if jsonSemanticallyEqual(`{"a":["x","y"]}`, `{"a":["y","x"]}`) {
		t.Error("list order is meaningful")
	}
	if jsonSemanticallyEqual(`{"a":"1"}`, `{"a":1}`) {
		t.Error("a string and a number differ")
	}
	if jsonSemanticallyEqual(`{"a":"x"}`, `{"a":null}`) {
		t.Error("a null in place of a value is a difference")
	}
	if jsonSemanticallyEqual(`{`, `{`) {
		t.Error("malformed JSON is never equal")
	}
}

func TestRuleColumnsOutsideRules(t *testing.T) {
	set := func(values ...attr.Value) types.Set { return types.SetValueMust(types.StringType, values) }
	str := func(v string) attr.Value { return types.StringValue(v) }

	if got := ruleColumnsOutsideRules(set(str("a"), str("b")), set(str("a"))); len(got) != 0 {
		t.Errorf("a subset is fine, got %v", got)
	}
	if got := ruleColumnsOutsideRules(set(str("a")), set(str("a"), str("c"), str("b"))); len(got) != 2 || got[0] != "b" || got[1] != "c" {
		t.Errorf("want [b c], got %v", got)
	}
	if got := ruleColumnsOutsideRules(types.SetNull(types.StringType), set(str("a"))); len(got) != 1 {
		t.Errorf("columns without rules are outside them, got %v", got)
	}
	// An id known only after apply, such as a rule created in the same
	// configuration, cannot be judged yet, and must not be an error.
	unknown := types.StringUnknown()
	if got := ruleColumnsOutsideRules(set(unknown), set(unknown)); len(got) != 0 {
		t.Errorf("unknown elements end the check, got %v", got)
	}
	if got := ruleColumnsOutsideRules(set(unknown), set(str("a"))); len(got) != 0 {
		t.Errorf("a rule not known yet may be the column, got %v", got)
	}
	if got := ruleColumnsOutsideRules(set(str("a")), set(unknown, str("zzz"))); len(got) != 0 {
		t.Errorf("an unknown column ends the check, got %v", got)
	}
	if got := ruleColumnsOutsideRules(types.SetUnknown(types.StringType), set(str("a"))); len(got) != 0 {
		t.Errorf("an unknown set ends the check, got %v", got)
	}
}

func TestSameStringSet(t *testing.T) {
	if !sameStringSet([]string{"a", "b"}, []string{"b", "a"}) {
		t.Error("order must not matter")
	}
	if !sameStringSet(nil, []string{}) {
		t.Error("nil and empty are the same set")
	}
	if sameStringSet([]string{"a"}, []string{"a", "b"}) || sameStringSet([]string{"a"}, []string{"b"}) {
		t.Error("different sets compared equal")
	}
}

func TestRawJSONValue_NullAndMissingAreNull(t *testing.T) {
	for _, raw := range []json.RawMessage{nil, json.RawMessage("null")} {
		if !rawJSONValue(raw).IsNull() {
			t.Errorf("%q should read as null", raw)
		}
		if !rawJSONString(raw).IsNull() {
			t.Errorf("%q should read as a null string", raw)
		}
	}
	if got := rawJSONValue(json.RawMessage(`{"a":"b"}`)); got.ValueString() != `{"a":"b"}` {
		t.Errorf("unexpected value %q", got.ValueString())
	}
}

func TestCanonicalJSON(t *testing.T) {
	// The text jsonencode writes for the same value: sorted keys, no spaces.
	got := canonicalJSON(`{"right":["plugindemo"],"operator":"IsIn","left":"Repository Name"}`)
	if want := `{"left":"Repository Name","operator":"IsIn","right":["plugindemo"]}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got := canonicalJSON("{ \"b\": null,\n \"a\": { \"z\": 1, \"y\": [2, 3] } }"); got != `{"a":{"y":[2,3],"z":1},"b":null}` {
		t.Errorf("nulls and nesting must survive, got %s", got)
	}
	if got := canonicalJSON(`{"n":12345678901234567890}`); got != `{"n":12345678901234567890}` {
		t.Errorf("a large number must not be rounded, got %s", got)
	}
	if got := canonicalJSON(`{`); got != `{` {
		t.Errorf("a document that does not parse is returned as it is, got %s", got)
	}
}

func TestFilterStateValue(t *testing.T) {
	configured := jsontypes.NewNormalizedValue(`{"left":"a","operator":"IsEmpty"}`)
	stored := json.RawMessage(`{"left":"a","operator":"IsEmpty","right":null}`)

	if got := filterStateValue(configured, stored); got.ValueString() != configured.ValueString() {
		t.Errorf("a filter that differs only by null keys keeps the configured value, got %s", got.ValueString())
	}
	changed := json.RawMessage(`{"left":"b","operator":"IsEmpty","right":null}`)
	if got := filterStateValue(configured, changed); got.ValueString() != canonicalJSON(string(changed)) {
		t.Errorf("a changed filter takes the platform's value, got %s", got.ValueString())
	}
	if got := filterStateValue(jsontypes.NewNormalizedNull(), stored); got.ValueString() != canonicalJSON(string(stored)) {
		t.Errorf("a filter read for the first time takes the platform's value, got %s", got.ValueString())
	}
	if got := filterStateValue(configured, json.RawMessage("null")); !got.IsNull() {
		t.Error("a filter the platform no longer holds reads as null")
	}
}

func evidenceViewPlan(t *testing.T) *EvidenceViewResourceModel {
	t.Helper()
	empty := types.SetNull(types.StringType)
	return &EvidenceViewResourceModel{
		ViewName:                   types.StringValue("V"),
		ViewDescription:            types.StringValue(""),
		FilterJSON:                 jsontypes.NewNormalizedNull(),
		FilterExtJSON:              jsontypes.NewNormalizedNull(),
		RuleIDs:                    empty,
		RuleColumnIDs:              empty,
		ExcludedServiceInstanceIDs: empty,
	}
}

// The platform can accept a write and store something else, so the stored view
// is compared with the plan and a difference is reported by name.
func TestEvidenceViewNotStored(t *testing.T) {
	ctx := context.Background()
	filter := `{"left":"a","operator":"Is","right":"b"}`

	t.Run("matching view is fine", func(t *testing.T) {
		plan := evidenceViewPlan(t)
		plan.FilterJSON = jsontypes.NewNormalizedValue(filter)
		view := &client.EvidenceView{ViewName: "V", FilterAQL: json.RawMessage(`{"right":"b","left":"a","operator":"Is"}`)}
		if got := evidenceViewNotStored(ctx, plan, view); got != "" {
			t.Errorf("unexpected complaint: %s", got)
		}
	})
	t.Run("an extended filter that was not stored", func(t *testing.T) {
		plan := evidenceViewPlan(t)
		plan.FilterExtJSON = jsontypes.NewNormalizedValue(`{"filters":{"left":"a","operator":"Is","right":"b"}}`)
		view := &client.EvidenceView{ViewName: "V"}
		if got := evidenceViewNotStored(ctx, plan, view); !strings.Contains(got, "filter_ext_json") {
			t.Errorf("want a filter_ext_json complaint, got %q", got)
		}
	})
	t.Run("a filter that was not configured but is stored", func(t *testing.T) {
		view := &client.EvidenceView{ViewName: "V", FilterAQLExt: json.RawMessage(`{"manipulations":[{"column_name":"a","operator_name":"HideColumn"}]}`)}
		if got := evidenceViewNotStored(ctx, evidenceViewPlan(t), view); !strings.Contains(got, "filter_ext_json was not configured") {
			t.Errorf("a clear that did not land must be reported, got %q", got)
		}
		view = &client.EvidenceView{ViewName: "V", FilterAQL: json.RawMessage(`{"left":"a","operator":"Is","right":"b"}`)}
		if got := evidenceViewNotStored(ctx, evidenceViewPlan(t), view); !strings.Contains(got, "filter_json was not configured") {
			t.Errorf("a clear that did not land must be reported, got %q", got)
		}
	})
	t.Run("description stored differently", func(t *testing.T) {
		plan := evidenceViewPlan(t)
		plan.ViewDescription = types.StringValue("wanted")
		view := &client.EvidenceView{ViewName: "V", Description: "kept"}
		if got := evidenceViewNotStored(ctx, plan, view); !strings.Contains(got, "view_description") {
			t.Errorf("want a view_description complaint, got %q", got)
		}
	})
	t.Run("filter that was not stored", func(t *testing.T) {
		plan := evidenceViewPlan(t)
		plan.FilterJSON = jsontypes.NewNormalizedValue(filter)
		view := &client.EvidenceView{ViewName: "V", FilterAQL: json.RawMessage("null")}
		if got := evidenceViewNotStored(ctx, plan, view); !strings.Contains(got, "filter_json") {
			t.Errorf("want a filter_json complaint, got %q", got)
		}
	})
	t.Run("filter stored differently", func(t *testing.T) {
		plan := evidenceViewPlan(t)
		plan.FilterJSON = jsontypes.NewNormalizedValue(filter)
		view := &client.EvidenceView{ViewName: "V", FilterAQL: json.RawMessage(`{"left":"a","operator":"Is","right":"c"}`)}
		if got := evidenceViewNotStored(ctx, plan, view); !strings.Contains(got, "filter_json") {
			t.Errorf("want a filter_json complaint, got %q", got)
		}
	})
	t.Run("list that was not stored", func(t *testing.T) {
		plan := evidenceViewPlan(t)
		plan.RuleIDs = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("r1")})
		view := &client.EvidenceView{ViewName: "V"}
		if got := evidenceViewNotStored(ctx, plan, view); !strings.Contains(got, "rule_ids") {
			t.Errorf("want a rule_ids complaint, got %q", got)
		}
	})
	t.Run("name stored differently", func(t *testing.T) {
		view := &client.EvidenceView{ViewName: "other"}
		if got := evidenceViewNotStored(ctx, evidenceViewPlan(t), view); !strings.Contains(got, "view_name") {
			t.Errorf("want a view_name complaint, got %q", got)
		}
	})
}
