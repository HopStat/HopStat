package geo

import (
	"context"
	"fmt"
	"net"
	"strings"

	"github.com/HopStat/HopStat/internal/domain"
)

type ResolveSource string

const (
	SourceNone   ResolveSource = "none"
	SourceBlocks ResolveSource = "blocks"
	SourceMMDB   ResolveSource = "mmdb"
	SourceDNS    ResolveSource = "dns"
)

type SourceCandidate struct {
	Available bool           `json:"available"`
	Matched   bool           `json:"matched"`
	Skipped   bool           `json:"skipped,omitempty"`
	Network   string         `json:"network,omitempty"`
	Info      *domain.ASInfo `json:"info,omitempty"`
	Error     string         `json:"error,omitempty"`
}

type IPLookupCity struct {
	CountryISO  string  `json:"country_iso,omitempty"`
	Country     string  `json:"country,omitempty"`
	CountryFlag string  `json:"country_flag,omitempty"`
	City        string  `json:"city,omitempty"`
	Latitude    float64 `json:"latitude,omitempty"`
	Longitude   float64 `json:"longitude,omitempty"`
	TimeZone    string  `json:"time_zone,omitempty"`
}

type IPLookupReport struct {
	IP               string          `json:"ip"`
	ChosenSource     ResolveSource   `json:"chosen_source"`
	Result           *domain.ASInfo  `json:"result,omitempty"`
	Blocks           SourceCandidate `json:"blocks"`
	MMDB             SourceCandidate `json:"mmdb"`
	DNS              SourceCandidate `json:"dns"`
	City             *IPLookupCity   `json:"city,omitempty"`
	ASNIndexEnriched bool            `json:"asn_index_enriched"`
	BlocksCSVLoaded  bool            `json:"blocks_csv_loaded"`
	BlocksCSVCount   int             `json:"blocks_csv_count"`
	ASNDBPath        string          `json:"asn_db_path,omitempty"`
	CityDBPath       string          `json:"city_db_path,omitempty"`
	CacheNote        string          `json:"cache_note"`
}

const ipLookupCacheNote = "This report bypasses the per-IP cache. Normal lookups cache each IP for up to 1 hour (1 minute for failed or incomplete results). ASN metadata is stored in memory by ASN number, and ASNs without a registry country are retried after 1 minute."

func cloneASInfo(info *domain.ASInfo) *domain.ASInfo {
	if info == nil {
		return nil
	}
	out := *info
	return &out
}

func cityToLookupCity(c *GeoCityInfo) *IPLookupCity {
	if c == nil {
		return nil
	}
	return &IPLookupCity{
		CountryISO:  c.CountryISO,
		Country:     c.Country,
		CountryFlag: c.CountryFlag,
		City:        c.City,
		Latitude:    c.Latitude,
		Longitude:   c.Longitude,
		TimeZone:    c.TimeZone,
	}
}

func chosenSource(blockOk, mmOk bool, picked, block, mm *domain.ASInfo) ResolveSource {
	if picked == nil || picked.ASN == 0 {
		return SourceNone
	}
	if mmOk && mm != nil && picked.ASN == mm.ASN {
		return SourceMMDB
	}
	if blockOk && block != nil && picked.ASN == block.ASN {
		return SourceBlocks
	}
	return inferChosenSource(blockOk, mmOk, false)
}

var ipLookupChosenSource = chosenSource

func inferChosenSource(blockOk, mmOk, dnsMatched bool) ResolveSource {
	switch {
	case mmOk:
		return SourceMMDB
	case blockOk:
		return SourceBlocks
	case dnsMatched:
		return SourceDNS
	default:
		return SourceNone
	}
}

func (g *GeoIPDB) enrichASInfoGen(ctx context.Context, gen uint64, info *domain.ASInfo) (*domain.ASInfo, bool) {
	if info == nil || info.ASN == 0 {
		return info, false
	}

	out := *info
	indexEnriched := false
	if !hasASName(&out) {
		if idx, ok := g.lookupASNFromIndex(out.ASN); ok {
			out = *mergeASInfoPreferExisting(&out, idx)
			indexEnriched = true
		}
	}
	g.applyASNCountryGen(ctx, gen, &out)
	if !hasASName(&out) {
		if reg, err := g.lookupASNRegistry(ctx, out.ASN); err == nil && hasASName(reg) {
			out = *mergeASInfoPreferExisting(&out, reg)
			g.rememberASNGen(gen, &out)
		}
	}
	return &out, indexEnriched
}

// LookupIP resolves an IP using the same pipeline as traceroute enrichment and
// returns per-source candidates for admin debugging. Does not write to rememberASN.
func (g *GeoIPDB) LookupIP(ctx context.Context, ip string) (*IPLookupReport, error) {
	parsed := net.ParseIP(strings.TrimSpace(ip))
	if parsed == nil {
		return nil, fmt.Errorf("invalid IP: %s", ip)
	}

	g.mu.RLock()
	gen := g.generation
	cityLoaded := g.cityDB != nil
	asnBlockIdx := g.asnBlockIdx
	asnPath := g.asnPath
	cityPath := g.cityPath
	blocksCount := len(g.asnNetworkBlocks)

	var mmdb SourceCandidate
	if g.asnDB != nil {
		mmdb.Available = true
		record, err := lookupASNRecord(g.asnDB, parsed)
		if err != nil {
			mmdb.Error = err.Error()
		} else if mm, ok := lookupMMDBFromRecord(record); ok {
			mmdb.Matched = true
			mmdb.Info = mm
		}
	}
	g.mu.RUnlock()

	report := &IPLookupReport{
		MMDB:            mmdb,
		IP:              parsed.String(),
		ChosenSource:    SourceNone,
		BlocksCSVLoaded: blocksCount > 0,
		BlocksCSVCount:  blocksCount,
		ASNDBPath:       asnPath,
		CityDBPath:      cityPath,
		CacheNote:       ipLookupCacheNote,
	}

	report.Blocks.Available = blocksCount > 0
	if blockInfo, network, blockOk := asnBlockIdx.lookup(parsed); blockOk {
		report.Blocks.Matched = true
		report.Blocks.Network = network
		report.Blocks.Info = cloneASInfo(&blockInfo)
	}

	blockOk := report.Blocks.Matched
	mmOk := report.MMDB.Matched

	var blockInfo domain.ASInfo
	if blockOk {
		blockInfo = *report.Blocks.Info
	}
	picked := pickASNInfo(report.MMDB.Info, mmOk, blockInfo, blockOk)

	report.DNS.Available = isPublicIP(parsed)
	if picked != nil && picked.ASN > 0 {
		report.DNS.Skipped = report.DNS.Available
		report.ChosenSource = ipLookupChosenSource(blockOk, mmOk, picked, report.Blocks.Info, report.MMDB.Info)
		if report.ChosenSource == SourceNone {
			report.ChosenSource = inferChosenSource(blockOk, mmOk, false)
		}
	} else if report.DNS.Available {
		dnsInfo, dnsErr := g.resolveDNS(ctx, parsed)
		if dnsErr != nil {
			report.DNS.Error = dnsErr.Error()
		} else if dnsInfo.ASN > 0 {
			report.DNS.Matched = true
			report.DNS.Info = cloneASInfo(dnsInfo)
			picked = cloneASInfo(report.DNS.Info)
			report.ChosenSource = SourceDNS
		}
	}

	if picked != nil && picked.ASN > 0 {
		enriched, indexUsed := g.enrichASInfoGen(ctx, gen, picked)
		report.Result = enriched
		report.ASNIndexEnriched = indexUsed
	}

	if cityLoaded {
		if city, err := g.LookupCity(parsed.String()); err == nil {
			report.City = cityToLookupCity(city)
		}
	}

	return report, nil
}
