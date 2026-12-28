package parser

import (
	"net"
	"regexp"
	"strconv"
	"strings"
)

var (
	communityRe = regexp.MustCompile(`\b\d+:\d+(?::\d+)?\b`)
	// birdTupleRe matches BIRD's "(65000,100)" and "(65000, 1, 2)" community tuples.
	birdTupleRe = regexp.MustCompile(`\(\s*(\d+)\s*,\s*(\d+)\s*(?:,\s*(\d+)\s*)?\)`)
)

// rawLines splits output while keeping each line's leading indentation, which several
// CLI formats use to mark continuation rows.
func rawLines(s string) []string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, "\r \t")
	}
	return lines
}

func isPrefix(s string) bool {
	_, _, err := net.ParseCIDR(s)
	return err == nil
}

func isIP(s string) bool {
	return net.ParseIP(s) != nil
}

func parseUint32(s string) uint32 {
	n, _ := strconv.ParseUint(strings.TrimSpace(s), 10, 32)
	return uint32(n)
}

func isNumber(s string) bool {
	_, err := strconv.ParseUint(s, 10, 32)
	return err == nil
}

// parseASPath reads AS numbers from a path, flattening AS_SET and confederation groups.
func parseASPath(s string) []uint32 {
	var path []uint32
	for _, part := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '\t' || r == ',' || r == '{' || r == '}' || r == '(' || r == ')' || r == '[' || r == ']'
	}) {
		if n, err := strconv.ParseUint(part, 10, 32); err == nil {
			path = append(path, uint32(n))
		}
	}
	return path
}

func parseCommunities(s string) []string {
	var out []string
	for _, m := range birdTupleRe.FindAllStringSubmatch(s, -1) {
		c := m[1] + ":" + m[2]
		if m[3] != "" {
			c += ":" + m[3]
		}
		out = append(out, c)
	}
	return append(out, communityRe.FindAllString(s, -1)...)
}

// wellKnownCommunities maps the names FRR and Cisco print for reserved communities.
var wellKnownCommunities = map[string]string{
	"graceful-shutdown":          "65535:0",
	"accept-own":                 "65535:1",
	"route-filter-translated-v4": "65535:2",
	"route-filter-v4":            "65535:3",
	"route-filter-translated-v6": "65535:4",
	"route-filter-v6":            "65535:5",
	"llgr-stale":                 "65535:6",
	"no-llgr":                    "65535:7",
	"accept-own-nexthop":         "65535:8",
	"blackhole":                  "65535:666",
	"no-export":                  "65535:65281",
	"no-advertise":               "65535:65282",
	"local-as":                   "65535:65283",
	"no-peer":                    "65535:65284",
}

// parseNamedCommunities reads a community list that may spell out well-known values.
func parseNamedCommunities(s string) []string {
	var out []string
	for _, f := range strings.Fields(s) {
		if c, ok := wellKnownCommunities[strings.ToLower(f)]; ok {
			out = append(out, c)
			continue
		}
		out = append(out, parseCommunities(f)...)
	}
	return out
}

func isBGPOriginToken(s string) bool {
	switch strings.ToUpper(s) {
	case "I", "E", "?", "IGP", "EGP", "INCOMPLETE":
		return true
	default:
		return false
	}
}

func normalizeBGPOrigin(s string) string {
	switch strings.ToUpper(s) {
	case "I", "IGP":
		return "IGP"
	case "E", "EGP":
		return "EGP"
	case "?", "INCOMPLETE":
		return "incomplete"
	default:
		return s
	}
}
