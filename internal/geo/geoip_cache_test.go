package geo_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/HopStat/HopStat/internal/geo"
)

// writeLocalASNBlocks gives the cache tests a local ASN source so they never reach
// live Team Cymru DNS, whose latency differs between developer machines and CI.
func writeLocalASNBlocks(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "GeoLite2-City-Locations-en.csv"), []byte(`geoname_id,locale_code,continent_code,continent_name,country_iso_code,country_name,is_in_european_union
6252001,en,NA,North America,US,United States,0
`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "GeoLite2-ASN-Blocks-IPv4.csv"), []byte(`network,geoname_id,registered_country_geoname_id,represented_country_geoname_id,is_anonymous_proxy,is_satellite_provider,autonomous_system_number,autonomous_system_organization
8.8.8.0/24,6252001,,,0,0,15169,GOOGLE
`), 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestResolveASNCache(t *testing.T) {
	dir := writeLocalASNBlocks(t)
	g := geo.New(filepath.Join(dir, "missing.mmdb"), "")
	ctx := context.Background()

	first, err := g.ResolveASN(ctx, "8.8.8.8")
	if err != nil {
		t.Fatalf("first resolve: %v", err)
	}
	second, err := g.ResolveASN(ctx, "8.8.8.8")
	if err != nil {
		t.Fatalf("second resolve: %v", err)
	}
	if first == nil && second == nil {
		return
	}
	if (first == nil) != (second == nil) {
		t.Fatal("cache returned inconsistent nil results")
	}
	if first.ASN != second.ASN {
		t.Fatalf("ASN mismatch: %d vs %d", first.ASN, second.ASN)
	}
}

func BenchmarkResolveASNCacheHit(b *testing.B) {
	g := geo.New("", "")
	ctx := context.Background()
	if _, err := g.ResolveASN(ctx, "8.8.8.8"); err != nil {
		b.Skip("geo not available")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = g.ResolveASN(ctx, "8.8.8.8")
	}
}
