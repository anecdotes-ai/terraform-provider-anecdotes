// Copyright (c) Anecdotes AI
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"strings"

	"github.com/anecdotes-ai/terraform-provider-anecdotes/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSource = &EvidenceViewsDataSource{}

func NewEvidenceViewsDataSource() datasource.DataSource {
	return &EvidenceViewsDataSource{}
}

// EvidenceViewsDataSource lists the views of one evidence.
type EvidenceViewsDataSource struct {
	client *client.AnecdotesClient
}

// EvidenceViewsDataSourceModel describes the plural data source model.
type EvidenceViewsDataSourceModel struct {
	ParentID     types.String `tfsdk:"parent_id"`
	NameContains types.String `tfsdk:"name_contains"`
	TotalCount   types.Int64  `tfsdk:"total_count"`
	Views        types.List   `tfsdk:"views"`
}

func (d *EvidenceViewsDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_evidence_views"
}

func (d *EvidenceViewsDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nested := evidenceViewDataSourceAttributes()
	nested["evidence_id"] = schema.StringAttribute{
		Description: "The unique identifier of the evidence view.",
		Computed:    true,
	}

	resp.Schema = schema.Schema{
		Description: "Lists the Anecdotes Evidence Views of one evidence.",
		MarkdownDescription: `
Lists the Anecdotes Evidence Views of one evidence, including views created in the app.
`,
		Attributes: map[string]schema.Attribute{
			"parent_id": schema.StringAttribute{
				Description: "The ID of the evidence whose views to list.",
				Required:    true,
			},
			"name_contains": schema.StringAttribute{
				Description: "Only return views whose name contains this text, ignoring case.",
				Optional:    true,
			},
			"total_count": schema.Int64Attribute{
				Description: "Total number of views matching the filters.",
				Computed:    true,
			},
			"views": schema.ListNestedAttribute{
				Description: "The matching views.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: nested,
				},
			},
		},
	}
}

func (d *EvidenceViewsDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureClient(req.ProviderData, "Data Source", &resp.Diagnostics)
}

func (d *EvidenceViewsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data EvidenceViewsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	views, err := d.client.ListEvidenceViews(ctx, data.ParentID.ValueString())
	if err != nil {
		addClientError(&resp.Diagnostics, "list evidence views", err)
		return
	}

	needle := strings.ToLower(data.NameContains.ValueString())
	items := make([]evidenceViewDataModel, 0, len(views))
	for _, view := range views {
		if needle != "" && !strings.Contains(strings.ToLower(view.ViewName), needle) {
			continue
		}
		items = append(items, newEvidenceViewDataModel(ctx, view, &resp.Diagnostics))
	}
	if resp.Diagnostics.HasError() {
		return
	}

	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: evidenceViewDataAttributeTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	data.Views = list
	data.TotalCount = types.Int64Value(int64(len(items)))

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
