// Package tui is the terminal interface, in the HeroSSH style.
package tui

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"herocontainer/internal/selftest"
)

// The "hero" theme from HeroSSH.
const (
	cBG     = "#0d0e17"
	cText   = "#d8dcf0"
	cDim    = "#72758a"
	cPink   = "#ff4ecd"
	cViolet = "#7b61ff"
	cCyan   = "#00e5ff"
	cGreen  = "#3dffa2"
	cYellow = "#ffd166"
	cRed    = "#ff5577"
	cPanel  = "#3b3177"
	cSel    = "#3b3f66"
)

var logo = []string{
	"█ █ █▀▀ █▀█ █▀█  █▀▀ █▀█ █▄ █ ▀█▀ ▄▀█ █ █▄ █ █▀▀ █▀█",
	"█▀█ ██▄ █▀▄ █▄█  █▄▄ █▄█ █ ▀█  █  █▀█ █ █ ▀█ ██▄ █▀▄",
}

func fg(c string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(c)) }

// gradient colors a line from pink through violet to cyan.
func gradient(s string) string {
	stops := [][3]int{{0xff, 0x4e, 0xcd}, {0x7b, 0x61, 0xff}, {0x00, 0xe5, 0xff}}
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		t := float64(i) / float64(max(1, len(runes)-1)) * float64(len(stops)-1)
		k := min(int(t), len(stops)-2)
		f := t - float64(k)
		mix := func(n int) int { return stops[k][n] + int(float64(stops[k+1][n]-stops[k][n])*f) }
		b.WriteString(fg(fmt.Sprintf("#%02x%02x%02x", mix(0), mix(1), mix(2))).Render(string(r)))
	}
	return b.String()
}

type view int

const (
	viewChecks view = iota
	viewRules
)

type model struct {
	version string
	w, h    int
	report  selftest.Report
	sel     int
	view    view
	scroll  int
	rules   []string
	running bool
	frame   int
	status  string
	bad     bool // status is an error
}

type doneMsg struct {
	report selftest.Report
	err    error
}
type rulesMsg struct {
	text string
	err  error
}
type tickMsg struct{}

func tick() tea.Cmd {
	return tea.Tick(90*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

func runTests() tea.Msg {
	r, err := selftest.Run(context.Background())
	return doneMsg{r, err}
}

func loadRules() tea.Msg {
	p, err := selftest.DryRun()
	return rulesMsg{p.String(), err}
}

func newChecks(version string) model {
	return model{version: version, report: selftest.PendingReport(), status: "press r to run the tests"}
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		if m.running {
			m.frame++
			return m, tick()
		}
	case doneMsg:
		m.running, m.report = false, msg.report
		switch {
		case msg.err != nil:
			m.status, m.bad = msg.err.Error(), true
		case !msg.report.OK():
			m.status, m.bad = msg.report.Summary()+"  ·  press s to save the report", true
			for i, r := range msg.report.Results {
				if r.Status == selftest.Fail || r.Status == selftest.Errored {
					m.sel = i
					break
				}
			}
		default:
			m.status, m.bad = msg.report.Summary()+"  ·  press s to save the report", false
		}
	case rulesMsg:
		if msg.err != nil {
			m.status, m.bad = msg.err.Error(), true
		} else {
			m.view, m.scroll = viewRules, 0
			m.rules = strings.Split(strings.TrimRight(msg.text, "\n"), "\n")
			m.status, m.bad = "these rules apply to the test run; nothing was started", false
		}
	case tea.KeyMsg:
		return m.key(msg.String())
	}
	return m, nil
}

func (m model) key(k string) (tea.Model, tea.Cmd) {
	page := max(1, m.bodyHeight()-4)
	move := func(d int) {
		if m.view == viewRules {
			m.scroll = max(0, min(m.scroll+d, len(m.rules)-page))
		} else {
			m.sel = max(0, min(m.sel+d, len(m.report.Results)-1))
		}
	}
	switch k {
	case "q", "ctrl+c":
		if m.running && k == "q" {
			m.status, m.bad = "wait for the tests to finish so folder rules are removed", true
			return m, nil
		}
		return m, tea.Quit
	case "up", "k":
		move(-1)
	case "down", "j":
		move(1)
	case "pgup":
		move(-page)
	case "pgdown", " ":
		move(page)
	case "home":
		move(-1 << 20)
	case "end":
		move(1 << 20)
	case "esc":
		m.view = viewChecks
	case "r":
		if !m.running {
			m.running, m.view, m.report = true, viewChecks, selftest.PendingReport()
			m.status, m.bad = "running inside the sandbox…", false
			return m, tea.Batch(runTests, tick())
		}
	case "d":
		if m.view == viewRules {
			m.view = viewChecks
		} else if !m.running {
			return m, loadRules
		}
	case "s":
		if m.running || m.report.Count(selftest.Pending) > 0 {
			m.status, m.bad = "run the tests first", true
		} else if err := os.WriteFile("herocontainer-report.txt", []byte(m.report.String()), 0o600); err != nil {
			m.status, m.bad = err.Error(), true
		} else {
			m.status, m.bad = "saved herocontainer-report.txt in the current folder", false
		}
	}
	return m, nil
}

func icon(s selftest.Status) (string, string) {
	switch s {
	case selftest.Pass:
		return "✓", cGreen
	case selftest.Fail:
		return "✗", cRed
	case selftest.Errored:
		return "!", cRed
	case selftest.Skip:
		return "–", cYellow
	case selftest.Note:
		return "i", cCyan
	}
	return "·", cDim
}

func (m model) bodyHeight() int {
	header := 4
	if m.w < 74 || m.h < 26 {
		header = 2
	}
	return max(6, m.h-header-2)
}

func (m model) header() string {
	chips := fmt.Sprintf("v%s  ·  %s", m.version, runtime.GOOS)
	if m.w < 74 || m.h < 26 {
		return " " + gradient("HERO CONTAINER") + "  " + fg(cDim).Render(chips) + "\n" +
			gradient(strings.Repeat("━", max(1, m.w)))
	}
	side := ""
	if m.w >= 100 {
		side = "   " + fg(cText).Bold(true).Render("Minecraft Sandbox") + "  " + fg(cDim).Render(chips)
	}
	return "\n  " + gradient(logo[0]) + side + "\n  " + gradient(logo[1]) + "\n" +
		gradient(strings.Repeat("━", max(1, m.w)))
}

func box(width, height int, border, content string) string {
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(border)).
		Padding(0, 1).Width(width - 2).Height(height - 2).MaxHeight(height).Render(content)
}

// cut shortens s to w columns; wide characters count as two.
func cut(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r)) > w-1 {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

func (m model) list(width, height int) string {
	inner := width - 4
	done := len(m.report.Results) - m.report.Count(selftest.Pending)
	title := fg(cPink).Bold(true).Render("CHECKS") + "  " + fg(cDim).Render(fmt.Sprintf("%d/%d", done, len(m.report.Results)))
	if m.running {
		title += "  " + fg(cCyan).Render(string([]rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")[m.frame%10]))
	}
	lines := []string{title, fg(cPanel).Render(strings.Repeat("─", inner))}
	rows := max(1, height-4)
	top := max(0, min(m.sel-rows/2, len(m.report.Results)-rows))
	for i := top; i < min(top+rows, len(m.report.Results)); i++ {
		r := m.report.Results[i]
		mark, color := icon(r.Status)
		text := cut(r.Title, inner-5)
		if i == m.sel {
			row := lipgloss.NewStyle().Background(lipgloss.Color(cSel))
			lines = append(lines, row.Foreground(lipgloss.Color(cPink)).Render("▌")+
				row.Foreground(lipgloss.Color(color)).Render(" "+mark+" ")+
				row.Foreground(lipgloss.Color(cText)).Bold(true).Width(inner-4).Render(text))
			continue
		}
		lines = append(lines, "  "+fg(color).Render(mark)+" "+fg(cText).Render(text))
	}
	return box(width, height, cViolet, strings.Join(lines, "\n"))
}

func (m model) detail(width, height int) string {
	r := m.report.Results[m.sel]
	inner := width - 4
	mark, color := icon(r.Status)
	wrap := lipgloss.NewStyle().Width(inner)
	field := func(name, value, c string) string {
		return fg(cDim).Render(fmt.Sprintf("%-9s", name)) +
			lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Width(max(1, inner-9)).Render(value)
	}
	want := map[string]string{selftest.Allowed: "allowed", selftest.Blocked: "blocked", selftest.Info: "just for information"}[r.Want]
	badge := lipgloss.NewStyle().Background(lipgloss.Color(color)).Foreground(lipgloss.Color(cBG)).Bold(true).
		Padding(0, 2).Render(mark + " " + string(r.Status))
	parts := []string{
		gradient(cut(r.Title, inner)), "",
		wrap.Foreground(lipgloss.Color(cText)).Render(r.How), "",
		lipgloss.JoinHorizontal(lipgloss.Top, field("Expected", want, cText)),
		lipgloss.JoinHorizontal(lipgloss.Top, fg(cDim).Render(fmt.Sprintf("%-9s", "Result")),
			lipgloss.NewStyle().Foreground(lipgloss.Color(cText)).Width(max(1, inner-9)).Render(dash(r.Detail))),
		"", badge,
	}
	return box(width, height, cPanel, strings.Join(parts, "\n"))
}

func dash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func (m model) rulesBox(height int) string {
	inner := m.w - 4
	rows := max(1, height-4)
	lines := []string{
		fg(cPink).Bold(true).Render("EXACT RULES") + "  " + fg(cDim).Render(fmt.Sprintf("%d–%d of %d",
			m.scroll+1, min(m.scroll+rows, len(m.rules)), len(m.rules))),
		fg(cPanel).Render(strings.Repeat("─", inner)),
	}
	for i := m.scroll; i < min(m.scroll+rows, len(m.rules)); i++ {
		l := m.rules[i]
		color := cText
		if l != "" && !strings.HasPrefix(l, " ") {
			color = cCyan
		}
		lines = append(lines, fg(color).Render(cut(l, inner)))
	}
	return box(m.w, height, cViolet, strings.Join(lines, "\n"))
}

func key(k, label string) string {
	return lipgloss.NewStyle().Background(lipgloss.Color(cViolet)).Foreground(lipgloss.Color("#ffffff")).
		Bold(true).Padding(0, 1).Render(k) + " " + fg(cDim).Render(label)
}

func (m model) View() string {
	if m.w == 0 {
		return ""
	}
	if m.w < 50 || m.h < 14 {
		return "Make the window bigger (at least 50×14)."
	}
	h := m.bodyHeight()
	var body string
	switch {
	case m.view == viewRules:
		body = m.rulesBox(h)
	case m.w < 84: // narrow: detail under the list
		low := min(12, h/2)
		body = m.list(m.w, h-low) + "\n" + m.detail(m.w, low)
	default:
		left := max(38, m.w*2/5)
		body = lipgloss.JoinHorizontal(lipgloss.Top, m.list(left, h), " ", m.detail(m.w-left-1, h))
	}
	color, mark := cGreen, "✓"
	if m.bad {
		color, mark = cRed, "✗"
	}
	status := " " + fg(color).Render(mark) + " " + fg(cText).Render(cut(m.status, m.w-4))
	keys := " " + strings.Join([]string{key("r", "run tests"), key("d", "rules"), key("↑↓", "select"),
		key("s", "save"), key("q", "menu")}, "  ")
	return m.header() + "\n" + body + "\n" + status + "\n" + lipgloss.NewStyle().MaxWidth(m.w).Render(keys)
}
