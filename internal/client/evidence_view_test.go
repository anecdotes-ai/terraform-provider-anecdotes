// Copyright (c) Anecdotes AI
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const evidenceViewJSON = `{"view_id":"p1_view_1","view_name":"V","evidence_parent_id":"p1","description":null,` +
	`"filter_aql":null,"filter_aql_ext":null,"rule_ids":[],"excluded_service_instance_ids":[],"rules_columns_ids":[]}`

// evidenceViewServer answers token exchanges itself and hands every other
// request to handler.
func evidenceViewServer(t *testing.T, handler http.HandlerFunc) *AnecdotesClient {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/apikey/exchange") {
			_, _ = w.Write([]byte("test-token"))
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return newTestClient(t, srv)
}

// An update is partial on the platform: a field left out is untouched and a
// null is ignored, so a clear has to be spelled as an empty value and a filter
// must be absent unless it is meant.
func TestUpdateEvidenceView_Payload(t *testing.T) {
	tests := []struct {
		name       string
		req        EvidenceViewUpdateRequest
		wantKeys   []string
		absentKeys []string
		wantValues map[string]string
	}{
		{
			name: "empty values clear and are sent",
			req: EvidenceViewUpdateRequest{
				ViewName:                   "V",
				ViewDescription:            "",
				RuleIDs:                    []string{},
				RulesColumnsIDs:            []string{},
				ExcludedServiceInstanceIDs: []string{},
			},
			wantKeys: []string{"view_name", "view_description", "rule_ids", "rules_columns_ids", "excluded_service_instance_ids"},
			wantValues: map[string]string{
				"view_description": `""`, "rule_ids": `[]`, "rules_columns_ids": `[]`, "excluded_service_instance_ids": `[]`,
			},
			absentKeys: []string{"filter_aql", "filter_aql_ext"},
		},
		{
			name: "a filter is sent verbatim",
			req: EvidenceViewUpdateRequest{
				ViewName: "V", RuleIDs: []string{}, RulesColumnsIDs: []string{}, ExcludedServiceInstanceIDs: []string{},
				FilterAQL: json.RawMessage(`{"left":"a","operator":"Is","right":"b"}`),
			},
			wantKeys:   []string{"filter_aql"},
			wantValues: map[string]string{"filter_aql": `{"left":"a","operator":"Is","right":"b"}`},
			absentKeys: []string{"filter_aql_ext"},
		},
		{
			name: "an empty object clears a filter",
			req: EvidenceViewUpdateRequest{
				ViewName: "V", RuleIDs: []string{}, RulesColumnsIDs: []string{}, ExcludedServiceInstanceIDs: []string{},
				FilterAQL: json.RawMessage(`{}`),
			},
			wantValues: map[string]string{"filter_aql": `{}`},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var patched map[string]json.RawMessage
			c := evidenceViewServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "PATCH" {
					body, _ := io.ReadAll(r.Body)
					_ = json.Unmarshal(body, &patched)
				}
				_, _ = w.Write([]byte(evidenceViewJSON))
			})

			if _, err := c.UpdateEvidenceView(context.Background(), "p1_view_1", &tc.req); err != nil {
				t.Fatalf("UpdateEvidenceView: %v", err)
			}
			for _, key := range tc.wantKeys {
				if _, ok := patched[key]; !ok {
					t.Errorf("payload is missing %q: %v", key, patched)
				}
			}
			for _, key := range tc.absentKeys {
				if _, ok := patched[key]; ok {
					t.Errorf("payload carries %q and must not: %s", key, patched[key])
				}
			}
			for key, want := range tc.wantValues {
				if got := string(patched[key]); got != want {
					t.Errorf("payload %q = %s, want %s", key, got, want)
				}
			}
		})
	}
}

// The create request names the description view_description, which the
// response then reports as description.
func TestCreateEvidenceView_PayloadAndResponse(t *testing.T) {
	var posted map[string]interface{}
	c := evidenceViewServer(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &posted)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"view_id":"p1_view_1","view_name":"V","evidence_parent_id":"p1","description":"d",` +
			`"filter_aql":{"left":"a","operator":"Is","right":"b"},"filter_aql_ext":null,` +
			`"rule_ids":["r1"],"excluded_service_instance_ids":[],"rules_columns_ids":["r1"]}`))
	})

	view, err := c.CreateEvidenceView(context.Background(), &EvidenceViewCreateRequest{
		ViewName: "V", EvidenceParentID: "p1", ViewDescription: "d",
		FilterAQL: json.RawMessage(`{"left":"a","operator":"Is","right":"b"}`),
		RuleIDs:   []string{"r1"}, RulesColumnsIDs: []string{"r1"},
	})
	if err != nil {
		t.Fatalf("CreateEvidenceView: %v", err)
	}
	if posted["view_description"] != "d" || posted["evidence_parent_id"] != "p1" {
		t.Errorf("unexpected create payload: %v", posted)
	}
	if view.Description != "d" || view.ViewID != "p1_view_1" || len(view.RulesColumnsIDs) != 1 {
		t.Errorf("response not mapped: %+v", view)
	}
	if string(view.FilterAQLExt) != "null" {
		t.Errorf("an unset filter should read as null, got %q", view.FilterAQLExt)
	}
}

func TestGetEvidenceView_MissingIsNotFound(t *testing.T) {
	c := evidenceViewServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"detail":"Evidence view not found"}`))
	})
	if _, err := c.GetEvidenceView(context.Background(), "gone"); !IsNotFound(err) {
		t.Errorf("a missing view should satisfy IsNotFound, got: %v", err)
	}
}

// The platform answers a delete of a missing view with a 400. A delete must
// treat that as already gone, but a 400 for a view that still exists is a real
// failure and must not be hidden.
func TestDeleteEvidenceView_BadRequestIsConfirmedByARead(t *testing.T) {
	t.Run("view is gone", func(t *testing.T) {
		c := evidenceViewServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "DELETE" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"detail":"Evidence view not found"}`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"detail":"Evidence view not found"}`))
		})
		if err := c.DeleteEvidenceView(context.Background(), "gone"); !IsNotFound(err) {
			t.Errorf("want a not-found error, got: %v", err)
		}
	})

	t.Run("view still exists", func(t *testing.T) {
		c := evidenceViewServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "DELETE" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"detail":"cannot delete"}`))
				return
			}
			_, _ = w.Write([]byte(evidenceViewJSON))
		})
		err := c.DeleteEvidenceView(context.Background(), "p1_view_1")
		if err == nil || IsNotFound(err) {
			t.Errorf("want the delete failure to be reported, got: %v", err)
		}
	})
}
