package geo

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/HopStat/HopStat/internal/domain"
)

const (
	asnBlocksIPv4Name = "GeoLite2-ASN-Blocks-IPv4.csv"
	asnBlocksIPv6Name = "GeoLite2-ASN-Blocks-IPv6.csv"
)

var openBlocksCSV = func(name string) (io.ReadCloser, error) { return os.Open(name) }

// forEachCSVRow visits every well-formed row. Malformed rows are skipped; any other
// read error is fatal, since the reader would keep returning it.
func forEachCSVRow(r *csv.Reader, visit func([]string)) error {
	for {
		row, err := r.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			var parseErr *csv.ParseError
			if errors.As(err, &parseErr) {
				continue
			}
			return fmt.Errorf("read blocks csv: %w", err)
		}
		visit(row)
	}
}

func parseASN(s string) uint32 {
	asn, err := strconv.ParseUint(strings.TrimSpace(s), 10, 32)
	if err != nil {
		return 0
	}
	return uint32(asn)
}

func loadASNIndexFromBlocks(blocksPath string) (map[uint32]domain.ASInfo, error) {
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
	asnIdx, orgIdx := -1, -1
	for i, col := range header {
		switch strings.TrimSpace(col) {
		case "autonomous_system_number":
			asnIdx = i
		case "autonomous_system_organization":
			orgIdx = i
		}
	}
	if asnIdx < 0 || orgIdx < 0 {
		return nil, fmt.Errorf("blocks csv missing required columns")
	}

	out := make(map[uint32]domain.ASInfo)
	err = forEachCSVRow(r, func(row []string) {
		asn := parseASN(row[asnIdx])
		if asn == 0 {
			return
		}
		if _, exists := out[asn]; exists {
			return
		}
		org := strings.TrimSpace(row[orgIdx])
		out[asn] = domain.ASInfo{
			ASN:       asn,
			OrgName:   org,
			ShortName: shortenOrgName(org),
		}
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func buildASNIndex(dbDir string) map[uint32]domain.ASInfo {
	if dbDir == "" {
		return nil
	}

	merged := make(map[uint32]domain.ASInfo)
	for _, name := range []string{asnBlocksIPv4Name, asnBlocksIPv6Name} {
		part, err := loadASNIndexFromBlocks(filepath.Join(dbDir, name))
		if err != nil {
			continue
		}
		for asn, info := range part {
			if _, exists := merged[asn]; !exists {
				merged[asn] = info
			}
		}
	}
	if len(merged) == 0 {
		return nil
	}
	return merged
}
