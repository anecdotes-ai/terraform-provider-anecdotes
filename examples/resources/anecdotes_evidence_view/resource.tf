# The evidence the views filter. Views are created beneath a parent evidence,
# so read one from the anecdotes_evidences data source.
data "anecdotes_evidences" "issues" {
  service_id    = "wiz"
  name_contains = "Issues"
}

locals {
  issues_evidence_id = data.anecdotes_evidences.issues.evidences[0].evidence_id
}

# Each view carries a filter on a column of the evidence's table. Operators
# include Is, IsIn, IsNotIn, Contains and StartsWith. See the Known Limitations
# guide for what is and is not checked in a filter.
resource "anecdotes_evidence_view" "high" {
  parent_id        = local.issues_evidence_id
  view_name        = "Issues - High severity"
  view_description = "High severity issues"

  filter_json = jsonencode({
    left     = "Severity"
    operator = "Is"
    right    = "High"
  })
}

resource "anecdotes_evidence_view" "critical" {
  parent_id = local.issues_evidence_id
  view_name = "Issues - Critical severity"

  filter_json = jsonencode({
    left     = "Severity"
    operator = "IsIn"
    right    = ["Critical"]
  })
}

resource "anecdotes_requirement" "high_issues" {
  name     = "High severity issues are triaged"
  category = "Custom Requirements"
}

resource "anecdotes_requirement" "critical_issues" {
  name     = "Critical severity issues are fixed"
  category = "Custom Requirements"
}

# A view's id is an evidence id, so each requirement links to its own view.
resource "anecdotes_mapping_requirement_evidence" "high_issues" {
  requirement_id = anecdotes_requirement.high_issues.requirement_id
  evidence_id    = anecdotes_evidence_view.high.evidence_id
}

resource "anecdotes_mapping_requirement_evidence" "critical_issues" {
  requirement_id = anecdotes_requirement.critical_issues.requirement_id
  evidence_id    = anecdotes_evidence_view.critical.evidence_id
}
