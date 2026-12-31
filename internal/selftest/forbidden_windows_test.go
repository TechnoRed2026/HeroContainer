package selftest

import (
	"context"
	"os"
	"testing"

	"herocontainer/internal/sandbox"
)

// The test program doubles as the sandbox helper and as the probe.
func TestMain(m *testing.M) {
	if handled, code := sandbox.HandleHelper(os.Args[1:]); handled {
		os.Exit(code)
	}
	if handled, code := HandleProbe(os.Args[1:]); handled {
		os.Exit(code)
	}
	os.Exit(m.Run())
}

func TestForbiddenAccessFails(t *testing.T) {
	report, err := Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range report.Results {
		switch r.Status {
		case Fail, Errored, Pending:
			t.Errorf("%s: %s (%s)", r.Title, r.Status, r.Detail)
		case Skip:
			t.Logf("NOT TESTED %s: %s", r.Title, r.Detail)
		default:
			t.Logf("%s %s", r.Status, r.Title)
		}
	}
}
