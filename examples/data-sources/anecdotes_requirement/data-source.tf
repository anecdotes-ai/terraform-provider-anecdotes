data "anecdotes_requirement" "access_review" {
  requirement_id = "requirement_12345"
}

output "requirement_name" {
  value = data.anecdotes_requirement.access_review.name
}

# Import IDs for the requirement's existing evidence scopes, for
# anecdotes_mapping_requirement_evidence_scope.
output "evidence_scope_import_ids" {
  value = [
    for s in data.anecdotes_requirement.access_review.evidence_scopes :
    "${data.anecdotes_requirement.access_review.requirement_id}/${s.scope_id}/${s.evidence_id}"
  ]
}
