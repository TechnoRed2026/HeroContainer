package minecraft

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"herocontainer/internal/download"
)

// fetch gets files that are missing. What another launcher on this PC already
// has is copied from there; only the rest is downloaded. A copy has to match the
// same checksum as a download, so a changed file is never taken over.
func (in *Installer) fetch(ctx context.Context, files []download.File, what string, report Report) error {
	var near, far []download.File
	for _, f := range files {
		if f.Have() {
			continue
		}
		if f.Local = in.elsewhere(f); len(f.Local) > 0 {
			near = append(near, f)
		} else {
			far = append(far, f)
		}
	}
	stage := func(name string) download.Progress {
		return func(done, total int64) { report(name+" "+what, done, total) }
	}
	if err := in.Web.All(ctx, near, stage("Copying")); err != nil {
		return err
	}
	return in.Web.All(ctx, far, stage("Downloading"))
}

// elsewhere finds files of other launchers that may be the one that is wanted.
// They use the same folders, only the version folders have names of their own.
func (in *Installer) elsewhere(f download.File) (out []string) {
	rel, err := filepath.Rel(in.Dir, f.Path)
	if err != nil || !filepath.IsLocal(rel) || (f.SHA1 == "" && f.SHA512 == "") {
		return nil
	}
	for _, root := range in.Others {
		names := []string{filepath.Join(root, rel)}
		if strings.HasPrefix(rel, "versions"+string(filepath.Separator)) && filepath.Ext(rel) == ".jar" {
			mc := strings.TrimSuffix(filepath.Base(rel), ".jar")
			more, _ := filepath.Glob(filepath.Join(root, "versions", mc+"*", "*.jar"))
			names = append(names, more...)
		}
		for _, name := range names {
			if info, err := os.Lstat(name); err == nil && info.Mode().IsRegular() && (f.Size <= 0 || info.Size() == f.Size) {
				out = append(out, name)
			}
		}
	}
	return out
}

var javaRelease = regexp.MustCompile(`(?m)^JAVA_VERSION="(?:1\.)?(\d+)`)

// copyJava takes over a Java of the right version that Modrinth App downloaded.
// There is no checksum to compare it with, but it only ever runs in the sandbox.
func (in *Installer) copyJava(ctx context.Context, major int, home string, report download.Progress) bool {
	if major == 0 {
		return false
	}
	for _, root := range in.Others {
		found, _ := filepath.Glob(filepath.Join(root, "java_versions", "*", "release"))
		for _, release := range found {
			data, err := os.ReadFile(release)
			m := javaRelease.FindSubmatch(data)
			if err != nil || m == nil || string(m[1]) != fmt.Sprint(major) {
				continue
			}
			from := filepath.Dir(release)
			ok := true
			for _, exe := range []string{"java.exe", "javaw.exe"} {
				info, err := os.Lstat(filepath.Join(from, "bin", exe))
				ok = ok && err == nil && info.Mode().IsRegular()
			}
			if ok && copyFolder(ctx, from, home, report) == nil {
				return true
			}
			if ctx.Err() != nil {
				return false
			}
		}
	}
	return false
}

// copyFolder copies plain files; a folder with anything else is refused. The new
// folder appears only when it is complete.
func copyFolder(ctx context.Context, from, to string, report download.Progress) error {
	tmp := to + ".part"
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	var files []string
	var done, total int64
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return errors.New("not a plain file")
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		files, total = append(files, rel), total+info.Size()
		return err
	})
	if err != nil {
		return err
	}
	for _, rel := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		in, err := os.Open(filepath.Join(from, rel))
		if err != nil {
			return err
		}
		n := &counting{r: in}
		err = errors.Join(store(n, filepath.Join(tmp, rel)), in.Close())
		if err != nil {
			return err
		}
		done += n.n
		report(done, total)
	}
	if err := os.RemoveAll(to); err != nil {
		return err
	}
	return os.Rename(tmp, to)
}

type counting struct {
	r io.Reader
	n int64
}

func (c *counting) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.n += int64(n)
	return n, err
}
