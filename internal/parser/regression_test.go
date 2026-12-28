package parser

import (
	"reflect"
	"testing"

	"github.com/HopStat/HopStat/internal/domain"
)

func assertRoutes(t *testing.T, got []domain.BGPRoute, want []domain.BGPRoute) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d routes, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("route %d:\n got %+v\nwant %+v", i, got[i], want[i])
		}
	}
}

func TestBird2ShowRouteAll(t *testing.T) {
	raw := `BIRD 2.0.12 ready.
Table master4:
8.8.8.0/24           unicast [upstream 2024-01-01] * (100) [AS15169i]
	via 192.0.2.1 on eth0
	Type: BGP univ
	BGP.origin: IGP
	BGP.as_path: 174 15169
	BGP.next_hop: 192.0.2.1
	BGP.med: 10
	BGP.local_pref: 100
	BGP.community: (174,21000) (65000,100)
	BGP.large_community: (65000, 1, 2)
	BGP.aggregator: 192.0.2.9 AS174
                     unicast [peer 2024-01-01 from 198.51.100.1] (100) [AS15169i]
	via 198.51.100.1 on eth1
	via 198.51.100.2 on eth2
	Type: BGP univ
	BGP.origin: IGP
	BGP.as_path: 3356 {15169}
	BGP.next_hop: 198.51.100.1
	BGP.local_pref: 90
`
	got, _ := (&BirdParser{}).ParseBGPRoute(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "8.8.8.0/24", NextHop: "192.0.2.1", ASPath: []uint32{174, 15169}, LocalPref: 100, MED: 10,
			Origin: "IGP", Communities: []string{"174:21000", "65000:100", "65000:1:2"}, Protocol: "BGP", Best: true},
		{Prefix: "8.8.8.0/24", NextHop: "198.51.100.1", ASPath: []uint32{3356, 15169}, LocalPref: 90,
			Origin: "IGP", Protocol: "BGP"},
	})
}

func TestBird1ShowRouteAll(t *testing.T) {
	raw := `BIRD 1.6.8 ready.
8.8.8.0/24         via 192.0.2.1 on eth0 [upstream 2024-01-01] * (100) [AS15169i]
	Type: BGP unicast univ
	BGP.origin: IGP
	BGP.as_path: 174 15169
	BGP.next_hop: 192.0.2.1
	BGP.med: 5
	BGP.local_pref: 100
	BGP.community: (174,21000)
	BGP.large_community: (65000, 1, 2) (65001, 3, 4)
                   via 198.51.100.1 on eth1 [peer 2024-01-01 from 198.51.100.1] (100) [AS15169e]
	Type: BGP unicast univ
	BGP.origin: EGP
	BGP.as_path: 3356 15169
	BGP.next_hop: 198.51.100.1
	BGP.local_pref: 80
`
	got, _ := (&BirdParser{}).ParseBGPRoute(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "8.8.8.0/24", NextHop: "192.0.2.1", ASPath: []uint32{174, 15169}, LocalPref: 100, MED: 5,
			Origin: "IGP", Communities: []string{"174:21000", "65000:1:2", "65001:3:4"}, Protocol: "BGP", Best: true},
		{Prefix: "8.8.8.0/24", NextHop: "198.51.100.1", ASPath: []uint32{3356, 15169}, LocalPref: 80,
			Origin: "EGP", Protocol: "BGP"},
	})
}

func TestBirdSummaryOutput(t *testing.T) {
	raw := `BIRD 1.6.8 ready.
2001:4860::/32
                   via 2001:db8::1 on eth0 [up 10:00:00] * (100) [AS15169i]
192.0.2.0/24       dev eth0 [direct1 10:00:00] * (240)
198.51.100.0/24    blackhole [static1 10:00:00] * (200) [i]
203.0.113.0/24     via 192.0.2.1 on eth0 [local 10:00:00] (100) [AS65000l]`
	got, _ := (&BirdParser{}).ParseBGPRoute(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "2001:4860::/32", NextHop: "2001:db8::1", ASPath: []uint32{15169}, Origin: "IGP", Best: true},
		{Prefix: "192.0.2.0/24", Best: true},
		{Prefix: "198.51.100.0/24", Origin: "IGP", Best: true},
		{Prefix: "203.0.113.0/24", NextHop: "192.0.2.1", ASPath: []uint32{65000}},
	})
}

func TestBird2SummaryAndAliases(t *testing.T) {
	raw := `BIRD 3.0.0 ready.
Table master6:
2001:4860::/32       unicast [up 2024-01-01] * (100) [AS15169i]
	via 2001:db8::1 on eth0
	bgp_origin: IGP
	bgp_path: 174 15169
	bgp_next_hop: 2001:db8::1 fe80::1
	bgp_local_pref: 100
	bgp_med: 3
	bgp_community: (1,2)
	bgp_large_community: (3, 4, 5)
192.0.2.0/24         unicast [direct1 2024-01-01] * (240)
	dev eth0
`
	got, _ := (&BirdParser{}).ParseBGPRoute(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "2001:4860::/32", NextHop: "2001:db8::1", ASPath: []uint32{174, 15169}, LocalPref: 100, MED: 3,
			Origin: "IGP", Communities: []string{"1:2", "3:4:5"}, Best: true},
		{Prefix: "192.0.2.0/24", Best: true},
	})
}

func TestBirdLegacyVerboseFlags(t *testing.T) {
	r := parseBirdVerboseRoute("8.8.8.0/24 via 192.0.2.1 * [AS15169i]", "8.8.8.0/24", false)
	if r == nil || !r.Best || r.Origin != "IGP" || !reflect.DeepEqual(r.ASPath, []uint32{15169}) {
		t.Fatalf("route = %+v", r)
	}
	if r := parseBirdNativeRoute("8.8.8.0/24 via 192.0.2.1 [up", []string{"via", "192.0.2.1", "[up"}, "8.8.8.0/24"); r != nil {
		t.Fatalf("route = %+v", r)
	}
	if r, _ := parseBirdRouteLine("8.8.8.0/24 unicast", ""); r != nil {
		t.Fatalf("route = %+v", r)
	}
}

func TestFRRDetailOutput(t *testing.T) {
	raw := `BGP routing table entry for 8.8.8.0/24, version 123
Paths: (3 available, best #2, table default)
  Advertised to non peer-group peers:
  10.0.0.1 10.0.0.2
  174 15169
    192.0.2.1 from 192.0.2.1 (192.0.2.1)
      Origin IGP, metric 10, localpref 100, valid, external
      Community: 174:21000 65000:100
      Large Community: 65000:1:2
      Last update: Mon Jan  1 00:00:00 2024
  3356 {15169,15170}, (aggregated by 15169 192.0.2.9)
    198.51.100.1 (metric 20) from 198.51.100.1 (198.51.100.1)
      Origin EGP, metric 0, localpref 200, valid, external, best (Local Pref)
  Local
    0.0.0.0 from 0.0.0.0 (10.0.0.1)
      Origin incomplete, metric 0, weight 32768, valid, sourced, local
`
	got, _ := (&CiscoParser{}).ParseBGPRoute(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "8.8.8.0/24", NextHop: "192.0.2.1", ASPath: []uint32{174, 15169}, LocalPref: 100, MED: 10,
			Origin: "IGP", Communities: []string{"174:21000", "65000:100", "65000:1:2"}},
		{Prefix: "8.8.8.0/24", NextHop: "198.51.100.1", ASPath: []uint32{3356, 15169, 15170}, LocalPref: 200,
			Origin: "EGP", Best: true},
		{Prefix: "8.8.8.0/24", NextHop: "0.0.0.0", Origin: "incomplete"},
	})
}

func TestCiscoIPv6DetailOutput(t *testing.T) {
	raw := `router# show bgp ipv6 unicast 2001:4860::/32
BGP routing table entry for 2001:4860::/32
Versions:
  Process           bRIB/RIB  SendTblVer
  Speaker                 10          10

Paths: (1 available, best #1)
  Not advertised to any peer
  Path #1: Received by speaker 0
  15169
    2001:db8::1 from 2001:db8::1 (192.0.2.1)
    (fe80::1) (used)
      Origin IGP, localpref 100, valid, external, best, group-best
      Community: 15169:1
`
	got, _ := (&CiscoParser{}).ParseBGPRoute(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "2001:4860::/32", NextHop: "2001:db8::1", ASPath: []uint32{15169}, LocalPref: 100,
			Origin: "IGP", Communities: []string{"15169:1"}, Best: true},
	})
	if isCiscoASPathLine(", x") {
		t.Fatal("empty path accepted")
	}
}

func TestFRRTableOutput(t *testing.T) {
	raw := `BGP table version is 1, local router ID is 10.0.0.1, vrf id 0
Default local pref 100, local AS 65000
Status codes:  s suppressed, d damped, h history, * valid, > best, = multipath,
               i internal, r RIB-failure, S Stale, R Removed
Origin codes:  i - IGP, e - EGP, ? - incomplete

    Network          Next Hop            Metric LocPrf Weight Path
*>  8.8.8.0/24       192.0.2.1               10             0 174 15169 i
*                    198.51.100.1             0    100      0 3356 15169 i
*>i 1.1.1.0/24       10.0.0.2                      200      0 13335 ?
*>  9.9.9.0/24       10.0.0.3                 5    150      0 i

Displayed  3 routes and 4 total paths`
	got, _ := (&CiscoParser{}).ParseBGPRoute(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "8.8.8.0/24", NextHop: "192.0.2.1", ASPath: []uint32{174, 15169}, MED: 10, Origin: "IGP", Best: true},
		{Prefix: "8.8.8.0/24", NextHop: "198.51.100.1", ASPath: []uint32{3356, 15169}, LocalPref: 100, Origin: "IGP"},
		{Prefix: "1.1.1.0/24", NextHop: "10.0.0.2", ASPath: []uint32{13335}, LocalPref: 200, Origin: "incomplete", Best: true},
		{Prefix: "9.9.9.0/24", NextHop: "10.0.0.3", LocalPref: 150, MED: 5, Origin: "IGP", Best: true},
	})
}

func TestCiscoTableVariants(t *testing.T) {
	raw := `    Network          Next Hop            Metric LocPrf Weight Path
*>i10.0.0.0/8        192.0.2.1                0    100      0 65001 i
                     192.0.2.2                0    100      0 65002 i
*> 172.16.0.0        192.0.2.3                0             0 65003 e
*>  2001:db8:1234:5678::/64
                     2001:db8::1              0             0 65004 i
*>  2001:db8:aaaa::/48
*>  192.0.2.0/24     192.0.2.4 @0             0             0 65005 i
*x  1.1.1.0/24
*zzz 1.1.1.0/24
     1.2.3.0/24`
	got, _ := (&CiscoParser{}).ParseBGPRoute(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "10.0.0.0/8", NextHop: "192.0.2.1", ASPath: []uint32{65001}, LocalPref: 100, Origin: "IGP", Best: true},
		{Prefix: "10.0.0.0/8", NextHop: "192.0.2.2", ASPath: []uint32{65002}, LocalPref: 100, Origin: "IGP"},
		{Prefix: "172.16.0.0", NextHop: "192.0.2.3", ASPath: []uint32{65003}, Origin: "EGP", Best: true},
		{Prefix: "2001:db8:1234:5678::/64", NextHop: "2001:db8::1", ASPath: []uint32{65004}, Origin: "IGP", Best: true},
		{Prefix: "192.0.2.0/24", NextHop: "192.0.2.4", ASPath: []uint32{65005}, Origin: "IGP", Best: true},
	})

	got, _ = (&CiscoParser{}).ParseBGPRoute("*> 192.0.2.1 0 i\n*> 8.8.8.0/24 192.0.2.1 0 100 0 15169 i\n8.8.4.0/24 192.0.2.1")
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "8.8.8.0/24", NextHop: "192.0.2.1", ASPath: []uint32{15169}, LocalPref: 100, Origin: "IGP", Best: true},
	})
}

func TestJuniperShowRoute(t *testing.T) {
	raw := `inet.0: 900000 destinations, 900000 routes (900000 active, 0 holddown, 0 hidden)
+ = Active Route, - = Last Active, * = Both

8.8.8.0/24         *[BGP/170] 1d 02:03:04, MED 7, localpref 100, from 192.0.2.1
                      AS path: 174 15169 I, validation-state: unverified
                    >  to 192.0.2.1 via ge-0/0/0.0
                    [BGP/170] 1d 02:03:04, localpref 90
                      AS path: 3356 15169 ?
                    >  to 198.51.100.1 via ge-0/0/1.0`
	got, _ := (&JuniperParser{}).ParseBGPRoute(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "8.8.8.0/24", NextHop: "192.0.2.1", ASPath: []uint32{174, 15169}, LocalPref: 100, MED: 7,
			Origin: "IGP", Protocol: "BGP", Best: true},
		{Prefix: "8.8.8.0/24", NextHop: "198.51.100.1", ASPath: []uint32{3356, 15169}, LocalPref: 90,
			Origin: "incomplete", Protocol: "BGP"},
	})
}

func TestJuniperShowRouteDetail(t *testing.T) {
	raw := `inet6.0: 10 destinations, 10 routes (10 active, 0 holddown, 0 hidden)
2001:4860::/32 (1 entry, 1 announced)
        *BGP    Preference: 170/-101
                Next hop type: Indirect, Next hop index: 0
                Source: 2001:db8::1
                Next hop: 2001:db8::fe via ge-0/0/0.0, selected
                Protocol next hop: 2001:db8::1
                State: <Active Ext>
                Age: 1d 2:03:04 	Metric: 4
                AS path: 174 15169 I
                Communities: 174:21000 large:65000:1:2
                Localpref: 100`
	got, _ := (&JuniperParser{}).ParseBGPRoute(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "2001:4860::/32", NextHop: "2001:db8::1", ASPath: []uint32{174, 15169}, LocalPref: 100, MED: 4,
			Origin: "IGP", Communities: []string{"174:21000", "65000:1:2"}, Protocol: "BGP", Best: true},
	})
	got, _ = (&JuniperParser{}).ParseBGPRoute("* not a route")
	assertRoutes(t, got.Routes, nil)
}

func TestMikroTikRoutes(t *testing.T) {
	raw := `Flags: X - disabled, F - filtered, U - unreachable, A - active;
 0  Ab  dst-address=8.8.8.0/24 routing-table=main gateway=192.0.2.1%ether1
        immediate-gw=192.0.2.1%ether1 distance=20 scope=40 target-scope=10
        bgp.as-path="174,15169" bgp.origin=igp bgp.local-pref=100 bgp.med=5
        bgp.communities=174:21000,65000:100 bgp.large-communities=65000:1:2
 1   b  dst-address=8.8.8.0/24 gateway=198.51.100.1 bgp-as-path=3356,15169 bgp-origin=egp`
	got, _ := (&MikroTikParser{}).ParseBGPRoute(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "8.8.8.0/24", NextHop: "192.0.2.1", ASPath: []uint32{174, 15169}, LocalPref: 100, MED: 5,
			Origin: "IGP", Communities: []string{"174:21000", "65000:100", "65000:1:2"}, Best: true},
		{Prefix: "8.8.8.0/24", NextHop: "198.51.100.1", ASPath: []uint32{3356, 15169}, Origin: "EGP"},
	})

	raw = `Flags: A - active; b - bgp
 #      DST-ADDRESS        GATEWAY            DISTANCE
 0  Ab  8.8.8.0/24         192.0.2.1                20
 1   b  1.1.1.0/24         198.51.100.1             20`
	got, _ = (&MikroTikParser{}).ParseBGPRoute(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "8.8.8.0/24", NextHop: "192.0.2.1", Best: true},
		{Prefix: "1.1.1.0/24", NextHop: "198.51.100.1"},
	})
}

func TestMikroTikPing(t *testing.T) {
	p := &MikroTikParser{}
	raw := `  SEQ HOST                                     SIZE TTL TIME       STATUS
    0 8.8.8.8                                    56 118 4ms500us
    1 8.8.8.8                                    56 118 1s2ms
    2 8.8.8.8                                                      timeout
    sent=3 received=2 packet-loss=33% min-rtt=4ms500us avg-rtt=503ms250us max-rtt=1s2ms`
	got, _ := p.ParsePing(raw)
	if got.PacketsSent != 3 || got.PacketsRecv != 2 || got.PacketLoss != 33 || got.MinRTT != 4.5 || got.MaxRTT != 1002 {
		t.Fatalf("ping = %+v", got)
	}

	got, _ = p.ParsePing("seq=1 time=2ms\n\nseq=2 time=4ms\nseq=3 time=n/a\nseq=4 timeout")
	if got.PacketsSent != 4 || got.PacketsRecv != 2 || got.PacketLoss != 50 || got.AvgRTT != 3 || got.MinRTT != 2 || got.MaxRTT != 4 {
		t.Fatalf("ping = %+v", got)
	}

	got, _ = p.ParsePing("64 bytes from 8.8.8.8: icmp_seq=1 ttl=118 time=4.23 ms")
	if got.PacketsRecv != 1 || got.AvgRTT != 4.23 {
		t.Fatalf("ping = %+v", got)
	}

	got, _ = p.ParsePing("seq=1 time=1\n5 packets transmitted, 4 packets received, 20% packet loss\nmin/avg/max = 1/2/3 ms")
	if got.PacketsSent != 5 || got.PacketsRecv != 4 || got.PacketLoss != 20 || got.MaxRTT != 3 {
		t.Fatalf("ping = %+v", got)
	}
}

func TestGenericBGPDetectsVendorOutput(t *testing.T) {
	samples := map[string]string{
		"cisco":   "BGP routing table entry for 8.8.8.0/24, version 1\n  15169\n    192.0.2.1 from 192.0.2.1 (192.0.2.1)\n      Origin IGP, valid, best",
		"bird":    "BIRD 2.0.12 ready.\n8.8.8.0/24 unicast [up 2024-01-01] * (100) [AS15169i]\n\tvia 192.0.2.1 on eth0",
		"juniper": "8.8.8.0/24 *[BGP/170] 1d, from 192.0.2.1\n    AS path: 15169 I",
	}
	for name, raw := range samples {
		got, _ := (&GenericParser{}).ParseBGPRoute(raw)
		if len(got.Routes) != 1 || got.Routes[0].NextHop != "192.0.2.1" || !got.Routes[0].Best {
			t.Errorf("%s: routes = %+v", name, got.Routes)
		}
	}
	r := parseBGPLine("*>8.8.8.0/24 192.0.2.1")
	if r == nil || r.NextHop != "192.0.2.1" || !r.Best {
		t.Fatalf("route = %+v", r)
	}
	if _, ok := GetParser("FRR").(*CiscoParser); !ok {
		t.Fatal("frr should use the Cisco parser")
	}
}

func TestPingWithoutSummary(t *testing.T) {
	tests := []struct {
		name              string
		raw               string
		sent, recv        int
		loss, lo, avg, hi float64
	}{
		{
			name: "linux",
			raw: `PING 8.8.8.8 (8.8.8.8) 56(84) bytes of data.
64 bytes from 8.8.8.8: icmp_seq=1 ttl=118 time=4.00 ms
64 bytes from 8.8.8.8: icmp_seq=1 ttl=118 time=9.00 ms (DUP!)
64 bytes from 8.8.8.8: icmp_seq=2 ttl=118 time=6.00 ms
From 192.0.2.1 icmp_seq=3 Destination Host Unreachable
64 bytes from 8.8.8.8: icmp_seq=4 ttl=118 time=5.00 ms`,
			sent: 4, recv: 3, loss: 25, lo: 4, avg: 5, hi: 6,
		},
		{
			name: "bsd",
			raw: `PING 8.8.8.8 (8.8.8.8): 56 data bytes
64 bytes from 8.8.8.8: icmp_seq=0 ttl=118 time=2.000 ms
Request timeout for icmp_seq 1`,
			sent: 2, recv: 1, loss: 50, lo: 2, avg: 2, hi: 2,
		},
		{
			name: "busybox",
			raw:  "64 bytes from 8.8.8.8: seq=0 ttl=118 time=3.000 ms\n64 bytes from 8.8.8.8: seq=1 ttl=118 time=3.000 ms",
			sent: 2, recv: 2, lo: 3, avg: 3, hi: 3,
		},
		{
			name: "only errors",
			raw:  "From 192.0.2.1 icmp_seq=1 Destination Host Unreachable",
			sent: 1, loss: 100,
		},
		{
			name: "summary without loss",
			raw:  "4 packets transmitted, 0 received",
			sent: 4, loss: 100,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _ := parsePingGeneric(tt.raw)
			if got.PacketsSent != tt.sent || got.PacketsRecv != tt.recv || got.PacketLoss != tt.loss ||
				got.MinRTT != tt.lo || got.AvgRTT != tt.avg || got.MaxRTT != tt.hi {
				t.Fatalf("ping = %+v", got)
			}
		})
	}
}

func TestTracerouteContinuationAndWarnings(t *testing.T) {
	raw := `traceroute: Warning: dns.google has multiple addresses; using 8.8.8.8
traceroute to dns.google (8.8.8.8), 30 hops max, 60 byte packets
 1  gw.lan (192.168.1.1)  0.534 ms  0.521 ms  0.507 ms
 2  192.0.2.1 (192.0.2.1)  1.000 ms
    192.0.2.2 (192.0.2.2)  1.100 ms  1.200 ms
 3  *
    edge.example (198.51.100.1)  2.000 ms
    2.100 ms
 4  * * *
traceroute: sendto: No route to host
    warning: something odd 5 ms
 5  8.8.8.8  4ms500us`
	got, _ := parseTracerouteGeneric(raw)
	want := []domain.Hop{
		{Number: 1, IP: "192.168.1.1", Host: "gw.lan", RTT: []float64{0.534, 0.521, 0.507}},
		{Number: 2, IP: "192.0.2.1", RTT: []float64{1.0, 1.1, 1.2}},
		{Number: 3, IP: "198.51.100.1", Host: "edge.example", RTT: []float64{2.0, 2.1}},
		{Number: 4, Host: "*"},
		{Number: 5, IP: "8.8.8.8", RTT: []float64{4.5}},
	}
	if !reflect.DeepEqual(got.Hops, want) {
		t.Fatalf("hops:\n got %+v\nwant %+v", got.Hops, want)
	}
	if hop := parseTracerouteLine("99999999999999999999 1.1.1.1"); hop != nil {
		t.Fatalf("hop = %+v", hop)
	}
	if hop := parseTracerouteLine("1: 1.1.1.1 ms"); hop == nil || hop.Number != 1 {
		t.Fatalf("hop = %+v", hop)
	}
}
