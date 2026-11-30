// Copyright (c) Anecdotes AI
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"

	"github.com/anecdotes-ai/terraform-provider-anecdotes/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ resource.Resource = &EvidenceViewResource{}
var _ resource.ResourceWithImportState = &EvidenceViewResource{}
var _ resource.ResourceWithValidateConfig = &EvidenceViewResource{}

func NewEvidenceViewResource() resource.Resource {
	return &EvidenceViewResource{}
}

// EvidenceViewResource defines the resource implementation.
type EvidenceViewResource struct {
	client *client.AnecdotesClient
}

// EvidenceViewResourceModel describes the resource data model.
type EvidenceViewResourceModel struct {
	ViewID                     types.String         `tfsdk:"view_id"`
	ParentEvidenceID           types.String         `tfsdk:"parent_evidence_id"`
	ViewName                   types.String         `tfsdk:"view_name"`
	ViewDescription            types.String         `tfsdk:"view_description"`
	FilterJSON                 jsontypes.Normalized `tfsdk:"filter_json"`
	FilterExtJSON              jsontypes.Normalized `tfsdk:"filter_ext_json"`
	RuleIDs                    types.Set            `tfsdk:"rule_ids"`
	RuleColumnIDs              types.Set            `tfsdk:"rule_column_ids"`
	ExcludedServiceInstanceIDs types.Set            `tfsdk:"excluded_service_instance_ids"`
}

// A view name is stored without surrounding whitespace, so a name carrying any
// would read back different from the configuration.
var evidenceViewNamePattern = regexp.MustCompile(`^\S(.*\S)?$`)

func (r *EvidenceViewResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_evidence_view"
}

func (r *EvidenceViewResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an Anecdotes Evidence View.",
		MarkdownDescription: `
Manages an Anecdotes Evidence View: a saved, filtered view of one evidence. Use it to
give different requirements different slices of the same evidence, for example one view
of the high severity issues and another of the critical ones.

## Relationships

` + "```" + `
Evidence (anecdotes_evidences data source, the parent)
    │
    └── Evidence View (this resource)
            │
            └── linked to a requirement via anecdotes_mapping_requirement_evidence
` + "```" + `

A view's id is an evidence id, so ` + "`view_id`" + ` goes in the ` + "`evidence_id`" + ` of
` + "`anecdotes_mapping_requirement_evidence`" + `.

## Immutability

` + "`parent_evidence_id`" + ` cannot change after creation; changing it in configuration
replaces the resource.
`,

		Attributes: map[string]schema.Attribute{
			"view_id": schema.StringAttribute{
				Description:         "The unique identifier of the evidence view. It is also an evidence ID.",
				MarkdownDescription: "The unique identifier of the evidence view. It is also an evidence ID, so it can be used as the `evidence_id` of a requirement mapping.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},

			"parent_evidence_id": schema.StringAttribute{
				Description: "The ID of the evidence this view filters. Immutable after creation.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},

			"view_name": schema.StringAttribute{
				Description: "The name of the view. Unique per parent evidence, ignoring case, with no leading or trailing whitespace.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 500),
					stringvalidator.RegexMatches(evidenceViewNamePattern, "must not start or end with whitespace"),
				},
			},

			"view_description": schema.StringAttribute{
				Description: "A description of the view. Removing the attribute clears it.",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			},

			"filter_json": schema.StringAttribute{
				Description: "The view's filter, as a JSON condition with left (a column name), operator and right. Conflicts with filter_ext_json.",
				MarkdownDescription: "The view's filter, as a JSON condition with `left` (a column name), `operator` and `right` " +
					"(a string or a list of strings), for example `jsonencode({ left = \"Severity\", operator = \"IsIn\", right = [\"High\"] })`. " +
					"Conditions combine with `And` or `Or` as the operator and a condition on each side.\n\n" +
					"Compared as JSON rather than as text, so key order and whitespace do not cause a difference. " +
					"Removing the attribute clears the filter. Conflicts with `filter_ext_json`.",
				Optional:   true,
				CustomType: jsontypes.NormalizedType{},
				Validators: []validator.String{
					evidenceViewFilterValidator{},
					stringvalidator.ConflictsWith(path.MatchRoot("filter_ext_json")),
				},
			},

			"filter_ext_json": schema.StringAttribute{
				Description: "The view's extended filter (a filter with column manipulations), as a JSON object. Conflicts with filter_json.",
				MarkdownDescription: "The view's extended filter, as a JSON object: a `filters` condition, as in `filter_json`, and " +
					"`manipulations` that hide or censor columns. Filters built with column manipulations in the app " +
					"are read through this attribute.\n\n" +
					"Compared as JSON rather than as text. Removing the attribute clears the filter. Conflicts with `filter_json`.",
				Optional:   true,
				CustomType: jsontypes.NormalizedType{},
				Validators: []validator.String{
					evidenceViewFilterValidator{extended: true},
					stringvalidator.ConflictsWith(path.MatchRoot("filter_json")),
				},
			},

			"rule_ids": schema.SetAttribute{
				Description: "IDs of analysis rules of the parent evidence that apply to the view. Terraform owns this attribute: removing it clears the list.",
				Optional:    true,
				ElementType: types.StringType,
			},

			"rule_column_ids": schema.SetAttribute{
				Description: "IDs of the analysis rules whose columns the view shows. Must be a subset of rule_ids. Terraform owns this attribute: removing it clears the list.",
				Optional:    true,
				ElementType: types.StringType,
				Validators:  []validator.Set{setvalidator.SizeAtLeast(1)},
			},

			"excluded_service_instance_ids": schema.SetAttribute{
				Description: "IDs of service instances of the parent evidence whose data the view leaves out. Terraform owns this attribute: removing it clears the list.",
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(uuidPattern, "must be a UUID")),
				},
			},
		},
	}
}

// ValidateConfig rejects rule columns that name a rule the view does not list:
// the platform refuses them, and refuses columns with no rules at all.
func (r *EvidenceViewResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var data EvidenceViewResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if missing := ruleColumnsOutsideRules(data.RuleIDs, data.RuleColumnIDs); len(missing) > 0 {
		resp.Diagnostics.AddAttributeError(
			path.Root("rule_column_ids"),
			"Rule Columns Must Be Listed In rule_ids",
			fmt.Sprintf("rule_column_ids must be a subset of rule_ids; not in rule_ids: %v.", missing),
		)
	}
}

// ruleColumnsOutsideRules returns the rule columns that rule_ids does not list.
// A value not yet known, such as the id of a rule created in the same
// configuration, cannot be judged, so any unknown in either set ends the check
// with nothing reported: it runs again once the value is known.
func ruleColumnsOutsideRules(rules, columns types.Set) []string {
	if columns.IsNull() || columns.IsUnknown() || rules.IsUnknown() {
		return nil
	}
	listed := map[string]bool{}
	for _, element := range rules.Elements() {
		value, ok := element.(types.String)
		if !ok || value.IsUnknown() {
			return nil
		}
		listed[value.ValueString()] = true
	}
	var missing []string
	for _, element := range columns.Elements() {
		value, ok := element.(types.String)
		if !ok || value.IsUnknown() {
			return nil
		}
		if !listed[value.ValueString()] {
			missing = append(missing, value.ValueString())
		}
	}
	sort.Strings(missing)
	return missing
}

func (r *EvidenceViewResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = configureClient(req.ProviderData, "Resource", &resp.Diagnostics)
}

func (r *EvidenceViewResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data EvidenceViewResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	createReq := &client.EvidenceViewCreateRequest{
		ViewName:                   data.ViewName.ValueString(),
		EvidenceParentID:           data.ParentEvidenceID.ValueString(),
		ViewDescription:            data.ViewDescription.ValueString(),
		RuleIDs:                    stringsFromSet(ctx, data.RuleIDs, &resp.Diagnostics),
		RulesColumnsIDs:            stringsFromSet(ctx, data.RuleColumnIDs, &resp.Diagnostics),
		ExcludedServiceInstanceIDs: stringsFromSet(ctx, data.ExcludedServiceInstanceIDs, &resp.Diagnostics),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if !data.FilterJSON.IsNull() {
		createReq.FilterAQL = json.RawMessage(data.FilterJSON.ValueString())
	}
	if !data.FilterExtJSON.IsNull() {
		createReq.FilterAQLExt = json.RawMessage(data.FilterExtJSON.ValueString())
	}

	view, err := r.client.CreateEvidenceView(ctx, createReq)
	if err != nil {
		addClientError(&resp.Diagnostics, "create evidence view", err)
		return
	}

	// The view exists from here on. Save it to state before checking what was
	// stored, so a failed check leaves it tracked rather than orphaned.
	data.ViewID = types.StringValue(view.ViewID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if problem := evidenceViewNotStored(ctx, &data, view); problem != "" {
		resp.Diagnostics.AddError("Evidence View Not Stored As Configured", problem)
	}
}

func (r *EvidenceViewResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data EvidenceViewResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	view, err := r.client.GetEvidenceView(ctx, data.ViewID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		addClientError(&resp.Diagnostics, "read evidence view", err)
		return
	}

	r.setEvidenceViewState(ctx, &data, view, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *EvidenceViewResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data, state EvidenceViewResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Terraform owns each list: absent means empty, and an empty list is what
	// clears one on the platform, so these are never nil.
	updateReq := &client.EvidenceViewUpdateRequest{
		ViewName:                   data.ViewName.ValueString(),
		ViewDescription:            data.ViewDescription.ValueString(),
		RuleIDs:                    orEmpty(stringsFromSet(ctx, data.RuleIDs, &resp.Diagnostics)),
		RulesColumnsIDs:            orEmpty(stringsFromSet(ctx, data.RuleColumnIDs, &resp.Diagnostics)),
		ExcludedServiceInstanceIDs: orEmpty(stringsFromSet(ctx, data.ExcludedServiceInstanceIDs, &resp.Diagnostics)),
	}
	if resp.Diagnostics.HasError() {
		return
	}

	// Setting either filter replaces whichever one the view held, and sending
	// both is refused, so only the configured one is sent. An empty object is
	// what clears a filter (null is ignored), and it clears both kinds.
	switch {
	case !data.FilterJSON.IsNull():
		updateReq.FilterAQL = json.RawMessage(data.FilterJSON.ValueString())
	case !data.FilterExtJSON.IsNull():
		updateReq.FilterAQLExt = json.RawMessage(data.FilterExtJSON.ValueString())
	case !state.FilterJSON.IsNull() || !state.FilterExtJSON.IsNull():
		updateReq.FilterAQL = json.RawMessage("{}")
	}

	viewID := state.ViewID.ValueString()
	view, err := r.client.UpdateEvidenceView(ctx, viewID, updateReq)
	if err != nil {
		addClientError(&resp.Diagnostics, "update evidence view", err)
		return
	}

	data.ViewID = state.ViewID
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if problem := evidenceViewNotStored(ctx, &data, view); problem != "" {
		resp.Diagnostics.AddError("Evidence View Not Stored As Configured", problem)
	}
}

func (r *EvidenceViewResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data EvidenceViewResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteEvidenceView(ctx, data.ViewID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		addClientError(&resp.Diagnostics, "delete evidence view", err)
		return
	}
}

func (r *EvidenceViewResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("view_id"), req, resp)
}

// setEvidenceViewState sets the Terraform state from an API evidence view.
func (r *EvidenceViewResource) setEvidenceViewState(ctx context.Context, data *EvidenceViewResourceModel, view *client.EvidenceView, diags *diag.Diagnostics) {
	data.ViewID = types.StringValue(view.ViewID)
	data.ParentEvidenceID = types.StringValue(view.EvidenceParentID)
	data.ViewName = types.StringValue(view.ViewName)
	data.ViewDescription = types.StringValue(view.Description)
	data.FilterJSON = filterStateValue(data.FilterJSON, view.FilterAQL)
	data.FilterExtJSON = filterStateValue(data.FilterExtJSON, view.FilterAQLExt)
	data.RuleIDs = stringSetFromAPI(ctx, diags, data.RuleIDs, view.RuleIDs)
	data.RuleColumnIDs = stringSetFromAPI(ctx, diags, data.RuleColumnIDs, view.RulesColumnsIDs)
	data.ExcludedServiceInstanceIDs = stringSetFromAPI(ctx, diags, data.ExcludedServiceInstanceIDs, view.ExcludedServiceInstanceIDs)
}

// filterStateValue returns the value a filter attribute takes from what the
// platform holds. The platform stores a filter with keys the configuration did
// not carry, set to null, so a stored filter that matches the one already in
// state apart from those keys keeps the value in state. A filter that differs,
// or one read for the first time, takes the platform's value.
func filterStateValue(current jsontypes.Normalized, stored json.RawMessage) jsontypes.Normalized {
	value := rawJSONValue(stored)
	if !current.IsNull() && !current.IsUnknown() && !value.IsNull() &&
		jsonSemanticallyEqual(current.ValueString(), value.ValueString()) {
		return current
	}
	return value
}

// rawJSONValue converts a filter from the API into a Terraform value. The
// platform reports no filter as null.
func rawJSONValue(raw json.RawMessage) jsontypes.Normalized {
	if len(raw) == 0 || string(raw) == "null" {
		return jsontypes.NewNormalizedNull()
	}
	return jsontypes.NewNormalizedValue(canonicalJSON(string(raw)))
}

// evidenceViewNotStored compares what was planned with what the platform holds
// and describes the first difference, or returns "" when they agree. The
// platform can accept a write and keep something else, so the response is not
// taken as proof the write landed.
func evidenceViewNotStored(ctx context.Context, planned *EvidenceViewResourceModel, view *client.EvidenceView) string {
	if planned.ViewName.ValueString() != view.ViewName {
		return fmt.Sprintf("view_name was configured as %q but the platform holds %q.", planned.ViewName.ValueString(), view.ViewName)
	}
	if planned.ViewDescription.ValueString() != view.Description {
		return fmt.Sprintf("view_description was configured as %q but the platform holds %q.", planned.ViewDescription.ValueString(), view.Description)
	}

	// A filter that is not configured must not be stored either: that is how a
	// clear is confirmed, and how a filter the platform kept in spite of a
	// different one is caught.
	for _, f := range []struct {
		name    string
		planned jsontypes.Normalized
		stored  json.RawMessage
	}{
		{"filter_json", planned.FilterJSON, view.FilterAQL},
		{"filter_ext_json", planned.FilterExtJSON, view.FilterAQLExt},
	} {
		stored := rawJSONValue(f.stored)
		switch {
		case f.planned.IsNull() && !stored.IsNull():
			return fmt.Sprintf("%s was not configured but the platform holds %s.", f.name, string(f.stored))
		case !f.planned.IsNull() && (stored.IsNull() || !jsonSemanticallyEqual(f.planned.ValueString(), stored.ValueString())):
			return fmt.Sprintf("%s was configured as %s but the platform holds %s.", f.name, f.planned.ValueString(), string(f.stored))
		}
	}

	var diags diag.Diagnostics
	for _, check := range []struct {
		name    string
		planned types.Set
		stored  []string
	}{
		{"rule_ids", planned.RuleIDs, view.RuleIDs},
		{"rule_column_ids", planned.RuleColumnIDs, view.RulesColumnsIDs},
		{"excluded_service_instance_ids", planned.ExcludedServiceInstanceIDs, view.ExcludedServiceInstanceIDs},
	} {
		want := stringsFromSet(ctx, check.planned, &diags)
		if !sameStringSet(want, check.stored) {
			return fmt.Sprintf("%s was configured as %v but the platform holds %v.", check.name, want, check.stored)
		}
	}
	return ""
}
