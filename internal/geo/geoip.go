package geo

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/HopStat/HopStat/internal/domain"
	"github.com/oschwald/geoip2-golang"
)

type GeoIPDB struct {
	mu               sync.RWMutex
	asnDB            *geoip2.Reader
	cityDB           *geoip2.Reader
	asnIndex         map[uint32]domain.ASInfo
	asnNetworkBlocks []asnNetworkBlock
	asnBlockIdx      *asnBlockIndex
	asnPath          string
	cityPath         string
	enabled          bool
	// generation changes on every reload so lookups that started earlier cannot
	// repopulate the caches with results from the previous databases.
	generation uint64

	resolveMu    sync.Mutex
	resolveCache map[string]resolveCacheEntry
	asnMissCache map[uint32]asnMissEntry
	cacheGen     uint64
}

type resolveCacheEntry struct {
	info    domain.ASInfo
	expires time.Time
}

type asnMissEntry struct {
	info    domain.ASInfo
	err     error
	expires time.Time
}

const (
	maxResolveCacheEntries = 4096
	maxASNMissCacheEntries = 4096
	dnsLookupTimeout       = 2 * time.Second
	resolveCacheTTL        = time.Hour
	incompleteCacheTTL     = time.Minute
)

var geoNow = time.Now

func defaultLookupTXT(ctx context.Context, name string) ([]string, error) {
	return (&net.Resolver{}).LookupTXT(ctx, name)
}

var lookupASNTXT = defaultLookupTXT

var lookupOriginTXT = defaultLookupTXT

// SetTXTLookup replaces the Team Cymru DNS lookups and returns a function that restores
// them. It exists so tests in other packages stay off the network; call it only while no
// lookup is running.
func SetTXTLookup(fn func(ctx context.Context, name string) ([]string, error)) (restore func()) {
	prevASN, prevOrigin := lookupASNTXT, lookupOriginTXT
	lookupASNTXT, lookupOriginTXT = fn, fn
	return func() { lookupASNTXT, lookupOriginTXT = prevASN, prevOrigin }
}

var lookupCityRecord = func(db *geoip2.Reader, ip net.IP) (*geoip2.City, error) {
	return db.City(ip)
}

var lookupASNRecord = func(db *geoip2.Reader, ip net.IP) (*geoip2.ASN, error) {
	return db.ASN(ip)
}

func New(asnPath, cityPath string) *GeoIPDB {
	g := &GeoIPDB{
		asnPath:  asnPath,
		cityPath: cityPath,
	}

	if asnPath != "" {
		if db, err := geoip2.Open(asnPath); err == nil {
			g.asnDB = db
			g.enabled = true
		}
	}
	if cityPath != "" {
		if db, err := geoip2.Open(cityPath); err == nil {
			g.cityDB = db
			g.enabled = true
		}
	}
	g.reloadASNIndex()

	return g
}

func (g *GeoIPDB) Enabled() bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.enabled
}

func (g *GeoIPDB) SetPaths(asnPath, cityPath string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.asnPath = asnPath
	g.cityPath = cityPath
}

func (g *GeoIPDB) Paths() (asnPath, cityPath string) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.asnPath, g.cityPath
}

type DBBuildInfo struct {
	ASNLoaded  bool
	CityLoaded bool
	ASNBuild   int64
	CityBuild  int64
}

func (g *GeoIPDB) BuildInfo() DBBuildInfo {
	g.mu.RLock()
	defer g.mu.RUnlock()
	info := DBBuildInfo{}
	if g.asnDB != nil {
		info.ASNLoaded = true
		info.ASNBuild = int64(g.asnDB.Metadata().BuildEpoch) //nolint:gosec // G115: a build epoch cannot reach 2^63
	}
	if g.cityDB != nil {
		info.CityLoaded = true
		info.CityBuild = int64(g.cityDB.Metadata().BuildEpoch) //nolint:gosec // G115: a build epoch cannot reach 2^63
	}
	return info
}

func (g *GeoIPDB) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closeLocked()
	g.enabled = false
}

func (g *GeoIPDB) closeLocked() {
	if g.asnDB != nil {
		_ = g.asnDB.Close()
		g.asnDB = nil
	}
	if g.cityDB != nil {
		_ = g.cityDB.Close()
		g.cityDB = nil
	}
}

func (g *GeoIPDB) ResolveASN(ctx context.Context, ip string) (*domain.ASInfo, error) {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return nil, fmt.Errorf("invalid IP: %s", ip)
	}
	key := parsed.String()

	if cached, ok := g.cachedResolve(key); ok {
		if cached.ASN == 0 {
			return nil, nil
		}
		copyInfo := cached
		return &copyInfo, nil
	}

	// The MMDB reader is only valid while the read lock is held: Reload closes it.
	g.mu.RLock()
	gen := g.generation
	asnBlockIdx := g.asnBlockIdx
	var mmInfo *domain.ASInfo
	var mmOk bool
	if g.asnDB != nil {
		mmInfo, mmOk = lookupMMDB(g.asnDB, parsed)
	}
	g.mu.RUnlock()

	block, _, blockOk := asnBlockIdx.lookup(parsed)
	info := pickASNInfo(mmInfo, mmOk, block, blockOk)

	if info != nil && info.ASN > 0 {
		info, _ = g.enrichASInfoGen(ctx, gen, info)
		g.rememberASNGen(gen, info)
		g.storeResolveGen(ctx, gen, key, info)
		return info, nil
	}

	dnsInfo, err := g.resolveDNS(ctx, parsed)
	if err != nil || dnsInfo.ASN == 0 {
		g.storeResolveGen(ctx, gen, key, nil)
		return dnsInfo, err
	}
	g.rememberASNGen(gen, dnsInfo)
	g.storeResolveGen(ctx, gen, key, dnsInfo)
	return dnsInfo, nil
}

func (g *GeoIPDB) cachedResolve(ip string) (domain.ASInfo, bool) {
	g.resolveMu.Lock()
	defer g.resolveMu.Unlock()
	entry, ok := g.resolveCache[ip]
	if !ok {
		return domain.ASInfo{}, false
	}
	if !geoNow().Before(entry.expires) {
		delete(g.resolveCache, ip)
		return domain.ASInfo{}, false
	}
	return entry.info, true
}

func (g *GeoIPDB) storeResolveGen(ctx context.Context, gen uint64, ip string, info *domain.ASInfo) {
	// A cancelled caller says nothing about the address, so do not remember it.
	if ctx.Err() != nil {
		return
	}
	g.resolveMu.Lock()
	defer g.resolveMu.Unlock()
	if gen != g.cacheGen {
		return
	}
	if g.resolveCache == nil || len(g.resolveCache) >= maxResolveCacheEntries {
		g.resolveCache = make(map[string]resolveCacheEntry, 256)
	}
	entry := resolveCacheEntry{}
	ttl := incompleteCacheTTL
	if info != nil && info.ASN != 0 {
		entry.info = *info
		if info.CountryCode != "" && hasASName(info) {
			ttl = resolveCacheTTL
		}
	}
	entry.expires = geoNow().Add(ttl)
	g.resolveCache[ip] = entry
}

func hasASName(info *domain.ASInfo) bool {
	return strings.TrimSpace(info.OrgName) != "" || strings.TrimSpace(info.ShortName) != ""
}

func (g *GeoIPDB) LookupCity(ip string) (*GeoCityInfo, error) {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return nil, fmt.Errorf("invalid IP: %s", ip)
	}

	g.mu.RLock()
	defer g.mu.RUnlock()

	if g.cityDB == nil {
		return nil, fmt.Errorf("city database not loaded")
	}

	record, err := lookupCityRecord(g.cityDB, parsed)
	if err != nil {
		return nil, err
	}

	info := &GeoCityInfo{
		CountryISO: record.Country.IsoCode,
		Country:    record.Country.Names["en"],
		City:       record.City.Names["en"],
		Latitude:   record.Location.Latitude,
		Longitude:  record.Location.Longitude,
		TimeZone:   record.Location.TimeZone,
	}
	if info.CountryISO == "" {
		info.CountryISO = record.RegisteredCountry.IsoCode
		info.Country = record.RegisteredCountry.Names["en"]
	}
	info.CountryFlag = CountryToFlag(info.CountryISO)

	return info, nil
}

func lookupMMDB(asnDB *geoip2.Reader, ip net.IP) (*domain.ASInfo, bool) {
	record, err := asnDB.ASN(ip)
	if err != nil {
		return nil, false
	}
	return lookupMMDBFromRecord(record)
}

func lookupMMDBFromRecord(record *geoip2.ASN) (*domain.ASInfo, bool) {
	if record == nil || record.AutonomousSystemNumber == 0 {
		return nil, false
	}

	org := record.AutonomousSystemOrganization
	info := &domain.ASInfo{
		ASN:       uint32(record.AutonomousSystemNumber), //nolint:gosec // G115: AS numbers are 32-bit by definition (RFC 6793)
		ShortName: shortenOrgName(org),
		OrgName:   org,
	}

	return info, true
}

func (g *GeoIPDB) currentGen() uint64 {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.generation
}

// rememberASNGen merges info into the ASN index, keeping fields already stored.
func (g *GeoIPDB) rememberASNGen(gen uint64, info *domain.ASInfo) {
	if info == nil || info.ASN == 0 || (!hasASName(info) && info.CountryCode == "") {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if gen != g.generation {
		return
	}
	if g.asnIndex == nil {
		g.asnIndex = make(map[uint32]domain.ASInfo)
	}
	existing := g.asnIndex[info.ASN]
	g.asnIndex[info.ASN] = *mergeASInfoPreferExisting(&existing, info)
}

func (g *GeoIPDB) lookupASNFromIndex(asn uint32) (*domain.ASInfo, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	info, ok := g.asnIndex[asn]
	if !ok || (info.OrgName == "" && info.ShortName == "" && info.CountryCode == "") {
		return nil, false
	}
	out := info
	out.ASN = asn
	return &out, true
}

var nonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/3"), // multicast and reserved
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2001:10::/28"),
	netip.MustParsePrefix("3fff::/20"),
}

var ipv6GlobalUnicast = netip.MustParsePrefix("2000::/3")

// isPublicIP reports whether ip is a globally routable address worth a DNS lookup.
func isPublicIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	if addr.Is6() && !ipv6GlobalUnicast.Contains(addr) {
		return false
	}
	for _, p := range nonPublicPrefixes {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}

func originQueryName(ip net.IP) string {
	if ip4 := ip.To4(); ip4 != nil {
		return fmt.Sprintf("%d.%d.%d.%d.origin.asn.cymru.com", ip4[3], ip4[2], ip4[1], ip4[0])
	}
	const hexDigits = "0123456789abcdef"
	ip16 := ip.To16()
	var b strings.Builder
	b.Grow(64 + len("origin6.asn.cymru.com"))
	for i := len(ip16) - 1; i >= 0; i-- {
		b.WriteByte(hexDigits[ip16[i]&0x0f])
		b.WriteByte('.')
		b.WriteByte(hexDigits[ip16[i]>>4])
		b.WriteByte('.')
	}
	b.WriteString("origin6.asn.cymru.com")
	return b.String()
}

func splitCymruRecord(record string) []string {
	fields := strings.Split(strings.Trim(strings.TrimSpace(record), "\""), "|")
	for i := range fields {
		fields[i] = strings.TrimSpace(fields[i])
	}
	return fields
}

// longestOriginASN picks the origin ASN of the most specific prefix among Team Cymru
// origin records ("ASN | prefix | CC | registry | date").
func longestOriginASN(records []string) uint32 {
	var best uint32
	bestLen := -2
	for _, record := range records {
		fields := splitCymruRecord(record)
		asns := strings.Fields(fields[0])
		if len(asns) == 0 {
			continue
		}
		asn, err := strconv.ParseUint(asns[0], 10, 32)
		if err != nil || asn == 0 {
			continue
		}
		prefixLen := -1
		if len(fields) > 1 {
			if p, err := netip.ParsePrefix(fields[1]); err == nil {
				prefixLen = p.Bits()
			}
		}
		if prefixLen > bestLen {
			best, bestLen = uint32(asn), prefixLen
		}
	}
	return best
}

func (g *GeoIPDB) resolveDNS(ctx context.Context, parsed net.IP) (*domain.ASInfo, error) {
	if !isPublicIP(parsed) {
		return &domain.ASInfo{}, nil
	}

	dnsCtx, cancel := context.WithTimeout(ctx, dnsLookupTimeout)
	txtRecords, err := lookupOriginTXT(dnsCtx, originQueryName(parsed))
	cancel()
	if err != nil {
		return nil, err
	}

	asn := longestOriginASN(txtRecords)
	if asn == 0 {
		return &domain.ASInfo{}, nil
	}

	// The origin record's country belongs to the prefix; the AS country and name come
	// only from the AS registry record.
	info := &domain.ASInfo{ASN: asn}
	if idx, ok := g.lookupASNFromIndex(asn); ok {
		info = idx
	}
	if info.CountryCode == "" || !hasASName(info) {
		if reg, err := g.lookupASNRegistry(ctx, asn); err == nil {
			info = mergeASInfoPreferExisting(info, reg)
		}
	}
	return info, nil
}

func (g *GeoIPDB) LookupASByNumber(ctx context.Context, asn uint32) (*domain.ASInfo, error) {
	if asn == 0 {
		return &domain.ASInfo{}, nil
	}
	gen := g.currentGen()
	idx, indexed := g.lookupASNFromIndex(asn)
	if indexed && hasASName(idx) {
		g.applyASNCountryGen(ctx, gen, idx)
		return idx, nil
	}
	info, err := g.lookupASNRegistry(ctx, asn)
	if indexed {
		info, err = mergeASInfoPreferExisting(idx, info), nil
	}
	if err == nil {
		g.rememberASNGen(gen, info)
	}
	return info, err
}

// applyASNCountry sets the registry country of the AS. Query flags use this
// country, not the GeoLite city of the queried IP or of a sample prefix.
func (g *GeoIPDB) applyASNCountryGen(ctx context.Context, gen uint64, info *domain.ASInfo) {
	if info == nil || info.ASN == 0 {
		return
	}
	if strings.TrimSpace(info.CountryCode) != "" {
		if info.FlagEmoji == "" {
			info.FlagEmoji = CountryToFlag(info.CountryCode)
		}
		return
	}
	if idx, ok := g.lookupASNFromIndex(info.ASN); ok && strings.TrimSpace(idx.CountryCode) != "" {
		info.CountryCode = idx.CountryCode
		info.FlagEmoji = idx.FlagEmoji
		if info.FlagEmoji == "" {
			info.FlagEmoji = CountryToFlag(info.CountryCode)
		}
		return
	}
	dnsInfo, err := g.lookupASNRegistry(ctx, info.ASN)
	if err != nil {
		return
	}
	*info = *mergeASInfoPreferExisting(info, dnsInfo)
	// Store the name with the country so LookupASByNumber can answer from memory.
	g.rememberASNGen(gen, info)
}

// lookupASNRegistry queries the Team Cymru AS record and briefly remembers failed or
// incomplete answers so ASNs without a country do not trigger a query on every use.
func (g *GeoIPDB) lookupASNRegistry(ctx context.Context, asn uint32) (*domain.ASInfo, error) {
	g.resolveMu.Lock()
	gen := g.cacheGen
	if miss, ok := g.asnMissCache[asn]; ok {
		if geoNow().Before(miss.expires) {
			g.resolveMu.Unlock()
			info := miss.info
			return &info, miss.err
		}
		delete(g.asnMissCache, asn)
	}
	g.resolveMu.Unlock()

	info, err := g.lookupASByNumberDNS(ctx, asn)
	if ctx.Err() != nil || (err == nil && info.CountryCode != "" && hasASName(info)) {
		return info, err
	}

	g.resolveMu.Lock()
	defer g.resolveMu.Unlock()
	if gen == g.cacheGen {
		if g.asnMissCache == nil || len(g.asnMissCache) >= maxASNMissCacheEntries {
			g.asnMissCache = make(map[uint32]asnMissEntry, 64)
		}
		g.asnMissCache[asn] = asnMissEntry{info: *info, err: err, expires: geoNow().Add(incompleteCacheTTL)}
	}
	return info, err
}

func (g *GeoIPDB) lookupASByNumberDNS(ctx context.Context, asn uint32) (*domain.ASInfo, error) {
	info := &domain.ASInfo{ASN: asn}
	dnsCtx, cancel := context.WithTimeout(ctx, dnsLookupTimeout)
	defer cancel()
	asnQuery := fmt.Sprintf("AS%d.asn.cymru.com", asn)
	txt, err := lookupASNTXT(dnsCtx, asnQuery)
	if err != nil {
		return info, err
	}
	if len(txt) == 0 {
		return info, nil
	}
	country, org := parseCymruASNRecord(txt[0])
	if country == "" {
		country = countryFromOrgSuffix(org)
	}
	country = normalizeCountryCode(country)
	if country != "" {
		info.CountryCode = country
		info.FlagEmoji = CountryToFlag(country)
	}
	if org != "" {
		info.OrgName = org
		info.ShortName = shortenOrgName(org)
	}
	return info, nil
}

// parseCymruASNRecord parses Team Cymru ASN TXT records.
// ARIN format:  "ASN | Prefix | CC | Registry | Date | Name"
// RIPE format:  "ASN | CC | Registry | Date | Name"
func parseCymruASNRecord(record string) (country, org string) {
	fields := splitCymruRecord(record)
	if len(fields) < 2 {
		return "", ""
	}
	// ARIN-style when field 1 looks like a BGP prefix.
	if len(fields) >= 6 && strings.Contains(fields[1], "/") {
		return fields[2], strings.Join(fields[5:], " | ")
	}
	// RIPE-style (and other RIRs without embedded prefix).
	if len(fields) >= 5 {
		return fields[1], strings.Join(fields[4:], " | ")
	}
	return fields[1], ""
}

func countryFromOrgSuffix(org string) string {
	if idx := strings.LastIndex(org, ", "); idx >= 0 {
		return normalizeCountryCode(org[idx+2:])
	}
	return ""
}

func (g *GeoIPDB) Reload() error {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.closeLocked()
	g.enabled = false

	var reloadErr error
	if g.asnPath != "" {
		db, err := geoip2.Open(g.asnPath)
		if err != nil {
			reloadErr = fmt.Errorf("open ASN db: %w", err)
		} else {
			g.asnDB = db
			g.enabled = true
		}
	}
	if g.cityPath != "" {
		db, err := geoip2.Open(g.cityPath)
		if err != nil {
			cityErr := fmt.Errorf("open city db: %w", err)
			if reloadErr != nil {
				reloadErr = fmt.Errorf("%v; %w", reloadErr, cityErr)
			} else {
				reloadErr = cityErr
			}
		} else {
			g.cityDB = db
			g.enabled = true
		}
	}

	g.reloadASNAssetsLocked()
	return reloadErr
}

func asnIndexDir(asnPath, cityPath string) string {
	dbDir := filepath.Dir(asnPath)
	if dbDir == "." {
		dbDir = filepath.Dir(cityPath)
	}
	return dbDir
}

func (g *GeoIPDB) reloadASNAssetsLocked() {
	dir := asnIndexDir(g.asnPath, g.cityPath)
	g.asnIndex = buildASNIndex(dir)
	g.asnNetworkBlocks = buildASNNetworkBlocks(dir)
	g.asnBlockIdx = buildASNBlockIndex(g.asnNetworkBlocks)
	g.generation++

	g.resolveMu.Lock()
	g.cacheGen = g.generation
	g.resolveCache = nil
	g.asnMissCache = nil
	g.resolveMu.Unlock()
}

func (g *GeoIPDB) reloadASNIndex() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.reloadASNAssetsLocked()
}

type GeoCityInfo struct {
	CountryISO  string
	Country     string
	CountryFlag string
	City        string
	Latitude    float64
	Longitude   float64
	TimeZone    string
}

func CountryToFlag(code string) string {
	if len(code) != 2 {
		return ""
	}
	code = strings.ToUpper(code)
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return ""
	}
	return string([]rune{0x1F1E6 + rune(code[0]-'A'), 0x1F1E6 + rune(code[1]-'A')})
}

// shortenOrgName extracts a display-friendly AS organization name.
func shortenOrgName(org string) string {
	org = baseOrgLabel(org)
	if org == "" {
		return org
	}
	if words := strings.Fields(org); len(words) > 1 {
		return words[0]
	}
	return org
}

const tracerouteOrgMaxLen = 20

// FormatTracerouteOrgName returns a compact ISP label for traceroute hop lines:
// up to two name parts, abbreviated when the result would be too long.
func FormatTracerouteOrgName(org string) string {
	org = baseOrgLabel(org)
	if org == "" {
		return org
	}
	words := trimLegalSuffixWords(strings.Fields(org))
	if len(words) == 0 {
		return ""
	}
	if len(words) == 1 {
		return abbreviateTracerouteName(words[0], tracerouteOrgMaxLen)
	}
	name := words[0] + " " + words[1]
	return abbreviateTracerouteName(name, tracerouteOrgMaxLen)
}

func baseOrgLabel(org string) string {
	org = strings.TrimSpace(org)
	if org == "" {
		return org
	}
	if idx := strings.Index(org, " - "); idx > 0 {
		before := strings.TrimSpace(org[:idx])
		after := strings.TrimSpace(org[idx+3:])
		if isASNumberLabel(before) && after != "" {
			org = after
		} else {
			org = before
		}
	}
	if idx := strings.Index(org, ", "); idx > 0 {
		org = strings.TrimSpace(org[:idx])
	}
	return org
}

// isASNumberLabel matches /^AS\d+/i, as the frontend's normalizeOrgForDisplay does.
func isASNumberLabel(s string) bool {
	return len(s) >= 3 && strings.EqualFold(s[:2], "AS") && s[2] >= '0' && s[2] <= '9'
}

var legalOrgSuffixes = map[string]struct{}{
	"inc": {}, "llc": {}, "ltd": {}, "corp": {}, "corporation": {},
	"co": {}, "as": {}, "sa": {}, "gmbh": {}, "ag": {},
	"plc": {}, "limited": {}, "bv": {}, "nv": {}, "spa": {}, "pty": {},
}

func trimLegalSuffixWords(words []string) []string {
	for len(words) > 0 {
		last := strings.ReplaceAll(strings.ToLower(words[len(words)-1]), ".", "")
		if _, ok := legalOrgSuffixes[last]; ok {
			words = words[:len(words)-1]
			continue
		}
		break
	}
	return words
}

// abbreviateTracerouteName shortens name to maxLen runes.
func abbreviateTracerouteName(name string, maxLen int) string {
	if utf8.RuneCountInString(name) <= maxLen {
		return name
	}
	parts := strings.Fields(name)
	if len(parts) >= 2 {
		first, second := parts[0], parts[1]
		firstLen := utf8.RuneCountInString(first)
		if firstLen+1+4 <= maxLen {
			return first + " " + trimToLen(second, maxLen-firstLen-1)
		}
		firstMax := maxLen / 2
		secondMax := maxLen - firstMax - 1
		if secondMax < 3 {
			secondMax = 3
			firstMax = maxLen - 4
		}
		return trimToLen(first, firstMax) + " " + trimToLen(second, secondMax)
	}
	return trimToLen(name, maxLen)
}

// trimToLen cuts s to at most maxLen runes without splitting a UTF-8 sequence.
func trimToLen(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	count := 0
	for i := range s {
		if count == maxLen {
			return s[:i]
		}
		count++
	}
	return s
}
