package parser

import (
	"regexp"
	"strings"

	"github.com/HopStat/HopStat/internal/domain"
)

type JuniperParser struct{}

var (
	// juniperBriefRe matches the route header of `show route`: "*[BGP/170] 1d 02:03:04, ...".
	juniperBriefRe = regexp.MustCompile(`([*+-]?)\[([A-Za-z0-9-]+)/\d+\]`)
	// juniperDetailRe matches the route header of `show route detail`: "*BGP    Preference: 170/-101".
	juniperDetailRe = regexp.MustCompile(`^([*+-]?)([A-Za-z0-9-]+)\s+Preference:`)
	juniperLPRe     = regexp.MustCompile(`(?i)localpref:? (\d+)`)
	juniperMEDRe    = regexp.MustCompile(`\b(?:MED|Metric:) (\d+)`)
	juniperFromRe   = regexp.MustCompile(`\bfrom (\S+)`)
)

func (p *JuniperParser) ParseBGPRoute(raw string) (*domain.BGPResult, error) {
	result := &domain.BGPResult{Raw: raw}
	if containsNoRoute(raw) {
		return result, nil
	}

	var prefix string
	var current *domain.BGPRoute
	add := func(r domain.BGPRoute) {
		result.Routes = append(result.Routes, r)
		current = &result.Routes[len(result.Routes)-1]
	}

	for _, line := range rawLines(raw) {
		line = strings.TrimSpace(line)
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if isPrefix(fields[0]) {
			prefix = fields[0]
		}

		switch {
		case prefix != "" && juniperBriefRe.MatchString(line):
			m := juniperBriefRe.FindStringSubmatch(line)
			r := domain.BGPRoute{Prefix: prefix, Protocol: m[2], Best: m[1] == "*" || m[1] == "+"}
			applyJuniperMetrics(&r, line)
			if f := juniperFromRe.FindStringSubmatch(line); f != nil {
				r.NextHop = f[1]
			}
			add(r)
		case prefix != "" && juniperDetailRe.MatchString(line):
			m := juniperDetailRe.FindStringSubmatch(line)
			add(domain.BGPRoute{Prefix: prefix, Protocol: m[2], Best: m[1] == "*" || m[1] == "+"})
		case strings.HasPrefix(line, "*"):
			if r := parseJuniperSingleLine(fields); r != nil {
				add(*r)
			}
		case current != nil:
			applyJuniperDetail(current, line, fields)
		}
	}

	return result, nil
}

func applyJuniperMetrics(r *domain.BGPRoute, line string) {
	if m := juniperLPRe.FindStringSubmatch(line); m != nil {
		r.LocalPref = parseUint32(m[1])
	}
	if m := juniperMEDRe.FindStringSubmatch(line); m != nil {
		r.MED = parseUint32(m[1])
	}
}

func applyJuniperDetail(r *domain.BGPRoute, line string, fields []string) {
	applyJuniperMetrics(r, line)
	switch {
	case strings.HasPrefix(line, "AS path:"):
		value := strings.TrimSpace(strings.TrimPrefix(line, "AS path:"))
		value, _, _ = strings.Cut(value, ",")
		parts := strings.Fields(value)
		if n := len(parts); n > 0 && isBGPOriginToken(parts[n-1]) {
			r.Origin = normalizeBGPOrigin(parts[n-1])
			parts = parts[:n-1]
		}
		r.ASPath = parseASPath(strings.Join(parts, " "))
	case strings.HasPrefix(line, "Communities:"):
		r.Communities = append(r.Communities, parseCommunities(strings.TrimPrefix(line, "Communities:"))...)
	case strings.HasPrefix(line, "Protocol next hop:"):
		r.NextHop = fields[len(fields)-1]
	case strings.HasPrefix(line, "Next hop:") && len(fields) > 2 && r.NextHop == "":
		r.NextHop = fields[2]
	default:
		for i, f := range fields[:len(fields)-1] {
			if f == "to" && isIP(fields[i+1]) {
				if r.NextHop == "" {
					r.NextHop = fields[i+1]
				}
				return
			}
		}
	}
}

func parseJuniperSingleLine(fields []string) *domain.BGPRoute {
	if len(fields) < 2 {
		return nil
	}
	route := &domain.BGPRoute{Best: true}
	for i, f := range fields {
		if isPrefix(f) {
			route.Prefix = f
		}
		if i > 0 && fields[i-1] == "to" {
			route.NextHop = f
		}
		if f == "IGP" || f == "EGP" || f == "Incomplete" {
			route.Origin = f
		}
	}
	if route.Prefix == "" {
		return nil
	}
	return route
}

func (p *JuniperParser) ParsePing(raw string) (*domain.PingResult, error) {
	return parsePingGeneric(raw)
}

func (p *JuniperParser) ParseTraceroute(raw string) (*domain.TracerouteResult, error) {
	return parseTracerouteGeneric(raw)
}
