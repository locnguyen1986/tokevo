package httpapi

import "testing"

func TestSplitRuleSeparatesTheClauseFromTheDetail(t *testing.T) {
	cases := []struct {
		in         string
		rule, want string
	}{
		{"AZ-8", "AZ-8", ""},
		{"AZ-22d", "AZ-22d", ""},
		{"AZ-28: customer_charge exceeds the authorized ceiling", "AZ-28", "customer_charge exceeds the authorized ceiling"},
		{"LG-13b: the reversal provenance is inconsistent", "LG-13b", "the reversal provenance is inconsistent"},
		{"AT-37f", "AT-37f", ""},
		{"BS-11", "BS-11", ""},
		{"something went wrong", "", "something went wrong"},
		{"", "", ""},
		{"AZ", "", "AZ"},
		{"AZ-: no number", "", "AZ-: no number"},
	}
	for _, tc := range cases {
		rule, detail := splitRule(tc.in)
		if rule != tc.rule || detail != tc.want {
			t.Errorf("splitRule(%q) = (%q, %q), want (%q, %q)", tc.in, rule, detail, tc.rule, tc.want)
		}
	}
}
