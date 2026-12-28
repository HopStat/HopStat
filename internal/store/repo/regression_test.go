package repo

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/HopStat/HopStat/internal/domain"
)

func TestNodeRepoPersistsLonAndCredentialID(t *testing.T) {
	db := setupRepoDB(t)
	r := NewNodeRepo(db, testCredKey)
	ctx := context.Background()
	lat, lon, cred := 41.0, 29.0, int64(7)
	created, err := r.Create(ctx, &domain.Node{Name: "geo", Type: domain.NodeTypeStandalone, Active: true, Lat: &lat, Lon: &lon, CredentialID: &cred})
	if err != nil {
		t.Fatal(err)
	}
	if created.Lon == nil || *created.Lon != lon {
		t.Fatalf("created Lon = %v", created.Lon)
	}
	updated, err := r.Update(ctx, created)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Lon == nil || *updated.Lon != lon || updated.CredentialID == nil || *updated.CredentialID != cred {
		t.Fatalf("updated = %+v", updated)
	}
}

func TestRepoUpdatesOfMissingRows(t *testing.T) {
	db := setupRepoDB(t)
	ctx := context.Background()
	nodes := NewNodeRepo(db, "")
	if _, err := nodes.Update(ctx, &domain.Node{ID: 99, Name: "x", Type: domain.NodeTypeStandalone}); !errors.Is(err, domain.ErrNodeNotFound) {
		t.Fatalf("node Update err = %v", err)
	}
	if err := nodes.UpdateEnabledCmds(ctx, 99, nil); !errors.Is(err, domain.ErrNodeNotFound) {
		t.Fatalf("UpdateEnabledCmds err = %v", err)
	}
	if _, err := NewBGPNeighborRepo(db).Update(ctx, &domain.BGPNeighbor{ID: 99, NodeID: 1}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("neighbor Update err = %v", err)
	}
	if _, err := NewCommunityRuleRepo(db).Update(ctx, &domain.CommunityRule{ID: 99, Community: "1:1"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("rule Update err = %v", err)
	}
}

func TestRepoCreateVanishedRow(t *testing.T) {
	ctx := context.Background()
	cases := map[string]func(db *sql.DB) error{
		"node": func(db *sql.DB) error {
			_, err := NewNodeRepo(db, "").Create(ctx, &domain.Node{Name: "x"})
			return err
		},
		"neighbor": func(db *sql.DB) error {
			_, err := NewBGPNeighborRepo(db).Create(ctx, &domain.BGPNeighbor{})
			return err
		},
		"rule": func(db *sql.DB) error {
			_, err := NewCommunityRuleRepo(db).Create(ctx, &domain.CommunityRule{})
			return err
		},
	}
	for name, create := range cases {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		mock.ExpectExec("INSERT INTO").WillReturnResult(sqlmock.NewResult(1, 1))
		mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows([]string{"id"}))
		if err := create(db); err == nil {
			t.Errorf("%s: expected error", name)
		}
		db.Close()
	}
}

func TestRepoMapsTimestamps(t *testing.T) {
	db := setupRepoDB(t)
	ctx := context.Background()
	node, err := NewNodeRepo(db, "").Create(ctx, &domain.Node{Name: "n", Type: domain.NodeTypeStandalone, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	n, err := NewBGPNeighborRepo(db).Create(ctx, &domain.BGPNeighbor{NodeID: node.ID, LocalAS: 1, RemoteAS: 2, PeeringIP: "10.0.0.1", NeighborIP: "10.0.0.2"})
	if err != nil || n.CreatedAt.IsZero() || n.UpdatedAt.IsZero() {
		t.Fatalf("neighbor = %+v err %v", n, err)
	}
	rule, err := NewCommunityRuleRepo(db).Create(ctx, &domain.CommunityRule{Community: "1:1", Severity: domain.SeverityInfo, Scope: "global", Active: true})
	if err != nil || rule.CreatedAt.IsZero() || rule.UpdatedAt.IsZero() {
		t.Fatalf("rule = %+v err %v", rule, err)
	}
}

func TestDecryptInvalidKey(t *testing.T) {
	if _, err := Decrypt("00", "zz"); err == nil {
		t.Fatal("expected key error")
	}
}
