package sandbox

import (
	"slices"
	"testing"
)

func TestRedact(t *testing.T) {
	got := Redact([]string{"--accessToken", "abc", "--xuid=123", "-Dmy.api.key=k", "token:zzz:uuid",
		"eyJhb.eyJz.c2ln", "--username", "Steve", "-cp", "a.jar"})
	want := []string{"--accessToken", "REDACTED", "--xuid=REDACTED", "-Dmy.api.key=REDACTED", "token:REDACTED",
		"REDACTED", "--username", "REDACTED", "-cp", "a.jar"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}
