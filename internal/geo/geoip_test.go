package geo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/HopStat/HopStat/internal/domain"
)

func TestApplyASNCountryBranches(t *testing.T) {
	g := New("", "")
	g.applyASNCountry(context.Background(), nil)
	g.applyASNCountry(context.Background(), &domain.ASInfo{})

	g.asnIndex = map[uint32]domain.ASInfo{7: {ASN: 7, OrgName: "Indexed", CountryCode: "TR"}}
	fromIndex := &domain.ASInfo{ASN: 7, OrgName: "Indexed"}
	g.applyASNCountry(context.Background(), fromIndex)
	if fromIndex.CountryCode != "TR" || fromIndex.FlagEmoji == "" {
		t.Fatalf("index country = %+v", fromIndex)
	}

	old := lookupASNTXT
	t.Cleanup(func() { lookupASNTXT = old })
	lookupASNTXT = func(context.Context, string) ([]string, error) {
		return nil, errors.New("dns down")
	}
	failed := &domain.ASInfo{ASN: 8, OrgName: "NoCountry"}
	g.applyASNCountry(context.Background(), failed)
	if failed.CountryCode != "" {
		t.Fatalf("dns error filled country: %+v", failed)
	}

	lookupASNTXT = func(context.Context, string) ([]string, error) {
		return []string{`"9 |  | ripencc | 2000 | EMPTY"`}, nil
	}
	empty := &domain.ASInfo{ASN: 9, OrgName: "Empty"}
	g.applyASNCountry(context.Background(), empty)
	if empty.CountryCode != "" {
		t.Fatalf("empty dns country = %+v", empty)
	}

	lookupASNTXT = func(context.Context, string) ([]string, error) {
		return []string{`"10 | U | ripencc | 2000 | SHORT"`}, nil
	}
	short := &domain.ASInfo{ASN: 10, OrgName: "Short"}
	g.asnIndex = nil
	g.applyASNCountry(context.Background(), short)
	if short.CountryCode != "" || short.FlagEmoji != "" {
		t.Fatalf("short country = %+v", short)
	}
	if g.asnIndex[10].CountryCode != "" {
		t.Fatalf("cache = %+v", g.asnIndex[10])
	}

	g.asnIndex = map[uint32]domain.ASInfo{11: {ASN: 11, OrgName: "Flagless", CountryCode: "DE"}}
	flagless := &domain.ASInfo{ASN: 11, OrgName: "Flagless"}
	g.applyASNCountry(context.Background(), flagless)
	if flagless.CountryCode != "DE" || flagless.FlagEmoji == "" {
		t.Fatalf("flagless index = %+v", flagless)
	}
}

func TestParseCymruASNRecord(t *testing.T) {
	t.Run("arin", func(t *testing.T) {
		country, org := parseCymruASNRecord("15169 | 38.0.0.0/8 | US | arin | 2001-02-08 | GOOGLE")
		if country != "US" {
			t.Errorf("country: got %q, want US", country)
		}
		if org != "GOOGLE" {
			t.Errorf("org: got %q, want GOOGLE", org)
		}
	})
	t.Run("ripe", func(t *testing.T) {
		country, org := parseCymruASNRecord("43260 | TR | ripencc | 2007-07-04 | AS43260 - DGN TEKNOLOJI A.S., TR")
		if country != "TR" {
			t.Errorf("country: got %q, want TR", country)
		}
		if org != "AS43260 - DGN TEKNOLOJI A.S., TR" {
			t.Errorf("org: got %q", org)
		}
	})
	t.Run("org suffix country", func(t *testing.T) {
		if got := countryFromOrgSuffix("GOOGLE - Google LLC, US"); got != "US" {
			t.Errorf("got %q, want US", got)
		}
	})
}

func TestShortenOrgName(t *testing.T) {
	if got := shortenOrgName("AS43260 - DGN TEKNOLOJI A.S., TR"); got != "DGN" {
		t.Errorf("got %q, want DGN", got)
	}
	if got := shortenOrgName("CLOUDFLARENET - Cloudflare, Inc., US"); got != "CLOUDFLARENET" {
		t.Errorf("got %q, want CLOUDFLARENET", got)
	}
}

func TestFormatTracerouteOrgName(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"AS43260 - DGN TEKNOLOJI A.S., TR", "DGN TEKNOLOJI"},
		{"CLOUDFLARENET - Cloudflare, Inc., US", "CLOUDFLARENET"},
		{"TURK TELEKOMUNIKASYON ANONIM SIRKETI", "TURK TELEKOMUNIKASYO"},
		{"INTERNATIONAL BUSINESS MACHINES CORPORATION", "INTERNATIONAL BUSINE"},
	}
	for _, tc := range tests {
		if got := FormatTracerouteOrgName(tc.in); got != tc.want {
			t.Errorf("FormatTracerouteOrgName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCountryToFlag(t *testing.T) {
	if flag := CountryToFlag("TR"); flag != "\U0001F1F9\U0001F1F7" {
		t.Errorf("TR flag: got %U, want U+1F1F9 U+1F1F7", []rune(flag))
	}
	if flag := CountryToFlag("US"); flag != "\U0001F1FA\U0001F1F8" {
		t.Errorf("US flag: got %U, want U+1F1FA U+1F1F8", []rune(flag))
	}
	if CountryToFlag("") != "" || CountryToFlag("USA") != "" {
		t.Error("expected empty for invalid codes")
	}
}

func TestNewGeoIPDBDisabled(t *testing.T) {
	g := New("", "")
	if g.Enabled() {
		t.Error("expected disabled with empty paths")
	}

	g = New("/nonexistent/path.mmdb", "/nonexistent/city.mmdb")
	if g.Enabled() {
		t.Error("expected disabled with nonexistent paths")
	}
}

func TestGeoIPDBClose(t *testing.T) {
	g := New("", "")
	g.Close()
}

func TestGeoIPDBResolveASNEmpty(t *testing.T) {
	g := New("", "")
	info, err := g.ResolveASN(context.Background(), "invalid-ip")
	if err == nil {
		t.Error("expected error for invalid IP")
	}
	_ = info
}

func TestGeoIPDBLookupCityDisabled(t *testing.T) {
	g := New("", "")
	_, err := g.LookupCity("8.8.8.8")
	if err == nil {
		t.Error("expected error when city db not loaded")
	}
}

func TestGeoIPDBLookupASByNumberUsesMaxMindIndex(t *testing.T) {
	dir := t.TempDir()
	blocksPath := filepath.Join(dir, asnBlocksIPv4Name)
	if err := os.WriteFile(blocksPath, []byte(`network,geoname_id,registered_country_geoname_id,represented_country_geoname_id,is_anonymous_proxy,is_satellite_provider,autonomous_system_number,autonomous_system_organization
31.223.39.0/24,,,,0,0,9121,TTNet
`), 0644); err != nil {
		t.Fatal(err)
	}

	old := lookupASNTXT
	lookupASNTXT = func(_ context.Context, name string) ([]string, error) {
		if name != "AS9121.asn.cymru.com" {
			t.Fatalf("unexpected Team Cymru DNS lookup for %s", name)
		}
		return []string{`"9121 | TR | ripencc | 2000 | TTNet, TR"`}, nil
	}
	t.Cleanup(func() { lookupASNTXT = old })

	g := New(filepath.Join(dir, "missing.mmdb"), "")
	g.asnPath = filepath.Join(dir, "missing.mmdb")
	g.reloadASNIndex()

	info, err := g.LookupASByNumber(context.Background(), 9121)
	if err != nil {
		t.Fatal(err)
	}
	if info.OrgName != "TTNet" || info.CountryCode != "TR" || info.FlagEmoji == "" {
		t.Errorf("got %+v, want OrgName=TTNet CountryCode=TR with flag", info)
	}
}

func TestGeoIPDBLookupASByNumberUsesASCountryNotCityDB(t *testing.T) {
	dir := t.TempDir()
	blocksPath := filepath.Join(dir, asnBlocksIPv4Name)
	if err := os.WriteFile(blocksPath, []byte(`network,autonomous_system_number,autonomous_system_organization
2.125.160.216/32,9121,TTNet
`), 0644); err != nil {
		t.Fatal(err)
	}

	calls := 0
	old := lookupASNTXT
	lookupASNTXT = func(_ context.Context, name string) ([]string, error) {
		calls++
		if name != "AS9121.asn.cymru.com" {
			t.Fatalf("unexpected Team Cymru DNS lookup for %s", name)
		}
		return []string{`"9121 | TR | ripencc | 2000 | TTNet, TR"`}, nil
	}
	t.Cleanup(func() { lookupASNTXT = old })

	g := New(filepath.Join(dir, "missing.mmdb"), testCityPath(t))
	defer g.Close()
	g.asnPath = filepath.Join(dir, "missing.mmdb")
	g.reloadASNIndex()

	city, err := g.LookupCity("2.125.160.216")
	if err != nil || city == nil || city.CountryISO != "GB" {
		t.Fatalf("city = %+v err=%v, want GB sample prefix", city, err)
	}

	info, err := g.LookupASByNumber(context.Background(), 9121)
	if err != nil {
		t.Fatal(err)
	}
	if info.OrgName != "TTNet" || info.CountryCode != "TR" || info.FlagEmoji == "" {
		t.Fatalf("got %+v, want OrgName=TTNet CountryCode=TR with flag", info)
	}

	again, err := g.LookupASByNumber(context.Background(), 9121)
	if err != nil || again.CountryCode != "TR" || calls != 1 {
		t.Fatalf("cached lookup = %+v err=%v calls=%d", again, err, calls)
	}
}

func TestResolveASNUsesASCountryNotHopCity(t *testing.T) {
	dir := t.TempDir()
	blocksPath := filepath.Join(dir, asnBlocksIPv4Name)
	if err := os.WriteFile(blocksPath, []byte(`network,autonomous_system_number,autonomous_system_organization
2.125.160.216/32,43260,DGN
`), 0644); err != nil {
		t.Fatal(err)
	}

	old := lookupASNTXT
	lookupASNTXT = func(_ context.Context, name string) ([]string, error) {
		if name != "AS43260.asn.cymru.com" {
			t.Fatalf("unexpected Team Cymru DNS lookup for %s", name)
		}
		return []string{`"43260 | TR | ripencc | 2007 | DGN TEKNOLOJI A.S., TR"`}, nil
	}
	t.Cleanup(func() { lookupASNTXT = old })

	g := New(filepath.Join(dir, "missing.mmdb"), testCityPath(t))
	defer g.Close()
	g.asnPath = filepath.Join(dir, "missing.mmdb")
	g.reloadASNIndex()

	info, err := g.ResolveASN(context.Background(), "2.125.160.216")
	if err != nil {
		t.Fatal(err)
	}
	if info == nil || info.ASN != 43260 || info.CountryCode != "TR" {
		t.Fatalf("got %+v, want AS43260 country TR", info)
	}
}

func TestGeoIPDBReloadDisabled(t *testing.T) {
	g := New("", "")
	if err := g.Reload(); err != nil {
		t.Errorf("Reload on disabled db should succeed, got: %v", err)
	}
}

func TestReloadRebuildsASNNetworkBlocks(t *testing.T) {
	dir := t.TempDir()
	blocksPath := filepath.Join(dir, asnBlocksIPv4Name)
	if err := os.WriteFile(blocksPath, []byte(`network,geoname_id,registered_country_geoname_id,represented_country_geoname_id,is_anonymous_proxy,is_satellite_provider,autonomous_system_number,autonomous_system_organization
31.223.39.0/24,,,,0,0,9121,TTNet
`), 0644); err != nil {
		t.Fatal(err)
	}

	asnPath := filepath.Join(dir, "GeoLite2-ASN.mmdb")
	if err := os.WriteFile(asnPath, []byte("not-a-real-mmdb"), 0644); err != nil {
		t.Fatal(err)
	}

	g := New("", "")
	g.asnPath = asnPath
	g.cityPath = ""
	g.reloadASNIndex()
	if len(g.asnNetworkBlocks) == 0 {
		t.Fatal("expected blocks loaded before reload")
	}

	g.asnNetworkBlocks = nil
	if err := g.Reload(); err == nil {
		t.Fatal("expected reload error for invalid mmdb")
	}
	if len(g.asnNetworkBlocks) == 0 {
		t.Fatal("expected blocks rebuilt after reload even when mmdb open fails")
	}
}
