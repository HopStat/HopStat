package bgp

import (
	"context"
	"net"
	"strings"

	api "github.com/osrg/gobgp/v3/api"
)

// canonicalIP returns the form GoBGP reports addresses in, so an IPv6 neighbour typed in
// upper case or expanded form still matches the paths and state events it produces.
func canonicalIP(addr string) string {
	addr = strings.TrimSpace(addr)
	if ip := net.ParseIP(addr); ip != nil {
		return ip.String()
	}
	return addr
}

// listNodePaths visits the paths for prefix that belong to nodeID (every path when
// nodeID is 0). A bare IP is resolved by longest-prefix match among that node's own
// routes: GoBGP's global match would otherwise pick another node's more specific prefix
// and hide the covering route this node actually holds.
func (m *SessionManager) listNodePaths(ctx context.Context, nodeID int64, prefix string, family *api.Family, visit func(*api.Path, string)) error {
	list := m.bgpServer.ListPath
	if lookupListPathHook != nil {
		list = lookupListPathHook
	}
	lookup := &api.TableLookupPrefix{Prefix: prefix}
	if nodeID <= 0 {
		return list(ctx, &api.ListPathRequest{
			TableType: api.TableType_GLOBAL,
			Family:    family,
			Prefixes:  []*api.TableLookupPrefix{lookup},
		}, func(dst *api.Destination) {
			for _, path := range dst.Paths {
				visit(path, dst.Prefix)
			}
		})
	}

	nodeIPs := m.neighborIPsForNode(nodeID)
	if !strings.Contains(prefix, "/") {
		lookup = &api.TableLookupPrefix{Prefix: displayPrefix(prefix), Type: api.TableLookupPrefix_SHORTER}
	}

	var best *api.Destination
	var bestPaths []*api.Path
	bestLen := -1
	err := list(ctx, &api.ListPathRequest{
		TableType: api.TableType_GLOBAL,
		Family:    family,
		Prefixes:  []*api.TableLookupPrefix{lookup},
	}, func(dst *api.Destination) {
		var own []*api.Path
		for _, path := range dst.Paths {
			if _, ok := nodeIPs[path.NeighborIp]; ok {
				own = append(own, path)
			}
		}
		if len(own) == 0 {
			return
		}
		ones := prefixLen(dst.Prefix)
		if ones > bestLen {
			best, bestPaths, bestLen = dst, own, ones
		}
	})
	if err != nil {
		return err
	}
	for _, path := range bestPaths {
		visit(path, best.Prefix)
	}
	return nil
}

func prefixLen(prefix string) int {
	_, ipNet, err := net.ParseCIDR(prefix)
	if err != nil {
		return 0
	}
	ones, _ := ipNet.Mask.Size()
	return ones
}
