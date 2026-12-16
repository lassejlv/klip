package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStudioAssets(t *testing.T) {
	handler, fragment, err := studioHandler("")
	if err != nil || fragment != "" {
		t.Fatalf("starting without a file: %q, %v", fragment, err)
	}
	for _, path := range []string{"/", "/studio.css", "/studio.js", "/render.js", "/assets/diths.js", "/fuji.jpg"} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		if res.Code != http.StatusOK || res.Body.Len() == 0 {
			t.Errorf("%s: HTTP %d, %d bytes", path, res.Code, res.Body.Len())
		}
	}
}

func TestStudioMedia(t *testing.T) {
	dir := t.TempDir()
	name := "Æble & pære.mp4"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	handler, fragment, err := studioHandler(path)
	if err != nil {
		t.Fatal(err)
	}
	params, err := url.ParseQuery(strings.TrimPrefix(fragment, "#"))
	if err != nil || params.Get("name") != name || params.Get("video") != "1" || params.Get("media") == "" {
		t.Fatal("missing media information")
	}
	req := httptest.NewRequest(http.MethodGet, "/media/"+params.Get("media"), nil)
	req.Header.Set("Range", "bytes=2-5")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusPartialContent || res.Body.String() != "2345" {
		t.Fatalf("video seeking: HTTP %d, got %q", res.Code, res.Body.String())
	}
	for _, path := range []string{"/media/other", "/studio.go", "/media/" + url.PathEscape(name)} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		if res.Code != http.StatusNotFound {
			t.Errorf("unexpected access to %s: HTTP %d", path, res.Code)
		}
	}
	if _, _, err := studioHandler(dir); err == nil {
		t.Fatal("accepted a directory as media")
	}
}
