package bgp

import (
	"context"
	"errors"
	"net"
	"slices"
	"testing"
	"time"

	api "github.com/osrg/gobgp/v3/api"
	"github.com/osrg/gobgp/v3/pkg/server"

	"github.com/HopStat/HopStat/internal/config"
)

func TestDefaultListenAddresses(t *testing.T) {
	old := listenTCP
	t.Cleanup(func() { listenTCP = old })

	listenTCP = func(network, addr string) (net.Listener, error) {
		if network != "tcp6" || addr != "[::]:11790" {
			t.Errorf("probe = %s %s", network, addr)
		}
		return net.Listen("tcp4", "127.0.0.1:0")
	}
	if got := defaultListenAddresses(11790); !slices.Equal(got, []string{"0.0.0.0", "::"}) {
		t.Fatalf("with IPv6 = %v", got)
	}

	listenTCP = func(string, string) (net.Listener, error) { return nil, errors.New("no ipv6") }
	if got := defaultListenAddresses(11790); !slices.Equal(got, []string{"0.0.0.0"}) {
		t.Fatalf("without IPv6 = %v", got)
	}
}

func TestSessionManagerRejectsExports(t *testing.T) {
	mgr, ctx := startTestManager(t, config.BGPConfig{LocalAS: 65000, RouterID: "127.0.0.1"})
	var got api.RouteAction
	err := mgr.bgpServer.ListPolicyAssignment(ctx, &api.ListPolicyAssignmentRequest{
		Name: "global", Direction: api.PolicyDirection_EXPORT,
	}, func(a *api.PolicyAssignment) { got = a.DefaultAction })
	if err != nil {
		t.Fatalf("ListPolicyAssignment: %v", err)
	}
	if got != api.RouteAction_REJECT {
		t.Fatalf("export default = %v, want reject", got)
	}
}

func TestEnsureBGPGlobalStartedPolicyError(t *testing.T) {
	old := setPolicyAssignmentHook
	setPolicyAssignmentHook = func(context.Context, *api.SetPolicyAssignmentRequest) error {
		return errors.New("policy failed")
	}
	t.Cleanup(func() { setPolicyAssignmentHook = old })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	mgr := NewSessionManager(config.BGPConfig{LocalAS: 65000, ListenPort: freeListenPort(t), ListenAddresses: []string{"127.0.0.1"}})
	mgr.bgpServer = server.NewBgpServer()
	go mgr.bgpServer.Serve()
	defer mgr.bgpServer.Stop()
	if err := mgr.ensureBGPGlobalStarted(ctx, 65000, "127.0.0.1"); err == nil {
		t.Fatal("expected policy error")
	}
	if mgr.IsReady() {
		t.Fatal("manager must not be ready without the export policy")
	}
}
