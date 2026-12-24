package billingattemptrepo

import (
	"testing"

	"tokevo/contract/billingcontract"
)

func TestUnfinishedStateGroupsCoverEveryNonTerminalState(t *testing.T) {
	grouped := map[string]int{}
	for _, group := range unfinishedStateGroups {
		for _, s := range group {
			grouped[s]++
		}
	}

	for _, s := range billingcontract.AllAttemptStates() {
		name := string(s)
		switch {
		case s.IsTerminal():
			if grouped[name] > 0 {
				t.Errorf("terminal state %s appears in unfinishedStateGroups; counting it would "+
					"make every settled attempt look like outstanding work and keep the loops "+
					"running forever", name)
			}
		default:
			switch grouped[name] {
			case 0:
				t.Errorf("non-terminal state %s is in NO group, so CountUnfinished cannot see it; "+
					"an attempt in that state would be reported as no outstanding work and its "+
					"credit hold abandoned", name)
			case 1:
			default:
				t.Errorf("state %s appears in %d groups; it would be counted more than once",
					name, grouped[name])
			}
		}
	}

	known := map[string]bool{}
	for _, s := range billingcontract.AllAttemptStates() {
		known[string(s)] = true
	}
	for name := range grouped {
		if !known[name] {
			t.Errorf("unfinishedStateGroups contains %q, which is not an AttemptState; the "+
				"query would silently match nothing for it", name)
		}
	}
}
