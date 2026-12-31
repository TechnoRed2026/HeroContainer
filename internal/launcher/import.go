package launcher

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"herocontainer/internal/minecraft"
	"herocontainer/internal/modrinth"
	"herocontainer/internal/profile"
	"herocontainer/internal/sandbox"
	"herocontainer/internal/store"
)

// Found is an instance of Modrinth App that can be imported.
type Found struct {
	Name     string
	Info     modrinth.Info // empty parts are unknown
	Mods     int
	Worlds   int
	Imported bool // there is a copy already
}

// Importable lists Modrinth App's instances, whether they are shown or not.
func (l *Launcher) Importable() ([]Found, error) {
	profiles, err := l.Profiles()
	if err != nil {
		return nil, err
	}
	all, err := modrinth.List(profiles)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	records, err := l.Store.Records()
	if err != nil {
		return nil, err
	}
	own, err := l.Own.List()
	if err != nil {
		return nil, err
	}
	var out []Found
	for _, in := range all {
		f := Found{Name: in.Name, Info: in.Guess, Mods: in.Mods + in.Disabled}
		// What a launch really used is better than what the log says.
		if i := slices.IndexFunc(records, func(r store.Record) bool { return modrinth.Same(r.Dir, in.Dir) }); i >= 0 && records[i].Info.Minecraft != "" {
			f.Info = records[i].Info
		}
		worlds, _ := os.ReadDir(filepath.Join(in.Dir, "saves"))
		for _, w := range worlds {
			if w.IsDir() {
				f.Worlds++
			}
		}
		f.Imported = slices.ContainsFunc(own, func(p profile.Profile) bool { return modrinth.Same(p.Source, in.Dir) })
		out = append(out, f)
	}
	return out, nil
}

// Import copies an instance of Modrinth App into HeroContainer and leaves the
// original alone. t fills in the versions that are not known.
func (l *Launcher) Import(ctx context.Context, name string, t minecraft.Target, report minecraft.Report) (string, error) {
	all, err := l.Importable()
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(all, func(f Found) bool { return f.Name == name })
	if i < 0 {
		return "", fmt.Errorf("Modrinth App has no instance called %q", name)
	}
	profiles, err := l.Profiles()
	if err != nil {
		return "", err
	}
	from := filepath.Join(profiles, name)
	running, err := l.Running()
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(running, func(r store.Record) bool { return modrinth.Same(r.Dir, from) }) {
		return "", errors.New("close the game first")
	}

	if info := all[i].Info; info.Minecraft != "" && info.Loader != "" {
		t = minecraft.Target{Minecraft: info.Minecraft, Loader: info.Loader, LoaderVersion: info.LoaderVersion}
	}
	if t.Minecraft == "" || !slices.Contains(minecraft.Loaders, t.Loader) {
		return "", errors.New("choose its Minecraft version and mod loader")
	}
	switch {
	case t.Loader == minecraft.Vanilla:
		t.LoaderVersion = ""
	case t.LoaderVersion == "":
		v, err := l.Games.LoaderVersions(ctx, t.Loader, t.Minecraft)
		if err != nil {
			return "", err
		}
		if len(v) == 0 {
			return "", fmt.Errorf("there is no %s for Minecraft %s", t.Loader, t.Minecraft)
		}
		t.LoaderVersion = v[0]
	}

	p := profile.Profile{Name: l.Own.FreeName(name), Minecraft: t.Minecraft, Loader: t.Loader, LoaderVersion: t.LoaderVersion, Source: from}
	if err := l.Own.Create(p); err != nil {
		return "", err
	}
	shared := sharedSettings(filepath.Join(filepath.Dir(profiles), "meta"))
	if err := copyInstance(ctx, from, l.Own.GameDir(p.Name), shared, func(done, total int64) { report("Copying "+name, done, total) }); err != nil {
		return "", errors.Join(fmt.Errorf("copy %q: %w", name, err), l.Own.Delete(p.Name))
	}
	// Names and pictures are only nice to have; without internet it works too.
	if l.Content != nil {
		report("Recognising the mods of "+name, 0, 0)
		if err := l.Content.Identify(ctx, p.Name); err != nil && ctx.Err() != nil {
			return "", errors.Join(ctx.Err(), l.Own.Delete(p.Name))
		}
	}
	return p.Name, nil
}

// copyInstance copies the files of an instance. Settings that Modrinth App
// shares between instances are links; their content is copied. Any other link is
// refused, because leaving it out would lose something without a word.
func copyInstance(ctx context.Context, from, to, shared string, report func(done, total int64)) error {
	links, err := sandbox.Links(from)
	if err != nil {
		return err
	}
	linked, err := linksToReplace(links, shared)
	if err != nil {
		return err
	}
	var files []string
	var done, total int64
	err = filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o700)
		}
		info, err := os.Stat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return nil // a shared setting that was never saved
		}
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() && !slices.Contains(linked, p) {
			return fmt.Errorf("%q is not a normal file", p)
		}
		files, total = append(files, rel), total+info.Size()
		return nil
	})
	if err != nil {
		return err
	}
	for _, rel := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := copyOne(filepath.Join(from, rel), filepath.Join(to, rel))
		if err != nil {
			return err
		}
		done += n
		report(done, total)
	}
	return nil
}

func copyOne(from, to string) (int64, error) {
	in, err := os.Open(from)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, in)
	return n, errors.Join(err, out.Close())
}
