//go:build !dot

package dashboard

import (
	"context"
	"errors"
	"math"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
)

type brightnessCall struct {
	ctx     context.Context
	domain  string
	service string
	data    map[string]any
	release chan error
}

func brightnessFixture(t *testing.T) (*Feature, *session, <-chan brightnessCall) {
	t.Helper()
	f := &Feature{}
	s := &session{f: f, src: noSource{}, live: &hass.Live{}, loaded: true, pending: map[string]pending{}}
	f.drawn = s
	calls := make(chan brightnessCall, 16)
	var active atomic.Int32
	old := callService
	callService = func(_ *hass.Live, ctx context.Context, domain, service string, data map[string]any) error {
		if active.Add(1) != 1 {
			t.Error("parallel brightness service calls")
		}
		defer active.Add(-1)
		c := brightnessCall{ctx, domain, service, data, make(chan error, 1)}
		calls <- c
		select {
		case err := <-c.release:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	t.Cleanup(func() {
		stopBrightnessFixture(s)
		waitBrightnessIdle(t, s)
		callService = old
	})
	return f, s, calls
}

func stopBrightnessFixture(s *session) {
	// The mock Live has no transport to close; exercise the real stop/cancel path.
	s.mu.Lock()
	s.live = nil
	s.mu.Unlock()
	s.close()
}

func waitBrightnessIdle(t *testing.T, s *session) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		s.mu.Lock()
		running := s.brightnessRunning
		s.mu.Unlock()
		if !running {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("brightness worker did not finish")
		}
		runtime.Gosched()
	}
}

func nextBrightnessCall(t *testing.T, calls <-chan brightnessCall, entity string, value int) brightnessCall {
	t.Helper()
	select {
	case c := <-calls:
		if c.domain != "light" || c.data["entity_id"] != entity {
			t.Fatalf("unexpected target: %s %v", c.domain, c.data)
		}
		if value == 0 {
			if _, has := c.data["brightness_pct"]; c.service != "turn_off" || has {
				t.Fatalf("unexpected zero request: %s %v", c.service, c.data)
			}
		} else if c.service != "turn_on" || c.data["brightness_pct"] != value {
			t.Fatalf("unexpected brightness request: %s %v, want %d", c.service, c.data, value)
		}
		if deadline, ok := c.ctx.Deadline(); !ok || time.Until(deadline) > 10*time.Second {
			t.Fatal("service call has no bounded deadline")
		}
		return c
	case <-time.After(3 * time.Second):
		t.Fatal("brightness service call did not start")
		return brightnessCall{}
	}
}

func noBrightnessCalls(t *testing.T, calls <-chan brightnessCall) {
	t.Helper()
	select {
	case c := <-calls:
		t.Fatalf("unexpected service call: %s %v", c.service, c.data)
	default:
	}
}

func TestBrightnessLatestCoalescesAndSerializes(t *testing.T) {
	f, s, calls := brightnessFixture(t)
	a := Adjust{Kind: "brightness", Entity: "light.studio"}
	f.SetBrightnessLatest(a, 10)
	first := nextBrightnessCall(t, calls, a.Entity, 10)
	for _, v := range []float64{20, 30, 80} {
		f.SetBrightnessLatest(a, v)
	}
	b := Adjust{Kind: "brightness", Entity: "light.other"}
	f.SetBrightnessLatest(b, 40)
	f.SetBrightnessLatest(b, 60)
	s.mu.Lock()
	p, queued := s.pending[a.Entity], len(s.brightnessQueue)
	s.mu.Unlock()
	if p.value != "80%" || queued != 2 {
		t.Fatalf("latest pending/queue = %+v/%d", p, queued)
	}
	noBrightnessCalls(t, calls)
	first.release <- nil
	last := nextBrightnessCall(t, calls, a.Entity, 80)
	noBrightnessCalls(t, calls)
	last.release <- nil
	other := nextBrightnessCall(t, calls, b.Entity, 60)
	other.release <- nil
	waitBrightnessIdle(t, s)
	noBrightnessCalls(t, calls)
}

func TestBrightnessLatestRoundsZeroBeforeSelectingService(t *testing.T) {
	f, s, calls := brightnessFixture(t)
	a := Adjust{Entity: "light.studio", Kind: "brightness"}
	f.SetBrightnessLatest(a, .49)
	first := nextBrightnessCall(t, calls, a.Entity, 0)
	first.release <- nil
	waitBrightnessIdle(t, s)
	f.SetBrightnessLatest(a, 85.5)
	last := nextBrightnessCall(t, calls, a.Entity, 86)
	last.release <- nil
	waitBrightnessIdle(t, s)
}

func TestBrightnessLatestFailureKeepsNewerPending(t *testing.T) {
	f, s, calls := brightnessFixture(t)
	a := Adjust{Kind: "brightness", Entity: "light.studio"}
	f.SetBrightnessLatest(a, 10)
	first := nextBrightnessCall(t, calls, a.Entity, 10)
	f.SetBrightnessLatest(a, 80)
	first.release <- errors.New("mock failure")
	last := nextBrightnessCall(t, calls, a.Entity, 80)
	s.mu.Lock()
	p := s.pending[a.Entity]
	s.mu.Unlock()
	if p.value != "80%" {
		t.Fatalf("older failure erased newer pending: %+v", p)
	}
	last.release <- errors.New("latest mock failure")
	waitBrightnessIdle(t, s)
	s.mu.Lock()
	_, remains := s.pending[a.Entity]
	s.mu.Unlock()
	if remains {
		t.Fatal("failed latest target remains pending")
	}
}

func TestBrightnessLatestRejectsInvalidAndUnavailable(t *testing.T) {
	f, s, calls := brightnessFixture(t)
	a := Adjust{Kind: "brightness", Entity: "light.studio"}
	for _, bad := range []Adjust{
		{Kind: "volume", Entity: a.Entity}, {Kind: "brightness", Entity: "switch.studio"},
		{Kind: "brightness", Entity: "light."}, {Kind: "brightness", Entity: "light.a,b"},
	} {
		f.SetBrightnessLatest(bad, 50)
	}
	for _, v := range []float64{-1, 101, math.NaN(), math.Inf(1), math.Inf(-1)} {
		f.SetBrightnessLatest(a, v)
	}
	for _, unavailable := range []string{"not loaded", "no live", "problem", "stopped", "no session"} {
		s.loaded, s.live, s.view.Problem, s.stopped = true, &hass.Live{}, "", false
		f.drawn = s
		switch unavailable {
		case "not loaded":
			s.loaded = false
		case "no live":
			s.live = nil
		case "problem":
			s.view.Problem = "not connected"
		case "stopped":
			s.stopped = true
		case "no session":
			f.drawn = nil
		}
		f.SetBrightnessLatest(a, 50)
	}
	if len(s.pending) != 0 || s.brightnessRunning || len(s.brightnessQueue) != 0 {
		t.Fatal("invalid/unavailable request published or queued")
	}
	noBrightnessCalls(t, calls)
}

func TestBrightnessLatestZeroAndRounding(t *testing.T) {
	f, s, calls := brightnessFixture(t)
	a := Adjust{Kind: "brightness", Entity: "light.studio", Min: 20, Max: 70, Step: 10}
	for _, v := range []float64{0, 42.7, 100} {
		f.SetBrightnessLatest(a, v)
		c := nextBrightnessCall(t, calls, a.Entity, int(v+0.5))
		c.release <- nil
		waitBrightnessIdle(t, s)
	}
}

func TestBrightnessLatestStopCancelsAndDiscards(t *testing.T) {
	f, s, calls := brightnessFixture(t)
	a := Adjust{Kind: "brightness", Entity: "light.studio"}
	f.SetBrightnessLatest(a, 10)
	first := nextBrightnessCall(t, calls, a.Entity, 10)
	f.SetBrightnessLatest(a, 80)
	f.SetBrightnessLatest(Adjust{Kind: "brightness", Entity: "light.other"}, 60)
	stopBrightnessFixture(s)
	select {
	case <-first.ctx.Done():
		if first.ctx.Err() != context.Canceled {
			t.Fatalf("stop cancellation = %v", first.ctx.Err())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stop did not cancel active service call")
	}
	waitBrightnessIdle(t, s)
	f.SetBrightnessLatest(a, 90)
	noBrightnessCalls(t, calls)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.brightnessLatest) != 0 || len(s.brightnessQueue) != 0 {
		t.Fatal("stopped session retained jobs")
	}
}

func TestBrightnessLatestPowerOrderingRestoreAndTransition(t *testing.T) {
	f, s, calls := brightnessFixture(t)
	a := Adjust{Kind: "brightness", Entity: "light.studio"}
	s.states = map[string]hass.LiveEntity{a.Entity: {ID: a.Entity, Attrs: map[string]any{"supported_features": float64(40)}}}
	f.SetBrightnessLatest(a, 20)
	first := nextBrightnessCall(t, calls, a.Entity, 20)
	if first.data["transition"] != 0 {
		t.Fatal("supported transition must be zero")
	}
	f.SetBrightnessLatest(a, 80)
	if !f.SetPowerLatest(a, false) {
		t.Fatal("power rejected")
	}
	first.release <- nil
	off := nextBrightnessCall(t, calls, a.Entity, 0)
	off.release <- nil
	waitBrightnessIdle(t, s)
	f.SetPowerLatest(a, true)
	c := <-calls
	if c.service != "turn_on" || c.data["brightness_pct"] != nil {
		t.Fatal("ON must restore native brightness")
	}
	c.release <- nil
	waitBrightnessIdle(t, s)
}

func TestBrightnessLatestStaleFeedbackAndNumericOverlay(t *testing.T) {
	f, s, calls := brightnessFixture(t)
	a := Adjust{Entity: "light.studio", Kind: "brightness", Value: 20, Max: 100}
	f.SetBrightnessLatest(a, 80)
	c := nextBrightnessCall(t, calls, a.Entity, 80)
	s.mu.Lock()
	s.reconcileLightPending(hass.LiveEntity{ID: a.Entity, State: "on", Attrs: map[string]any{"brightness": float64(51)}})
	tile := Tile{Entity: a.Entity, Adjust: &a}
	s.pendingOn(&tile)
	if tile.Adjust.Value != 80 || a.Value != 20 {
		t.Error("optimistic numeric overlay missing or mutated source")
	}
	if _, ok := s.pending[a.Entity]; !ok {
		t.Error("stale feedback erased target")
	}
	s.reconcileLightPending(hass.LiveEntity{ID: a.Entity, State: "on", Attrs: map[string]any{"brightness": float64(204)}})
	if _, ok := s.pending[a.Entity]; ok {
		t.Error("matching feedback not confirmed")
	}
	s.mu.Unlock()
	c.release <- nil
	waitBrightnessIdle(t, s)
}

func TestBrightnessLatestClimatePowerPreservesTarget(t *testing.T) {
	f, s, calls := brightnessFixture(t)
	a := Adjust{Entity: "climate.termostato_ecolink", Kind: "temperature", Value: 68}
	s.states = map[string]hass.LiveEntity{a.Entity: {ID: a.Entity, State: "heat", Attrs: map[string]any{"supported_features": float64(401), "temperature": float64(68)}}}
	for _, on := range []bool{false, true} {
		if !f.SetPowerLatest(a, on) {
			t.Fatal("supported climate power rejected")
		}
		c := <-calls
		want := "turn_off"
		if on {
			want = "turn_on"
		}
		if c.domain != "climate" || c.service != want || len(c.data) != 1 {
			t.Fatalf("power changed temperature/mode: %v", c.data)
		}
		c.release <- nil
		waitBrightnessIdle(t, s)
	}
	s.states[a.Entity] = hass.LiveEntity{}
	if f.SetPowerLatest(a, true) {
		t.Fatal("unsupported native turn_on guessed HVAC mode")
	}
}

func TestBrightnessLatestRapidTapsUsePendingIntent(t *testing.T) {
	f, s, calls := brightnessFixture(t)
	a := Adjust{Kind: "brightness", Entity: "light.studio"}
	s.states = map[string]hass.LiveEntity{a.Entity: {ID: a.Entity, State: "on"}}
	if !f.TogglePowerLatest(a) {
		t.Fatal("first toggle rejected")
	}
	first := nextBrightnessCall(t, calls, a.Entity, 0)
	if !f.TogglePowerLatest(a) {
		t.Fatal("second toggle rejected")
	}
	first.release <- nil
	select {
	case c := <-calls:
		if c.service != "turn_on" || c.data["brightness_pct"] != nil {
			t.Fatal("second tap reused stale OFF intent")
		}
		c.release <- nil
	case <-time.After(3 * time.Second):
		t.Fatal("second toggle lost")
	}
	waitBrightnessIdle(t, s)
}
