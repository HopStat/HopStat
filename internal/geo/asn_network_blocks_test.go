package geo

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/HopStat/HopStat/internal/domain"
)

func TestPickASNInfoPrefersBlockOverMMDB(t *testing.T) {
	block := domain.ASInfo{ASN: 9121, CountryCode: "TR", OrgName: "TTNet"}
	mm := domain.ASInfo{ASN: 4538, CountryCode: "CN", OrgName: "China Education and Research Network Center"}
	got := pickASNInfo(&mm, true, block, true)
	if got.ASN != 9121 {
		t.Fatalf("asn: got %d, want 9121", got.ASN)
	}
	if got.OrgName != "TTNet" {
		t.Fatalf("org: got %q", got.OrgName)
	}
}

func TestPickASNInfoFallsBackToMMDB(t *testing.T) {
	mm := domain.ASInfo{ASN: 15169, OrgName: "GOOGLE"}
	got := pickASNInfo(&mm, true, domain.ASInfo{}, false)
	if got.ASN != 15169 {
		t.Fatalf("asn: got %d, want 15169", got.ASN)
	}
}

func TestLookupLongestASNBlockTurkNetPrefix(t *testing.T) {
	dir := t.TempDir()
	locPath := filepath.Join(dir, cityLocationsName)
	if err := os.WriteFile(locPath, []byte(`geoname_id,locale_code,continent_code,continent_name,country_iso_code,country_name,is_in_european_union
6252001,en,AS,Asia,TR,Turkey,0
`), 0644); err != nil {
		t.Fatal(err)
	}
	blocksPath := filepath.Join(dir, asnBlocksIPv4Name)
	if err := os.WriteFile(blocksPath, []byte(`network,geoname_id,registered_country_geoname_id,represented_country_geoname_id,is_anonymous_proxy,is_satellite_provider,autonomous_system_number,autonomous_system_organization
31.223.39.0/24,6252001,,,0,0,9121,TTNet
0.0.0.0/0,,,,0,0,4538,China Education and Research Network Center
`), 0644); err != nil {
		t.Fatal(err)
	}

	countryByGeoname, err := loadCountryByGeoname(locPath)
	if err != nil {
		t.Fatal(err)
	}
	blocks, err := loadASNNetworkBlocks(blocksPath, countryByGeoname)
	if err != nil {
		t.Fatal(err)
	}

	info, ok := lookupLongestASNBlock(blocks, mustParseIP(t, "31.223.39.210"))
	if !ok {
		t.Fatal("expected block match")
	}
	if info.ASN != 9121 {
		t.Fatalf("asn: got %d, want 9121", info.ASN)
	}
	if info.CountryCode != "TR" {
		t.Fatalf("country: got %q, want TR", info.CountryCode)
	}

	mm := domain.ASInfo{ASN: 4538, CountryCode: "CN", OrgName: "China Education and Research Network Center"}
	got := pickASNInfo(&mm, true, info, true)
	if got.ASN != 9121 {
		t.Fatalf("picked asn: got %d, want 9121", got.ASN)
	}
}

func TestLookupLongestASNBlockTurkishPrefix(t *testing.T) {
	dir := t.TempDir()
	locPath := filepath.Join(dir, cityLocationsName)
	if err := os.WriteFile(locPath, []byte(`geoname_id,locale_code,continent_code,continent_name,country_iso_code,country_name,is_in_european_union
6252001,en,AS,Asia,TR,Turkey,0
`), 0644); err != nil {
		t.Fatal(err)
	}
	blocksPath := filepath.Join(dir, asnBlocksIPv4Name)
	if err := os.WriteFile(blocksPath, []byte(`network,geoname_id,registered_country_geoname_id,represented_country_geoname_id,is_anonymous_proxy,is_satellite_provider,autonomous_system_number,autonomous_system_organization
31.223.93.0/24,6252001,,,0,0,9121,Turk Telekom
0.0.0.0/0,,,,0,0,4134,CHINANET-BACKBONE
`), 0644); err != nil {
		t.Fatal(err)
	}

	countryByGeoname, err := loadCountryByGeoname(locPath)
	if err != nil {
		t.Fatal(err)
	}
	blocks, err := loadASNNetworkBlocks(blocksPath, countryByGeoname)
	if err != nil {
		t.Fatal(err)
	}

	info, ok := lookupLongestASNBlock(blocks, mustParseIP(t, "31.223.93.42"))
	if !ok {
		t.Fatal("expected block match")
	}
	if info.ASN != 9121 {
		t.Fatalf("asn: got %d, want 9121", info.ASN)
	}
	if info.OrgName != "Turk Telekom" {
		t.Fatalf("org: got %q", info.OrgName)
	}
	if info.CountryCode != "TR" {
		t.Fatalf("country: got %q, want TR", info.CountryCode)
	}
}

func TestMergeASInfoPreferExistingKeepsMaxMindCountry(t *testing.T) {
	base := &domain.ASInfo{ASN: 9121, CountryCode: "TR", OrgName: "Turk Telekom"}
	fallback := &domain.ASInfo{ASN: 4134, CountryCode: "CN", OrgName: "CHINANET-BACKBONE"}
	merged := mergeASInfoPreferExisting(base, fallback)
	if merged.CountryCode != "TR" {
		t.Fatalf("country: got %q, want TR", merged.CountryCode)
	}
	if merged.OrgName != "Turk Telekom" {
		t.Fatalf("org: got %q", merged.OrgName)
	}
}

func mustParseIP(t *testing.T, s string) net.IP {
	t.Helper()
	ip := net.ParseIP(s)
	if ip == nil {
		t.Fatalf("invalid ip %q", s)
	}
	return ip
}

func TestASNBlockIndexLookupIPv4AndIPv6(t *testing.T) {
	if buildASNBlockIndex(nil) != nil {
		t.Fatal("expected nil index for empty blocks")
	}
	var nilIdx *asnBlockIndex
	if _, _, ok := nilIdx.lookup(mustParseIP(t, "1.1.1.1")); ok {
		t.Fatal("expected miss on nil index")
	}

	dir := t.TempDir()
	v4Path := filepath.Join(dir, asnBlocksIPv4Name)
	if err := os.WriteFile(v4Path, []byte(`network,geoname_id,registered_country_geoname_id,represented_country_geoname_id,is_anonymous_proxy,is_satellite_provider,autonomous_system_number,autonomous_system_organization
31.223.39.0/24,,,,0,0,9121,TTNet
31.223.39.0/24,,,,0,0,9999,DuplicateIgnored
0.0.0.0/0,,,,0,0,4538,FallbackV4
`), 0644); err != nil {
		t.Fatal(err)
	}
	v6Path := filepath.Join(dir, asnBlocksIPv6Name)
	if err := os.WriteFile(v6Path, []byte(`network,geoname_id,registered_country_geoname_id,represented_country_geoname_id,is_anonymous_proxy,is_satellite_provider,autonomous_system_number,autonomous_system_organization
2001:db8:1::/48,,,,0,0,64501,ExampleV6Long
2001:db8:1::/48,,,,0,0,64599,DuplicateV6Ignored
2001:db8::/32,,,,0,0,64500,ExampleV6Short
`), 0644); err != nil {
		t.Fatal(err)
	}

	blocks := buildASNNetworkBlocks(dir)
	idx := buildASNBlockIndex(blocks)

	if _, _, ok := idx.lookup(nil); ok {
		t.Fatal("expected miss on nil ip")
	}

	info, network, ok := idx.lookup(mustParseIP(t, "31.223.39.210"))
	if !ok || info.ASN != 9121 || network != "31.223.39.0/24" {
		t.Fatalf("v4 longest match: ok=%v info=%+v net=%q", ok, info, network)
	}

	info, network, ok = idx.lookup(mustParseIP(t, "8.8.8.8"))
	if !ok || info.ASN != 4538 || network != "0.0.0.0/0" {
		t.Fatalf("v4 /0 fallback: ok=%v info=%+v net=%q", ok, info, network)
	}

	info, network, ok = idx.lookup(mustParseIP(t, "2001:db8:1::42"))
	if !ok || info.ASN != 64501 || network != "2001:db8:1::/48" {
		t.Fatalf("v6 longest match: ok=%v info=%+v net=%q", ok, info, network)
	}

	info, network, ok = idx.lookup(mustParseIP(t, "2001:db8:2::1"))
	if !ok || info.ASN != 64500 || network != "2001:db8::/32" {
		t.Fatalf("v6 shorter match: ok=%v info=%+v net=%q", ok, info, network)
	}

	if _, _, ok := idx.lookup(mustParseIP(t, "2606:4700::1")); ok {
		t.Fatal("expected v6 miss")
	}

	// Index without /0 to test IPv4 miss path.
	v4Only, err := loadASNNetworkBlocks(v4Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	noDefault := buildASNBlockIndex(v4Only[:1])
	if _, _, ok := noDefault.lookup(mustParseIP(t, "8.8.8.8")); ok {
		t.Fatal("expected v4 miss")
	}
}

func makeSyntheticASNBlocks(v4Count, v6Count int) []asnNetworkBlock {
	blocks := make([]asnNetworkBlock, 0, v4Count+v6Count)
	// IPv6 /48s first (higher maskOnes, just like buildASNNetworkBlocks sort order)
	for i := 0; i < v6Count; i++ {
		ip := net.IP{
			0x20, 0x01, 0x0d, 0xb8,
			byte(i >> 8), byte(i),
			0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		}
		blocks = append(blocks, asnNetworkBlock{
			network:  &net.IPNet{IP: ip, Mask: net.CIDRMask(48, 128)},
			maskOnes: 48,
			info:     domain.ASInfo{ASN: uint32(64500 + (i % 1000)), OrgName: "ExampleV6"},
		})
	}
	// IPv4 /24s (maskOnes = 24)
	for i := 0; i < v4Count; i++ {
		ip := net.IPv4(byte(1+(i>>16)%220), byte((i>>8)&0xff), byte(i&0xff), 0).To4()
		blocks = append(blocks, asnNetworkBlock{
			network:  &net.IPNet{IP: ip, Mask: net.CIDRMask(24, 32)},
			maskOnes: 24,
			info:     domain.ASInfo{ASN: uint32(1000 + (i % 50000)), OrgName: "ExampleV4"},
		})
	}
	return blocks
}

func BenchmarkASNBlockLinearScan600k(b *testing.B) {
	blocks := makeSyntheticASNBlocks(500_000, 100_000)
	// Target near the tail of IPv4 blocks (typical worst/average case for linear scan)
	ip := net.ParseIP("8.161.31.10")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _, _ = lookupLongestASNBlockNetwork(blocks, ip)
	}
}

func BenchmarkASNBlockIndexLookup600k(b *testing.B) {
	blocks := makeSyntheticASNBlocks(500_000, 100_000)
	idx := buildASNBlockIndex(blocks)
	ip := net.ParseIP("8.161.31.10")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _, _ = idx.lookup(ip)
	}
}

func BenchmarkASNBlockIndexLookupIPv6_600k(b *testing.B) {
	blocks := makeSyntheticASNBlocks(500_000, 100_000)
	idx := buildASNBlockIndex(blocks)
	ip := net.ParseIP("2001:db8:c350::1")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _, _ = idx.lookup(ip)
	}
}
