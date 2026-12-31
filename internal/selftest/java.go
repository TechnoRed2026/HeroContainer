package selftest

import (
	_ "embed"
	"strings"
)

//go:embed java/probe.jar
var probeJar []byte

// JavaPath, when set, is the only Java that gets tested.
var JavaPath string

var javaChecks = []string{"java-start", "java-selector", "java-paths", "java-home", "java-secret", "java-internet"}

// parseJava reads the Java probe's "id TAB outcome TAB detail" lines.
func parseJava(out string) map[string]answer {
	answers := map[string]answer{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(strings.TrimRight(line, "\r"), "\t", 3)
		if len(f) == 3 {
			answers[f[0]] = answer{ID: f[0], Outcome: f[1], Detail: f[2]}
		}
	}
	return answers
}

type javaRun struct {
	name    string // for example "Java 21"
	answers map[string]answer
	failure string // why it gave no answers
}

// mergeJava combines the runtimes into one answer per check. Every runtime that
// went wrong is listed, and a leak outranks any other problem.
func mergeJava(runs []javaRun, c Check) (answer, bool) {
	if len(runs) == 0 {
		return answer{}, false
	}
	want := didIt
	if c.Want == Blocked {
		want = denied
	}
	var bad, details []string
	outcome := ""
	names := map[string][]string{} // detail to the runtimes that reported it
	for _, run := range runs {
		a, got := run.answers[c.ID]
		if !got {
			a = answer{ID: c.ID, Outcome: trouble, Detail: run.failure}
		}
		if got && a.Outcome == didIt && c.ID == "java-home" {
			a.Detail = "isolated"
		}
		if got && a.Outcome == didIt && c.ID == "java-start" {
			a.Detail = "started"
		}
		if !got || (c.Want != Info && a.Outcome != want) {
			bad = append(bad, run.name+": "+a.Detail)
			if outcome == "" || (c.Want == Blocked && a.Outcome == didIt) {
				outcome = a.Outcome
			}
			continue
		}
		if names[a.Detail] == nil {
			details = append(details, a.Detail)
		}
		names[a.Detail] = append(names[a.Detail], run.name)
	}
	if len(bad) > 0 {
		return answer{ID: c.ID, Outcome: outcome, Detail: strings.Join(bad, "; ")}, true
	}
	for i, d := range details {
		details[i] = d + " (" + strings.Join(names[d], ", ") + ")"
	}
	return answer{ID: c.ID, Outcome: want, Detail: strings.Join(details, "; ")}, true
}
