package handler

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/HopStat/HopStat/internal/domain"
	"github.com/HopStat/HopStat/internal/server/middleware"
	"github.com/HopStat/HopStat/internal/store/repo"
)

func TestNodeAddressFamily(t *testing.T) {
	db := setupDB(t)
	c, w := setupAdminContext(db, http.MethodPost, "/", `{"name":"n","type":"standalone","address_family":"ipv5"}`, 1)
	CreateNode(db, "")(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("create status = %d", w.Code)
	}
	c, w = setupAdminContext(db, http.MethodPost, "/", `{"name":"n","type":"standalone","active":true,"address_family":"ipv4"}`, 1)
	CreateNode(db, "")(c)
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"address_family":"ipv4"`) {
		t.Fatalf("create = %d %s", w.Code, w.Body)
	}
	r := repo.NewNodeRepo(db, "")
	nodes, _ := r.GetAll(context.Background())
	id := nodes[0].ID
	update := func(body string) int {
		c, w := setupAdminContext(db, http.MethodPut, "/", body, 1)
		UpdateNode(db, "")(withID(c, id))
		return w.Code
	}
	if code := update(`{"address_family":"x"}`); code != http.StatusBadRequest {
		t.Fatalf("update status = %d", code)
	}
	if code := update(`{"address_family":"ipv6"}`); code != http.StatusOK {
		t.Fatalf("update status = %d", code)
	}
	refreshTestSiteCache(t, db)

	c, w = setupContext(db, http.MethodPost, "/query", fmt.Sprintf(`{"node_id":%d,"command":"ping","target":"8.8.8.8"}`, id))
	SubmitQuery(db, testConfig(), nil, nil)(c)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "IPV6_ONLY") {
		t.Fatalf("query = %d %s", w.Code, w.Body)
	}

	c, w = setupAdminContext(db, http.MethodPost, "/", fmt.Sprintf(`{"command":"ping","name":"q","target":"8.8.8.8","node_id":%d}`, id), 1)
	CreateQuickQuery(db)(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("quick query status = %d", w.Code)
	}

	c, w = setupContext(nil, http.MethodPost, "/", `{"prefix":"8.8.8.8"}`)
	c.Set(middleware.AgentNodeKey, &domain.Node{ID: id, AddressFamily: domain.FamilyIPv6})
	agentBGPRoute(testConfig(), nil, nil)(c)
	if w.Code != http.StatusForbidden {
		t.Fatalf("agent status = %d", w.Code)
	}
}
