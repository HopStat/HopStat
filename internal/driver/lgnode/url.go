package lgnode

import (
	"context"
	"net"
	"net/http"
)

var interfaceAddrs = net.InterfaceAddrs

type plainHTTPKey struct{}

// agentRoundTripper tells the dialer whether a request uses plain HTTP. The dialer
// itself only sees host and port.
type agentRoundTripper struct {
	*http.Transport
}

func (t agentRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme == "http" {
		req = req.WithContext(context.WithValue(req.Context(), plainHTTPKey{}, true))
	}
	return t.Transport.RoundTrip(req)
}

// prefersLoopback reports whether a plain-HTTP connection to one of this machine's own
// interface IPs should try 127.0.0.1 first, avoiding NAT hairpin timeouts.
//
// HTTPS is left alone because the certificate names the original address.
func prefersLoopback(ctx context.Context, ip net.IP) bool {
	if plain, _ := ctx.Value(plainHTTPKey{}).(bool); !plain {
		return false
	}
	if ip.Equal(net.IPv4(127, 0, 0, 1)) || ip.Equal(net.IPv6loopback) {
		return false
	}
	return isLocalHost(ip.String())
}

func isLocalHost(host string) bool {
	hostIP := net.ParseIP(host)
	if hostIP == nil {
		return false
	}
	if hostIP.IsLoopback() {
		return true
	}
	ifaces, err := interfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range ifaces {
		ipnet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		if ipnet.IP.Equal(hostIP) {
			return true
		}
	}
	return false
}
