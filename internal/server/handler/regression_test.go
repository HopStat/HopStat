package handler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/HopStat/HopStat/internal/bgp"
	"github.com/HopStat/HopStat/internal/config"
	"github.com/HopStat/HopStat/internal/domain"
	"github.com/HopStat/HopStat/internal/geo"
	"github.com/HopStat/HopStat/internal/quickqueries"
	"github.com/HopStat/HopStat/internal/server/middleware"
	"github.com/HopStat/HopStat/internal/store/queries"
	"github.com/HopStat/HopStat/internal/store/repo"
	"github.com/gin-gonic/gin"
)

func withID(c *gin.Context, id any) *gin.Context {
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(id)}}
	return c
}

func TestGetPublicNodeHidesAgentDetails(t *testing.T) {
	db := setupDB(t)
	node, err := repo.NewNodeRepo(db, "").Create(context.Background(), &domain.Node{
		Name: "n", Type: domain.NodeTypeLGNode, Active: true,
		AgentURL: "http://127.0.0.1:9", AgentToken: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	refreshTestSiteCache(t, db)

	for id, want := range map[string]int{"x": 400, "999": 404, fmt.Sprint(node.ID): 200} {
		c, w := setupContext(db, http.MethodGet, "/nodes/"+id, "")
		GetPublicNode()(withID(c, id))
		if w.Code != want {
			t.Fatalf("id %s: status = %d", id, w.Code)
		}
		if body := w.Body.String(); strings.Contains(body, "secret") || strings.Contains(body, "127.0.0.1") {
			t.Fatalf("leaked agent details: %s", body)
		}
	}
}

func TestNodeCoordinates(t *testing.T) {
	db := setupDB(t)
	c, w := setupAdminContext(db, http.MethodPost, "/admin/nodes", `{"name":"n","type":"standalone","lat":91}`, 1)
	CreateNode(db, "")(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("create status = %d", w.Code)
	}

	lat, lon := 41.0, 29.0
	r := repo.NewNodeRepo(db, "")
	node, _ := r.Create(context.Background(), &domain.Node{Name: "n", Type: domain.NodeTypeStandalone, Active: true, Lat: &lat, Lon: &lon})
	update := func(body string) int {
		c, w := setupAdminContext(db, http.MethodPut, "/", body, 1)
		UpdateNode(db, "")(withID(c, node.ID))
		return w.Code
	}
	for _, body := range []string{`{"lat":"x"}`, `{"lon":181}`} {
		if code := update(body); code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d", body, code)
		}
	}
	if code := update(`{"lat":null,"city":""}`); code != http.StatusOK {
		t.Fatalf("clear status = %d", code)
	}
	got, _ := r.GetByID(context.Background(), node.ID)
	if got.Lat != nil || got.Lon == nil || *got.Lon != 29 {
		t.Fatalf("lat=%v lon=%v", got.Lat, got.Lon)
	}
}

func TestDeleteNodeCommunityRefreshFailure(t *testing.T) {
	db := setupDB(t)
	node, _ := repo.NewNodeRepo(db, "").Create(context.Background(), &domain.Node{Name: "n", Type: domain.NodeTypeStandalone, Active: true})
	prev := refreshCommunitiesCacheFn
	refreshCommunitiesCacheFn = func(*sql.DB) error { return errors.New("refresh fail") }
	t.Cleanup(func() { refreshCommunitiesCacheFn = prev })
	c, w := setupAdminContext(db, http.MethodDelete, "/", "", 1)
	DeleteNode(db, "", nil)(withID(c, node.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
}

func TestUpdateAccountRejectsLongPassword(t *testing.T) {
	db := setupDB(t)
	body := fmt.Sprintf(`{"email":"a@b.co","current_password":"x","new_password":"%s"}`, strings.Repeat("a", 73))
	c, w := setupAdminContext(db, http.MethodPut, "/", body, 1)
	UpdateAccount(db)(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", w.Code)
	}
}

func TestCommunityRuleNodeScope(t *testing.T) {
	req := communityRuleRequest{Community: "1:1", Scope: "node"}
	if _, msg := req.rule(0); msg == "" {
		t.Fatal("expected node_id to be required")
	}
	id := int64(3)
	req.NodeID = &id
	rule, msg := req.rule(0)
	if msg != "" || rule.NodeID == nil || *rule.NodeID != 3 {
		t.Fatalf("rule=%+v msg=%q", rule, msg)
	}
}

func TestStreamResultKeepaliveAndExpiry(t *testing.T) {
	prevBeat, prevPoll := streamResultHeartbeat, streamResultPollInterval
	streamResultHeartbeat, streamResultPollInterval = 0, 5*time.Millisecond
	t.Cleanup(func() { streamResultHeartbeat, streamResultPollInterval = prevBeat, prevPoll })

	queryID := "keepalive-expiry"
	queryStore.SetRunning(queryID)
	go func() {
		time.Sleep(20 * time.Millisecond)
		queryStore.Delete(queryID)
	}()
	c, w := setupContext(nil, http.MethodGet, "/", "")
	StreamResult(nil)(withID(c, queryID))
	if !strings.Contains(w.Body.String(), ": keepalive") {
		t.Fatalf("body = %q", w.Body.String())
	}
}

func TestTracerouteIPv6AndLeadingTimeouts(t *testing.T) {
	if got := tracerouteLineIP(" 1  2001:4860:4860::8888  1.0 ms"); got != "2001:4860:4860::8888" {
		t.Fatalf("bare ipv6 = %q", got)
	}
	if got := tracerouteLineIP(" 1  dns.google (2001:4860:4860::8888)  1.0 ms"); got != "2001:4860:4860::8888" {
		t.Fatalf("ipv6 = %q", got)
	}
	probes := splitTracerouteProbes("* a (1.1.1.1) 1 ms b (8.8.8.8) 2 ms")
	if len(probes) != 2 || !strings.HasPrefix(probes[0], "*") {
		t.Fatalf("probes = %q", probes)
	}
}

func TestQuickQueryTargetRules(t *testing.T) {
	for _, tc := range []struct {
		cmd, target string
		want        bool
	}{
		{"ping", "8.8.8.0/24", false},
		{"ping", "10.0.0.1", false},
		{"bgp_route", "10.0.0.0/8", false},
		{"bgp_route", "example.com", true},
		{"ping", "example.com", true},
	} {
		if got := validQuickQueryTarget(tc.cmd, tc.target); got != tc.want {
			t.Errorf("%s %s = %v", tc.cmd, tc.target, got)
		}
	}
}

func TestAgentCapabilitiesDefault(t *testing.T) {
	c, w := setupContext(nil, http.MethodGet, "/", "")
	c.Set(middleware.AgentNodeKey, &domain.Node{ID: 1})
	agentCapabilities(c)
	if !strings.Contains(w.Body.String(), "bgp_route") {
		t.Fatalf("body = %q", w.Body.String())
	}
}

func TestAgentBGPRouteFromRIB(t *testing.T) {
	mgr := bgp.NewSessionManager(config.BGPConfig{LocalAS: 65000, RouterID: "10.0.0.1", ListenPort: freeListenPort(t)})
	if err := mgr.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer mgr.Stop()
	call := func(node *domain.Node) (int, string) {
		c, w := setupContext(nil, http.MethodPost, "/", `{"prefix":"8.8.8.8"}`)
		c.Set(middleware.AgentNodeKey, node)
		agentBGPRoute(testConfig(), mgr, geo.New("", ""))(c)
		return w.Code, w.Body.String()
	}
	if code, _ := call(&domain.Node{ID: 1, EnabledCmds: []domain.CommandType{domain.CmdPing}}); code != http.StatusForbidden {
		t.Fatalf("disabled status = %d", code)
	}
	if err := mgr.AddNeighbor(&domain.BGPNeighbor{ID: 1, NodeID: 1, LocalAS: 65000, RemoteAS: 65001, PeeringIP: "127.0.0.1", NeighborIP: "127.0.0.2", PassiveMode: true}); err != nil {
		t.Fatal(err)
	}
	if code, body := call(&domain.Node{ID: 1}); code != http.StatusOK {
		t.Fatalf("status = %d body = %s", code, body)
	}
}

func TestUpdateBGPNeighborRollbackFailure(t *testing.T) {
	db := setupDB(t)
	node, _ := repo.NewNodeRepo(db, "").Create(context.Background(), &domain.Node{Name: "n", Type: domain.NodeTypeStandalone, Active: true})
	neighbor, err := repo.NewBGPNeighborRepo(db).Create(context.Background(), &domain.BGPNeighbor{
		NodeID: node.ID, LocalAS: 65000, RemoteAS: 174, PeeringIP: "10.0.0.1", NeighborIP: "10.0.0.2",
	})
	if err != nil {
		t.Fatal(err)
	}
	prev := bgpMgrUpdateNeighbor
	bgpMgrUpdateNeighbor = func(*bgp.SessionManager, *domain.BGPNeighbor) error {
		_, _ = db.Exec(`DROP TABLE IF EXISTS bgp_neighbors`)
		return errors.New("update fail")
	}
	t.Cleanup(func() { bgpMgrUpdateNeighbor = prev })
	body := fmt.Sprintf(`{"node_id":%d,"remote_as":174,"peering_ip":"10.0.0.1","neighbor_ip":"10.0.0.2"}`, node.ID)
	c, w := setupAdminContext(db, http.MethodPut, "/", body, 1)
	cfg := config.BGPConfig{LocalAS: 65000}
	UpdateBGPNeighbor(db, bgp.NewSessionManager(cfg), cfg)(withID(c, neighbor.ID))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", w.Code)
	}
}

func TestSubmitQueryProtocolAllowlist(t *testing.T) {
	db := setupDB(t)
	cfg := testConfig()
	for protocol, want := range map[string]int{
		"":                        http.StatusNotFound,
		"ipv4":                    http.StatusNotFound,
		"ipv6":                    http.StatusNotFound,
		"icmp":                    http.StatusNotFound,
		strings.Repeat("a", 4096): http.StatusNotFound,
	} {
		body := fmt.Sprintf(`{"node_id":999,"command":"ping","target":"8.8.8.8","protocol":%q}`, protocol)
		c, w := setupContext(db, http.MethodPost, "/query", body)
		SubmitQuery(db, cfg, nil, nil)(c)
		if w.Code != want {
			t.Fatalf("protocol %.10q: status = %d, want %d", protocol, w.Code, want)
		}
	}
}

func TestDeleteNodeClearsQuickQueries(t *testing.T) {
	db := setupDB(t)
	ctx := context.Background()
	r := repo.NewNodeRepo(db, "")
	gone, _ := r.Create(ctx, &domain.Node{Name: "gone", Type: domain.NodeTypeStandalone, Active: true})
	kept, _ := r.Create(ctx, &domain.Node{Name: "kept", Type: domain.NodeTypeStandalone, Active: true})
	q := queries.New(db)
	bound, err := q.CreateQuickQuery(ctx, &queries.QuickQuery{Command: "ping", Name: "a", Target: "1.1.1.1", NodeID: sql.NullInt64{Int64: gone.ID, Valid: true}, Active: 1})
	if err != nil {
		t.Fatal(err)
	}
	other, err := q.CreateQuickQuery(ctx, &queries.QuickQuery{Command: "ping", Name: "b", Target: "8.8.8.8", NodeID: sql.NullInt64{Int64: kept.ID, Valid: true}, Active: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := quickqueries.Load(db); err != nil {
		t.Fatal(err)
	}

	c, w := setupAdminContext(db, http.MethodDelete, "/", "", 1)
	DeleteNode(db, "", nil)(withID(c, gone.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if got, _ := q.GetQuickQueryByID(ctx, bound.ID); got.NodeID.Valid {
		t.Fatalf("stored node_id = %+v", got.NodeID)
	}
	seen := 0
	for _, item := range quickqueries.All() {
		switch item.ID {
		case bound.ID:
			seen++
			if item.NodeID != nil {
				t.Fatalf("cached node_id = %d", *item.NodeID)
			}
		case other.ID:
			seen++
			if item.NodeID == nil || *item.NodeID != kept.ID {
				t.Fatalf("unrelated quick query changed: %v", item.NodeID)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("found %d quick queries in cache", seen)
	}
}

func TestDeleteNodeQuickQueryFailures(t *testing.T) {
	db := setupDB(t)
	r := repo.NewNodeRepo(db, "")
	node, _ := r.Create(context.Background(), &domain.Node{Name: "n", Type: domain.NodeTypeStandalone, Active: true})
	prev := quickQueriesRefreshFn
	quickQueriesRefreshFn = func(*sql.DB) error { return errors.New("refresh fail") }
	t.Cleanup(func() { quickQueriesRefreshFn = prev })
	c, w := setupAdminContext(db, http.MethodDelete, "/", "", 1)
	DeleteNode(db, "", nil)(withID(c, node.ID))
	if w.Code != http.StatusOK {
		t.Fatalf("refresh failure status = %d", w.Code)
	}

	node, _ = r.Create(context.Background(), &domain.Node{Name: "m", Type: domain.NodeTypeStandalone, Active: true})
	if _, err := db.Exec(`DROP TABLE quick_queries`); err != nil {
		t.Fatal(err)
	}
	c, w = setupAdminContext(db, http.MethodDelete, "/", "", 1)
	DeleteNode(db, "", nil)(withID(c, node.ID))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("clear failure status = %d", w.Code)
	}
}
