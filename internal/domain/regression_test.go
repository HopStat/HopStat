package domain

import "testing"

func TestDisplayAuditParamsStableOrder(t *testing.T) {
	raw := `{"target":"1.1.1.1","protocol":"ipv4","ping_count":3,"max_hops":9}`
	want := "1.1.1.1 · max hops 9 · count 3 · ipv4"
	for range 20 {
		if got := DisplayAuditParams(raw); got != want {
			t.Fatalf("DisplayAuditParams = %q", got)
		}
	}
}
