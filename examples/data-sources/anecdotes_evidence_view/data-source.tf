data "anecdotes_evidence_view" "example" {
  evidence_id = "1234567890_view_9876543210"
}

output "view_filter" {
  value = data.anecdotes_evidence_view.example.filter_json
}
