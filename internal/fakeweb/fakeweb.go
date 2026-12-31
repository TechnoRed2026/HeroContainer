// Package fakeweb is a made-up internet for the tests: a few tiny files at the
// real addresses.
package fakeweb

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"

	"herocontainer/internal/download"
)

// Web answers requests from a table; everything else is "not found".
type Web struct {
	mu     sync.Mutex
	Pages  map[string][]byte                                 // by address, without the query
	Answer map[string]func(*http.Request, []byte) (int, any) // the same, computed
	Asked  []string
	Down   bool
}

// New returns an empty internet.
func New() *Web {
	return &Web{Pages: map[string][]byte{}, Answer: map[string]func(*http.Request, []byte) (int, any){}}
}

// Client downloads from it.
func (w *Web) Client() *download.Client { return &download.Client{HTTP: &http.Client{Transport: w}} }

func (w *Web) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.Down {
		return nil, io.ErrUnexpectedEOF
	}
	address, _, _ := strings.Cut(r.URL.String(), "?")
	w.Asked = append(w.Asked, address)
	code, body := http.StatusNotFound, []byte(nil)
	if b, ok := w.Pages[address]; ok {
		code, body = http.StatusOK, b
	} else if f := w.Answer[address]; f != nil {
		in, _ := io.ReadAll(r.Body)
		var v any
		code, v = f(r, in)
		body = JSON(v)
	}
	return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}, Request: r}, nil
}

// Count is how often an address was asked for.
func (w *Web) Count(address string) (n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, a := range w.Asked {
		if a == address {
			n++
		}
	}
	return n
}

// JSON encodes a value.
func JSON(v any) []byte { b, _ := json.Marshal(v); return b }

// M is a JSON object.
type M = map[string]any

// SHA1 and SHA512 are checksums as text.
func SHA1(b []byte) string   { s := sha1.Sum(b); return hex.EncodeToString(s[:]) }
func SHA512(b []byte) string { s := sha512.Sum512(b); return hex.EncodeToString(s[:]) }

// Zip packs files; names and contents alternate.
func Zip(files ...string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i+1 < len(files); i += 2 {
		f, _ := z.Create(files[i])
		io.WriteString(f, files[i+1])
	}
	z.Close()
	return b.Bytes()
}

// File serves a file and describes it as Mojang does.
func (w *Web) File(address, path string, content []byte) M {
	w.Pages[address] = content
	return M{"url": address, "path": path, "sha1": SHA1(content), "size": len(content)}
}

// Minecraft adds Minecraft 1.21.4 with Java, Fabric 0.16.10 and NeoForge 21.4.1.
func (w *Web) Minecraft() {
	const maven = "https://libraries.minecraft.net/"
	asset := []byte("a sound")
	sum := SHA1(asset)
	w.Pages["https://resources.download.minecraft.net/"+sum[:2]+"/"+sum] = asset
	index := w.File("https://piston-meta.mojang.com/index.json", "", JSON(M{"objects": M{"sounds/a.ogg": M{"hash": sum, "size": len(asset)}}}))
	index["id"] = "19"
	logs := w.File("https://piston-data.mojang.com/log.xml", "", []byte("<x/>"))
	logs["id"] = "client.xml"
	version := JSON(M{
		"id": "1.21.4", "type": "release", "mainClass": "net.minecraft.client.main.Main", "assetIndex": index,
		"javaVersion": M{"component": "java-runtime-delta", "majorVersion": 21},
		"downloads":   M{"client": w.File("https://piston-data.mojang.com/client.jar", "", Zip("Main.class", "x"))},
		"logging":     M{"client": M{"argument": "-Dlog4j.configurationFile=${path}", "file": logs}},
		"libraries": []M{
			{"name": "org.ow2.asm:asm:9.6", "downloads": M{"artifact": w.File(maven+"asm-9.6.jar", "org/ow2/asm/asm/9.6/asm-9.6.jar", []byte("old asm"))}},
			{"name": "a:mac:1", "rules": []M{{"action": "allow", "os": M{"name": "osx"}}}, "downloads": M{"artifact": M{"url": "https://nowhere/", "path": "a/mac/1/mac-1.jar"}}},
			{"name": "a:dll:1", "natives": M{"windows": "natives-windows"}, "extract": M{"exclude": []string{"META-INF/"}},
				"downloads": M{"classifiers": M{"natives-windows": w.File(maven+"dll.jar", "a/dll/1/dll-1-natives-windows.jar", Zip("a.dll", "dll", "META-INF/x", "no"))}}},
		},
		"arguments": M{
			"jvm":  []any{"-Djava.library.path=${natives_directory}/java", "-cp", "${classpath}"},
			"game": []any{"--username", "${auth_player_name}", "--gameDir", "${game_directory}", "--assetsDir", "${assets_root}", "--accessToken", "${auth_access_token}", M{"rules": []M{{"action": "allow", "features": M{"is_demo_user": true}}}, "value": "--demo"}},
		},
	})
	entry := w.File("https://piston-meta.mojang.com/1.21.4.json", "", version)
	entry["id"], entry["type"] = "1.21.4", "release"
	w.Pages["https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"] = JSON(M{"versions": []M{
		{"id": "25w01a", "type": "snapshot"}, entry, {"id": "1.20.1", "type": "release"}}})

	files := M{"bin": M{"type": "directory"}}
	for _, f := range []string{"bin/java.exe", "bin/javaw.exe", "release"} {
		text := f
		if f == "release" {
			text = "JAVA_VERSION=\"21.0.7\"\n"
		}
		files[f] = M{"type": "file", "downloads": M{"raw": w.File("https://piston-data.mojang.com/java/"+f, "", []byte(text))}}
	}
	list := w.File("https://piston-meta.mojang.com/java.json", "", JSON(M{"files": files}))
	w.Pages["https://launchermeta.mojang.com/v1/products/java-runtime/2ec0cc96c44e5a76b9c8b7c39df7210883d12871/all.json"] =
		JSON(M{"windows-x64": M{"java-runtime-delta": []M{{"manifest": list}}}})

	const fabric = "https://meta.fabricmc.net/v2/versions/loader/1.21.4"
	w.Pages[fabric] = JSON([]M{{"loader": M{"version": "0.16.10"}}, {"loader": M{"version": "0.17.0-beta.1"}}, {"loader": M{"version": "0.16.9"}}})
	w.Pages[fabric+"/0.16.10/profile/json"] = JSON(M{"inheritsFrom": "1.21.4", "mainClass": "net.fabricmc.Knot", "arguments": M{"jvm": []string{"-DFabric= x "}, "game": []string{}},
		"libraries": []M{{"name": "net.fabricmc:fabric-loader:0.16.10", "url": "https://maven.fabricmc.net/"}, {"name": "org.ow2.asm:asm:9.7", "url": "https://maven.fabricmc.net/"}}})
	for _, f := range []string{"net/fabricmc/fabric-loader/0.16.10/fabric-loader-0.16.10.jar", "org/ow2/asm/asm/9.7/asm-9.7.jar"} {
		w.Pages["https://maven.fabricmc.net/"+f] = []byte(f)
		w.Pages["https://maven.fabricmc.net/"+f+".sha1"] = []byte(SHA1([]byte(f)) + "\n")
	}

	w.Pages["https://maven.neoforged.net/api/maven/versions/releases/net/neoforged/neoforge"] =
		JSON(M{"versions": []string{"21.4.0-beta", "21.4.1", "21.4.10-beta", "21.5.1", "20.2.3"}})
	tool := w.File("https://maven.neoforged.net/tool.jar", "net/neo/tool/1/tool-1.jar", Zip("META-INF/MANIFEST.MF", "Main-Class: net.neo.Tool\r\n\r\n"))
	installer := Zip(
		"install_profile.json", string(JSON(M{"spec": 1, "minecraft": "1.21.4", "json": "/version.json",
			"libraries": []M{{"name": "net.neo:tool:1", "downloads": M{"artifact": tool}}},
			"data":      M{"PATCHED": M{"client": "[net.neo:client:1:patched]"}, "PATCHED_SHA": M{"client": "'" + SHA1([]byte("patched")) + "'"}, "BINPATCH": M{"client": "/data/client.lzma"}},
			"processors": []M{
				{"sides": []string{"server"}, "jar": "net.neo:tool:1", "args": []string{"never"}},
				{"jar": "net.neo:tool:1", "classpath": []string{}, "args": []string{"--in", "{MINECRAFT_JAR}", "--patch", "{BINPATCH}", "--out", "{PATCHED}"}, "outputs": M{"{PATCHED}": "{PATCHED_SHA}"}},
			}})),
		"version.json", string(JSON(M{"inheritsFrom": "1.21.4", "mainClass": "net.neo.Client",
			"arguments": M{"jvm": []string{"-DlibraryDirectory=${library_directory}"}, "game": []string{"--fml.neoForgeVersion", "21.4.1"}}, "libraries": []M{}})),
		"data/client.lzma", "patch")
	const neo = "https://maven.neoforged.net/releases/net/neoforged/neoforge/21.4.1/neoforge-21.4.1-installer.jar"
	w.Pages[neo], w.Pages[neo+".sha1"] = installer, []byte(SHA1(installer))
}

// Modrinth adds a mod "Big Map" that needs "Library", and a modpack with it.
func (w *Web) Modrinth() {
	const api, cdn = "https://api.modrinth.com/v2/", "https://cdn.modrinth.com/"
	file := func(name, text string) M {
		w.Pages[cdn+name] = []byte(text)
		return M{"url": cdn + name, "filename": name, "primary": true, "size": len(text), "hashes": M{"sha512": SHA512([]byte(text)), "sha1": SHA1([]byte(text))}}
	}
	version := func(id, project, kind, number string, f M, needs ...M) M {
		return M{"id": id, "project_id": project, "version_type": kind, "version_number": number, "name": project + " " + number,
			"game_versions": []string{"1.21.4"}, "loaders": []string{"fabric"}, "files": []M{f}, "dependencies": needs}
	}
	lib := version("vlib", "LIB", "release", "3.0", file("library-3.0.jar", "library"))
	old := version("vmap1", "MAP", "release", "1.0", file("bigmap-1.0.jar", "map one"), M{"project_id": "LIB", "dependency_type": "required"}, M{"project_id": "OPT", "dependency_type": "optional"})
	next := version("vmap2", "MAP", "release", "2.0", file("bigmap-2.0.jar", "map two"), M{"project_id": "LIB", "dependency_type": "required"})
	beta := version("vmap3", "MAP", "beta", "3.0", file("bigmap-3.0.jar", "map three"))
	w.Pages[api+"project/LIB/version"] = JSON([]M{lib})
	w.Pages[api+"project/MAP/version"] = JSON([]M{beta, old})
	w.Pages[api+"projects"] = JSON([]M{
		{"id": "MAP", "title": "Big Map", "slug": "big-map", "icon_url": cdn + "map.png"},
		{"id": "LIB", "title": "Library", "slug": "library"}, {"id": "PACK", "title": "Test: Pack", "slug": "test-pack"}})
	w.Pages[api+"search"] = JSON(M{"total_hits": 1, "hits": []M{{"project_id": "MAP", "slug": "big-map", "title": "Big Map", "description": "Shows a map", "author": "someone", "downloads": 1234567}}})
	w.Answer[api+"version_files/update"] = func(*http.Request, []byte) (int, any) {
		return 200, M{SHA512([]byte("map one")): next, SHA512([]byte("library")): lib}
	}
	w.Answer[api+"version_files"] = func(*http.Request, []byte) (int, any) { return 200, M{SHA512([]byte("map one")): old} }

	pack := Zip("modrinth.index.json", string(JSON(M{"formatVersion": 1, "game": "minecraft", "name": "Test Pack",
		"dependencies": M{"minecraft": "1.21.4", "fabric-loader": "0.16.10"},
		"files": []M{
			{"path": "mods/bigmap-1.0.jar", "hashes": M{"sha512": SHA512([]byte("map one"))}, "downloads": []string{cdn + "bigmap-1.0.jar"}, "fileSize": 7},
			{"path": "mods/server.jar", "env": M{"client": "unsupported"}, "hashes": M{"sha512": "x"}, "downloads": []string{"https://nowhere/"}},
		}})),
		"overrides/config/a.txt", "both", "client-overrides/config/a.txt", "client", "overrides/options.txt", "o")
	w.Pages[cdn+"pack.mrpack"] = pack
	w.Pages[api+"project/PACK/version"] = JSON([]M{version("vpack", "PACK", "release", "1", M{"url": cdn + "pack.mrpack", "filename": "pack.mrpack", "primary": true, "size": len(pack), "hashes": M{"sha512": SHA512(pack)}})})
}
