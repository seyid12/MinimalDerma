package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestEmbeddedStaticAssetsAndScriptIntegrity(t *testing.T) {
	handler := Handler()

	// 1. index.html must load cleanly, emit a build ETag, and return 304 on matching If-None-Match
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /: expected 200, got %d", rec.Code)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("GET /: expected non-empty ETag header for cache revalidation")
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-cache") {
		t.Fatalf("GET /: expected Cache-Control no-cache, got %q", cc)
	}
	req304 := httptest.NewRequest(http.MethodGet, "/", nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	handler.ServeHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("GET / with matching If-None-Match: expected 304, got %d", rec304.Code)
	}
	html := rec.Body.String()

	scriptRe := regexp.MustCompile(`<script\s+src="([^"]+)"`)
	matches := scriptRe.FindAllStringSubmatch(html, -1)
	if len(matches) < 7 {
		t.Fatalf("expected modular script tags in index.html, got %d", len(matches))
	}

	declRe := regexp.MustCompile(`(?m)^(?:async\s+)?function\s+([A-Za-z0-9_$]+)|^(?:const|let|var)\s+([A-Za-z0-9_$]+)`)
	seenDecls := map[string]string{}

	for _, m := range matches {
		srcPath := m[1]
		sReq := httptest.NewRequest(http.MethodGet, srcPath, nil)
		sRec := httptest.NewRecorder()
		handler.ServeHTTP(sRec, sReq)
		if sRec.Code != http.StatusOK {
			t.Fatalf("GET %s: expected 200, got %d", srcPath, sRec.Code)
		}
		body := sRec.Body.String()
		if len(strings.TrimSpace(body)) == 0 {
			t.Fatalf("GET %s: empty script body", srcPath)
		}
		if ct := sRec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
			t.Fatalf("GET %s: expected javascript content-type, got %q", srcPath, ct)
		}

		// Ensure no duplicate top-level declarations across modular scripts (excluding IIFE forms.js)
		if srcPath != "/forms.js" {
			for _, dm := range declRe.FindAllStringSubmatch(body, -1) {
				name := dm[1]
				if name == "" {
					name = dm[2]
				}
				if prev, dup := seenDecls[name]; dup {
					t.Fatalf("duplicate top-level JS declaration %q in %s and %s", name, prev, srcPath)
				}
				seenDecls[name] = srcPath
			}
		}
	}

	// 2. Verify brand logo & favicon assets serve cleanly
	for _, asset := range []string{"/logo.png", "/favicon.png", "/favicon.ico"} {
		aReq := httptest.NewRequest(http.MethodGet, asset, nil)
		aRec := httptest.NewRecorder()
		handler.ServeHTTP(aRec, aReq)
		if aRec.Code != http.StatusOK || aRec.Body.Len() == 0 {
			t.Fatalf("GET %s: expected 200 non-empty asset, got status=%d bytes=%d", asset, aRec.Code, aRec.Body.Len())
		}
	}

	// 3. Verify zero inline event handlers in any embedded file under static/
	inlineRe := regexp.MustCompile(`on(click|change|submit|input|error|load)=`)
	if err := fs.WalkDir(staticFS, "static", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, rerr := staticFS.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		if inlineRe.Match(data) {
			t.Errorf("inline JS event handler detected in %s", path)
		}
		return nil
	}); err != nil {
		t.Fatalf("walk staticFS: %v", err)
	}
}
