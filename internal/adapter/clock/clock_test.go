package clock_test

import (
	"testing"
	"time"

	"github.com/oguzyildirim/sofra/internal/adapter/clock"
)

func TestRunningStartsAtNowAndMovesWithTheWall(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 8, 20, 12, 0, 0, 0, time.FixedZone("", 3*60*60))
	wall := time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC)
	c := clock.NewRunning(start, func() time.Time { return wall })
	if !c.Now().Equal(start) {
		t.Errorf("Now() = %v, want %v", c.Now(), start)
	}
	wall = wall.Add(6 * time.Minute)
	if got := c.Now(); !got.Equal(start.Add(6 * time.Minute)) {
		t.Errorf("Now() = %v, want start + 6m", got)
	}
	if _, off := c.Now().Zone(); off != 3*60*60 {
		t.Errorf("Now() lost the +03:00 offset")
	}
}

func TestFake(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	c := clock.NewFake(start)
	c.Advance(5*time.Minute + time.Second)
	if got := c.Now().Sub(start); got != 5*time.Minute+time.Second {
		t.Errorf("Advance moved the clock by %v", got)
	}
}
