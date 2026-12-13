package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"sort"
	"strings"
)

//go:embed static/*
var staticFS embed.FS

// computeStaticETag hashes all embedded static files once at startup so every
// binary build yields a unique strong ETag even though embed.FS has zero ModTime.
func computeStaticETag(sub fs.FS) string {
	var paths []string
	_ = fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			paths = append(paths, p)
		}
		return nil
	})
	sort.Strings(paths)
	h := sha256.New()
	for _, p := range paths {
		h.Write([]byte(p))
		h.Write([]byte{0})
		if b, err := fs.ReadFile(sub, p); err == nil {
			h.Write(b)
		}
		h.Write([]byte{0})
	}
	return `"` + hex.EncodeToString(h.Sum(nil))[:16] + `"`
}

// Handler returns an http.Handler serving the embedded salon admin SPA with
// build-hash ETag validation and Cache-Control: no-cache so browsers pick up
// new deploys immediately without requiring Ctrl+F5 while still supporting 304.
func Handler() http.Handler {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	etag := computeStaticETag(sub)
	fsHandler := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", etag)
		if inm := r.Header.Get("If-None-Match"); inm != "" && strings.Contains(inm, etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		fsHandler.ServeHTTP(w, r)
	})
}

// AdminPageHandler serves the dedicated Platform Super Admin console at /admin.
func AdminPageHandler() http.HandlerFunc {
	page, err := staticFS.ReadFile("static/admin.html")
	if err != nil {
		panic(err)
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(page)
	}
}
