package main

import (
	"context"
	"io"
	"testing"
)

// A flag a command would ignore is a mistake, above all --dry-run.
func TestArguments(t *testing.T) {
	for _, bad := range [][]string{
		{"stop", "--dry-run"}, {"cleanup", "--dry-run"}, {"--dry-run"}, {"list", "--all"},
		{"run", "--instance", "A", "--java", "x"}, {"run", "a.toml", "--java", "x"}, {"run"},
		{"run", "--instance"}, {"run", "--instance", "Fabric", "1.21.4"}, {"nonsense"}, {"list", "--verbose"},
		{"status", "--instance", "A"}, {"--java", "x"}, {"play"}, {"play", "A"}, {"play", "--instance", "A", "--dry-run"}, {"install"},
	} {
		if code := run(context.Background(), bad, io.Discard, io.Discard); code != 2 {
			t.Errorf("%v: exit %d, want the usage message", bad, code)
		}
	}
	for _, good := range [][]string{
		{"run", "--instance", "Fabric 1.21.4", "--dry-run"}, {"run", "--instance", "A", "--dry-run", "--java", "j"},
		{"run", "a.toml", "--dry-run"}, {"stop", "--instance", "A"}, {"cleanup", "--all"}, {"list"}, {"status"},
		{}, {"menu"}, {"menu", "--java", "j"}, {"setup"}, {"selftest", "--dry-run"}, {"play", "--instance", "A", "--json"}, {"install", "--instance", "A"},
	} {
		f, ok := parse(good)
		if !ok || !f.valid() {
			t.Errorf("%v rejected", good)
		}
	}
}
