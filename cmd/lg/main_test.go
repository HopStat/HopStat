package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/HopStat/HopStat/internal/config"
	"github.com/HopStat/HopStat/internal/geo"
	"github.com/HopStat/HopStat/internal/store"
	"github.com/HopStat/HopStat/internal/store/queries"
)

const testPassword = "cmd-test-7Hq2mWx9"

// workspace gives a test its own directory and ports, so a generated config never touches
// the real data directory or a port that is in use.
func workspace(t *testing.T) (dir string, port int) {
	t.Helper()
	dir = t.TempDir()
	t.Chdir(dir)
	port = freePort(t)
	t.Setenv("LG_SERVER_HOST", "127.0.0.1")
	t.Setenv("LG_SERVER_PORT", fmt.Sprint(port))
	t.Setenv("LG_AGENT_PORT", fmt.Sprint(port))
	t.Setenv("LG_GEOIP_DB_DIR", filepath.Join(dir, "geoip"))
	t.Setenv("LG_BGP_LISTEN_PORT", fmt.Sprint(freePort(t)))
	t.Setenv("LG_ADMIN_PASSWORD", "")
	t.Setenv("LG_FORCE_ADMIN_PASSWORD", "")
	return dir, port
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// occupy holds a port open so that a listener started on it fails.
func occupy(t *testing.T, port int) {
	t.Helper()
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
}

// capture returns what fn writes to stdout and stderr.
func capture(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	done := make(chan string)
	go func() {
		out, _ := io.ReadAll(r)
		done <- string(out)
	}()
	func() {
		defer func() {
			os.Stdout, os.Stderr = stdout, stderr
			w.Close()
		}()
		fn()
	}()
	return <-done
}

func runCaptured(t *testing.T, args ...string) (code int, output string) {
	t.Helper()
	output = capture(t, func() { code = run(args) })
	return code, output
}

func wantRun(t *testing.T, wantCode int, wantOutput string, args ...string) string {
	t.Helper()
	code, out := runCaptured(t, args...)
	if code != wantCode || !strings.Contains(out, wantOutput) {
		t.Fatalf("run(%q) = %d, output %q; want %d containing %q", args, code, out, wantCode, wantOutput)
	}
	return out
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func danglingLink(t *testing.T, path string) {
	t.Helper()
	if err := os.Symlink(filepath.Join(t.TempDir(), "missing", "target"), path); err != nil {
		t.Fatal(err)
	}
}

func openDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func execDB(t *testing.T, path string, statements ...string) {
	t.Helper()
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range statements {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

func migratedDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db := openDB(t, path)
	if err := store.Migrate(db); err != nil {
		t.Fatal(err)
	}
	return db
}

func passwordHash(t *testing.T, path string) string {
	t.Helper()
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var hash string
	if err := db.QueryRow("SELECT password_hash FROM users").Scan(&hash); err != nil {
		t.Fatal(err)
	}
	return hash
}

func waitHTTP(t *testing.T, url string, want int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if resp, err := http.Get(url); err == nil {
			resp.Body.Close()
			if resp.StatusCode == want {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s did not answer %d", url, want)
}

// serveUntilSignal runs a long-lived mode, waits for it to answer, then stops it the way
// systemd and docker do.
func serveUntilSignal(t *testing.T, url string, want int, args ...string) string {
	t.Helper()
	var code int
	out := capture(t, func() {
		done := make(chan int, 1)
		go func() { done <- run(args) }()
		waitHTTP(t, url, want)
		if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		select {
		case code = <-done:
		case <-time.After(20 * time.Second):
			t.Fatal("did not stop after SIGTERM")
		}
	})
	if code != 0 {
		t.Fatalf("exit code %d, output %s", code, out)
	}
	return out
}

func TestMainExitsWithTheRunCode(t *testing.T) {
	args := os.Args
	t.Cleanup(func() { os.Args, exit = args, os.Exit })
	got := -1
	exit = func(code int) { got = code }
	os.Args = []string{"hopstat", "--version"}
	if out := capture(t, main); got != 0 || out != "hopstat dev\n" {
		t.Fatalf("exit %d, output %q", got, out)
	}
}

func TestFlagParsing(t *testing.T) {
	wantRun(t, 0, "run mode: server or agent", "-h")
	wantRun(t, 2, "flag provided but not defined", "--nope")
}

func TestAdminPasswordForce(t *testing.T) {
	for value, want := range map[string]bool{"1": true, " TRUE ": true, "yes": true, "": false, "0": false} {
		t.Setenv("LG_FORCE_ADMIN_PASSWORD", value)
		if got := adminPasswordForce(false); got != want {
			t.Errorf("LG_FORCE_ADMIN_PASSWORD=%q: got %v, want %v", value, got, want)
		}
		if !adminPasswordForce(true) {
			t.Error("a generated config must always force the password")
		}
	}
}

func TestStartupErrors(t *testing.T) {
	t.Run("config cannot be generated", func(t *testing.T) {
		dir, _ := workspace(t)
		path := filepath.Join(dir, "config.yaml")
		danglingLink(t, path)
		wantRun(t, 1, "failed to generate config", "--config", path)
	})
	t.Run("config is invalid", func(t *testing.T) {
		dir, _ := workspace(t)
		path := filepath.Join(dir, "config.yaml")
		writeFile(t, path, "server: [")
		wantRun(t, 1, "failed to load config", "--config", path)
	})
	t.Run("mode is invalid", func(t *testing.T) {
		workspace(t)
		wantRun(t, 1, "invalid server.mode", "--mode", "router")
	})
	t.Run("server port is taken", func(t *testing.T) {
		_, port := workspace(t)
		occupy(t, port)
		if code, _ := runCaptured(t); code != 1 {
			t.Fatalf("exit code %d", code)
		}
	})
	t.Run("agent port is taken", func(t *testing.T) {
		_, port := workspace(t)
		occupy(t, port)
		if code, _ := runCaptured(t, "--mode", "agent"); code != 1 {
			t.Fatalf("exit code %d", code)
		}
	})
}

func TestServerFirstRunServesAndStopsOnSignal(t *testing.T) {
	dir, port := workspace(t)
	health := fmt.Sprintf("http://127.0.0.1:%d/health", port)

	out := serveUntilSignal(t, health, http.StatusOK)
	if !strings.Contains(out, "generated config.yaml") || !strings.Contains(out, "FIRST RUN CREDENTIALS") {
		t.Fatalf("first run output: %s", out)
	}
	hash := passwordHash(t, filepath.Join(dir, "lg.db"))

	// A restart keeps the config and the password, and shows no credentials.
	if out := serveUntilSignal(t, health, http.StatusOK); strings.Contains(out, "FIRST RUN") {
		t.Fatalf("credentials printed again: %s", out)
	}
	if passwordHash(t, filepath.Join(dir, "lg.db")) != hash {
		t.Fatal("a restart changed the admin password")
	}
}

func TestAgentServesAndStopsOnSignal(t *testing.T) {
	_, port := workspace(t)
	// 401 proves the agent router answered and that its token is enforced.
	serveUntilSignal(t, fmt.Sprintf("http://127.0.0.1:%d/agent/v1/health", port), http.StatusUnauthorized, "--mode", "agent")
}

func TestBootstrap(t *testing.T) {
	t.Run("generates a password once", func(t *testing.T) {
		workspace(t)
		out := wantRun(t, 0, "generated random admin password", "--bootstrap")
		if !strings.Contains(out, "admin password: ") {
			t.Fatalf("password not shown: %s", out)
		}
		if out := wantRun(t, 0, "leaving unchanged", "--bootstrap"); strings.Contains(out, "admin password: ") {
			t.Fatalf("password shown again: %s", out)
		}
	})
	t.Run("takes the password from the environment", func(t *testing.T) {
		dir, _ := workspace(t)
		db := filepath.Join(dir, "lg.db")
		t.Setenv("LG_ADMIN_PASSWORD", testPassword)
		wantRun(t, 0, "(config auto-generated)", "--bootstrap")
		hash := passwordHash(t, db)

		wantRun(t, 0, "leaving unchanged", "--bootstrap")
		if passwordHash(t, db) != hash {
			t.Fatal("password changed without LG_FORCE_ADMIN_PASSWORD")
		}
		t.Setenv("LG_FORCE_ADMIN_PASSWORD", "1")
		wantRun(t, 0, "admin password set from LG_ADMIN_PASSWORD\n", "--bootstrap")
		if passwordHash(t, db) == hash {
			t.Fatal("LG_FORCE_ADMIN_PASSWORD did not replace the password")
		}
	})
}

func TestBootstrapErrors(t *testing.T) {
	for _, tc := range []struct {
		name, password, want string
		prepare              func(t *testing.T, dir string)
	}{
		{"config not writable", "", "generate config", func(t *testing.T, dir string) {
			danglingLink(t, filepath.Join(dir, "config.yaml"))
		}},
		{"config invalid", "", "load config", func(t *testing.T, dir string) {
			writeFile(t, filepath.Join(dir, "config.yaml"), "server: [")
		}},
		{"database cannot be opened", "", "open database", func(t *testing.T, dir string) {
			t.Setenv("LG_DATABASE_PATH", filepath.Join(dir, "missing", "lg.db"))
		}},
		{"database cannot be migrated", "", "migrate database", func(t *testing.T, dir string) {
			execDB(t, filepath.Join(dir, "lg.db"), "CREATE TABLE schema_migrations (other TEXT)")
		}},
		{"password too long to hash", strings.Repeat("x", 73), "seed admin password", nil},
		{"admin disappears", testPassword, "read admin email", func(t *testing.T, dir string) {
			migratedDB(t, filepath.Join(dir, "lg.db"))
			execDB(t, filepath.Join(dir, "lg.db"), dropAdminOnUpdate)
		}},
		{"no users table", "", "ensure admin user", func(t *testing.T, dir string) {
			migratedDB(t, filepath.Join(dir, "lg.db"))
			execDB(t, filepath.Join(dir, "lg.db"), "DROP TABLE users")
		}},
		{"no admin user", "", "no admin user found", func(t *testing.T, dir string) {
			migratedDB(t, filepath.Join(dir, "lg.db"))
			execDB(t, filepath.Join(dir, "lg.db"), "DELETE FROM users")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, _ := workspace(t)
			t.Setenv("LG_ADMIN_PASSWORD", tc.password)
			if tc.prepare != nil {
				tc.prepare(t, dir)
			}
			wantRun(t, 1, tc.want, "--bootstrap")
		})
	}
}

// Leaves the account updated but gone by the time its email is read back.
const dropAdminOnUpdate = `CREATE TRIGGER drop_admin AFTER UPDATE ON users BEGIN DELETE FROM users; END`

func serverConfig(t *testing.T) *config.Config {
	t.Helper()
	dir, _ := workspace(t)
	path := filepath.Join(dir, "config.yaml")
	if err := config.Generate(path, "server"); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestRunServerFatalErrors(t *testing.T) {
	t.Run("open", func(t *testing.T) {
		cfg := serverConfig(t)
		cfg.Database.Path = filepath.Join(t.TempDir(), "missing", "lg.db")
		wantServerError(t, cfg, "open database")
	})
	t.Run("migrate", func(t *testing.T) {
		cfg := serverConfig(t)
		execDB(t, cfg.Database.Path, "CREATE TABLE schema_migrations (other TEXT)")
		wantServerError(t, cfg, "migrate database")
	})
	t.Run("admin", func(t *testing.T) {
		cfg := serverConfig(t)
		migratedDB(t, cfg.Database.Path)
		execDB(t, cfg.Database.Path, "DROP TABLE users")
		wantServerError(t, cfg, "ensure admin user")
	})
}

func wantServerError(t *testing.T, cfg *config.Config, want string) {
	t.Helper()
	if err := runServer(t.Context(), cfg, false); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
}

// startAndStop runs the server until it answers and returns its output.
func startAndStop(t *testing.T, cfg *config.Config, generated bool) string {
	t.Helper()
	return capture(t, func() {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- runServer(ctx, cfg, generated) }()
		waitHTTP(t, fmt.Sprintf("http://127.0.0.1:%d/health", cfg.Server.Port), http.StatusOK)
		cancel()
		if err := <-done; err != nil {
			t.Errorf("runServer: %v", err)
		}
	})
}

func TestRunServerSeedsPasswordFromEnvironment(t *testing.T) {
	cfg := serverConfig(t)
	t.Setenv("LG_ADMIN_PASSWORD", testPassword)
	if out := startAndStop(t, cfg, true); !strings.Contains(out, testPassword) {
		t.Fatalf("credentials not shown: %s", out)
	}
	if _, set := os.LookupEnv("LG_ADMIN_PASSWORD"); set {
		t.Fatal("the password stayed in the environment")
	}
	hash := passwordHash(t, cfg.Database.Path)

	t.Setenv("LG_ADMIN_PASSWORD", testPassword)
	if out := startAndStop(t, cfg, false); strings.Contains(out, testPassword) {
		t.Fatalf("an unapplied password was shown: %s", out)
	}
	if passwordHash(t, cfg.Database.Path) != hash {
		t.Fatal("password changed without LG_FORCE_ADMIN_PASSWORD")
	}

	t.Setenv("LG_ADMIN_PASSWORD", testPassword)
	t.Setenv("LG_FORCE_ADMIN_PASSWORD", "yes")
	if out := startAndStop(t, cfg, false); !strings.Contains(out, testPassword) {
		t.Fatalf("forced credentials not shown: %s", out)
	}
}

// Problems with optional parts are logged; the server still comes up.
func TestRunServerDegradesInsteadOfFailing(t *testing.T) {
	t.Run("password cannot be applied", func(t *testing.T) {
		cfg := serverConfig(t)
		t.Setenv("LG_ADMIN_PASSWORD", strings.Repeat("x", 73))
		if out := startAndStop(t, cfg, false); strings.Contains(out, "FIRST RUN") {
			t.Fatalf("credentials shown for a password that was not stored: %s", out)
		}
	})
	t.Run("admin email cannot be read", func(t *testing.T) {
		cfg := serverConfig(t)
		migratedDB(t, cfg.Database.Path)
		execDB(t, cfg.Database.Path, dropAdminOnUpdate)
		t.Setenv("LG_ADMIN_PASSWORD", testPassword)
		if out := startAndStop(t, cfg, false); strings.Contains(out, "FIRST RUN") {
			t.Fatalf("credentials shown without an account: %s", out)
		}
	})
	t.Run("settings and neighbors unreadable", func(t *testing.T) {
		cfg := serverConfig(t)
		migratedDB(t, cfg.Database.Path)
		execDB(t, cfg.Database.Path, "DROP TABLE settings", "DROP TABLE bgp_neighbors")
		startAndStop(t, cfg, false)
	})
	t.Run("bgp port taken", func(t *testing.T) {
		cfg := serverConfig(t)
		cfg.BGP.LocalAS = 64512
		cfg.BGP.RouterID = "192.0.2.1"
		cfg.BGP.ListenAddresses = []string{"127.0.0.1"}
		occupy(t, cfg.BGP.ListenPort)
		startAndStop(t, cfg, false)
	})
}

func TestRunServerLoadsGeoIPDatabases(t *testing.T) {
	src, err := filepath.Abs("../../internal/geo/testdata")
	if err != nil {
		t.Fatal(err)
	}
	cfg := serverConfig(t)
	if err := os.MkdirAll(cfg.GeoIP.DBDir, 0o755); err != nil {
		t.Fatal(err)
	}
	asn, city := geo.ResolvePaths(cfg.GeoIP)
	for name, dst := range map[string]string{"GeoLite2-ASN-Test.mmdb": asn, "GeoLite2-City-Test.mmdb": city} {
		if err := copyFile(filepath.Join(src, name), dst, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	startAndStop(t, cfg, false)
}

func TestSettingsBackedCallbacks(t *testing.T) {
	db := migratedDB(t, filepath.Join(t.TempDir(), "lg.db"))
	q := queries.New(db)
	for key, value := range map[string]string{
		"audit_retention_days": "12",
		geo.SettingLicenseKey:  "license",
		geo.SettingAccountID:   "account",
	} {
		if err := q.SetSetting(key, value); err != nil {
			t.Fatal(err)
		}
	}

	if got := auditRetention(q, 90)(); got != 12 {
		t.Errorf("retention = %d, want the stored 12", got)
	}
	if key, account := geoCredentials(q)(); key != "license" || account != "account" {
		t.Errorf("credentials = %q, %q", key, account)
	}
	settings, err := q.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := geoUpdateInterval(q)(), geo.ResolveUpdateInterval(settings); got != want {
		t.Errorf("interval = %v, want %v", got, want)
	}

	asnAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cityAt := asnAt.Add(time.Hour)
	saveGeoDownload(q)("GeoLite2-ASN", asnAt)
	saveGeoDownload(q)("GeoLite2-City", cityAt)
	if got := geoLastDownload(q)("GeoLite2-ASN"); !got.Equal(asnAt) {
		t.Errorf("asn download = %v, want %v", got, asnAt)
	}
	if got := geoLastDownload(q)("GeoLite2-City"); !got.Equal(cityAt) {
		t.Errorf("city download = %v, want %v", got, cityAt)
	}

	// With the database gone each callback falls back instead of failing.
	db.Close()
	if got := auditRetention(q, 90)(); got != 90 {
		t.Errorf("retention fallback = %d", got)
	}
	if key, account := geoCredentials(q)(); key != "" || account != "" {
		t.Errorf("credentials fallback = %q, %q", key, account)
	}
	if got := geoUpdateInterval(q)(); got != 72*time.Hour {
		t.Errorf("interval fallback = %v", got)
	}
	if got := geoLastDownload(q)("GeoLite2-ASN"); !got.IsZero() {
		t.Errorf("download fallback = %v", got)
	}
	saveGeoDownload(q)("GeoLite2-ASN", asnAt)
}

func testInstaller(t *testing.T) (*installer, *[]string) {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{"bin", "systemd"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	self := filepath.Join(root, "download")
	writeFile(t, self, "binary contents")
	var commands []string
	in := newInstaller()
	in.binDest = filepath.Join(root, "bin", "hopstat")
	in.cfgDest = filepath.Join(root, "etc", "config.yaml")
	in.dataDir = filepath.Join(root, "data")
	in.unitFile = filepath.Join(root, "systemd", "hopstat.service")
	in.geteuid = func() int { return 0 }
	in.executable = func() (string, error) { return self, nil }
	in.runCommand = func(args []string) error {
		commands = append(commands, strings.Join(args, " "))
		return nil
	}
	return in, &commands
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func install(t *testing.T, in *installer, cfgPath string) error {
	t.Helper()
	var err error
	capture(t, func() { err = in.install(cfgPath, "server") })
	return err
}

func TestInstallService(t *testing.T) {
	in, commands := testInstaller(t)
	if err := install(t, in, "config.yaml"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(in.binDest)
	if err != nil || info.Mode().Perm() != 0o755 || readFile(t, in.binDest) != "binary contents" {
		t.Fatalf("installed binary: %v, %v", info, err)
	}
	cfg, err := config.Load(in.cfgDest)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(in.dataDir, "lg.db"); cfg.Database.Path != want {
		t.Errorf("database path = %s, want %s", cfg.Database.Path, want)
	}
	if unit := readFile(t, in.unitFile); !strings.Contains(unit, "ExecStart="+in.binDest+" --mode=server --config="+in.cfgDest+"\n") {
		t.Errorf("unit file: %s", unit)
	}
	if got := strings.Join(*commands, "; "); got != "systemctl daemon-reload; systemctl enable hopstat; systemctl restart hopstat" {
		t.Errorf("commands: %s", got)
	}

	// Reinstalling keeps the config, and an explicit --config is used by absolute path.
	before := readFile(t, in.cfgDest)
	dir := t.TempDir()
	t.Chdir(dir)
	if err := install(t, in, "custom.yaml"); err != nil {
		t.Fatal(err)
	}
	if readFile(t, in.cfgDest) != before {
		t.Error("the existing config was overwritten")
	}
	abs, err := filepath.Abs("custom.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if unit := readFile(t, in.unitFile); !strings.Contains(unit, "--config="+abs+"\n") {
		t.Errorf("unit file: %s", unit)
	}
}

func TestInstallServiceErrors(t *testing.T) {
	blocked := func(t *testing.T) string {
		file := filepath.Join(t.TempDir(), "file")
		writeFile(t, file, "")
		return filepath.Join(file, "child")
	}
	for _, tc := range []struct {
		name, want string
		breakIt    func(t *testing.T, in *installer)
	}{
		{"not root", "must be run as root", func(_ *testing.T, in *installer) { in.geteuid = func() int { return 501 } }},
		{"executable unknown", "resolve executable", func(_ *testing.T, in *installer) {
			in.executable = func() (string, error) { return "", errors.New("unknown") }
		}},
		{"executable missing", "eval symlinks", func(t *testing.T, in *installer) {
			in.executable = func() (string, error) { return filepath.Join(t.TempDir(), "gone"), nil }
		}},
		{"binary not writable", "copy binary", func(t *testing.T, in *installer) { in.binDest = blocked(t) }},
		{"config dir", "create config dir", func(t *testing.T, in *installer) { in.cfgDest = filepath.Join(blocked(t), "config.yaml") }},
		{"config generation", "generate config", func(_ *testing.T, in *installer) {
			in.generateConfig = func(string, string) error { return errors.New("no entropy") }
		}},
		{"data dir", "create data dir", func(t *testing.T, in *installer) { in.dataDir = blocked(t) }},
		{"unit file", "write unit file", func(t *testing.T, in *installer) { in.unitFile = blocked(t) }},
		{"systemctl", "systemctl daemon-reload: failed", func(_ *testing.T, in *installer) {
			in.runCommand = func([]string) error { return errors.New("failed") }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, _ := testInstaller(t)
			tc.breakIt(t, in)
			if err := install(t, in, "config.yaml"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
	t.Run("working directory unknown", func(t *testing.T) {
		in, _ := testInstaller(t)
		in.absPath = func(string) (string, error) { return "", errors.New("getwd") }
		if err := install(t, in, "custom.yaml"); err == nil || !strings.Contains(err.Error(), "resolve config path") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("config left without a database path", func(t *testing.T) {
		in, _ := testInstaller(t)
		in.generateConfig = func(string, string) error { return nil }
		if err := install(t, in, "config.yaml"); err != nil {
			t.Fatalf("a config that cannot be edited is only a warning, got %v", err)
		}
	})
}

func TestInstallServiceFlag(t *testing.T) {
	saved := newInstaller
	t.Cleanup(func() { newInstaller = saved })
	in, _ := testInstaller(t)
	newInstaller = func() *installer { return in }
	wantRun(t, 0, "service installed and started", "--install-service")
	in.geteuid = func() int { return 501 }
	wantRun(t, 1, "must be run as root", "--install-service")
}

func TestRunCommand(t *testing.T) {
	if out := capture(t, func() {
		if err := runCommand([]string{"echo", "hello"}); err != nil {
			t.Error(err)
		}
	}); out != "hello\n" {
		t.Errorf("output %q", out)
	}
	if err := runCommand([]string{"false"}); err == nil {
		t.Error("a failing command must return an error")
	}
}

func TestCopyFileErrors(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "dst")
	if err := copyFile(filepath.Join(dir, "missing"), dst, 0o600); !os.IsNotExist(err) {
		t.Errorf("missing source: %v", err)
	}
	if err := copyFile(dir, dst, 0o600); err == nil {
		t.Error("copying a directory must fail")
	}
	if _, err := os.Stat(dst + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("temporary file left behind: %v", err)
	}
}
