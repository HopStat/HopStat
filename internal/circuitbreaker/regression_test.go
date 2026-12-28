package circuitbreaker

import (
	"errors"
	"testing"
	"time"
)

func TestPanicReleasesHalfOpenProbe(t *testing.T) {
	cb := New(1, 0)
	_ = cb.Call(func() error { return errors.New("fail") })
	func() {
		defer func() { _ = recover() }()
		_ = cb.Call(func() error { panic("boom") })
	}()
	if cb.State() != "open" {
		t.Fatalf("state = %s", cb.State())
	}
	if err := cb.Call(func() error { return nil }); err != nil {
		t.Fatalf("next probe err = %v", err)
	}
}

func TestStaleSuccessDoesNotCloseOpenBreaker(t *testing.T) {
	cb := New(1, time.Hour)
	_ = cb.Call(func() error {
		_ = cb.Call(func() error { return errors.New("fail") })
		return nil
	})
	if cb.State() != "open" {
		t.Fatalf("state = %s", cb.State())
	}
}
