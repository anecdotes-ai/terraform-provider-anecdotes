// Copyright (c) Anecdotes AI
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"github.com/anecdotes-ai/terraform-provider-anecdotes/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var evidenceScopeAttrTypes = map[string]attr.Type{
	"scope_id":    types.StringType,
	"scope_type":  types.StringType,
	"evidence_id": types.StringType,
	"excluded":    types.BoolType,
}

// evidenceScopesSchema is the evidence_scopes attribute shared by the requirement data sources.
func evidenceScopesSchema() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Computed:            true,
		MarkdownDescription: "Evidence scoped to a framework or control on this requirement, sorted by `scope_id` and then `evidence_id`. Policy entries of a scope are not listed. Managed with `anecdotes_mapping_requirement_evidence_scope`.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"scope_id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "The ID of the framework or control.",
				},
				"scope_type": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "The kind of object `scope_id` refers to: `framework` or `control`.",
				},
				"evidence_id": schema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "The ID of the evidence.",
				},
				"excluded": schema.BoolAttribute{
					Computed:            true,
					MarkdownDescription: "Whether the evidence is excluded from the scope.",
				},
			},
		},
	}
}

// evidenceScopesValue returns the requirement's evidence scopes as an evidence_scopes list.
func evidenceScopesValue(r *client.Requirement) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	objType := types.ObjectType{AttrTypes: evidenceScopeAttrTypes}
	entries := r.EvidenceScopes()
	items := make([]attr.Value, 0, len(entries))
	for _, e := range entries {
		obj, d := types.ObjectValue(evidenceScopeAttrTypes, map[string]attr.Value{
			"scope_id":    types.StringValue(e.ScopeID),
			"scope_type":  types.StringValue(e.ScopeType),
			"evidence_id": types.StringValue(e.EvidenceID),
			"excluded":    types.BoolValue(!e.Included),
		})
		diags.Append(d...)
		items = append(items, obj)
	}
	list, d := types.ListValue(objType, items)
	diags.Append(d...)
	return list, diags
}
