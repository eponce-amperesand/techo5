package hass

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNWSForecastCapabilitiesAndPeriods(t *testing.T) {
	var requested string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			_, _ = w.Write([]byte(`{"attributes":{"supported_features":6}}`))
			return
		}
		var body struct {
			Type string `json:"type"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		requested = body.Type
		_, _ = w.Write([]byte(`{"service_response":{"weather.station":{"forecast":[
		{"datetime":"2026-11-07T18:00:00-08:00","is_daytime":false,"condition":"clear-night","temperature":36},
		{"datetime":"2026-11-08T06:00:00-08:00","is_daytime":true,"condition":"sunny","temperature":67,"precipitation_probability":10},
		{"datetime":"2026-11-08T18:00:00-08:00","is_daytime":false,"condition":"cloudy","temperature":38,"precipitation_probability":30}
		]}}}`))
	}))
	defer s.Close()
	c := newClient(s.URL, "test-token")
	days, err := c.Forecast("weather.station")
	if err != nil {
		t.Fatal(err)
	}
	if requested != "twice_daily" {
		t.Fatalf("requested %q", requested)
	}
	if len(days) != 2 {
		t.Fatalf("days=%+v", days)
	}
	if !math.IsNaN(days[0].High) || days[0].Low != 36 {
		t.Fatalf("night-only fabricated a high: %+v", days[0])
	}
	if d := days[1]; d.High != 67 || d.Low != 38 || d.Condition != "sunny" || d.Rain != 30 {
		t.Fatalf("bad aggregation %+v", d)
	}
}

func TestDailyForecastUnchanged(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			_, _ = w.Write([]byte(`{"attributes":{"supported_features":1}}`))
			return
		}
		var body struct {
			Type string `json:"type"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Type != "daily" {
			t.Errorf("type=%q", body.Type)
		}
		_, _ = w.Write([]byte(`{"service_response":{"weather.home":{"forecast":[{"datetime":"2026-11-08T06:00:00Z","condition":"sunny","temperature":72,"templow":45}]}}}`))
	}))
	defer s.Close()
	days, err := newClient(s.URL, "test").Forecast("weather.home")
	if err != nil || len(days) != 1 || days[0].High != 72 || days[0].Low != 45 {
		t.Fatalf("days=%+v err=%v", days, err)
	}
}
