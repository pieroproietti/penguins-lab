package webui

import (
	"embed"
	"io/fs"
)

//go:embed static/*
var embeddedStatic embed.FS

// StaticFS returns the embedded `static/` sub-filesystem (`index.html`, `app.js`, `style.css`).
func StaticFS() (fs.FS, error) {
	return fs.Sub(embeddedStatic, "static")
}

// IndexHTML returns the raw bytes of `static/index.html`.
func IndexHTML() ([]byte, error) {
	return embeddedStatic.ReadFile("static/index.html")
}
