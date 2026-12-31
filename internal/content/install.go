package content

import (
	"archive/zip"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"herocontainer/internal/download"
	"herocontainer/internal/minecraft"
	"herocontainer/internal/profile"
)

const disabled = ".disabled"

// Manager changes what is in the instances.
type Manager struct {
	Service
	Profiles *profile.Store
	Cache    string // downloads wait here until they are checked
}

// Entry is one file of an instance.
type Entry struct {
	Key     string // "mods/name.jar", without ".disabled"
	Kind    string
	File    string
	Enabled bool
	Size    int64
	Item    *profile.Item // nil when it did not come from here
}

// root opens an instance folder. Everything goes through it because the game may
// have left links there, which must not lead HeroContainer to other places.
func (m *Manager) root(name string) (*os.Root, error) {
	if _, err := m.Profiles.Load(name); err != nil {
		return nil, err
	}
	return os.OpenRoot(m.Profiles.GameDir(name))
}

// List shows the mods, resource packs and shaders of an instance.
func (m *Manager) List(name string) ([]Entry, error) {
	p, err := m.Profiles.Load(name)
	if err != nil {
		return nil, err
	}
	root, err := m.root(name)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var out []Entry
	for _, k := range Kinds {
		dir, err := root.Open(k.Folder)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		files, err := dir.ReadDir(-1)
		dir.Close()
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			file, off := strings.CutSuffix(f.Name(), disabled)
			ext := strings.ToLower(path.Ext(file))
			if ext != k.Ext || !f.Type().IsRegular() {
				continue
			}
			e := Entry{Key: k.Folder + "/" + file, Kind: k.ID, File: file, Enabled: !off}
			if info, err := f.Info(); err == nil {
				e.Size = info.Size()
			}
			if item, ok := p.Items[e.Key]; ok {
				e.Item = &item
			}
			out = append(out, e)
		}
	}
	title := func(e Entry) string {
		if e.Item != nil {
			return strings.ToLower(e.Item.Title)
		}
		return strings.ToLower(e.File)
	}
	slices.SortFunc(out, func(a, b Entry) int { return strings.Compare(title(a), title(b)) })
	return out, nil
}

// checkKey accepts only a file directly in one of the known folders.
func checkKey(key string) (Kind, error) {
	folder, file, ok := strings.Cut(key, "/")
	i := slices.IndexFunc(Kinds, func(k Kind) bool { return k.Folder == folder })
	if !ok || i < 0 {
		return Kind{}, fmt.Errorf("bad file %q", key)
	}
	return Kinds[i], checkFile(file, Kinds[i].Ext)
}

func checkFile(name, ext string) error {
	if name == "" || len(name) > 200 || strings.HasPrefix(name, ".") || !filepath.IsLocal(name) ||
		strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || strings.ContainsRune(`<>:"/\|?*`, r) }) ||
		!strings.EqualFold(path.Ext(name), ext) {
		return fmt.Errorf("bad file name %q", name)
	}
	return nil
}

// onDisk returns the name a file has now, or "".
func onDisk(root *os.Root, key string) string {
	for _, n := range []string{key, key + disabled} {
		if info, err := root.Lstat(filepath.FromSlash(n)); err == nil && info.Mode().IsRegular() {
			return filepath.FromSlash(n)
		}
	}
	return ""
}

// Enable switches a file on or off by renaming it, as other launchers do.
func (m *Manager) Enable(name, key string, on bool) error {
	if _, err := checkKey(key); err != nil {
		return err
	}
	root, err := m.root(name)
	if err != nil {
		return err
	}
	defer root.Close()
	from, to := filepath.FromSlash(key), filepath.FromSlash(key)+disabled
	if on {
		from, to = to, from
	}
	if _, err := root.Lstat(to); err == nil {
		return nil
	}
	return root.Rename(from, to)
}

// Remove deletes a file from an instance.
func (m *Manager) Remove(name, key string) error {
	if _, err := checkKey(key); err != nil {
		return err
	}
	root, err := m.root(name)
	if err != nil {
		return err
	}
	defer root.Close()
	if file := onDisk(root, key); file != "" {
		if err := root.Remove(file); err != nil {
			return err
		}
	}
	return m.Profiles.Change(name, func(p *profile.Profile) error { delete(p.Items, key); return nil })
}

type wanted struct {
	kind    Kind
	version Version
	file    File
}

// resolve finds the version of a project that fits, and everything it needs.
func (m *Manager) resolve(ctx context.Context, p profile.Profile, k Kind, project string) ([]wanted, []string, error) {
	have := map[string]bool{}
	for _, i := range p.Items {
		have[i.Project] = true
	}
	delete(have, project) // asked for by name: get it, whatever is there
	var out []wanted
	var missing []string
	type need struct{ project, version string }
	queue := []need{{project: project}}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		var v Version
		if n.version != "" {
			var err error
			if v, err = m.version(ctx, n.version); err != nil {
				return nil, nil, err
			}
			n.project = v.Project
			// The author named one version; use it only if it fits.
			if !slices.Contains(v.Games, p.Minecraft) {
				v = Version{}
			}
		}
		if have[n.project] {
			continue
		}
		have[n.project] = true
		if v.ID == "" {
			all, err := m.versions(ctx, n.project, filter(k.ID, p.Loader, p.Minecraft))
			if err != nil {
				return nil, nil, err
			}
			var ok bool
			if v, ok = best(all); !ok {
				if len(out) == 0 {
					return nil, nil, fmt.Errorf("it has no version for %s", describe(p))
				}
				missing = append(missing, n.project)
				continue
			}
		}
		f, err := v.primary()
		if err != nil {
			return nil, nil, err
		}
		if err := checkFile(f.Name, k.Ext); err != nil {
			return nil, nil, err
		}
		out = append(out, wanted{k, v, f})
		for _, d := range v.Requires {
			if d.Type == "required" && k.ID == "mod" && (d.Project != "" || d.Version != "") {
				queue = append(queue, need{d.Project, d.Version})
			}
		}
	}
	return out, missing, nil
}

func describe(p profile.Profile) string {
	if p.Loader == minecraft.Vanilla {
		return "Minecraft " + p.Minecraft
	}
	return p.Loader + " " + p.Minecraft
}

// Install adds a project and the mods it needs. It returns their titles, and a
// note when something could not be added.
func (m *Manager) Install(ctx context.Context, name, kindID, project string) (added []string, note string, err error) {
	k, err := kind(kindID)
	if err != nil {
		return nil, "", err
	}
	p, err := m.Profiles.Load(name)
	if err != nil {
		return nil, "", err
	}
	if k.ID == "mod" && loaders(p.Loader) == nil {
		return nil, "", ErrNoLoader
	}
	list, missing, err := m.resolve(ctx, p, k, project)
	if err != nil {
		return nil, "", err
	}
	added, err = m.add(ctx, name, list)
	if len(missing) > 0 {
		note = "Something it needs has no version for " + describe(p) + ": " + strings.Join(m.titles(ctx, missing), ", ")
	}
	return added, note, err
}

func (m *Manager) titles(ctx context.Context, ids []string) []string {
	found, _ := m.projects(ctx, ids)
	var out []string
	for _, id := range ids {
		if t := found[id].Title; t != "" {
			id = t
		}
		out = append(out, id)
	}
	return out
}

// add downloads files and puts them in place of older versions of the same.
func (m *Manager) add(ctx context.Context, name string, list []wanted) ([]string, error) {
	if len(list) == 0 {
		return nil, nil
	}
	tmp, err := m.temp()
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	var files []download.File
	var ids []string
	for _, w := range list {
		files = append(files, download.File{URL: w.file.URL, Path: filepath.Join(tmp, w.file.Hashes.SHA512),
			SHA512: w.file.Hashes.SHA512, Size: w.file.Size})
		ids = append(ids, w.version.Project)
	}
	projects, err := m.projects(ctx, ids)
	if err != nil {
		return nil, err
	}
	if err := m.Web.All(ctx, files, nil); err != nil {
		return nil, err
	}
	root, err := m.root(name)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var titles []string
	err = m.Profiles.Change(name, func(p *profile.Profile) error {
		if p.Items == nil {
			p.Items = map[string]profile.Item{}
		}
		for i, w := range list {
			key := w.kind.Folder + "/" + w.file.Name
			off := false
			var old []string
			for k, item := range p.Items {
				if item.Project == w.version.Project && strings.HasPrefix(k, w.kind.Folder+"/") {
					old = append(old, k)
				}
			}
			for _, k := range old {
				if file := onDisk(root, k); file != "" {
					off = strings.HasSuffix(file, disabled)
					if err := root.Remove(file); err != nil {
						return err
					}
				}
				delete(p.Items, k)
			}
			target := filepath.FromSlash(key)
			if off {
				target += disabled // an update does not switch it on
			}
			if err := place(root, files[i].Path, target); err != nil {
				return err
			}
			info := projects[w.version.Project]
			title := info.Title
			if title == "" {
				title = w.version.Name
			}
			p.Items[key] = profile.Item{Project: w.version.Project, Version: w.version.ID, Title: title,
				Number: w.version.Number, Icon: info.Icon, SHA512: strings.ToLower(w.file.Hashes.SHA512)}
			titles = append(titles, title)
		}
		return nil
	})
	return titles, err
}

func (m *Manager) temp() (string, error) {
	if err := os.MkdirAll(m.Cache, 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(m.Cache, "get-")
}

// place copies a file into an instance under its final name.
func place(root *os.Root, from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	return put(root, in, to)
}

func put(root *os.Root, in io.Reader, to string) error {
	if err := root.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	part := to + ".hc-part"
	root.Remove(part)
	out, err := root.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err = errors.Join(err, out.Close()); err == nil {
		err = root.Rename(part, to)
	}
	if err != nil {
		root.Remove(part)
	}
	return err
}

// Updates finds newer versions of what an instance has from Modrinth. The result
// maps the installed file to the new version's number.
func (m *Manager) Updates(ctx context.Context, name string) (map[string]string, error) {
	_, found, err := m.updates(ctx, name)
	out := map[string]string{}
	for key, w := range found {
		out[key] = w.version.Number
	}
	return out, err
}

func (m *Manager) updates(ctx context.Context, name string) (profile.Profile, map[string]wanted, error) {
	p, err := m.Profiles.Load(name)
	if err != nil {
		return p, nil, err
	}
	entries, err := m.List(name)
	if err != nil {
		return p, nil, err
	}
	out := map[string]wanted{}
	for _, k := range Kinds {
		keys := map[string]string{} // checksum to file
		var hashes []string
		for _, e := range entries {
			if e.Kind == k.ID && e.Item != nil {
				keys[e.Item.SHA512] = e.Key
				hashes = append(hashes, e.Item.SHA512)
			}
		}
		if len(hashes) == 0 {
			continue
		}
		body := map[string]any{"hashes": hashes, "algorithm": "sha512", "game_versions": []string{p.Minecraft}}
		if k.ID == "mod" {
			body["loaders"] = loaders(p.Loader)
		}
		latest, err := m.byHash(ctx, "version_files/update", body)
		if err != nil {
			return p, nil, fmt.Errorf("look for updates: %w", err)
		}
		for h, v := range latest {
			key := keys[strings.ToLower(h)]
			if key == "" || p.Items[key].Version == v.ID {
				continue
			}
			f, err := v.primary()
			if err != nil || checkFile(f.Name, k.Ext) != nil || strings.EqualFold(f.Hashes.SHA512, h) {
				continue
			}
			// A finished release is not swapped for a test version.
			if v.Type != "release" {
				if have, err := m.version(ctx, p.Items[key].Version); err != nil || have.Type == "release" {
					continue
				}
			}
			out[key] = wanted{k, v, f}
		}
	}
	return p, out, nil
}

// Update installs every update, and anything new those need.
func (m *Manager) Update(ctx context.Context, name string) ([]string, error) {
	p, found, err := m.updates(ctx, name)
	if err != nil {
		return nil, err
	}
	var list []wanted
	have := map[string]bool{}
	for _, i := range p.Items {
		have[i.Project] = true
	}
	for _, w := range found {
		list = append(list, w)
	}
	for _, w := range slices.Clone(list) {
		for _, d := range w.version.Requires {
			if d.Type != "required" || d.Project == "" || have[d.Project] || w.kind.ID != "mod" {
				continue
			}
			more, _, err := m.resolve(ctx, p, w.kind, d.Project)
			if err != nil {
				return nil, err
			}
			for _, x := range more {
				if !have[x.version.Project] {
					have[x.version.Project] = true
					list = append(list, x)
				}
			}
		}
	}
	return m.add(ctx, name, list)
}

// packIndex is modrinth.index.json in a modpack.
type packIndex struct {
	Format int    `json:"formatVersion"`
	Game   string `json:"game"`
	Name   string `json:"name"`
	Files  []struct {
		Path   string `json:"path"`
		Hashes struct {
			SHA1   string `json:"sha1"`
			SHA512 string `json:"sha512"`
		} `json:"hashes"`
		Env       map[string]string `json:"env"`
		Downloads []string          `json:"downloads"`
		Size      int64             `json:"fileSize"`
	} `json:"files"`
	Needs map[string]string `json:"dependencies"`
}

// packHosts are the only places a modpack may load files from, by Modrinth's own
// rules.
var packHosts = []string{"cdn.modrinth.com", "github.com", "raw.githubusercontent.com", "gitlab.com"}

func (x packIndex) target() (minecraft.Target, error) {
	t := minecraft.Target{Minecraft: x.Needs["minecraft"], Loader: minecraft.Vanilla}
	if t.Minecraft == "" {
		return t, errors.New("the modpack does not say which Minecraft it needs")
	}
	for id, v := range x.Needs {
		switch id {
		case "minecraft":
			continue
		case "fabric-loader":
			t.Loader = minecraft.Fabric
		case "quilt-loader":
			t.Loader = minecraft.Quilt
		case "neoforge":
			t.Loader = minecraft.NeoForge
		case "forge":
			t.Loader = minecraft.Forge
		default:
			return t, fmt.Errorf("the modpack needs %q, which HeroContainer does not know", id)
		}
		t.LoaderVersion = v
	}
	return t, nil
}

const maxPackFile = 1 << 30

// InstallPack makes a new instance from a modpack and returns its name. Nothing
// is left behind when it fails.
func (m *Manager) InstallPack(ctx context.Context, project string, report minecraft.Report) (name string, err error) {
	report("Reading the modpack", 0, 0)
	all, err := m.versions(ctx, project, url.Values{})
	if err != nil {
		return "", err
	}
	v, ok := best(all)
	if !ok {
		return "", errors.New("this modpack has no versions")
	}
	f, err := v.primary()
	if err != nil {
		return "", err
	}
	tmp, err := m.temp()
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	pack := filepath.Join(tmp, "pack.mrpack")
	err = m.Web.All(ctx, []download.File{{URL: f.URL, Path: pack, SHA512: f.Hashes.SHA512, Size: f.Size}},
		func(d, t int64) { report("Downloading the modpack", d, t) })
	if err != nil {
		return "", err
	}
	info, err := m.projects(ctx, []string{v.Project})
	if err != nil {
		return "", err
	}
	about := profile.Item{Project: v.Project, Version: v.ID, Title: info[v.Project].Title, Number: v.Number,
		Icon: info[v.Project].Icon, SHA512: f.Hashes.SHA512}
	return m.unpack(ctx, pack, tmp, about, report)
}

func (m *Manager) unpack(ctx context.Context, pack, tmp string, about profile.Item, report minecraft.Report) (name string, err error) {
	z, err := zip.OpenReader(pack)
	if err != nil {
		return "", fmt.Errorf("open the modpack: %w", err)
	}
	defer z.Close()
	r, err := z.Open("modrinth.index.json")
	if err != nil {
		return "", errors.New("this is not a Modrinth modpack")
	}
	var x packIndex
	err = errors.Join(json.NewDecoder(io.LimitReader(r, 32<<20)).Decode(&x), r.Close())
	if err != nil {
		return "", fmt.Errorf("read the modpack: %w", err)
	}
	if x.Format != 1 || x.Game != "minecraft" {
		return "", errors.New("this kind of modpack is not supported")
	}
	target, err := x.target()
	if err != nil {
		return "", err
	}

	var files []download.File
	var paths []string
	for _, f := range x.Files {
		if f.Env["client"] == "unsupported" {
			continue
		}
		if err := packPath(f.Path); err != nil {
			return "", err
		}
		i := slices.IndexFunc(f.Downloads, func(a string) bool {
			u, err := url.Parse(a)
			return err == nil && u.Scheme == "https" && slices.Contains(packHosts, u.Host)
		})
		if i < 0 || f.Hashes.SHA512 == "" {
			return "", fmt.Errorf("the modpack wants %q from a place that is not allowed", f.Path)
		}
		files = append(files, download.File{URL: f.Downloads[i], Path: filepath.Join(tmp, "files", strings.ToLower(f.Hashes.SHA512)),
			SHA512: f.Hashes.SHA512, Size: f.Size})
		paths = append(paths, f.Path)
	}
	if err := m.Web.All(ctx, files, func(d, t int64) { report("Downloading mods", d, t) }); err != nil {
		return "", err
	}

	title := about.Title
	if title == "" {
		title = x.Name
	}
	name = m.Profiles.FreeName(title)
	p := profile.Profile{Name: name, Minecraft: target.Minecraft, Loader: target.Loader, LoaderVersion: target.LoaderVersion, Pack: &about}
	if err := m.Profiles.Create(p); err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			m.Profiles.Delete(name)
			name = ""
		}
	}()
	root, err := m.root(name)
	if err != nil {
		return name, err
	}
	defer root.Close() // before the Delete above
	report("Copying files", 0, 0)
	for i, p := range paths {
		if err := place(root, files[i].Path, filepath.FromSlash(p)); err != nil {
			return name, err
		}
	}
	// The client's own overrides come last, so they win.
	for _, prefix := range []string{"overrides/", "client-overrides/"} {
		for _, f := range z.File {
			rel, ok := strings.CutPrefix(f.Name, prefix)
			if !ok || rel == "" || strings.HasSuffix(rel, "/") {
				continue
			}
			if err := packPath(rel); err != nil {
				return name, err
			}
			if !f.Mode().IsRegular() || f.UncompressedSize64 > maxPackFile {
				return name, fmt.Errorf("the modpack holds an unusual file %q", rel)
			}
			r, err := f.Open()
			if err != nil {
				return name, err
			}
			err = errors.Join(put(root, io.LimitReader(r, maxPackFile), filepath.FromSlash(rel)), r.Close())
			if err != nil {
				return name, err
			}
		}
	}
	return name, m.identify(ctx, name, paths, files)
}

func packPath(p string) error {
	if p == "" || strings.ContainsFunc(p, func(r rune) bool { return r < ' ' || strings.ContainsRune(`<>:"\|?*`, r) }) ||
		!filepath.IsLocal(filepath.FromSlash(p)) {
		return fmt.Errorf("the modpack holds a file with a bad name %q", p)
	}
	return nil
}

// Identify recognises files that did not come from here by their checksums.
func (m *Manager) Identify(ctx context.Context, name string) error {
	entries, err := m.List(name)
	if err != nil {
		return err
	}
	root, err := m.root(name)
	if err != nil {
		return err
	}
	defer root.Close()
	var paths []string
	var files []download.File
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if e.Item != nil {
			continue
		}
		f, err := root.Open(onDisk(root, e.Key))
		if err != nil {
			return err
		}
		h := sha512.New()
		_, err = io.Copy(h, f)
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
		paths, files = append(paths, e.Key), append(files, download.File{SHA512: hex.EncodeToString(h.Sum(nil))})
	}
	return m.identify(ctx, name, paths, files)
}

// identify notes which projects some files are, so that they have names and can
// be updated.
func (m *Manager) identify(ctx context.Context, name string, paths []string, files []download.File) error {
	keys := map[string]string{}
	var hashes []string
	for i, p := range paths {
		if _, err := checkKey(p); err == nil {
			h := strings.ToLower(files[i].SHA512)
			keys[h] = p
			hashes = append(hashes, h)
		}
	}
	if len(hashes) == 0 {
		return nil
	}
	found, err := m.byHash(ctx, "version_files", map[string]any{"hashes": hashes, "algorithm": "sha512"})
	if err != nil {
		return err
	}
	var ids []string
	for _, v := range found {
		ids = append(ids, v.Project)
	}
	slices.Sort(ids)
	info, err := m.projects(ctx, slices.Compact(ids))
	if err != nil {
		return err
	}
	return m.Profiles.Change(name, func(p *profile.Profile) error {
		if p.Items == nil {
			p.Items = map[string]profile.Item{}
		}
		for h, v := range found {
			h = strings.ToLower(h)
			if keys[h] == "" {
				continue
			}
			title := info[v.Project].Title
			if title == "" {
				title = v.Name
			}
			p.Items[keys[h]] = profile.Item{Project: v.Project, Version: v.ID, Title: title, Number: v.Number,
				Icon: info[v.Project].Icon, SHA512: h}
		}
		return nil
	})
}
