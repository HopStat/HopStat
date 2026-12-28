package domain

import (
	"net"
	"strings"
)

// AddressFamily limits which destinations a node accepts for diagnostic queries.
type AddressFamily string

const (
	FamilyDual AddressFamily = "dual"
	FamilyIPv4 AddressFamily = "ipv4"
	FamilyIPv6 AddressFamily = "ipv6"
)

// ParseAddressFamily validates a configured family. Empty means dual-stack.
func ParseAddressFamily(s string) (AddressFamily, bool) {
	switch f := AddressFamily(s); f {
	case "", FamilyDual:
		return FamilyDual, true
	case FamilyIPv4, FamilyIPv6:
		return f, true
	}
	return FamilyDual, false
}

// NormalizeAddressFamily maps unknown or empty values to dual-stack.
func NormalizeAddressFamily(f AddressFamily) AddressFamily {
	out, _ := ParseAddressFamily(string(f))
	return out
}

// Restricted reports whether only one family is allowed.
func (f AddressFamily) Restricted() bool {
	return f == FamilyIPv4 || f == FamilyIPv6
}

// Allows reports whether ip belongs to this family.
func (f AddressFamily) Allows(ip net.IP) bool {
	switch f {
	case FamilyIPv4:
		return ip.To4() != nil
	case FamilyIPv6:
		return ip.To4() == nil
	}
	return true
}

// CheckTarget rejects a literal IP or prefix outside this family. Hostnames pass here
// and are checked once resolved.
func (f AddressFamily) CheckTarget(target string) error {
	if !f.Restricted() {
		return nil
	}
	host, _, _ := strings.Cut(strings.TrimSpace(target), "/")
	if ip := net.ParseIP(host); ip != nil && !f.Allows(ip) {
		return f.UnsupportedError()
	}
	return nil
}

// UnsupportedError is returned for a destination of the other family.
func (f AddressFamily) UnsupportedError() error {
	if f == FamilyIPv4 {
		return ErrIPv4Only
	}
	return ErrIPv6Only
}

// NoRecordError is returned when a hostname has no address in this family.
func (f AddressFamily) NoRecordError() error {
	if f == FamilyIPv4 {
		return ErrNoIPv4Record
	}
	return ErrNoIPv6Record
}
