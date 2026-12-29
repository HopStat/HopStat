package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/HopStat/HopStat/internal/agent"
	"github.com/HopStat/HopStat/internal/audit"
	"github.com/HopStat/HopStat/internal/bgp"
	"github.com/HopStat/HopStat/internal/config"
	"github.com/HopStat/HopStat/internal/geo"
	"github.com/HopStat/HopStat/internal/server"
	"github.com/HopStat/HopStat/internal/sitecache"
	"github.com/HopStat/HopStat/internal/store"
	"github.com/HopStat/HopStat/internal/store/queries"
	"github.com/HopStat/HopStat/internal/store/repo"
	"github.com/HopStat/HopStat/web"
)

var version = "dev"

func adminPasswordForce(configGenerated bool) bool {
	if configGenerated {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("LG_FORCE_ADMIN_PASSWORD"))) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

// exit is swapped by tests so main itself can be driven.
var exit = os.Exit

func main() {
	exit(run(os.Args[1:]))
}

// run executes the command line and returns the process exit code. It returns rather than
// exiting so deferred cleanup, closing the database above all, always happens.
func run(args []string) int {
	flags := flag.NewFlagSet("hopstat", flag.ContinueOnError)
	modeFlag := flags.String("mode", "server", "run mode: server or agent")
	configPath := flags.String("config", "config.yaml", "path to config file")
	installService := flags.Bool("install-service", false, "install hopstat as a systemd service and exit")
	bootstrap := flags.Bool("bootstrap", false, "initialize config, database and admin user in the data volume, then exit")
	versionFlag := flags.Bool("version", false, "print version and exit")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}

	if *versionFlag {
		fmt.Println("hopstat", version)
		return 0
	}

	if *installService {
		if err := newInstaller().install(*configPath, *modeFlag); err != nil {
			fmt.Fprintf(os.Stderr, "install-service failed: %v\n", err)
			return 1
		}
		return 0
	}

	if *bootstrap {
		if err := runBootstrap(*configPath); err != nil {
			fmt.Fprintf(os.Stderr, "bootstrap failed: %v\n", err)
			return 1
		}
		return 0
	}

	configGenerated, err := ensureConfig(*configPath, *modeFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to generate config: %v\n", err)
		return 1
	}

	// An explicit --mode flag overrides config and is validated with it.
	mode := ""
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "mode" {
			mode = *modeFlag
		}
	})

	cfg, err := config.LoadWithMode(*configPath, mode)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to load config: %v\n", err)
		return 1
	}

	slog.Info("starting hopstat", "version", version, "mode", cfg.Server.Mode, "port", cfg.Server.Port)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigch := make(chan os.Signal, 1)
	signal.Notify(sigch, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigch)
	go func() {
		select {
		case <-sigch:
			slog.Info("shutting down...")
			cancel()
		case <-ctx.Done():
		}
	}()

	// Config validation admits only these two modes.
	if cfg.IsAgent() {
		if err := agent.New(cfg).Run(ctx); err != nil {
			slog.Error("agent error", "error", err)
			return 1
		}
		return 0
	}
	if err := runServer(ctx, cfg, configGenerated); err != nil {
		slog.Error("server error", "error", err)
		return 1
	}
	return 0
}

// ensureConfig writes a config with random secrets when none exists yet, and reports
// whether it did.
func ensureConfig(path, mode string) (generated bool, err error) {
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		return false, nil
	}
	fmt.Printf("[hopstat] config not found — generating %s\n", path)
	if err := config.Generate(path, mode); err != nil {
		return false, err
	}
	fmt.Printf("[hopstat] generated %s with random secrets\n", path)
	return true, nil
}

func runServer(ctx context.Context, cfg *config.Config, configGenerated bool) error {
	db, err := store.Open(cfg.Database.Path)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	if err := store.Migrate(db); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}

	q := queries.New(db)
	// Seed before loading the cache, so the seeded values are live on this run.
	if err := server.SeedSettingsFromConfig(q, cfg); err != nil {
		slog.Warn("failed to seed settings from config", "error", err)
	}

	if err := sitecache.Load(db, cfg.Security.CredentialKey, cfg.BGP.LocalAS); err != nil {
		slog.Warn("failed to load site cache", "error", err)
	}

	// LG_ADMIN_PASSWORD env var takes precedence (useful in Docker/CI)
	if pw := os.Getenv("LG_ADMIN_PASSWORD"); pw != "" {
		os.Unsetenv("LG_ADMIN_PASSWORD")
		if applied, err := store.ApplyAdminPassword(db, pw, adminPasswordForce(configGenerated)); err != nil {
			slog.Error("failed to seed admin password", "error", err)
		} else if applied {
			if configGenerated {
				slog.Info("admin password set from LG_ADMIN_PASSWORD (config auto-generated)")
			} else {
				slog.Info("admin password set from LG_ADMIN_PASSWORD env")
			}
			email, err := store.AdminEmail(db)
			if err != nil {
				slog.Error("failed to read admin email", "error", err)
			} else {
				printFirstRunCredentials(email, pw, cfg.Server.Port)
			}
		}
	} else {
		// First-run: generate a random admin password and show it once
		email, pw, generated, err := store.EnsureFirstAdmin(db)
		if err != nil {
			return fmt.Errorf("ensure admin user: %w", err)
		}
		if generated {
			printFirstRunCredentials(email, pw, cfg.Server.Port)
		}
	}

	asnPath, cityPath := geo.ResolvePaths(cfg.GeoIP)
	geoDB := geo.New(asnPath, cityPath)
	defer geoDB.Close()
	if geoDB.Enabled() {
		slog.Info("geoip enabled", "asn_db", asnPath, "city_db", cityPath)
	} else {
		slog.Warn("geoip disabled — add the MaxMind account in Admin settings")
	}

	// Without this the audit log grows for the life of the deployment.
	auditPruner := audit.NewPruner(repo.NewAuditRepo(db))
	auditPruner.SetRetention(auditRetention(q, cfg.Audit.RetentionDays))
	go auditPruner.Run(ctx, audit.PruneInterval())

	// Started unconditionally: credentials can be entered in the admin panel later, and
	// the updater checks for them on every cycle rather than only at startup.
	go newGeoUpdater(cfg.GeoIP, geoDB, q).Run(ctx)

	bgpMgr := bgp.NewSessionManager(cfg.BGP)
	if err := bgpMgr.Start(ctx); err != nil {
		slog.Warn("bgp manager unavailable — neighbors will be stored but sessions will not start", "error", err)
		bgpMgr = nil
	} else {
		defer bgpMgr.Stop()
		if err := bgpMgr.LoadNeighbors(ctx, repo.NewBGPNeighborRepo(db)); err != nil {
			slog.Warn("failed to load bgp neighbors", "error", err)
		}
	}

	return server.New(cfg, db, geoDB, web.Dist(), bgpMgr, version).Run(ctx)
}

// auditRetention reads the retention from Admin settings on every prune, so a change there
// applies without a restart.
func auditRetention(q *queries.Queries, fallback int) func() int {
	return func() int {
		current, err := q.GetSettings()
		if err != nil {
			return fallback
		}
		return audit.RetentionFromSettings(current, fallback)
	}
}

// newGeoUpdater wires the updater to the credentials, interval and download times kept in
// Admin settings.
func newGeoUpdater(cfg config.GeoIPConfig, geoDB *geo.GeoIPDB, q *queries.Queries) *geo.Updater {
	u := geo.NewUpdater(cfg, geoDB)
	u.SetLastDownload(geoLastDownload(q))
	u.SetUpdateInterval(geoUpdateInterval(q))
	u.SetCredentials(geoCredentials(q))
	u.SetOnDownload(saveGeoDownload(q))
	return u
}

func geoLastDownload(q *queries.Queries) func(string) time.Time {
	return func(edition string) time.Time {
		current, err := q.GetSettings()
		if err != nil {
			return time.Time{}
		}
		return geo.LastDownloadFromSettings(current, edition)
	}
}

func geoUpdateInterval(q *queries.Queries) func() time.Duration {
	return func() time.Duration {
		current, err := q.GetSettings()
		if err != nil {
			return 72 * time.Hour
		}
		return geo.ResolveUpdateInterval(current)
	}
}

func geoCredentials(q *queries.Queries) func() (licenseKey, accountID string) {
	return func() (string, string) {
		current, err := q.GetSettings()
		if err != nil {
			return "", ""
		}
		return current[geo.SettingLicenseKey], current[geo.SettingAccountID]
	}
}

func saveGeoDownload(q *queries.Queries) func(string, time.Time) {
	return func(edition string, downloadedAt time.Time) {
		key := geo.SettingASNLastDownload
		if edition == "GeoLite2-City" {
			key = geo.SettingCityLastDownload
		}
		if err := q.SetSetting(key, downloadedAt.Format(time.RFC3339)); err != nil {
			slog.Warn("failed to save geoip download time", "edition", edition, "error", err)
		}
	}
}

// printFirstRunCredentials prints the auto-generated admin credentials prominently.
func printFirstRunCredentials(email, password string, port int) {
	line := strings.Repeat("═", 54)
	fmt.Println()
	fmt.Println("  ╔" + line + "╗")
	fmt.Println("  ║          HOPSTAT — FIRST RUN CREDENTIALS           ║")
	fmt.Println("  ╠" + line + "╣")
	fmt.Printf("  ║  URL      http://localhost:%d/admin                ║\n", port)
	fmt.Printf("  ║  Email    %-40s║\n", email)
	fmt.Printf("  ║  Password %-40s║\n", password)
	fmt.Println("  ╠" + line + "╣")
	fmt.Println("  ║  Change your password in Admin → Settings after login. ║")
	fmt.Println("  ╚" + line + "╝")
	fmt.Println()
}

func runBootstrap(cfgPath string) error {
	configGenerated, err := ensureConfig(cfgPath, "server")
	if err != nil {
		return fmt.Errorf("generate config: %w", err)
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	db, err := store.Open(cfg.Database.Path)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	if err := store.Migrate(db); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}

	var email string
	password := os.Getenv("LG_ADMIN_PASSWORD")
	var passwordSet bool

	if password != "" {
		applied, err := store.ApplyAdminPassword(db, password, adminPasswordForce(configGenerated))
		if err != nil {
			return fmt.Errorf("seed admin password: %w", err)
		}
		if email, err = store.AdminEmail(db); err != nil {
			return fmt.Errorf("read admin email: %w", err)
		}
		if applied {
			passwordSet = true
			if configGenerated {
				fmt.Println("[hopstat] admin password set from LG_ADMIN_PASSWORD (config auto-generated)")
			} else {
				fmt.Println("[hopstat] admin password set from LG_ADMIN_PASSWORD")
			}
		} else {
			fmt.Println("[hopstat] admin password already configured — leaving unchanged")
		}
	} else {
		var generated bool
		var err error
		email, password, generated, err = store.EnsureFirstAdmin(db)
		if err != nil {
			return fmt.Errorf("ensure admin user: %w", err)
		}
		if generated {
			passwordSet = true
			fmt.Println("[hopstat] generated random admin password")
		} else if email != "" {
			fmt.Println("[hopstat] admin password already configured — leaving unchanged")
		} else {
			return fmt.Errorf("no admin user found — run migrations first")
		}
	}

	fmt.Printf("[hopstat] bootstrap complete\n")
	fmt.Printf("  admin email: %s\n", email)
	if passwordSet {
		fmt.Printf("  admin password: %s\n", password)
	}
	return nil
}

// installer installs hopstat as a systemd service. The paths and system calls are fields
// so tests can point them away from the real system.
type installer struct {
	binDest, cfgDest, dataDir, unitFile string

	geteuid        func() int
	executable     func() (string, error)
	absPath        func(string) (string, error)
	generateConfig func(path, mode string) error
	runCommand     func(args []string) error
}

// newInstaller is a variable so a test can run --install-service without touching the system.
var newInstaller = func() *installer {
	return &installer{
		binDest:        "/usr/local/bin/hopstat",
		cfgDest:        "/etc/hopstat/config.yaml",
		dataDir:        "/var/lib/hopstat",
		unitFile:       "/etc/systemd/system/hopstat.service",
		geteuid:        os.Geteuid,
		executable:     os.Executable,
		absPath:        filepath.Abs,
		generateConfig: config.Generate,
		runCommand:     runCommand,
	}
}

func runCommand(args []string) error {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (in *installer) install(cfgPath, mode string) error {
	if in.geteuid() != 0 {
		return fmt.Errorf("--install-service must be run as root (sudo hopstat --install-service)")
	}

	// 1. Copy binary
	self, err := in.executable()
	if err != nil {
		return fmt.Errorf("resolve executable: %w", err)
	}
	self, err = filepath.EvalSymlinks(self)
	if err != nil {
		return fmt.Errorf("eval symlinks: %w", err)
	}
	fmt.Printf("→ installing binary to %s\n", in.binDest)
	if err := copyFile(self, in.binDest, 0755); err != nil {
		return fmt.Errorf("copy binary: %w", err)
	}

	// 2. Generate config if missing
	if err := os.MkdirAll(filepath.Dir(in.cfgDest), 0755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	if _, err := os.Stat(in.cfgDest); os.IsNotExist(err) {
		fmt.Printf("→ generating config at %s\n", in.cfgDest)
		if err := in.generateConfig(in.cfgDest, mode); err != nil {
			return fmt.Errorf("generate config: %w", err)
		}
		// Point database to a persistent data dir
		if err := replaceInFile(in.cfgDest, `path: "./lg.db"`, fmt.Sprintf("path: %q", filepath.Join(in.dataDir, "lg.db"))); err != nil {
			slog.Warn("failed to update database path in config", "err", err)
		}
		if err := os.MkdirAll(in.dataDir, 0755); err != nil {
			return fmt.Errorf("create data dir: %w", err)
		}
	} else {
		fmt.Printf("→ config already exists at %s — skipping generation\n", in.cfgDest)
	}

	// Resolve the effective config path for the unit
	effectiveCfg := in.cfgDest
	if cfgPath != "config.yaml" {
		abs, err := in.absPath(cfgPath)
		if err != nil {
			return fmt.Errorf("resolve config path: %w", err)
		}
		effectiveCfg = abs
	}

	// 3. Write systemd unit
	fmt.Printf("→ writing unit file %s\n", in.unitFile)
	unit := fmt.Sprintf(`[Unit]
Description=HopStat Network Looking Glass
Documentation=https://github.com/HopStat/HopStat
After=network.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s --mode=%s --config=%s
Restart=on-failure
RestartSec=5
StandardOutput=journal
StandardError=journal
SyslogIdentifier=hopstat
AmbientCapabilities=CAP_NET_RAW CAP_NET_ADMIN

[Install]
WantedBy=multi-user.target
`, in.binDest, mode, effectiveCfg)

	// A systemd unit must be readable by systemd itself; it holds paths, no secrets.
	if err := os.WriteFile(in.unitFile, []byte(unit), 0644); err != nil { //nolint:gosec // G306
		return fmt.Errorf("write unit file: %w", err)
	}

	// 4. Enable and start
	for _, args := range [][]string{
		{"systemctl", "daemon-reload"},
		{"systemctl", "enable", "hopstat"},
		{"systemctl", "restart", "hopstat"},
	} {
		fmt.Printf("→ running: %s\n", strings.Join(args, " "))
		if err := in.runCommand(args); err != nil {
			return fmt.Errorf("%s: %w", strings.Join(args, " "), err)
		}
	}

	fmt.Println()
	fmt.Println("✓ hopstat service installed and started")
	fmt.Printf("  config:  %s\n", effectiveCfg)
	fmt.Printf("  logs:    journalctl -u hopstat -f\n")
	fmt.Printf("  status:  systemctl status hopstat\n")
	fmt.Println()
	fmt.Println("  Admin credentials will appear in the service logs on first start:")
	fmt.Println("  journalctl -u hopstat | grep -A 10 'FIRST RUN'")
	return nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}

	_, copyErr := io.Copy(out, in)
	if err := errors.Join(copyErr, out.Close()); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// replaceInFile edits a file the installer just wrote. Both call sites pass a path the
// installer derived itself, never one taken from a request or an untrusted argument.
func replaceInFile(path, old, new string) error {
	data, err := os.ReadFile(path) //nolint:gosec // G703: path is installer-derived
	if err != nil {
		return err
	}
	updated := strings.ReplaceAll(string(data), old, new)
	return os.WriteFile(path, []byte(updated), 0600) //nolint:gosec // G703: path is installer-derived
}
