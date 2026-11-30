// Copyright (c) Anecdotes AI
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/anecdotes-ai/terraform-provider-anecdotes/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSource = &EvidenceViewDataSource{}

func NewEvidenceViewDataSource() datasource.DataSource {
	return &EvidenceViewDataSource{}
}

// EvidenceViewDataSource looks up a single evidence view.
type EvidenceViewDataSource struct {
	client *client.AnecdotesClient
}

// evidenceViewDataModel is the shape of one evidence view as a data source
// reports it. The singular data source flattens it; the plural one nests it.
type evidenceViewDataModel struct {
	ViewID                     types.String `tfsdk:"view_id"`
	ParentEvidenceID           types.String `tfsdk:"parent_evidence_id"`
	ViewName                   types.String `tfsdk:"view_name"`
	ViewDescription            types.String `tfsdk:"view_description"`
	FilterJSON                 types.String `tfsdk:"filter_json"`
	FilterExtJSON              types.String `tfsdk:"filter_ext_json"`
	RuleIDs                    types.Set    `tfsdk:"rule_ids"`
	RuleColumnIDs              types.Set    `tfsdk:"rule_column_ids"`
	ExcludedServiceInstanceIDs types.Set    `tfsdk:"excluded_service_instance_ids"`
}

// evidenceViewDataAttributeTypes is the object type of one view in the plural
// data source's list.
var evidenceViewDataAttributeTypes = map[string]attr.Type{
	"view_id":                       types.StringType,
	"parent_evidence_id":            types.StringType,
	"view_name":                     types.StringType,
	"view_description":              types.StringType,
	"filter_json":                   types.StringType,
	"filter_ext_json":               types.StringType,
	"rule_ids":                      types.SetType{ElemType: types.StringType},
	"rule_column_ids":               types.SetType{ElemType: types.StringType},
	"excluded_service_instance_ids": types.SetType{ElemType: types.StringType},
}

// evidenceViewDataSourceAttributes returns the computed attributes of a view,
// without the identifying ones each data source adds for itself.
func evidenceViewDataSourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"parent_evidence_id": schema.StringAttribute{
			Description: "The ID of the evidence the view filters.",
			Computed:    true,
		},
		"view_name": schema.StringAttribute{
			Description: "The name of the view.",
			Computed:    true,
		},
		"view_description": schema.StringAttribute{
			Description: "The description of the view. Empty when it has none.",
			Computed:    true,
		},
		"filter_json": schema.StringAttribute{
			Description: "The view's filter as a JSON string. Null when the view has none.",
			Computed:    true,
		},
		"filter_ext_json": schema.StringAttribute{
			Description: "The view's extended filter as a JSON string, when one was set in the app. Null when the view has none.",
			Computed:    true,
		},
		"rule_ids": schema.SetAttribute{
			Description: "IDs of the analysis rules that apply to the view.",
			Computed:    true,
			ElementType: types.StringType,
		},
		"rule_column_ids": schema.SetAttribute{
			Description: "IDs of the analysis rules whose columns the view shows.",
			Computed:    true,
			ElementType: types.StringType,
		},
		"excluded_service_instance_ids": schema.SetAttribute{
			Description: "IDs of the service instances whose data the view leaves out.",
			Computed:    true,
			ElementType: types.StringType,
		},
	}
}

// newEvidenceViewDataModel converts an API view into its data source model.
func newEvidenceViewDataModel(ctx context.Context, view client.EvidenceView, diags *diag.Diagnostics) evidenceViewDataModel {
	set := func(values []string) types.Set {
		s, d := types.SetValueFrom(ctx, types.StringType, orEmpty(values))
		diags.Append(d...)
		return s
	}
	return evidenceViewDataModel{
		ViewID:                     types.StringValue(view.ViewID),
		ParentEvidenceID:           types.StringValue(view.EvidenceParentID),
		ViewName:                   types.StringValue(view.ViewName),
		ViewDescription:            types.StringValue(view.Description),
		FilterJSON:                 rawJSONString(view.FilterAQL),
		FilterExtJSON:              rawJSONString(view.FilterAQLExt),
		RuleIDs:                    set(view.RuleIDs),
		RuleColumnIDs:              set(view.RulesColumnsIDs),
		ExcludedServiceInstanceIDs: set(view.ExcludedServiceInstanceIDs),
	}
}

// rawJSONString converts a filter from the API into a string value, null when
// the platform reports none. It is written the way the resource writes it, so a
// filter reads the same through either.
func rawJSONString(raw []byte) types.String {
	if len(raw) == 0 || string(raw) == "null" {
		return types.StringNull()
	}
	return types.StringValue(canonicalJSON(string(raw)))
}

func (d *EvidenceViewDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_evidence_view"
}

func (d *EvidenceViewDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := evidenceViewDataSourceAttributes()
	attrs["view_id"] = schema.StringAttribute{
		Description: "The unique identifier of the evidence view to look up.",
		Required:    true,
	}

	resp.Schema = schema.Schema{
		Description: "Looks up a single Anecdotes Evidence View by ID.",
		MarkdownDescription: `
Looks up a single Anecdotes Evidence View by ID, including one created in the app.
Use the ` + "`anecdotes_evidence_views`" + ` data source to list the views of an evidence.
`,
		Attributes: attrs,
	}
}

func (d *EvidenceViewDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureClient(req.ProviderData, "Data Source", &resp.Diagnostics)
}

func (d *EvidenceViewDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var viewID types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("view_id"), &viewID)...)
	if resp.Diagnostics.HasError() {
		return
	}

	view, err := d.client.GetEvidenceView(ctx, viewID.ValueString())
	if err != nil {
		addClientError(&resp.Diagnostics, "read evidence view", err)
		return
	}

	data := newEvidenceViewDataModel(ctx, *view, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
