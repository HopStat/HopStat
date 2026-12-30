//go:build smoke

package smoke

import (
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/HopStat/HopStat/internal/store"
)

func expectOK(t *testing.T, c *http.Client, method, path string, body interface{}, into interface{}) {
	t.Helper()
	resp := doJSON(t, c, method, path, body)
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		t.Fatalf("%s %s: status = %d, body = %s", method, path, resp.StatusCode, decodeError(t, resp))
	}
	if into != nil {
		decodeData(t, resp, into)
	}
}

func TestPublicEndpointsRespond(t *testing.T) {
	c := newClient(t)
	for _, path := range []string{"/api/v1/myip", "/api/v1/communities", "/api/v1/quick-queries"} {
		expectOK(t, c, http.MethodGet, path, nil, nil)
	}

	resp := doJSON(t, c, http.MethodGet, "/api/v1/nodes/"+itoa(seedNodeID), nil)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public node status = %d", resp.StatusCode)
	}
	if containsAny(string(raw), agentToken, stubAgentURL) {
		t.Fatalf("public node leaked agent details: %s", raw)
	}
}

func TestStaticAndPWAAssetsAreServed(t *testing.T) {
	c := newClient(t)
	for path, contentType := range map[string]string{
		"/robots.txt":           "text/plain",
		"/sitemap.xml":          "xml",
		"/appearance-boot.js":   "javascript",
		"/manifest.webmanifest": "manifest",
		"/sw.js":                "javascript",
		"/pwa-icon-192.png":     "image/png",
		"/pwa-icon-512.png":     "image/png",
		"/bgp/1.1.1.0/24":       "text/html",
	} {
		resp := doJSON(t, c, http.MethodGet, path, nil)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s status = %d, want 200", path, resp.StatusCode)
		}
		if got := resp.Header.Get("Content-Type"); !strings.Contains(got, contentType) {
			t.Errorf("%s content type = %q, want %q", path, got, contentType)
		}
	}
}

// The CSP allows fonts from 'self' only, so a font the bundler inlined as a data: URL is
// blocked in every browser while all other checks stay green.
func TestStylesheetFontsPassTheCSP(t *testing.T) {
	c := newClient(t)
	get := func(path string) string {
		resp := doJSON(t, c, http.MethodGet, path, nil)
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return string(raw)
	}
	page := get("/")
	sheet := regexp.MustCompile(`/assets/[^"]+\.css`).FindString(page)
	if sheet == "" {
		t.Fatal("the page links no stylesheet")
	}
	if strings.Contains(get(sheet), "data:font") {
		t.Errorf("%s inlines a font the CSP blocks", sheet)
	}
}

func TestAdminReadEndpointsRespond(t *testing.T) {
	c := loggedInClient(t)
	for _, path := range []string{
		"/api/v1/admin/nodes", "/api/v1/admin/audit", "/api/v1/admin/audit/export",
		"/api/v1/admin/account", "/api/v1/admin/community-rules", "/api/v1/admin/bgp-neighbors",
		"/api/v1/admin/bgp/config", "/api/v1/admin/bgp-neighbors/statuses", "/api/v1/admin/settings",
		"/api/v1/admin/quick-queries", "/api/v1/admin/geoip/status", "/api/v1/admin/turnstile",
		"/api/v1/admin/system/status", "/api/v1/admin/system/addresses",
	} {
		expectOK(t, c, http.MethodGet, path, nil, nil)
	}

	var probe struct {
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	expectOK(t, c, http.MethodPost, "/api/v1/admin/nodes/"+itoa(seedNodeID)+"/test", nil, &probe)
	if probe.Status != "ok" {
		t.Errorf("node test = %+v, want ok", probe)
	}
}

func TestSettingsAndAccountValidation(t *testing.T) {
	c := loggedInClient(t)
	expectOK(t, c, http.MethodPut, "/api/v1/admin/settings", map[string]string{"ping_count": "7"}, nil)
	defer expectOK(t, c, http.MethodPut, "/api/v1/admin/settings", map[string]string{"ping_count": "5"}, nil)

	var settings map[string]interface{}
	expectOK(t, c, http.MethodGet, "/api/v1/settings", nil, &settings)
	if settings["ping_count"] != "7" {
		t.Errorf("public ping_count = %v, want 7", settings["ping_count"])
	}

	bad := doJSON(t, c, http.MethodPut, "/api/v1/admin/settings", map[string]string{"query_timeout_sec": "0"})
	_ = bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Errorf("invalid timeout status = %d, want 400", bad.StatusCode)
	}

	wrong := doJSON(t, c, http.MethodPut, "/api/v1/admin/account", map[string]string{
		"email": store.DefaultAdminEmail, "current_password": "not-the-password",
	})
	_ = wrong.Body.Close()
	if wrong.StatusCode != http.StatusBadRequest {
		t.Errorf("wrong current password status = %d, want 400", wrong.StatusCode)
	}
}

func TestCommunityRuleMatchesQueryResult(t *testing.T) {
	c := loggedInClient(t)
	rule := map[string]interface{}{
		"community": "64500:100", "severity": "warning", "message_i18n": "smoke rule",
		"scope": "node", "node_id": seedNodeID, "active": true,
	}
	var created struct {
		ID int64 `json:"id"`
	}
	expectOK(t, c, http.MethodPost, "/api/v1/admin/community-rules", rule, &created)
	path := "/api/v1/admin/community-rules/" + itoa(created.ID)
	defer expectOK(t, c, http.MethodDelete, path, nil, nil)

	id := submitQuery(t, c, "bgp_route", "1.1.1.0/24")
	_, result := readSSEUntilResult(t, c, id)
	if matched, _ := result["matched_rules"].([]interface{}); len(matched) != 1 {
		t.Errorf("matched_rules = %v, want the smoke rule", result["matched_rules"])
	}

	expectOK(t, c, http.MethodPut, path, rule, nil)
	expectOK(t, c, http.MethodPatch, path+"/toggle", nil, nil)
}

func TestQuickQueryRoundTripAndNodeDeletion(t *testing.T) {
	c := loggedInClient(t)
	var node struct {
		ID int64 `json:"id"`
	}
	expectOK(t, c, http.MethodPost, "/api/v1/admin/nodes", map[string]interface{}{
		"name": "QQ-SMOKE", "type": "standalone", "active": true, "lat": 41.0, "lon": 29.0,
	}, &node)
	nodePath := "/api/v1/admin/nodes/" + itoa(node.ID)

	var updated struct {
		Lat *float64 `json:"lat"`
		Lon *float64 `json:"lon"`
	}
	expectOK(t, c, http.MethodPut, nodePath, map[string]interface{}{"lat": nil}, &updated)
	if updated.Lat != nil || updated.Lon == nil {
		t.Errorf("coordinates after clearing lat: lat=%v lon=%v", updated.Lat, updated.Lon)
	}

	item := map[string]interface{}{
		"command": "ping", "name": "Smoke", "target": smokeTarget, "node_id": node.ID, "active": true,
	}
	var created struct {
		ID int64 `json:"id"`
	}
	expectOK(t, c, http.MethodPost, "/api/v1/admin/quick-queries", item, &created)
	path := "/api/v1/admin/quick-queries/" + itoa(created.ID)
	defer expectOK(t, c, http.MethodDelete, path, nil, nil)
	expectOK(t, c, http.MethodPut, path, item, nil)

	expectOK(t, c, http.MethodDelete, nodePath, nil, nil)

	var items []struct {
		ID     int64  `json:"id"`
		NodeID *int64 `json:"node_id"`
	}
	expectOK(t, c, http.MethodGet, "/api/v1/quick-queries", nil, &items)
	found := false
	for _, it := range items {
		if it.ID == created.ID {
			found = true
			if it.NodeID != nil {
				t.Errorf("quick query still points at deleted node %d", *it.NodeID)
			}
		}
	}
	if !found {
		t.Errorf("quick query missing from public list: %v", items)
	}
	expectOK(t, c, http.MethodPatch, path+"/toggle", nil, nil)
}

func TestNodeAddressFamilyIsEnforced(t *testing.T) {
	c := loggedInClient(t)
	var node struct {
		ID            int64  `json:"id"`
		AddressFamily string `json:"address_family"`
	}
	expectOK(t, c, http.MethodPost, "/api/v1/admin/nodes", map[string]interface{}{
		"name": "V6-SMOKE", "type": "lg_node", "active": true,
		"agent_url": stubAgentURL, "agent_token": agentToken, "address_family": "ipv6",
	}, &node)
	defer expectOK(t, c, http.MethodDelete, "/api/v1/admin/nodes/"+itoa(node.ID), nil, nil)
	if node.AddressFamily != "ipv6" {
		t.Fatalf("address_family = %q, want ipv6", node.AddressFamily)
	}

	for _, command := range []string{"ping", "traceroute", "bgp_route"} {
		resp := doJSON(t, c, http.MethodPost, "/api/v1/query", map[string]interface{}{
			"node_id": node.ID, "command": command, "target": smokeTarget,
		})
		body := decodeError(t, resp)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, "IPV6_ONLY") {
			t.Errorf("%s: status = %d, body = %s", command, resp.StatusCode, body)
		}
	}

	var accepted struct {
		QueryID string `json:"query_id"`
	}
	expectOK(t, c, http.MethodPost, "/api/v1/query", map[string]interface{}{
		"node_id": node.ID, "command": "ping", "target": "2001:db8::1",
	}, &accepted)
	if _, result := readSSEUntilResult(t, c, accepted.QueryID); result["status"] != "done" {
		t.Errorf("ipv6 query status = %v, want done", result["status"])
	}
}
