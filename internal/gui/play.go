package gui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"herocontainer/internal/account"
	"herocontainer/internal/content"
	"herocontainer/internal/launcher"
	"herocontainer/internal/minecraft"
	"herocontainer/internal/profile"
	"herocontainer/internal/store"
	"herocontainer/internal/update"
)

// job is something that takes a while: installing, starting, adding a modpack.
type job struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Stage string `json:"stage"`
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	Error string `json:"error"`
	Forge string `json:"forge"` // the Minecraft version whose Forge page helps
	Pack  bool   `json:"-"`

	cancel context.CancelFunc
}

type loginState struct {
	Busy  bool   `json:"busy"`
	Code  string `json:"code"`
	Page  string `json:"page"`
	Error string `json:"error"`
}

const webTimeout = 10 * time.Minute

// account is the player's name, and whether it can only play offline.
func (a *App) account(problem func(error)) (name string, offline bool) {
	if a.Launcher.Account == nil {
		return "", false
	}
	who, err := a.Launcher.Account.Load()
	if err == nil {
		return who.Name, false
	}
	if !errors.Is(err, account.ErrSignedOut) {
		problem(err)
		return "", false
	}
	if o, err := a.Launcher.Account.Owner(); err == nil {
		return o.Name, true
	}
	return "", false
}

// begin registers a job, unless one with that name is running.
func (a *App) begin(name, title string, pack bool) (context.Context, *job, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if j := a.jobs[name]; j != nil && j.Error == "" {
		return nil, nil, errors.New("that is already being done")
	}
	if a.jobs == nil {
		a.jobs = map[string]*job{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{Title: title, Stage: "Getting ready", Pack: pack, cancel: cancel}
	a.jobs[name] = j
	return ctx, j, nil
}

// finish ends a job; one that failed stays until the user has seen it.
func (a *App) finish(name string, j *job, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.jobs[name] != j {
		return
	}
	if err == nil || errors.Is(err, context.Canceled) {
		delete(a.jobs, name)
		return
	}
	j.Error = err.Error()
}

func (a *App) progress(j *job, stage string, done, total int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	j.Stage, j.Done, j.Total = stage, done, total
}

// own finds one of HeroContainer's own instances.
func (a *App) own(name string) (profile.Profile, error) {
	if a.Launcher.Own == nil {
		return profile.Profile{}, errors.New("no instances")
	}
	p, err := a.Launcher.Own.Load(name)
	if errors.Is(err, fs.ErrNotExist) {
		return p, fmt.Errorf("there is no instance called %q", name)
	}
	return p, err
}

// idle is own for changes that must not happen while the game runs or is being
// installed.
func (a *App) idle(name string) (profile.Profile, error) {
	p, err := a.own(name)
	if err != nil {
		return p, err
	}
	a.mu.Lock()
	j := a.jobs[name]
	a.mu.Unlock()
	if j != nil && j.Error == "" {
		return p, errors.New("wait until this instance is ready")
	}
	running, err := a.Launcher.Running()
	if err != nil {
		return p, err
	}
	if slices.ContainsFunc(running, func(r store.Record) bool { return r.Dir == a.Launcher.Own.GameDir(p.Name) }) {
		return p, errors.New("close the game first")
	}
	return p, nil
}

// run starts herocontainer.exe for an instance and follows what it reports.
func (a *App) run(command, name string) error {
	p, err := a.idle(name)
	if err != nil {
		return err
	}
	ctx, j, err := a.begin(p.Name, p.Name, false)
	if err != nil {
		return err
	}
	go func() {
		started, problem := false, ""
		err := a.Host.Start(ctx, []string{command, "--instance", p.Name, "--json"}, func(b []byte) {
			var e launcher.Event
			if json.Unmarshal(b, &e) != nil {
				return
			}
			switch {
			case e.Error != "":
				problem = e.Error
			case e.Started:
				started = true
				a.finish(p.Name, j, nil) // the launch records show the rest
			case e.Stage != "":
				a.progress(j, e.Stage, e.Done, e.Total)
			}
		})
		switch {
		case ctx.Err() != nil:
			err = context.Canceled
		case problem != "":
			err = errors.New(problem)
			if strings.HasPrefix(problem, "Forge has to be downloaded") {
				a.mu.Lock()
				j.Forge = p.Minecraft
				a.mu.Unlock()
			}
		case started:
			err = nil
		}
		a.finish(p.Name, j, err)
	}()
	return nil
}

func (a *App) addPack(project, title string) error {
	key := "pack:" + project
	ctx, j, err := a.begin(key, title, true)
	if err != nil {
		return err
	}
	go func() {
		name, err := a.Launcher.Content.InstallPack(ctx, project, func(stage string, done, total int64) { a.progress(j, stage, done, total) })
		a.finish(key, j, err)
		if err == nil {
			a.run("install", name)
		}
	}()
	return nil
}

type foundInfo struct {
	Name      string `json:"name"`
	Minecraft string `json:"minecraft"`
	Loader    string `json:"loader"`
	Mods      int    `json:"mods"`
	Worlds    int    `json:"worlds"`
	Imported  bool   `json:"imported"`
}

func (a *App) importable() (any, error) {
	all, err := a.Launcher.Importable()
	if err != nil {
		return nil, err
	}
	folder, err := a.Launcher.Profiles()
	if err != nil {
		return nil, err
	}
	list := []foundInfo{}
	for _, f := range all {
		list = append(list, foundInfo{f.Name, f.Info.Minecraft, f.Info.Loader, f.Mods, f.Worlds, f.Imported})
	}
	return map[string]any{"folder": folder, "list": list}, nil
}

type importInfo struct {
	Name      string `json:"name"`
	Minecraft string `json:"minecraft"`
	Loader    string `json:"loader"`
}

// importAll copies instances one after the other. One that fails does not stop
// the rest.
func (a *App) importAll(list []importInfo) error {
	if len(list) == 0 {
		return errors.New("choose at least one instance")
	}
	const key = "import"
	ctx, j, err := a.begin(key, "Import", true)
	if err != nil {
		return err
	}
	go func() {
		var problems []error
		for n, i := range list {
			a.mu.Lock()
			if len(list) > 1 {
				j.Title = fmt.Sprintf("Import %d of %d", n+1, len(list))
			}
			a.mu.Unlock()
			_, err := a.Launcher.Import(ctx, i.Name, minecraft.Target{Minecraft: i.Minecraft, Loader: i.Loader},
				func(stage string, done, total int64) { a.progress(j, stage, done, total) })
			if ctx.Err() != nil {
				problems = []error{ctx.Err()}
				break
			}
			if err != nil {
				problems = append(problems, fmt.Errorf("%s: %w", i.Name, err))
			}
		}
		a.finish(key, j, errors.Join(problems...))
	}()
	return nil
}

type itemInfo struct {
	Key     string `json:"key"`
	Kind    string `json:"kind"`
	File    string `json:"file"`
	Enabled bool   `json:"enabled"`
	Size    int64  `json:"size"`
	Title   string `json:"title"`
	Number  string `json:"number"`
	Icon    string `json:"icon"`
	Project string `json:"project"`
}

func (a *App) content(name string) (any, error) {
	entries, err := a.Launcher.Content.List(name)
	if err != nil {
		return nil, err
	}
	out := []itemInfo{}
	for _, e := range entries {
		i := itemInfo{Key: e.Key, Kind: e.Kind, File: e.File, Enabled: e.Enabled, Size: e.Size, Title: e.File}
		if e.Item != nil {
			i.Title, i.Number, i.Icon, i.Project = e.Item.Title, e.Item.Number, e.Item.Icon, e.Item.Project
		}
		out = append(out, i)
	}
	return out, nil
}

func (a *App) icon(ctx context.Context, address string) (string, error) {
	a.mu.Lock()
	have, ok := a.icons[address]
	a.mu.Unlock()
	if ok {
		return have, nil
	}
	data, kind, err := a.Launcher.Content.Icon(ctx, address)
	if err != nil {
		return "", err
	}
	text := "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(data)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.icons == nil || len(a.icons) > 500 {
		a.icons = map[string]string{}
	}
	a.icons[address] = text
	return text, nil
}

func (a *App) signIn() error {
	settings, err := a.Launcher.Store.Settings()
	if err != nil {
		return err
	}
	if settings.ClientID == "" {
		return errors.New("add your application ID in Settings first")
	}
	a.mu.Lock()
	if a.login.Busy {
		a.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	a.login, a.endLogin = loginState{Busy: true}, cancel
	a.logins++
	this := a.logins
	a.mu.Unlock()
	go func() {
		defer cancel()
		code, err := a.Launcher.Account.Begin(ctx, settings.ClientID)
		if err == nil {
			a.mu.Lock()
			if a.logins == this {
				a.login.Code, a.login.Page = code.User, code.Page
			}
			a.mu.Unlock()
			_, err = a.Launcher.Account.Finish(ctx, settings.ClientID, code)
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.logins != this {
			return
		}
		a.login = loginState{}
		if err != nil && !errors.Is(ctx.Err(), context.Canceled) {
			a.login.Error = err.Error()
		}
	}()
	return nil
}

var slug = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)

// page opens a website the page may name, but not choose.
func (a *App) page(r request) error {
	switch r.Kind {
	case "azure":
		return a.Host.OpenPage("https://entra.microsoft.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade")
	case "approval":
		return a.Host.OpenPage("https://aka.ms/mce-reviewappid")
	case "login":
		a.mu.Lock()
		address := a.login.Page // checked to be Microsoft's when it arrived
		a.mu.Unlock()
		if address == "" {
			return errors.New("no sign-in is waiting")
		}
		return a.Host.OpenPage(address)
	case "forge":
		return a.Host.OpenPage(minecraft.ForgePage(r.Minecraft))
	case "project":
		if !slug.MatchString(r.Project) {
			return errors.New("bad project")
		}
		return a.Host.OpenPage("https://modrinth.com/project/" + r.Project)
	}
	return errors.New("unknown page")
}

// WatchUpdates looks for a new version now and then, until ctx is done.
func (a *App) WatchUpdates(ctx context.Context) {
	for wait := 3 * time.Second; ; wait = 6 * time.Hour {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if s, err := a.Launcher.Store.Settings(); err == nil && s.AutoUpdate() {
			a.Updates.Check(ctx) // the Settings page shows what went wrong
		}
	}
}

// ApplyUpdate starts the installer of a downloaded version. The window has to
// close when it returns without an error. byItself is for the start of the
// program, before anything is shown.
func (a *App) ApplyUpdate(byItself bool) error {
	if a.Updates == nil {
		return errors.New("this copy cannot update itself")
	}
	if byItself {
		if s, err := a.Launcher.Store.Settings(); err != nil || !s.AutoUpdate() {
			return errors.New("automatic updates are off")
		}
	}
	running, err := a.Launcher.Running()
	if err != nil {
		return err
	}
	if len(running) > 0 {
		return fmt.Errorf("close Minecraft first: %s is running", running[0].Instance)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, j := range a.jobs {
		if j.Error == "" {
			return errors.New("wait until the download has finished")
		}
	}
	return a.Updates.Apply(byItself, a.Host.StartUpdate)
}

type release struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

type addResult struct {
	Added []string `json:"added"`
	Note  string   `json:"note"`
}

// launcherCall answers the requests about HeroContainer's own instances.
func (a *App) launcherCall(method string, r request) (any, error) {
	l := a.Launcher
	ctx, cancel := context.WithTimeout(context.Background(), webTimeout)
	defer cancel()
	switch method {
	case "releases":
		all, err := l.Games.Releases(ctx)
		if err != nil {
			return nil, err
		}
		out := []release{}
		for _, v := range all {
			out = append(out, release{v.ID, v.Type})
		}
		return out, nil
	case "loaderVersions":
		v, err := l.Games.LoaderVersions(ctx, r.Loader, r.Minecraft)
		if v == nil {
			v = []string{}
		}
		return v, err
	case "create":
		p := profile.Profile{Name: strings.TrimSpace(r.Text), Minecraft: r.Minecraft, Loader: r.Loader, LoaderVersion: r.LoaderVersion}
		if p.Name == "" {
			p.Name = l.Own.FreeName(strings.TrimSpace(strings.TrimPrefix(p.Loader, minecraft.Vanilla) + " " + p.Minecraft))
		}
		if !slices.Contains(minecraft.Loaders, p.Loader) || p.Minecraft == "" || (p.Loader != minecraft.Vanilla && p.LoaderVersion == "") {
			return nil, errors.New("choose a Minecraft version and a mod loader")
		}
		if err := l.Own.Create(p); err != nil {
			return nil, err
		}
		return p.Name, a.run("install", p.Name)
	case "play", "install":
		return nil, a.run(method, r.Instance)
	case "cancel": // also takes away the message of one that failed
		a.mu.Lock()
		defer a.mu.Unlock()
		if j := a.jobs[r.Instance]; j != nil {
			j.cancel()
			if j.Error != "" {
				delete(a.jobs, r.Instance)
			}
		}
		return nil, nil
	case "delete":
		if _, err := a.idle(r.Instance); err != nil {
			return nil, err
		}
		return nil, l.Remove(r.Instance)
	case "import":
		return nil, a.importAll(r.Import)
	case "importable":
		return a.importable()
	case "importFolder":
		path := strings.Trim(strings.TrimSpace(r.Text), `"`)
		if info, err := os.Stat(path); err != nil || !info.IsDir() || !filepath.IsAbs(path) {
			return nil, fmt.Errorf("%q is not a folder", path)
		}
		return nil, a.change(func(s *store.Settings) error {
			show := s.ShowModrinth() // finding them does not mean showing them
			s.Modrinth, s.Profiles, a.watchers = &show, path, nil
			return nil
		})
	case "memory":
		if r.Number < 1024 || r.Number > 65536 {
			return nil, errors.New("bad amount of memory")
		}
		return nil, l.Own.Change(r.Instance, func(p *profile.Profile) error { p.Memory = r.Number; return nil })
	case "loader":
		p, err := a.idle(r.Instance)
		if err != nil {
			return nil, err
		}
		all, err := l.Games.LoaderVersions(ctx, p.Loader, p.Minecraft)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(all, r.LoaderVersion) {
			return nil, errors.New("there is no such version")
		}
		if err := l.Own.Change(p.Name, func(p *profile.Profile) error { p.LoaderVersion = r.LoaderVersion; return nil }); err != nil {
			return nil, err
		}
		return nil, a.run("install", p.Name)
	case "log":
		return l.Log(r.Instance)

	case "search":
		q := content.Query{Kind: r.Kind, Text: r.Text, Sort: r.Sort, Offset: r.Offset}
		if r.Kind != "modpack" {
			p, err := a.own(r.Instance)
			if err != nil {
				return nil, err
			}
			q.Minecraft, q.Loader = p.Minecraft, p.Loader
			if q.Loader == minecraft.Vanilla && q.Kind == "mod" {
				return nil, content.ErrNoLoader
			}
		}
		return l.Content.Search(ctx, q)
	case "icon":
		return a.icon(ctx, r.Text)
	case "content":
		return a.content(r.Instance)
	case "add":
		if r.Kind == "modpack" {
			return nil, a.addPack(r.Project, r.Text)
		}
		if _, err := a.idle(r.Instance); err != nil {
			return nil, err
		}
		added, note, err := l.Content.Install(ctx, r.Instance, r.Kind, r.Project)
		return addResult{added, note}, err
	case "enable":
		if _, err := a.idle(r.Instance); err != nil {
			return nil, err
		}
		return nil, l.Content.Enable(r.Instance, r.Key, r.Value)
	case "remove":
		if _, err := a.idle(r.Instance); err != nil {
			return nil, err
		}
		return nil, l.Content.Remove(r.Instance, r.Key)
	case "updates":
		return l.Content.Updates(ctx, r.Instance)
	case "update":
		if _, err := a.idle(r.Instance); err != nil {
			return nil, err
		}
		added, err := l.Content.Update(ctx, r.Instance)
		return addResult{Added: added}, err
	case "openContent":
		return nil, a.openContent(r.Instance, r.Kind)

	case "clientId":
		id := strings.TrimSpace(r.Text)
		if id != "" {
			if err := account.CheckClientID(id); err != nil {
				return nil, err
			}
		}
		return nil, a.change(func(s *store.Settings) error { s.ClientID = id; return nil })
	case "signIn":
		return nil, a.signIn()
	case "signInCancel":
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.endLogin != nil {
			a.endLogin()
		}
		a.logins++
		a.login = loginState{}
		return nil, nil
	case "signOut":
		return nil, l.Account.SignOut()
	case "showModrinth":
		return nil, a.change(func(s *store.Settings) error { s.Modrinth = &r.Value; a.watchers = nil; return nil })
	case "page":
		return nil, a.page(r)

	case "autoUpdate":
		return nil, a.change(func(s *store.Settings) error { s.Updates = &r.Value; return nil })
	case "checkUpdate":
		if a.Updates == nil {
			return nil, errors.New("this copy cannot update itself")
		}
		if err := a.Updates.Check(update.MayAsk(ctx)); err != nil {
			return nil, err
		}
		return a.Updates.Status(), nil
	case "applyUpdate":
		return nil, a.ApplyUpdate(false)
	}
	return nil, fmt.Errorf("unknown request %q", method)
}

// openContent shows the folder where files can be dropped in by hand.
func (a *App) openContent(name, kind string) error {
	p, err := a.own(name)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(content.Kinds, func(k content.Kind) bool { return k.ID == kind })
	if i < 0 {
		return errors.New("unknown folder")
	}
	root, err := os.OpenRoot(a.Launcher.Own.GameDir(p.Name))
	if err != nil {
		return err
	}
	defer root.Close()
	folder := content.Kinds[i].Folder
	if err := root.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	// The game must not be able to send Explorer somewhere else.
	if info, err := root.Lstat(folder); err != nil || !info.IsDir() {
		return fmt.Errorf("%q is not a normal folder", folder)
	}
	return a.Host.OpenFolder(filepath.Join(a.Launcher.Own.GameDir(p.Name), folder))
}
