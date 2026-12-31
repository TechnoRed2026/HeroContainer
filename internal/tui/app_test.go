package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"herocontainer/internal/launcher"
	"herocontainer/internal/sandbox"
	"herocontainer/internal/store"
)

func testApp(t *testing.T) app {
	t.Helper()
	dir := t.TempDir()
	profiles := filepath.Join(dir, "profiles")
	for _, name := range []string{"Vanilla", "Fabric 26.2 — 日本 with a really very long instance name indeed"} {
		if err := os.MkdirAll(filepath.Join(profiles, name, "mods"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	s := store.Store{Dir: filepath.Join(dir, "data")}
	if err := s.SaveSettings(store.Settings{Profiles: profiles}); err != nil {
		t.Fatal(err)
	}
	return newApp("0.0.0", &launcher.Launcher{Store: s, Sandbox: sandbox.New(), Links: sandbox.Links})
}

func press(t *testing.T, a app, keys ...string) app {
	t.Helper()
	special := map[string]tea.KeyType{"enter": tea.KeyEnter, "esc": tea.KeyEsc, "down": tea.KeyDown,
		"right": tea.KeyRight, "tab": tea.KeyTab}
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		if code, ok := special[k]; ok {
			msg = tea.KeyMsg{Type: code}
		}
		next, _ := a.Update(msg)
		a = next.(app)
	}
	return a
}

// Every screen must fit the terminal, from small to large.
func TestEveryScreenFits(t *testing.T) {
	paths := map[string][]string{
		"menu": {}, "pick": {"2"}, "instance": {"2", "enter"}, "launch": {"2", "enter", "enter"},
		"settings": {"3"}, "own settings": {"2", "enter", "esc", "esc", "3"}, "checks": {"4"},
		"running": {"5"}, "diagnostics": {"6"}, "cleanup": {"7"},
	}
	for _, size := range [][2]int{{50, 14}, {64, 18}, {80, 24}, {120, 32}, {200, 50}} {
		for name, keys := range paths {
			a := testApp(t)
			next, _ := a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			a = press(t, next.(app), keys...)
			out := a.View()
			if w, h := lipgloss.Width(out), lipgloss.Height(out); w > size[0] || h > size[1] {
				t.Errorf("%s at %dx%d is %dx%d", name, size[0], size[1], w, h)
			}
			if name == "instance" && !strings.Contains(out, "Launch Sandboxed") {
				t.Errorf("no launch button at %dx%d", size[0], size[1])
			}
		}
	}
}

func TestSettingsAreSavedPerInstance(t *testing.T) {
	a := testApp(t)
	a = press(t, a, "2", "enter", "esc", "esc") // choose the first instance
	a = press(t, a, "3", "down", "enter")       // local network for it
	s, err := a.l.Store.Settings()
	if err != nil {
		t.Fatal(err)
	}
	if !s.For(a.chosen).LAN || s.For("something else").LAN {
		t.Errorf("LAN should be on for %q only: %+v", a.chosen, s)
	}
	if s.Profiles == "" {
		t.Error("saving a toggle lost the other settings")
	}
}
