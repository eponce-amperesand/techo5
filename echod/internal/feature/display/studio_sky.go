//go:build !dot && !spot

package display

import (
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
)

func studioWeatherIndex(condition string) int {
	switch condition {
	case "sunny":
		return 0
	case "partlycloudy":
		return 1
	case "cloudy", "fog", "windy", "windy-variant":
		return 2
	case "rainy", "pouring", "lightning", "lightning-rainy", "hail":
		return 3
	case "snowy", "snowy-rainy":
		return 4
	case "clear-night":
		return 5
	default:
		return -1
	}
}

func studioSky(observed string, now time.Time, days []hass.Day) (condition, caption string) {
	if observed != "" && observed != "unknown" && observed != "unavailable" {
		return observed, "Exterior"
	}
	for _, day := range days {
		if day.When.In(now.Location()).Format(time.DateOnly) == now.Format(time.DateOnly) && studioWeatherIndex(day.Condition) >= 0 {
			return day.Condition, "Pron\u00f3stico de hoy"
		}
	}
	return "", "Exterior"
}
