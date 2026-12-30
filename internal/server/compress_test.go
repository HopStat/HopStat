package server

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestTextFilesAreCompressed(t *testing.T) {
	const script = "console.log('hopstat')"
	s := New(testServerConfig(), setupTestDB(t), nil, fstest.MapFS{
		"index.html":         {Data: []byte("<title>Looking Glass</title>")},
		"appearance-boot.js": {Data: []byte(script)},
		"assets/app.js":      {Data: []byte(script)},
		"assets/font.woff2":  {Data: []byte("font")},
	}, nil, "dev")
	get := func(path string, header map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for k, v := range header {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		s.router.ServeHTTP(rec, req)
		return rec
	}

	for range 2 { // compressed, then from the cache
		for _, path := range []string{"/assets/app.js", "/appearance-boot.js", "/"} {
			rec := get(path, map[string]string{"Accept-Encoding": "br, gzip"})
			if rec.Header().Get("Content-Encoding") != "gzip" || rec.Header().Get("Vary") != "Accept-Encoding" {
				t.Fatalf("%s headers = %v", path, rec.Header())
			}
			zr, err := gzip.NewReader(rec.Body)
			if err != nil {
				t.Fatal(err)
			}
			if body, _ := io.ReadAll(zr); path != "/" && string(body) != script {
				t.Errorf("%s = %q", path, body)
			}
		}
	}

	if rec := get("/assets/app.js", nil); rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != script {
		t.Errorf("plain client got %v %q", rec.Header(), rec.Body)
	}
	if rec := get("/assets/app.js", map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-6"}); rec.Code != http.StatusPartialContent || rec.Body.String() != "console" {
		t.Errorf("range = %d %q", rec.Code, rec.Body)
	}
	if rec := get("/assets/font.woff2", map[string]string{"Accept-Encoding": "gzip"}); rec.Header().Get("Content-Encoding") != "" {
		t.Error("a font is already compressed")
	}
}

func TestAcceptsGzip(t *testing.T) {
	for header, want := range map[string]bool{
		"gzip": true, "br;q=1.0, GZIP; q=0.5": true, "": false, "br": false, "gzip;q=0": false, "gzip;q=x": false,
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Accept-Encoding", header)
		if got := acceptsGzip(r); got != want {
			t.Errorf("%q = %v", header, got)
		}
	}
}
