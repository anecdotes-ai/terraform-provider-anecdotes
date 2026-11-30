# Anecdotes Terraform Provider

Manage the [Anecdotes](https://anecdotes.ai) GRC (Governance, Risk & Compliance)
compliance program as Infrastructure as Code.

**17 resources** | **19 data sources** | Full create, read, update, delete, and import

---

## Quick Start

### 1. Configure the provider

```hcl
terraform {
  required_providers {
    anecdotes = {
      source  = "anecdotes-ai/anecdotes"
      version = "~> 1.0"
    }
  }
}

provider "anecdotes" {
  api_key = var.anecdotes_api_key # or set the ANECDOTES_API_KEY environment variable
}
```

### 2. Get your API key

1. Log into Anecdotes as an Admin.
2. Go to **Administration > API Tokens**.
3. Create a token with the **Admin** role.

```bash
export ANECDOTES_API_KEY="your-api-key-here"
```

> **Authentication & secrets**
> - **Prefer the `ANECDOTES_API_KEY` environment variable** over hardcoding `api_key` in `.tf` files.
> - The `api_key` attribute is marked `Sensitive`, so it is redacted from plan and apply output. Provider configuration is not written to state, but a sensitive value taken from a variable is recorded in the **plan file** — treat saved plans as secrets.
> - **Protect your state backend** for a different reason: the data sources write what they read into state. `anecdotes_evidences` in particular records your evidence inventory — names, URLs and service identifiers — for every match. Use an encrypted backend with access control.
> - **Never commit API keys, tokens, or `*.tfvars` files** containing secrets. This repository's `.gitignore` excludes `.env`, `*.env`, and `*.tfvars`.
> - Each user supplies **their own** API key; keys are not bundled with the provider.
> - The provider authenticates when it is configured, so `terraform plan` and
>   `terraform apply` need network access and valid credentials even for no-op
>   plans. `terraform validate` works offline.

The API base URL must use `https` — the API key is sent on the first request of every
session, so a plaintext URL would put a long-lived credential on the wire. Plain `http` is
accepted only for `localhost`, for use with a local mock. The provider also refuses to
follow redirects, so a credential cannot be forwarded to another host.

The API base URL defaults to `https://api.anecdotes.ai` and can be overridden with
the `api_url` attribute or the `ANECDOTES_API_URL` environment variable.

### 3. Apply

```bash
terraform init
terraform plan
terraform apply
```

---

## Resource Model

```
anecdotes_framework_folder        # Folder that groups frameworks
    │
    └── anecdotes_framework        # Compliance standard (SOC 2, ISO 27001, ...)
            │
            ├── anecdotes_control_category   # Grouping of controls in a framework
            │
            └── anecdotes_control            # Control within a framework
                    │
                    └── anecdotes_mapping_control_requirement  # Links a control to requirements (M:N)
                            │
                            └── anecdotes_requirement           # Operational requirement (shared across frameworks)
                                    │
                                    ├── anecdotes_requirement_view              # Requirement scoped beneath a parent requirement
                                    │
                                    ├── anecdotes_mapping_requirement_evidence_scope  # Evidence scoped to a framework or control
                                    │
                                    └── anecdotes_mapping_requirement_evidence  # Links a requirement to evidence
                                            │
                                            └── evidence                        # Collected data (anecdotes_evidences data source)
                                                    │
                                                    └── anecdotes_analysis_rule # Query evaluated against one evidence (1:N)

anecdotes_playbook                # Event- or schedule-driven automation
    │
    └── step                       # One or more steps, nested in the playbook (1:N)
```

- **Framework** — a compliance standard container (for example SOC 2, ISO 27001).
- **Framework folder** — a container that groups frameworks. Every framework belongs to one.
- **Control** — a prescriptive statement of what should be implemented, grouped by control category.
- **Requirement** — an operational action that satisfies controls; requirements can be shared across frameworks.
- **Requirement view** — a requirement scoped beneath a parent requirement, letting the same content apply per control or framework without duplicating it.
- **Evidence** — data collected from a connected service, read through the `anecdotes_evidences` data source.
- **Evidence view** — a saved, filtered view of one evidence, so different requirements can rely on different slices of it.
- **Analysis rule** — a query evaluated against one evidence's collected data, raising a gap or a warning on the rows it matches.
- **Mappings** — the M:N links between controls and requirements, and between requirements and evidence.
- **Playbook** — an automation that runs one or more steps when a platform event fires or on a schedule.

Administration and Settings resources (below) are independent of this hierarchy —
they configure tenant-level account settings rather than compliance content.

---

## Resources

| Resource | Description |
|----------|-------------|
| `anecdotes_framework` | A compliance framework. |
| `anecdotes_framework_folder` | A folder that groups frameworks. |
| `anecdotes_control` | A control within a framework. |
| `anecdotes_control_implementation` | How a control is implemented, on any control. |
| `anecdotes_control_category` | A category grouping controls in a framework. |
| `anecdotes_requirement` | An operational requirement. |
| `anecdotes_mapping_control_requirement` | Links a control to one or more requirements. |
| `anecdotes_requirement_view` | A requirement scoped beneath a parent requirement. |
| `anecdotes_evidence_view` | A saved, filtered view of one evidence. |
| `anecdotes_mapping_requirement_evidence` | Links a requirement to a piece of evidence. |
| `anecdotes_mapping_requirement_evidence_scope` | Scopes evidence on a requirement to one framework or control. |
| `anecdotes_role` | A tenant-scoped custom RBAC role. |
| `anecdotes_login_settings` | The tenant's Login Methods settings (singleton). |
| `anecdotes_saml_configuration` | A SAML 2.0 identity provider configuration. |
| `anecdotes_scim_api_key` | An API key scoped to SCIM provisioning. |
| `anecdotes_analysis_rule` | A query evaluated against one evidence, raising a gap or a warning. |
| `anecdotes_playbook` | An automation that runs steps on a platform event or a schedule. |

## Data Sources

| Data source | Description |
|-------------|-------------|
| `anecdotes_framework` / `anecdotes_frameworks` | Look up one framework, or list frameworks. |
| `anecdotes_control` / `anecdotes_controls` | Look up one control, or list controls in a framework. |
| `anecdotes_control_category` / `anecdotes_control_categories` | Look up one control category, or list them. |
| `anecdotes_requirement` / `anecdotes_requirements` | Look up one requirement, or list requirements. Both report `parent_id` and `view_name`, so a requirement view is read through these rather than through a data source of its own. |
| `anecdotes_framework_folder` / `anecdotes_framework_folders` | Look up one framework folder, or list them. |
| `anecdotes_evidences` | List evidence (read-only). |
| `anecdotes_evidence_view` / `anecdotes_evidence_views` | Look up one evidence view, or list the views of an evidence. |
| `anecdotes_role` / `anecdotes_roles` | Look up one role, or list roles (built-in and custom). |
| `anecdotes_analysis_rule` / `anecdotes_analysis_rules` | Look up one analysis rule, or list them. |
| `anecdotes_playbook_library` | List the trigger events a playbook step can subscribe to. |
| `anecdotes_playbook_action_library` | List the actions a playbook step can perform. |

Per-attribute documentation is generated for every resource and data source under
[`docs/`](docs/).

---

## Examples

Runnable examples live under [`examples/`](examples/): a `provider/` configuration,
one directory per resource and data source, and a combined walkthrough at the top
level (`frameworks.tf`, `controls.tf`, `requirements.tf`, and so on).

---

## Development

### Prerequisites

- Go 1.26+
- Terraform 1.0+ on your PATH

### Build & Test

```bash
make build      # build the provider binary
make test       # unit tests with the race detector (no tenant required)
make testacc    # acceptance tests (TF_ACC=1; requires an Anecdotes tenant)
make lint       # golangci-lint
make vulncheck  # govulncheck against known advisories
make fmt        # gofmt + terraform fmt
make docs       # regenerate docs/ with tfplugindocs
```

See [docs/guides/LOCAL_DEVELOPMENT.md](docs/guides/LOCAL_DEVELOPMENT.md) for local
development setup and [docs/guides/TESTING.md](docs/guides/TESTING.md) for the
testing guide. For provider behavior, see
[docs/guides/DRIFT.md](docs/guides/DRIFT.md) — which attributes Terraform owns and
how to absorb changes made in the Anecdotes application — and
[docs/guides/KNOWN_LIMITATIONS.md](docs/guides/KNOWN_LIMITATIONS.md).

---

## Repository Structure

```
.
├── main.go                     # Provider entry point
├── internal/
│   ├── client/                 # Anecdotes API client
│   └── provider/               # Provider, resources (*_resource.go), data sources (*_data_source.go)
├── examples/                   # Usage examples (also rendered into docs)
├── docs/                       # Generated documentation
├── templates/                  # tfplugindocs guide templates
└── .github/workflows/          # CI (build/lint/format, docs-drift) and release
```

---

## Contributing

Contributions are welcome. Please read [CONTRIBUTING.md](CONTRIBUTING.md) and the
[Code of Conduct](CODE_OF_CONDUCT.md) before opening a pull request. Security issues
should be reported privately as described in [SECURITY.md](SECURITY.md).

## License

This provider is distributed under the [Mozilla Public License 2.0](LICENSE).

## Support

This provider requires an active Anecdotes customer account, and support is provided through that account. For assistance, see the [Anecdotes Help Center](https://help.anecdotes.ai/) or [open a support ticket](https://anecdotes.zendesk.com/hc/en-us/requests/new).

[GitHub issues](https://github.com/anecdotes-ai/terraform-provider-anecdotes/issues) are welcome for bugs and feature requests, but aren't a substitute for a support ticket.