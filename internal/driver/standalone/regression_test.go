package standalone

import (
	"context"
	"strings"
	"testing"

	"github.com/HopStat/HopStat/internal/domain"
)

func regressionDriver(t *testing.T) *Driver {
	t.Helper()
	d, err := NewDriver(&domain.Node{EnabledCmds: domain.DefaultEnabledCmds()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestPingInterruptedKeepsReplies(t *testing.T) {
	withFakeBin(t, map[string]string{
		"ping": `cat <<'EOF'
PING 8.8.8.8 (8.8.8.8) 56(84) bytes of data.
64 bytes from 8.8.8.8: icmp_seq=1 ttl=118 time=4.00 ms
64 bytes from 8.8.8.8: icmp_seq=2 ttl=118 time=6.00 ms
EOF
exit 1`,
	})
	for _, stream := range []bool{false, true} {
		ctx := context.Background()
		if stream {
			ctx = domain.WithOnLine(ctx, func(string) {})
		}
		res, err := regressionDriver(t).Ping(ctx, "8.8.8.8", 5)
		if err != nil {
			t.Fatal(err)
		}
		if res.PacketsSent != 2 || res.PacketsRecv != 2 || res.PacketLoss != 0 || res.AvgRTT != 5 {
			t.Fatalf("stream=%v ping = %+v", stream, res)
		}
	}
}

func TestTracerouteInterruptedKeepsHops(t *testing.T) {
	withFakeBin(t, map[string]string{
		"traceroute": `cat <<'EOF'
traceroute to 8.8.8.8 (8.8.8.8), 30 hops max, 60 byte packets
 1  192.0.2.1 (192.0.2.1)  0.534 ms  0.521 ms  0.507 ms
 2  198.51.100.1 (198.51.100.1)  1.000 ms
    198.51.100.2 (198.51.100.2)  1.100 ms  1.200 ms
EOF
exit 1`,
	})
	res, err := regressionDriver(t).Traceroute(context.Background(), "8.8.8.8", 30)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Hops) != 2 || res.Hops[1].IP != "198.51.100.1" || len(res.Hops[1].RTT) != 3 {
		t.Fatalf("hops = %+v", res.Hops)
	}
}

func TestBGPRouteBlocksBareIPs(t *testing.T) {
	d := regressionDriver(t)
	for _, target := range []string{"127.0.0.1", "10.0.0.1", "::1", "169.254.169.254"} {
		if _, err := d.BGPRoute(context.Background(), target); err != domain.ErrInvalidTarget {
			t.Errorf("BGPRoute(%s) err = %v, want ErrInvalidTarget", target, err)
		}
	}
}

func TestBGPRouteRealBirdOutput(t *testing.T) {
	withFakeBin(t, map[string]string{
		"birdc": `[ "$*" = "show route for 8.8.8.8 all" ] || exit 1
cat <<'EOF'
BIRD 2.0.12 ready.
Table master4:
8.8.8.0/24           unicast [upstream 2024-01-01] * (100) [AS15169i]
	via 192.0.2.1 on eth0
	Type: BGP univ
	BGP.origin: IGP
	BGP.as_path: 174 15169
	BGP.next_hop: 192.0.2.1
	BGP.local_pref: 100
EOF`,
	})
	res, err := regressionDriver(t).BGPRoute(context.Background(), "8.8.8.8")
	if err != nil || len(res.Routes) != 1 || len(res.Routes[0].ASPath) != 2 {
		t.Fatalf("res = %+v err = %v", res, err)
	}
}

func TestBGPRouteIPv6Commands(t *testing.T) {
	withFakeBin(t, map[string]string{
		"birdc":  "exit 1",
		"birdc6": `echo "Network not in table"`,
		"vtysh": `[ "$2" = "show bgp ipv6 unicast 2001:4860::/32" ] || exit 1
cat <<'EOF'
BGP routing table entry for 2001:4860::/32, version 5
Paths: (1 available, best #1, table default)
  Not advertised to any peer
  15169
    2001:db8::1 from 2001:db8::1 (192.0.2.1)
      Origin IGP, metric 0, localpref 100, valid, external, best (First path received)
EOF`,
	})
	res, err := regressionDriver(t).BGPRoute(context.Background(), "2001:4860::/32")
	if err != nil || len(res.Routes) != 1 || res.Routes[0].NextHop != "2001:db8::1" {
		t.Fatalf("res = %+v err = %v", res, err)
	}
	if !strings.Contains(res.Raw, "2001:4860::/32") {
		t.Fatalf("raw = %q", res.Raw)
	}
}

func TestBGPRouteSkipsNonBGPBirdRoutes(t *testing.T) {
	withFakeBin(t, map[string]string{
		"birdc": `cat <<'EOF'
Table master4:
0.0.0.0/0            unicast [kernel1 2024-01-01] * (10)
	via 192.0.2.254 on eth0
	Type: inherit univ
EOF`,
		"vtysh": `cat <<'EOF'
BGP routing table entry for 8.8.8.0/24, version 5
  15169
    192.0.2.1 from 192.0.2.1 (192.0.2.1)
      Origin IGP, localpref 100, valid, external, best
EOF`,
	})
	res, err := regressionDriver(t).BGPRoute(context.Background(), "8.8.8.8")
	if err != nil || len(res.Routes) != 1 || res.Routes[0].Prefix != "8.8.8.0/24" {
		t.Fatalf("res = %+v err = %v", res, err)
	}
}

func TestDriverHonorsAddressFamily(t *testing.T) {
	d := regressionDriver(t)
	d.node.AddressFamily = domain.FamilyIPv6
	ctx := context.Background()
	if _, err := d.Ping(ctx, "8.8.8.8", 1); err != domain.ErrIPv6Only {
		t.Errorf("ping err = %v", err)
	}
	if _, err := d.Traceroute(ctx, "8.8.8.8", 1); err != domain.ErrIPv6Only {
		t.Errorf("traceroute err = %v", err)
	}
	if _, err := d.BGPRoute(ctx, "8.8.8.0/24"); err != domain.ErrIPv6Only {
		t.Errorf("bgp err = %v", err)
	}
}
