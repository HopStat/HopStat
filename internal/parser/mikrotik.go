package parser

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/HopStat/HopStat/internal/domain"
)

type MikroTikParser struct{}

var (
	mikrotikKVRe   = regexp.MustCompile(`([a-z0-9.-]+)=("[^"]*"|\S+)`)
	mikrotikTimeRe = regexp.MustCompile(`(\d+(?:\.\d+)?)(ms|us|s)`)
)

func (p *MikroTikParser) ParseBGPRoute(raw string) (*domain.BGPResult, error) {
	if strings.Contains(raw, "dst-address=") {
		return &domain.BGPResult{Raw: raw, Routes: parseMikroTikDetail(raw)}, nil
	}
	if strings.Contains(raw, "DST-ADDRESS") {
		return &domain.BGPResult{Raw: raw, Routes: parseMikroTikTable(raw)}, nil
	}
	return parseBGPRouteGeneric(raw)
}

func parseMikroTikDetail(raw string) []domain.BGPRoute {
	var routes []domain.BGPRoute
	current := -1
	for _, line := range rawLines(raw) {
		if idx := strings.Index(line, "dst-address="); idx >= 0 {
			flags := line[:idx]
			routes = append(routes, domain.BGPRoute{Best: strings.Contains(flags, "A")})
			current = len(routes) - 1
		}
		if current < 0 {
			continue
		}
		r := &routes[current]
		for _, kv := range mikrotikKVRe.FindAllStringSubmatch(line, -1) {
			key := strings.ReplaceAll(kv[1], ".", "-")
			value := strings.Trim(kv[2], `"`)
			switch key {
			case "dst-address":
				r.Prefix = value
			case "gateway":
				r.NextHop, _, _ = strings.Cut(value, "%")
			case "bgp-as-path":
				r.ASPath = parseASPath(value)
			case "bgp-origin":
				r.Origin = normalizeBGPOrigin(value)
			case "bgp-local-pref":
				r.LocalPref = parseUint32(value)
			case "bgp-med":
				r.MED = parseUint32(value)
			case "bgp-communities", "bgp-large-communities":
				r.Communities = append(r.Communities, parseCommunities(value)...)
			}
		}
	}
	return routes
}

func parseMikroTikTable(raw string) []domain.BGPRoute {
	var routes []domain.BGPRoute
	for _, line := range rawLines(raw) {
		fields := strings.Fields(line)
		for i, f := range fields {
			if !isPrefix(f) || i+1 >= len(fields) {
				continue
			}
			hop, _, _ := strings.Cut(fields[i+1], "%")
			flags := strings.Join(fields[:i], "")
			routes = append(routes, domain.BGPRoute{Prefix: f, NextHop: hop, Best: strings.Contains(flags, "A")})
			break
		}
	}
	return routes
}

// mikrotikMillis reads a RouterOS duration such as "4ms123us" in milliseconds.
func mikrotikMillis(s string) (float64, bool) {
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		return v, true
	}
	matches := mikrotikTimeRe.FindAllStringSubmatch(s, -1)
	if len(matches) == 0 {
		return 0, false
	}
	total := 0.0
	for _, m := range matches {
		v, _ := strconv.ParseFloat(m[1], 64)
		switch m[2] {
		case "s":
			total += v * 1000
		case "us":
			total += v / 1000
		default:
			total += v
		}
	}
	return total, true
}

func (p *MikroTikParser) ParsePing(raw string) (*domain.PingResult, error) {
	if strings.Contains(raw, "icmp_seq=") || (strings.Contains(raw, "packets transmitted,") && !strings.Contains(raw, "seq=")) {
		return parsePingGeneric(raw)
	}

	result := &domain.PingResult{Raw: raw}
	var rtts []float64
	haveSummary, haveRTT := false, false
	table := false

	for _, line := range splitLines(raw) {
		line = strings.TrimSpace(line)
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}

		if strings.HasPrefix(line, "SEQ") && strings.Contains(line, "HOST") {
			table = true
			continue
		}
		if table && len(fields) >= 2 && isNumber(fields[0]) {
			result.PacketsSent++
			for _, f := range fields[2:] {
				if strings.HasSuffix(f, "s") {
					if t, ok := mikrotikMillis(f); ok {
						rtts = append(rtts, t)
						result.PacketsRecv++
						break
					}
				}
			}
			continue
		}

		if strings.Contains(line, "seq=") {
			result.PacketsSent++
			for _, f := range fields {
				if value, ok := strings.CutPrefix(f, "time="); ok {
					if t, ok := mikrotikMillis(value); ok {
						rtts = append(rtts, t)
						result.PacketsRecv++
					}
				}
			}
		}

		if strings.Contains(line, "sent=") {
			haveSummary = true
			for _, kv := range mikrotikKVRe.FindAllStringSubmatch(line, -1) {
				switch kv[1] {
				case "sent":
					result.PacketsSent, _ = strconv.Atoi(kv[2])
				case "received":
					result.PacketsRecv, _ = strconv.Atoi(kv[2])
				case "packet-loss":
					result.PacketLoss, _ = strconv.ParseFloat(strings.TrimSuffix(kv[2], "%"), 64)
				case "min-rtt":
					result.MinRTT, haveRTT = mikrotikMillis(kv[2])
				case "avg-rtt":
					result.AvgRTT, _ = mikrotikMillis(kv[2])
				case "max-rtt":
					result.MaxRTT, _ = mikrotikMillis(kv[2])
				}
			}
		}

		if strings.Contains(line, "packets transmitted") {
			haveSummary = true
			normalized := strings.Fields(strings.ReplaceAll(line, ",", ""))
			for i, f := range normalized {
				if i == 0 {
					continue
				}
				prev := normalized[i-1]
				if (prev == "packets" || prev == "packet") && i >= 2 {
					prev = normalized[i-2]
				}
				switch f {
				case "transmitted":
					if n, err := strconv.Atoi(prev); err == nil {
						result.PacketsSent = n
					}
				case "received":
					if n, err := strconv.Atoi(prev); err == nil {
						result.PacketsRecv = n
					}
				case "loss":
					result.PacketLoss, _ = strconv.ParseFloat(strings.TrimSuffix(prev, "%"), 64)
				}
			}
		}
		if strings.Contains(line, "min/avg/max") {
			if idx := strings.Index(line, "="); idx != -1 {
				stats := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line[idx+1:]), "ms"))
				parts := strings.Split(stats, "/")
				if len(parts) >= 3 {
					haveRTT = true
					result.MinRTT, _ = strconv.ParseFloat(parts[0], 64)
					result.AvgRTT, _ = strconv.ParseFloat(parts[1], 64)
					result.MaxRTT, _ = strconv.ParseFloat(parts[2], 64)
				}
			}
		}
	}

	if !haveRTT && len(rtts) > 0 {
		r := &domain.PingResult{}
		(&pingReplies{rtts: rtts}).fill(r, false, false, true)
		result.MinRTT, result.AvgRTT, result.MaxRTT = r.MinRTT, r.AvgRTT, r.MaxRTT
	}
	if result.PacketsSent > 0 && result.PacketsRecv < result.PacketsSent && (result.PacketLoss == 0 || !haveSummary) {
		result.PacketLoss = float64(result.PacketsSent-result.PacketsRecv) / float64(result.PacketsSent) * 100
	}

	return result, nil
}

func (p *MikroTikParser) ParseTraceroute(raw string) (*domain.TracerouteResult, error) {
	return parseTracerouteGeneric(raw)
}
