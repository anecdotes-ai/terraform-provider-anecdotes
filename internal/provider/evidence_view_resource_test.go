// Copyright (c) Anecdotes AI
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"sort"
	"testing"

	"github.com/anecdotes-ai/terraform-provider-anecdotes/internal/client"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	viewHigh     = `{ left = "severity", operator = "Is", right = "High" }`
	viewCritical = `{ left = "severity", operator = "IsIn", right = ["Critical"] }`
)

// testAccViewParents returns the ids of parent evidences, lowest id first, that
// views can be created beneath. A parent is an evidence that is its own parent.
func testAccViewParents(t *testing.T) []client.Evidence {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1 to run")
	}
	evidences, err := testAccNewClient(t).ListEvidences(context.Background())
	if err != nil {
		t.Fatalf("listing evidences: %v", err)
	}
	var parents []client.Evidence
	for _, e := range evidences {
		if e.EvidenceID == e.EvidenceParentID && !e.EvidenceIsCustom {
			parents = append(parents, e)
		}
	}
	sort.Slice(parents, func(i, j int) bool { return parents[i].EvidenceID < parents[j].EvidenceID })
	if len(parents) < 2 {
		t.Fatalf("the test tenant needs at least two parent evidences, found %d", len(parents))
	}
	return parents
}

// testAccParentWithRules returns a parent evidence and one of its live rules.
func testAccParentWithRules(t *testing.T, parents []client.Evidence) (parentID, ruleID string) {
	t.Helper()
	rules, err := testAccNewClient(t).ListAnalysisRules(context.Background())
	if err != nil {
		t.Fatalf("listing rules: %v", err)
	}
	isParent := map[string]bool{}
	for _, p := range parents {
		isParent[p.EvidenceID] = true
	}
	for _, r := range rules {
		if !r.RuleIsArchived && isParent[r.EvidenceID] {
			return r.EvidenceID, r.RuleID
		}
	}
	t.Skip("no parent evidence with an analysis rule on this tenant")
	return "", ""
}

// testCheckEvidenceViewOnPlatform reads the view straight from the API
// (bypassing Terraform state) and hands it to check.
func testCheckEvidenceViewOnPlatform(t *testing.T, addr string, check func(*client.EvidenceView) error) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := stateAttr(s, addr, "view_id")
		if err != nil {
			return err
		}
		view, err := testAccNewClient(t).GetEvidenceView(context.Background(), id)
		if err != nil {
			return fmt.Errorf("reading evidence view %s: %w", id, err)
		}
		return check(view)
	}
}

// testCheckFilterJSON asserts a state attribute holds the same JSON as want.
func testCheckFilterJSON(addr, attr, want string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith(addr, attr, func(got string) error {
		if !jsonSemanticallyEqual(got, want) {
			return fmt.Errorf("%s = %s, want %s", attr, got, want)
		}
		return nil
	})
}

func testAccEvidenceViewConfig(parentID, name, extra string) string {
	return fmt.Sprintf(`
resource "anecdotes_evidence_view" "test" {
  parent_evidence_id = %q
  view_name          = %q
%s
}`, parentID, name, extra)
}

func TestAccEvidenceViewResource_lifecycleAndImport(t *testing.T) {
	parents := testAccViewParents(t)
	parent := parents[0].EvidenceID
	name := randomName("ev-view")
	renamed := name + "-renamed"
	const addr = "anecdotes_evidence_view.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Create with a filter and a description, and read both back from the API.
				Config: testAccEvidenceViewConfig(parent, name, fmt.Sprintf(`
  view_description = "Acceptance test view"
  filter_json      = jsonencode(%s)`, viewHigh)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(addr, "view_id"),
					resource.TestCheckResourceAttr(addr, "parent_evidence_id", parent),
					resource.TestCheckResourceAttr(addr, "view_name", name),
					resource.TestCheckResourceAttr(addr, "view_description", "Acceptance test view"),
					testCheckFilterJSON(addr, "filter_json", `{"left":"severity","operator":"Is","right":"High"}`),
					resource.TestCheckNoResourceAttr(addr, "filter_ext_json"),
					testCheckEvidenceViewOnPlatform(t, addr, func(v *client.EvidenceView) error {
						if v.ViewName != name || v.Description != "Acceptance test view" || v.EvidenceParentID != parent {
							return fmt.Errorf("platform holds %+v", v)
						}
						if !jsonSemanticallyEqual(string(v.FilterAQL), `{"left":"severity","operator":"Is","right":"High"}`) {
							return fmt.Errorf("platform filter is %s", v.FilterAQL)
						}
						return nil
					}),
				),
			},
			{
				// The applied state settles: no plan noise from the platform's own formatting.
				Config: testAccEvidenceViewConfig(parent, name, fmt.Sprintf(`
  view_description = "Acceptance test view"
  filter_json      = jsonencode(%s)`, viewHigh)),
				PlanOnly: true,
			},
			{
				// Update in place: new name, a list value for the filter, a new description.
				Config: testAccEvidenceViewConfig(parent, renamed, `
  view_description = "Changed"
  filter_json      = jsonencode({ left = "severity", operator = "IsIn", right = ["High", "Critical"] })`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "view_name", renamed),
					resource.TestCheckResourceAttr(addr, "view_description", "Changed"),
					testCheckFilterJSON(addr, "filter_json", `{"left":"severity","operator":"IsIn","right":["High","Critical"]}`),
					testCheckEvidenceViewOnPlatform(t, addr, func(v *client.EvidenceView) error {
						if v.ViewName != renamed || v.Description != "Changed" {
							return fmt.Errorf("platform holds %+v", v)
						}
						return nil
					}),
				),
			},
			{
				// Removing the filter and the description clears both on the platform.
				Config: testAccEvidenceViewConfig(parent, renamed, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "view_description", ""),
					resource.TestCheckNoResourceAttr(addr, "filter_json"),
					testCheckEvidenceViewOnPlatform(t, addr, func(v *client.EvidenceView) error {
						if v.Description != "" || (len(v.FilterAQL) != 0 && string(v.FilterAQL) != "null") {
							return fmt.Errorf("platform still holds a description or filter: %+v", v)
						}
						return nil
					}),
				),
			},
			{
				// A filter can be set again after it was cleared.
				Config: testAccEvidenceViewConfig(parent, renamed, fmt.Sprintf(`filter_json = jsonencode(%s)`, viewCritical)),
				Check: testCheckFilterJSON(addr, "filter_json",
					`{"left":"severity","operator":"IsIn","right":["Critical"]}`),
			},
			{
				ResourceName:                         addr,
				ImportState:                          true,
				ImportStateIdFunc:                    importIDFromAttr(addr, "view_id"),
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "view_id",
			},
		},
	})
}

func TestAccEvidenceViewResource_changingParentForcesReplace(t *testing.T) {
	parents := testAccViewParents(t)
	name := randomName("ev-view-parent")
	const addr = "anecdotes_evidence_view.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccEvidenceViewConfig(parents[0].EvidenceID, name, ""),
				Check:  resource.TestCheckResourceAttr(addr, "parent_evidence_id", parents[0].EvidenceID),
			},
			{
				Config: testAccEvidenceViewConfig(parents[1].EvidenceID, name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.TestCheckResourceAttr(addr, "parent_evidence_id", parents[1].EvidenceID),
			},
		},
	})
}

// Two views of one evidence, filtered differently, each satisfying its own
// requirement: the use case the resource exists for.
func TestAccEvidenceViewResource_linkedToRequirements(t *testing.T) {
	parents := testAccViewParents(t)
	parent := parents[0].EvidenceID
	high, critical := randomName("ev-view-high"), randomName("ev-view-critical")

	config := testAccEvidenceViewTwoConfig(parent, high, critical)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair("anecdotes_mapping_requirement_evidence.high", "evidence_id", "anecdotes_evidence_view.high", "view_id"),
					testCheckRequirementListsView(t, "anecdotes_requirement.high", "anecdotes_evidence_view.high", true),
					testCheckRequirementListsView(t, "anecdotes_requirement.high", "anecdotes_evidence_view.critical", false),
					testCheckRequirementListsView(t, "anecdotes_requirement.critical", "anecdotes_evidence_view.critical", true),
				),
			},
			{Config: config, PlanOnly: true},
		},
	})
}

func testAccEvidenceViewTwoConfig(parent, high, critical string) string {
	return fmt.Sprintf(`
resource "anecdotes_evidence_view" "high" {
  parent_evidence_id = %[1]q
  view_name          = %[2]q
  filter_json        = jsonencode(%[4]s)
}

resource "anecdotes_evidence_view" "critical" {
  parent_evidence_id = %[1]q
  view_name          = %[3]q
  filter_json        = jsonencode(%[5]s)
}

resource "anecdotes_requirement" "high" {
  name     = "%[2]s-req"
  category = "Custom Requirements"
}

resource "anecdotes_requirement" "critical" {
  name     = "%[3]s-req"
  category = "Custom Requirements"
}

resource "anecdotes_mapping_requirement_evidence" "high" {
  requirement_id = anecdotes_requirement.high.requirement_id
  evidence_id    = anecdotes_evidence_view.high.view_id
}

resource "anecdotes_mapping_requirement_evidence" "critical" {
  requirement_id = anecdotes_requirement.critical.requirement_id
  evidence_id    = anecdotes_evidence_view.critical.view_id
}`, parent, high, critical, viewHigh, viewCritical)
}

// testCheckRequirementListsView reads the requirement from the API and asserts
// whether it lists the view among its evidence.
func testCheckRequirementListsView(t *testing.T, requirementAddr, viewAddr string, want bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		reqID, err := stateAttr(s, requirementAddr, "requirement_id")
		if err != nil {
			return err
		}
		viewID, err := stateAttr(s, viewAddr, "view_id")
		if err != nil {
			return err
		}
		req, err := testAccNewClient(t).GetRequirement(context.Background(), reqID)
		if err != nil {
			return err
		}
		found := false
		for _, id := range req.RequirementEvidenceIDs {
			found = found || id == viewID
		}
		if found != want {
			return fmt.Errorf("requirement %s lists view %s = %v, want %v (evidence: %v)", reqID, viewID, found, want, req.RequirementEvidenceIDs)
		}
		return nil
	}
}

// A change made in the app must surface as drift and be reverted by the next apply.
func TestAccDrift_EvidenceViewFilterRevert(t *testing.T) {
	parents := testAccViewParents(t)
	parent := parents[0].EvidenceID
	name := randomName("ev-view-drift")
	const addr = "anecdotes_evidence_view.test"
	config := testAccEvidenceViewConfig(parent, name, fmt.Sprintf(`
  view_description = "Managed by Terraform"
  filter_json      = jsonencode(%s)`, viewHigh))

	var viewID string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) (err error) {
					viewID, err = stateAttr(s, addr, "view_id")
					return err
				},
			},
			{
				PreConfig: func() {
					_, err := testAccNewClient(t).UpdateEvidenceView(context.Background(), viewID, &client.EvidenceViewUpdateRequest{
						ViewName:                   name,
						ViewDescription:            "Changed outside Terraform",
						FilterAQL:                  []byte(`{"left":"severity","operator":"Is","right":"Low"}`),
						RuleIDs:                    []string{},
						RulesColumnsIDs:            []string{},
						ExcludedServiceInstanceIDs: []string{},
					})
					if err != nil {
						t.Fatalf("out-of-band change failed: %v", err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "view_description", "Managed by Terraform"),
					testCheckFilterJSON(addr, "filter_json", `{"left":"severity","operator":"Is","right":"High"}`),
				),
			},
		},
	})
}

// A view deleted in the app leaves state on the next refresh and is recreated.
func TestAccDrift_EvidenceViewDeletedOutOfBand(t *testing.T) {
	parents := testAccViewParents(t)
	name := randomName("ev-view-gone")
	const addr = "anecdotes_evidence_view.test"
	config := testAccEvidenceViewConfig(parents[0].EvidenceID, name, "")

	var viewID string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) (err error) {
					viewID, err = stateAttr(s, addr, "view_id")
					return err
				},
			},
			{
				PreConfig: func() {
					if err := testAccNewClient(t).DeleteEvidenceView(context.Background(), viewID); err != nil {
						t.Fatalf("out-of-band delete failed: %v", err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate)},
				},
				Check: testCheckEvidenceViewOnPlatform(t, addr, func(*client.EvidenceView) error { return nil }),
			},
		},
	})
}

func TestAccEvidenceViewResource_rejectedConfigurations(t *testing.T) {
	parents := testAccViewParents(t)
	parent := parents[0].EvidenceID
	name := randomName("ev-view-bad")

	cases := []struct {
		name   string
		extra  string
		viewNm string
		expect string
	}{
		{"number value", `filter_json = jsonencode({ left = "a", operator = "GreaterThanEq", right = 5 })`, name, "write\\s+it\\s+as\\s+one"},
		{"discarded key", `filter_json = jsonencode({ left = "a", operator = "Is", right = "b", note = "x" })`, name, "would\\s+be\\s+discarded"},
		{"discarded key in a nested condition", `filter_json = jsonencode({ left = { left = "a", operator = "Is", right = "b", zz = "x" }, operator = "And", right = { left = "c", operator = "Is", right = "d" } })`, name, "would\\s+be\\s+discarded"},
		{"empty extended filter", `filter_ext_json = jsonencode({})`, name, "clears\\s+the\\s+filter"},
		{"no operator", `filter_json = jsonencode({ left = "a", right = "b" })`, name, "operator"},
		{"both filters", `filter_json = jsonencode({ left = "a", operator = "Is", right = "b" })
  filter_ext_json = jsonencode({ manipulations = [] })`, name, "(?s)filter_json.*filter_ext_json|filter_ext_json.*filter_json"},
		{"rule columns outside rule ids", `rule_ids = ["1"]
  rule_column_ids = ["2"]`, name, "subset of rule_ids"},
		{"rule columns without rules", `rule_column_ids = ["2"]`, name, "subset of rule_ids"},
		{"name with trailing space", ``, name + " ", "must not start or end with whitespace"},
		{"instance that is not a uuid", `excluded_service_instance_ids = ["nope"]`, name, "must be a UUID"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      testAccEvidenceViewConfig(parent, tc.viewNm, tc.extra),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(tc.expect),
				}},
			})
		})
	}
}

// Names are unique per parent, ignoring case.
func TestAccEvidenceViewResource_duplicateNameRejected(t *testing.T) {
	parents := testAccViewParents(t)
	parent := parents[0].EvidenceID
	name := randomName("ev-view-dup")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: testAccEvidenceViewConfig(parent, name, "") + fmt.Sprintf(`
resource "anecdotes_evidence_view" "other" {
  parent_evidence_id = %q
  view_name          = %q
  depends_on         = [anecdotes_evidence_view.test]
}`, parent, upperFirstLetters(name)),
			ExpectError: regexp.MustCompile(`(?is)already\s+exists`),
		}},
	})
}

// upperFirstLetters changes the case of a name without changing its letters.
func upperFirstLetters(s string) string {
	out := []byte(s)
	for i, c := range out {
		if c >= 'a' && c <= 'z' {
			out[i] = c - 32
		}
	}
	return string(out)
}

// A parent evidence is not a view, so it cannot be imported as one.
func TestAccEvidenceViewResource_importOfNonViewRejected(t *testing.T) {
	parents := testAccViewParents(t)
	name := randomName("ev-view-imp")
	const addr = "anecdotes_evidence_view.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: testAccEvidenceViewConfig(parents[0].EvidenceID, name, "")},
			{
				ResourceName:  addr,
				ImportState:   true,
				ImportStateId: parents[0].EvidenceID,
				ExpectError:   regexp.MustCompile(`(?i)cannot import non-existent|not found`),
			},
		},
	})
}

func TestAccEvidenceViewResource_rules(t *testing.T) {
	parents := testAccViewParents(t)
	parent, ruleID := testAccParentWithRules(t, parents)
	name := randomName("ev-view-rules")
	const addr = "anecdotes_evidence_view.test"
	withRules := testAccEvidenceViewConfig(parent, name, fmt.Sprintf(`
  rule_ids        = [%q]
  rule_column_ids = [%q]`, ruleID, ruleID))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: withRules,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "rule_ids.#", "1"),
					resource.TestCheckResourceAttr(addr, "rule_column_ids.#", "1"),
					testCheckEvidenceViewOnPlatform(t, addr, func(v *client.EvidenceView) error {
						if !sameStringSet(v.RuleIDs, []string{ruleID}) || !sameStringSet(v.RulesColumnsIDs, []string{ruleID}) {
							return fmt.Errorf("platform holds rules %v and columns %v", v.RuleIDs, v.RulesColumnsIDs)
						}
						return nil
					}),
				),
			},
			{Config: withRules, PlanOnly: true},
			{
				// Removing both attributes clears both lists.
				Config: testAccEvidenceViewConfig(parent, name, ""),
				Check: testCheckEvidenceViewOnPlatform(t, addr, func(v *client.EvidenceView) error {
					if len(v.RuleIDs) != 0 || len(v.RulesColumnsIDs) != 0 {
						return fmt.Errorf("platform still holds rules %v and columns %v", v.RuleIDs, v.RulesColumnsIDs)
					}
					return nil
				}),
			},
			{
				// Rules without columns, then the transition back to both.
				Config: testAccEvidenceViewConfig(parent, name, fmt.Sprintf(`rule_ids = [%q]`, ruleID)),
				Check:  resource.TestCheckResourceAttr(addr, "rule_ids.#", "1"),
			},
			{Config: withRules, Check: resource.TestCheckResourceAttr(addr, "rule_column_ids.#", "1")},
			{
				ResourceName:                         addr,
				ImportState:                          true,
				ImportStateIdFunc:                    importIDFromAttr(addr, "view_id"),
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "view_id",
			},
		},
	})
}

func TestAccEvidenceViewResource_excludedServiceInstances(t *testing.T) {
	parents := testAccViewParents(t)
	var parent, instance string
	for _, p := range parents {
		if uuidPattern.MatchString(p.EvidenceOriginatedByInstanceID) {
			parent, instance = p.EvidenceID, p.EvidenceOriginatedByInstanceID
			break
		}
	}
	if parent == "" {
		t.Skip("no parent evidence with a service instance on this tenant")
	}
	name := randomName("ev-view-inst")
	const addr = "anecdotes_evidence_view.test"
	with := testAccEvidenceViewConfig(parent, name, fmt.Sprintf(`excluded_service_instance_ids = [%q]`, instance))

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: with,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "excluded_service_instance_ids.#", "1"),
					testCheckEvidenceViewOnPlatform(t, addr, func(v *client.EvidenceView) error {
						if !sameStringSet(v.ExcludedServiceInstanceIDs, []string{instance}) {
							return fmt.Errorf("platform holds %v", v.ExcludedServiceInstanceIDs)
						}
						return nil
					}),
				),
			},
			{Config: with, PlanOnly: true},
			{
				Config: testAccEvidenceViewConfig(parent, name, ""),
				Check: testCheckEvidenceViewOnPlatform(t, addr, func(v *client.EvidenceView) error {
					if len(v.ExcludedServiceInstanceIDs) != 0 {
						return fmt.Errorf("platform still holds %v", v.ExcludedServiceInstanceIDs)
					}
					return nil
				}),
			},
		},
	})
}

// An extended filter set in the app replaces the simple one on the platform.
// Terraform sees the simple filter gone, and applying it again replaces the
// extended filter, which reads back as nothing.
func TestAccDrift_EvidenceViewExtendedFilterReplaced(t *testing.T) {
	parents := testAccViewParents(t)
	name := randomName("ev-view-ext")
	const addr = "anecdotes_evidence_view.test"
	config := testAccEvidenceViewConfig(parents[0].EvidenceID, name, fmt.Sprintf(`filter_json = jsonencode(%s)`, viewHigh))

	var viewID string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) (err error) {
					viewID, err = stateAttr(s, addr, "view_id")
					return err
				},
			},
			{
				PreConfig: func() {
					_, err := testAccNewClient(t).UpdateEvidenceView(context.Background(), viewID, &client.EvidenceViewUpdateRequest{
						ViewName:                   name,
						FilterAQLExt:               []byte(`{"filters":{"left":"severity","operator":"Is","right":"Low"},"manipulations":[]}`),
						RuleIDs:                    []string{},
						RulesColumnsIDs:            []string{},
						ExcludedServiceInstanceIDs: []string{},
					})
					if err != nil {
						t.Fatalf("setting an extended filter out of band failed: %v", err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					testCheckFilterJSON(addr, "filter_json", `{"left":"severity","operator":"Is","right":"High"}`),
					resource.TestCheckNoResourceAttr(addr, "filter_ext_json"),
					testCheckEvidenceViewOnPlatform(t, addr, func(v *client.EvidenceView) error {
						if len(v.FilterAQLExt) != 0 && string(v.FilterAQLExt) != "null" {
							return fmt.Errorf("platform still holds an extended filter: %s", v.FilterAQLExt)
						}
						return nil
					}),
				),
			},
		},
	})
}

// Conditions that combine, and ones with no right, read back with keys the
// platform adds as null. They must settle with no plan difference.
func TestAccEvidenceViewResource_filterShapesSettle(t *testing.T) {
	parents := testAccViewParents(t)
	name := randomName("ev-view-shapes")
	const addr = "anecdotes_evidence_view.test"

	nested := testAccEvidenceViewConfig(parents[0].EvidenceID, name, `filter_json = jsonencode({
    left     = { left = "a", operator = "IsIn", right = ["x"] }
    operator = "And"
    right    = { left = "b", operator = "Contains", right = "y" }
  })`)
	isEmpty := testAccEvidenceViewConfig(parents[0].EvidenceID, name, `filter_json = jsonencode({ left = "a", operator = "IsEmpty" })`)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: nested,
				Check: testCheckEvidenceViewOnPlatform(t, addr, func(v *client.EvidenceView) error {
					want := `{"left":{"left":"a","operator":"IsIn","right":["x"]},"operator":"And","right":{"left":"b","operator":"Contains","right":"y"}}`
					if !jsonSemanticallyEqual(string(v.FilterAQL), want) {
						return fmt.Errorf("platform holds %s", v.FilterAQL)
					}
					return nil
				}),
			},
			{Config: nested, PlanOnly: true},
			{Config: isEmpty},
			{Config: isEmpty, PlanOnly: true},
			{
				ResourceName:                         addr,
				ImportState:                          true,
				ImportStateIdFunc:                    importIDFromAttr(addr, "view_id"),
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "view_id",
				// An imported filter carries the platform's null keys.
				ImportStateVerifyIgnore: []string{"filter_json"},
			},
		},
	})
}

// An extended filter, with column manipulations, is managed like the simple
// one, and each replaces the other.
func TestAccEvidenceViewResource_extendedFilter(t *testing.T) {
	parents := testAccViewParents(t)
	name := randomName("ev-view-extf")
	const addr = "anecdotes_evidence_view.test"

	ext := testAccEvidenceViewConfig(parents[0].EvidenceID, name, `filter_ext_json = jsonencode({
    filters       = { left = "a", operator = "IsIn", right = ["x"] }
    manipulations = [{ column_name = "a", operator_name = "HideColumn" }]
  })`)
	simple := testAccEvidenceViewConfig(parents[0].EvidenceID, name, fmt.Sprintf(`filter_json = jsonencode(%s)`, viewHigh))
	filtersOnly := testAccEvidenceViewConfig(parents[0].EvidenceID, name, `filter_ext_json = jsonencode({
    filters = { left = "a", operator = "IsIn", right = ["x"] }
  })`)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// An extended filter with no manipulations settles, whatever
				// defaults the platform fills in.
				Config: filtersOnly,
				Check:  resource.TestCheckResourceAttrSet(addr, "filter_ext_json"),
			},
			{Config: filtersOnly, PlanOnly: true},
			{
				Config: ext,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(addr, "filter_json"),
					resource.TestCheckResourceAttrSet(addr, "filter_ext_json"),
					testCheckEvidenceViewOnPlatform(t, addr, func(v *client.EvidenceView) error {
						if string(v.FilterAQL) != "null" || !jsonSemanticallyEqual(string(v.FilterAQLExt),
							`{"filters":{"left":"a","operator":"IsIn","right":["x"]},"manipulations":[{"column_name":"a","operator_name":"HideColumn"}]}`) {
							return fmt.Errorf("platform holds aql %s and ext %s", v.FilterAQL, v.FilterAQLExt)
						}
						return nil
					}),
				),
			},
			{Config: ext, PlanOnly: true},
			{
				Config: simple,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(addr, "filter_ext_json"),
					testCheckFilterJSON(addr, "filter_json", `{"left":"severity","operator":"Is","right":"High"}`),
					testCheckEvidenceViewOnPlatform(t, addr, func(v *client.EvidenceView) error {
						if string(v.FilterAQLExt) != "null" {
							return fmt.Errorf("platform still holds an extended filter: %s", v.FilterAQLExt)
						}
						return nil
					}),
				),
			},
			{Config: ext, Check: resource.TestCheckResourceAttrSet(addr, "filter_ext_json")},
			{
				// Removing it clears an extended filter as it does a simple one.
				Config: testAccEvidenceViewConfig(parents[0].EvidenceID, name, ""),
				Check: testCheckEvidenceViewOnPlatform(t, addr, func(v *client.EvidenceView) error {
					if string(v.FilterAQL) != "null" || string(v.FilterAQLExt) != "null" {
						return fmt.Errorf("platform still holds a filter: %s %s", v.FilterAQL, v.FilterAQLExt)
					}
					return nil
				}),
			},
			{Config: ext},
			{
				ResourceName:                         addr,
				ImportState:                          true,
				ImportStateIdFunc:                    importIDFromAttr(addr, "view_id"),
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "view_id",
				ImportStateVerifyIgnore:              []string{"filter_ext_json"},
			},
		},
	})
}
