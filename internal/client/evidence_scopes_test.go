// Copyright (c) Anecdotes AI
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestRequirementEvidenceScopes(t *testing.T) {
	var req Requirement
	body := `{"requirement_scoping_overrides": {
		"framework_b": {"resource_type": "framework", "evidences": {"ev_2": true, "ev_1": false}, "policies": {"pol_1": true}},
		"control_a": {"resource_type": "control", "evidences": {"ev_3": false}},
		"control_c": {"resource_type": "control", "evidences": {"ev_4": "yes"}},
		"control_d": {"resource_type": "control", "policies": {"pol_2": false}},
		"control_e": {"evidences": {"ev_5": true}}
	}}`
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatal(err)
	}

	want := []RequirementEvidenceScopeEntry{
		{ScopeID: "control_a", EvidenceID: "ev_3", RequirementEvidenceScope: RequirementEvidenceScope{ScopeType: "control", Included: false}},
		{ScopeID: "control_e", EvidenceID: "ev_5", RequirementEvidenceScope: RequirementEvidenceScope{ScopeType: "", Included: true}},
		{ScopeID: "framework_b", EvidenceID: "ev_1", RequirementEvidenceScope: RequirementEvidenceScope{ScopeType: "framework", Included: false}},
		{ScopeID: "framework_b", EvidenceID: "ev_2", RequirementEvidenceScope: RequirementEvidenceScope{ScopeType: "framework", Included: true}},
	}
	if got := req.EvidenceScopes(); !reflect.DeepEqual(got, want) {
		t.Errorf("EvidenceScopes() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestRequirementEvidenceScopesEmpty(t *testing.T) {
	for name, overrides := range map[string]map[string]interface{}{
		"nil":   nil,
		"empty": {},
	} {
		t.Run(name, func(t *testing.T) {
			got := (&Requirement{RequirementScopingOverrides: overrides}).EvidenceScopes()
			if got == nil || len(got) != 0 {
				t.Errorf("EvidenceScopes() = %#v, want an empty non-nil slice", got)
			}
		})
	}
}
