package minecraft

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"herocontainer/internal/version"
)

// Player is who plays.
type Player struct {
	Name, UUID, Token, XUID, ClientID string
	Demo                              bool
}

// Start is what one launch needs besides the version.
type Start struct {
	Player  Player
	GameDir string
	Natives string // this launch's own folder for DLLs
	Memory  int    // MB
}

// Java is the program that runs the game.
func (g *Game) Java() string { return filepath.Join(g.JavaHome(), "bin", "javaw.exe") }

// Assets is the folder with sounds and textures.
func (g *Game) Assets() string { return filepath.Join(g.Dir, "assets") }

// VersionDir holds the game's jar.
func (g *Game) VersionDir() string { return filepath.Join(g.Dir, "versions", g.Target.Minecraft) }

// LogConfigs is the folder with the logging settings.
func (g *Game) LogConfigs() string { return filepath.Join(g.Dir, "log_configs") }

// Missing returns the first file the command needs that is not there.
func (g *Game) Missing() string {
	cp, err := g.classPath()
	if err != nil {
		return err.Error()
	}
	for _, f := range append(cp, g.Java()) {
		if _, err := os.Stat(f); err != nil {
			return f
		}
	}
	return ""
}

func (g *Game) classPath() ([]string, error) {
	var cp []string
	for _, l := range g.version.Libraries {
		if !allowed(l.Rules, nil) {
			continue
		}
		rel, ok, err := l.jarPath()
		if err != nil {
			return nil, err
		}
		if file := filepath.Join(g.Dir, rel); ok && !slices.Contains(cp, file) {
			cp = append(cp, file)
		}
	}
	return append(cp, filepath.Join(g.VersionDir(), g.Target.Minecraft+".jar")), nil
}

// Command is everything after javaw.exe. It holds the login token.
func (g *Game) Command(s Start) ([]string, error) {
	v := g.version
	cp, err := g.classPath()
	if err != nil {
		return nil, err
	}
	p := s.Player
	assets := g.Assets()
	features := map[string]bool{"is_demo_user": p.Demo}
	fill := map[string]string{
		"auth_player_name": p.Name, "auth_uuid": p.UUID, "auth_access_token": p.Token, "auth_xuid": p.XUID,
		"auth_session": "token:" + p.Token + ":" + p.UUID, "clientid": p.ClientID, "user_type": "msa",
		"user_properties": "{}", "version_name": g.Target.Minecraft, "version_type": v.Type,
		"game_directory": s.GameDir, "assets_root": assets, "assets_index_name": v.AssetIndex.ID,
		"game_assets": g.virtualAssets(), "natives_directory": s.Natives,
		"launcher_name": "HeroContainer", "launcher_version": version.Number,
		"library_directory": filepath.Join(g.Dir, "libraries"), "classpath_separator": string(os.PathListSeparator),
		"classpath": strings.Join(cp, string(os.PathListSeparator)),
	}
	var pairs []string
	for k, v := range fill {
		pairs = append(pairs, "${"+k+"}", v)
	}
	// One pass, so that a value can never bring in another placeholder.
	r := strings.NewReplacer(pairs...)

	jvm := []string{"-Djava.library.path=${natives_directory}", "-cp", "${classpath}"}
	var game []string
	if v.Arguments != nil {
		if a := values(v.Arguments.JVM, features); len(a) > 0 {
			jvm = a
		}
		game = values(v.Arguments.Game, features)
	}
	if v.OldArgs != "" {
		if game = strings.Fields(v.OldArgs); p.Demo {
			game = append(game, "--demo")
		}
	}
	out := []string{fmt.Sprintf("-Xmx%dM", s.Memory)}
	if l := v.Logging.Client; l.File.ID != "" && l.Argument != "" {
		out = append(out, strings.ReplaceAll(l.Argument, "${path}", filepath.Join(g.LogConfigs(), l.File.ID)))
	}
	for _, a := range jvm {
		out = append(out, r.Replace(a))
	}
	out = append(out, v.MainClass)
	for _, a := range game {
		out = append(out, r.Replace(a))
	}
	return out, nil
}

// OldResources reports whether this version looks for its sounds in the game
// folder, and where they are.
func (g *Game) OldResources() (string, bool) {
	return g.virtualAssets(), g.version.AssetIndex.ID == "pre-1.6"
}
