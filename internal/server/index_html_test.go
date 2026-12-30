package server

import (
	"errors"
	"strings"
	"testing"

	"github.com/HopStat/HopStat/internal/sitecache"
	"github.com/HopStat/HopStat/internal/store/queries"
)

// Not parallel: injectIndexHTML reads the process-wide sitecache, which each of these
// tests overwrites with different settings.
func TestInjectIndexHTML(t *testing.T) {
	db := setupTestDB(t)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := queries.New(db).SetSettings(map[string]string{
		"site_name":    "Test LG",
		"header_color": "#336699",
		"logo_path":    "/uploads/logo.svg",
	}); err != nil {
		t.Fatal(err)
	}
	if err := sitecache.RefreshSettings(db, 0); err != nil {
		t.Fatal(err)
	}

	indexHTML := []byte(`<!doctype html><html><head><!-- hopstat:bootstrap --><title>Looking Glass</title><meta name="theme-color" content="#1e293b" /><meta name="apple-mobile-web-app-title" content="Looking Glass" /></head><body></body></html>`)
	out := injectIndexHTML(indexHTML)

	html := string(out)
	if !strings.Contains(html, `<title>Test LG</title>`) {
		t.Fatalf("expected injected title, got %q", html)
	}
	if !strings.Contains(html, `<meta name="apple-mobile-web-app-title" content="Test LG" />`) {
		t.Fatalf("expected home-screen title, got %q", html)
	}
	if !strings.Contains(html, `<meta name="theme-color" content="#336699" />`) {
		t.Fatalf("expected theme colour, got %q", html)
	}
	if !strings.Contains(html, `"logo_path":"/uploads/logo.svg"`) {
		t.Fatalf("logo missing from the bootstrap: %s", html)
	}
	if !strings.Contains(html, `"header_color":"#336699"`) {
		t.Fatalf("expected injected header color, got %q", html)
	}
	if !strings.Contains(html, `"site_name":"Test LG"`) {
		t.Fatalf("expected injected site name, got %q", html)
	}
}

func TestInjectIndexHTML_EmptySettings(t *testing.T) {
	// Stub the cache rather than relying on it being empty: every other test in this file
	// populates the process-wide sitecache, so the state here depends on run order.
	prev := indexHTMLAllSettings
	indexHTMLAllSettings = func() map[string]string { return nil }
	t.Cleanup(func() { indexHTMLAllSettings = prev })

	indexHTML := []byte(`<!doctype html><html><head><!-- hopstat:bootstrap --><title>Looking Glass</title></head></html>`)
	out := injectIndexHTML(indexHTML)
	if string(out) != string(indexHTML) {
		t.Fatalf("expected unchanged html")
	}
}

func TestInjectIndexHTML_Defaults(t *testing.T) {
	db := setupTestDB(t)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := queries.New(db).SetSettings(map[string]string{"site_name": "", "header_color": ""}); err != nil {
		t.Fatal(err)
	}
	if err := sitecache.RefreshSettings(db, 0); err != nil {
		t.Fatal(err)
	}

	indexHTML := []byte(`<!doctype html><html><head><!-- hopstat:bootstrap --><title>Looking Glass</title></head></html>`)
	out := injectIndexHTML(indexHTML)
	html := string(out)
	if !strings.Contains(html, `<title>Looking Glass</title>`) {
		t.Fatalf("expected default title, got %q", html)
	}
	if !strings.Contains(html, `"header_color":"#1e293b"`) {
		t.Fatalf("expected default header color, got %q", html)
	}
}

func TestInjectIndexHTML_MarshalError(t *testing.T) {
	prev := indexHTMLMarshal
	indexHTMLMarshal = func(v any) ([]byte, error) {
		return nil, errors.New("marshal fail")
	}
	t.Cleanup(func() { indexHTMLMarshal = prev })

	db := setupTestDB(t)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := queries.New(db).SetSettings(map[string]string{"site_name": "X"}); err != nil {
		t.Fatal(err)
	}
	if err := sitecache.RefreshSettings(db, 0); err != nil {
		t.Fatal(err)
	}

	indexHTML := []byte(`<!doctype html><html><head><!-- hopstat:bootstrap --><title>Looking Glass</title></head></html>`)
	out := injectIndexHTML(indexHTML)
	if !strings.Contains(string(out), `<title>X</title>`) {
		t.Fatalf("expected title replacement even on marshal error")
	}
}
