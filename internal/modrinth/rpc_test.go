package modrinth

import (
	"bufio"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

// app plays Modrinth's side and returns what it was told.
func app(t *testing.T, lines ...string) ([]Property, []string, error) {
	t.Helper()
	ours, theirs := net.Pipe()
	defer ours.Close()
	ours.SetDeadline(time.Now().Add(5 * time.Second))
	answers := make(chan []string)
	go func() {
		var got []string
		r := bufio.NewScanner(theirs)
		for _, l := range lines {
			if _, err := theirs.Write([]byte(l + "\n")); err != nil {
				break
			}
			if !r.Scan() {
				break
			}
			got = append(got, r.Text())
		}
		theirs.Close()
		answers <- got
	}()
	props, err := Handshake(ours)
	ours.Close()
	return props, <-answers, err
}

func TestHandshake(t *testing.T) {
	props, answers, err := app(t,
		`{"id":"1","method":"set_system_property","args":["modrinth.profile.name","My \"pack\""]}`,
		`{"id":"2","method":"set_system_property","args":["modrinth.profile.icon","C:\\icon.png"]}`,
		`{"id":"3","method":"launch","args":[]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(props, []Property{{"modrinth.profile.name", `My "pack"`}}) {
		t.Errorf("settings %q", props)
	}
	if !slices.Equal(answers, []string{`{"id":"1"}`, `{"id":"2"}`, `{"id":"3"}`}) {
		t.Errorf("answers %q", answers)
	}
}

func TestHandshakeRefuses(t *testing.T) {
	for name, line := range map[string]string{
		"not json":     `hello`,
		"unknown step": `{"id":"1","method":"run_program","args":[]}`,
		"java setting": `{"id":"1","method":"set_system_property","args":["java.library.path","C:\\x"]}`,
		"internal":     `{"id":"1","method":"set_system_property","args":["modrinth.internal.ipc.host","x"]}`,
		"trick key":    `{"id":"1","method":"set_system_property","args":["modrinth.a=b","x"]}`,
		"wrong args":   `{"id":"1","method":"set_system_property","args":["modrinth.a"]}`,
		"no launch":    `{"id":"1","method":"set_system_property","args":["modrinth.a","b"]}`,
	} {
		if _, _, err := app(t, line); err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), "panic") {
			t.Error(err)
		}
	}
}
