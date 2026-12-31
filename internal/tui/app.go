package tui

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"herocontainer/internal/launcher"
	"herocontainer/internal/sandbox"
	"herocontainer/internal/store"
)

type screen int

const (
	sMenu screen = iota
	sPick
	sInstance
	sLaunch
	sSettings
	sText
	sRunning
	sCleanup
	sChecks
)

var menu = []string{"Launch Minecraft", "Select Instance", "Sandbox Settings", "Security Self-Test",
	"Running Instances", "Diagnostics", "Cleanup", "Exit"}

var buttons = []string{"Launch Sandboxed", "Dry Run", "Back"}

var toggles = []struct{ key, label, help string }{
	{"internet", "Internet", "Login checks, online servers, skins. Off means singleplayer only."},
	{"lan", "Local network", "Other devices at home: LAN worlds and home servers."},
	{"clipboard", "Clipboard", "On lets every mod read whatever you copy, passwords included."},
	{"mouse", "Mouse capture", "Needed to look around. Lets the game move and trap the pointer."},
}

type app struct {
	version string
	l       *launcher.Launcher
	w, h    int
	at      screen
	from    screen // where the text screen goes back to

	row     int // menu
	entries []launcher.Entry
	pick    int
	chosen  string // instance name, "" for none
	button  int

	settings store.Settings
	setting  int
	forAll   bool // change the defaults instead of the chosen instance

	title  string
	lines  []string
	scroll int

	watch   *launcher.Watcher
	state   launcher.State
	running []store.Record
	run     int
	left    []string // identities with rules left behind

	checks model
	status string
	bad    bool
}

type clockMsg time.Time

func clock() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return clockMsg(t) })
}

// Run shows the interface until the user quits.
func Run(version string, l *launcher.Launcher) error {
	_, err := tea.NewProgram(newApp(version, l), tea.WithAltScreen()).Run()
	return err
}

func newApp(version string, l *launcher.Launcher) app {
	return app{version: version, l: l, checks: newChecks(version), status: "choose with ↑↓ and Enter, or press a number"}
}

func (a app) Init() tea.Cmd { return clock() }

func (a *app) say(format string, args ...any) { a.status, a.bad = fmt.Sprintf(format, args...), false }
func (a *app) fail(err error)                 { a.status, a.bad = err.Error(), true }

func (a app) entry() (launcher.Entry, bool) {
	i := slices.IndexFunc(a.entries, func(e launcher.Entry) bool { return e.Name == a.chosen })
	if i < 0 {
		return launcher.Entry{}, false
	}
	return a.entries[i], true
}

func (a *app) reload() {
	entries, err := a.l.Instances()
	if err != nil {
		a.entries = nil
		a.fail(fmt.Errorf("could not list instances: %w", err))
		return
	}
	a.entries = entries
	a.pick = max(0, min(a.pick, len(entries)-1))
}

func (a *app) refresh() {
	switch a.at {
	case sRunning:
		running, err := a.l.Running()
		if err != nil {
			a.fail(err)
			return
		}
		a.running = running
		a.run = max(0, min(a.run, len(running)-1))
	case sLaunch:
		state, err := a.watch.Poll()
		if err != nil {
			a.fail(err)
			return
		}
		a.state = state
	}
}

func (a *app) show(title, text string) {
	a.from, a.at, a.title, a.scroll = a.at, sText, title, 0
	a.lines = strings.Split(strings.TrimRight(text, "\n"), "\n")
}

func (a app) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.w, a.h = msg.Width, msg.Height
		next, cmd := a.checks.Update(msg)
		a.checks = next.(model)
		return a, cmd
	case clockMsg:
		a.refresh()
		return a, clock()
	case tea.KeyMsg:
		return a.key(msg)
	}
	next, cmd := a.checks.Update(msg)
	a.checks = next.(model)
	return a, cmd
}

func (a app) key(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if a.at == sChecks {
		leave := k == "q" || (k == "esc" && a.checks.view == viewChecks)
		if leave && !a.checks.running {
			a.at = sMenu
			return a, nil
		}
		if k == "q" || k == "ctrl+c" && a.checks.running {
			k = "q" // the checks screen explains that it must finish first
		}
		next, cmd := a.checks.Update(msg)
		a.checks = next.(model)
		return a, cmd
	}
	if k == "ctrl+c" {
		return a, tea.Quit
	}
	up, down := k == "up" || k == "k", k == "down" || k == "j"
	back := k == "esc" || k == "q" || k == "backspace"
	move := func(v *int, n int) {
		if up {
			*v = max(0, *v-1)
		}
		if down {
			*v = max(0, min(*v+1, n-1))
		}
	}
	switch a.at {
	case sMenu:
		if back {
			return a, tea.Quit
		}
		move(&a.row, len(menu))
		if len(k) == 1 && k[0] >= '1' && k[0] <= '8' {
			a.row, k = int(k[0]-'1'), "enter"
		}
		if k == "enter" {
			return a.choose()
		}
	case sPick:
		move(&a.pick, len(a.entries))
		switch {
		case back:
			a.at = sMenu
		case k == "enter" && len(a.entries) > 0:
			a.chosen, a.at, a.button = a.entries[a.pick].Name, sInstance, 0
			a.say("%s selected", a.chosen)
		}
	case sInstance:
		if k == "left" || k == "h" {
			a.button = max(0, a.button-1)
		}
		if k == "right" || k == "l" || k == "tab" {
			a.button = (a.button + 1) % len(buttons)
		}
		switch {
		case back:
			a.at = sPick
		case k == "enter":
			return a.press()
		}
	case sSettings:
		move(&a.setting, len(toggles))
		switch {
		case back:
			a.at = sMenu
		case k == "tab" && a.chosen != "":
			a.forAll = !a.forAll
		case k == "enter" || k == " ":
			a.toggle()
		}
	case sText:
		page := max(1, a.bodyHeight()-4)
		switch {
		case back:
			a.at = a.from
		case up:
			a.scroll--
		case down:
			a.scroll++
		case k == "pgup":
			a.scroll -= page
		case k == "pgdown" || k == " ":
			a.scroll += page
		}
		a.scroll = max(0, min(a.scroll, len(a.lines)-page))
	case sLaunch:
		switch {
		case back:
			a.at = sInstance
		case k == "s" && a.state.Running:
			a.stop(a.state.Record.Identity)
		}
	case sRunning:
		move(&a.run, len(a.running))
		switch {
		case back:
			a.at = sMenu
		case k == "s" && len(a.running) > 0:
			a.stop(a.running[a.run].Identity)
		}
	case sCleanup:
		switch {
		case back || k == "n":
			a.at = sMenu
		case k == "y" && len(a.left) > 0:
			done, err := a.l.Cleanup()
			if err != nil {
				a.fail(err)
			} else {
				a.say("removed the leftover rules of %d game(s)", len(done))
			}
			a.left, a.at = nil, sMenu
		}
	}
	return a, nil
}

func (a *app) stop(identity string) {
	if err := sandbox.Stop(identity); err != nil {
		a.fail(err)
		return
	}
	a.say("asked the game to stop")
}

func (a app) choose() (tea.Model, tea.Cmd) {
	switch a.row {
	case 0, 1:
		a.reload()
		if _, ok := a.entry(); ok && a.row == 0 {
			a.at, a.button = sInstance, 0
		} else {
			a.at = sPick
		}
	case 2:
		s, err := a.l.Store.Settings()
		if err != nil {
			a.fail(err)
			return a, nil
		}
		a.settings, a.at, a.forAll = s, sSettings, a.chosen == ""
	case 3:
		a.at = sChecks
	case 4:
		a.at = sRunning
		a.refresh()
	case 5:
		a.show("DIAGNOSTICS", a.diagnostics())
	case 6:
		left, err := sandbox.Leftovers()
		if err != nil {
			a.fail(err)
			return a, nil
		}
		a.left, a.at = left, sCleanup
	case 7:
		return a, tea.Quit
	}
	return a, nil
}

func (a app) press() (tea.Model, tea.Cmd) {
	e, ok := a.entry()
	if !ok {
		a.at = sPick
		return a, nil
	}
	switch a.button {
	case 0:
		a.watch, a.state, a.at = a.l.Watch(e.Dir), launcher.State{}, sLaunch
		a.refresh()
		a.say("waiting for you to press Play in Modrinth")
		if e.Own != nil && !e.Running {
			if err := launcher.Spawn(e.Name); err != nil {
				a.fail(err)
				return a, nil
			}
			a.say("starting; the first time it downloads the game, which takes a while")
		}
	case 1:
		plan, err := a.l.DryRun(e.Instance, "")
		if err != nil {
			a.fail(err)
			return a, nil
		}
		a.show("DRY RUN · "+e.Name, plan)
		a.say("nothing was started or changed")
	case 2:
		a.at = sPick
	}
	return a, nil
}

func (a *app) toggle() {
	// Read again, so a change made in the file meanwhile is not lost.
	s, err := a.l.Store.Settings()
	if err != nil {
		a.fail(err)
		return
	}
	name := a.chosen
	if a.forAll {
		name = ""
	}
	t := toggles[a.setting]
	on := !enabled(s.For(name), t.key)
	if err := s.Set(name, t.key, on); err != nil {
		a.fail(err)
		return
	}
	if err := a.l.Store.SaveSettings(s); err != nil {
		a.fail(err)
		return
	}
	a.settings = s
	a.say("saved; used from the next launch")
}

func enabled(e store.Effective, key string) bool {
	return map[string]bool{"internet": e.Internet, "lan": e.LAN, "clipboard": e.Clipboard, "mouse": e.Mouse}[key]
}

func (a app) diagnostics() string {
	var b strings.Builder
	line := func(name, value string) { fmt.Fprintf(&b, "%-16s %s\n", name, value) }
	line("HeroContainer", a.version+" on "+runtime.GOOS+"/"+runtime.GOARCH)
	line("data folder", a.l.Store.Dir)
	line("settings", a.l.Store.SettingsFile())
	if _, err := a.l.Store.Settings(); err != nil {
		line("", "PROBLEM: "+err.Error())
	}
	wrapper, found := launcher.Wrapper()
	line("wrapper line", wrapper)
	if !found {
		line("", "PROBLEM: herocontainerw.exe is not next to this program")
	}
	if p, err := a.l.Profiles(); err != nil {
		line("instances", "PROBLEM: "+err.Error())
	} else if entries, err := a.l.Instances(); err != nil {
		line("instances", "PROBLEM: "+err.Error())
	} else {
		line("instances", fmt.Sprintf("%d in %s", len(entries), p))
	}
	if left, err := sandbox.Leftovers(); err == nil {
		line("leftover rules", fmt.Sprintf("%d game(s)", len(left)))
	}
	records, err := a.l.Store.Records()
	if err != nil {
		line("launches", "PROBLEM: "+err.Error())
	}
	b.WriteString("\nLAST LAUNCHES\n")
	if len(records) == 0 {
		b.WriteString("  none yet\n")
	}
	for _, r := range records {
		b.WriteString("\n" + launcher.Describe(r, r.Ended.IsZero() && sandbox.Running(r.Identity), time.Now()))
	}
	return b.String()
}

func (a app) bodyHeight() int { return model{w: a.w, h: a.h}.bodyHeight() }

// panel is a titled box; lines that are too long are cut, and the view keeps
// the selected line on screen.
func panel(width, height int, title string, lines []string, selected int) string {
	inner := width - 4
	rows := max(1, height-4)
	top := max(0, min(selected-rows/2, len(lines)-rows))
	out := []string{fg(cPink).Bold(true).Render(cut(title, inner)), fg(cPanel).Render(strings.Repeat("─", inner))}
	for i := top; i < min(top+rows, len(lines)); i++ {
		out = append(out, lipgloss.NewStyle().MaxWidth(inner).Render(lines[i]))
	}
	return box(width, height, cViolet, strings.Join(out, "\n"))
}

func item(label string, selected bool, width int) string {
	if !selected {
		return "  " + fg(cText).Render(cut(label, width-2))
	}
	row := lipgloss.NewStyle().Background(lipgloss.Color(cSel))
	return row.Foreground(lipgloss.Color(cPink)).Render("▌ ") +
		row.Foreground(lipgloss.Color(cText)).Bold(true).Width(width-2).Render(cut(label, width-2))
}

func plainLines(text []string, width int) []string {
	out := make([]string, len(text))
	for i, l := range text {
		color := cText
		switch {
		case strings.Contains(l, "WARNING") || strings.Contains(l, "PROBLEM") || strings.Contains(l, "NOT blocked"):
			color = cYellow
		case l != "" && !strings.HasPrefix(l, " "):
			color = cCyan
		}
		out[i] = fg(color).Render(cut(l, width))
	}
	return out
}

// wrapped breaks long lines instead of cutting them, for instructions.
func wrapped(text string, width int) []string {
	return strings.Split(lipgloss.NewStyle().Width(width).Foreground(lipgloss.Color(cText)).
		Render(strings.TrimRight(text, "\n")), "\n")
}

func (a app) View() string {
	if a.w == 0 {
		return ""
	}
	if a.w < 50 || a.h < 14 {
		return "Make the window bigger (at least 50×14)."
	}
	if a.at == sChecks {
		return a.checks.View()
	}
	h, inner := a.bodyHeight(), a.w-4
	var body string
	var keys []string
	switch a.at {
	case sMenu:
		lines := make([]string, len(menu))
		for i, m := range menu {
			lines[i] = item(fmt.Sprintf("%d  %s", i+1, m), i == a.row, inner)
		}
		title := "MENU"
		if a.chosen != "" {
			title += " · " + a.chosen
		}
		body = panel(a.w, h, title, lines, a.row)
		keys = []string{key("↑↓", "select"), key("enter", "open"), key("q", "quit")}
	case sPick:
		var lines []string
		for i, e := range a.entries {
			state := ""
			if e.Running {
				state = "  ● running"
			}
			lines = append(lines, item(fmt.Sprintf("%s%s   %s %s · %d mods", e.Name, state,
				unknown(e.Info.Loader), e.Info.Minecraft, e.Mods), i == a.pick, inner))
		}
		if len(lines) == 0 {
			lines = wrapped("No instances yet. Create one in the HeroContainer window.", inner)
		}
		body = panel(a.w, h, "INSTANCES", lines, a.pick)
		keys = []string{key("↑↓", "select"), key("enter", "choose"), key("esc", "back")}
	case sInstance:
		body = a.instancePage(h)
		keys = []string{key("←→", "button"), key("enter", "press"), key("esc", "back")}
	case sSettings:
		body = a.settingsPage(h)
		keys = []string{key("↑↓", "select"), key("enter", "on/off"), key("tab", "scope"), key("esc", "back")}
	case sText:
		body = panel(a.w, h, a.title, plainLines(a.lines, inner)[a.scroll:], 0)
		keys = []string{key("↑↓", "scroll"), key("esc", "back")}
	case sLaunch:
		body = a.launchPage(h)
		keys = []string{key("esc", "back")}
		if a.state.Running {
			keys = []string{key("s", "stop game"), key("esc", "back")}
		}
	case sRunning:
		var lines []string
		selected := 0
		for i, r := range a.running {
			if i == a.run {
				selected = len(lines)
			}
			lines = append(lines, item(r.Instance, i == a.run, inner))
			if i == a.run {
				text := launcher.Describe(r, true, time.Now())
				_, details, _ := strings.Cut(strings.TrimRight(text, "\n"), "\n")
				lines = append(lines, plainLines(strings.Split(details, "\n"), inner)...)
			}
		}
		if len(lines) == 0 {
			lines = wrapped("No game is running in HeroContainer.", inner)
		}
		// Keep the chosen game's details on screen, below its name.
		body = panel(a.w, h, "RUNNING INSTANCES", lines[selected:], 0)
		keys = []string{key("↑↓", "select"), key("s", "stop"), key("esc", "back")}
	case sCleanup:
		text := "Nothing is left behind: no folder rules, drive letters or mouse rights from earlier runs."
		keys = []string{key("esc", "back")}
		if len(a.left) > 0 {
			text = "A run ended without cleaning up. Remove its folder rules and drive letters?\n\n  " +
				strings.Join(a.left, "\n  ") + "\n\nNo files, worlds or settings are deleted."
			keys = []string{key("y", "remove"), key("n", "keep")}
		}
		body = panel(a.w, h, "CLEANUP", wrapped(text, inner), 0)
	}
	color, mark := cGreen, "✓"
	if a.bad {
		color, mark = cRed, "✗"
	}
	status := " " + fg(color).Render(mark) + " " + fg(cText).Render(cut(strings.ReplaceAll(a.status, "\n", " "), a.w-4))
	header := model{version: a.version, w: a.w, h: a.h}.header()
	return header + "\n" + body + "\n" + status + "\n" +
		lipgloss.NewStyle().MaxWidth(a.w).Render(" "+strings.Join(keys, "  "))
}

func unknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

func (a app) instancePage(h int) string {
	e, ok := a.entry()
	if !ok {
		return panel(a.w, h, "INSTANCE", wrapped("This instance is gone.", a.w-4), 0)
	}
	inner := a.w - 4
	source := ""
	if e.Verified {
		source = "  (last launch)"
	} else if e.Info.Loader != "" || e.Info.Minecraft != "" {
		source = "  (from its log, unverified)"
	}
	settings, err := a.l.Store.Settings()
	if err != nil {
		return panel(a.w, h, e.Name, wrapped(err.Error(), inner), 0)
	}
	set := settings.For(e.Name)
	network := map[[2]bool]string{{true, false}: "internet only", {true, true}: "internet and local network",
		{false, true}: "local network only", {false, false}: "blocked"}[[2]bool{set.Internet, set.LAN}]
	java := e.Java
	if set.Java != "" {
		java = "from your settings: " + set.Java
	}
	field := func(name, value, color string) string {
		return fg(cDim).Render(fmt.Sprintf("%-12s", name)) + fg(color).Render(cut(value, inner-12))
	}
	mods := fmt.Sprint(e.Mods)
	if e.Disabled > 0 {
		mods += fmt.Sprintf("  (+%d turned off)", e.Disabled)
	}
	lines := []string{
		field("Instance", e.Name, cText),
		field("Minecraft", unknown(e.Info.Minecraft)+source, cText),
		field("Loader", strings.TrimSpace(unknown(e.Info.Loader)+" "+e.Info.LoaderVersion), cText),
		field("Java", unknown(java), cText),
		field("Mods", mods, cText),
		field("Sandbox", "Windows AppContainer", cGreen),
		field("Network", network, cText),
		field("Microphone", "NOT blocked (Windows cannot)", cYellow),
	}
	var row []string
	for i, b := range buttons {
		style := lipgloss.NewStyle().Padding(0, 1).Foreground(lipgloss.Color(cText)).Background(lipgloss.Color(cPanel))
		if i == a.button {
			style = style.Background(lipgloss.Color(cPink)).Foreground(lipgloss.Color(cBG)).Bold(true)
		}
		row = append(row, style.Render(b))
	}
	// The buttons stay visible even when the window is short.
	rows := max(1, h-4)
	if len(lines)+2 > rows {
		lines = lines[:max(0, rows-1)]
	} else {
		lines = append(lines, "")
	}
	lines = append(lines, strings.Join(row, "  "))
	return panel(a.w, h, "INSTANCE", lines, 0)
}

func (a app) settingsPage(h int) string {
	inner := a.w - 4
	scope, name := "every instance without its own setting", ""
	if !a.forAll {
		scope, name = a.chosen, a.chosen
	}
	set := a.settings.For(name)
	var lines []string
	for i, t := range toggles {
		state := "off"
		if enabled(set, t.key) {
			state = "ON"
		}
		lines = append(lines, item(fmt.Sprintf("%-16s %s", t.label, state), i == a.setting, inner))
	}
	lines = append(lines, "")
	lines = append(lines, wrapped(toggles[a.setting].help, inner)...)
	lines = append(lines, "", fg(cYellow).Render(cut("Microphone and screen capture cannot be blocked.", inner)),
		fg(cDim).Render(cut("Java and extra folders: "+a.l.Store.SettingsFile(), inner)))
	return panel(a.w, h, "SANDBOX SETTINGS · "+scope, lines, a.setting)
}

func (a app) launchPage(h int) string {
	inner := a.w - 4
	var lines []string
	switch s := a.state; {
	case s.Unprotected:
		lines = wrapped("WARNING: the game started WITHOUT HeroContainer. Close it now, then check the Wrapper box "+
			"in this instance's Launch hooks.", inner)
		for i := range lines {
			lines[i] = fg(cRed).Bold(true).Render(lines[i])
		}
	case s.Record != nil:
		text := launcher.Describe(*s.Record, s.Running, time.Now())
		lines = plainLines(strings.Split(strings.TrimRight(text, "\n"), "\n"), inner)
	default:
		if e, ok := a.entry(); ok && e.Own != nil {
			lines = wrapped("Getting the game ready and starting it in the sandbox. The first time it is downloaded, which takes a while.", inner)
			break
		}
		lines = wrapped(launcher.Setup(`"`+a.chosen+`"`), inner)
	}
	return panel(a.w, h, "LAUNCH · "+a.chosen, lines, 0)
}
