package install

import (
	"context"
	"io/fs"
	"os"

	"herocontainer/internal/launcher"
	"herocontainer/internal/selftest"
	"herocontainer/internal/window"
)

// Setup answers the setup page.
type Setup struct {
	Version string
	Files   fs.FS
	Paths   Paths
	Done    bool // it was installed
}

// Info is what the setup page starts with.
type Info struct {
	Version string `json:"version"`
	Dir     string `json:"dir"`
	Old     string `json:"old"` // the version that is installed, or ""
	Desktop bool   `json:"desktop"`
	Updates bool   `json:"updates"`
}

type testSummary struct {
	OK      bool     `json:"ok"`
	Summary string   `json:"summary"`
	Failed  []string `json:"failed"`
}

// Install does the whole installation.
func (s *Setup) Install(desktop, command bool) error {
	if err := gamesRunning(); err != nil {
		return err
	}
	err := Install(s.Paths, Request{Files: s.Files, Desktop: desktop, Command: command, Version: s.Version}, windowsSystem{})
	s.Done = s.Done || err == nil
	return err
}

// Silent installs without a window. An update leaves the choices of the first
// install as they are.
func (s *Setup) Silent() error {
	first := !s.Paths.Installed()
	return s.Install(first, first)
}

// setUpdates remembers whether new versions may install themselves.
func setUpdates(on bool) error {
	l, err := launcher.New()
	if err != nil {
		return err
	}
	c, err := l.Store.Settings()
	if err != nil {
		return err
	}
	if c.AutoUpdate() == on {
		return nil
	}
	c.Updates = &on
	return l.Store.SaveSettings(c)
}

// old is the installed version. A copy without an entry in Windows counts too.
func (s *Setup) old() string {
	if !s.Paths.Installed() {
		return ""
	}
	if v := installedVersion(); v != "" {
		return v
	}
	return "an older version"
}

// OpenApp starts the installed window.
func (s *Setup) OpenApp() error {
	cmd := hidden(s.Paths.App())
	cmd.Dir = s.Paths.Dir
	return cmd.Start()
}

func (s *Setup) Call(method, args string) (any, error) {
	r, err := parse(args)
	if err != nil {
		return nil, err
	}
	host := window.Host{Dir: s.Paths.Dir}
	switch method {
	case "setup":
		i := Info{Version: s.Version, Dir: s.Paths.Dir, Old: s.old(), Desktop: true, Updates: true}
		if i.Old != "" { // keep what was chosen before
			_, link := s.Paths.shortcuts()
			_, err := os.Stat(link)
			i.Desktop = err == nil
		}
		if l, err := launcher.New(); err == nil {
			if c, err := l.Store.Settings(); err == nil {
				i.Updates = c.AutoUpdate()
			}
		}
		return i, nil
	case "install":
		if err := s.Install(r.Desktop, r.Command); err != nil {
			return nil, err
		}
		return nil, setUpdates(r.Updates)
	case "selftest":
		report, err := host.SelfTest(context.Background())
		if err != nil {
			return nil, err
		}
		t := testSummary{OK: report.OK(), Summary: report.Summary(), Failed: []string{}}
		for _, res := range report.Results {
			if res.Status == selftest.Fail || res.Status == selftest.Errored {
				t.Failed = append(t.Failed, res.Title+": "+res.Detail)
			}
		}
		return t, nil
	case "openApp":
		return nil, s.OpenApp()
	}
	return nil, errUnknown
}
