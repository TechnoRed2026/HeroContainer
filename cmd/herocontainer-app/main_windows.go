// Command herocontainer-app is HeroContainer's window. It is installed as
// HeroContainerApp.exe next to herocontainer.exe and herocontainerw.exe.
//
// The sandbox and the wrapper do not depend on it: games start protected
// whether this window is open or not.
package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"herocontainer/internal/gui"
	"herocontainer/internal/install"
	"herocontainer/internal/launcher"
	"herocontainer/internal/update"
	"herocontainer/internal/version"
	"herocontainer/internal/window"
)

func main() {
	err := run(os.Args[1:])
	if err != nil {
		window.Message("HeroContainer", err.Error(), false)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 1 && args[0] == "uninstall" {
		return uninstall()
	}
	l, err := launcher.New()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	app := &gui.App{
		Version: version.Number, Launcher: l, Wrapper: launcher.Wrapper,
		Host: window.Host{Dir: filepath.Dir(exe)},
	}
	// Look for a new version now and then; only the button installs it.
	app.Updates = update.New(l.Games.Web, version.Number)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() {
		for {
			app.Updates.Check(ctx) // the Update window shows what went wrong
			select {
			case <-ctx.Done():
				return
			case <-time.After(6 * time.Hour):
			}
		}
	}()
	html, err := gui.Page("app")
	if err != nil {
		return err
	}
	err = window.Run(window.Options{
		Title: "HeroContainer", HTML: html, Data: filepath.Join(l.Store.Dir, "webview"),
		Width: 1100, Height: 760, MinW: 720, MinH: 520,
		Handle: app.Call,
	})
	if errors.Is(err, window.ErrNoWebView) {
		return errors.New(err.Error() + "\n\nGames stay protected without this window; herocontainer.exe has the same features in a terminal.")
	}
	return err
}

func uninstall() error {
	u, err := install.NewUninstaller()
	if err != nil {
		return err
	}
	html, err := gui.Page("uninstall")
	if err != nil {
		return err
	}
	temp, err := os.MkdirTemp("", "herocontainer-uninstall-")
	if err != nil {
		return err
	}
	err = window.Run(window.Options{
		Title: "Uninstall HeroContainer", HTML: html, Data: temp,
		Width: 620, Height: 520, MinW: 520, MinH: 420,
		Handle: u.Call,
	})
	if errors.Is(err, window.ErrNoWebView) {
		return u.Ask()
	}
	return err
}
