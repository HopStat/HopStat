package querystore

import (
	"testing"
	"time"

	"github.com/HopStat/HopStat/internal/domain"
)

func TestExpiryRelativeToCompletion(t *testing.T) {
	s := New()
	defer s.Stop()

	s.SetRunning("q")
	s.mu.Lock()
	e := s.results["q"]
	start := e.createdAt
	if s.expired(e, start.Add(maxQueryTimeout)) {
		t.Fatal("running query expired before the maximum query timeout")
	}
	if !s.expired(e, start.Add(s.runningExpiry+time.Second)) {
		t.Fatal("abandoned running query never expires")
	}
	e.createdAt = time.Now().Add(-maxQueryTimeout)
	s.mu.Unlock()

	s.Set("q", &domain.QueryResult{ID: "q", Status: domain.StatusDone})
	s.mu.Lock()
	done := e.completedAt
	if done.IsZero() || s.expired(e, done.Add(time.Minute)) {
		t.Fatal("long query expired right after completion")
	}
	if !s.expired(e, done.Add(s.expiry+time.Second)) {
		t.Fatal("finished query did not expire")
	}
	s.mu.Unlock()

	s.Set("q", &domain.QueryResult{ID: "q", Status: domain.StatusDone})
	s.mu.Lock()
	if !e.completedAt.Equal(done) {
		t.Fatal("rewriting a finished query moved its completion time")
	}
	s.mu.Unlock()

	s.Set("q", &domain.QueryResult{ID: "q", Status: domain.StatusRunning})
	s.mu.Lock()
	if !e.completedAt.IsZero() {
		t.Fatal("running result kept a completion time")
	}
	s.mu.Unlock()
	s.Stop()
}
