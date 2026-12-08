//go:build !dot

package dashboard

import (
	"context"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
)

type brightnessWrite struct {
	value float64
	p     pending
	power bool
}

// SetBrightnessLatest queues a brightness percentage without waiting for Home Assistant.
// Invalid input or a session that is not ready/live is ignored. Values are rounded
// to whole percentages, not snapped to Adjust's range; zero turns the light off.
// One worker per session serializes calls, replacing unsent values for each entity.
// Call once more on release to ensure the final dial target is queued.
func (f *Feature) SetBrightnessLatest(a Adjust, v float64) bool {
	return f.queueLight(a, v, false, v > 0, false)
}

// SetPowerLatest shares the brightness queue; ON restores the device's native level.
func (f *Feature) SetPowerLatest(a Adjust, on bool) bool {
	return f.queueLight(a, 0, true, on, false)
}

// TogglePowerLatest uses pending intent, not the last painted frame, for rapid taps.
func (f *Feature) TogglePowerLatest(a Adjust) bool {
	return f.queueLight(a, 0, true, false, true)
}

func (f *Feature) queueLight(a Adjust, v float64, power, on, toggle bool) bool {
	prefix := "light."
	if power && a.Kind == "temperature" {
		prefix = "climate."
	}
	if (a.Kind != "brightness" && !(power && a.Kind == "temperature")) || !strings.HasPrefix(a.Entity, prefix) || len(a.Entity) == len(prefix) ||
		math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 100 {
		return false
	}
	for _, c := range strings.TrimPrefix(a.Entity, prefix) {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	v = math.Round(v)
	f.mu.Lock()
	s := f.drawn
	f.mu.Unlock()
	if s == nil {
		return false
	}
	s.mu.Lock()
	if !s.brightnessReadyLocked() {
		s.mu.Unlock()
		return false
	}
	if toggle {
		state := s.states[a.Entity].State
		if state == "" || state == "unknown" || state == "unavailable" {
			s.mu.Unlock()
			return false
		}
		on = state == "off"
		if p, ok := s.pending[a.Entity]; ok && p.lightIntent && time.Since(p.at) < 10*time.Second {
			on = !p.on
		}
	}
	if prefix == "climate." {
		features, _ := s.states[a.Entity].Attrs["supported_features"].(float64)
		bit := 256
		if on {
			bit = 128
		}
		if int(features)&bit == 0 {
			s.mu.Unlock()
			return false
		}
	}
	p := pending{at: time.Now(), value: a.Label(v), on: v > 0}
	p.lightIntent, p.numeric, p.level = true, !power, v
	if power {
		p.on = on
		p.value = "Off"
		if on {
			p.value = "On"
		}
	}
	if s.pending == nil {
		s.pending = make(map[string]pending)
	}
	s.pending[a.Entity] = p
	if s.brightnessLatest == nil {
		s.brightnessLatest = make(map[string]brightnessWrite)
	}
	if _, queued := s.brightnessLatest[a.Entity]; !queued {
		s.brightnessQueue = append(s.brightnessQueue, a.Entity)
	}
	s.brightnessLatest[a.Entity] = brightnessWrite{value: v, p: p, power: power}
	start := !s.brightnessRunning
	s.brightnessRunning = true
	s.mu.Unlock()
	s.publishSoon()
	if start {
		go s.writeBrightnessLatest()
	}
	return true
}

// With s.mu held.
func (s *session) brightnessReadyLocked() bool {
	if s.stopped || s.live == nil || !s.loaded || s.view.Problem != "" {
		return false
	}
	select {
	case <-s.live.Done():
		return false
	default:
		return true
	}
}

// With s.mu held. The active worker retains ownership until its call returns.
func (s *session) discardBrightnessLocked() {
	s.brightnessQueue = nil
	s.brightnessLatest = nil
	if s.brightnessCancel != nil {
		s.brightnessCancel()
	}
}

func (s *session) writeBrightnessLatest() {
	for {
		s.mu.Lock()
		if !s.brightnessReadyLocked() || len(s.brightnessQueue) == 0 {
			s.discardBrightnessLocked()
			s.brightnessCancel = nil
			s.brightnessRunning = false
			s.mu.Unlock()
			return
		}
		entity := s.brightnessQueue[0]
		s.brightnessQueue = s.brightnessQueue[1:]
		job := s.brightnessLatest[entity]
		delete(s.brightnessLatest, entity)
		live := s.live
		features, _ := s.states[entity].Attrs["supported_features"].(float64)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		s.brightnessCancel = cancel
		s.mu.Unlock()

		service := "turn_on"
		domain, _, _ := strings.Cut(entity, ".")
		data := map[string]any{"entity_id": entity, "brightness_pct": int(job.value + 0.5)}
		if !job.p.on {
			service = "turn_off"
			delete(data, "brightness_pct")
		}
		if job.power {
			delete(data, "brightness_pct")
		}
		if domain == "light" && int(features)&32 != 0 {
			data["transition"] = 0
		}
		started := time.Now()
		err := ctx.Err()
		if err == nil {
			err = callService(live, ctx, domain, service, data)
		}
		cancel()
		if time.Since(started) > time.Second {
			slog.Warn("dashboard: slow light command", "entity", entity, "elapsed", time.Since(started))
		}
		s.mu.Lock()
		s.brightnessCancel = nil
		// An older failure must not roll back a newer optimistic target.
		clear := err != nil && s.pending[entity] == job.p
		if clear {
			delete(s.pending, entity)
		}
		stopped := s.stopped
		s.mu.Unlock()
		if err != nil && !stopped {
			slog.Warn("dashboard: brightness failed", "entity", entity, "err", err)
		}
		if clear && !stopped {
			s.publishSoon()
		}
	}
}

// Intermediate feedback from a previous write must not erase the latest target.
func (s *session) reconcileLightPending(e hass.LiveEntity) {
	p, ok := s.pending[e.ID]
	if !ok {
		return
	}
	if !p.lightIntent {
		delete(s.pending, e.ID)
		return
	}
	if e.State == "unavailable" || e.State == "unknown" || time.Since(p.at) > 10*time.Second {
		delete(s.pending, e.ID)
		return
	}
	on := e.State == "on"
	if strings.HasPrefix(e.ID, "climate.") {
		on = e.State != "off"
	}
	if on != p.on {
		return
	}
	if p.numeric && p.on {
		b, ok := e.Attrs["brightness"].(float64)
		if !ok || math.Abs(b*100/255-p.level) > 1 {
			return
		}
	}
	delete(s.pending, e.ID)
}
