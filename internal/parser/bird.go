package parser

import (
	"regexp"
	"strings"

	"github.com/HopStat/HopStat/internal/domain"
)

type BirdParser struct{}

var (
	// birdOriginRe matches the trailing "[AS15169i]" or "[i]" summary of a BIRD route.
	birdOriginRe  = regexp.MustCompile(`\[(?:AS(\d+))?([ie?l]?)\]\s*$`)
	birdParenAS   = regexp.MustCompile(`\(AS(\d+)\)`)
	birdParenComm = regexp.MustCompile(`\((\d+:\d+(?::\d+)?)\)`)
	// birdHeaderRe matches the "[protocol timestamp]" block of a birdc route line.
	birdHeaderRe = regexp.MustCompile(`\[[^\s\]]+\s+[^\]]+\]`)
)

// birdRouteStarts are the words that follow the prefix column: the next-hop keywords
// of BIRD 1.x and the route kinds of BIRD 2.x/3.x.
var birdRouteStarts = map[string]bool{
	"via":         true,
	"dev":         true,
	"on":          true,
	"unicast":     true,
	"blackhole":   true,
	"unreachable": true,
	"prohibit":    true,
	"prohibited":  true,
	"recursive":   true,
	"multipath":   true,
	"device":      true,
}

func (p *BirdParser) ParseBGPRoute(raw string) (*domain.BGPResult, error) {
	return parseBird(raw, false), nil
}

// ParseBirdBGPOnly reads birdc output and drops routes that are not BGP routes, such
// as the static, device and kernel routes `show route for` also lists.
func ParseBirdBGPOnly(raw string) *domain.BGPResult {
	return parseBird(raw, true)
}

func parseBird(raw string, bgpOnly bool) *domain.BGPResult {
	result := &domain.BGPResult{Raw: raw}
	if containsNoRoute(raw) {
		return result
	}

	var prefix string
	var current *domain.BGPRoute
	var hasBGPAttr []bool
	inCommunities := false
	for _, line := range rawLines(raw) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if current != nil {
			// BIRD wraps long community lists onto further lines.
			if inCommunities && strings.HasPrefix(trimmed, "(") && birdTupleRe.MatchString(trimmed) {
				current.Communities = append(current.Communities, parseCommunities(trimmed)...)
				continue
			}
			if applyBirdAttribute(current, trimmed) {
				key, _, _ := strings.Cut(trimmed, ":")
				key = strings.ToLower(key)
				inCommunities = isBirdCommunityKey(key)
				if strings.HasPrefix(key, "bgp.") || strings.HasPrefix(key, "bgp_") {
					hasBGPAttr[len(hasBGPAttr)-1] = true
				}
				continue
			}
		}
		inCommunities = false
		route, next := parseBirdRouteLine(line, prefix)
		prefix = next
		if route != nil {
			result.Routes = append(result.Routes, *route)
			hasBGPAttr = append(hasBGPAttr, false)
			current = &result.Routes[len(result.Routes)-1]
		} else if birdHeaderRe.MatchString(trimmed) {
			// An unrecognized route must not lend its attributes to the previous one.
			current = nil
		}
	}

	if bgpOnly {
		kept := result.Routes[:0]
		for i, r := range result.Routes {
			if isBirdBGPRoute(r, hasBGPAttr[i]) {
				kept = append(kept, r)
			}
		}
		result.Routes = kept
	}
	return result
}

func isBirdBGPRoute(r domain.BGPRoute, hasBGPAttr bool) bool {
	if hasBGPAttr || strings.EqualFold(r.Protocol, "BGP") {
		return true
	}
	// Without a protocol line, fall back to the BGP data the route line itself carries.
	return r.Protocol == "" && (len(r.ASPath) > 0 || r.Origin != "" || r.LocalPref > 0 || len(r.Communities) > 0)
}

func isBirdCommunityKey(key string) bool {
	switch key {
	case "bgp.community", "bgp_community", "bgp.large_community", "bgp_large_community":
		return true
	}
	return false
}

// applyBirdAttribute folds a detail line of the current route into it. It reports
// whether the line belonged to that route.
func applyBirdAttribute(route *domain.BGPRoute, line string) bool {
	fields := strings.Fields(line)
	switch fields[0] {
	case "via":
		// BIRD 2.x prints the next hop on its own line; BIRD 1.x starts a
		// continuation route with "via" and follows it with the [protocol ...] block.
		if strings.Contains(line, "[") || len(fields) < 2 {
			return false
		}
		if route.NextHop == "" {
			route.NextHop = fields[1]
		}
		return true
	case "dev", "on":
		return !strings.Contains(line, "[")
	}

	key, value, ok := strings.Cut(line, ":")
	if !ok {
		return false
	}
	value = strings.TrimSpace(value)
	switch strings.ToLower(key) {
	case "type", "source":
		if f := strings.Fields(value); len(f) > 0 {
			route.Protocol = f[0]
		}
	case "bgp.origin", "bgp_origin":
		route.Origin = normalizeBGPOrigin(value)
	case "bgp.as_path", "bgp_path":
		route.ASPath = parseASPath(value)
	case "bgp.next_hop", "bgp_next_hop":
		if f := strings.Fields(value); len(f) > 0 {
			route.NextHop = f[0]
		}
	case "bgp.local_pref", "bgp_local_pref":
		route.LocalPref = parseUint32(value)
	case "bgp.med", "bgp_med":
		route.MED = parseUint32(value)
	case "bgp.community", "bgp_community", "bgp.large_community", "bgp_large_community":
		route.Communities = append(route.Communities, parseCommunities(value)...)
	default:
		// Any other attribute line (BGP.aggregator, Kernel.pref, ...) is detail.
		return !strings.Contains(key, " ") && !isPrefix(fields[0]) && !isIP(fields[0])
	}
	return true
}

func parseBirdRouteLine(line, currentPrefix string) (*domain.BGPRoute, string) {
	trimmed := strings.TrimLeft(line, " \t")
	best := false
	for len(trimmed) > 0 && (trimmed[0] == '*' || trimmed[0] == '>') {
		best = true
		trimmed = strings.TrimLeft(trimmed[1:], " \t")
	}

	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return nil, currentPrefix
	}

	prefix := currentPrefix
	if isPrefix(fields[0]) {
		prefix = fields[0]
		fields = fields[1:]
	}
	if prefix == "" || len(fields) == 0 {
		return nil, prefix
	}

	if route := parseBirdNativeRoute(trimmed, fields, prefix); route != nil {
		return route, prefix
	}
	if route := parseBirdVerboseRoute(trimmed, prefix, best); route != nil {
		return route, prefix
	}
	return parseBirdTabularFields(fields, prefix, best), prefix
}

// parseBirdNativeRoute reads a real birdc route line:
//
//	BIRD 1.x: 8.8.8.0/24 via 192.0.2.1 on eth0 [up 2024-01-01] * (100) [AS15169i]
//	BIRD 2.x: 8.8.8.0/24 unicast [up 2024-01-01] * (100) [AS15169i]
func parseBirdNativeRoute(line string, fields []string, prefix string) *domain.BGPRoute {
	if !birdRouteStarts[fields[0]] {
		return nil
	}
	_, after, ok := strings.Cut(line, "[")
	if !ok {
		return nil
	}
	protoBlock, rest, ok := strings.Cut(after, "]")
	proto := strings.Fields(protoBlock)
	// The protocol block is "[name timestamp ...]"; a lone "[AS15169]" is not one.
	if !ok || len(proto) < 2 {
		return nil
	}

	route := &domain.BGPRoute{Prefix: prefix}
	if fields[0] == "via" {
		route.NextHop = fields[1]
	}
	for _, f := range strings.Fields(rest) {
		if f == "*" {
			route.Best = true
			break
		}
	}
	if m := birdOriginRe.FindStringSubmatch(rest); m != nil {
		if m[1] != "" {
			route.ASPath = []uint32{parseUint32(m[1])}
		}
		if m[2] != "" && m[2] != "l" {
			route.Origin = normalizeBGPOrigin(m[2])
		}
	}
	return route
}

func parseBirdVerboseRoute(line, prefix string, best bool) *domain.BGPRoute {
	if !strings.Contains(line, " via ") && !birdParenAS.MatchString(line) {
		return nil
	}

	route := &domain.BGPRoute{Prefix: prefix, Best: best}
	fields := strings.Fields(line)
	for i, f := range fields {
		if f == "via" && i+1 < len(fields) {
			route.NextHop = strings.TrimSuffix(fields[i+1], ",")
		}
		if f == "*" {
			route.Best = true
		}
		if strings.HasPrefix(f, "[AS") {
			if m := birdOriginRe.FindStringSubmatch(f); m != nil {
				route.ASPath = append(route.ASPath, parseUint32(m[1]))
				if m[2] != "" && m[2] != "l" {
					route.Origin = normalizeBGPOrigin(m[2])
				}
			}
		}
	}
	for _, m := range birdParenAS.FindAllStringSubmatch(line, -1) {
		route.ASPath = append(route.ASPath, parseUint32(m[1]))
	}
	for _, m := range birdParenComm.FindAllStringSubmatch(line, -1) {
		route.Communities = append(route.Communities, m[1])
	}

	if route.NextHop == "" && len(route.ASPath) == 0 && len(route.Communities) == 0 {
		return nil
	}
	return route
}

func parseBirdTabularFields(fields []string, prefix string, best bool) *domain.BGPRoute {
	if len(fields) == 0 {
		return nil
	}

	route := &domain.BGPRoute{Prefix: prefix, Best: best}
	idx := 0
	if isIP(fields[0]) {
		route.NextHop = fields[0]
		idx = 1
	} else if !isNumber(fields[0]) {
		return nil
	}

	for idx < len(fields) {
		field := fields[idx]
		if isBGPOriginToken(field) {
			route.Origin = normalizeBGPOrigin(field)
			break
		}
		if isNumber(field) {
			if route.NextHop != "" && idx == 1 {
				route.LocalPref = parseUint32(field)
			} else {
				route.ASPath = append(route.ASPath, parseUint32(field))
			}
		}
		idx++
	}
	return route
}

func (p *BirdParser) ParsePing(raw string) (*domain.PingResult, error) {
	return parsePingGeneric(raw)
}

func (p *BirdParser) ParseTraceroute(raw string) (*domain.TracerouteResult, error) {
	return parseTracerouteGeneric(raw)
}
