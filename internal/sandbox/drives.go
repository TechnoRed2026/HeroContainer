package sandbox

import (
	"slices"
	"strings"
)

// drive says that the folder "from" is reachable as the drive "letter" (like "Z:").
type drive struct{ from, letter string }

func backslashes(p string) string { return strings.ReplaceAll(p, "/", `\`) }

// useDrives rewrites every path in s that points into one of the folders, so it
// goes through the drive letter. A nested folder wins over the one around it.
func useDrives(s string, drives []drive) string {
	drives = slices.Clone(drives)
	slices.SortStableFunc(drives, func(a, b drive) int { return len(b.from) - len(a.from) })
	var out strings.Builder
next:
	for i := 0; i < len(s); {
		for _, d := range drives {
			end := i + len(d.from)
			if d.from == "" || end > len(s) || !strings.EqualFold(backslashes(s[i:end]), backslashes(d.from)) {
				continue
			}
			switch {
			case end == len(s) || s[end] == ';' || s[end] == '"':
				out.WriteString(d.letter + `\`)
			case s[end] == '\\' || s[end] == '/':
				out.WriteString(d.letter)
			default: // only the beginning of a longer name
				continue
			}
			i = end
			continue next
		}
		out.WriteByte(s[i])
		i++
	}
	return out.String()
}
