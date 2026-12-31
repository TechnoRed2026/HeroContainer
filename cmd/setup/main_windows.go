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

// errCancelled means the window was closed without installing.
var errCancelled = errors.New("cancelled")

func main() {
	err := run(os.Args[1:])
	if errors.Is(err, errCancelled) {
		os.Exit(2) // get.ps1 tells this from an install
	}
	if err != nil {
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
	// /S installs without any window; /open starts HeroContainer afterwards.
	if len(args) > 0 && args[0] == "/S" {
		err := setup.Silent()
		if len(args) > 1 && args[1] == "/open" {
			if err != nil {
				window.Message("HeroContainer Setup", "The update was not installed.\n\n"+err.Error(), false)
			}
			if !paths.Installed() {
				return errors.New("HeroContainer is not installed")
			}
			return setup.OpenApp()
		}
		return err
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
		Width: 680, Height: 600, MinW: 560, MinH: 520,
		Handle: setup.Call,
	})
	if errors.Is(err, window.ErrNoWebView) {
		return ask(setup)
	}
	if err == nil && !setup.Done {
		return errCancelled
	}
	return err
}

// ask installs with message boxes, for a PC that cannot show the window.
func ask(s *install.Setup) error {
	if !window.Message("HeroContainer Setup", "Install HeroContainer for your Windows user?\n\n"+s.Paths.Dir, true) {
		return errCancelled
	}
	if err := s.Install(true, true); err != nil {
		return err
	}
	window.Message("HeroContainer Setup", "Installed. You find HeroContainer in the Start menu.", false)
	return nil
}
