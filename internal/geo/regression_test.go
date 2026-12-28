package geo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/HopStat/HopStat/internal/config"
	"github.com/HopStat/HopStat/internal/domain"
	"github.com/oschwald/geoip2-golang"
)

// TestMain keeps the suite off live DNS and the live MaxMind endpoint.
const cityLocationsName = "GeoLite2-City-Locations-en.csv"

func TestMain(m *testing.M) {
	offline := func(context.Context, string) ([]string, error) {
		return nil, errors.New("dns disabled in tests")
	}
	lookupASNTXT = offline
	lookupOriginTXT = offline
	realTransport := http.DefaultTransport
	http.DefaultTransport = roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Hostname() == "download.maxmind.com" {
			if err := req.Context().Err(); err != nil {
				return nil, err
			}
			return nil, errors.New("maxmind disabled in tests")
		}
		return realTransport.RoundTrip(req)
	})
	os.Exit(m.Run())
}

func (g *GeoIPDB) storeResolve(ip string, info *domain.ASInfo) {
	g.storeResolveGen(context.Background(), g.currentGen(), ip, info)
}

func (g *GeoIPDB) rememberASN(info *domain.ASInfo) {
	g.rememberASNGen(g.currentGen(), info)
}

func (g *GeoIPDB) applyASNCountry(ctx context.Context, info *domain.ASInfo) {
	g.applyASNCountryGen(ctx, g.currentGen(), info)
}

func (g *GeoIPDB) enrichASInfo(ctx context.Context, info *domain.ASInfo) (*domain.ASInfo, bool) {
	return g.enrichASInfoGen(ctx, g.currentGen(), info)
}

func lookupLongestASNBlock(blocks []asnNetworkBlock, ip net.IP) (domain.ASInfo, bool) {
	info, _, ok := lookupLongestASNBlockNetwork(blocks, ip)
	return info, ok
}

func lookupLongestASNBlockNetwork(blocks []asnNetworkBlock, ip net.IP) (domain.ASInfo, string, bool) {
	if len(blocks) == 0 || ip == nil {
		return domain.ASInfo{}, "", false
	}
	for _, block := range blocks {
		if block.network.Contains(ip) {
			return block.info, block.network.String(), true
		}
	}
	return domain.ASInfo{}, "", false
}

type txtFunc = func(context.Context, string) ([]string, error)

func stubTXT(t *testing.T, origin, asn txtFunc) {
	t.Helper()
	oldOrigin, oldASN := lookupOriginTXT, lookupASNTXT
	if origin != nil {
		lookupOriginTXT = origin
	}
	if asn != nil {
		lookupASNTXT = asn
	}
	t.Cleanup(func() { lookupOriginTXT, lookupASNTXT = oldOrigin, oldASN })
}

func txtAnswer(records ...string) txtFunc {
	return func(context.Context, string) ([]string, error) { return records, nil }
}

func txtError() txtFunc {
	return func(context.Context, string) ([]string, error) { return nil, errors.New("dns down") }
}

func fakeClock(t *testing.T) *time.Time {
	t.Helper()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	old := geoNow
	geoNow = func() time.Time { return now }
	t.Cleanup(func() { geoNow = old })
	return &now
}

func writeFile(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultLookupTXTHonorsCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := defaultLookupTXT(ctx, "example.invalid"); err == nil {
		t.Fatal("expected error from cancelled lookup")
	}
}

func TestResolveDNSNeverUsesPrefixCountry(t *testing.T) {
	stubTXT(t, txtAnswer("43260 | 46.20.1.0/24 | DE | ripencc | 2010-01-01"), txtError())
	g := New("", "")
	info, err := g.ResolveASN(context.Background(), "46.20.1.1")
	if err != nil || info.ASN != 43260 || info.CountryCode != "" || info.FlagEmoji != "" {
		t.Fatalf("info=%+v err=%v", info, err)
	}
	if cached, ok := g.cachedResolve("46.20.1.1"); !ok || cached.CountryCode != "" {
		t.Fatalf("cached=%+v ok=%v", cached, ok)
	}
	if idx, ok := g.lookupASNFromIndex(43260); ok {
		t.Fatalf("unexpected index entry %+v", idx)
	}
}

func TestResolveDNSUsesIndexedRegistryData(t *testing.T) {
	calls := 0
	stubTXT(t, txtAnswer("43260 | 46.20.1.0/24 | DE | ripencc | 2010-01-01"), func(context.Context, string) ([]string, error) {
		calls++
		return nil, nil
	})
	g := New("", "")
	g.asnIndex = map[uint32]domain.ASInfo{43260: {ASN: 43260, OrgName: "DGN", CountryCode: "TR"}}
	info, err := g.resolveDNS(context.Background(), net.ParseIP("46.20.1.1"))
	if err != nil || info.CountryCode != "TR" || info.OrgName != "DGN" || calls != 0 {
		t.Fatalf("info=%+v err=%v calls=%d", info, err, calls)
	}
}

func TestResolveCacheTTL(t *testing.T) {
	now := fakeClock(t)
	g := New("", "")
	g.storeResolve("1.1.1.1", &domain.ASInfo{ASN: 13335, OrgName: "CF", CountryCode: "US"})
	g.storeResolve("8.8.8.8", &domain.ASInfo{ASN: 15169, OrgName: "GOOGLE"})
	g.storeResolve("9.9.9.9", nil)

	*now = now.Add(incompleteCacheTTL)
	for _, ip := range []string{"8.8.8.8", "9.9.9.9"} {
		if _, ok := g.cachedResolve(ip); ok {
			t.Fatalf("%s should have expired", ip)
		}
	}
	if _, ok := g.cachedResolve("1.1.1.1"); !ok {
		t.Fatal("complete result expired early")
	}
	*now = now.Add(resolveCacheTTL)
	if _, ok := g.cachedResolve("1.1.1.1"); ok {
		t.Fatal("complete result should have expired")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	g.storeResolveGen(ctx, g.currentGen(), "1.1.1.1", nil)
	g.storeResolveGen(context.Background(), g.currentGen()-1, "1.1.1.1", nil)
	if _, ok := g.cachedResolve("1.1.1.1"); ok {
		t.Fatal("cancelled or stale result was cached")
	}
}

func TestResolveASNRetriesAfterIncompleteTTL(t *testing.T) {
	now := fakeClock(t)
	stubTXT(t, txtAnswer("43260 | 46.20.1.0/24 | DE"), txtError())
	g := New("", "")
	if info, _ := g.ResolveASN(context.Background(), "46.20.1.1"); info.CountryCode != "" {
		t.Fatalf("info=%+v", info)
	}
	lookupASNTXT = txtAnswer("43260 | TR | ripencc | 2007-07-04 | AS43260 - DGN TEKNOLOJI A.S., TR")
	*now = now.Add(incompleteCacheTTL)
	info, err := g.ResolveASN(context.Background(), "46.20.1.1")
	if err != nil || info.CountryCode != "TR" || info.ShortName != "DGN" {
		t.Fatalf("info=%+v err=%v", info, err)
	}
}

func TestApplyASNCountryKeepsName(t *testing.T) {
	calls := 0
	stubTXT(t, nil, func(context.Context, string) ([]string, error) {
		calls++
		return []string{"43260 | TR | ripencc | 2007-07-04 | AS43260 - DGN TEKNOLOJI A.S., TR"}, nil
	})
	g := New("", "")
	g.applyASNCountry(context.Background(), &domain.ASInfo{ASN: 43260, OrgName: "DGN Teknoloji"})
	info, err := g.LookupASByNumber(context.Background(), 43260)
	if err != nil || info.OrgName != "DGN Teknoloji" || info.CountryCode != "TR" || calls != 1 {
		t.Fatalf("info=%+v err=%v calls=%d", info, err, calls)
	}

	// An entry with only a country picks up the name from the registry.
	g.asnIndex[7] = domain.ASInfo{ASN: 7, CountryCode: "DE"}
	info, err = g.LookupASByNumber(context.Background(), 7)
	if err != nil || info.OrgName == "" || info.CountryCode != "DE" {
		t.Fatalf("info=%+v err=%v", info, err)
	}
	if g.asnIndex[7].OrgName == "" {
		t.Fatal("name was not merged into the index")
	}

	enriched, _ := g.enrichASInfo(context.Background(), &domain.ASInfo{ASN: 8, CountryCode: "TR"})
	if enriched.OrgName == "" || enriched.FlagEmoji == "" || g.asnIndex[8].OrgName == "" {
		t.Fatalf("enriched=%+v", enriched)
	}

	g.rememberASNGen(g.currentGen()-1, &domain.ASInfo{ASN: 9, OrgName: "stale"})
	if _, ok := g.asnIndex[9]; ok {
		t.Fatal("stale generation wrote to the index")
	}
}

func TestASNNegativeCache(t *testing.T) {
	now := fakeClock(t)
	calls := 0
	stubTXT(t, nil, func(context.Context, string) ([]string, error) {
		calls++
		return []string{"64500 |  | ripencc | 2000 | NOCOUNTRY"}, nil
	})
	g := New("", "")
	g.asnIndex = map[uint32]domain.ASInfo{64500: {ASN: 64500, OrgName: "NOCOUNTRY"}}
	for range 3 {
		info, err := g.LookupASByNumber(context.Background(), 64500)
		if err != nil || info.CountryCode != "" {
			t.Fatalf("info=%+v err=%v", info, err)
		}
	}
	if calls != 1 {
		t.Fatalf("calls=%d, want 1", calls)
	}
	*now = now.Add(incompleteCacheTTL)
	_, _ = g.LookupASByNumber(context.Background(), 64500)
	if calls != 2 {
		t.Fatalf("calls=%d after expiry, want 2", calls)
	}

	lookupASNTXT = func(context.Context, string) ([]string, error) {
		calls++
		return nil, errors.New("down")
	}
	for range 2 {
		if _, err := g.LookupASByNumber(context.Background(), 64501); err == nil {
			t.Fatal("expected error")
		}
	}
	if calls != 3 {
		t.Fatalf("calls=%d, want 3", calls)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = g.lookupASNRegistry(ctx, 64502)
	if _, ok := g.asnMissCache[64502]; ok {
		t.Fatal("cancelled lookup was cached")
	}

	lookupASNTXT = func(context.Context, string) ([]string, error) {
		g.reloadASNIndex()
		return nil, nil
	}
	_, _ = g.lookupASNRegistry(context.Background(), 64503)
	if len(g.asnMissCache) != 0 {
		t.Fatal("lookup from before reload was cached")
	}

	lookupASNTXT = txtAnswer()
	g.asnMissCache = make(map[uint32]asnMissEntry)
	for i := range maxASNMissCacheEntries {
		g.asnMissCache[uint32(i+1)] = asnMissEntry{}
	}
	_, _ = g.lookupASNRegistry(context.Background(), 100000)
	if len(g.asnMissCache) != 1 {
		t.Fatalf("miss cache len=%d", len(g.asnMissCache))
	}
}

func TestResolveDNSPicksLongestPrefix(t *testing.T) {
	stubTXT(t, txtAnswer(
		"100 | 8.0.0.0/8 | US",
		"",
		"bad | 8.8.8.0/24 | US",
		"200 300 | 8.8.8.0/24 | US",
		"400 | 8.8.0.0/16 | US",
		"500",
	), txtAnswer("200 | TR | ripencc | 2000 | Org"))
	info, err := New("", "").resolveDNS(context.Background(), net.ParseIP("8.8.8.8"))
	if err != nil || info.ASN != 200 {
		t.Fatalf("info=%+v err=%v", info, err)
	}
}

func TestResolveDNSIPv6(t *testing.T) {
	var query string
	stubTXT(t, func(_ context.Context, name string) ([]string, error) {
		query = name
		return []string{"43260 | 2a0d:2bc0::/29 | DE | ripencc | 2017-01-01"}, nil
	}, txtAnswer("43260 | TR | ripencc | 2007-07-04 | AS43260 - DGN TEKNOLOJI A.S., TR"))
	g := New("", "")
	info, err := g.ResolveASN(context.Background(), "2a0d:2bc0::1")
	if err != nil || info.ASN != 43260 || info.CountryCode != "TR" {
		t.Fatalf("info=%+v err=%v", info, err)
	}
	want := "1.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.c.b.2.d.0.a.2.origin6.asn.cymru.com"
	if query != want {
		t.Fatalf("query=%q want %q", query, want)
	}
	report, _ := g.LookupIP(context.Background(), "2a0d:2bc0::1")
	if !report.DNS.Available || report.ChosenSource != SourceDNS {
		t.Fatalf("report=%+v", report)
	}
	if got := originQueryName(net.ParseIP("::ffff:1.2.3.4")); got != "4.3.2.1.origin.asn.cymru.com" {
		t.Fatalf("mapped query=%q", got)
	}
}

func TestResolveDNSSkipsNonPublic(t *testing.T) {
	stubTXT(t, func(_ context.Context, name string) ([]string, error) {
		t.Fatalf("unexpected DNS query %s", name)
		return nil, nil
	}, nil)
	g := New("", "")
	for _, ip := range []string{"100.64.0.1", "100.127.255.254", "0.1.2.3", "192.0.2.1", "198.18.0.1", "198.51.100.1",
		"203.0.113.1", "224.0.0.1", "240.0.0.1", "255.255.255.255", "::", "::1", "fe80::1", "fd00::1", "ff02::1", "2001:db8::1"} {
		info, err := g.resolveDNS(context.Background(), net.ParseIP(ip))
		if err != nil || info.ASN != 0 {
			t.Fatalf("%s: info=%+v err=%v", ip, info, err)
		}
	}
	if isPublicIP(net.IP{1, 2}) {
		t.Fatal("malformed IP treated as public")
	}
	if !isPublicIP(net.ParseIP("100.128.0.1")) {
		t.Fatal("100.128.0.1 should be public")
	}
}

func TestReloadClearsCachesAndIsRaceFree(t *testing.T) {
	g := testGeoDB(t)
	defer g.Close()
	g.storeResolve("1.128.0.1", &domain.ASInfo{ASN: 1})
	g.asnMissCache = map[uint32]asnMissEntry{1: {}}
	if err := g.Reload(); err != nil {
		t.Fatal(err)
	}
	if len(g.resolveCache) != 0 || len(g.asnMissCache) != 0 {
		t.Fatal("reload kept caches")
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 20 {
			_ = g.Reload()
		}
	}()
	go func() {
		defer wg.Done()
		for range 50 {
			info, err := g.ResolveASN(context.Background(), "1.128.0.1")
			if err != nil || info == nil || info.ASN != 1221 {
				t.Errorf("info=%+v err=%v", info, err)
				return
			}
			report, _ := g.LookupIP(context.Background(), "1.128.0.1")
			if report.MMDB.Error != "" || !report.MMDB.Matched {
				t.Errorf("mmdb=%+v", report.MMDB)
				return
			}
		}
	}()
	wg.Wait()

	g.Close()
	if g.Enabled() || g.BuildInfo().ASNLoaded {
		t.Fatal("closed db still enabled")
	}
}

func TestLookupMMDBError(t *testing.T) {
	g := testGeoDB(t)
	if _, ok := lookupMMDB(g.cityDB, net.ParseIP("1.1.1.1")); ok {
		t.Fatal("expected error from wrong db type")
	}
}

func TestCountryCodeValidation(t *testing.T) {
	if len(validCountryCodes) != 251 {
		t.Fatalf("country codes=%d, want 251", len(validCountryCodes))
	}
	for in, want := range map[string]string{"tr": "TR", "EU": "EU", "XK": "XK", "AP": "", "ZZ": "", "U": "", "USA": "", "1A": ""} {
		if got := normalizeCountryCode(in); got != want {
			t.Errorf("normalizeCountryCode(%q)=%q want %q", in, got, want)
		}
	}
	stubTXT(t, nil, txtAnswer("1 | AP | apnic | 2000 | Org, AP"))
	info, _ := New("", "").lookupASByNumberDNS(context.Background(), 1)
	if info.CountryCode != "" || info.FlagEmoji != "" || info.OrgName == "" {
		t.Fatalf("info=%+v", info)
	}
	if countryFromOrgSuffix("Org, AP") != "" || countryFromOrgSuffix("Org") != "" {
		t.Fatal("invalid suffix accepted")
	}
	if CountryToFlag("1A") != "" || CountryToFlag("A1") != "" || CountryToFlag("é") != "" {
		t.Fatal("invalid flag code accepted")
	}
	if cc, org := parseCymruASNRecord("1|tr|ripencc|2000|A|B"); cc != "tr" || org != "A | B" {
		t.Fatalf("cc=%q org=%q", cc, org)
	}
}

func TestBaseOrgLabelRequiresASNumber(t *testing.T) {
	for in, want := range map[string]string{
		"AS43260 - DGN":  "DGN",
		"as1 - Foo":      "Foo",
		"ASIA - Pacific": "ASIA",
		"AS - Foo":       "AS",
		"ASTRA - Net":    "ASTRA",
	} {
		if got := baseOrgLabel(in); got != want {
			t.Errorf("baseOrgLabel(%q)=%q want %q", in, got, want)
		}
	}
}

func TestTruncationIsRuneSafe(t *testing.T) {
	for _, in := range []string{
		"TÜRK TELEKOMÜNİKASYON",
		"ŞİŞLİĞÜÇÖŞİŞLİĞÜÇÖŞİŞLİĞ",
		"ĞÜŞİÖÇĞÜŞİÖÇĞÜŞİÖÇ ĞÜŞİÖÇĞÜŞİÖÇ",
	} {
		got := FormatTracerouteOrgName(in)
		if !utf8.ValidString(got) || utf8.RuneCountInString(got) > tracerouteOrgMaxLen {
			t.Errorf("FormatTracerouteOrgName(%q)=%q", in, got)
		}
	}
	if got := trimToLen("ŞĞÜ", 2); got != "ŞĞ" {
		t.Fatalf("trimToLen=%q", got)
	}
	if got := abbreviateTracerouteName("ŞĞÜÖÇİ", 6); got != "ŞĞÜÖÇİ" {
		t.Fatalf("rune-length name was cut: %q", got)
	}
}

func TestLookupCityFallsBackToRegisteredCountry(t *testing.T) {
	g := testGeoDB(t)
	old := lookupCityRecord
	lookupCityRecord = func(*geoip2.Reader, net.IP) (*geoip2.City, error) {
		c := &geoip2.City{}
		c.RegisteredCountry.IsoCode = "TR"
		c.RegisteredCountry.Names = map[string]string{"en": "Turkey"}
		return c, nil
	}
	t.Cleanup(func() { lookupCityRecord = old })
	city, err := g.LookupCity("1.1.1.1")
	if err != nil || city.CountryISO != "TR" || city.Country != "Turkey" || city.CountryFlag == "" {
		t.Fatalf("city=%+v err=%v", city, err)
	}
}

type failingCSV struct{ io.Reader }

func (failingCSV) Close() error { return nil }

func TestCSVFatalReadError(t *testing.T) {
	old := openBlocksCSV
	openBlocksCSV = func(string) (io.ReadCloser, error) {
		header := "network,autonomous_system_number,autonomous_system_organization\n" + strings.Repeat("1.2.3.0/24,1,Org\n", 1000)
		return failingCSV{io.MultiReader(strings.NewReader(header), badCopyReader{})}, nil
	}
	t.Cleanup(func() { openBlocksCSV = old })
	if _, err := loadASNIndexFromBlocks("x"); err == nil {
		t.Fatal("expected fatal index read error")
	}
	if _, err := loadASNNetworkBlocks("x"); err == nil {
		t.Fatal("expected fatal blocks read error")
	}
}

func TestASNBlocksEdgeCases(t *testing.T) {
	name := filepath.Join(t.TempDir(), asnBlocksIPv6Name)
	writeFile(t, name, "network,autonomous_system_number\n::ffff:1.2.3.0/120,42\n")
	blocks, err := loadASNNetworkBlocks(name)
	if err != nil || len(blocks) != 1 || blocks[0].maskOnes != 24 {
		t.Fatalf("blocks=%+v err=%v", blocks, err)
	}
	idx := buildASNBlockIndex(blocks)
	if info, _, ok := idx.lookup(net.ParseIP("1.2.3.4")); !ok || info.ASN != 42 {
		t.Fatalf("info=%+v ok=%v", info, ok)
	}
	if _, _, ok := idx.lookup(net.IP{1, 2}); ok {
		t.Fatal("malformed IP matched")
	}

	got := pickASNInfo(&domain.ASInfo{ASN: 5}, true, domain.ASInfo{ASN: 5, OrgName: "Block"}, true)
	if got.OrgName != "Block" {
		t.Fatalf("got=%+v", got)
	}
}

func TestLookupIPPrefersMMDBOverStaleCSV(t *testing.T) {
	stubASNLookup(t)
	dir := t.TempDir()
	asnPath := filepath.Join(dir, "GeoLite2-ASN.mmdb")
	if err := os.WriteFile(asnPath, readTestFile(t, testASNPath(t)), 0644); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, asnBlocksIPv4Name), "network,autonomous_system_number,autonomous_system_organization\n1.128.0.0/17,1221,Stale\n")
	g := New(asnPath, "")
	defer g.Close()
	report, err := g.LookupIP(context.Background(), "1.128.0.1")
	if err != nil || report.ChosenSource != SourceMMDB || report.Result.OrgName == "Stale" {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if strings.Contains(report.CacheNote, "No per-IP cache") || !strings.Contains(report.CacheNote, "per-IP cache") {
		t.Fatalf("cache note=%q", report.CacheNote)
	}
}

type maxmindStub struct {
	mu      sync.Mutex
	calls   []string
	failCSV atomic.Bool
	failMM  atomic.Bool
}

func (s *maxmindStub) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

func stubMaxMind(t *testing.T) *maxmindStub {
	t.Helper()
	s := &maxmindStub{}
	mmdb := buildTestMMDBArchive(t, "GeoLite2-ASN.mmdb", readTestFile(t, testASNPath(t)))
	csvBody := buildTestCSVArchive(t)
	old := http.DefaultTransport
	http.DefaultTransport = roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		q := req.URL.Query()
		s.mu.Lock()
		s.calls = append(s.calls, q.Get("edition_id"))
		s.mu.Unlock()
		status, body := http.StatusOK, mmdb
		if q.Get("suffix") == "zip" {
			body = csvBody
			if s.failCSV.Load() {
				status = http.StatusInternalServerError
			}
		} else if s.failMM.Load() {
			status = http.StatusInternalServerError
		}
		if status != http.StatusOK {
			body = []byte("unavailable")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}, Request: req}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = old })
	return s
}

func setUpdaterTiming(t *testing.T, poll, retry time.Duration) {
	t.Helper()
	oldPoll, oldRetry := updaterPollInterval, updaterRetryDelay
	updaterPollInterval, updaterRetryDelay = poll, retry
	t.Cleanup(func() { updaterPollInterval, updaterRetryDelay = oldPoll, oldRetry })
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(time.Millisecond)
	}
}

func runUpdater(t *testing.T, u *Updater) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { u.Run(ctx); close(done) }()
	return func() { cancel(); <-done }
}

func TestUpdaterPicksUpNewCredentials(t *testing.T) {
	stub := stubMaxMind(t)
	setUpdaterTiming(t, time.Millisecond, time.Hour)
	u := NewUpdater(config.GeoIPConfig{DBDir: t.TempDir()}, New("", ""))
	var ready atomic.Bool
	var polls atomic.Int32
	u.SetCredentials(func() (string, string) {
		polls.Add(1)
		if ready.Load() {
			return "key", "1"
		}
		return "", ""
	})
	stop := runUpdater(t, u)
	defer stop()
	waitFor(t, func() bool { return polls.Load() > 3 })
	if stub.count() != 0 {
		t.Fatal("downloaded without credentials")
	}
	ready.Store(true)
	waitFor(t, func() bool { return stub.count() >= 3 })
}

func TestUpdaterAppliesIntervalChange(t *testing.T) {
	stub := stubMaxMind(t)
	setUpdaterTiming(t, time.Millisecond, time.Hour)
	dir := t.TempDir()
	writeASNEditionFiles(t, dir)
	writeFile(t, filepath.Join(dir, "GeoLite2-City.mmdb"), "db")
	writeFile(t, filepath.Join(dir, cityLocationsName), "csv")
	u := newTestUpdater(New("", ""))
	u.asnPath, u.cityPath = ResolvePaths(config.GeoIPConfig{DBDir: dir})
	var mu sync.Mutex
	stale := time.Now().UTC().Add(-2 * time.Hour)
	last := map[string]time.Time{"GeoLite2-ASN": stale, "GeoLite2-City": stale}
	u.SetLastDownload(func(e string) time.Time { mu.Lock(); defer mu.Unlock(); return last[e] })
	u.SetOnDownload(func(e string, at time.Time) { mu.Lock(); last[e] = at; mu.Unlock() })
	var interval atomic.Int64
	interval.Store(int64(72 * time.Hour))
	var polls atomic.Int32
	u.SetUpdateInterval(func() time.Duration { polls.Add(1); return time.Duration(interval.Load()) })
	stop := runUpdater(t, u)
	defer stop()
	waitFor(t, func() bool { return polls.Load() > 5 })
	if stub.count() != 0 {
		t.Fatal("downloaded before interval elapsed")
	}
	interval.Store(int64(time.Hour))
	waitFor(t, func() bool { return stub.count() >= 3 })
}

func TestUpdaterRetriesFailedCSV(t *testing.T) {
	stub := stubMaxMind(t)
	dir := t.TempDir()
	asnPath := writeASNEditionFiles(t, dir)
	u := newTestUpdater(New("", ""))
	u.asnPath, u.cityPath = ResolvePaths(config.GeoIPConfig{DBDir: dir})
	writeFile(t, u.cityPath, "db")
	writeFile(t, filepath.Join(dir, cityLocationsName), "csv")
	last := map[string]time.Time{"GeoLite2-ASN": time.Now().Add(-100 * time.Hour), "GeoLite2-City": time.Now()}
	u.SetLastDownload(func(e string) time.Time { return last[e] })
	u.SetOnDownload(func(e string, at time.Time) { last[e] = at })

	stub.failCSV.Store(true)
	if !u.tryDownloadEdition(context.Background(), "GeoLite2-ASN", asnPath) || !u.retry["GeoLite2-ASN"].csv {
		t.Fatalf("retry=%+v", u.retry)
	}
	if u.updateDue(72*time.Hour, time.Minute, false) {
		t.Fatal("retried too early")
	}
	if !u.updateDue(72*time.Hour, updaterRetryDelay, false) {
		t.Fatal("retry not due")
	}

	recorded := last["GeoLite2-ASN"]
	stub.failCSV.Store(false)
	before := stub.count()
	if !u.tryDownloadEdition(context.Background(), "GeoLite2-ASN", asnPath) {
		t.Fatal("expected csv retry")
	}
	if stub.count() != before+1 || stub.calls[before] != "GeoLite2-ASN-CSV" {
		t.Fatalf("calls=%v", stub.calls[before:])
	}
	if len(u.retry) != 0 || !last["GeoLite2-ASN"].Equal(recorded) {
		t.Fatalf("retry=%+v last=%v", u.retry, last["GeoLite2-ASN"])
	}
	if u.updateDue(72*time.Hour, time.Hour, false) {
		t.Fatal("nothing should be due")
	}

	// A failed MMDB download is retried and not marked fresh by the CSV.
	old := time.Now().Add(-100 * time.Hour)
	last["GeoLite2-ASN"] = old
	stub.failMM.Store(true)
	u.tryDownloadEdition(context.Background(), "GeoLite2-ASN", asnPath)
	if !u.retry["GeoLite2-ASN"].mmdb || !last["GeoLite2-ASN"].Equal(old) {
		t.Fatalf("retry=%+v last=%v", u.retry, last["GeoLite2-ASN"])
	}
	stub.failMM.Store(false)
	before = stub.count()
	u.tryDownloadEdition(context.Background(), "GeoLite2-ASN", asnPath)
	if stub.count() != before+1 || stub.calls[before] != "GeoLite2-ASN" || len(u.retry) != 0 {
		t.Fatalf("calls=%v retry=%+v", stub.calls[before:], u.retry)
	}

	last["GeoLite2-ASN"] = time.Now().Add(-72*time.Hour - time.Second)
	if !u.updateDue(72*time.Hour, time.Minute, false) {
		t.Fatal("newly elapsed schedule should be due")
	}

	os.Remove(asnPath)
	if u.updateDue(72*time.Hour, time.Second, false) || !u.updateDue(72*time.Hour, time.Second, true) {
		t.Fatal("unexpected due state for missing db")
	}
}

func TestUpdaterMissingCSVKeepsMMDBSchedule(t *testing.T) {
	stub := stubMaxMind(t)
	dir := t.TempDir()
	asnPath := writeASNEditionFiles(t, dir)
	u := newTestUpdater(New("", ""))
	last := time.Now().Add(-time.Hour)
	recorded := last
	u.SetLastDownload(func(string) time.Time { return last })
	u.SetOnDownload(func(_ string, at time.Time) { last = at })

	os.Remove(filepath.Join(dir, asnBlocksIPv4Name))
	if !u.tryDownloadEdition(context.Background(), "GeoLite2-ASN", asnPath) {
		t.Fatal("expected csv download")
	}
	if stub.count() != 1 || stub.calls[0] != "GeoLite2-ASN-CSV" || !last.Equal(recorded) {
		t.Fatalf("calls=%v last=%v", stub.calls, last)
	}

	last = time.Now().Add(-100 * time.Hour)
	os.Remove(filepath.Join(dir, asnBlocksIPv4Name))
	u.tryDownloadEdition(context.Background(), "GeoLite2-ASN", asnPath)
	if stub.count() != 3 || stub.calls[1] != "GeoLite2-ASN" || stub.calls[2] != "GeoLite2-ASN-CSV" {
		t.Fatalf("calls=%v", stub.calls)
	}
	if time.Since(last) > time.Minute {
		t.Fatalf("schedule not advanced: %v", last)
	}
}

func TestUpdaterUnknownEdition(t *testing.T) {
	stub := stubMaxMind(t)
	u := newTestUpdater(New("", ""))
	if !u.tryDownloadEdition(context.Background(), "unknown", filepath.Join(t.TempDir(), "x.mmdb")) || stub.count() != 1 {
		t.Fatalf("calls=%v", stub.calls)
	}
}

func TestWriteArchiveFileOverflow(t *testing.T) {
	old := maxCSVSize
	maxCSVSize = 4
	t.Cleanup(func() { maxCSVSize = old })
	target := filepath.Join(t.TempDir(), "out.csv")
	if err := writeArchiveFile(strings.NewReader("abcd"), target); err != nil {
		t.Fatal(err)
	}
	if err := writeArchiveFile(strings.NewReader("abcde"), target); err == nil {
		t.Fatal("expected overflow error")
	}
	if got := readTestFile(t, target); string(got) != "abcd" {
		t.Fatalf("target overwritten: %q", got)
	}
	if _, err := os.Stat(target + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temp file left behind")
	}
}

func TestExtractMMDBCloseError(t *testing.T) {
	old := closeArchiveTempFile
	closeArchiveTempFile = func(f *os.File) error { f.Close(); return errors.New("close failed") }
	t.Cleanup(func() { closeArchiveTempFile = old })
	body := buildTestMMDBArchive(t, "a.mmdb", []byte("x"))
	if err := extractMMDBFile(bytes.NewReader(body), filepath.Join(t.TempDir(), "a.mmdb")); err == nil {
		t.Fatal("expected close error")
	}
}

func TestFetchMaxMindRedactsLicenseKey(t *testing.T) {
	const key = "s3cr/et+key"
	dlURL := "https://download.maxmind.com/app/geoip_download?license_key=" + url.QueryEscape(key)
	u := newTestUpdater(New("", ""))
	check := func(err error) {
		t.Helper()
		if err == nil {
			t.Fatal("expected error")
		}
		if msg := err.Error(); strings.Contains(msg, key) || strings.Contains(msg, url.QueryEscape(key)) {
			t.Fatalf("license key leaked: %s", msg)
		}
	}

	_, err := u.fetchMaxMind(context.Background(), dlURL, "GeoLite2-ASN")
	check(err)
	var urlErr *url.Error
	if !errors.As(err, &urlErr) || !strings.Contains(urlErr.URL, "REDACTED") {
		t.Fatalf("err=%v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = u.fetchMaxMind(ctx, dlURL, "GeoLite2-ASN")
	check(err)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("lost cancellation: %v", err)
	}

	check(redactLicenseKey(fmt.Errorf("bad %s", key), dlURL))
	plain := errors.New("plain")
	if redactLicenseKey(plain, dlURL) != plain {
		t.Fatal("unrelated error was rewritten")
	}

	old := http.DefaultTransport
	http.DefaultTransport = roundTripperFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader("invalid key " + key)), Header: http.Header{}, Request: req}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = old })
	_, err = u.fetchMaxMind(context.Background(), dlURL, "GeoLite2-ASN")
	check(err)
}

func TestSetTXTLookup(t *testing.T) {
	restore := SetTXTLookup(func(context.Context, string) ([]string, error) {
		return []string{"64500 | TR | ripencc | 2000-01-01 | Example, TR"}, nil
	})
	info, err := New("", "").LookupASByNumber(context.Background(), 64500)
	restore()
	if err != nil || info.CountryCode != "TR" {
		t.Fatalf("info=%+v err=%v", info, err)
	}
	if _, err := lookupOriginTXT(context.Background(), "x"); err == nil {
		t.Fatal("lookup was not restored")
	}
}
