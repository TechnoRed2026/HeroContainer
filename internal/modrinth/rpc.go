package modrinth

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Property is one Java system property Modrinth sets before the game starts.
type Property struct{ Key, Value string }

type message struct {
	ID     string            `json:"id"`
	Method string            `json:"method,omitempty"`
	Args   []json.RawMessage `json:"args,omitempty"`
	Error  string            `json:"error,omitempty"`
}

// Handshake does the waiting step that Modrinth's start class would do inside
// the game: it takes the settings the app sends and returns when the app says
// "launch". Doing it here means the sandbox never needs to reach Modrinth.
//
// The protocol is one JSON object per line. Only the two methods Modrinth's own
// start class knows are accepted.
func Handshake(conn io.ReadWriter) ([]Property, error) {
	in := bufio.NewScanner(conn)
	in.Buffer(make([]byte, 64<<10), 1<<20)
	out := json.NewEncoder(conn)
	var props []Property
	for count := 0; count < 100 && in.Scan(); count++ {
		var m message
		if err := json.Unmarshal(in.Bytes(), &m); err != nil || m.ID == "" {
			return nil, errors.New("Modrinth sent a message HeroContainer cannot read")
		}
		switch m.Method {
		case "set_system_property":
			var key, val string
			if len(m.Args) != 2 || json.Unmarshal(m.Args[0], &key) != nil || json.Unmarshal(m.Args[1], &val) != nil {
				return nil, errors.New("Modrinth sent a setting HeroContainer cannot read")
			}
			// Only Modrinth's own names, so this cannot change how Java behaves.
			if !strings.HasPrefix(key, "modrinth.") || strings.HasPrefix(key, "modrinth.internal.") ||
				strings.ContainsAny(key, "= \t\r\n\x00") || strings.ContainsRune(val, 0) {
				return nil, fmt.Errorf("Modrinth asked to set an unexpected Java property %q", key)
			}
			// The icon is a file the sandbox cannot open.
			if key != "modrinth.profile.icon" {
				props = append(props, Property{key, val})
			}
		case "launch":
			return props, out.Encode(message{ID: m.ID})
		default:
			out.Encode(message{ID: m.ID, Error: "unknown method"})
			return nil, fmt.Errorf("Modrinth used a step HeroContainer does not know (%q); it may be a newer version", m.Method)
		}
		if err := out.Encode(message{ID: m.ID}); err != nil {
			return nil, fmt.Errorf("answer Modrinth: %w", err)
		}
	}
	if err := in.Err(); err != nil {
		return nil, fmt.Errorf("talk to Modrinth: %w", err)
	}
	return nil, errors.New("Modrinth closed the connection before saying launch")
}
