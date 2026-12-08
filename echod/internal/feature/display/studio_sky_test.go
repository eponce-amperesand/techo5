//go:build !dot && !spot

package display

import (
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
)

func TestStudioSkyUsesOnlyLocalTodayAsFallback(t *testing.T) {
	now := time.Date(2026, 11, 24, 20, 0, 0, 0, time.FixedZone("PST", -8*3600))
	days := []hass.Day{{When: now.Add(-24 * time.Hour), Condition: "sunny"}, {When: now.UTC(), Condition: "cloudy"}, {When: now.Add(24 * time.Hour), Condition: "rainy"}}
	for _, tc := range []struct {
		obs, want, label string
		days             []hass.Day
	}{
		{"clear-night", "clear-night", "Exterior", days},
		{"unknown", "cloudy", "Pron\u00f3stico de hoy", days},
		{"", "", "Exterior", days[2:]},
		{"unavailable", "", "Exterior", nil},
	} {
		c, label := studioSky(tc.obs, now, tc.days)
		if c != tc.want || label != tc.label {
			t.Fatalf("got %q %q, want %q %q", c, label, tc.want, tc.label)
		}
	}
}
