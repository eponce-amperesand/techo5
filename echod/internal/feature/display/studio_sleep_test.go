//go:build !dot && !spot

package display

import (
	"image"
	"testing"
	"time"
)

func TestStudioSleepPairs(t *testing.T) {
	now := time.Now()
	var s studioSleepTaps
	if s.wakeTail(now, image.Pt(12, 25)) {
		t.Fatal("first tap must not be suppressed")
	}
	for _, tc := range []struct {
		ms   int
		x    int
		want bool
	}{{200, 14, true}, {501, 14, false}, {250, 81, false}} {
		s = studioSleepTaps{woke: now, at: image.Pt(12, 25)}
		if got := s.wakeTail(now.Add(time.Duration(tc.ms)*time.Millisecond), image.Pt(tc.x, 25)); got != tc.want {
			t.Fatal(tc, got)
		}
		if s.wakeTail(now, image.Pt(12, 25)) {
			t.Fatal("wake tap consumed twice")
		}
	}
}
