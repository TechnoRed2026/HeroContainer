package selftest

import "testing"

func TestJudge(t *testing.T) {
	allow, block := Check{Want: Allowed}, Check{Want: Blocked}
	cases := []struct {
		c       Check
		outcome string
		got     bool
		want    Status
	}{
		{allow, didIt, true, Pass},
		{allow, denied, true, Fail},
		{block, denied, true, Pass},
		{block, didIt, true, Fail},
		{block, trouble, true, Errored}, // a wrong path must not look like protection
		{block, "", false, Errored},
		{Check{Want: Info}, denied, true, Note},
	}
	for _, c := range cases {
		if got := judge(c.c, answer{Outcome: c.outcome}, c.got).Status; got != c.want {
			t.Errorf("want=%s outcome=%q: %s, expected %s", c.c.Want, c.outcome, got, c.want)
		}
	}
}

// Every check needs an ID of its own, or one answer would be shown for two.
func TestCheckIDsAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range Checks {
		if seen[c.ID] {
			t.Errorf("check %q appears twice", c.ID)
		}
		seen[c.ID] = true
	}
	for _, id := range javaChecks {
		if !seen[id] {
			t.Errorf("Java check %q is not listed", id)
		}
	}
}
