package lgnode

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/HopStat/HopStat/internal/config"
	"github.com/HopStat/HopStat/internal/domain"
)

func TestQueryTimeoutFollowsConfigAndDeadline(t *testing.T) {
	node := &domain.Node{Type: domain.NodeTypeLGNode}
	d, _ := NewDriver(node, &config.Config{Query: config.QueryConfig{DefaultTimeoutSec: 45, TracerouteTimeoutSec: 120}})

	for path, want := range map[string]time.Duration{
		"/agent/v1/ping":       45 * time.Second,
		"/agent/v1/traceroute": 120 * time.Second,
	} {
		ctx, cancel := d.withQueryTimeout(context.Background(), path)
		deadline, ok := ctx.Deadline()
		cancel()
		if left := time.Until(deadline); !ok || left < want || left > want+timeoutGrace {
			t.Errorf("%s: timeout %v, want about %v", path, left, want)
		}
	}

	d, _ = NewDriver(node, nil)
	if d.queryTimeout != defaultQueryTimeout || d.traceTimeout != defaultTraceTimeout {
		t.Fatalf("defaults = %v %v", d.queryTimeout, d.traceTimeout)
	}

	parent, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	ctx, done := d.withQueryTimeout(parent, "/agent/v1/traceroute")
	defer done()
	if ctx != parent {
		t.Fatal("the caller's deadline should be used as is")
	}
}

// The non-stream fallback must not be cut off by the 30s health-check client.
func TestStreamFallbackUsesQueryTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/agent/v1/traceroute/stream" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		json.NewEncoder(w).Encode(domain.TracerouteResult{Raw: "ok"})
	}))
	defer server.Close()

	var seen time.Duration
	old := newHTTPRequest
	t.Cleanup(func() { newHTTPRequest = old })
	newHTTPRequest = func(ctx context.Context, method, url string, body io.Reader) (*http.Request, error) {
		if deadline, ok := ctx.Deadline(); ok {
			seen = time.Until(deadline)
		}
		return old(ctx, method, url, body)
	}

	node := &domain.Node{Type: domain.NodeTypeLGNode, AgentURL: server.URL, AgentToken: "tok", EnabledCmds: domain.DefaultEnabledCmds()}
	d, _ := NewDriver(node, &config.Config{Query: config.QueryConfig{TracerouteTimeoutSec: 90}})
	d.httpClient.Timeout = time.Nanosecond
	ctx := domain.WithOnLine(context.Background(), func(string) {})
	res, err := d.Traceroute(ctx, "8.8.8.8", 30)
	if err != nil || res.Raw != "ok" {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if seen < 90*time.Second {
		t.Fatalf("fallback timeout = %v, want at least 90s", seen)
	}
}

type scriptedDialer struct {
	calls []string
	fail  map[string]bool
	to    string
}

func (s *scriptedDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	s.calls = append(s.calls, addr)
	if s.fail[addr] {
		return nil, errors.New("connection refused")
	}
	var d net.Dialer
	return d.DialContext(ctx, network, s.to)
}

func TestLoopbackRewriteFallsBackToOriginal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(domain.PingResult{PacketsRecv: 1})
	}))
	defer server.Close()
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())

	oldIfaces, oldDialer := interfaceAddrs, agentDialer
	t.Cleanup(func() { interfaceAddrs, agentDialer = oldIfaces, oldDialer })
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("203.0.113.7"), Mask: net.CIDRMask(24, 32)}}, nil
	}
	dialer := &scriptedDialer{fail: map[string]bool{"127.0.0.1:" + port: true}, to: server.Listener.Addr().String()}
	agentDialer = dialer

	node := &domain.Node{Type: domain.NodeTypeLGNode, AgentURL: "http://203.0.113.7:" + port, AgentToken: "tok", EnabledCmds: domain.DefaultEnabledCmds()}
	d, _ := NewDriver(node, nil)
	res, err := d.Ping(context.Background(), "8.8.8.8", 1)
	if err != nil || res.PacketsRecv != 1 {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if len(dialer.calls) != 2 || dialer.calls[0] != "127.0.0.1:"+port || dialer.calls[1] != "203.0.113.7:"+port {
		t.Fatalf("dial calls = %v", dialer.calls)
	}
}

func TestAgentDialContextTriesNextAddress(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	stubAgentNet(t, &stubDialer{}, "2001:db8::1", "203.0.113.10")
	dialer := &scriptedDialer{fail: map[string]bool{"[2001:db8::1]:8080": true}, to: ln.Addr().String()}
	agentDialer = dialer
	conn, err := agentDialContext(context.Background(), "tcp", "agent.example.com:8080")
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if len(dialer.calls) != 2 {
		t.Fatalf("dial calls = %v", dialer.calls)
	}
}
