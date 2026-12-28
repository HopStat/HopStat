package engine

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HopStat/HopStat/internal/bgp"
	"github.com/HopStat/HopStat/internal/circuitbreaker"
	"github.com/HopStat/HopStat/internal/config"
	"github.com/HopStat/HopStat/internal/domain"
	"github.com/HopStat/HopStat/internal/driver"
	"github.com/HopStat/HopStat/internal/geo"
	"github.com/HopStat/HopStat/internal/parser"
	"github.com/HopStat/HopStat/internal/target"
)

const (
	// agentNodeMapTimeout bounds the whole remote-agent leg of the network map. Unlike the
	// RIB reads these are HTTP round trips, and the map must not stretch the query.
	agentNodeMapTimeout = 6 * time.Second
	agentNodeMapFanout  = 6

	asPathEnrichFanout  = 8
	asPathEnrichTimeout = 5 * time.Second
)

// hasActiveBGPSession is a seam: an established session cannot be faked from outside the
// bgp package, so tests swap this to exercise the RIB branch of the network map.
var hasActiveBGPSession = func(m *bgp.SessionManager, nodeID int64) bool {
	return m.HasActiveSession(nodeID)
}

// asForPathFunc is the shape of the AS-path lookup seam.
type asForPathFunc func(*geo.GeoIPDB, context.Context, uint32) (*domain.ASInfo, error)

// lookupASForPathFn holds the current AS lookup. It is atomic because enrichment reads
// it from several goroutines at once.
//
// A nil pointer means "no override installed" and the production lookup runs.
var lookupASForPathFn atomic.Pointer[asForPathFunc]

// setLookupASForPath installs an AS lookup override. Production never calls this;
// only tests do.
func setLookupASForPath(fn asForPathFunc) {
	lookupASForPathFn.Store(&fn)
}

// resetLookupASForPath removes any override and restores the production lookup.
// Tests call it from t.Cleanup.
func resetLookupASForPath() {
	lookupASForPathFn.Store(nil)
}

func defaultLookupASForPath(g *geo.GeoIPDB, ctx context.Context, asn uint32) (*domain.ASInfo, error) {
	if g == nil {
		return nil, nil
	}
	return g.LookupASByNumber(ctx, asn)
}

// lookupASForPath resolves an ASN, via the installed override when a test has
// installed one.
func lookupASForPath(g *geo.GeoIPDB, ctx context.Context, asn uint32) (*domain.ASInfo, error) {
	if fn := lookupASForPathFn.Load(); fn != nil {
		return (*fn)(g, ctx, asn)
	}
	return defaultLookupASForPath(g, ctx, asn)
}

type SettingsProvider interface {
	GetSettings(ctx context.Context) (map[string]string, error)
}

type QueryEngine struct {
	pool          *QueryPool
	cfg           *QueryConfig
	nodeRepo      domain.NodeRepository
	communityRepo domain.CommunityRuleRepository
	settings      SettingsProvider
	bgpLocalAS    uint32
	rateLimit     *RateLimiter
	geoDB         *geo.GeoIPDB
	bgpMgr        *bgp.SessionManager
}

type QueryConfig struct {
	MaxConcurrent        int
	DefaultTimeoutSec    int
	TracerouteTimeoutSec int
	ServerPort           int
	FloodControlEnabled  bool
	QueryRateLimitPerMin int
}

func New(cfg *QueryConfig, nodeRepo domain.NodeRepository, communityRepo domain.CommunityRuleRepository, geoDB *geo.GeoIPDB, bgpMgr *bgp.SessionManager, settings SettingsProvider, bgpLocalAS uint32) *QueryEngine {
	e := &QueryEngine{
		pool:          NewQueryPool(cfg.MaxConcurrent),
		cfg:           cfg,
		nodeRepo:      nodeRepo,
		communityRepo: communityRepo,
		settings:      settings,
		bgpLocalAS:    bgpLocalAS,
		geoDB:         geoDB,
		bgpMgr:        bgpMgr,
	}
	if cfg.FloodControlEnabled && cfg.QueryRateLimitPerMin > 0 {
		e.rateLimit = NewRateLimiter(cfg.QueryRateLimitPerMin, time.Minute)
	}
	return e
}

func (e *QueryEngine) driverConfig() *config.Config {
	if e.cfg.ServerPort <= 0 {
		return nil
	}
	return &config.Config{Server: config.ServerConfig{Port: e.cfg.ServerPort}}
}

func emitRawLines(raw string, onLine func(string)) {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if line != "" {
			onLine(line)
		}
	}
}

type ExecuteOption struct {
	OnLine     func(string)
	OnPartial  func(*domain.QueryResult)
	ShouldStop func() bool
}

func (e *QueryEngine) Execute(ctx context.Context, query *domain.Query, opts ...ExecuteOption) (*domain.QueryResult, error) {
	var opt ExecuteOption
	if len(opts) > 0 {
		opt = opts[0]
	}

	var linesStreamed bool
	var streamed strings.Builder
	if opt.OnLine != nil {
		orig := opt.OnLine
		opt.OnLine = func(line string) {
			linesStreamed = true
			streamed.WriteString(line)
			streamed.WriteByte('\n')
			orig(line)
		}
	}

	if e.rateLimit != nil && !e.rateLimit.Allow(query.SourceIP) {
		return &domain.QueryResult{
			ID:        query.ID,
			Status:    domain.StatusError,
			ErrorCode: "RATE_LIMITED",
			ErrorMsg:  "rate limit exceeded",
		}, domain.ErrRateLimited
	}

	node, err := e.nodeRepo.GetByID(ctx, query.NodeID)
	if err != nil {
		return &domain.QueryResult{
			ID:        query.ID,
			Status:    domain.StatusError,
			ErrorCode: "NODE_NOT_FOUND",
			ErrorMsg:  "node not found",
		}, err
	}

	if !node.CanExecute(query.Command) {
		return &domain.QueryResult{
			ID:        query.ID,
			Status:    domain.StatusError,
			ErrorCode: "COMMAND_DISABLED",
			ErrorMsg:  "command not enabled for this node",
		}, domain.ErrCommandDisabled
	}

	if node.AddressFamily.Restricted() {
		resolved, err := target.ValidateQueryTargetFor(ctx, string(query.Command), query.Target, node.AddressFamily)
		if err != nil {
			return &domain.QueryResult{
				ID:        query.ID,
				Status:    domain.StatusError,
				ErrorCode: ClassifyError(err),
				ErrorMsg:  SanitizeErrorMsg(err),
			}, err
		}
		query.Target = resolved
	}

	drv, err := driver.NewDriver(node, e.driverConfig())
	if err != nil {
		return &domain.QueryResult{
			ID:        query.ID,
			Status:    domain.StatusError,
			ErrorCode: "DRIVER_ERROR",
			ErrorMsg:  "node is unavailable",
		}, err
	}

	ctx, cancel := context.WithTimeout(ctx, e.timeoutFor(ctx, query.Command))
	defer cancel()

	if opt.OnLine != nil {
		ctx = domain.WithOnLine(ctx, opt.OnLine)
	}

	// Early stop: cancel context when ShouldStop returns true
	var earlyStop atomic.Bool
	if opt.ShouldStop != nil {
		stopCtx, stopCancel := context.WithCancelCause(ctx)
		ctx = stopCtx
		stopDone := make(chan struct{})
		go func() {
			defer close(stopDone)
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					if opt.ShouldStop() {
						earlyStop.Store(true)
						stopCancel(domain.ErrEarlyStop)
						return
					}
				case <-ctx.Done():
					return
				}
			}
		}()
		// Stop the watcher explicitly: it only observes ctx, and ctx's cancel is deferred
		// *before* this one, so waiting on stopDone first would block until the command
		// timeout elapses (60s for traceroute) even though the query already finished.
		defer func() {
			stopCancel(context.Canceled)
			<-stopDone
		}()
	}

	result := &domain.QueryResult{ID: query.ID, Status: domain.StatusRunning}
	start := time.Now()

	err = e.pool.Execute(ctx, func() error {
		switch query.Command {
		case domain.CmdPing:
			pr, err := drv.Ping(ctx, query.Target, query.Options.PingCount)
			if err != nil {
				if !interrupted(ctx, linesStreamed) {
					return err
				}
				pr, _ = parser.GetParser("generic").ParsePing(streamed.String())
			}
			result.Parsed = pr
			result.Raw = pr.Raw

		case domain.CmdTraceroute:
			tr, err := drv.Traceroute(ctx, query.Target, query.Options.MaxHops)
			if err != nil {
				if !interrupted(ctx, linesStreamed) {
					return err
				}
				tr, _ = parser.GetParser("generic").ParseTraceroute(streamed.String())
			}
			enrichCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), asPathEnrichTimeout)
			e.enrichHops(enrichCtx, tr.Hops)
			cancel()
			result.Parsed = tr
			result.Raw = tr.Raw

		case domain.CmdBGPRoute:
			br, err := e.lookupBGPRoutes(ctx, drv, query.Target, query.NodeID, node.Type)
			if err != nil {
				return err
			}
			e.attachRouteNodeNames(ctx, br, query.NodeID)
			if !bgp.HasRouteASPath(br) {
				bgp.EnrichResultTargetAS(ctx, e.geoDB, br, query.Target)
			}
			result.Parsed = br
			result.Raw = br.Raw
			e.matchCommunities(ctx, query.NodeID, br, result)
			if opt.OnPartial != nil {
				opt.OnPartial(result)
			}
			if opt.OnLine != nil && result.Raw != "" {
				emitRawLines(result.Raw, opt.OnLine)
			}
			result.ASPathNodes = withQueriedNode(e.buildNodeASPathMapFor(ctx, query.Target, node.ID), node, br)
			e.applyBGPASPath(ctx, br, query.Target, result, opt)
		}
		return nil
	})

	if err == nil && opt.OnLine != nil && result.Raw != "" && !linesStreamed && query.Command != domain.CmdBGPRoute {
		emitRawLines(result.Raw, opt.OnLine)
	}

	result.DurationMS = time.Since(start).Milliseconds()

	if err != nil && earlyStop.Load() {
		err = nil
	}

	if err != nil {
		result.Status = domain.StatusError
		result.ErrorCode = ClassifyError(err)
		result.ErrorMsg = SanitizeErrorMsg(err)
	} else {
		result.Status = domain.StatusDone
		result.ErrorCode = ""
		result.ErrorMsg = ""
	}

	slog.Info("query executed",
		"query_id", query.ID,
		"node_id", query.NodeID,
		"command", query.Command,
		"target", query.Target,
		"duration_ms", result.DurationMS,
		"error", result.ErrorMsg,
	)

	return result, nil
}

// interrupted reports whether a command was cut off after it had already produced
// output, so what arrived can still be shown.
func interrupted(ctx context.Context, linesStreamed bool) bool {
	return linesStreamed && ctx.Err() != nil
}

func (e *QueryEngine) enrichHops(ctx context.Context, hops []domain.Hop) {
	if e.geoDB == nil || len(hops) == 0 {
		return
	}
	const maxWorkers = 8
	sem := make(chan struct{}, maxWorkers)
	var wg sync.WaitGroup
	for i := range hops {
		if net.ParseIP(hops[i].IP) == nil {
			continue
		}
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			info, err := e.geoDB.ResolveASN(ctx, hops[idx].IP)
			if err == nil && info != nil && info.ASN > 0 {
				hops[idx].ASInfo = info
			}
		}(i)
	}
	wg.Wait()
}

func (e *QueryEngine) matchCommunities(ctx context.Context, nodeID int64, br *domain.BGPResult, result *domain.QueryResult) {
	if e.communityRepo == nil || br == nil {
		return
	}
	rules, err := e.communityRepo.GetActiveRulesForNode(ctx, nodeID)
	if err != nil || len(rules) == 0 {
		return
	}
	seen := map[int64]bool{}
	var allMatched []*domain.CommunityRule
	for i := range br.Routes {
		matched := domain.MatchCommunityRules(rules, br.Routes[i].Communities)
		br.Routes[i].MatchedRules = matched
		for _, rule := range matched {
			if rule == nil || seen[rule.ID] {
				continue
			}
			seen[rule.ID] = true
			allMatched = append(allMatched, rule)
		}
	}
	result.MatchedRules = allMatched
}

func (e *QueryEngine) lookupBGPRoutes(ctx context.Context, drv driver.NodeDriver, target string, queryNodeID int64, nodeType domain.NodeType) (*domain.BGPResult, error) {
	var br *domain.BGPResult
	var err error
	if e.bgpMgr != nil && e.bgpMgr.IsReady() && queryNodeID > 0 && e.bgpMgr.HasNeighbors(queryNodeID) {
		br, err = e.bgpMgr.BuildRouteResult(ctx, queryNodeID, target, e.nodeNameForNeighborIP(ctx))
	} else {
		br, err = drv.BGPRoute(ctx, target)
		if err != nil {
			return nil, err
		}
		bgp.EnsureBestAmongRoutes(br.Routes)
		bgp.SortRoutesBestFirst(br.Routes)
	}
	if err != nil {
		return nil, err
	}
	if nodeType != domain.NodeTypeLGNode {
		bgp.ApplyOriginASPathToRoutes(br.Routes, e.localAS())
	}
	return br, nil
}

// buildNodeASPathMap collects how every BGP-capable node reaches the target, so the
// frontend can draw one converging map instead of a single node's path. Nodes peering
// with the embedded speaker are read from the shared in-process RIB at no network cost;
// remote agents that serve BGP lookups are asked over their API.
func (e *QueryEngine) buildNodeASPathMap(ctx context.Context, prefix string) []domain.NodeASPath {
	return e.buildNodeASPathMapFor(ctx, prefix, 0)
}

// buildNodeASPathMapFor counts the queried node toward the minimum, since withQueriedNode
// adds it to the map afterwards.
func (e *QueryEngine) buildNodeASPathMapFor(ctx context.Context, prefix string, queriedID int64) []domain.NodeASPath {
	if e.nodeRepo == nil {
		return nil
	}
	nodes, err := e.nodeRepo.GetActive(ctx)
	if err != nil {
		return nil
	}

	compatible := nodes[:0:0]
	for _, n := range nodes {
		if n != nil && n.AddressFamily.CheckTarget(prefix) == nil {
			compatible = append(compatible, n)
		}
	}
	ribNodes, agentNodes := e.splitMapNodes(compatible)
	// With fewer than two nodes the map only repeats the AS path map above it.
	count := len(ribNodes) + len(agentNodes)
	if count == 1 && queriedID > 0 {
		only := int64(0)
		if len(ribNodes) == 1 {
			only = ribNodes[0].ID
		} else {
			only = agentNodes[0].ID
		}
		if only != queriedID {
			count++
		}
	}
	if count < 2 {
		return nil
	}

	var paths []domain.NodeASPath
	if len(ribNodes) > 0 {
		paths = append(paths, e.bgpMgr.BuildNodeASPaths(
			ctx, ribNodes, prefix, e.localAS(), e.nodeNameForNeighborIP(ctx),
		)...)
	}
	return append(paths, e.agentNodeASPaths(ctx, agentNodes, prefix)...)
}

// withQueriedNode keeps the queried node on the map even when it was not one of the
// nodes the map reads, using the result already computed for it.
func withQueriedNode(paths []domain.NodeASPath, node *domain.Node, br *domain.BGPResult) []domain.NodeASPath {
	if len(paths) == 0 {
		return paths
	}
	for _, p := range paths {
		if p.NodeID == node.ID {
			return paths
		}
	}
	routes := append([]domain.BGPRoute(nil), br.Routes...)
	return append(bgp.RoutesToNodeASPaths(node.ID, node.Name, routes), paths...)
}

// splitMapNodes sorts the nodes into the two ways their routes can be read: the local RIB
// for nodes holding a session with the embedded speaker, and the agent API for remote
// nodes that answer BGP lookups themselves.
func (e *QueryEngine) splitMapNodes(nodes []*domain.Node) ([]bgp.MapNode, []*domain.Node) {
	ribReady := e.bgpMgr != nil && e.bgpMgr.IsReady()
	var ribNodes []bgp.MapNode
	var agentNodes []*domain.Node

	for _, n := range nodes {
		if n == nil || !n.CanExecute(domain.CmdBGPRoute) {
			continue
		}
		if ribReady && hasActiveBGPSession(e.bgpMgr, n.ID) {
			ribNodes = append(ribNodes, bgp.MapNode{ID: n.ID, Name: n.Name, Type: n.Type})
			continue
		}
		// lookupBGPRoutes answers for nodes with neighbors from the RIB alone.
		if ribReady && e.bgpMgr.HasNeighbors(n.ID) {
			continue
		}
		if n.Type == domain.NodeTypeLGNode {
			agentNodes = append(agentNodes, n)
		}
	}
	return ribNodes, agentNodes
}

// agentNodeASPaths asks remote agents for their own view of the target. Unlike the RIB
// reads these are HTTP round trips, so they share one bounded budget and a slow or broken
// agent degrades to a no-route entry instead of holding up the map.
func (e *QueryEngine) agentNodeASPaths(ctx context.Context, nodes []*domain.Node, prefix string) []domain.NodeASPath {
	if len(nodes) == 0 {
		return nil
	}

	// Other nodes' output must not stream into the queried node's result.
	ctx, cancel := context.WithTimeout(domain.WithOnLine(ctx, nil), agentNodeMapTimeout)
	defer cancel()

	perNode := make([][]domain.NodeASPath, len(nodes))
	sem := make(chan struct{}, agentNodeMapFanout)
	var wg sync.WaitGroup

	for i, node := range nodes {
		wg.Add(1)
		go func(idx int, n *domain.Node) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			perNode[idx] = e.agentNodeASPath(ctx, n, prefix)
		}(i, node)
	}
	wg.Wait()

	var paths []domain.NodeASPath
	for _, entries := range perNode {
		paths = append(paths, entries...)
	}
	return paths
}

func (e *QueryEngine) agentNodeASPath(ctx context.Context, node *domain.Node, prefix string) []domain.NodeASPath {
	drv, err := driver.NewDriver(node, e.driverConfig())
	if err != nil {
		return bgp.NoRouteNodeASPaths(node.ID, node.Name)
	}
	br, err := drv.BGPRoute(ctx, prefix)
	if err != nil || br == nil {
		return bgp.NoRouteNodeASPaths(node.ID, node.Name)
	}
	// Agent results carry a full path already, so no local AS is prepended — the same rule
	// lookupBGPRoutes applies to lg_node results.
	bgp.EnsureBestAmongRoutes(br.Routes)
	return bgp.RoutesToNodeASPaths(node.ID, node.Name, br.Routes)
}

func (e *QueryEngine) nodeName(ctx context.Context, nodeID int64) string {
	if e.nodeRepo == nil || nodeID == 0 {
		return ""
	}
	node, err := e.nodeRepo.GetByID(ctx, nodeID)
	if err != nil || node == nil {
		return ""
	}
	return node.Name
}

// nodeNameForNeighborIP resolves a neighbor IP to its node's name, memoizing lookups.
// The resolver is handed to bgp.BuildNodeASPaths, which calls it from several
// per-node goroutines at once, so the cache is guarded.
func (e *QueryEngine) nodeNameForNeighborIP(ctx context.Context) func(string) string {
	var mu sync.RWMutex
	cache := map[int64]string{}
	return func(neighborIP string) string {
		if e.bgpMgr == nil {
			return ""
		}
		nodeID, ok := e.bgpMgr.NodeIDForNeighborIP(neighborIP)
		if !ok {
			return ""
		}
		mu.RLock()
		name, ok := cache[nodeID]
		mu.RUnlock()
		if ok {
			return name
		}
		name = e.nodeName(ctx, nodeID)
		mu.Lock()
		cache[nodeID] = name
		mu.Unlock()
		return name
	}
}

func (e *QueryEngine) attachRouteNodeNames(ctx context.Context, br *domain.BGPResult, queryNodeID int64) {
	if br == nil || len(br.Routes) == 0 {
		return
	}
	fallback := e.nodeName(ctx, queryNodeID)
	for i := range br.Routes {
		if br.Routes[i].NodeName == "" {
			br.Routes[i].NodeName = fallback
		}
	}
}

func (e *QueryEngine) localAS() uint32 {
	if e.bgpMgr != nil {
		if v := e.bgpMgr.LocalAS(); v > 0 {
			return v
		}
	}
	return e.bgpLocalAS
}

func (e *QueryEngine) applyBGPASPath(ctx context.Context, br *domain.BGPResult, target string, result *domain.QueryResult, opt ExecuteOption) {
	if br == nil {
		return
	}

	if bgp.HasRouteASPath(br) {
		route := bgp.BestRoute(br.Routes)
		result.ASPathPrefix = route.Prefix
		result.ASPath = append([]uint32(nil), route.ASPath...)
		e.emitASPathPartial(result, opt)
		e.enrichASPath(ctx, br, result, opt)
		return
	}

	if br.TargetAS == nil {
		bgp.EnrichResultTargetAS(ctx, e.geoDB, br, target)
	}
	if br.TargetAS != nil && br.TargetAS.ASN != 0 {
		result.ASPath = []uint32{br.TargetAS.ASN}
		result.ASPathPrefix = strings.TrimSpace(target)
		e.emitASPathPartial(result, opt)
		e.ensureTargetASInResult(br, result, opt)
	}
	// The other nodes on the map still need their AS labels.
	if len(result.ASPathNodes) > 0 {
		e.enrichASPath(ctx, br, result, opt)
	}
}

func (e *QueryEngine) ensureTargetASInResult(br *domain.BGPResult, result *domain.QueryResult, opt ExecuteOption) {
	if br == nil || br.TargetAS == nil || br.TargetAS.ASN == 0 {
		return
	}
	targetAS := *br.TargetAS
	for _, entry := range result.ASPathEnriched {
		if entry.ASN == targetAS.ASN {
			return
		}
	}
	result.ASPathEnriched = append(result.ASPathEnriched, targetAS)
	e.emitASPathPartial(result, opt)
}

func (e *QueryEngine) emitASPathPartial(result *domain.QueryResult, opt ExecuteOption) {
	if opt.OnPartial == nil || (len(result.ASPath) == 0 && len(result.ASPathNodes) == 0) {
		return
	}
	opt.OnPartial(&domain.QueryResult{
		ASPath:         append([]uint32(nil), result.ASPath...),
		ASPathPrefix:   result.ASPathPrefix,
		ASPathEnriched: append([]domain.ASInfo(nil), result.ASPathEnriched...),
		ASPathNodes:    append([]domain.NodeASPath(nil), result.ASPathNodes...),
	})
}

func (e *QueryEngine) enrichASPath(ctx context.Context, br *domain.BGPResult, result *domain.QueryResult, opt ExecuteOption) {
	if br == nil {
		return
	}
	if route := bgp.BestRoute(br.Routes); route != nil {
		if len(result.ASPath) == 0 {
			result.ASPath = append([]uint32(nil), route.ASPath...)
		}
		if result.ASPathPrefix == "" {
			result.ASPathPrefix = route.Prefix
		}
	}
	asns := collectBGPASPathASNs(result, br)
	if e.geoDB == nil || len(asns) == 0 {
		e.emitASPathPartial(result, opt)
		return
	}

	known := make(map[uint32]domain.ASInfo, len(result.ASPathEnriched))
	for _, info := range result.ASPathEnriched {
		known[info.ASN] = info
	}
	ctx, cancel := context.WithTimeout(ctx, asPathEnrichTimeout)
	defer cancel()
	enriched := make([]domain.ASInfo, len(asns))
	sem := make(chan struct{}, asPathEnrichFanout)
	var wg sync.WaitGroup
	for i, asn := range asns {
		if info, ok := known[asn]; ok {
			enriched[i] = info
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			enriched[i] = e.lookupPathAS(ctx, asn)
		}()
	}
	wg.Wait()
	result.ASPathEnriched = enriched
	e.emitASPathPartial(result, opt)
}

func (e *QueryEngine) lookupPathAS(ctx context.Context, asn uint32) domain.ASInfo {
	info, err := lookupASForPath(e.geoDB, ctx, asn)
	if err != nil || info == nil || (info.OrgName == "" && info.ShortName == "" && info.CountryCode == "") {
		return domain.ASInfo{ASN: asn}
	}
	out := *info
	out.ASN = asn
	if out.CountryCode != "" && out.FlagEmoji == "" {
		out.FlagEmoji = geo.CountryToFlag(out.CountryCode)
	}
	return out
}

func collectBGPASPathASNs(result *domain.QueryResult, br *domain.BGPResult) []uint32 {
	seen := map[uint32]bool{}
	var asns []uint32
	add := func(path []uint32) {
		for _, asn := range path {
			if asn == 0 || seen[asn] {
				continue
			}
			seen[asn] = true
			asns = append(asns, asn)
		}
	}
	if result != nil {
		add(result.ASPath)
	}
	if br != nil {
		for i := range br.Routes {
			add(br.Routes[i].ASPath)
		}
	}
	if result != nil {
		for i := range result.ASPathNodes {
			add(result.ASPathNodes[i].ASPath)
		}
	}
	return asns
}

func SanitizeErrorMsg(err error) string {
	switch {
	case errors.Is(err, domain.ErrNodeNotFound):
		return "node not found"
	case errors.Is(err, domain.ErrCommandDisabled):
		return "command not enabled for this node"
	case errors.Is(err, domain.ErrDNSNotFound):
		return "dns resolution failed"
	case target.FamilyError(err) != nil:
		return target.FamilyError(err).Error()
	case errors.Is(err, domain.ErrInvalidTarget):
		return "invalid target"
	case errors.Is(err, domain.ErrTimeout):
		return "command timed out"
	case errors.Is(err, domain.ErrRateLimited):
		return "rate limit exceeded"
	case errors.Is(err, domain.ErrQueryPoolFull):
		return "server is busy, try again later"
	default:
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "command timed out"
		}
		return "command execution failed"
	}
}

func ClassifyError(err error) string {
	switch {
	case errors.Is(err, domain.ErrNodeNotFound):
		return "NODE_NOT_FOUND"
	case errors.Is(err, domain.ErrCommandDisabled):
		return "COMMAND_DISABLED"
	case errors.Is(err, domain.ErrDNSNotFound):
		return "DNS_NOT_FOUND"
	case errors.Is(err, domain.ErrIPv4Only):
		return "IPV4_ONLY"
	case errors.Is(err, domain.ErrIPv6Only):
		return "IPV6_ONLY"
	case errors.Is(err, domain.ErrNoIPv4Record):
		return "NO_IPV4_RECORD"
	case errors.Is(err, domain.ErrNoIPv6Record):
		return "NO_IPV6_RECORD"
	case errors.Is(err, domain.ErrInvalidTarget):
		return "INVALID_TARGET"
	case errors.Is(err, domain.ErrTimeout):
		return "COMMAND_TIMEOUT"
	case errors.Is(err, circuitbreaker.ErrCircuitOpen):
		return "NODE_UNAVAILABLE"
	case errors.Is(err, domain.ErrQueryPoolFull):
		return "POOL_FULL"
	case errors.Is(err, domain.ErrRateLimited):
		return "RATE_LIMITED"
	default:
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "COMMAND_TIMEOUT"
		}
		return "INTERNAL_ERROR"
	}
}
