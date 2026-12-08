//go:build !dot && !spot

package display

import (
	"image"
	"math"
)

// Input and paint share this geometry. Never move a ring under an active finger.
func studioDialGeometry(kind string, expansion float64) (float64, float64, float64) {
	origin := 510.0
	if kind == "brightness" {
		origin = 205
	}
	q := min(max(expansion, 0), 1)
	q = q * q * (3 - 2*q)
	return studioMix(origin, 480, q), studioMix(218, 245, q), studioMix(112, 155, q)
}

func studioAngle(p image.Point, cx, cy float64) float64 {
	a := math.Atan2(float64(p.X)-cx, cy-float64(p.Y)) * 180 / math.Pi
	if a < 0 {
		a += 360
	}
	if a < 220 {
		a += 360
	}
	return a
}

type studioAngularDrag struct {
	cx, cy, radius, last float64
	gap                  int
}

func (a *studioAngularDrag) sample(p image.Point) (float64, bool) {
	d := math.Hypot(float64(p.X)-a.cx, float64(p.Y)-a.cy)
	if d < a.radius*.55 || d > a.radius*1.65 {
		return 0, false
	}
	n := studioAngle(p, a.cx, a.cy)
	if n > 500 {
		if a.gap == 0 {
			if a.last < 360 {
				a.gap = -1
			} else {
				a.gap = 1
			}
		}
	} else if a.gap == 0 && math.Abs(n-a.last) > 140 {
		// A fast swipe can skip the entire blank bottom gap between samples.
		if a.last < 360 {
			a.gap = -1
		} else {
			a.gap = 1
		}
	}
	if a.gap < 0 {
		if n <= 245 {
			a.gap = 0
		} else {
			return 0, true
		}
	}
	if a.gap > 0 {
		if n >= 475 && n <= 500 {
			a.gap = 0
		} else {
			return 1, true
		}
	}
	a.last = n
	return min(max((n-220)/280, 0), 1), true
}
