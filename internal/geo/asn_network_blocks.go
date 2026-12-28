package geo

import (
	"encoding/binary"
	"encoding/csv"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"sort"
	"strings"

	"github.com/HopStat/HopStat/internal/domain"
)

type asnNetworkBlock struct {
	network  *net.IPNet
	maskOnes int
	info     domain.ASInfo
}

type ipv4PrefixBucket struct {
	maskOnes int
	mask     uint32
	entries  map[uint32]int
}

type ipv6PrefixBucket struct {
	maskOnes int
	entries  map[[16]byte]int
}

// asnBlockIndex indexes sorted asnNetworkBlocks by prefix length for O(prefix lengths)
// longest-prefix-match lookup instead of scanning all ~650k GeoLite2 CSV blocks linearly.
type asnBlockIndex struct {
	blocks []asnNetworkBlock
	v4     []ipv4PrefixBucket
	v6     []ipv6PrefixBucket
}

func ipv4Mask(ones int) uint32 {
	if ones <= 0 {
		return 0
	}
	return ^uint32(0) << (32 - ones)
}

func buildASNBlockIndex(blocks []asnNetworkBlock) *asnBlockIndex {
	if len(blocks) == 0 {
		return nil
	}
	idx := &asnBlockIndex{blocks: blocks}
	for i, block := range blocks {
		if ip4 := block.network.IP.To4(); ip4 != nil {
			mask := ipv4Mask(block.maskOnes)
			key := binary.BigEndian.Uint32(ip4) & mask
			if n := len(idx.v4); n == 0 || idx.v4[n-1].maskOnes != block.maskOnes {
				idx.v4 = append(idx.v4, ipv4PrefixBucket{
					maskOnes: block.maskOnes,
					mask:     mask,
					entries:  make(map[uint32]int),
				})
			}
			bucket := &idx.v4[len(idx.v4)-1]
			if _, exists := bucket.entries[key]; !exists {
				bucket.entries[key] = i
			}
			continue
		}
		ip16 := block.network.IP.To16()
		addr := netip.AddrFrom16([16]byte(ip16))
		key := netip.PrefixFrom(addr, block.maskOnes).Masked().Addr().As16()
		if n := len(idx.v6); n == 0 || idx.v6[n-1].maskOnes != block.maskOnes {
			idx.v6 = append(idx.v6, ipv6PrefixBucket{
				maskOnes: block.maskOnes,
				entries:  make(map[[16]byte]int),
			})
		}
		bucket := &idx.v6[len(idx.v6)-1]
		if _, exists := bucket.entries[key]; !exists {
			bucket.entries[key] = i
		}
	}
	return idx
}

func (idx *asnBlockIndex) lookup(ip net.IP) (domain.ASInfo, string, bool) {
	if idx == nil || ip == nil {
		return domain.ASInfo{}, "", false
	}
	if ip4 := ip.To4(); ip4 != nil {
		addr := binary.BigEndian.Uint32(ip4)
		for i := range idx.v4 {
			if blockIdx, ok := idx.v4[i].entries[addr&idx.v4[i].mask]; ok {
				b := idx.blocks[blockIdx]
				return b.info, b.network.String(), true
			}
		}
		return domain.ASInfo{}, "", false
	}
	ip16 := ip.To16()
	if ip16 == nil {
		return domain.ASInfo{}, "", false
	}
	addr := netip.AddrFrom16([16]byte(ip16))
	for i := range idx.v6 {
		key := netip.PrefixFrom(addr, idx.v6[i].maskOnes).Masked().Addr().As16()
		if blockIdx, ok := idx.v6[i].entries[key]; ok {
			b := idx.blocks[blockIdx]
			return b.info, b.network.String(), true
		}
	}
	return domain.ASInfo{}, "", false
}

func loadASNNetworkBlocks(blocksPath string) ([]asnNetworkBlock, error) {
	f, err := openBlocksCSV(blocksPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("read blocks header: %w", err)
	}

	networkIdx, asnIdx, orgIdx := -1, -1, -1
	for i, col := range header {
		switch strings.TrimSpace(col) {
		case "network":
			networkIdx = i
		case "autonomous_system_number":
			asnIdx = i
		case "autonomous_system_organization":
			orgIdx = i
		}
	}
	if networkIdx < 0 || asnIdx < 0 {
		return nil, fmt.Errorf("blocks csv missing required columns")
	}

	out := make([]asnNetworkBlock, 0, 4096)
	err = forEachCSVRow(r, func(row []string) {
		_, ipNet, err := net.ParseCIDR(strings.TrimSpace(row[networkIdx]))
		if err != nil {
			return
		}
		asn := parseASN(row[asnIdx])
		if asn == 0 {
			return
		}
		org := ""
		if orgIdx >= 0 {
			org = strings.TrimSpace(row[orgIdx])
		}
		maskOnes, bits := ipNet.Mask.Size()
		if bits == 128 && ipNet.IP.To4() != nil {
			// An IPv4-mapped IPv6 prefix is indexed as IPv4.
			maskOnes = max(maskOnes-96, 0)
			ipNet = &net.IPNet{IP: ipNet.IP.To4(), Mask: net.CIDRMask(maskOnes, 32)}
		}
		out = append(out, asnNetworkBlock{
			network:  ipNet,
			maskOnes: maskOnes,
			info: domain.ASInfo{
				ASN:       asn,
				OrgName:   org,
				ShortName: shortenOrgName(org),
			},
		})
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].maskOnes > out[j].maskOnes
	})
	return out, nil
}

func buildASNNetworkBlocks(dbDir string) []asnNetworkBlock {
	if dbDir == "" {
		return nil
	}
	merged := make([]asnNetworkBlock, 0, 4096)
	for _, name := range []string{asnBlocksIPv4Name, asnBlocksIPv6Name} {
		part, err := loadASNNetworkBlocks(filepath.Join(dbDir, name))
		if err != nil {
			continue
		}
		merged = append(merged, part...)
	}
	if len(merged) == 0 {
		return nil
	}
	sort.Slice(merged, func(i, j int) bool {
		return merged[i].maskOnes > merged[j].maskOnes
	})
	return merged
}

// pickASNInfo prefers the MMDB so a stale CSV sidecar cannot override a newer
// database. The CSV block is the fallback when the MMDB has no match.
func pickASNInfo(mm *domain.ASInfo, mmOk bool, block domain.ASInfo, blockOk bool) *domain.ASInfo {
	if mmOk && mm != nil && mm.ASN > 0 {
		if blockOk && block.ASN == mm.ASN && !hasASName(mm) {
			return mergeASInfoPreferExisting(mm, &block)
		}
		return mm
	}
	if blockOk && block.ASN > 0 {
		out := block
		return &out
	}
	return nil
}

func mergeASInfoPreferExisting(base, fallback *domain.ASInfo) *domain.ASInfo {
	if base == nil {
		return fallback
	}
	if fallback == nil {
		return base
	}
	out := *base
	if out.ASN == 0 {
		out.ASN = fallback.ASN
	}
	if strings.TrimSpace(out.OrgName) == "" {
		out.OrgName = fallback.OrgName
	}
	if strings.TrimSpace(out.ShortName) == "" {
		out.ShortName = fallback.ShortName
	}
	if strings.TrimSpace(out.CountryCode) == "" {
		out.CountryCode = fallback.CountryCode
	}
	if out.FlagEmoji == "" {
		out.FlagEmoji = fallback.FlagEmoji
	}
	return &out
}
