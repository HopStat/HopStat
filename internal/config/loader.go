package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/spf13/viper"
)

var randReader = rand.Read

func Load(configPath string) (*Config, error) {
	return LoadWithMode(configPath, "")
}

// LoadWithMode loads the config and, when mode is not empty, overrides server.mode
// before validating, so the checks apply to the mode that will actually run.
func LoadWithMode(configPath, mode string) (*Config, error) {
	v := viper.New()
	v.SetConfigFile(configPath)
	v.SetConfigType("yaml")
	v.SetEnvPrefix("LG")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	setDefaults(v)
	bindEnvKeys(v, reflect.TypeFor[Config](), "")

	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}

	if mode != "" {
		cfg.Server.Mode = mode
	}

	normalizeFloodControl(&cfg)

	if err := validate(&cfg); err != nil {
		return nil, fmt.Errorf("validate config: %w", err)
	}

	return &cfg, nil
}

// Generate creates a new config file at path with random secrets.
// mode is "server" or "agent" — controls which template is written.
func Generate(path, mode string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}

	jwtSecret, err := randomHex(32)
	if err != nil {
		return err
	}
	credKey, err := randomHex(32)
	if err != nil {
		return err
	}
	agentToken, err := randomHex(16)
	if err != nil {
		return err
	}

	var content string
	if mode == "agent" {
		content = fmt.Sprintf(`# HopStat agent configuration (auto-generated)
server:
  host: "0.0.0.0"
  mode: "agent"

agent:
  port: 9090
  token: "%s"

database:
  path: "./lg.db"

query:
  max_concurrent: 50
  default_timeout_sec: 30
  traceroute_timeout_sec: 60

`, agentToken)
	} else {
		content = fmt.Sprintf(`# HopStat configuration (auto-generated)
server:
  host: "0.0.0.0"
  port: 8080
  mode: "server"
  tls_cert: ""
  tls_key: ""
  autocert_domain: ""
  # Set true when HopStat is behind Cloudflare (uses CF-Connecting-IP for visitor IP).
  behind_cloudflare: false
  # Optional extra reverse-proxy CIDRs, e.g. ["10.0.0.0/8"]
  trusted_proxies: []

database:
  path: "./lg.db"

security:
  jwt_secret: "%s"
  credential_key: "%s"

flood_control:
  enabled: true
  http_rate_limit_per_min: 100
  query_rate_limit_per_min: 100
  brute_force_max: 5
  brute_force_ban_min: 15

audit:
  # Seeds the audit log retention in Admin -> Settings on first run. 0 keeps everything.
  retention_days: 90
  async_write: true

query:
  max_concurrent: 50
  # Seeds Admin -> Settings on first run; change them there afterwards, not here.
  default_timeout_sec: 30
  traceroute_timeout_sec: 60

geoip:
  db_dir: "/var/lib/hopstat/geoip"

update:
  # Seeds the self-update switch in Admin -> Settings on first run.
  enabled: true

bgp:
  listen_port: 11790
  router_id: ""
  local_as: 0
  listen_addresses: []
  add_path_receive: true
`, jwtSecret, credKey)
	}

	return os.WriteFile(path, []byte(content), 0600)
}

func setDefaults(v *viper.Viper) {
	v.SetDefault("server.host", "0.0.0.0")
	v.SetDefault("server.port", 8080)
	v.SetDefault("server.mode", "server")
	v.SetDefault("agent.port", 9090)
	v.SetDefault("database.path", "./lg.db")
	// Zero leaves the legacy limit unset, so flood_control falls back to its own default.
	v.SetDefault("security.rate_limit_per_min", 0)
	v.SetDefault("security.brute_force_max", 5)
	v.SetDefault("security.brute_force_ban_min", 15)
	v.SetDefault("flood_control.enabled", true)
	v.SetDefault("audit.retention_days", 90)
	v.SetDefault("audit.async_write", true)
	v.SetDefault("query.max_concurrent", 50)
	v.SetDefault("query.default_timeout_sec", 30)
	v.SetDefault("query.traceroute_timeout_sec", 60)
	v.SetDefault("geoip.db_dir", "/var/lib/hopstat/geoip")
	v.SetDefault("bgp.listen_port", 11790)
	v.SetDefault("bgp.add_path_receive", true)
}

// bindEnvKeys registers every config key with viper. AutomaticEnv alone only applies to
// keys that already appear in the file or have a default.
func bindEnvKeys(v *viper.Viper, t reflect.Type, prefix string) {
	for i := range t.NumField() {
		f := t.Field(i)
		key := prefix + f.Tag.Get("mapstructure")
		if f.Type.Kind() == reflect.Struct {
			bindEnvKeys(v, f.Type, key+".")
			continue
		}
		_ = v.BindEnv(key)
	}
}

// Thresholds for the entropy checks below. The sequential run is long enough that a
// random 32-byte hex secret trips it with negligible probability, and the repeat period
// is short enough to only catch a hand-typed pattern like "abcdabcd...".
const (
	minSequentialRun = 8
	maxRepeatPeriod  = 4
)

// isLowEntropy returns true if the string is obvious enough to guess: it is empty, a
// single repeated character, a run of sequential characters, or a short block repeated to
// fill the whole string.
func isLowEntropy(s string) bool {
	if len(s) == 0 {
		return true
	}
	if isAllSame(s) {
		return true
	}
	if hasSequentialRun(s, minSequentialRun) {
		return true
	}
	for p := 2; p <= maxRepeatPeriod && p < len(s); p++ {
		if isRepetitionOfBlock(s, p) {
			return true
		}
	}
	return false
}

func isAllSame(s string) bool {
	for i := 1; i < len(s); i++ {
		if s[i] != s[0] {
			return false
		}
	}
	return true
}

// hasSequentialRun reports whether s holds a stretch of at least n bytes that step by a
// constant amount, which is what counting up, counting down and "1234567890" filler all
// look like.
func hasSequentialRun(s string, n int) bool {
	for i := 0; i+n <= len(s); i++ {
		for _, step := range []byte{1, 0xff} {
			run := true
			for j := 1; j < n; j++ {
				if s[i+j] != s[i+j-1]+step {
					run = false
					break
				}
			}
			if run {
				return true
			}
		}
	}
	return false
}

// isRepetitionOfBlock reports whether s is its own first p bytes, repeated until it fills
// the string.
func isRepetitionOfBlock(s string, p int) bool {
	if p <= 0 || p >= len(s) {
		return false
	}
	for i := p; i < len(s); i++ {
		if s[i] != s[i%p] {
			return false
		}
	}
	return true
}

// normalizeFloodControl merges legacy security.* limits into flood_control and applies defaults.
func normalizeFloodControl(cfg *Config) {
	if cfg.FloodControl.HTTPRateLimitPerMin == 0 && cfg.Security.RateLimitPerMin > 0 {
		cfg.FloodControl.HTTPRateLimitPerMin = cfg.Security.RateLimitPerMin
	}
	if cfg.FloodControl.BruteForceMax == 0 && cfg.Security.BruteForceMax > 0 {
		cfg.FloodControl.BruteForceMax = cfg.Security.BruteForceMax
	}
	if cfg.FloodControl.BruteForceBanMin == 0 && cfg.Security.BruteForceBanMin > 0 {
		cfg.FloodControl.BruteForceBanMin = cfg.Security.BruteForceBanMin
	}
	if cfg.FloodControl.HTTPRateLimitPerMin == 0 {
		cfg.FloodControl.HTTPRateLimitPerMin = 100
	}
	if cfg.FloodControl.QueryRateLimitPerMin == 0 {
		cfg.FloodControl.QueryRateLimitPerMin = 100
	}
	if cfg.FloodControl.BruteForceMax == 0 {
		cfg.FloodControl.BruteForceMax = 5
	}
	if cfg.FloodControl.BruteForceBanMin == 0 {
		cfg.FloodControl.BruteForceBanMin = 15
	}

	// Keep security in sync for any code still reading legacy fields.
	cfg.Security.RateLimitPerMin = cfg.FloodControl.HTTPRateLimitPerMin
	cfg.Security.BruteForceMax = cfg.FloodControl.BruteForceMax
	cfg.Security.BruteForceBanMin = cfg.FloodControl.BruteForceBanMin
}

func validate(cfg *Config) error {
	if cfg.Server.Mode != "server" && cfg.Server.Mode != "agent" {
		return fmt.Errorf("invalid server.mode: %q (must be \"server\" or \"agent\")", cfg.Server.Mode)
	}
	if cfg.Server.Port < 1 || cfg.Server.Port > 65535 {
		return fmt.Errorf("invalid server.port: %d", cfg.Server.Port)
	}
	if cfg.IsServer() {
		if strings.TrimSpace(cfg.Security.JWTSecret) == "" {
			return fmt.Errorf("security.jwt_secret is required in server mode")
		}
		if len(cfg.Security.JWTSecret) < 32 {
			return fmt.Errorf("security.jwt_secret must be at least 32 characters")
		}
		if isLowEntropy(cfg.Security.JWTSecret) {
			return fmt.Errorf("security.jwt_secret appears to have low entropy; use a randomly generated value (e.g. 'openssl rand -hex 32')")
		}
	}
	if cfg.IsAgent() && strings.TrimSpace(cfg.Agent.Token) == "" {
		return fmt.Errorf("agent.token is required in agent mode")
	}
	if cfg.Security.CredentialKey != "" {
		if len(cfg.Security.CredentialKey) != 64 {
			return fmt.Errorf("security.credential_key must be 64 hex characters (32 bytes)")
		}
		isHexDigit := func(c rune) bool {
			return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		}
		for _, c := range cfg.Security.CredentialKey {
			if !isHexDigit(c) {
				return fmt.Errorf("security.credential_key must be valid hex characters only")
			}
		}
	}
	if cfg.FloodControl.Enabled {
		if cfg.FloodControl.HTTPRateLimitPerMin < 0 {
			return fmt.Errorf("flood_control.http_rate_limit_per_min must be >= 0")
		}
		if cfg.FloodControl.QueryRateLimitPerMin < 0 {
			return fmt.Errorf("flood_control.query_rate_limit_per_min must be >= 0")
		}
		if cfg.FloodControl.BruteForceMax < 0 {
			return fmt.Errorf("flood_control.brute_force_max must be >= 0")
		}
		if cfg.FloodControl.BruteForceBanMin < 0 {
			return fmt.Errorf("flood_control.brute_force_ban_min must be >= 0")
		}
	}
	return nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := randReader(b); err != nil {
		return "", fmt.Errorf("generate random bytes: %w", err)
	}
	return hex.EncodeToString(b), nil
}
