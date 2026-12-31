package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"herocontainer/internal/selftest"
)

// The screen must never be wider or taller than the terminal.
func TestViewFits(t *testing.T) {
	for _, size := range [][2]int{{50, 14}, {80, 24}, {84, 26}, {120, 32}, {200, 50}} {
		for _, v := range []view{viewChecks, viewRules} {
			report := selftest.PendingReport()
			report.Results[0].Status, report.Results[0].Detail = selftest.Fail, strings.Repeat("long detail ", 30)
			m := model{version: "0.1.0", w: size[0], h: size[1], report: report, view: v,
				status: strings.Repeat("status ", 40), rules: []string{"FOLDERS", strings.Repeat("x", 300)}}
			out := m.View()
			if w, h := lipgloss.Width(out), lipgloss.Height(out); w > size[0] || h > size[1] {
				t.Errorf("view %d at %dx%d is %dx%d", v, size[0], size[1], w, h)
			}
		}
	}
}
