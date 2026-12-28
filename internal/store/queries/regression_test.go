package queries

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestListAuditLogsRowsError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"c"}).AddRow(1))
	cols := []string{"id", "created_at", "source_ip", "user_id", "node_id", "command", "params", "duration_ms", "success", "error_msg", "name"}
	mock.ExpectQuery("SELECT a.id").WillReturnRows(sqlmock.NewRows(cols).AddRow(1, "", "", nil, nil, "", "", 0, 1, "", "").RowError(0, errors.New("rows failed")))
	if _, _, err := New(db).ListAuditLogs(context.Background(), &AuditFilter{}); err == nil {
		t.Fatal("expected rows error")
	}
}

func TestListAuditLogsPaging(t *testing.T) {
	db, q := setupTestDB(t)
	ctx := context.Background()
	for range 3 {
		if _, err := db.Exec(`INSERT INTO audit_log (created_at, source_ip, command) VALUES ('2024-01-01 00:00:00', '1.1.1.1', 'ping')`); err != nil {
			t.Fatal(err)
		}
	}
	logs, _, err := q.ListAuditLogs(ctx, &AuditFilter{Limit: 2})
	if err != nil || len(logs) != 2 || logs[0].ID != 3 || logs[1].ID != 2 {
		t.Fatalf("logs = %+v err %v", logs, err)
	}
	logs, total, err := q.ListAuditLogs(ctx, &AuditFilter{Limit: 200, Page: math.MaxInt})
	if err != nil || len(logs) != 0 || total != 3 {
		t.Fatalf("overflow page: logs=%d total=%d err=%v", len(logs), total, err)
	}
}

func TestSetSettingsIsAtomic(t *testing.T) {
	db, q := setupTestDB(t)
	if _, err := db.Exec(`CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL CHECK (value != 'bad'))`); err != nil {
		t.Fatal(err)
	}
	if err := q.SetSettings(map[string]string{"a": "ok", "b": "bad", "c": "ok"}); err == nil {
		t.Fatal("expected error")
	}
	all, err := q.GetSettings()
	if err != nil || len(all) != 0 {
		t.Fatalf("settings = %v err %v", all, err)
	}
}

func TestListAuditLogsDateRange(t *testing.T) {
	db, q := setupTestDB(t)
	if _, err := db.Exec(`INSERT INTO audit_log (created_at, source_ip, command) VALUES ('2024-01-01 10:00:00', 'a', 'ping'), ('2024-01-03 10:00:00', 'a', 'ping')`); err != nil {
		t.Fatal(err)
	}
	logs, total, err := q.ListAuditLogs(context.Background(), &AuditFilter{From: "2024-01-01", To: "2024-01-01"})
	if err != nil || total != 1 || len(logs) != 1 {
		t.Fatalf("logs=%d total=%d err=%v", len(logs), total, err)
	}
}

func TestClearQuickQueryNode(t *testing.T) {
	db, q := setupMigratedDB(t)
	ctx := context.Background()
	if _, err := db.Exec(`UPDATE quick_queries SET node_id = 7`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO quick_queries (command, name, target, node_id) VALUES ('ping', 'other', '1.1.1.1', 8)`); err != nil {
		t.Fatal(err)
	}
	if err := q.ClearQuickQueryNode(ctx, 7); err != nil {
		t.Fatal(err)
	}
	items, err := q.GetAllQuickQueries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Name == "other" {
			if item.NodeID.Int64 != 8 {
				t.Fatalf("unrelated quick query changed: %+v", item.NodeID)
			}
		} else if item.NodeID.Valid {
			t.Fatalf("node_id still set: %+v", item.NodeID)
		}
	}
}
