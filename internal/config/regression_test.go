package config

import "testing"

func TestLoadEnvOverrideForKeysAbsentFromFile(t *testing.T) {
	file := writeTempConfig(t, "server:\n  mode: server\n")
	t.Setenv("LG_SECURITY_JWT_SECRET", validJWT)
	t.Setenv("LG_FLOOD_CONTROL_QUERY_RATE_LIMIT_PER_MIN", "42")
	t.Setenv("LG_UPDATE_ENABLED", "true")
	t.Setenv("LG_SERVER_TRUSTED_PROXIES", "10.0.0.0/8,192.168.0.0/16")
	cfg, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Security.JWTSecret != validJWT || cfg.FloodControl.QueryRateLimitPerMin != 42 || !cfg.Update.Enabled {
		t.Fatalf("env overrides ignored: %+v", cfg.FloodControl)
	}
	if len(cfg.Server.TrustedProxies) != 2 {
		t.Fatalf("trusted proxies = %v", cfg.Server.TrustedProxies)
	}
	if cfg.FloodControl.HTTPRateLimitPerMin != 100 {
		t.Fatalf("default http rate limit = %d", cfg.FloodControl.HTTPRateLimitPerMin)
	}
}

func TestLoadWithModeValidatesOverride(t *testing.T) {
	agentFile := writeTempConfig(t, "server:\n  mode: agent\nagent:\n  token: test-token\n")
	if _, err := LoadWithMode(agentFile, "server"); err == nil {
		t.Fatal("server override without a JWT secret was accepted")
	}
	if _, err := LoadWithMode(agentFile, "bogus"); err == nil {
		t.Fatal("unknown mode override was accepted")
	}

	serverFile := writeTempConfig(t, "server:\n  mode: server\nagent:\n  token: test-token\n")
	cfg, err := LoadWithMode(serverFile, "agent")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.IsAgent() {
		t.Fatalf("mode = %q, want agent", cfg.Server.Mode)
	}

	cfg, err = LoadWithMode(agentFile, "")
	if err != nil || !cfg.IsAgent() {
		t.Fatalf("empty override changed the mode: %v", err)
	}
}

func TestLoadAuditRetentionDefault(t *testing.T) {
	t.Setenv("LG_AUDIT_RETENTION_DAYS", "")
	base := "server:\n  mode: agent\nagent:\n  token: test-token\n"
	for extra, want := range map[string]int{"": 90, "audit:\n  retention_days: 0\n": 0} {
		cfg, err := Load(writeTempConfig(t, base+extra))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Audit.RetentionDays != want {
			t.Fatalf("retention = %d, want %d", cfg.Audit.RetentionDays, want)
		}
	}
}
