package parser

import (
	"strings"

	"github.com/HopStat/HopStat/internal/domain"
)

type OutputParser interface {
	ParseBGPRoute(raw string) (*domain.BGPResult, error)
	ParsePing(raw string) (*domain.PingResult, error)
	ParseTraceroute(raw string) (*domain.TracerouteResult, error)
}

func GetParser(vendor string) OutputParser {
	switch strings.ToLower(strings.TrimSpace(vendor)) {
	case "cisco", "frr":
		return &CiscoParser{}
	case "juniper":
		return &JuniperParser{}
	case "mikrotik":
		return &MikroTikParser{}
	case "bird":
		return &BirdParser{}
	default:
		return &GenericParser{}
	}
}
