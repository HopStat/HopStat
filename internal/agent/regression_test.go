package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/HopStat/HopStat/internal/domain"
	"github.com/gin-gonic/gin"
)

func TestRunPingInterruptedKeepsReplies(t *testing.T) {
	prependFakeBin(t, map[string]string{
		"ping": `cat <<'EOF'
PING 8.8.8.8 (8.8.8.8) 56(84) bytes of data.
64 bytes from 8.8.8.8: icmp_seq=1 ttl=118 time=4.00 ms
64 bytes from 8.8.8.8: icmp_seq=2 ttl=118 time=6.00 ms
EOF
exit 1`,
	})
	res, err := runPing(context.Background(), "8.8.8.8", 5)
	if err != nil {
		t.Fatal(err)
	}
	if res.PacketsSent != 2 || res.PacketsRecv != 2 || res.PacketLoss != 0 || res.AvgRTT != 5 {
		t.Fatalf("ping = %+v", res)
	}
}

func TestRunTracerouteInterruptedKeepsHops(t *testing.T) {
	prependFakeBin(t, map[string]string{
		"traceroute": `cat <<'EOF'
` + sampleTracerouteOutput + `
EOF
exit 1`,
	})
	res, err := runTraceroute(context.Background(), "8.8.8.8", 30)
	if err != nil || len(res.Hops) != 2 {
		t.Fatalf("res = %+v err = %v", res, err)
	}
}

func TestRunPingUsesResolvedAddress(t *testing.T) {
	prependFakeBin(t, map[string]string{"ping": `echo "$@"`})
	res, err := runPing(context.Background(), "example.com", 1)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Raw, "example.com") {
		t.Fatalf("ping was given the unresolved name: %q", res.Raw)
	}
}

func TestRunBGPRouteRealOutputs(t *testing.T) {
	prependFakeBin(t, map[string]string{
		"birdc": `[ "$*" = "show route for 8.8.8.8 all" ] || exit 1
cat <<'EOF'
BIRD 1.6.8 ready.
8.8.8.0/24         via 192.0.2.1 on eth0 [upstream 2024-01-01] * (100) [AS15169i]
	Type: BGP unicast univ
	BGP.origin: IGP
	BGP.as_path: 174 15169
	BGP.next_hop: 192.0.2.1
	BGP.local_pref: 100
EOF`,
		"vtysh": "exit 1",
	})
	res, err := runBGPRoute(context.Background(), "8.8.8.8")
	if err != nil || len(res.Routes) != 1 || !res.Routes[0].Best || len(res.Routes[0].ASPath) != 2 {
		t.Fatalf("res = %+v err = %v", res, err)
	}

	prependFakeBin(t, map[string]string{
		"birdc":  "exit 1",
		"birdc6": "exit 1",
		"vtysh": `[ "$2" = "show bgp ipv6 unicast 2001:4860:4860::8888" ] || exit 1
cat <<'EOF'
BGP routing table entry for 2001:4860::/32, version 5
Paths: (1 available, best #1, table default)
  Not advertised to any peer
  15169
    2001:db8::1 from 2001:db8::1 (192.0.2.1)
      Origin IGP, metric 0, localpref 100, valid, external, best (First path received)
EOF`,
	})
	res, err = runBGPRoute(context.Background(), "2001:4860:4860::8888")
	if err != nil || len(res.Routes) != 1 || res.Routes[0].NextHop != "2001:db8::1" {
		t.Fatalf("res = %+v err = %v", res, err)
	}
}

func TestRunCommandStreamsPartialLine(t *testing.T) {
	prependFakeBin(t, map[string]string{"tool": `printf 'one\r\ntwo'; printf 'err' >&2`})
	var lines []string
	ctx := domain.WithOnLine(context.Background(), func(l string) { lines = append(lines, l) })
	raw, err := runCommand(ctx, "tool")
	if err != nil || raw != "one\r\ntwoerr" {
		t.Fatalf("raw = %q err = %v", raw, err)
	}
	if strings.Join(lines, "|") != "one|twoerr" {
		t.Fatalf("lines = %q", lines)
	}
}

func TestAgentStreamEndpoints(t *testing.T) {
	prependFakeBin(t, map[string]string{
		"ping": `cat <<'EOF'
` + samplePingOutput + `
EOF`,
		"traceroute": `cat <<'EOF'
` + sampleTracerouteOutput + `
EOF`,
	})
	agent := New(testAgentConfig())
	for _, ep := range []string{"/agent/v1/ping/stream", "/agent/v1/traceroute/stream"} {
		w := serveAgent(t, agent, http.MethodPost, ep, []byte(`{"target":"8.8.8.8"}`))
		body := w.Body.String()
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "text/event-stream" {
			t.Fatalf("%s: status %d type %q", ep, w.Code, w.Header().Get("Content-Type"))
		}
		if !strings.Contains(body, "event: output\ndata: {\"line\":") || !strings.Contains(body, "event: result\ndata: {") {
			t.Fatalf("%s: body = %q", ep, body)
		}

		w = serveAgent(t, agent, http.MethodPost, ep, []byte(`{"target":"127.0.0.1"}`))
		if !strings.Contains(w.Body.String(), "event: error\ndata: {\"error\":") {
			t.Fatalf("%s: body = %q", ep, w.Body.String())
		}

		w = serveAgent(t, agent, http.MethodPost, ep, []byte(`{}`))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s: status %d, want 400", ep, w.Code)
		}
	}
}

func TestAgentAuthRejectsEmptyToken(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Request.Header.Set("Authorization", "Bearer ")
	agentAuth("")(c)
	if !c.IsAborted() || w.Code != http.StatusUnauthorized {
		t.Fatalf("empty token accepted: %d", w.Code)
	}
}

func TestRunBGPRouteSkipsNonBGPBirdRoutes(t *testing.T) {
	prependFakeBin(t, map[string]string{
		"birdc": `cat <<'EOF'
Table master4:
0.0.0.0/0            unicast [kernel1 2024-01-01] * (10)
	via 192.0.2.254 on eth0
	source: inherit
EOF`,
		"vtysh": `cat <<'EOF'
BGP routing table entry for 8.8.8.0/24, version 5
  15169
    192.0.2.1 from 192.0.2.1 (192.0.2.1)
      Origin IGP, localpref 100, valid, external, best
EOF`,
	})
	res, err := runBGPRoute(context.Background(), "8.8.8.8")
	if err != nil || len(res.Routes) != 1 || res.Routes[0].Prefix != "8.8.8.0/24" {
		t.Fatalf("res = %+v err = %v", res, err)
	}
}
