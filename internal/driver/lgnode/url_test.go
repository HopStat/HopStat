package lgnode

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/HopStat/HopStat/internal/domain"
)

func TestPrefersLoopback(t *testing.T) {
	old := interfaceAddrs
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("192.168.50.1"), Mask: net.CIDRMask(32, 32)}}, nil
	}
	t.Cleanup(func() { interfaceAddrs = old })

	plain := context.WithValue(context.Background(), plainHTTPKey{}, true)
	tests := []struct {
		ctx  context.Context
		ip   string
		want bool
	}{
		{plain, "192.168.50.1", true},
		{context.Background(), "192.168.50.1", false},
		{plain, "127.0.0.1", false},
		{plain, "::1", false},
		{plain, "203.0.113.9", false},
	}
	for _, tt := range tests {
		if got := prefersLoopback(tt.ctx, net.ParseIP(tt.ip)); got != tt.want {
			t.Errorf("prefersLoopback(%s) = %v, want %v", tt.ip, got, tt.want)
		}
	}
}

func TestLoopbackDialKeepsOriginalHost(t *testing.T) {
	var host string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host = r.Host
		json.NewEncoder(w).Encode(domain.PingResult{PacketsRecv: 1})
	}))
	defer server.Close()
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())

	oldIfaces, oldDialer := interfaceAddrs, agentDialer
	t.Cleanup(func() { interfaceAddrs, agentDialer = oldIfaces, oldDialer })
	interfaceAddrs = func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("203.0.113.8"), Mask: net.CIDRMask(24, 32)}}, nil
	}
	dialer := &scriptedDialer{to: server.Listener.Addr().String()}
	agentDialer = dialer

	node := &domain.Node{Type: domain.NodeTypeLGNode, AgentURL: "http://203.0.113.8:" + port, AgentToken: "tok", EnabledCmds: domain.DefaultEnabledCmds()}
	for range 2 {
		d, _ := NewDriver(node, nil)
		if d.httpClient.Transport != sharedAgentTransport || d.streamClient.Transport != sharedAgentTransport {
			t.Fatal("driver does not use the shared transport")
		}
		if err := d.TestConnection(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if host != "203.0.113.8:"+port {
		t.Fatalf("host = %q", host)
	}
	if len(dialer.calls) != 1 || dialer.calls[0] != "127.0.0.1:"+port {
		t.Fatalf("dial calls = %v", dialer.calls)
	}
}

func TestAgentRoundTripperPassesHTTPS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	tr := agentTransport()
	tr.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	defer tr.CloseIdleConnections()
	req, _ := http.NewRequest("GET", server.URL, nil)
	resp, err := agentRoundTripper{tr}.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}
