package parser

import (
	"regexp"
	"strings"

	"github.com/HopStat/HopStat/internal/domain"
)

type CiscoParser struct{}

const ciscoDetailHeader = "BGP routing table entry for "

var (
	// The separator keeps "aigp-metric" from being read as MED.
	ciscoMetricRe    = regexp.MustCompile(`(?:^|[,\s])metric (\d+)`)
	ciscoLocalPrefRe = regexp.MustCompile(`\blocalpref (\d+)`)
	ciscoBestRe      = regexp.MustCompile(`\bbest\b`)
)

// ciscoStatusCodes are the status and origin markers printed left of the network column.
const ciscoStatusCodes = " *>=sdhriSRNVI"

func (p *CiscoParser) ParseBGPRoute(raw string) (*domain.BGPResult, error) {
	result := &domain.BGPResult{Raw: raw}
	if containsNoRoute(raw) {
		return result, nil
	}
	lines := rawLines(raw)
	if strings.Contains(raw, ciscoDetailHeader) {
		result.Routes = parseCiscoDetail(lines)
	} else {
		result.Routes = parseCiscoTable(lines)
	}
	return result, nil
}

// parseCiscoDetail reads the per-prefix view printed by `show ip bgp <prefix>`.
func parseCiscoDetail(lines []string) []domain.BGPRoute {
	var routes []domain.BGPRoute
	var prefix string
	var pendingPath []uint32
	havePath := false
	current := -1

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(trimmed, ciscoDetailHeader); ok {
			prefix, _, _ = strings.Cut(strings.TrimSpace(rest), ",")
			prefix, _, _ = strings.Cut(prefix, " ")
			havePath, current = false, -1
			continue
		}
		if prefix == "" {
			continue
		}

		fields := strings.Fields(trimmed)
		// FRR may annotate the next hop as "192.0.2.1(hostname)".
		nextHop, _, _ := strings.Cut(fields[0], "(")
		switch {
		case isCiscoASPathLine(trimmed):
			pendingPath = nil
			if !strings.HasPrefix(trimmed, "Local") {
				pathPart, _, _ := strings.Cut(trimmed, ", ")
				pendingPath = parseASPath(pathPart)
			}
			havePath, current = true, -1
		case havePath && isIP(nextHop) && strings.Contains(trimmed, " from "):
			routes = append(routes, domain.BGPRoute{Prefix: prefix, NextHop: nextHop, ASPath: pendingPath})
			current = len(routes) - 1
			havePath = false
		case current < 0:
		case strings.HasPrefix(trimmed, "Origin "):
			r := &routes[current]
			r.Origin = normalizeBGPOrigin(strings.TrimSuffix(fields[1], ","))
			if m := ciscoMetricRe.FindStringSubmatch(trimmed); m != nil {
				r.MED = parseUint32(m[1])
			}
			if m := ciscoLocalPrefRe.FindStringSubmatch(trimmed); m != nil {
				r.LocalPref = parseUint32(m[1])
			}
			r.Best = ciscoBestRe.MatchString(trimmed)
		case strings.HasPrefix(trimmed, "Community:"):
			_, value, _ := strings.Cut(trimmed, ":")
			routes[current].Communities = append(routes[current].Communities, parseNamedCommunities(value)...)
		case strings.HasPrefix(trimmed, "Large Community:"):
			_, value, _ := strings.Cut(trimmed, ":")
			routes[current].Communities = append(routes[current].Communities, parseCommunities(value)...)
		}
	}
	return routes
}

// isCiscoASPathLine reports whether line is the AS path that opens each path entry.
func isCiscoASPathLine(line string) bool {
	if line == "Local" || strings.HasPrefix(line, "Local,") {
		return true
	}
	pathPart, _, _ := strings.Cut(line, ", ")
	fields := strings.Fields(pathPart)
	if len(fields) == 0 {
		return false
	}
	for _, f := range fields {
		if len(parseASPath(f)) == 0 || strings.Trim(f, "0123456789{}(),") != "" {
			return false
		}
	}
	return true
}

type ciscoColumns struct {
	network, nextHop, metric, locPrf, weight int
}

type ciscoToken struct {
	text string
	end  int
}

func tokenize(line string) []ciscoToken {
	var tokens []ciscoToken
	for i := 0; i < len(line); {
		if line[i] == ' ' || line[i] == '\t' {
			i++
			continue
		}
		j := i
		for j < len(line) && line[j] != ' ' && line[j] != '\t' {
			j++
		}
		tokens = append(tokens, ciscoToken{line[i:j], j})
		i = j
	}
	return tokens
}

func parseCiscoHeader(line string) (ciscoColumns, bool) {
	n, h := strings.Index(line, "Network"), strings.Index(line, "Next Hop")
	m, l, w := strings.Index(line, "Metric"), strings.Index(line, "LocPrf"), strings.Index(line, "Weight")
	if n < 0 || h < 0 || m < 0 || l < 0 || w < 0 {
		return ciscoColumns{}, false
	}
	return ciscoColumns{network: n, nextHop: h, metric: m + len("Metric"), locPrf: l + len("LocPrf"), weight: w + len("Weight")}, true
}

// splitCiscoRow separates the status codes from the address that starts a table row.
func splitCiscoRow(line string) (string, []ciscoToken, bool) {
	tokens := tokenize(line)
	if len(tokens) == 0 {
		return "", nil, false
	}
	head := tokens[0].text
	start := tokens[0].end - len(head)
	if start > 4 && strings.TrimSpace(line[:start]) == "" {
		// Continuation rows may be indented all the way to the next-hop column.
		if isIP(head) {
			return "", tokens, true
		}
		return "", nil, false
	}
	if strings.Trim(head, ciscoStatusCodes) == "" && len(tokens) > 1 {
		return head, tokens[1:], true
	}
	// Codes glued to the address, as in "*>i10.0.0.0/8".
	for k := 0; k <= 3 && k < len(head); k++ {
		addr := head[k:]
		if isPrefix(addr) || isIP(addr) {
			tokens[0].text = addr
			return head[:k], tokens, true
		}
		if !strings.ContainsRune(ciscoStatusCodes, rune(head[k])) {
			break
		}
	}
	return "", nil, false
}

// parseCiscoTable reads the summary table printed by `show ip bgp`.
func parseCiscoTable(lines []string) []domain.BGPRoute {
	var routes []domain.BGPRoute
	var cols ciscoColumns
	haveCols := false
	var prefix string

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if c, ok := parseCiscoHeader(line); ok {
			cols, haveCols = c, true
			continue
		}
		flags, tokens, ok := splitCiscoRow(line)
		if !ok || (flags == "" && !haveCols) {
			continue
		}

		first := tokens[0]
		switch {
		case isPrefix(first.text):
			prefix = first.text
			tokens = tokens[1:]
		case haveCols && isIP(first.text) && first.end-len(first.text) < cols.nextHop:
			// Cisco omits the mask of classful networks.
			prefix = first.text
			tokens = tokens[1:]
		case prefix != "" && isIP(first.text):
		default:
			continue
		}

		// A long prefix pushes the next hop onto the following line.
		if len(tokens) == 0 && i+1 < len(lines) {
			next := tokenize(lines[i+1])
			if len(next) > 0 && isIP(next[0].text) {
				tokens = next
				i++
			}
		}
		if len(tokens) == 0 || !isIP(tokens[0].text) {
			continue
		}

		route := domain.BGPRoute{Prefix: prefix, NextHop: tokens[0].text, Best: strings.Contains(flags, ">")}
		rest := tokens[1:]
		// FRR may print an interface or "@vrf" annotation after the next hop.
		for len(rest) > 0 && !isNumber(rest[0].text) && !isBGPOriginToken(rest[0].text) {
			rest = rest[1:]
		}

		end := 0
		for end < len(rest) && !isBGPOriginToken(rest[end].text) {
			end++
		}
		if end < len(rest) {
			route.Origin = normalizeBGPOrigin(rest[end].text)
			for _, t := range rest[end+1:] {
				route.Communities = append(route.Communities, parseCommunities(t.text)...)
			}
		}

		var parts []string
		for _, t := range assignCiscoColumns(&route, rest[:end], cols, haveCols) {
			parts = append(parts, t.text)
		}
		route.ASPath = parseASPath(strings.Join(parts, " "))
		routes = append(routes, route)
	}
	return routes
}

func near(a, b int) bool {
	return a-b <= 1 && b-a <= 1
}

// assignCiscoColumns fills MED and LocalPref and returns the tokens of the AS path.
func assignCiscoColumns(route *domain.BGPRoute, nums []ciscoToken, cols ciscoColumns, haveCols bool) []ciscoToken {
	if haveCols {
		for k, t := range nums {
			if near(t.end, cols.weight) {
				for _, c := range nums[:k] {
					switch {
					case near(c.end, cols.metric):
						route.MED = parseUint32(c.text)
					case near(c.end, cols.locPrf):
						route.LocalPref = parseUint32(c.text)
					}
				}
				return nums[k+1:]
			}
		}
	}

	// Without aligned columns, read the fixed fields by position. Weight is always
	// printed; Metric and LocPrf may be blank.
	switch {
	case len(nums) >= 3:
		route.MED = parseUint32(nums[0].text)
		route.LocalPref = parseUint32(nums[1].text)
		return nums[3:]
	case len(nums) == 2:
		route.MED = parseUint32(nums[0].text)
	}
	return nil
}

func (p *CiscoParser) ParsePing(raw string) (*domain.PingResult, error) {
	return parsePingGeneric(raw)
}

func (p *CiscoParser) ParseTraceroute(raw string) (*domain.TracerouteResult, error) {
	return parseTracerouteGeneric(raw)
}
