// Copyright (c) Anecdotes AI
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"os"

	"github.com/anecdotes-ai/terraform-provider-anecdotes/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure AnecdotesProvider satisfies various provider interfaces.
var _ provider.Provider = &AnecdotesProvider{}

// AnecdotesProvider defines the provider implementation.
type AnecdotesProvider struct {
	version string
}

// AnecdotesProviderModel describes the provider data model.
type AnecdotesProviderModel struct {
	APIKey types.String `tfsdk:"api_key"`
	APIURL types.String `tfsdk:"api_url"`
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &AnecdotesProvider{
			version: version,
		}
	}
}

func (p *AnecdotesProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "anecdotes"
	resp.Version = p.version
}

func (p *AnecdotesProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Terraform provider for managing Anecdotes GRC platform resources.",
		MarkdownDescription: `
# Anecdotes Terraform Provider

The Anecdotes provider allows you to manage compliance frameworks, controls, and requirements 
in the Anecdotes GRC platform using Infrastructure as Code.

## Resource Model

` + "```" + `
anecdotes_framework_folder   # Folder that groups frameworks
anecdotes_framework          # Framework container (SOC2, ISO 27001, etc.)
    │
    ├── anecdotes_control_category  # Categories that group controls (1:N)
    │
    └── anecdotes_control    # Controls within a framework (1:N)
            │
            ├── anecdotes_control_implementation  # How the control is implemented (1:1)
            │
            └── anecdotes_mapping_control_requirement  # Links to requirements (M:N)
                    │
                    └── anecdotes_requirement  # Standalone requirements (shared)
                            │
                            ├── anecdotes_requirement_view  # Views scoped beneath a requirement
                            │
                            ├── anecdotes_mapping_requirement_evidence_scope  # Evidence scoped to a framework or control
                            │
                            └── anecdotes_mapping_requirement_evidence  # Links to evidence (M:N)
                                    │
                                    └── evidence  # Collected data (anecdotes_evidences data source)
                                            │
                                            ├── anecdotes_evidence_view  # Filtered views of an evidence (1:N)
                                            │
                                            └── anecdotes_analysis_rule  # Rules evaluated against an evidence (1:N)

anecdotes_playbook           # Event- or schedule-driven automation
    │
    └── step                 # One or more steps, nested in the playbook (1:N)

Account administration (independent of the compliance hierarchy):

anecdotes_role                # Custom role
anecdotes_login_settings      # Login methods (one per account)
anecdotes_saml_configuration  # SAML identity provider
anecdotes_scim_api_key        # API key for SCIM provisioning
` + "```" + `

## Key Concepts

- **Framework Folder**: A folder that groups frameworks
- **Framework**: A compliance standard container (e.g., SOC2, ISO 27001)
- **Control**: A prescriptive statement of what should be implemented
- **Control Category**: A group of controls within a framework; every control belongs to one
- **Control Implementation**: How a control is implemented. Managed with ` + "`anecdotes_control_implementation`" + ` on any control, including controls provided with a framework
- **Requirement**: An operational action that enforces controls (can be shared across frameworks)
- **Requirement View**: A requirement scoped beneath a parent requirement, letting the same content apply per control or framework without duplicating it
- **Control-Requirement Link**: The M:N relationship enabling cross-mapping
- **Evidence Scope**: Evidence that counts for a requirement only within one framework or control, or is excluded there
- **Evidence**: Data collected from a connected service, read through the ` + "`anecdotes_evidences`" + ` data source
- **Evidence View**: A saved, filtered view of one evidence, managed with ` + "`anecdotes_evidence_view`" + `. A view's id is an evidence id, so it is linked to a requirement like any evidence
- **Analysis Rule**: A query evaluated against one evidence's collected data, raising a gap or a warning on the rows it matches. Rules the account authors are managed with ` + "`anecdotes_analysis_rule`" + `; the rules shipped with the platform are read-only
- **Playbook**: An automation that runs one or more steps when a platform event fires or on a schedule
- **Account administration**: Custom roles, login methods, SAML identity providers and SCIM API keys, managed with ` + "`anecdotes_role`" + `, ` + "`anecdotes_login_settings`" + `, ` + "`anecdotes_saml_configuration`" + ` and ` + "`anecdotes_scim_api_key`" + `. They are independent of the compliance hierarchy

## Authentication

Generate an API token from the Anecdotes platform:

1. Log into Anecdotes as an Admin user
2. Navigate to **Administration → API Tokens**
3. Create a new token with the **Admin** role
4. Copy the token and store it securely

The API key is exchanged for a JWT Bearer token (valid for 60 minutes, auto-refreshed).

> **Note:** The exchange happens when the provider is configured, so ` + "`terraform plan`" + `
> and ` + "`terraform apply`" + ` require network access to the Anecdotes API and valid
> credentials even when no changes are planned. ` + "`terraform validate`" + ` works offline.

## Request Identification

Every request the provider sends carries a ` + "`User-Agent`" + ` header identifying the
provider version, the Terraform CLI version, and the Go runtime/platform, for example:

` + "```" + `
terraform-provider-anecdotes/1.3.0 (+https://github.com/anecdotes-ai/terraform-provider-anecdotes) Terraform/1.9.0 go1.26.11 darwin/arm64
` + "```" + `

This carries no credential or customer-identifying data — it only helps Anecdotes support
correlate a report to the exact build that produced it.

## Support

This provider requires an active Anecdotes customer account, and support is provided
through that account. For assistance, see the [Anecdotes Help Center](https://help.anecdotes.ai/) or
[open a support ticket](https://anecdotes.zendesk.com/hc/en-us/requests/new).

[GitHub issues](https://github.com/anecdotes-ai/terraform-provider-anecdotes/issues) are welcome for bugs and feature requests, but aren't a substitute for a support ticket.

Example usage is generated from ` + "`examples/provider/provider.tf`" + `.
`,
		Attributes: map[string]schema.Attribute{
			"api_key": schema.StringAttribute{
				Description:         "The Anecdotes API key for authentication. Can also be set via ANECDOTES_API_KEY environment variable.",
				MarkdownDescription: "The Anecdotes API key for authentication. Can also be set via `ANECDOTES_API_KEY` environment variable.",
				Optional:            true,
				Sensitive:           true,
			},
			"api_url": schema.StringAttribute{
				Description:         "The Anecdotes API base URL. Must use https; plain http is accepted only for localhost (for use with a local mock). Defaults to https://api.anecdotes.ai. Can also be set via ANECDOTES_API_URL environment variable.",
				MarkdownDescription: "The Anecdotes API base URL. Must use `https`; plain `http` is accepted only for `localhost` (for use with a local mock). Defaults to `https://api.anecdotes.ai`. Can also be set via the `ANECDOTES_API_URL` environment variable.",
				Optional:            true,
				Validators: []validator.String{
					requireHTTPSURL(),
				},
			},
		},
	}
}

func (p *AnecdotesProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config AnecdotesProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Values that are not known until apply cannot configure a client.
	if config.APIKey.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("api_key"),
			"Unknown API Key",
			"The Anecdotes API key is not known until apply, so the provider cannot "+
				"authenticate yet. Apply the resource it depends on first, set the value "+
				"statically, or use the ANECDOTES_API_KEY environment variable.",
		)
	}
	if config.APIURL.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("api_url"),
			"Unknown API URL",
			"The Anecdotes API URL is not known until apply. Apply the resource it "+
				"depends on first, set the value statically, or use the ANECDOTES_API_URL "+
				"environment variable.",
		)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	// Get API key from config or environment variable
	apiKey := config.APIKey.ValueString()
	if config.APIKey.IsNull() || apiKey == "" {
		apiKey = os.Getenv("ANECDOTES_API_KEY")
	}

	if apiKey == "" {
		resp.Diagnostics.AddError(
			"Missing API Key",
			"The Anecdotes API key is required. Set it in the provider configuration "+
				"or via the ANECDOTES_API_KEY environment variable.",
		)
		return
	}

	// Get API base URL from config or environment variable, with default fallback
	apiURL := config.APIURL.ValueString()
	if config.APIURL.IsNull() || apiURL == "" {
		apiURL = os.Getenv("ANECDOTES_API_URL")
	}
	if apiURL == "" {
		apiURL = "https://api.anecdotes.ai"
	}

	// The environment variable bypasses schema validation, so the resolved URL is
	// checked here as well.
	if summary, detail := checkAPIURL(apiURL); summary != "" {
		resp.Diagnostics.AddError(summary, detail)
		return
	}

	// Create API client
	userAgent := client.UserAgent(p.version, req.TerraformVersion)
	apiClient, err := client.NewAnecdotesClient(ctx, apiKey, apiURL, userAgent)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Create Anecdotes API Client",
			"An unexpected error occurred when creating the Anecdotes API client. "+
				"If the error is not clear, please contact Anecdotes support.\n\n"+
				"Error: "+err.Error(),
		)
		return
	}

	// Make the client available to resources and data sources
	resp.DataSourceData = apiClient
	resp.ResourceData = apiClient
}

func (p *AnecdotesProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewFrameworkFolderResource,
		NewFrameworkResource,
		NewControlCategoryResource,
		NewControlResource,
		NewControlImplementationResource,
		NewMappingControlRequirementResource,
		NewRequirementResource,
		NewRequirementViewResource,
		NewEvidenceViewResource,
		NewMappingRequirementEvidenceResource,
		NewMappingRequirementEvidenceScopeResource,
		NewLoginSettingsResource,
		NewScimApiKeyResource,
		NewRoleResource,
		NewSamlConfigurationResource,
		NewAnalysisRuleResource,
		NewPlaybookResource,
	}
}

func (p *AnecdotesProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewFrameworkDataSource,
		NewFrameworksDataSource,
		NewControlDataSource,
		NewControlsDataSource,
		NewControlCategoryDataSource,
		NewControlCategoriesDataSource,
		NewRequirementDataSource,
		NewRequirementsDataSource,
		NewFrameworkFolderDataSource,
		NewFrameworkFoldersDataSource,
		NewEvidencesDataSource,
		NewRoleDataSource,
		NewRolesDataSource,
		NewAnalysisRuleDataSource,
		NewAnalysisRulesDataSource,
		NewEvidenceViewDataSource,
		NewEvidenceViewsDataSource,
		NewPlaybookLibraryDataSource,
		NewPlaybookActionLibraryDataSource,
	}
}
