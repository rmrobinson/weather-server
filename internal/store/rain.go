package store

import "time"

// rainLookback is how far before a window to start reading, so that a window
// opening while the counter wrongly reads low still finds its true level. It
// needs to exceed the longest glitch; the longest seen lasted about 8 hours.
const rainLookback = 48 * time.Hour

// rainAccumulator totals rainfall from successive rain_yearly_mm readings.
//
// The counter only rises, except when it resets on January 1st and when the
// gateway glitches, reporting a low value (usually 0) for a while before
// jumping back. Both look the same at first, so a drop is treated as a reset
// until the counter jumps back to its old level.
type rainAccumulator struct {
	start time.Time // readings before this only establish the counter's level

	seen  bool
	prev  float64 // previous reading
	total float64 // rain since the first reading of any kind

	dropped     bool
	dropLevel   float64 // reading before the drop
	totalAtDrop float64

	inWindow     bool
	totalAtStart float64
	first, last  time.Time // first and last readings in the window
}

func (a *rainAccumulator) add(t time.Time, v float64) {
	switch {
	case !a.seen:
		a.seen = true
	case a.dropped && v >= a.dropLevel && a.prev < a.dropLevel/2:
		// Jumped back, so the drop was a glitch: discard what was counted
		// during it. After a real reset the counter climbs past its old level
		// gradually, so prev would be close to dropLevel.
		a.total = a.totalAtDrop + v - a.dropLevel
		a.dropped = false
	case v < a.prev:
		if !a.dropped {
			a.dropped = true
			a.dropLevel = a.prev
			a.totalAtDrop = a.total
		}
		// After a reset the counter restarts from 0, so v is all new rain.
		a.total += v
	default:
		a.total += v - a.prev
	}
	a.prev = v

	if t.Before(a.start) {
		return
	}
	if !a.inWindow {
		a.inWindow = true
		a.first = t
		a.totalAtStart = a.total
	}
	a.last = t
}

// result returns nil if there were no readings in the window.
func (a *rainAccumulator) result() *RainAccumulationResult {
	if !a.inWindow {
		return nil
	}
	return &RainAccumulationResult{
		RainMm:      max(0, a.total-a.totalAtStart),
		ActualStart: a.first,
		ActualEnd:   a.last,
	}
}
