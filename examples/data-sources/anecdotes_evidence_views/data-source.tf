# Every view of one evidence, including views created in the app.
data "anecdotes_evidence_views" "all" {
  parent_evidence_id = "1234567890"
}

# Only the views whose name contains the text, ignoring case.
data "anecdotes_evidence_views" "critical" {
  parent_evidence_id = "1234567890"
  name_contains      = "critical"
}
