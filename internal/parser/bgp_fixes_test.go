package parser

import (
	"testing"

	"github.com/HopStat/HopStat/internal/domain"
)

func TestFRRDetailHostnameAIGPAndNamedCommunities(t *testing.T) {
	raw := `BGP routing table entry for 8.8.8.0/24, version 7
Paths: (2 available, best #1, table default)
  174 15169
    192.0.2.1(leaf1) (metric 10) from leaf1(192.0.2.1) (192.0.2.1)
      Origin IGP, localpref 100, aigp-metric 500, valid, internal, best (Local Pref)
      Community: no-export 174:21000 blackhole local-AS custom-alias
  3356 15169
    2001:db8::1(leaf2) from leaf2(swp1) (198.51.100.1)
      Origin IGP, metric 20, localpref 100, aigp-metric 500, valid, internal
      Community: graceful-shutdown no-advertise
`
	got, _ := (&CiscoParser{}).ParseBGPRoute(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "8.8.8.0/24", NextHop: "192.0.2.1", ASPath: []uint32{174, 15169}, LocalPref: 100, Origin: "IGP", Best: true,
			Communities: []string{"65535:65281", "174:21000", "65535:666", "65535:65283"}},
		{Prefix: "8.8.8.0/24", NextHop: "2001:db8::1", ASPath: []uint32{3356, 15169}, LocalPref: 100, MED: 20, Origin: "IGP",
			Communities: []string{"65535:0", "65535:65282"}},
	})
}

func TestBirdProhibitedAndUnknownHeaders(t *testing.T) {
	raw := `8.8.8.0/24           unicast [up 2024-01-01] * (100) [AS15169i]
	via 192.0.2.1 on eth0
	Type: BGP univ
	BGP.as_path: 174 15169
                     prohibited [peer 2024-01-01] (100) [AS15169i]
	Type: BGP univ
	BGP.as_path: 3356 15169
                     mystery [other 2024-01-01] (100)
	Type: static univ
	BGP.as_path: 1 2
`
	got, _ := (&BirdParser{}).ParseBGPRoute(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "8.8.8.0/24", NextHop: "192.0.2.1", ASPath: []uint32{174, 15169}, Origin: "IGP", Protocol: "BGP", Best: true},
		{Prefix: "8.8.8.0/24", ASPath: []uint32{3356, 15169}, Origin: "IGP", Protocol: "BGP"},
	})
}

func TestBirdWrappedCommunities(t *testing.T) {
	raw := `8.8.8.0/24           unicast [up 2024-01-01] * (100) [AS15169i]
	Type: BGP univ
	BGP.community: (174,1) (174,2)
		(174,3) (174,4)
		(174,5)
	BGP.large_community: (174, 1, 1)
		(174, 1, 2)
	BGP.ext_community: (rt, 174, 1)
		(rt, 174, 2)
`
	got, _ := (&BirdParser{}).ParseBGPRoute(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "8.8.8.0/24", ASPath: []uint32{15169}, Origin: "IGP", Protocol: "BGP", Best: true,
			Communities: []string{"174:1", "174:2", "174:3", "174:4", "174:5", "174:1:1", "174:1:2"}},
	})
}

func TestParseBirdBGPOnly(t *testing.T) {
	raw := `0.0.0.0/0            unicast [kernel1 2024-01-01] * (10)
	via 192.0.2.254 on eth0
	Type: inherit univ
                     unicast [ospf1 2024-01-01] E1 (150/10) [e]
	via 192.0.2.253 on eth0
	Type: OSPF-E1 univ
	OSPF.metric1: 10
                     unicast [pipe1 2024-01-01] (100)
	via 192.0.2.2 on eth0
	Type: pipe univ
	BGP.origin: IGP
                     unicast [up 2024-01-01] (100) [i]
	source: BGP
	bgp_path:
`
	got := ParseBirdBGPOnly(raw)
	assertRoutes(t, got.Routes, []domain.BGPRoute{
		{Prefix: "0.0.0.0/0", NextHop: "192.0.2.2", Origin: "IGP", Protocol: "pipe"},
		{Prefix: "0.0.0.0/0", Origin: "IGP", Protocol: "BGP"},
	})

	got = ParseBirdBGPOnly(`* 8.8.8.0/24 10.183.1.25 100 204457 15169 I
192.0.2.0/24       dev eth0 [direct1 10:00:00] * (240)`)
	if len(got.Routes) != 1 || got.Routes[0].Prefix != "8.8.8.0/24" {
		t.Fatalf("routes = %+v", got.Routes)
	}
	if got := ParseBirdBGPOnly("Network not found"); len(got.Routes) != 0 {
		t.Fatalf("routes = %+v", got.Routes)
	}
}
