package agent

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os/exec"
	"strings"

	"github.com/HopStat/HopStat/internal/domain"
	"github.com/HopStat/HopStat/internal/parser"
	"github.com/HopStat/HopStat/internal/probe"
	"github.com/HopStat/HopStat/internal/target"
)

// isBlockedIP defers to target.IsBlockedIP so the repository has a single IP
// blocklist. The two copies had already drifted: the agent's copy was missing
// the limited-broadcast case, which is how 255.255.255.255 reached runPing's
// exec. Both gate the same commands, so they must agree on every address.
func isBlockedIP(ip net.IP) bool {
	return target.IsBlockedIP(ip)
}

func isValidTarget(t string) bool {
	_, err := resolveTarget(context.Background(), t)
	return err == nil
}

// resolveTarget validates a ping or traceroute target and returns the address that
// was checked, so the command cannot re-resolve the name to a blocked one.
func resolveTarget(ctx context.Context, t string) (string, error) {
	if strings.ContainsAny(t, ";|&`$(){}[]!><\n\r") || len(t) > 253 {
		return "", fmt.Errorf("invalid target: %s", t)
	}
	if ip := net.ParseIP(t); ip != nil && isBlockedIP(ip) {
		return "", fmt.Errorf("invalid target: %s", t)
	}
	resolved, err := target.ResolveHost(ctx, t)
	if err != nil {
		return "", fmt.Errorf("invalid target: %s", t)
	}
	return resolved, nil
}

// lineWriter collects command output and forwards each complete line.
type lineWriter struct {
	buf     bytes.Buffer
	pending []byte
	onLine  func(string)
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf.Write(p)
	w.pending = append(w.pending, p...)
	for {
		i := bytes.IndexByte(w.pending, '\n')
		if i < 0 {
			return len(p), nil
		}
		w.onLine(strings.TrimSuffix(string(w.pending[:i]), "\r"))
		w.pending = w.pending[i+1:]
	}
}

func (w *lineWriter) flush() {
	if len(w.pending) > 0 {
		w.onLine(string(w.pending))
		w.pending = nil
	}
}

// runCommand runs a command, streaming its output when ctx carries a line callback.
func runCommand(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	onLine := domain.GetOnLine(ctx)
	if onLine == nil {
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	w := &lineWriter{onLine: onLine}
	cmd.Stdout = w
	cmd.Stderr = w
	err := cmd.Run()
	w.flush()
	return w.buf.String(), err
}

func runPing(ctx context.Context, t string, count int) (*domain.PingResult, error) {
	resolved, err := resolveTarget(ctx, t)
	if err != nil {
		return nil, err
	}
	raw, err := runCommand(ctx, "ping", probe.PingArgs(count, resolved)...)
	p := &parser.GenericParser{}
	if err != nil {
		if raw == "" {
			return &domain.PingResult{Raw: raw, PacketsSent: count, PacketLoss: 100}, err
		}
		result, _ := p.ParsePing(raw)
		if result.PacketsSent == 0 {
			result.PacketsSent = count
		}
		if result.PacketsRecv == 0 && result.PacketLoss == 0 {
			result.PacketLoss = 100
		}
		return result, nil
	}
	return p.ParsePing(raw)
}

func runTraceroute(ctx context.Context, t string, maxHops int) (*domain.TracerouteResult, error) {
	resolved, err := resolveTarget(ctx, t)
	if err != nil {
		return nil, err
	}
	raw, err := probe.Traceroute(ctx, maxHops, resolved, runCommand)
	if err != nil && raw == "" {
		return &domain.TracerouteResult{Raw: raw}, err
	}
	p := &parser.GenericParser{}
	return p.ParseTraceroute(raw)
}

func runBGPRoute(ctx context.Context, prefix string) (*domain.BGPResult, error) {
	resolved, err := target.NormalizeBGPLookup(ctx, prefix)
	if err != nil {
		return nil, err
	}
	prefix = resolved
	ipv6 := strings.Contains(prefix, ":")

	// Try birdc first. BIRD 1.x serves IPv6 from a separate daemon.
	bird := "birdc"
	if ipv6 {
		if _, err := exec.LookPath("birdc6"); err == nil {
			bird = "birdc6"
		}
	}
	raw, err := runCommand(ctx, bird, "show", "route", "for", prefix, "all")
	if err == nil && strings.TrimSpace(raw) != "" {
		if result := parser.ParseBirdBGPOnly(raw); len(result.Routes) > 0 {
			return result, nil
		}
	}

	// Try vtysh
	command := "show ip bgp " + prefix
	if ipv6 {
		command = "show bgp ipv6 unicast " + prefix
	}
	raw, err = runCommand(ctx, "vtysh", "-c", command)
	if err == nil && strings.TrimSpace(raw) != "" {
		p := parser.GetParser("cisco")
		return p.ParseBGPRoute(raw)
	}

	return &domain.BGPResult{
		Raw:    fmt.Sprintf("no BGP data for %s", prefix),
		Routes: nil,
	}, nil
}
