package server

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"strings"

	"github.com/HopStat/HopStat/internal/sitecache"
	"github.com/gin-gonic/gin"
)

var (
	pwaSettings = sitecache.AllSettings
	pwaMarshal  = json.Marshal
)

// pwaIcons are the default home-screen icons shipped in web/frontend/public. Android and
// Chrome refuse to offer installation without a raster icon of at least 144px.
var pwaIcons = []string{"pwa-icon-192.png", "pwa-icon-512.png"}

type manifestIcon struct {
	Src     string `json:"src"`
	Sizes   string `json:"sizes"`
	Type    string `json:"type"`
	Purpose string `json:"purpose,omitempty"`
}

type webManifest struct {
	ID              string         `json:"id"`
	Name            string         `json:"name"`
	ShortName       string         `json:"short_name"`
	Description     string         `json:"description,omitempty"`
	StartURL        string         `json:"start_url"`
	Scope           string         `json:"scope"`
	Display         string         `json:"display"`
	ThemeColor      string         `json:"theme_color"`
	BackgroundColor string         `json:"background_color"`
	Icons           []manifestIcon `json:"icons"`
}

// buildManifest opens the installed app on the query page, named and coloured like the site.
func buildManifest(settings map[string]string) webManifest {
	name := strings.TrimSpace(settings["site_name"])
	if name == "" {
		name = "Looking Glass"
	}
	color := strings.TrimSpace(settings["header_color"])
	if color == "" {
		color = "#1e293b"
	}

	icons := []manifestIcon{
		{Src: "/pwa-icon-192.png", Sizes: "192x192", Type: "image/png", Purpose: "any"},
		{Src: "/pwa-icon-512.png", Sizes: "512x512", Type: "image/png", Purpose: "any"},
		{Src: "/pwa-icon-512.png", Sizes: "512x512", Type: "image/png", Purpose: "maskable"},
	}
	if logo, mime := rasterLogo(settings["logo_path"]); logo != "" {
		icons = append([]manifestIcon{{Src: logo, Sizes: "any", Type: mime, Purpose: "any"}}, icons...)
	}

	return webManifest{
		ID:              "/",
		Name:            name,
		ShortName:       name,
		Description:     strings.TrimSpace(settings["site_description"]),
		StartURL:        "/",
		Scope:           "/",
		Display:         "standalone",
		ThemeColor:      color,
		BackgroundColor: color,
		Icons:           icons,
	}
}

// rasterLogo returns the uploaded logo when a home screen can use it. SVG is left out:
// iOS ignores it as a touch icon and Android cannot mask it.
func rasterLogo(path string) (string, string) {
	path = strings.TrimSpace(path)
	base := strings.ToLower(strings.Split(path, "?")[0])
	switch {
	case strings.HasSuffix(base, ".png"):
		return path, "image/png"
	case strings.HasSuffix(base, ".webp"):
		return path, "image/webp"
	case strings.HasSuffix(base, ".jpg"), strings.HasSuffix(base, ".jpeg"):
		return path, "image/jpeg"
	}
	return "", ""
}

func (s *Server) setupPWARoutes(r *gin.Engine) {
	r.GET("/manifest.webmanifest", func(c *gin.Context) {
		data, err := pwaMarshal(buildManifest(pwaSettings()))
		if err != nil {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.Header("Cache-Control", "no-cache")
		c.Data(http.StatusOK, "application/manifest+json; charset=utf-8", data)
	})

	// no-cache: browsers check a service worker for updates on every visit anyway, and a
	// long-cached one would pin the old script.
	r.GET("/sw.js", func(c *gin.Context) {
		data, err := fs.ReadFile(s.distFS, "sw.js")
		if err != nil {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Cache-Control", "no-cache")
		c.Data(http.StatusOK, "application/javascript; charset=utf-8", data)
	})

	for _, name := range pwaIcons {
		r.GET("/"+name, func(c *gin.Context) {
			data, err := fs.ReadFile(s.distFS, name)
			if err != nil {
				c.Status(http.StatusNotFound)
				return
			}
			c.Header("Cache-Control", "public, max-age=86400")
			c.Data(http.StatusOK, "image/png", data)
		})
	}
}
