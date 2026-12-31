// Package content finds mods, modpacks, resource packs and shaders on Modrinth's
// public site and puts them into HeroContainer's own instances. It needs neither
// Modrinth App nor a Modrinth account.
package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"herocontainer/internal/download"
	"herocontainer/internal/minecraft"
)

const api = "https://api.modrinth.com/v2/"

// Kind is a type of content.
type Kind struct {
	ID     string // Modrinth's name for it
	Folder string // in the instance
	Ext    string
}

// Kinds that go into an instance. Modpacks become instances instead.
var Kinds = []Kind{
	{"mod", "mods", ".jar"},
	{"resourcepack", "resourcepacks", ".zip"},
	{"shader", "shaderpacks", ".zip"},
}

func kind(id string) (Kind, error) {
	if i := slices.IndexFunc(Kinds, func(k Kind) bool { return k.ID == id }); i >= 0 {
		return Kinds[i], nil
	}
	return Kind{}, fmt.Errorf("unknown kind of content %q", id)
}

// Hit is one search result.
type Hit struct {
	ID          string   `json:"project_id"`
	Slug        string   `json:"slug"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Author      string   `json:"author"`
	Icon        string   `json:"icon_url"`
	Downloads   int64    `json:"downloads"`
	Categories  []string `json:"display_categories"`
}

// Page is a page of search results.
type Page struct {
	Hits  []Hit `json:"hits"`
	Total int   `json:"total_hits"`
}

// Query is a search.
type Query struct {
	Kind      string
	Text      string
	Sort      string // relevance, downloads, follows, newest, updated
	Offset    int
	Minecraft string // "" for any
	Loader    string // only used for mods
}

// PageSize is how many results a page has.
const PageSize = 20

// Service talks to Modrinth's site.
type Service struct{ Web *download.Client }

var identifier = regexp.MustCompile(`^[0-9A-Za-z!@$()` + "`" + `.+,"\-_']{1,64}$`)

func checkID(id string) error {
	if !identifier.MatchString(id) || strings.Contains(id, "..") {
		return fmt.Errorf("bad project %q", id)
	}
	return nil
}

// loaders are the names under which mods for a loader are listed. Quilt also
// runs Fabric's.
func loaders(loader string) []string {
	switch loader {
	case minecraft.Quilt:
		return []string{"quilt", "fabric"}
	case minecraft.Fabric, minecraft.NeoForge, minecraft.Forge:
		return []string{strings.ToLower(loader)}
	}
	return nil
}

// ErrNoLoader means mods were wanted for an instance that cannot load any.
var ErrNoLoader = errors.New("this instance has no mod loader, so it cannot use mods; create one with Fabric or NeoForge")

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// Search finds content that fits.
func (s Service) Search(ctx context.Context, q Query) (Page, error) {
	facets := [][]string{{"project_type:" + q.Kind}}
	if q.Kind != "modpack" {
		if _, err := kind(q.Kind); err != nil {
			return Page{}, err
		}
	}
	if q.Minecraft != "" {
		facets = append(facets, []string{"versions:" + q.Minecraft})
	}
	if q.Kind == "mod" && q.Loader != "" {
		var any []string
		for _, l := range loaders(q.Loader) {
			any = append(any, "categories:"+l)
		}
		if len(any) == 0 {
			return Page{}, ErrNoLoader
		}
		facets = append(facets, any)
	}
	if !slices.Contains([]string{"relevance", "downloads", "follows", "newest", "updated"}, q.Sort) {
		q.Sort = "relevance"
	}
	v := url.Values{"query": {q.Text}, "index": {q.Sort}, "limit": {strconv.Itoa(PageSize)},
		"offset": {strconv.Itoa(max(0, q.Offset))}, "facets": {jsonText(facets)}}
	var p Page
	if err := s.Web.JSON(ctx, api+"search?"+v.Encode(), &p); err != nil {
		return Page{}, fmt.Errorf("search Modrinth: %w", err)
	}
	return p, nil
}

// Version is one release of a project.
type Version struct {
	ID       string   `json:"id"`
	Project  string   `json:"project_id"`
	Name     string   `json:"name"`
	Number   string   `json:"version_number"`
	Type     string   `json:"version_type"` // release, beta, alpha
	Games    []string `json:"game_versions"`
	Loaders  []string `json:"loaders"`
	Files    []File   `json:"files"`
	Requires []struct {
		Project string `json:"project_id"`
		Version string `json:"version_id"`
		Type    string `json:"dependency_type"`
	} `json:"dependencies"`
}

// File is one file of a version.
type File struct {
	Hashes struct {
		SHA1   string `json:"sha1"`
		SHA512 string `json:"sha512"`
	} `json:"hashes"`
	URL     string `json:"url"`
	Name    string `json:"filename"`
	Primary bool   `json:"primary"`
	Size    int64  `json:"size"`
}

func (v Version) primary() (File, error) {
	if len(v.Files) == 0 {
		return File{}, fmt.Errorf("%s has no file", v.Name)
	}
	i := max(0, slices.IndexFunc(v.Files, func(f File) bool { return f.Primary }))
	f := v.Files[i]
	if f.Hashes.SHA512 == "" {
		return File{}, fmt.Errorf("%s has no checksum", f.Name)
	}
	return f, nil
}

// best is the newest finished release, or the newest of any kind.
func best(all []Version) (Version, bool) {
	for _, kind := range []string{"release", "beta", ""} {
		for _, v := range all { // newest first
			if kind == "" || v.Type == kind {
				return v, true
			}
		}
	}
	return Version{}, false
}

func filter(k, loader, mc string) url.Values {
	v := url.Values{"game_versions": {jsonText([]string{mc})}}
	if k == "mod" {
		v.Set("loaders", jsonText(loaders(loader)))
	}
	return v
}

func (s Service) versions(ctx context.Context, project string, v url.Values) ([]Version, error) {
	if err := checkID(project); err != nil {
		return nil, err
	}
	var all []Version
	err := s.Web.JSON(ctx, api+"project/"+url.PathEscape(project)+"/version?"+v.Encode(), &all)
	return all, err
}

func (s Service) version(ctx context.Context, id string) (Version, error) {
	if err := checkID(id); err != nil {
		return Version{}, err
	}
	var v Version
	err := s.Web.JSON(ctx, api+"version/"+url.PathEscape(id), &v)
	return v, err
}

// Project is what is shown about an installed item.
type Project struct {
	ID    string `json:"id"`
	Slug  string `json:"slug"`
	Title string `json:"title"`
	Icon  string `json:"icon_url"`
	Kind  string `json:"project_type"`
}

func (s Service) projects(ctx context.Context, ids []string) (map[string]Project, error) {
	out := map[string]Project{}
	for chunk := range slices.Chunk(ids, 100) {
		var some []Project
		if err := s.Web.JSON(ctx, api+"projects?"+url.Values{"ids": {jsonText(chunk)}}.Encode(), &some); err != nil {
			return nil, err
		}
		for _, p := range some {
			out[p.ID] = p
		}
	}
	return out, nil
}

// byHash asks which versions some files are, by their SHA-512.
func (s Service) byHash(ctx context.Context, path string, body map[string]any) (map[string]Version, error) {
	out := map[string]Version{}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	err = s.Web.Send(ctx, http.MethodPost, api+path, http.Header{"Content-Type": {"application/json"}}, b, &out)
	return out, err
}

// Icon fetches a project's picture as a data address the window can show.
func (s Service) Icon(ctx context.Context, address string) ([]byte, string, error) {
	u, err := url.Parse(address)
	if err != nil || u.Host != "cdn.modrinth.com" {
		return nil, "", errors.New("not a picture from Modrinth")
	}
	data, err := s.Web.Bytes(ctx, address)
	if err != nil {
		return nil, "", err
	}
	kind := http.DetectContentType(data)
	if !slices.Contains([]string{"image/png", "image/jpeg", "image/webp", "image/gif"}, kind) || len(data) > 2<<20 {
		return nil, "", errors.New("not a picture")
	}
	return data, kind, nil
}
