package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuildManifest(t *testing.T) {
	m := buildManifest(map[string]string{
		"site_name":        "Test LG",
		"site_description": "Probe",
		"header_color":     "#336699",
		"logo_path":        "/logo.png?v=3",
	})
	if m.Name != "Test LG" || m.ShortName != "Test LG" || m.Description != "Probe" {
		t.Fatalf("unexpected names: %+v", m)
	}
	if m.StartURL != "/" || m.Scope != "/" || m.Display != "standalone" {
		t.Fatalf("app must open the query page standalone: %+v", m)
	}
	if m.ThemeColor != "#336699" || m.BackgroundColor != "#336699" {
		t.Fatalf("unexpected colours: %+v", m)
	}
	if m.Icons[0].Src != "/logo.png?v=3" || m.Icons[0].Type != "image/png" {
		t.Fatalf("raster logo should lead the icons: %+v", m.Icons)
	}
}

func TestBuildManifest_Defaults(t *testing.T) {
	m := buildManifest(map[string]string{"logo_path": "/logo.svg"})
	if m.Name != "Looking Glass" || m.ThemeColor != "#1e293b" {
		t.Fatalf("unexpected defaults: %+v", m)
	}
	for _, icon := range m.Icons {
		if strings.Contains(icon.Src, ".svg") {
			t.Fatalf("svg logo must not be a home-screen icon: %+v", m.Icons)
		}
	}
	if len(m.Icons) != 3 {
		t.Fatalf("want the three default icons, got %+v", m.Icons)
	}
}

func TestBuildManifest_WebPLogo(t *testing.T) {
	m := buildManifest(map[string]string{"logo_path": "/logo.webp?v=2"})
	if m.Icons[0].Src != "/logo.webp?v=2" || m.Icons[0].Type != "image/webp" {
		t.Fatalf("webp logo should lead the icons: %+v", m.Icons)
	}
}

func TestBuildManifest_JPEGLogo(t *testing.T) {
	for _, path := range []string{"/logo.jpg?v=2", "/logo.jpeg", "/LOGO.JPG"} {
		m := buildManifest(map[string]string{"logo_path": path})
		if m.Icons[0].Src != path || m.Icons[0].Type != "image/jpeg" {
			t.Fatalf("%s should lead the icons as image/jpeg: %+v", path, m.Icons)
		}
	}
}

func TestPWARoutes(t *testing.T) {
	prev := pwaSettings
	pwaSettings = func() map[string]string { return map[string]string{"site_name": "Edge LG"} }
	t.Cleanup(func() { pwaSettings = prev })

	dist := newRichDistFS()
	dist.files["pwa-icon-192.png"] = []byte{0x89, 0x50, 0x4E, 0x47}
	dist.files["sw.js"] = []byte(`self.addEventListener('fetch', () => {})`)
	srv := New(testServerConfig(), setupTestDB(t), nil, dist, nil, "dev")

	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		srv.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}

	w := get("/manifest.webmanifest")
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/manifest+json") {
		t.Fatalf("manifest: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	var m webManifest
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil || m.Name != "Edge LG" {
		t.Fatalf("manifest body: %v %+v", err, m)
	}

	w = get("/sw.js")
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/javascript") {
		t.Fatalf("sw.js: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("sw.js must not be cached long: %q", w.Header().Get("Cache-Control"))
	}

	if w = get("/pwa-icon-192.png"); w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("icon: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if w = get("/pwa-icon-512.png"); w.Code != http.StatusNotFound {
		t.Fatalf("missing icon: %d", w.Code)
	}
}

func TestPWARoutes_MarshalErrorAndMissingWorker(t *testing.T) {
	prevSettings := pwaSettings
	prevMarshal := pwaMarshal
	pwaSettings = func() map[string]string { return map[string]string{"site_name": "Edge LG"} }
	pwaMarshal = func(v any) ([]byte, error) { return nil, errors.New("marshal fail") }
	t.Cleanup(func() {
		pwaSettings = prevSettings
		pwaMarshal = prevMarshal
	})

	srv := New(testServerConfig(), setupTestDB(t), nil, newRichDistFS(), nil, "dev")

	w := httptest.NewRecorder()
	srv.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/manifest.webmanifest", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("manifest marshal error: %d", w.Code)
	}

	w = httptest.NewRecorder()
	srv.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/sw.js", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing sw.js: %d", w.Code)
	}
}
