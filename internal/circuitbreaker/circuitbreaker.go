package circuitbreaker

import (
	"errors"
	"sync"
	"time"
)

var ErrCircuitOpen = errors.New("circuit breaker open")

type CircuitBreaker struct {
	mu               sync.Mutex
	failures         int
	lastFailure      time.Time
	state            cbState
	threshold        int
	resetTimeout     time.Duration
	halfOpenSeq      uint64
	halfOpenInFlight bool
}

type cbState int

const (
	cbClosed cbState = iota
	cbOpen
	cbHalfOpen
)

func New(threshold int, resetTimeout time.Duration) *CircuitBreaker {
	return &CircuitBreaker{
		threshold:    threshold,
		resetTimeout: resetTimeout,
		state:        cbClosed,
	}
}

func (cb *CircuitBreaker) Call(fn func() error) error {
	cb.mu.Lock()
	if cb.state == cbOpen && time.Since(cb.lastFailure) < cb.resetTimeout {
		cb.mu.Unlock()
		return ErrCircuitOpen
	}
	if cb.state == cbOpen {
		cb.state = cbHalfOpen
		cb.halfOpenSeq++
	}
	// Only allow one probe at a time in half-open state
	if cb.state == cbHalfOpen && cb.halfOpenInFlight {
		cb.mu.Unlock()
		return ErrCircuitOpen
	}
	if cb.state == cbHalfOpen {
		cb.halfOpenInFlight = true
	}
	seq := cb.halfOpenSeq
	cb.mu.Unlock()

	// A panicking fn counts as a failure, so a half-open probe cannot stay in flight forever.
	err := errPanic
	defer func() { cb.record(seq, err) }()
	err = fn()
	return err
}

var errPanic = errors.New("circuit breaker call panicked")

func (cb *CircuitBreaker) record(seq uint64, err error) {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	// Ignore results of calls admitted before the breaker last changed state.
	if cb.halfOpenSeq != seq {
		return
	}
	if err != nil {
		cb.failures++
		cb.lastFailure = time.Now()
		if cb.state == cbHalfOpen || cb.failures >= cb.threshold {
			cb.state = cbOpen
			cb.halfOpenSeq++
		}
		cb.halfOpenInFlight = false
		return
	}

	cb.failures = 0
	cb.state = cbClosed
	cb.halfOpenInFlight = false
}

func (cb *CircuitBreaker) State() string {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	switch cb.state {
	case cbClosed:
		return "closed"
	case cbOpen:
		return "open"
	case cbHalfOpen:
		return "half-open"
	}
	return "unknown"
}
