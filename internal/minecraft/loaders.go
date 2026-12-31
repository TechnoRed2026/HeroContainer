package minecraft

import (
	"cmp"
	"context"
	"encoding/xml"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The mod loaders, spelled as they are shown.
const (
	Vanilla  = "Vanilla"
	Fabric   = "Fabric"
	Quilt    = "Quilt"
	NeoForge = "NeoForge"
	Forge    = "Forge"
)

// Loaders in the order they are offered.
var Loaders = []string{Vanilla, Fabric, NeoForge, Forge, Quilt}

const (
	manifestURL  = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"
	fabricMeta   = "https://meta.fabricmc.net/v2/versions/loader/"
	quiltMeta    = "https://meta.quiltmc.org/v3/versions/loader/"
	neoVersions  = "https://maven.neoforged.net/api/maven/versions/releases/net/neoforged/neoforge"
	neoMaven     = "https://maven.neoforged.net/releases/net/neoforged/neoforge/"
	forgeVersion = "https://maven.minecraftforge.net/net/minecraftforge/forge/maven-metadata.xml"
)

var safeVersion = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]{0,63}$`)

func checkVersion(v string) error {
	if !safeVersion.MatchString(v) || strings.Contains(v, "..") {
		return fmt.Errorf("%q is not a version", v)
	}
	return nil
}

// Releases lists the Minecraft versions, newest first.
func (in *Installer) Releases(ctx context.Context) ([]Release, error) {
	var list struct {
		Versions []Release `json:"versions"`
	}
	if err := in.Web.JSON(ctx, manifestURL, &list); err != nil {
		return nil, fmt.Errorf("list Minecraft versions: %w", err)
	}
	return list.Versions, nil
}

var numbers = regexp.MustCompile(`\d+`)

// compareVersions orders by the numbers in a version; a beta comes before the
// finished version with the same number.
func compareVersions(a, b string) int {
	mainA, tagA, _ := strings.Cut(a, "-")
	mainB, tagB, _ := strings.Cut(b, "-")
	if c := compareNumbers(mainA, mainB); c != 0 {
		return c
	}
	if (tagA == "") != (tagB == "") {
		return cmp.Compare(len(tagB), len(tagA))
	}
	return cmp.Or(compareNumbers(tagA, tagB), strings.Compare(tagA, tagB))
}

func compareNumbers(a, b string) int {
	x, y := numbers.FindAllString(a, -1), numbers.FindAllString(b, -1)
	for i := range max(len(x), len(y)) {
		var m, n int
		if i < len(x) {
			m, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			n, _ = strconv.Atoi(y[i])
		}
		if m != n {
			return cmp.Compare(m, n)
		}
	}
	return 0
}

// neoPrefix is how NeoForge versions for a Minecraft version begin:
// 1.21.4 has 21.4.x, 1.21 has 21.0.x and 26.1 has 26.1.0.x.
func neoPrefix(mc string) string {
	if rest, ok := strings.CutPrefix(mc, "1."); ok {
		if !strings.Contains(rest, ".") {
			rest += ".0"
		}
		return rest + "."
	}
	if strings.Count(mc, ".") == 1 {
		mc += ".0"
	}
	return mc + "."
}

// LoaderVersions lists a loader's versions for a Minecraft version. The first is
// the one to use unless there is a reason not to: the newest finished one.
func (in *Installer) LoaderVersions(ctx context.Context, loader, mc string) ([]string, error) {
	if err := checkVersion(mc); err != nil {
		return nil, err
	}
	var out []string
	finished := func(v string) bool { return !strings.Contains(v, "-") }
	fail := func(err error) error { return fmt.Errorf("list %s versions: %w", loader, err) }
	switch loader {
	case Vanilla:
		return nil, nil
	case Fabric, Quilt:
		address := fabricMeta
		if loader == Quilt {
			address = quiltMeta
		}
		var list []struct {
			Loader struct {
				Version string `json:"version"`
			} `json:"loader"`
		}
		if err := in.Web.JSON(ctx, address+mc, &list); err != nil {
			return nil, fail(err)
		}
		for _, l := range list {
			out = append(out, l.Loader.Version)
		}
	case NeoForge:
		var list struct {
			Versions []string `json:"versions"`
		}
		if err := in.Web.JSON(ctx, neoVersions, &list); err != nil {
			return nil, fail(err)
		}
		for _, v := range list.Versions {
			// "+" marks versions for a snapshot of the game.
			if strings.HasPrefix(v, neoPrefix(mc)) && !strings.Contains(v, "+") {
				out = append(out, v)
			}
		}
	case Forge:
		data, err := in.Web.Bytes(ctx, forgeVersion)
		if err != nil {
			return nil, fail(err)
		}
		var list struct {
			Versions []string `xml:"versioning>versions>version"`
		}
		if err := xml.Unmarshal(data, &list); err != nil {
			return nil, fail(err)
		}
		for _, v := range list.Versions {
			if rest, ok := strings.CutPrefix(v, mc+"-"); ok && !strings.Contains(rest, "-") {
				out = append(out, rest)
			}
		}
	default:
		return nil, fmt.Errorf("unknown mod loader %q", loader)
	}
	out = slices.DeleteFunc(out, func(v string) bool { return checkVersion(v) != nil })
	slices.SortStableFunc(out, func(a, b string) int {
		if finished(a) != finished(b) {
			if finished(a) {
				return -1
			}
			return 1
		}
		return compareVersions(b, a)
	})
	return out, nil
}
