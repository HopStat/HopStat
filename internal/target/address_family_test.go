package target

import (
	"context"
	"net"
	"testing"

	"github.com/HopStat/HopStat/internal/domain"
)

func TestValidateQueryTargetFor(t *testing.T) {
	old := lookupHostAddrs
	t.Cleanup(func() { lookupHostAddrs = old })
	lookupHostAddrs = func(_ context.Context, host string) ([]net.IPAddr, error) {
		addrs := []net.IPAddr{{IP: net.ParseIP("8.8.8.8")}}
		if host == "dual.example" {
			addrs = append(addrs, net.IPAddr{IP: net.ParseIP("2001:4860::1")})
		}
		return addrs, nil
	}
	cases := []struct {
		cmd, target string
		family      domain.AddressFamily
		want        string
		err         error
	}{
		{"ping", "8.8.8.8", domain.FamilyIPv6, "", domain.ErrIPv6Only},
		{"traceroute", "2001:4860::1", domain.FamilyIPv4, "", domain.ErrIPv4Only},
		{"ping", "dual.example", domain.FamilyIPv6, "2001:4860::1", nil},
		{"ping", "v4.example", domain.FamilyIPv6, "", domain.ErrNoIPv6Record},
		{"bgp_route", "8.8.8.0/24", domain.FamilyIPv6, "", domain.ErrIPv6Only},
		{"bgp_route", "2001:4860::/32", domain.FamilyIPv6, "2001:4860::/32", nil},
		{"bgp_route", "v4.example", domain.FamilyIPv6, "", domain.ErrNoIPv6Record},
		{"bgp_route", "dual.example", domain.FamilyIPv4, "8.8.8.8", nil},
	}
	for _, c := range cases {
		got, err := ValidateQueryTargetFor(context.Background(), c.cmd, c.target, c.family)
		if got != c.want || err != c.err {
			t.Errorf("%s %s %s = %q, %v", c.cmd, c.target, c.family, got, err)
		}
	}
}
