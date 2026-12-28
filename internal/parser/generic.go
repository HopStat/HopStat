package parser

import (
	"net"
	"regexp"
	"strconv"
	"strings"

	"github.com/HopStat/HopStat/internal/domain"
)

func splitLines(s string) []string {
	return strings.Split(strings.TrimSpace(s), "\n")
}

func containsNoRoute(s string) bool {
	noRouteIndicators := []string{
		"no route",
		"not in table",
		"no such network",
		"% network not in",
	}
	s = strings.ToLower(s)
	for _, indicator := range noRouteIndicators {
		if strings.Contains(s, indicator) {
			return true
		}
	}
	return false
}

func parseBGPLine(line string) *domain.BGPRoute {
	// A BGP table marks the selected path with "*" and prints every other path indented,
	// so indentation is part of the route's own syntax and has to be inspected before the
	// line is trimmed. The CIDR check below is what rejects non-route lines.
	if strings.TrimSpace(line) == "" {
		return nil
	}
	indented := line != strings.TrimLeft(line, " \t")
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "*") && !indented {
		return nil
	}

	route := &domain.BGPRoute{}

	fields := strings.Fields(line)
	if len(fields) < 2 {
		return nil
	}

	prefix := fields[0]
	prefix = strings.TrimPrefix(prefix, "*>")
	prefix = strings.TrimPrefix(prefix, "*")
	if strings.HasPrefix(prefix, "i") || strings.HasPrefix(prefix, "e") || strings.HasPrefix(prefix, "?") {
		if len(fields) < 3 {
			return nil
		}
		prefix = fields[1]
		route.Origin = fields[len(fields)-1]
	}

	if _, _, err := net.ParseCIDR(prefix); err != nil {
		return nil
	}
	route.Prefix = prefix
	route.Best = strings.HasPrefix(line, "*>")
	for i, f := range fields {
		if f == prefix || strings.HasSuffix(f, prefix) {
			if i+1 < len(fields) && isIP(fields[i+1]) {
				route.NextHop = fields[i+1]
			}
			break
		}
	}

	return route
}

func parseBGPRouteGeneric(raw string) (*domain.BGPResult, error) {
	// Hand output in a recognisable vendor format to the parser that understands it.
	switch {
	case strings.Contains(raw, ciscoDetailHeader) || strings.Contains(raw, "LocPrf"):
		return (&CiscoParser{}).ParseBGPRoute(raw)
	case strings.Contains(raw, "BGP.as_path") || strings.HasPrefix(strings.TrimSpace(raw), "BIRD "):
		return (&BirdParser{}).ParseBGPRoute(raw)
	case strings.Contains(raw, "[BGP/") || strings.Contains(raw, "AS path:"):
		return (&JuniperParser{}).ParseBGPRoute(raw)
	}

	result := &domain.BGPResult{Raw: raw}
	for _, line := range rawLines(raw) {
		if route := parseBGPLine(line); route != nil {
			result.Routes = append(result.Routes, *route)
		}
	}

	return result, nil
}

var pingSeqRe = regexp.MustCompile(`\b(icmp_seq|seq)[= ](\d+)`)

func parsePingGeneric(raw string) (*domain.PingResult, error) {
	result := &domain.PingResult{Raw: raw}

	var replies pingReplies
	haveSummary, haveRTT, haveLoss := false, false, false
	zeroBased := false

	for _, line := range splitLines(raw) {
		line = strings.TrimSpace(line)

		if strings.HasPrefix(line, "PING") && strings.Contains(line, "): ") {
			// BSD and BusyBox ping number their probes from zero.
			zeroBased = true
		}

		if strings.Contains(line, "packets transmitted") {
			haveSummary = true
			normalized := strings.ReplaceAll(line, ",", "")
			fields := strings.Fields(normalized)
			for i, f := range fields {
				switch f {
				case "transmitted":
					if i >= 2 {
						if n, err := strconv.Atoi(fields[i-2]); err == nil {
							result.PacketsSent = n
						}
					}
				case "received":
					// GNU: "N received", BusyBox: "N packets received"
					if i > 0 {
						val := fields[i-1]
						if val == "packets" && i >= 2 {
							val = fields[i-2]
						}
						if n, err := strconv.Atoi(val); err == nil {
							result.PacketsRecv = n
						}
					}
				case "loss":
					if i > 0 {
						candidate := fields[i-1]
						if candidate == "packet" && i >= 2 {
							candidate = fields[i-2]
						}
						if loss := strings.TrimSuffix(candidate, "%"); loss != candidate {
							if n, err := strconv.ParseFloat(loss, 64); err == nil {
								result.PacketLoss = n
							}
						}
					}
				}
			}
			continue
		}

		if m := pingSeqRe.FindStringSubmatch(line); m != nil {
			seq, _ := strconv.Atoi(m[2])
			if seq == 0 {
				zeroBased = true
			}
			rtt, ok := replies.add(seq, line)
			if ok && !haveRTT {
				result.AvgRTT = rtt
			}
			fields := strings.Fields(line)
			for i, f := range fields {
				value, found := strings.CutPrefix(f, "loss=")
				if !found {
					continue
				}
				if value == "" && i+1 < len(fields) {
					value = fields[i+1]
				}
				if loss, ok := strings.CutSuffix(value, "%"); ok {
					if n, err := strconv.ParseFloat(loss, 64); err == nil {
						result.PacketLoss = n
						haveLoss = true
					}
				}
			}
			continue
		}

		if strings.Contains(line, "rtt") || strings.Contains(line, "min/avg/max") {
			if idx := strings.Index(line, "="); idx != -1 {
				stats := strings.TrimSpace(line[idx+1:])
				stats = strings.TrimPrefix(stats, "mdev=")
				stats = strings.TrimSuffix(strings.TrimSpace(stats), "ms")
				stats = strings.TrimSpace(stats)
				parts := strings.Split(stats, "/")
				if len(parts) >= 3 {
					haveRTT = true
					if v, err := strconv.ParseFloat(parts[0], 64); err == nil {
						result.MinRTT = v
					}
					if v, err := strconv.ParseFloat(parts[1], 64); err == nil {
						result.AvgRTT = v
					}
					if v, err := strconv.ParseFloat(parts[2], 64); err == nil {
						result.MaxRTT = v
					}
				}
			}
		}
	}

	if !haveSummary && replies.seen > 0 {
		replies.fill(result, zeroBased, haveRTT, haveLoss)
		return result, nil
	}

	if result.PacketsSent > 0 && result.PacketsRecv < result.PacketsSent && result.PacketLoss == 0 {
		result.PacketLoss = float64(result.PacketsSent-result.PacketsRecv) / float64(result.PacketsSent) * 100
	}

	return result, nil
}

// pingReplies accumulates per-probe lines so stats can be derived when the summary
// is missing, as happens when ping is interrupted.
type pingReplies struct {
	seen   int
	maxSeq int
	rtts   []float64
}

func (r *pingReplies) add(seq int, line string) (float64, bool) {
	r.seen++
	r.maxSeq = max(r.maxSeq, seq)
	if strings.Contains(line, "DUP!") {
		return 0, false
	}
	for _, f := range strings.Fields(line) {
		value, ok := strings.CutPrefix(f, "time=")
		if !ok {
			continue
		}
		if t, err := strconv.ParseFloat(strings.TrimSuffix(value, "ms"), 64); err == nil {
			r.rtts = append(r.rtts, t)
			return t, true
		}
	}
	return 0, false
}

func (r *pingReplies) fill(result *domain.PingResult, zeroBased, haveRTT, haveLoss bool) {
	sent := r.maxSeq
	if zeroBased {
		sent++
	}
	result.PacketsRecv = len(r.rtts)
	result.PacketsSent = max(sent, result.PacketsRecv)
	if !haveLoss {
		result.PacketLoss = float64(result.PacketsSent-result.PacketsRecv) / float64(result.PacketsSent) * 100
	}
	if haveRTT || len(r.rtts) == 0 {
		return
	}
	lo, hi, sum := r.rtts[0], r.rtts[0], 0.0
	for _, t := range r.rtts {
		lo, hi = min(lo, t), max(hi, t)
		sum += t
	}
	result.MinRTT, result.MaxRTT = lo, hi
	result.AvgRTT = sum / float64(len(r.rtts))
}

func parseTracerouteGeneric(raw string) (*domain.TracerouteResult, error) {
	result := &domain.TracerouteResult{Raw: raw}

	for _, line := range rawLines(raw) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if hop := parseTracerouteLine(trimmed); hop != nil {
			result.Hops = append(result.Hops, *hop)
			continue
		}
		if len(result.Hops) > 0 {
			attachTracerouteContinuation(&result.Hops[len(result.Hops)-1], trimmed)
		}
	}

	return result, nil
}

// attachTracerouteContinuation folds an indented follow-up probe line into its hop.
// Stray or warning lines carry neither an address nor a probe time and are ignored.
func attachTracerouteContinuation(hop *domain.Hop, line string) {
	fields := strings.Fields(line)
	probe := &domain.Hop{}
	readTracerouteProbes(probe, fields)
	opensWithAddress := isIP(strings.Trim(fields[0], "()")) ||
		(len(fields) > 1 && strings.HasPrefix(fields[1], "(") && isIP(strings.Trim(fields[1], "()")))
	opensWithProbe := len(probe.RTT) > 0 && (fields[0] == "*" || isFloat(fields[0]))
	if !opensWithAddress && !opensWithProbe {
		return
	}
	if hop.IP == "" && probe.IP != "" {
		hop.IP, hop.Host = probe.IP, probe.Host
	}
	hop.RTT = append(hop.RTT, probe.RTT...)
}

func isFloat(s string) bool {
	_, err := strconv.ParseFloat(strings.TrimSuffix(s, "ms"), 64)
	return err == nil
}

func parseTracerouteLine(line string) *domain.Hop {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return nil
	}

	// Only a leading hop number starts a hop. An address such as "10.0.0.2" opening a
	// continuation line must not be read as one.
	number := strings.TrimRight(fields[0], ".:")
	if number == "" || strings.Trim(number, "0123456789") != "" {
		return nil
	}
	n, err := strconv.Atoi(number)
	if err != nil {
		return nil
	}

	hop := &domain.Hop{Number: n}
	readTracerouteProbes(hop, fields[1:])
	if hop.IP == "" {
		hop.Host = fields[1]
	}
	return hop
}

func readTracerouteProbes(hop *domain.Hop, fields []string) {
	for i, field := range fields {
		field = strings.Trim(field, "()")
		if isIP(field) {
			hop.IP = field
			if i > 0 && strings.HasPrefix(fields[i], "(") && fields[i-1] != "*" && fields[i-1] != field {
				hop.Host = fields[i-1]
			}
			break
		}
	}

	for i, field := range fields {
		field = strings.Trim(field, "()")
		// Linux and BSD traceroute print "0.648 ms": the unit is its own field, so the
		// number is the one before it.
		if field == "ms" {
			if i > 0 {
				if rtt, err := strconv.ParseFloat(fields[i-1], 64); err == nil {
					hop.RTT = append(hop.RTT, rtt)
				}
			}
			continue
		}
		if rttStr, ok := strings.CutSuffix(strings.TrimSuffix(field, "*"), "ms"); ok {
			if rtt, err := strconv.ParseFloat(rttStr, 64); err == nil {
				hop.RTT = append(hop.RTT, rtt)
			}
			continue
		}
		if strings.HasSuffix(field, "us") && field[0] >= '0' && field[0] <= '9' {
			rtt, _ := mikrotikMillis(field)
			hop.RTT = append(hop.RTT, rtt)
		}
	}
}
