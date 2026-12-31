// Package update tells whether a newer HeroContainer is out, and how to get it:
// the source is pulled from its repository and built on this PC.
package update

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"herocontainer/internal/download"
)

const (
	// Repo is where the source comes from.
	Repo       = "https://github.com/TechnoRed2026/HeroContainer.git"
	versionURL = "https://raw.githubusercontent.com/TechnoRed2026/HeroContainer/main/internal/version/version.go"
)

var number = regexp.MustCompile(`const Number = "(\d{1,4}\.\d{1,4}\.\d{1,4})"`)

// Status is what is known about updates.
type Status struct {
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	Busy      bool   `json:"busy"`
	Checked   string `json:"checked"`
	Error     string `json:"error"`
}

// Updater looks for a newer version.
type Updater struct {
	web     *download.Client
	current string

	mu     sync.Mutex
	status Status
}

// New makes an Updater for the version that is running.
func New(web *download.Client, current string) *Updater {
	return &Updater{web: web, current: current}
}

// Status is the result of the last check.
func (u *Updater) Status() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.status
}

// Check reads the newest version number. It does nothing while a check runs.
func (u *Updater) Check(ctx context.Context) error {
	u.mu.Lock()
	if u.status.Busy {
		u.mu.Unlock()
		return nil
	}
	u.status.Busy = true
	u.mu.Unlock()

	latest, err := u.latest(ctx)

	u.mu.Lock()
	defer u.mu.Unlock()
	u.status.Busy = false
	if err != nil {
		u.status.Error = err.Error()
		return err
	}
	u.status = Status{Latest: latest, Available: Newer(latest, u.current), Checked: time.Now().Format("15:04")}
	return nil
}

func (u *Updater) latest(ctx context.Context) (string, error) {
	data, err := u.web.Bytes(ctx, versionURL)
	if err != nil {
		return "", fmt.Errorf("look for a new version: %w", err)
	}
	m := number.FindSubmatch(data)
	if m == nil {
		return "", errors.New("the newest version number cannot be read")
	}
	return string(m[1]), nil
}

// Newer reports whether version a comes after b.
func Newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(x), len(y)) {
		var m, n int
		if i < len(x) {
			m, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			n, _ = strconv.Atoi(y[i])
		}
		if m != n {
			return m > n
		}
	}
	return false
}

// Command is what cmd.exe is given to update the copy of the source in src, and
// to clone it first when it is not there yet. The window that runs it stays open
// only when something fails.
func Command(src string, cloned bool) (string, error) {
	// cmd.exe would read these as something else than part of a folder's name.
	if strings.ContainsAny(src, "\"%\r\n") {
		return "", fmt.Errorf("the source folder %q has a character that cannot be used", src)
	}
	if cloned {
		return `/s /c "call "` + src + `\scripts\update.bat" || pause"`, nil
	}
	return `/s /c "git clone --depth 1 ` + Repo + ` "` + src + `" && call "` + src + `\scripts\install.bat" || pause"`, nil
}
