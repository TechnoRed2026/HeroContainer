package sandbox

import (
	"fmt"
	"path"
	"strings"
)

// Protected is a place that must never be exposed, even through a parent folder.
type Protected struct {
	Path string
	What string
}

// protectedUnderHome is relative to the user's profile folder.
var protectedUnderHome = []Protected{
	{".ssh", "SSH keys"},
	{".aws", "cloud credentials"},
	{".azure", "cloud credentials"},
	{".kube", "cloud credentials"},
	{".docker", "registry credentials"},
	{".gnupg", "private keys"},
	{".git-credentials", "git passwords"},
	{".netrc", "passwords"},
	{".config/gcloud", "cloud credentials"},
	{".config/gh", "GitHub token"},
	{"AppData/Roaming/gcloud", "cloud credentials"},
	{"AppData/Roaming/GitHub CLI", "GitHub token"},
	{"AppData/Local/Google/Chrome", "browser profile"},
	{"AppData/Local/Microsoft/Edge", "browser profile"},
	{"AppData/Local/BraveSoftware", "browser profile"},
	{"AppData/Local/Vivaldi", "browser profile"},
	{"AppData/Local/Mozilla", "browser profile"},
	{"AppData/Roaming/Mozilla", "browser profile"},
	{"AppData/Local/Opera Software", "browser profile"},
	{"AppData/Roaming/Opera Software", "browser profile"},
	{"AppData/Roaming/discord", "Discord token"},
	{"AppData/Roaming/discordcanary", "Discord token"},
	{"AppData/Roaming/discordptb", "Discord token"},
	{"AppData/Local/Microsoft/Credentials", "Windows credentials"},
	{"AppData/Local/Microsoft/Vault", "Windows credentials"},
	{"AppData/Roaming/Microsoft/Credentials", "Windows credentials"},
	{"AppData/Roaming/Microsoft/Protect", "Windows encryption keys"},
	{"AppData/Roaming/Microsoft/Crypto", "Windows encryption keys"},
	{"AppData/Roaming/ModrinthApp/app.db", "Modrinth account tokens"},
	{"AppData/Roaming/ModrinthApp/app.db-wal", "Modrinth account tokens"},
	{"AppData/Roaming/ModrinthApp/app.db-shm", "Modrinth account tokens"},
	{"AppData/Roaming/com.modrinth.theseus/app.db", "Modrinth account tokens"},
	{"AppData/Local/HeroContainer/account", "HeroContainer account tokens"},
	{"AppData/Roaming/PrismLauncher/accounts.json", "Prism account tokens"},
	{"AppData/Roaming/.minecraft/launcher_accounts.json", "Minecraft account tokens"},
	{"AppData/Roaming/.minecraft/launcher_accounts_microsoft_store.json", "Minecraft account tokens"},
	{"AppData/Roaming/.minecraft/launcher_msa_credentials.bin", "Minecraft account tokens"},
}

// ProtectedPaths returns the protected places for a user profile folder.
func ProtectedPaths(home string) []Protected {
	out := make([]Protected, 0, len(protectedUnderHome))
	for _, p := range protectedUnderHome {
		out = append(out, Protected{Path: norm(home) + "/" + norm(p.Path), What: p.What})
	}
	return out
}

// norm makes Windows paths comparable. Comparing without case is the strict choice.
func norm(p string) string {
	return strings.ToLower(path.Clean(strings.ReplaceAll(p, `\`, "/")))
}

// within reports whether child is parent or lies inside it.
func within(child, parent string) bool {
	c, p := norm(child), norm(parent)
	return c == p || strings.HasPrefix(c, strings.TrimSuffix(p, "/")+"/")
}

func isRoot(p string) bool {
	n := norm(p)
	return n == "/" || n == "." || (len(n) == 2 && n[1] == ':')
}

// CheckFolders refuses folder lists that would expose something they should not.
// own holds HeroContainer's files (program, config) that must stay unwritable.
func CheckFolders(folders []Folder, protected []Protected, own []string) error {
	for _, f := range folders {
		if isRoot(f.Path) {
			return fmt.Errorf("refusing %q: a whole drive cannot be shared", f.Path)
		}
		if strings.HasPrefix(norm(f.Path), "//") || strings.HasPrefix(f.Path, `\\`) {
			return fmt.Errorf("refusing %q: network folders cannot be protected", f.Path)
		}
		for _, p := range protected {
			if within(f.Path, p.Path) {
				return fmt.Errorf("refusing %q: it is inside a protected place (%s)", f.Path, p.What)
			}
			if within(p.Path, f.Path) {
				return fmt.Errorf("refusing %q: it contains %s (%s)", f.Path, p.What, p.Path)
			}
		}
		if f.Access != ReadWrite {
			continue
		}
		for _, o := range own {
			if within(o, f.Path) {
				return fmt.Errorf("refusing %q: the game could change HeroContainer's own file %s", f.Path, o)
			}
		}
		for _, ro := range folders {
			// Windows adds up both rules, so the inner folder would silently become writable.
			if ro.Access == ReadOnly && within(ro.Path, f.Path) {
				return fmt.Errorf("refusing %q: read-only %q is inside this read-write folder", f.Path, ro.Path)
			}
		}
	}
	return nil
}
