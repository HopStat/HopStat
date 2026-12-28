package store

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"golang.org/x/crypto/bcrypt"
)

func migrateUpTo(t *testing.T, db *sql.DB, last int) {
	t.Helper()
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at DATETIME DEFAULT CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	for i, m := range migrationsList()[:last] {
		if err := runMigration(db.Begin, i+1, m); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMigrateV8KeepsAuditUser(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	migrateUpTo(t, db, 7)
	if _, err := db.Exec(`INSERT INTO audit_log (source_ip, user_id, command) VALUES ('1.1.1.1', 1, 'ping')`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	var userID sql.NullInt64
	if err := db.QueryRow(`SELECT user_id FROM audit_log`).Scan(&userID); err != nil || !userID.Valid {
		t.Fatalf("user_id = %+v err %v", userID, err)
	}
	var fk int
	if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys = %d err %v", fk, err)
	}
}

func TestMigrateV16KeepsChildRows(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	migrateUpTo(t, db, 15)
	if _, err := db.Exec(`
PRAGMA foreign_keys=OFF;
DROP TABLE nodes;
CREATE TABLE nodes (
	id INTEGER PRIMARY KEY, name TEXT, description TEXT, node_type TEXT, pop_id INTEGER,
	credential_id INTEGER, active INTEGER DEFAULT 1, bgp_router_id TEXT, bgp_local_as INTEGER,
	bgp_peer_as INTEGER, bgp_peer_addr TEXT, bgp_peer_port INTEGER, bgp_auth_pwd TEXT,
	bgp_passive INTEGER, bgp_tools_source_ip TEXT, agent_url TEXT, enabled_cmds TEXT DEFAULT '[]',
	created_at TEXT, updated_at TEXT, agent_token TEXT, is_default INTEGER DEFAULT 0
);
INSERT INTO nodes (id, name, node_type, created_at, updated_at) VALUES (1, 'R1', 'standalone', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
INSERT INTO bgp_neighbors (node_id, local_as, remote_as, peering_ip, neighbor_ip) VALUES (1, 1, 2, '10.0.0.1', '10.0.0.2');
PRAGMA foreign_keys=ON;`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM bgp_neighbors`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("bgp_neighbors = %d err %v", n, err)
	}
}

func TestRunTableRebuildMigrationErrors(t *testing.T) {
	boom := errors.New("boom")
	newMock := func(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db, mock
	}
	fkOn := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"foreign_keys"}).AddRow(1) }

	db, _ := newMock(t)
	db.Close()
	if err := runTableRebuildMigration(db, 8, ""); err == nil {
		t.Fatal("expected conn error")
	}

	db, mock := newMock(t)
	mock.ExpectQuery("PRAGMA foreign_keys").WillReturnError(boom)
	if err := runTableRebuildMigration(db, 8, ""); !errors.Is(err, boom) {
		t.Fatalf("read err = %v", err)
	}

	db, mock = newMock(t)
	mock.ExpectQuery("PRAGMA foreign_keys").WillReturnRows(fkOn())
	mock.ExpectExec("PRAGMA foreign_keys=OFF").WillReturnError(boom)
	if err := runTableRebuildMigration(db, 8, ""); !errors.Is(err, boom) {
		t.Fatalf("disable err = %v", err)
	}

	db, mock = newMock(t)
	mock.ExpectQuery("PRAGMA foreign_keys").WillReturnRows(fkOn())
	mock.ExpectExec("PRAGMA foreign_keys=OFF").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectBegin()
	mock.ExpectExec("SELECT 1").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO schema_migrations").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	mock.ExpectExec("PRAGMA foreign_keys=ON").WillReturnError(boom)
	if err := runTableRebuildMigration(db, 8, "SELECT 1"); !errors.Is(err, boom) {
		t.Fatalf("restore err = %v", err)
	}
}

func TestMigrateReportsRebuildError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectExec("CREATE TABLE IF NOT EXISTS schema_migrations").WillReturnResult(sqlmock.NewResult(0, 0))
	rows := sqlmock.NewRows([]string{"version"})
	for v := 1; v < 8; v++ {
		rows.AddRow(v)
	}
	mock.ExpectQuery("SELECT version FROM schema_migrations").WillReturnRows(rows)
	mock.ExpectQuery("PRAGMA foreign_keys").WillReturnError(errors.New("boom"))
	if err := Migrate(db); err == nil {
		t.Fatal("expected error")
	}
}

func TestSetAdminPasswordAfterEmailChange(t *testing.T) {
	db := openTestDB(t)
	if _, err := db.Exec(`UPDATE users SET email = 'ops@example.com'`); err != nil {
		t.Fatal(err)
	}
	if err := SetAdminPassword(db, "recovered"); err != nil {
		t.Fatal(err)
	}
	var hash string
	if err := db.QueryRow(`SELECT password_hash FROM users`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte("recovered")); err != nil {
		t.Fatal(err)
	}
}

func TestAdminEmail(t *testing.T) {
	db := openTestDB(t)
	if email, err := AdminEmail(db); err != nil || email != DefaultAdminEmail {
		t.Fatalf("email = %q err %v", email, err)
	}
	if _, err := db.Exec(`UPDATE users SET email = 'ops@example.com'`); err != nil {
		t.Fatal(err)
	}
	if email, err := AdminEmail(db); err != nil || email != "ops@example.com" {
		t.Fatalf("renamed email = %q err %v", email, err)
	}
	if _, err := db.Exec(`DELETE FROM users`); err != nil {
		t.Fatal(err)
	}
	if _, err := AdminEmail(db); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("missing admin err = %v", err)
	}
}
