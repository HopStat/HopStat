package handler

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/HopStat/HopStat/internal/geo"
)

// TestMain answers Team Cymru lookups locally so the tests stay off the network.
func TestMain(m *testing.M) {
	geo.SetTXTLookup(func(_ context.Context, name string) ([]string, error) {
		if asn, ok := strings.CutSuffix(name, ".asn.cymru.com"); ok && strings.HasPrefix(asn, "AS") {
			return []string{strings.TrimPrefix(asn, "AS") + " | TR | ripencc | 2000-01-01 | " + asn + " - Example Net, TR"}, nil
		}
		return nil, nil
	})
	os.Exit(m.Run())
}
