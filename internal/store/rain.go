package store

import "time"

const (
	// rainSettle is how long an unexplained jump in the counter must last
	// before the new level is believed. Until then no rain is counted.
	rainSettle = 48 * time.Hour

	// rainLookback is how far before a window to start reading, so that a
	// window opening during a glitch still finds the counter's true level.
	rainLookback = rainSettle

	// The most the counter can plausibly rise between two readings.
	rainBurstMM   = 10.0
	rainMMPerHour = 100.0

	// The most rain accepted as having fallen, unseen, during a glitch.
	rainMaxDuringGlitchMM = 100.0

	// The yearly reset happens at local midnight on January 1st. The gauge's
	// timezone isn't known, so allow for any, and for its clock being off.
	resetLatestHour  = 14 // 14:00 UTC on January 1st
	resetUncertainty = 30 * time.Hour
)

type rainReading struct {
	t  time.Time
	mm float64 // rain_yearly_mm
}

// rainCounter follows the yearly rain counter through a series of readings,
// ignoring those that can't be right.
type rainCounter struct {
	readings []rainReading

	level   float64   // last trusted level
	at      time.Time // when it was read
	total   float64   // rain so far
	resetBy time.Time // latest time of the next yearly reset not yet counted
}

// rainAccumulation returns the rain that fell between the first and last of
// the readings at or after start, or nil if there are none. Readings must be in
// time order; those before start only establish the counter's level.
func rainAccumulation(readings []rainReading, start time.Time) *RainAccumulationResult {
	first := 0
	for first < len(readings) && readings[first].t.Before(start) {
		first++
	}
	if first == len(readings) {
		return nil
	}

	c := rainCounter{readings: readings}
	c.trust(0)
	before := 0.0 // rain up to the start of the window
	for i := 0; i < len(readings); {
		if i <= first {
			before = c.total
		}
		i = c.next(i + 1)
	}
	return &RainAccumulationResult{
		RainMm:      c.total - before,
		ActualStart: readings[first].t,
		ActualEnd:   readings[len(readings)-1].t,
	}
}

// next returns the index of the next trusted reading, looking from i, and
// counts the rain up to it. It returns len(readings) if there are none.
func (c *rainCounter) next(i int) int {
	if i >= len(c.readings) {
		return i
	}
	r := c.readings[i]
	limit := plausibleRise(r.t.Sub(c.at))

	mayHaveReset := !r.t.Before(c.resetBy.Add(-resetUncertainty)) && r.mm < c.level && r.mm <= limit
	mustHaveReset := !r.t.Before(c.resetBy)
	switch {
	case mustHaveReset, mayHaveReset && c.findRecovery(i, true) < 0:
		// The counter restarted from 0, so all of it is new rain.
		c.total += r.mm
		c.resetBy = c.resetBy.AddDate(1, 0, 0)
		c.trust(i)
		return i
	case !mayHaveReset && c.continues(r.mm, limit):
		c.rise(i)
		return i
	}

	// The counter jumped. If it comes back, skip everything in between.
	if j := c.findRecovery(i, mayHaveReset); j >= 0 {
		c.rise(j)
		return j
	}
	// If it never does, the gauge was replaced or cleared: carry on from the
	// new level, once it has lasted long enough to be sure.
	last := c.readings[len(c.readings)-1].t
	if last.Before(c.at.Add(rainSettle)) && last.Before(c.resetBy) {
		return len(c.readings)
	}
	c.trust(i)
	return i
}

// findRecovery returns the index of the first reading from i on that carries on
// from the trusted level, or -1. With needJump, the counter must get there by an
// implausible jump, not by climbing as it would after a reset.
func (c *rainCounter) findRecovery(i int, needJump bool) int {
	// Prefer a return to the same level, so that a spike isn't mistaken for a
	// recovery with heavy rain.
	limits := []float64{rainBurstMM, rainMaxDuringGlitchMM}
	if needJump {
		// The counter has probably reset, so only a close match will do.
		limits = limits[:1]
	}
	for _, limit := range limits {
		for j := i + 1; j < len(c.readings); j++ {
			r, prev := c.readings[j], c.readings[j-1]
			// Once the counter has reset it can't return to its old level.
			if r.t.After(c.at.Add(rainSettle)) || !r.t.Before(c.resetBy) {
				break
			}
			rise := plausibleRise(r.t.Sub(c.at))
			if !c.continues(r.mm, min(limit, rise)) {
				continue
			}
			if needJump && r.mm-prev.mm <= plausibleRise(r.t.Sub(prev.t)) {
				continue
			}
			return j
		}
	}
	return -1
}

// continues reports whether mm could follow the trusted level after a rise of
// at most limit. It allows a slight fall, as the gauge can lose recent rain.
func (c *rainCounter) continues(mm, limit float64) bool {
	slack := min(10, c.level*0.05)
	return mm >= c.level-slack && mm <= c.level+limit
}

// rise counts the rain between the trusted level and reading i. After a slight
// fall the old level is kept, so that climbing back isn't counted.
func (c *rainCounter) rise(i int) {
	level := max(c.level, c.readings[i].mm)
	c.total += level - c.level
	c.trust(i)
	c.level = level
}

// trust takes reading i as the counter's level.
func (c *rainCounter) trust(i int) {
	c.level, c.at = c.readings[i].mm, c.readings[i].t
	if c.resetBy.IsZero() {
		c.resetBy = time.Date(c.at.Year(), 1, 1, resetLatestHour, 0, 0, 0, time.UTC)
	}
	for !c.resetBy.After(c.at) {
		c.resetBy = c.resetBy.AddDate(1, 0, 0)
	}
}

func plausibleRise(d time.Duration) float64 {
	return rainBurstMM + rainMMPerHour*d.Hours()
}
