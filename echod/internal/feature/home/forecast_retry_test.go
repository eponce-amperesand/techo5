package home

import (
	"testing"
	"time"
)

func TestForecastBootRetry(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		source, have bool
		fetched      time.Time
		want         time.Duration
	}{
		{false, false, time.Time{}, forecastEvery},
		{true, false, time.Time{}, 30 * time.Second},
		{true, true, now, forecastEvery},
		{true, true, now.Add(-2 * time.Hour), 30 * time.Second},
	} {
		if got := forecastWait(c.source, c.have, c.fetched, now); got != c.want {
			t.Fatalf("got %s want %s", got, c.want)
		}
	}
}
