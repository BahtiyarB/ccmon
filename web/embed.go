// Package web bundles the ccmon serve web panel as embedded static assets.
package web

import (
	"embed"
	"mime"
	"net/http"
)

//go:embed index.html app.js style.css
var assets embed.FS

func init() {
	// Force correct MIME types regardless of the host OS registry
	// (Windows can otherwise report text/plain for .js / .css).
	mime.AddExtensionType(".html", "text/html; charset=utf-8")
	mime.AddExtensionType(".js", "text/javascript; charset=utf-8")
	mime.AddExtensionType(".css", "text/css; charset=utf-8")
}

// Handler returns an http.Handler that serves the embedded panel assets.
// A request for "/" serves index.html; "/app.js" and "/style.css" serve
// their respective files.
func Handler() http.Handler {
	return http.FileServer(http.FS(assets))
}
