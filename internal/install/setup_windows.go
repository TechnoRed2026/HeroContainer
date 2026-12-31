package install

import (
	"context"
	"io/fs"

	"herocontainer/internal/selftest"
	"herocontainer/internal/window"
)

// Setup answers the setup page.
type Setup struct {
	Version string
	Files   fs.FS
	Paths   Paths
}

// Info is what the setup page starts with.
type Info struct {
	Version string `json:"version"`
	Dir     string `json:"dir"`
	Old     bool   `json:"old"`
}

type testSummary struct {
	OK      bool     `json:"ok"`
	Summary string   `json:"summary"`
	Failed  []string `json:"failed"`
}

// Install does the whole installation.
func (s *Setup) Install(desktop bool) error {
	if err := gamesRunning(); err != nil {
		return err
	}
	return Install(s.Paths, Request{Files: s.Files, Desktop: desktop, Version: s.Version}, windowsSystem{})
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
		return Info{Version: s.Version, Dir: s.Paths.Dir, Old: s.Paths.Installed()}, nil
	case "install":
		return nil, s.Install(r.Value)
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
