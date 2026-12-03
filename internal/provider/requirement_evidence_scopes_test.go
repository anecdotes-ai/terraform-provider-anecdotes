// Copyright (c) Anecdotes AI
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"github.com/anecdotes-ai/terraform-provider-anecdotes/internal/client"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// testCheckEvidenceScopesMatchAPI compares the evidence_scopes list at prefix
// with the scopes read from the requirement endpoint, entry by entry and in
// order.
func testCheckEvidenceScopesMatchAPI(t *testing.T, addr, prefix, requirementAddr string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		requirementID, err := stateAttr(s, requirementAddr, "requirement_id")
		if err != nil {
			return err
		}
		req, err := testAccNewClient(t).GetRequirement(context.Background(), requirementID)
		if err != nil {
			return fmt.Errorf("reading requirement %s: %w", requirementID, err)
		}
		want := req.EvidenceScopes()
		rs, ok := s.RootModule().Resources[addr]
		if !ok {
			return fmt.Errorf("%s not found in state", addr)
		}
		a := rs.Primary.Attributes
		if got := a[prefix+".#"]; got != strconv.Itoa(len(want)) {
			return fmt.Errorf("%s: %s.# = %q, the platform has %d entries", addr, prefix, got, len(want))
		}
		for i, e := range want {
			p := fmt.Sprintf("%s.%d.", prefix, i)
			for attr, value := range map[string]string{
				"scope_id":    e.ScopeID,
				"scope_type":  e.ScopeType,
				"evidence_id": e.EvidenceID,
				"excluded":    strconv.FormatBool(!e.Included),
			} {
				if a[p+attr] != value {
					return fmt.Errorf("%s: %s%s = %q, the platform has %q", addr, p, attr, a[p+attr], value)
				}
			}
		}
		return nil
	}
}

// TestAccRequirementDataSources_evidenceScopes reads a requirement with a
// framework and a control scope, and one with none, through both requirement
// data sources, then reads them again after a scope is added outside Terraform.
func TestAccRequirementDataSources_evidenceScopes(t *testing.T) {
	const outsideScopeID = "control_outside_terraform"
	emptyName := randomName("req-noscope")
	scopedName := randomName("req-scoped")
	const (
		single      = "data.anecdotes_requirement.scoped"
		singleEmpty = "data.anecdotes_requirement.empty"
		list        = "data.anecdotes_requirements.scoped"
		listEmpty   = "data.anecdotes_requirements.empty"
	)
	config := testAccControlConfig(randomName("fw-scopes"), randomName("cat-scopes"), randomName("ctrl-scopes")) +
		testAccRequirementConfig(scopedName) +
		testAccEvidenceScopeFrameworkConfig(true) +
		testAccEvidenceScopeControlConfig() + fmt.Sprintf(`
resource "anecdotes_requirement" "empty" {
  name        = %q
  description = "Acceptance test requirement"
  category    = "Custom Requirements"
}

data "anecdotes_requirement" "scoped" {
  requirement_id = anecdotes_requirement.test.requirement_id
  depends_on     = [anecdotes_mapping_requirement_evidence_scope.test, anecdotes_mapping_requirement_evidence_scope.control]
}

data "anecdotes_requirement" "empty" {
  requirement_id = anecdotes_requirement.empty.requirement_id
}

data "anecdotes_requirements" "scoped" {
  name_contains    = anecdotes_requirement.test.name
  include_unlinked = true
  depends_on       = [anecdotes_mapping_requirement_evidence_scope.test, anecdotes_mapping_requirement_evidence_scope.control]
}

data "anecdotes_requirements" "empty" {
  name_contains    = anecdotes_requirement.empty.name
  include_unlinked = true
}`, emptyName)
	// Set by the first step's checks, used to add a scope outside Terraform.
	var scopedRequirementID string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccEvidencePreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) (err error) {
						scopedRequirementID, err = stateAttr(s, "anecdotes_requirement.test", "requirement_id")
						return err
					},
					resource.TestCheckResourceAttr(single, "evidence_scopes.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(single, "evidence_scopes.*", map[string]string{
						"scope_type":  "framework",
						"evidence_id": testAccEvidenceID(),
						"excluded":    "true",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(single, "evidence_scopes.*", map[string]string{
						"scope_type":  "control",
						"evidence_id": testAccEvidenceID(),
						"excluded":    "false",
					}),
					// Sorted by scope_id: control IDs sort before framework IDs.
					resource.TestCheckResourceAttrPair(single, "evidence_scopes.0.scope_id", "anecdotes_control.test", "control_id"),
					resource.TestCheckResourceAttr(single, "evidence_scopes.0.scope_type", "control"),
					resource.TestCheckResourceAttrPair(single, "evidence_scopes.1.scope_id", "anecdotes_framework.test", "framework_id"),
					resource.TestCheckResourceAttr(single, "evidence_scopes.1.scope_type", "framework"),
					testCheckEvidenceScopesMatchAPI(t, single, "evidence_scopes", "anecdotes_requirement.test"),

					resource.TestCheckResourceAttr(list, "requirements.#", "1"),
					testCheckEvidenceScopesMatchAPI(t, list, "requirements.0.evidence_scopes", "anecdotes_requirement.test"),

					resource.TestCheckResourceAttr(singleEmpty, "evidence_scopes.#", "0"),
					resource.TestCheckResourceAttr(listEmpty, "requirements.#", "1"),
					resource.TestCheckResourceAttr(listEmpty, "requirements.0.evidence_scopes.#", "0"),
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(singleEmpty, tfjsonpath.New("evidence_scopes"), knownvalue.ListExact([]knownvalue.Check{})),
					statecheck.ExpectKnownValue(listEmpty, tfjsonpath.New("requirements").AtSliceIndex(0).AtMapKey("evidence_scopes"), knownvalue.ListExact([]knownvalue.Check{})),
				},
			},
			{
				// A scope added outside Terraform is listed by both data sources.
				PreConfig: func() {
					err := testAccNewClient(t).CreateRequirementEvidenceScope(context.Background(),
						scopedRequirementID, outsideScopeID, client.EvidenceScopeControl, testAccEvidenceID(), true)
					if err != nil {
						t.Fatalf("adding a scope outside Terraform: %v", err)
					}
				},
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(single, "evidence_scopes.#", "3"),
					resource.TestCheckTypeSetElemNestedAttrs(single, "evidence_scopes.*", map[string]string{
						"scope_id":    outsideScopeID,
						"scope_type":  "control",
						"evidence_id": testAccEvidenceID(),
						"excluded":    "false",
					}),
					testCheckEvidenceScopesMatchAPI(t, single, "evidence_scopes", "anecdotes_requirement.test"),
					resource.TestCheckResourceAttr(list, "requirements.0.evidence_scopes.#", "3"),
					testCheckEvidenceScopesMatchAPI(t, list, "requirements.0.evidence_scopes", "anecdotes_requirement.test"),
				),
			},
		},
	})
}
