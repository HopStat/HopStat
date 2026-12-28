package domain

import (
	"net"
	"testing"
)

func TestAddressFamily(t *testing.T) {
	for in, want := range map[string]AddressFamily{"": FamilyDual, "dual": FamilyDual, "ipv4": FamilyIPv4, "ipv6": FamilyIPv6} {
		if got, ok := ParseAddressFamily(in); !ok || got != want {
			t.Errorf("ParseAddressFamily(%q) = %q, %v", in, got, ok)
		}
	}
	if _, ok := ParseAddressFamily("ipv5"); ok {
		t.Error("accepted ipv5")
	}
	if NormalizeAddressFamily("") != FamilyDual || NormalizeAddressFamily(FamilyIPv6) != FamilyIPv6 {
		t.Error("NormalizeAddressFamily")
	}
	v4, v6 := net.ParseIP("8.8.8.8"), net.ParseIP("2001:4860::1")
	if !FamilyDual.Allows(v4) || !FamilyIPv4.Allows(v4) || FamilyIPv4.Allows(v6) || !FamilyIPv6.Allows(v6) || FamilyIPv6.Allows(v4) {
		t.Error("Allows")
	}
	cases := []struct {
		f      AddressFamily
		target string
		want   error
	}{
		{FamilyDual, "8.8.8.8", nil},
		{FamilyIPv6, "8.8.8.0/24", ErrIPv6Only},
		{FamilyIPv4, "2001:4860::/32", ErrIPv4Only},
		{FamilyIPv6, "2001:4860::1", nil},
		{FamilyIPv6, "example.com", nil},
	}
	for _, c := range cases {
		if got := c.f.CheckTarget(c.target); got != c.want {
			t.Errorf("%s CheckTarget(%s) = %v", c.f, c.target, got)
		}
	}
	if FamilyIPv4.NoRecordError() != ErrNoIPv4Record || FamilyIPv6.NoRecordError() != ErrNoIPv6Record {
		t.Error("NoRecordError")
	}
}
