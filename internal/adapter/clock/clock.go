// Package clock provides Clock adapters. Time rules never read the system
// clock directly.
package clock

import (
	"sync"
	"time"
)

// Running is the program clock: it starts at the configured NOW and moves
// forward with real elapsed time, so a token made at NOW expires five real
// minutes later.
type Running struct {
	start  time.Time
	origin time.Time
	wall   func() time.Time
}

// NewRunning returns a clock that reads start now. wall is the real clock
// (time.Now in the binary); only the time passed since this call is used.
func NewRunning(start time.Time, wall func() time.Time) *Running {
	return &Running{start: start, origin: wall(), wall: wall}
}

// Now returns start plus the real time passed since the clock was made.
func (r *Running) Now() time.Time { return r.start.Add(r.wall().Sub(r.origin)) }

// Fake is a clock that tests move by hand.
type Fake struct {
	mu  sync.Mutex
	now time.Time
}

// NewFake returns a clock stopped at start.
func NewFake(start time.Time) *Fake { return &Fake{now: start} }

// Now returns the current fake time.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Advance moves the clock forward.
func (f *Fake) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}
