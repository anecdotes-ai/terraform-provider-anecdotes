// Copyright (c) Anecdotes AI
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func testAccEvidenceViewDataSourceConfig(parent, a, b string) string {
	return fmt.Sprintf(`
resource "anecdotes_evidence_view" "a" {
  parent_id = %[1]q
  view_name          = %[2]q
  view_description   = "first"
  filter_json        = jsonencode(%[4]s)
}

resource "anecdotes_evidence_view" "b" {
  parent_id = %[1]q
  view_name          = %[3]q
}
`, parent, a, b, viewHigh)
}

func TestAccEvidenceViewDataSource_byID(t *testing.T) {
	parents := testAccViewParents(t)
	a := randomName("ev-view-ds-a")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: testAccEvidenceViewDataSourceConfig(parents[0].EvidenceID, a, a+"-other") + `
data "anecdotes_evidence_view" "test" {
  evidence_id = anecdotes_evidence_view.a.evidence_id
}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair("data.anecdotes_evidence_view.test", "evidence_id", "anecdotes_evidence_view.a", "evidence_id"),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_view.test", "parent_id", parents[0].EvidenceID),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_view.test", "view_name", a),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_view.test", "view_description", "first"),
				testCheckFilterJSON("data.anecdotes_evidence_view.test", "filter_json", `{"left":"severity","operator":"Is","right":"High"}`),
				resource.TestCheckNoResourceAttr("data.anecdotes_evidence_view.test", "filter_ext_json"),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_view.test", "rule_ids.#", "0"),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_view.test", "rule_column_ids.#", "0"),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_view.test", "excluded_service_instance_ids.#", "0"),
			),
		}},
	})
}

func TestAccEvidenceViewDataSource_missingViewReported(t *testing.T) {
	testAccViewParents(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      `data "anecdotes_evidence_view" "test" { evidence_id = "does_not_exist_view_1" }`,
			ExpectError: regexp.MustCompile(`(?i)not found`),
		}},
	})
}

// The plural data source lists the views of one evidence, and name_contains
// leaves out the ones that do not match.
func TestAccEvidenceViewsDataSource_listAndFilter(t *testing.T) {
	parents := testAccViewParents(t)
	base := randomName("ev-view-ds")
	a, b := base+"-alpha", base+"-beta"
	cfg := testAccEvidenceViewDataSourceConfig(parents[0].EvidenceID, a, b)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: cfg + fmt.Sprintf(`
data "anecdotes_evidence_views" "all" {
  parent_id = %[1]q
  depends_on         = [anecdotes_evidence_view.a, anecdotes_evidence_view.b]
}

data "anecdotes_evidence_views" "one" {
  parent_id = %[1]q
  name_contains      = %[2]q
  depends_on         = [anecdotes_evidence_view.a, anecdotes_evidence_view.b]
}

data "anecdotes_evidence_views" "none" {
  parent_id = %[1]q
  name_contains      = "no-such-view-name"
  depends_on         = [anecdotes_evidence_view.a, anecdotes_evidence_view.b]
}`, parents[0].EvidenceID, "ALPHA"),
			Check: resource.ComposeAggregateTestCheckFunc(
				testCheckAnyAttrPresent("data.anecdotes_evidence_views.all", `^views\.\d+\.evidence_id$`),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_views.one", "views.#", "1"),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_views.one", "total_count", "1"),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_views.one", "views.0.view_name", a),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_views.one", "views.0.view_description", "first"),
				testCheckFilterJSON("data.anecdotes_evidence_views.one", "views.0.filter_json", `{"left":"severity","operator":"Is","right":"High"}`),
				resource.TestCheckResourceAttrPair("data.anecdotes_evidence_views.one", "views.0.evidence_id", "anecdotes_evidence_view.a", "evidence_id"),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_views.none", "views.#", "0"),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_views.none", "total_count", "0"),
			),
		}},
	})
}

// A view with rules and an extended filter reports both through the data
// sources: the list attributes carry their values and the filter is present.
func TestAccEvidenceViewDataSource_rulesAndExtendedFilter(t *testing.T) {
	parents := testAccViewParents(t)
	parent, ruleID := testAccParentWithRules(t, parents)
	name := randomName("ev-view-ds-rules")

	config := fmt.Sprintf(`
resource "anecdotes_evidence_view" "test" {
  parent_id = %[1]q
  view_name          = %[2]q
  rule_ids           = [%[3]q]
  rule_column_ids    = [%[3]q]
  filter_ext_json = jsonencode({
    filters       = { left = "a", operator = "IsIn", right = ["x"] }
    manipulations = [{ column_name = "a", operator_name = "HideColumn" }]
  })
}

data "anecdotes_evidence_view" "one" {
  evidence_id = anecdotes_evidence_view.test.evidence_id
}

data "anecdotes_evidence_views" "list" {
  parent_id = %[1]q
  name_contains      = %[2]q
  depends_on         = [anecdotes_evidence_view.test]
}`, parent, name, ruleID)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: config,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.anecdotes_evidence_view.one", "rule_ids.#", "1"),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_view.one", "rule_ids.0", ruleID),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_view.one", "rule_column_ids.0", ruleID),
				testCheckFilterJSON("data.anecdotes_evidence_view.one", "filter_ext_json",
					`{"filters":{"left":"a","operator":"IsIn","right":["x"]},"manipulations":[{"column_name":"a","operator_name":"HideColumn"}]}`),
				resource.TestCheckNoResourceAttr("data.anecdotes_evidence_view.one", "filter_json"),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_views.list", "views.#", "1"),
				resource.TestCheckResourceAttr("data.anecdotes_evidence_views.list", "views.0.rule_ids.0", ruleID),
				resource.TestCheckResourceAttrSet("data.anecdotes_evidence_views.list", "views.0.filter_ext_json"),
			),
		}},
	})
}
