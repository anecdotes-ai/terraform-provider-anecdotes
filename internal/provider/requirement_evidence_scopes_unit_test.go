// Copyright (c) Anecdotes AI
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"testing"

	"github.com/anecdotes-ai/terraform-provider-anecdotes/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestEvidenceScopesValue(t *testing.T) {
	req := &client.Requirement{RequirementScopingOverrides: map[string]interface{}{
		"framework_1": map[string]interface{}{
			"resource_type": "framework",
			"evidences":     map[string]interface{}{"ev_1": false},
			"policies":      map[string]interface{}{"pol_1": true},
		},
		"control_1": map[string]interface{}{
			"resource_type": "control",
			"evidences":     map[string]interface{}{"ev_2": true},
		},
	}}

	list, diags := evidenceScopesValue(req)
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	want := []map[string]string{
		{"scope_id": "control_1", "scope_type": "control", "evidence_id": "ev_2", "excluded": "false"},
		{"scope_id": "framework_1", "scope_type": "framework", "evidence_id": "ev_1", "excluded": "true"},
	}
	elems := list.Elements()
	if len(elems) != len(want) {
		t.Fatalf("got %d entries, want %d: %v", len(elems), len(want), list)
	}
	for i, w := range want {
		attrs := elems[i].(types.Object).Attributes()
		got := map[string]string{
			"scope_id":    attrs["scope_id"].(types.String).ValueString(),
			"scope_type":  attrs["scope_type"].(types.String).ValueString(),
			"evidence_id": attrs["evidence_id"].(types.String).ValueString(),
			"excluded":    attrs["excluded"].(types.Bool).String(),
		}
		for k, v := range w {
			if got[k] != v {
				t.Errorf("entry %d: %s = %q, want %q", i, k, got[k], v)
			}
		}
	}
}

func TestEvidenceScopesValueEmpty(t *testing.T) {
	list, diags := evidenceScopesValue(&client.Requirement{})
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if list.IsNull() || list.IsUnknown() || len(list.Elements()) != 0 {
		t.Errorf("got %v, want a known empty list", list)
	}
}
