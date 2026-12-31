// Command setup is HeroContainer-Setup.exe: the programs are inside it, and it
// installs them for the current Windows user. scripts/build fills payload/
// before building it.
package main

import (
	"embed"
	"errors"
	"io/fs"
	"os"

	"herocontainer/internal/gui"
	"herocontainer/internal/install"
	"herocontainer/internal/version"
	"herocontainer/internal/window"
)

//go:embed all:payload
var payload embed.FS

func main() {
	if err := run(os.Args[1:]); err != nil {
		window.Message("HeroContainer Setup", err.Error(), false)
		os.Exit(1)
	}
}

func run(args []string) error {
	files, err := fs.Sub(payload, "payload")
	if err != nil {
		return err
	}
	paths, err := install.ThisPC()
	if err != nil {
		return err
	}
	setup := &install.Setup{Version: version.Number, Files: files, Paths: paths}
	// /S installs without any window.
	if len(args) == 1 && args[0] == "/S" {
		return setup.Install(false)
	}
	html, err := gui.Page("setup")
	if err != nil {
		return err
	}
	temp, err := os.MkdirTemp("", "herocontainer-setup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	err = window.Run(window.Options{
		Title: "HeroContainer Setup", HTML: html, Data: temp,
		Width: 680, Height: 720, MinW: 560, MinH: 520,
		Handle: setup.Call,
	})
	if errors.Is(err, window.ErrNoWebView) {
		return ask(setup)
	}
	return err
}

// ask installs with message boxes, for a PC that cannot show the window.
func ask(s *install.Setup) error {
	if !window.Message("HeroContainer Setup", "Install HeroContainer for your Windows user?\n\n"+s.Paths.Dir, true) {
		return nil
	}
	if err := s.Install(true); err != nil {
		return err
	}
	window.Message("HeroContainer Setup", "Installed. In Modrinth: Settings, Instance defaults, Wrapper hook, enter:\n\n"+
		s.WrapperLine()+"\n\n(Press Ctrl+C here to copy this text.)", false)
	return nil
}
