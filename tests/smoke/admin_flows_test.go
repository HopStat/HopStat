//go:build smoke

package smoke

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/HopStat/HopStat/internal/store"
)

func expectStatus(t *testing.T, c *http.Client, method, path string, body interface{}, want int) {
	t.Helper()
	resp := doJSON(t, c, method, path, body)
	defer resp.Body.Close()
	if resp.StatusCode != want {
		t.Errorf("%s %s: status = %d, want %d, body = %s", method, path, resp.StatusCode, want, decodeError(t, resp))
	}
}

func TestBGPNeighborLifecycle(t *testing.T) {
	c := loggedInClient(t)
	neighbor := map[string]interface{}{
		"node_id": seedNodeID, "remote_as": 64513, "passive_mode": true,
		"peering_ip": "127.0.0.1", "neighbor_ip": "192.0.2.10",
	}
	var created struct {
		ID int64 `json:"id"`
	}
	expectOK(t, c, http.MethodPost, "/api/v1/admin/bgp-neighbors", neighbor, &created)
	path := "/api/v1/admin/bgp-neighbors/" + itoa(created.ID)

	hasSession := func() bool {
		var statuses []struct {
			NeighborID int64 `json:"neighbor_id"`
		}
		expectOK(t, c, http.MethodGet, "/api/v1/admin/bgp-neighbors/statuses", nil, &statuses)
		for _, s := range statuses {
			if s.NeighborID == created.ID {
				return true
			}
		}
		return false
	}
	if !hasSession() {
		t.Error("the new neighbor has no session")
	}

	expectOK(t, c, http.MethodPost, path+"/stop", nil, nil)
	expectOK(t, c, http.MethodPost, path+"/restart", nil, nil)
	expectOK(t, c, http.MethodGet, path+"/logs?limit=10", nil, nil)
	expectOK(t, c, http.MethodGet, "/api/v1/admin/bgp/paths?prefix=192.0.2.0/24", nil, nil)
	expectStatus(t, c, http.MethodGet, "/api/v1/admin/bgp/paths", nil, http.StatusBadRequest)

	neighbor["remote_as"] = 64514
	var updated struct {
		RemoteAS uint32 `json:"remote_as"`
	}
	expectOK(t, c, http.MethodPut, path, neighbor, &updated)
	if updated.RemoteAS != 64514 {
		t.Errorf("remote_as = %d, want 64514", updated.RemoteAS)
	}

	neighbor["neighbor_ip"] = "not-an-ip"
	expectStatus(t, c, http.MethodPut, path, neighbor, http.StatusBadRequest)

	expectOK(t, c, http.MethodDelete, path, nil, nil)
	if hasSession() {
		t.Error("the deleted neighbor still has a session")
	}
}

func TestAccountPasswordChange(t *testing.T) {
	c := loggedInClient(t)
	const next = "smoke-changed-4Rw8nBt6"
	login := func(password string) int {
		resp := doJSON(t, newClient(t), http.MethodPost, "/api/v1/auth/login",
			map[string]string{"email": store.DefaultAdminEmail, "password": password})
		defer resp.Body.Close()
		return resp.StatusCode
	}
	change := func(current, new string) {
		t.Helper()
		expectOK(t, c, http.MethodPut, "/api/v1/admin/account", map[string]string{
			"email": store.DefaultAdminEmail, "current_password": current, "new_password": new,
		}, nil)
	}

	change(adminPassword, next)
	oldStatus, newStatus := login(adminPassword), login(next)
	c = newClient(t)
	expectOK(t, c, http.MethodPost, "/api/v1/auth/login",
		map[string]string{"email": store.DefaultAdminEmail, "password": next}, nil)
	change(next, adminPassword)

	if oldStatus != http.StatusUnauthorized || newStatus != http.StatusOK {
		t.Errorf("after the change the old password got %d and the new one %d", oldStatus, newStatus)
	}
}

func TestTurnstileGuardsQueriesUntilCleared(t *testing.T) {
	c := loggedInClient(t)
	expectOK(t, c, http.MethodPut, "/api/v1/admin/turnstile", map[string]string{
		"site_key": "smoke-site", "secret": "smoke-secret", "hostnames": "example.test",
	}, nil)
	// A request without a token is refused before Cloudflare is contacted.
	resp := doJSON(t, newClient(t), http.MethodPost, "/api/v1/query", map[string]interface{}{
		"node_id": seedNodeID, "command": "ping", "target": smokeTarget,
	})
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	expectOK(t, c, http.MethodPut, "/api/v1/admin/turnstile", map[string]bool{"clear": true}, nil)

	if resp.StatusCode < 400 || resp.StatusCode > 499 {
		t.Errorf("query without a token: status = %d, body = %s", resp.StatusCode, raw)
	}
	submitQuery(t, newClient(t), "ping", smokeTarget)
}

func uploadLogo(t *testing.T, c *http.Client, content []byte) int {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("logo", "logo")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(content)
	_ = form.Close()
	resp, err := c.Post(baseURL+"/api/v1/admin/settings/logo", form.FormDataContentType(), &body)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func TestLogoUploadIsServed(t *testing.T) {
	c := loggedInClient(t)
	icon, err := os.ReadFile("web/dist/pwa-icon-192.png")
	if err != nil {
		t.Fatal(err)
	}
	if status := uploadLogo(t, c, icon); status != http.StatusOK {
		t.Fatalf("upload status = %d", status)
	}
	resp := doJSON(t, c, http.MethodGet, "/logo.png", nil)
	served, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Equal(served, icon) {
		t.Errorf("served logo: status %d, %d bytes, want %d", resp.StatusCode, len(served), len(icon))
	}
	script := `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`
	if status := uploadLogo(t, c, []byte(script)); status != http.StatusBadRequest {
		t.Errorf("svg with a script: status = %d, want 400", status)
	}
}

func TestDefaultNodeAndSingleNodeRead(t *testing.T) {
	c := loggedInClient(t)
	path := "/api/v1/admin/nodes/" + itoa(seedNodeID)
	expectOK(t, c, http.MethodPatch, path+"/default", nil, nil)
	var node struct {
		ID        int64 `json:"id"`
		IsDefault bool  `json:"is_default"`
	}
	expectOK(t, c, http.MethodGet, path, nil, &node)
	if node.ID != seedNodeID || !node.IsDefault {
		t.Errorf("node = %+v, want the seeded node as default", node)
	}
}

func TestStoredQueryResultIsReadable(t *testing.T) {
	c := newClient(t)
	id := submitQuery(t, c, "ping", smokeTarget)
	readSSEUntilResult(t, c, id)
	var result map[string]interface{}
	expectOK(t, c, http.MethodGet, "/api/v1/query/"+id, nil, &result)
	if result["status"] != "done" {
		t.Errorf("stored result = %v", result)
	}
}

func TestGeoIPLookupWithoutDatabases(t *testing.T) {
	c := loggedInClient(t)
	resp := doJSON(t, c, http.MethodGet, "/api/v1/admin/geoip/lookup?ip=192.0.2.1", nil)
	_ = resp.Body.Close()
	if resp.StatusCode >= 500 && resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("lookup status = %d", resp.StatusCode)
	}
	expectStatus(t, c, http.MethodGet, "/api/v1/admin/geoip/lookup?ip=nonsense", nil, http.StatusBadRequest)
}

// The switch must hold: with self-update off, apply never touches the binary.
func TestSelfUpdateIsRefusedWhenDisabled(t *testing.T) {
	c := loggedInClient(t)
	expectOK(t, c, http.MethodPut, "/api/v1/admin/settings", map[string]string{"self_update_enabled": "false"}, nil)
	var status struct {
		Current           string `json:"current"`
		SelfUpdateEnabled bool   `json:"self_update_enabled"`
	}
	expectOK(t, c, http.MethodGet, "/api/v1/admin/update/status", nil, &status)
	if status.SelfUpdateEnabled || status.Current == "" {
		t.Fatalf("update status = %+v", status)
	}
	expectStatus(t, c, http.MethodPost, "/api/v1/admin/update/apply", nil, http.StatusBadRequest)
}

// Runs the binary's other mode for real and lets the server drive it.
func TestRealAgentAnswersTheServer(t *testing.T) {
	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	config := filepath.Join(dir, "agent.yaml")
	if err := os.WriteFile(config, []byte(fmt.Sprintf(
		"server:\n  host: \"127.0.0.1\"\n  mode: \"agent\"\nagent:\n  port: %d\n  token: %q\n", port, agentToken)), 0o600); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	agent := exec.Command(binaryPath, "--config", config)
	agent.Dir, agent.Stdout, agent.Stderr = dir, &log, &log
	if err := agent.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- agent.Wait() }()
	stopped := false
	defer func() {
		if !stopped {
			_ = agent.Process.Kill()
			<-exited
		}
	}()

	agentURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	deadline := time.Now().Add(15 * time.Second)
	for {
		resp, err := http.Get(agentURL + "/agent/v1/health")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("agent without a token answered %d, want 401", resp.StatusCode)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the agent did not start")
		}
		time.Sleep(50 * time.Millisecond)
	}

	c := loggedInClient(t)
	probe := func(name, token string) string {
		t.Helper()
		var node struct {
			ID int64 `json:"id"`
		}
		expectOK(t, c, http.MethodPost, "/api/v1/admin/nodes", map[string]interface{}{
			"name": name, "type": "lg_node", "active": true, "agent_url": agentURL, "agent_token": token,
		}, &node)
		path := "/api/v1/admin/nodes/" + itoa(node.ID)
		defer expectOK(t, c, http.MethodDelete, path, nil, nil)
		var result struct {
			Status string `json:"status"`
		}
		expectOK(t, c, http.MethodPost, path+"/test", nil, &result)
		return result.Status
	}
	if got := probe("REAL-AGENT", agentToken); got != "ok" {
		t.Errorf("node test = %q, want ok", got)
	}
	if got := probe("WRONG-TOKEN", agentToken+"x"); got != "error" {
		t.Errorf("node test with a wrong token = %q, want error", got)
	}

	// SIGTERM is how systemd and docker stop it.
	if err := agent.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-exited:
		stopped = true
		if err != nil {
			t.Errorf("agent exit: %v\n%s", err, log.String())
		}
	case <-time.After(15 * time.Second):
		t.Error("the agent ignored SIGTERM")
	}
}
