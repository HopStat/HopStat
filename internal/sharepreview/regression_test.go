package sharepreview

import (
	"context"
	"database/sql"
	"math"
	"strings"
	"testing"

	"github.com/HopStat/HopStat/internal/domain"
)

func TestBGPPreviewUsesEnrichedOrigin(t *testing.T) {
	result := &domain.QueryResult{
		Status: domain.StatusDone,
		Parsed: &domain.BGPResult{Routes: []domain.BGPRoute{{Prefix: "1.1.1.0/24", ASPath: []uint32{9121, 13335}}}},
		ASPathEnriched: []domain.ASInfo{
			{ASN: 9121, ShortName: "TTNET"},
			{ASN: 13335},
			{ASN: 13335, OrgName: "CLOUDFLARENET"},
		},
	}
	snap, ok := FromResult("bgp_route", "1.1.1.1", result, at)
	if !ok || snap.OriginAS != "AS13335 CLOUDFLARENET" {
		t.Fatalf("snapshot = %+v", snap)
	}
}

func TestBGPPreviewDefaultRoute(t *testing.T) {
	result := &domain.QueryResult{
		Status: domain.StatusDone,
		Parsed: &domain.BGPResult{
			Routes:   []domain.BGPRoute{{Prefix: "8.8.8.8/32", ASPath: []uint32{9121, 6453}, ViaDefaultRoute: true}},
			TargetAS: &domain.ASInfo{ASN: 15169, ShortName: "GOOGLE"},
		},
		ASPathEnriched: []domain.ASInfo{{ASN: 6453, ShortName: "TATA"}},
	}
	snap, ok := FromResult("bgp_route", "8.8.8.8", result, at)
	if !ok || !snap.ViaDefaultRoute || snap.OriginAS != "" || snap.UpstreamAS != "AS6453 TATA" {
		t.Fatalf("snapshot = %+v", snap)
	}
	q := Query{Command: "bgp_route", Target: "8.8.8.8"}
	for lang, want := range map[string]string{"en": "via default route to AS6453 TATA", "tr": "varsayılan rota üzerinden AS6453 TATA"} {
		_, desc := Describe(lang, q, "", "Site", snap)
		if !strings.Contains(desc, want) || strings.Contains(desc, "origin") || strings.Contains(desc, "köken") {
			t.Errorf("%s description = %q", lang, desc)
		}
	}

	result.Parsed = &domain.BGPResult{
		Routes:   []domain.BGPRoute{{Prefix: "8.8.8.8/32", ViaDefaultRoute: true}},
		TargetAS: &domain.ASInfo{ASN: 15169},
	}
	snap, ok = FromResult("bgp_route", "8.8.8.8", result, at)
	if !ok || snap.UpstreamAS != "" || snap.OriginAS != "" {
		t.Fatalf("snapshot = %+v", snap)
	}
	for lang, want := range map[string]string{"en": "via default route.", "tr": "varsayılan rota üzerinden."} {
		if _, desc := Describe(lang, q, "", "Site", snap); !strings.Contains(desc, want) {
			t.Errorf("%s description = %q", lang, desc)
		}
	}
}

func TestSameAddress(t *testing.T) {
	if !sameAddress("2001:db8::1", "2001:DB8:0::1") {
		t.Fatal("equivalent IPv6 addresses differ")
	}
	if sameAddress("1.1.1.1", "") || sameAddress("1.1.1.1", "example.com") || sameAddress("1.1.1.1", "8.8.8.8") {
		t.Fatal("unexpected match")
	}
}

func TestResolveNodeIDWinsOverNumericSlug(t *testing.T) {
	nodes := []*domain.Node{{ID: 1, Name: "Bursa", IsDefault: true}, {ID: 2, Name: "1"}}
	if n := ResolveNode(nodes, "1"); n.ID != 1 {
		t.Fatalf("got node %d", n.ID)
	}
	if got := SlugifyNodeName("a\u0483b"); got != "a-b" {
		t.Fatalf("slug = %q", got)
	}
}

func TestSaveRejectsUnencodableSnapshot(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := NewStore(db).Save(context.Background(), 1, "x", &Snapshot{Command: "ping", AvgRTT: math.NaN()}); err == nil {
		t.Fatal("expected marshal error")
	}
}

func TestTagsIncludeJSONLD(t *testing.T) {
	if tags := (Page{JSONLD: `{}`}).Tags(); !strings.Contains(tags, `id="hopstat-site-jsonld"`) {
		t.Fatalf("tags = %q", tags)
	}
}
