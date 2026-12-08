//go:build !dot && !spot

package display

import (
	"image"
	"time"
)

const sleepPair = 500 * time.Millisecond

// Ignore a quick follow-up tap at the point that just toggled the panel.
type studioSleepTaps struct {
	woke time.Time
	at   image.Point
}

func (s *studioSleepTaps) wakeTail(now time.Time, at image.Point) bool {
	if s.woke.IsZero() {
		return false
	}
	elapsed := now.Sub(s.woke)
	s.woke = time.Time{}
	d := at.Sub(s.at)
	return elapsed >= 0 && elapsed <= sleepPair && d.X*d.X+d.Y*d.Y <= 40*40
}
