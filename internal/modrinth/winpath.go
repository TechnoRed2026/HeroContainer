// Package modrinth understands how Modrinth App starts Minecraft, so that
// HeroContainer can start the same game inside a sandbox.
//
// It uses only what Modrinth hands to its "Wrapper" hook, plus the folder names
// on disk. It never opens app.db or any account file.
package modrinth

import "strings"

// These work on Windows paths on every system, so the tests mean the same
// everywhere. Both kinds of slash separate, and case does not matter.

// Clean drops the \\?\ prefix Windows sometimes adds, and trailing separators.
func Clean(p string) string {
	p = strings.TrimPrefix(p, `\\?\`)
	for len(p) > 1 && (p[len(p)-1] == '\\' || p[len(p)-1] == '/') && !strings.HasSuffix(p[:len(p)-1], ":") {
		p = p[:len(p)-1]
	}
	return p
}

func slashed(p string) string { return strings.ReplaceAll(Clean(p), `\`, "/") }

// Same reports whether two spellings name one path.
func Same(a, b string) bool { return strings.EqualFold(slashed(a), slashed(b)) }

// Base is the last part of a path.
func Base(p string) string {
	p = Clean(p)
	return p[strings.LastIndexAny(p, `\/`)+1:]
}

// Parent is the folder holding p, or "" when there is none.
func Parent(p string) string {
	p = Clean(p)
	i := strings.LastIndexAny(p, `\/`)
	if i <= 0 {
		return ""
	}
	return p[:i]
}

// Join adds names to a folder using the separator the folder already uses.
func Join(dir string, names ...string) string {
	sep := "/"
	if strings.Contains(dir, `\`) {
		sep = `\`
	}
	return strings.TrimRight(Clean(dir), `\/`) + sep + strings.Join(names, sep)
}

// Under reports whether child lies inside parent (not equal to it). A path with
// ".." in it is never inside anything.
func Under(child, parent string) bool {
	c, p := strings.ToLower(slashed(child)), strings.ToLower(slashed(parent))
	if strings.Contains("/"+c+"/", "/../") || p == "" {
		return false
	}
	return strings.HasPrefix(c, strings.TrimSuffix(p, "/")+"/")
}

// IsFull reports whether p starts at a drive or at the root.
func IsFull(p string) bool {
	p = Clean(p)
	if len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		return true
	}
	return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//")
}
