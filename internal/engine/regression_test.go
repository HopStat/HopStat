package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/HopStat/HopStat/internal/domain"
	"github.com/HopStat/HopStat/internal/geo"
)

func TestExecuteKeepsStreamedOutputWhenInterrupted(t *testing.T) {
	for cmd, line := range map[domain.CommandType]string{
		domain.CmdPing:       "64 bytes from 8.8.8.8: icmp_seq=1 ttl=117 time=1.5 ms",
		domain.CmdTraceroute: " 1  10.0.0.1 (10.0.0.1)  1.000 ms",
	} {
		t.Run(string(cmd), func(t *testing.T) {
			agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "event: output\ndata: {\"line\":%q}\n\n", line)
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}))
			defer agent.Close()
			repo := &idNodeRepo{nodes: map[int64]*domain.Node{1: lgNode(1, agent.URL)}}
			e := New(&QueryConfig{MaxConcurrent: 1, DefaultTimeoutSec: 5, TracerouteTimeoutSec: 5}, repo, nil, nil, nil, nil, 0)

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			result, _ := e.Execute(ctx, &domain.Query{
				ID: "q", NodeID: 1, Command: cmd, Target: "8.8.8.8",
				Options: domain.QueryOptions{PingCount: 1, MaxHops: 5},
			}, ExecuteOption{OnLine: func(string) { cancel() }})
			if result.Status != domain.StatusDone || result.Parsed == nil {
				t.Fatalf("status = %s, parsed = %v", result.Status, result.Parsed)
			}
			switch parsed := result.Parsed.(type) {
			case *domain.PingResult:
				if parsed.PacketsRecv != 1 {
					t.Fatalf("ping = %+v", parsed)
				}
			case *domain.TracerouteResult:
				if len(parsed.Hops) != 1 {
					t.Fatalf("traceroute = %+v", parsed)
				}
			}
		})
	}
}

func TestExecuteBGPWithoutRoutesUsesTargetAS(t *testing.T) {
	restore := geo.SetTXTLookup(func(_ context.Context, name string) ([]string, error) {
		if name == "AS15169.asn.cymru.com" {
			return []string{"15169 | US | arin | 2000-03-30 | GOOGLE, US"}, nil
		}
		return []string{"15169 | 8.8.8.0/24 | US | arin | 2023-12-28"}, nil
	})
	t.Cleanup(restore)

	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(domain.BGPResult{Raw: "no BGP data for 8.8.8.8"})
	}))
	defer agent.Close()
	repo := &idNodeRepo{nodes: map[int64]*domain.Node{1: lgNode(1, agent.URL)}}
	e := New(&QueryConfig{MaxConcurrent: 1, DefaultTimeoutSec: 5}, repo, nil, geo.New("", ""), nil, nil, 0)

	result, _ := e.Execute(context.Background(), &domain.Query{ID: "q", NodeID: 1, Command: domain.CmdBGPRoute, Target: "8.8.8.8"})
	if len(result.ASPath) != 1 || result.ASPath[0] != 15169 {
		t.Fatalf("as path = %v", result.ASPath)
	}
}

func TestLookupPathASUnknown(t *testing.T) {
	setLookupASForPath(func(*geo.GeoIPDB, context.Context, uint32) (*domain.ASInfo, error) {
		return &domain.ASInfo{ASN: 64500}, nil
	})
	t.Cleanup(resetLookupASForPath)
	e := New(&QueryConfig{MaxConcurrent: 1}, &mockNodeRepo{}, nil, geo.New("", ""), nil, nil, 0)
	if got := e.lookupPathAS(context.Background(), 64500); got != (domain.ASInfo{ASN: 64500}) {
		t.Fatalf("got %+v", got)
	}
}

func TestExecuteHonorsAddressFamily(t *testing.T) {
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(domain.PingResult{PacketsSent: 1, PacketsRecv: 1})
	}))
	defer agent.Close()
	node := lgNode(1, agent.URL)
	node.AddressFamily = domain.FamilyIPv6
	other := lgNode(2, agent.URL)
	other.AddressFamily = domain.FamilyIPv4
	repo := &activeNodeRepo{idNodeRepo: &idNodeRepo{nodes: map[int64]*domain.Node{1: node}}, active: []*domain.Node{node, other}}
	e := New(&QueryConfig{MaxConcurrent: 1, DefaultTimeoutSec: 5}, repo, nil, nil, nil, nil, 0)

	result, err := e.Execute(context.Background(), &domain.Query{ID: "q", NodeID: 1, Command: domain.CmdPing, Target: "8.8.8.8"})
	if err != domain.ErrIPv6Only || result.ErrorCode != "IPV6_ONLY" || result.ErrorMsg != domain.ErrIPv6Only.Error() {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	result, err = e.Execute(context.Background(), &domain.Query{ID: "q", NodeID: 1, Command: domain.CmdPing, Target: "2001:4860::1", Options: domain.QueryOptions{PingCount: 1}})
	if err != nil || result.Status != domain.StatusDone {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if paths := e.buildNodeASPathMap(context.Background(), "2001:4860::1"); paths != nil {
		t.Fatalf("map includes an incompatible node: %+v", paths)
	}
	for err, code := range map[error]string{domain.ErrIPv4Only: "IPV4_ONLY", domain.ErrNoIPv4Record: "NO_IPV4_RECORD", domain.ErrNoIPv6Record: "NO_IPV6_RECORD"} {
		if got := ClassifyError(err); got != code {
			t.Errorf("ClassifyError(%v) = %s", err, got)
		}
	}
}
