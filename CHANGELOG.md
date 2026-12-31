# Changelog

All notable changes to this provider will be documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.0.0/).
This project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

---

## Versioning policy

| Change type | Version bump | Example |
|---|---|---|
| New resources or data sources, new required attributes | **Minor** `1.X.0` | Adding a new data source |
| Backward-incompatible schema changes, renamed/removed attributes | **Major** `X.0.0` | Renaming `framework_id` → `parent_id` |
| Bug fixes, non-breaking attribute additions, documentation updates | **Patch** `1.0.X` | Fixing a retry bug |

The provider reaches `1.0.0` upon first publication to the Terraform Registry,
signalling a stable public API. Any breaking change after that point increments
the major version.

---

## [Unreleased]

### Fixed

- A create or update (POST or PATCH) is no longer sent a second time when the
  connection fails after the request was sent, for example on a timeout or a
  reset connection. The first request may already have been applied, so a
  second create could fail with "name already exists" and leave the object it
  created outside Terraform state. The provider now reports that the outcome
  is unknown and what to do next: for a create, check for the object and import
  or delete it. A request whose connection could not be opened at all is still
  retried, as are reads, PUT and DELETE.

## [1.4.0] - 2026-12-15

### Added

- `anecdotes_evidence_view` resource for managing evidence views: a saved,
  filtered view of one evidence. It manages the view's name, description and
  filter (a simple condition, or an extended one with column manipulations), and
  the analysis rules and service instances the view applies to.
  A view is itself an evidence, so its `evidence_id` links to a requirement with
  `anecdotes_mapping_requirement_evidence`.
- `anecdotes_evidence_view` and `anecdotes_evidence_views` data sources for
  looking up one view or listing the views of an evidence, including views
  created in the application, with their simple and extended filters.
- `evidence_scopes` on the `anecdotes_requirement` and `anecdotes_requirements`
  data sources: the requirement's evidence scopes, with the scope, scope type,
  evidence and whether it is excluded. Use it to build import IDs for
  `anecdotes_mapping_requirement_evidence_scope`.

### Security

- Build with Go 1.26.12 and `golang.org/x/net` v0.64.0. Go 1.26.12 fixes known
  vulnerabilities in `net/http` that `govulncheck` reported as reachable from
  the provider, and `golang.org/x/net` v0.64.0 fixes the related issues in that
  module.

## [1.3.0] - 2026-11-17

### Added

- `anecdotes_control_implementation` resource for managing how a control is
  implemented. It works on any control, including controls provided with a
  framework, and manages only the implementation text: destroying it clears the
  text and leaves the control in place. A control that already has
  implementation text must be imported before it can be managed. Use one
  resource per control; a second resource on the same control in one
  configuration is refused.
- `control_implementation` on the `anecdotes_control` and `anecdotes_controls`
  data sources.
- `anecdotes_mapping_requirement_evidence_scope` resource for scoping evidence
  on a requirement to one framework or one control, or excluding it there.

### Fixed

- The combined example walkthrough no longer sets `tags` on
  `anecdotes_control`, which the resource does not support, so the walkthrough
  passes `terraform validate` again.
- The provider documentation's resource model now lists every resource,
  including framework folders, control categories and the account
  administration resources.
- The `anecdotes_mapping_requirement_evidence` documentation no longer advises
  sequencing links to the same requirement with `depends_on`. The provider
  applies them one at a time.

### Security

- Build with Go 1.26.11 and `golang.org/x/net` v0.62.0. Both fix known
  vulnerabilities, in the Go standard library (`net/http`, `crypto/x509` and
  `net/textproto`) and in `golang.org/x/net`, that `govulncheck` reported as
  reachable from the provider. Building the provider from source now requires
  Go 1.26 or later.

---

## [1.2.0] - 2026-09-14

### Added

- `anecdotes_analysis_rule` resource for managing the analysis rules an account
  authors: a query evaluated against one evidence's collected data, raising a
  gap or a warning on the rows it matches. Covers the full lifecycle including
  `rule_state`, which the platform applies through a separate call. Rules
  shipped with the platform are read-only and cannot be managed.
- `anecdotes_analysis_rule` and `anecdotes_analysis_rules` data sources for
  looking up a single rule or listing rules, filterable by evidence, origin,
  state and type. Deleted rules are archived rather than removed and are
  excluded unless `include_archived` is set.
- `service_instance_ids` on the `anecdotes_evidences` data source, reporting the
  service instances that collected an evidence. These are the values an analysis
  rule's `account_scoping_list` is expressed in.
- `anecdotes_playbook` resource for managing automations that run one or more
  steps when a platform event fires or on a schedule. Steps are configured as a
  nested list; a step can be chained to another by pointing its `trigger_event`
  at that step's `step_id`. Steps can be edited in place, but a change to which
  steps a playbook has replaces the playbook, as does removing a schedule.
- `anecdotes_playbook_library` data source listing the trigger events a playbook
  step can subscribe to, filterable by category and availability.
- `anecdotes_playbook_action_library` data source listing the actions a playbook
  step can perform.
- Resources:
  - `anecdotes_role` — tenant-scoped custom RBAC role (full create, read, update,
    delete, and import support).
  - `anecdotes_login_settings` — the tenant's Login Methods settings (singleton;
    no import, since there is nothing to identify by ID).
  - `anecdotes_saml_configuration` — SAML 2.0 identity provider configuration
    (full create, read, update, delete, and import support).
  - `anecdotes_scim_api_key` — API key scoped to SCIM provisioning (create,
    read, delete, and import; no update — there is no update endpoint).
- Data sources:
  - `anecdotes_role` and `anecdotes_roles` — look up one role, or list every
    role visible to the tenant (built-in global roles plus tenant-specific
    custom roles).

### Fixed

- Creating a control or a control category no longer records an empty id when
  the API answers with a body that parses but carries no id. The control
  reports the failure, and the category is recovered by name.

---

## [1.1.1] - 2026-08-30

### Changed

- Every API request now sends a `User-Agent` header identifying the provider
  version, Terraform CLI version, and Go runtime/platform (for example,
  `terraform-provider-anecdotes/1.1.1 (+https://github.com/anecdotes-ai/terraform-provider-anecdotes)
  Terraform/1.9.0 go1.25.13 darwin/arm64`), so a support report can be
  correlated to the exact build that produced it. It carries no credential or
  customer-identifying data.

## [1.1.0] - 2026-08-26

### Added

- `anecdotes_requirement_view` resource: manages a Requirement View, a
  requirement scoped beneath a parent requirement (`parent_id`, immutable),
  with its own `view_name`, `category`, and `owners`. Supports create, read,
  update, delete, and import.
- `parent_id` and `view_name` attributes on the `anecdotes_requirement` and
  `anecdotes_requirements` data sources, to reveal whether a looked-up
  requirement is a Requirement View.

### Fixed

- `anecdotes_requirement` now rejects a Requirement View's id, mirroring the
  existing check in `anecdotes_requirement_view` against a standalone
  requirement's id. Previously importing a view under `anecdotes_requirement`
  silently succeeded and misrepresented the object.

## [1.0.0]

Initial public release of the Anecdotes Terraform Provider, covering the core
compliance surface of the Anecdotes GRC platform.

### Added

- Provider configuration with `api_key` and `api_url` attributes, backed by the
  `ANECDOTES_API_KEY` and `ANECDOTES_API_URL` environment variables. The API key
  is exchanged for a short-lived bearer token that is refreshed automatically.
  The base URL must use `https` — plain `http` is accepted only for localhost, so
  a long-lived credential is never sent in clear text — and the provider does not
  follow redirects, so it cannot be forwarded to another host.
- Resources:
  - `anecdotes_framework`
  - `anecdotes_framework_folder`
  - `anecdotes_control`
  - `anecdotes_control_category`
  - `anecdotes_requirement`
  - `anecdotes_mapping_control_requirement`
  - `anecdotes_mapping_requirement_evidence`
- Data sources:
  - `anecdotes_framework` and `anecdotes_frameworks`
  - `anecdotes_control` and `anecdotes_controls`
  - `anecdotes_control_category` and `anecdotes_control_categories`
  - `anecdotes_requirement` and `anecdotes_requirements`
  - `anecdotes_framework_folder` and `anecdotes_framework_folders`
  - `anecdotes_evidences` (read-only)
- Full create, read, update, delete, and import support for the resources above
  (the two mapping resources support create, read, delete, and import).
- Plan-time validation of enumerated attributes (control maturity level,
  requirement category, framework auditor visibility, and data-source filters),
  and typed, redacted API error handling.
- Generated documentation for every resource and data source, runnable examples,
  and guides for drift and field ownership, local development, testing, and
  known limitations.
