package handler

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/HopStat/HopStat/internal/domain"
)

func TestSettingInt(t *testing.T) {
	settings := map[string]string{"ping_count": "7", "bad": "nope"}
	if got := settingInt(settings, "ping_count", 5, 1, 20); got != 7 {
		t.Errorf("got %d", got)
	}
	if got := settingInt(settings, "missing", 5, 1, 20); got != 5 {
		t.Errorf("got %d", got)
	}
	if got := settingInt(settings, "bad", 5, 1, 20); got != 5 {
		t.Errorf("got %d", got)
	}
	if got := settingInt(map[string]string{"x": "99"}, "x", 5, 1, 20); got != 20 {
		t.Errorf("got %d, want clamped max", got)
	}
}

func TestFormatInt64Ptr(t *testing.T) {
	if formatInt64Ptr(nil) != "" {
		t.Error("expected empty for nil")
	}
	v := int64(42)
	if formatInt64Ptr(&v) != "42" {
		t.Errorf("got %q", formatInt64Ptr(&v))
	}
}

func TestFriendlyConnError(t *testing.T) {
	if msg := friendlyConnError(errors.New("connection refused")); msg == "" || msg == "internal error" {
		t.Errorf("got %q", msg)
	}
	if msg := friendlyConnError(errors.New("health check failed: 401")); msg != "invalid agent token" {
		t.Errorf("got %q", msg)
	}
}

func TestDistinctPublicIPs(t *testing.T) {
	ips := distinctPublicIPs([]string{"  1.2.3.4 ms", "1.2.3.4 ms", "  127.0.0.1 ms"})
	if len(ips) != 1 || ips[0] != "1.2.3.4" {
		t.Fatalf("got %v", ips)
	}
}

func TestEnrichLineWithASAndSuffix(t *testing.T) {
	geo := stubGeo{byIP: map[string]*domain.ASInfo{
		"8.8.8.8": {ASN: 15169, OrgName: "Google"},
	}}
	line := enrichLineWithAS(context.Background(), geo, " 1  dns.google (8.8.8.8)  1 ms")
	if !strings.Contains(line, "[AS15169") {
		t.Fatalf("got %q", line)
	}
	if suffix := asSuffixForIP(context.Background(), geo, "127.0.0.1"); suffix != "" {
		t.Fatalf("private ip suffix = %q", suffix)
	}
}

func TestSplitTracerouteProbesEmpty(t *testing.T) {
	if splitTracerouteProbes("") != nil {
		t.Fatal("expected nil for empty body")
	}
	if probes := splitTracerouteProbes("no-ip-here 1 ms"); len(probes) != 1 {
		t.Fatalf("got %v", probes)
	}
}

func TestFormatTracerouteLineEmptyAndNoMatch(t *testing.T) {
	if got := formatTracerouteLine(context.Background(), stubGeo{}, ""); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := formatTracerouteLine(context.Background(), stubGeo{}, "not a hop line"); got == "" {
		t.Fatal("expected passthrough")
	}
}

func TestAdminDiagError(t *testing.T) {
	if adminDiagError(nil) != "" {
		t.Error("expected empty for nil")
	}
	if adminDiagError(errors.New("boom")) != "boom" {
		t.Error("expected message passthrough")
	}
}
