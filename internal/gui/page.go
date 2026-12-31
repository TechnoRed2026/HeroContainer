package gui

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"strings"
)

var (
	//go:embed ui/app.css
	css string
	//go:embed ui/app.js
	script string
	//go:embed ui/icon.svg
	icon []byte
	//go:embed ui/inter.woff2
	font []byte
	//go:embed ui/inter-ext.woff2
	fontExt []byte
)

// Page is the whole window as one document. Nothing is loaded from a network or
// served on a port. mode is "app", "setup" or "uninstall".
func Page(mode string) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	nonce := hex.EncodeToString(b)
	data := func(mime string, content []byte) string {
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(content)
	}
	style := strings.NewReplacer("{{INTER}}", data("font/woff2", font), "{{INTEREXT}}", data("font/woff2", fontExt)).Replace(css)
	return strings.NewReplacer(
		"{{NONCE}}", nonce, "{{MODE}}", mode, "{{ICON}}", data("image/svg+xml", icon),
		"{{CSS}}", style, "{{JS}}", script,
	).Replace(page), nil
}

const page = `<!doctype html>
<html lang="en" data-page="{{MODE}}">
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; script-src 'nonce-{{NONCE}}'; font-src data:; img-src data:; form-action 'none'; base-uri 'none'">
<title>HeroContainer</title>
<style>{{CSS}}</style>
</head>
<body>
<div id="app"></div>
<div id="toast" role="status" hidden></div>
<img id="logo" src="{{ICON}}" alt="" hidden>
<script nonce="{{NONCE}}">{{JS}}</script>
</body>
</html>`
