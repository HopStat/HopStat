package bgp

import (
	"context"
	"strings"
	"testing"
	"time"

	api "github.com/osrg/gobgp/v3/api"
	"github.com/osrg/gobgp/v3/pkg/apiutil"
	"github.com/osrg/gobgp/v3/pkg/packet/bgp"

	"github.com/HopStat/HopStat/internal/config"
	"github.com/HopStat/HopStat/internal/domain"
)

func addRouteWithLen(t *testing.T, ctx context.Context, mgr *SessionManager, addr string, length uint8) {
	t.Helper()
	path, err := apiutil.NewPath(bgp.NewIPAddrPrefix(length, addr), false, []bgp.PathAttributeInterface{
		bgp.NewPathAttributeOrigin(bgp.BGP_ORIGIN_ATTR_TYPE_IGP),
		bgp.NewPathAttributeNextHop("10.0.0.1"),
	}, time.Now())
	if err != nil {
		t.Fatalf("NewPath: %v", err)
	}
	if _, err := mgr.bgpServer.AddPath(ctx, &api.AddPathRequest{TableType: api.TableType_GLOBAL, Path: path}); err != nil {
		t.Fatalf("AddPath: %v", err)
	}
}

func TestLookupRouteUsesNodesOwnLongestPrefix(t *testing.T) {
	mgr, ctx := mapTestManager(t, 9121)
	addRouteWithLen(t, ctx, mgr, "8.8.0.0", 16)
	addRouteWithLen(t, ctx, mgr, "8.8.8.0", 24)
	addRouteWithLen(t, ctx, mgr, "8.0.0.0", 8)

	owner := map[string]string{"8.8.8.0/24": "10.0.0.2", "8.8.0.0/16": "10.0.0.1", "8.0.0.0/8": "10.0.0.1"}
	old := lookupListPathHook
	lookupListPathHook = func(ctx context.Context, req *api.ListPathRequest, fn func(*api.Destination)) error {
		return mgr.bgpServer.ListPath(ctx, req, func(dst *api.Destination) {
			for _, p := range dst.Paths {
				p.NeighborIp = owner[dst.Prefix]
			}
			fn(dst)
		})
	}
	t.Cleanup(func() { lookupListPathHook = old })

	routes, err := mgr.LookupRoute(ctx, 1, "8.8.8.8")
	if err != nil || len(routes) != 1 || routes[0].Prefix != "8.8.0.0/16" {
		t.Fatalf("node 1 routes = %+v, err = %v", routes, err)
	}
	routes, err = mgr.LookupRoute(ctx, 2, "8.8.8.8")
	if err != nil || len(routes) != 1 || routes[0].Prefix != "8.8.8.0/24" {
		t.Fatalf("node 2 routes = %+v, err = %v", routes, err)
	}
	details, err := mgr.LookupPathDetails(ctx, 1, "8.8.8.8", nil)
	if err != nil || len(details) != 1 || details[0].Prefix != "8.8.0.0/16" {
		t.Fatalf("details = %+v, err = %v", details, err)
	}
	if prefixLen("bad") != 0 {
		t.Fatal("invalid prefix length should be 0")
	}
}

func TestDefaultRouteResultKeepsUnconfiguredNeighbors(t *testing.T) {
	mgr, ctx := startTestManager(t, config.BGPConfig{LocalAS: 9121, RouterID: "127.0.0.1"})
	mgr.mu.Lock()
	mgr.neighbors[2] = &neighborEntry{neighbor: &domain.BGPNeighbor{ID: 2, NodeID: 1, DefaultRouteAS: 6453}, neighborIP: "10.0.0.2"}
	mgr.neighbors[1] = &neighborEntry{neighbor: &domain.BGPNeighbor{ID: 1, NodeID: 1}, neighborIP: "10.0.0.1"}
	mgr.nodeNeighbors[1] = map[int64]struct{}{1: {}, 2: {}}
	mgr.mu.Unlock()
	serveRIB(t, "0.0.0.0/0", "0.0.0.0", 0, map[string][]uint32{"10.0.0.1": {174}, "10.0.0.2": {}})

	br, err := mgr.BuildRouteResult(ctx, 1, "1.1.1.1", func(ip string) string { return ip })
	if err != nil || len(br.Routes) != 2 {
		t.Fatalf("result = %+v, err = %v", br, err)
	}
	seen := map[string][]uint32{}
	for _, r := range br.Routes {
		if !r.ViaDefaultRoute {
			t.Fatalf("route not marked default: %+v", r)
		}
		seen[r.NodeName] = r.ASPath
	}
	if got := seen["10.0.0.2"]; len(got) != 2 || got[1] != 6453 {
		t.Fatalf("configured path = %v", got)
	}
	if got := seen["10.0.0.1"]; len(got) != 1 || got[0] != 174 {
		t.Fatalf("unconfigured path = %v", got)
	}
	if defaultEntryForNeighbor([]*domain.BGPRouteEntry{{}}, "10.0.0.1", "") != nil {
		t.Fatal("empty neighbor address must not match")
	}
}

func TestSynthesizedIPv6OnlyNeighborIsNamed(t *testing.T) {
	mgr, ctx := startTestManager(t, config.BGPConfig{LocalAS: 9121, RouterID: "127.0.0.1"})
	mgr.mu.Lock()
	mgr.neighbors[1] = &neighborEntry{neighbor: &domain.BGPNeighbor{ID: 1, NodeID: 1, DefaultRouteAS: 6453}, ipv6NeighborIP: "2001:db8::1"}
	mgr.nodeNeighbors[1] = map[int64]struct{}{1: {}}
	mgr.mu.Unlock()
	br, err := mgr.synthesizeDefaultRoutesForNode(ctx, 1, "2001:db8::9", func(ip string) string { return ip })
	if err != nil || br.Routes[0].NodeName != "2001:db8::1" {
		t.Fatalf("result = %+v, err = %v", br, err)
	}
}

func TestAddNeighborCanonicalizesIPv6(t *testing.T) {
	mgr, _ := startTestManager(t, config.BGPConfig{LocalAS: 65000, RouterID: "127.0.0.1"})
	n := &domain.BGPNeighbor{ID: 5, NodeID: 3, RemoteAS: 174, IPv6PeeringIP: "2001:DB8::1", IPv6NeighborIP: " 2001:0DB8:0:0::5 "}
	if err := mgr.AddNeighbor(n); err != nil {
		t.Fatalf("AddNeighbor: %v", err)
	}
	if id, ok := mgr.neighborIDForAddress("2001:db8::5"); !ok || id != 5 {
		t.Fatalf("canonical lookup = %d %v", id, ok)
	}
	if node, ok := mgr.NodeIDForNeighborIP("2001:DB8::5"); !ok || node != 3 {
		t.Fatalf("node lookup = %d %v", node, ok)
	}
	if err := mgr.AddNeighbor(&domain.BGPNeighbor{ID: 6, NodeID: 4, RemoteAS: 174, IPv6NeighborIP: "bad"}); err == nil {
		t.Fatal("expected failure for an invalid IPv6-only neighbor")
	}
	if mgr.HasNeighbors(4) {
		t.Fatal("failed neighbor must not stay registered")
	}
}

func watchEvent(addr string, state api.PeerState_SessionState) *api.WatchEventResponse {
	return &api.WatchEventResponse{Event: &api.WatchEventResponse_Peer{Peer: &api.WatchEventResponse_PeerEvent{
		Type: api.WatchEventResponse_PeerEvent_STATE,
		Peer: &api.Peer{State: &api.PeerState{NeighborAddress: addr, SessionState: state}},
	}}}
}

func TestDualStackSessionStateIsPerAddress(t *testing.T) {
	mgr := NewSessionManager(config.BGPConfig{})
	entry := &neighborEntry{neighbor: testNeighbor(1, 1, "10.0.0.1"), neighborIP: "10.0.0.1", ipv6NeighborIP: "2001:db8::1"}
	mgr.neighbors[1] = entry
	mgr.nodeNeighbors[1] = map[int64]struct{}{1: {}}
	mgr.states[1] = domain.BGPSessionIdle

	mgr.handleWatchPeerEvent(watchEvent("10.0.0.1", api.PeerState_ESTABLISHED))
	mgr.handleWatchPeerEvent(watchEvent("2001:DB8::1", api.PeerState_ACTIVE))
	if !mgr.HasActiveSession(1) {
		t.Fatalf("IPv6 activity hid the established IPv4 session: %s", mgr.GetStatus(1))
	}
	mgr.handleWatchPeerEvent(watchEvent("2001:db8::1", api.PeerState_ESTABLISHED))
	mgr.handleWatchPeerEvent(watchEvent("2001:db8::1", api.PeerState_IDLE))
	if mgr.GetStatus(1) != domain.BGPSessionEstablished {
		t.Fatalf("status = %s", mgr.GetStatus(1))
	}

	mgr.neighbors[2] = &neighborEntry{neighbor: testNeighbor(2, 1, "10.0.0.2"), neighborIP: "10.0.0.2"}
	mgr.stateSince[1] = time.Now().Add(-time.Hour)
	mgr.logStuckSessions(context.Background(), map[int64]time.Time{})
	found := false
	for _, l := range mgr.GetNeighborLogs(1, 0) {
		if l.Address == "2001:db8::1" && strings.HasPrefix(l.Message, "session not established") {
			found = true
		}
	}
	if !found {
		t.Fatal("expected the stuck IPv6 session to be logged")
	}

	delete(entry.peerStates, "2001:db8::1")
	mgr.logStuckSessions(context.Background(), map[int64]time.Time{})

	mgr.handleWatchPeerEvent(watchEvent("10.0.0.1", api.PeerState_IDLE))
	if mgr.GetStatus(1) != domain.BGPSessionIdle {
		t.Fatalf("status = %s", mgr.GetStatus(1))
	}
}

func TestPrefixCountSkipsCachingPartialResults(t *testing.T) {
	mgr, ctx := startUnwatchedManager(t, config.BGPConfig{LocalAS: 65000, RouterID: "127.0.0.1"})
	mgr.mu.Lock()
	mgr.neighbors[1] = &neighborEntry{neighbor: testNeighbor(1, 1, "10.0.0.1"), neighborIP: "10.0.0.1"}
	mgr.states[1] = domain.BGPSessionEstablished
	mgr.mu.Unlock()
	mgr.GetPrefixesReceived(ctx, 1)
	if _, ok := mgr.cachedPrefixCount(1); ok {
		t.Fatal("partial prefix count was cached")
	}

	if err := mgr.AddNeighbor(testNeighbor(2, 1, "10.0.0.2")); err != nil {
		t.Fatalf("AddNeighbor: %v", err)
	}
	entry, _ := mgr.neighborEntry(2)
	dual := &neighborEntry{neighbor: entry.neighbor, neighborIP: "10.0.0.2", ipv6NeighborIP: "2001:db8::2",
		peerStates: map[string]domain.BGPSessionState{"10.0.0.2": domain.BGPSessionEstablished}}
	if _, complete := mgr.countEntryPrefixes(ctx, dual); !complete {
		t.Fatal("a down sibling session should not invalidate the count")
	}
	mgr.mu.Lock()
	mgr.states[2] = domain.BGPSessionEstablished
	mgr.mu.Unlock()
	mgr.GetPrefixesReceived(ctx, 2)
	if _, ok := mgr.cachedPrefixCount(2); !ok {
		t.Fatal("complete prefix count was not cached")
	}
}
