package update

import (
	"context"
	"strings"
	"testing"

	"herocontainer/internal/fakeweb"
	"herocontainer/internal/version"
)

func TestCheck(t *testing.T) {
	w := fakeweb.New()
	u := New(w.Client(), "0.9.0")
	for latest, newer := range map[string]bool{"0.10.0": true, "0.9.0": false, "0.8.9": false} {
		w.Pages[versionURL] = []byte("package version\n\nconst Number = \"" + latest + "\"\n")
		if err := u.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
		if s := u.Status(); s.Latest != latest || s.Available != newer || s.Busy {
			t.Fatal(latest, s)
		}
	}
	w.Pages[versionURL] = []byte("something else")
	if u.Check(context.Background()) == nil || u.Status().Error == "" || u.Status().Busy {
		t.Fatal(u.Status())
	}
	if !number.MatchString(`const Number = "` + version.Number + `"`) {
		t.Fatal("this version's number would not be read")
	}
}

func TestCommand(t *testing.T) {
	src := `C:\Users\A & B\AppData\Local\HeroContainer\src`
	got, err := Command(src, true)
	if err != nil || got != `/s /c "call "`+src+`\scripts\update.bat" || pause"` {
		t.Fatal(got, err)
	}
	if got, err = Command(src, false); err != nil || !strings.Contains(got, "git clone") || !strings.Contains(got, `install.bat" || pause"`) {
		t.Fatal(got, err)
	}
	if _, err := Command(`C:\%TEMP%`, true); err == nil {
		t.Fatal("accepted a folder cmd.exe would rewrite")
	}
}
