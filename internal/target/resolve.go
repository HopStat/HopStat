package target

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/HopStat/HopStat/internal/domain"
)

func IsBlockedIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsPrivate() {
		return true
	}
	if ipIsLinkLocalUnicast(ip) || ip.IsMulticast() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 169 && ip4[1] == 254 {
			return true
		}
		if ip4[0] == 0 {
			return true
		}
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
		// Limited broadcast. IsMulticast only covers 224.0.0.0/4, so the top of
		// the address space falls through it and a query naming 255.255.255.255
		// would have the driver exec a ping against the broadcast address.
		if ip4.Equal(net.IPv4bcast) {
			return true
		}
	}
	return false
}

// ResolveHost resolves a hostname to an IP. Bare IPs are returned unchanged after blocklist checks.
func ResolveHost(ctx context.Context, target string) (string, error) {
	return ResolveHostFor(ctx, target, domain.FamilyDual)
}

// ResolveHostFor is ResolveHost limited to one address family.
func ResolveHostFor(ctx context.Context, target string, family domain.AddressFamily) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", fmt.Errorf("empty target")
	}
	if ip := net.ParseIP(target); ip != nil {
		if IsBlockedIP(ip) {
			return "", fmt.Errorf("target %s is not allowed", target)
		}
		if !family.Allows(ip) {
			return "", family.UnsupportedError()
		}
		return ip.String(), nil
	}
	ips, err := lookupHostAddrs(ctx, target)
	if err != nil || len(ips) == 0 {
		return "", fmt.Errorf("%w: %s", domain.ErrDNSNotFound, target)
	}
	for _, addr := range ips {
		if IsBlockedIP(addr.IP) {
			return "", fmt.Errorf("resolved target contains blocked address %s", addr.IP)
		}
	}
	for _, addr := range ips {
		if family.Allows(addr.IP) {
			return addr.IP.String(), nil
		}
	}
	return "", family.NoRecordError()
}

// FamilyError returns the address family error wrapped in err, or nil.
func FamilyError(err error) error {
	for _, e := range []error{domain.ErrIPv4Only, domain.ErrIPv6Only, domain.ErrNoIPv4Record, domain.ErrNoIPv6Record} {
		if errors.Is(err, e) {
			return e
		}
	}
	return nil
}

func isUnsafeTarget(target string) bool {
	return strings.ContainsAny(target, ";|&`$(){}[]!><\n\r") || len(target) > 253
}

// Host-length BGP prefixes (/32, /128) are normalized to a bare IP so lookup
// uses longest-prefix match instead of an exact host route that may be missing.
func normalizeBGPLookupTarget(target string) (string, error) {
	ip, ipNet, err := net.ParseCIDR(target)
	if err != nil {
		return "", fmt.Errorf("invalid prefix: %s", target)
	}
	ones, bits := ipNet.Mask.Size()
	if IsBlockedIP(ip) || IsBlockedIP(ipNet.IP) {
		return "", fmt.Errorf("target %s is not allowed", target)
	}
	if ones == bits {
		return ip.String(), nil
	}
	return ipNet.String(), nil
}

// ValidateQueryTarget resolves hostnames to IPs before query execution.
// CIDR prefixes (BGP) are validated without DNS lookup.
func ValidateQueryTarget(ctx context.Context, command, target string) (string, error) {
	return ValidateQueryTargetFor(ctx, command, target, domain.FamilyDual)
}

// ValidateQueryTargetFor is ValidateQueryTarget limited to one address family.
func ValidateQueryTargetFor(ctx context.Context, command, target string, family domain.AddressFamily) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" || isUnsafeTarget(target) {
		return "", domain.ErrInvalidTarget
	}

	if command == string(domain.CmdBGPRoute) {
		normalized, err := NormalizeBGPLookupFor(ctx, target, family)
		if err != nil {
			if fe := FamilyError(err); fe != nil {
				return "", fe
			}
			if errors.Is(err, domain.ErrDNSNotFound) {
				return "", domain.ErrDNSNotFound
			}
			return "", domain.ErrInvalidTarget
		}
		return normalized, nil
	}

	resolved, err := ResolveHostFor(ctx, target, family)
	if err != nil {
		if fe := FamilyError(err); fe != nil {
			return "", fe
		}
		if errors.Is(err, domain.ErrDNSNotFound) {
			return "", domain.ErrDNSNotFound
		}
		return "", domain.ErrInvalidTarget
	}
	return resolved, nil
}

// NormalizeBGPLookup accepts a CIDR, IP, or hostname and returns a value suitable for BGP lookup.
func NormalizeBGPLookup(ctx context.Context, target string) (string, error) {
	return NormalizeBGPLookupFor(ctx, target, domain.FamilyDual)
}

// NormalizeBGPLookupFor is NormalizeBGPLookup limited to one address family.
func NormalizeBGPLookupFor(ctx context.Context, target string, family domain.AddressFamily) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", fmt.Errorf("empty target")
	}
	if strings.Contains(target, "/") {
		normalized, err := normalizeBGPLookupTarget(target)
		if err != nil {
			return "", err
		}
		if err := family.CheckTarget(normalized); err != nil {
			return "", err
		}
		return normalized, nil
	}
	return ResolveHostFor(ctx, target, family)
}
