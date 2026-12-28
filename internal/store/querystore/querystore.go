package querystore

import (
	"sync"
	"time"

	"github.com/HopStat/HopStat/internal/domain"
)

type entry struct {
	result         *domain.QueryResult
	lines          []string
	outputComplete bool
	linesMu        sync.Mutex
	notify         chan struct{}
	createdAt      time.Time
	completedAt    time.Time
}

// maxQueryTimeout is the longest query timeout settings allow.
const maxQueryTimeout = 600 * time.Second

type Store struct {
	mu      sync.RWMutex
	results map[string]*entry
	expiry  time.Duration
	// runningExpiry bounds how long an unfinished query is kept if it never completes.
	runningExpiry time.Duration
	stopCh        chan struct{}
	stopOnce      sync.Once
}

func New() *Store {
	s := &Store{
		results:       make(map[string]*entry),
		expiry:        5 * time.Minute,
		runningExpiry: maxQueryTimeout + 5*time.Minute,
		stopCh:        make(chan struct{}),
	}
	// Interval read here rather than on the background goroutine: it is a package-level
	// test seam, and reading it there races with any test that swaps it.
	go s.cleanup(cleanupTickInterval)
	return s
}

func (s *Store) SetRunning(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.results[id] = &entry{
		result: &domain.QueryResult{
			ID:     id,
			Status: domain.StatusRunning,
		},
		lines:     []string{},
		notify:    make(chan struct{}, 1),
		createdAt: time.Now(),
	}
}

func (s *Store) NotifyCh(id string) <-chan struct{} {
	s.mu.RLock()
	e, ok := s.results[id]
	s.mu.RUnlock()
	if !ok || e.notify == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return e.notify
}

func (s *Store) signal(id string) {
	s.mu.RLock()
	e, ok := s.results[id]
	s.mu.RUnlock()
	if !ok || e.notify == nil {
		return
	}
	select {
	case e.notify <- struct{}{}:
	default:
	}
}

func (s *Store) AppendLine(id, line string) {
	s.mu.RLock()
	e, ok := s.results[id]
	if ok {
		e.linesMu.Lock()
		e.lines = append(e.lines, line)
		e.linesMu.Unlock()
	}
	s.mu.RUnlock()
	if ok {
		s.signal(id)
	}
}

func (s *Store) GetLines(id string) ([]string, bool) {
	s.mu.RLock()
	e, ok := s.results[id]
	s.mu.RUnlock()
	if !ok {
		return nil, false
	}
	e.linesMu.Lock()
	defer e.linesMu.Unlock()
	cp := make([]string, len(e.lines))
	copy(cp, e.lines)
	return cp, true
}

func (s *Store) MergePartial(id string, partial *domain.QueryResult) {
	if partial == nil {
		return
	}
	s.mu.Lock()
	e, ok := s.results[id]
	if !ok || e.result == nil {
		s.mu.Unlock()
		return
	}

	mergeASPathPartialFields(e.result, partial)

	if e.result.Status != domain.StatusRunning {
		s.mu.Unlock()
		return
	}
	if partial.Parsed != nil {
		e.result.Parsed = cloneParsed(partial.Parsed)
	}
	if partial.Raw != "" {
		e.result.Raw = partial.Raw
	}
	if len(partial.MatchedRules) > 0 {
		// Copy the slice, for the same reason mergeASPathPartialFields copies ASPath.
		// The *CommunityRule elements stay shared — cloning each is a design decision
		// this change deliberately does not make.
		e.result.MatchedRules = cloneSlice(partial.MatchedRules)
	}
	s.mu.Unlock()
	s.signal(id)
}

// cloneSlice copies a slice so the store never holds the caller's backing array.
// Every caller guards on len(...) > 0 first, so there is no empty-input path to handle.
func cloneSlice[T any](src []T) []T {
	out := make([]T, len(src))
	copy(out, src)
	return out
}

// cloneParsed detaches a Parsed result from the caller's memory.
//
// Parsed is interface{}, so there is no generic way to clone it and the concrete
// types have to be enumerated. Exactly three are reachable: engine.go:211 assigns
// *domain.PingResult, :220 *domain.TracerouteResult and :232 *domain.BGPResult.
// A type switch is used rather than a Clone() interface on the domain types so
// the exhaustive set stays greppable here, and so a future result type shows up
// as an unhandled case in this switch during review rather than silently missing
// a method.
//
// Shallow by design: the struct is copied and its top-level slice is detached.
// PingResult holds no reference fields at all, so its copy is complete. The
// Routes/Hops elements are still shared — each BGPRoute carries its own ASPath,
// Communities, MatchedRules and Aggregate, and cloning those per route on every
// partial is a cost this change does not take on. The struct fields the engine
// writes after OnPartial (Raw, the slice headers) are the ones this detaches.
func cloneParsed(v any) any {
	switch p := v.(type) {
	case *domain.PingResult:
		if p == nil {
			return v
		}
		cp := *p
		return &cp
	case *domain.TracerouteResult:
		if p == nil {
			return v
		}
		cp := *p
		cp.Hops = cloneSlice(p.Hops)
		return &cp
	case *domain.BGPResult:
		if p == nil {
			return v
		}
		cp := *p
		cp.Routes = cloneSlice(p.Routes)
		return &cp
	default:
		return v
	}
}

// mergeASPathPartialFields copies every slice it retains rather than aliasing the
// caller's. The caller keeps filling its result after OnPartial returns —
// engine.go:241-242 writes result.ASPathNodes and calls applyBGPASPath — while a
// concurrent Get hands out a shallow copy whose ASPath shared the same backing
// array. Observed under -race: the engine's write and the reader's got.ASPath[0]
// on the same memory.
func mergeASPathPartialFields(dest, partial *domain.QueryResult) {
	if len(partial.ASPath) > 0 {
		dest.ASPath = cloneSlice(partial.ASPath)
	}
	if partial.ASPathPrefix != "" {
		dest.ASPathPrefix = partial.ASPathPrefix
	}
	if len(partial.ASPathEnriched) > 0 {
		dest.ASPathEnriched = cloneSlice(partial.ASPathEnriched)
	}
	if len(partial.ASPathNodes) > 0 {
		dest.ASPathNodes = cloneSlice(partial.ASPathNodes)
	}
}

func (s *Store) MarkOutputComplete(id string) {
	s.mu.Lock()
	if e, ok := s.results[id]; ok {
		e.outputComplete = true
	}
	s.mu.Unlock()
	s.signal(id)
}

func (s *Store) IsOutputComplete(id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if e, ok := s.results[id]; ok {
		return e.outputComplete
	}
	return false
}

func (s *Store) Set(id string, result *domain.QueryResult) {
	// Copy on the way in, for the same reason Get copies on the way out. MergePartial
	// mutates e.result in place through mergeASPathPartialFields, and that runs before
	// the status guard, so storing the caller's pointer would let those writes land on
	// memory the caller still owns and still reads without holding a lock — the same
	// unsynchronised read/write pair, entered from the other direction. Observed under
	// -race at querystore.go:137 against a caller reading the result it had just handed
	// over, as SubmitQuery does when it builds the audit entry.
	var stored *domain.QueryResult
	if result != nil {
		cp := *result
		stored = &cp
	}
	now := time.Now()
	s.mu.Lock()
	e, ok := s.results[id]
	if !ok {
		e = &entry{notify: make(chan struct{}, 1), createdAt: now}
		s.results[id] = e
	}
	e.result = stored
	if stored != nil && (stored.Status == domain.StatusRunning || stored.Status == domain.StatusPending) {
		e.completedAt = time.Time{}
	} else if e.completedAt.IsZero() {
		e.completedAt = now
	}
	s.mu.Unlock()
	s.signal(id)
}

// Get returns a copy of the stored result.
//
// It must not hand back the live pointer. MergePartial writes fields into
// e.result in place while holding the store lock, but every caller of Get reads
// the result after this function has already released the lock — GetResult
// serialises it straight into the response. Returning e.result therefore races
// the query goroutine's OnPartial writes: concurrent read and write of the same
// memory, observed under -race at querystore.go:126 against a Get caller.
func (s *Store) Get(id string) (*domain.QueryResult, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	e, ok := s.results[id]
	if !ok {
		return nil, false
	}
	if e.result == nil {
		return nil, true
	}
	cp := *e.result
	return &cp, true
}

func (s *Store) Delete(id string) {
	s.mu.Lock()
	delete(s.results, id)
	s.mu.Unlock()
}

func (s *Store) Stop() {
	s.stopOnce.Do(func() { close(s.stopCh) })
}

// expired reports whether e has outlived its retention. Finished queries expire relative
// to completion; unfinished ones are kept for the maximum query timeout plus a margin.
func (s *Store) expired(e *entry, now time.Time) bool {
	if e.completedAt.IsZero() {
		return now.Sub(e.createdAt) > s.runningExpiry
	}
	return now.Sub(e.completedAt) > s.expiry
}

var cleanupTickInterval = time.Minute

func (s *Store) cleanup(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.mu.Lock()
			now := time.Now()
			for id, e := range s.results {
				if s.expired(e, now) {
					delete(s.results, id)
				}
			}
			s.mu.Unlock()
		}
	}
}
