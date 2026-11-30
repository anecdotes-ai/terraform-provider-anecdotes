// Copyright (c) Anecdotes AI
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// evidenceViewFilterValidator checks a view filter before it is sent. A filter
// is a condition: a column under "left", an operator, and usually a value under
// "right". Conditions nest, with And or Or as the operator and a condition on
// each side. The platform discards any other key without an error, and stores a
// number or a boolean as a string, so each of these would read back as
// something other than what was written and is reported here instead.
//
// With extended set the value is an extended filter: its "filters" key holds
// the condition, and "base" and "manipulations" are left to the platform.
type evidenceViewFilterValidator struct {
	extended bool
}

func (evidenceViewFilterValidator) Description(context.Context) string {
	return "must be a condition with left, operator and a string or list-of-strings right"
}

func (v evidenceViewFilterValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v evidenceViewFilterValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	check := checkEvidenceViewFilter
	if v.extended {
		check = checkEvidenceViewExtFilter
	}
	if msg := check(req.ConfigValue.ValueString()); msg != "" {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Evidence View Filter", msg)
	}
}

// checkEvidenceViewFilter returns a description of what is wrong with a filter,
// or "" when it is acceptable. Malformed JSON is left to the attribute's type.
func checkEvidenceViewFilter(raw string) string {
	var decoded interface{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return ""
	}
	return checkCondition(decoded, "filter")
}

// checkEvidenceViewExtFilter is checkEvidenceViewFilter for an extended filter.
func checkEvidenceViewExtFilter(raw string) string {
	var decoded interface{}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return ""
	}
	ext, ok := decoded.(map[string]interface{})
	if !ok {
		return "The extended filter must be a JSON object."
	}
	manipulations, _ := ext["manipulations"].([]interface{})
	filters, hasFilters := ext["filters"]
	if (!hasFilters || filters == nil) && len(manipulations) == 0 {
		return "The extended filter must hold a filters condition or at least one manipulation. " +
			"An empty one clears the filter on the platform: remove the attribute instead."
	}
	if hasFilters && filters != nil {
		return checkCondition(filters, "filters")
	}
	return ""
}

// checkCondition checks one condition and, for a conjunction, the conditions on
// each side. at names the condition in the message.
func checkCondition(v interface{}, at string) string {
	cond, ok := v.(map[string]interface{})
	if !ok {
		return fmt.Sprintf("%s must be a JSON object with left, operator and right.", at)
	}
	for key := range cond {
		if _, known := aqlQueryKeys[key]; !known {
			return fmt.Sprintf("%s: the key %q is not stored with a view filter and would be discarded. "+
				"A condition holds only left, operator and right.", at, key)
		}
	}
	if op, ok := cond["operator"].(string); !ok || op == "" {
		return fmt.Sprintf("%s: operator must be a non-empty string.", at)
	}
	if _, present := cond["left"]; !present {
		return fmt.Sprintf("%s: there is no \"left\" key.", at)
	}

	for _, side := range []string{"left", "right"} {
		switch value := cond[side].(type) {
		case string:
		case map[string]interface{}:
			if msg := checkCondition(value, at+"."+side); msg != "" {
				return msg
			}
		case nil:
			// A condition such as IsEmpty has no right.
			if side == "left" {
				return fmt.Sprintf("%s: left must be a column name or a condition.", at)
			}
		case []interface{}:
			if side == "left" {
				return fmt.Sprintf("%s: left must be a column name or a condition.", at)
			}
			for _, item := range value {
				if _, ok := item.(string); !ok {
					return fmt.Sprintf("%s: right must be a string or a list of strings. "+
						"The platform stores any other value as a string, so write it as one.", at)
				}
			}
		default:
			return fmt.Sprintf("%s: %s must be a string or a condition. "+
				"The platform stores a number or a boolean as a string, so write it as one.", at, side)
		}
	}
	return ""
}

// jsonSemanticallyEqual reports whether two JSON documents hold the same value,
// whatever their key order or spacing, and whether or not either carries keys
// whose value is null. The platform adds such keys when it stores a filter
// (a condition without a right comes back with "right": null).
func jsonSemanticallyEqual(a, b string) bool {
	var left, right interface{}
	if json.Unmarshal([]byte(a), &left) != nil || json.Unmarshal([]byte(b), &right) != nil {
		return false
	}
	return reflect.DeepEqual(withoutNulls(left), withoutNulls(right))
}

// withoutNulls returns v with every object key whose value is null removed, at
// any depth.
func withoutNulls(v interface{}) interface{} {
	switch node := v.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(node))
		for key, child := range node {
			if child != nil {
				out[key] = withoutNulls(child)
			}
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(node))
		for i, child := range node {
			out[i] = withoutNulls(child)
		}
		return out
	}
	return v
}

// canonicalJSON re-encodes a JSON document the way Terraform's jsonencode does:
// compact, with object keys in sorted order. Terraform compares a filter with
// the configuration as text, so a filter read back in the platform's own key
// order would show a change after an import even though it holds the same
// value. Null values are kept, as jsonencode keeps them. A document that does
// not parse is returned as it is.
func canonicalJSON(raw string) string {
	decoder := json.NewDecoder(bytes.NewReader([]byte(raw)))
	decoder.UseNumber()
	var decoded interface{}
	if err := decoder.Decode(&decoded); err != nil {
		return raw
	}
	out, err := json.Marshal(decoded)
	if err != nil {
		return raw
	}
	return string(out)
}
