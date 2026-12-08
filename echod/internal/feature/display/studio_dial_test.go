//go:build !dot && !spot

package display

import (
	"image"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/touch"
)

func TestStudioClimateSubtitleDistinguishesMissingFromOff(t *testing.T) {
	for _, tc := range []struct {
		tile dashboard.Tile
		want string
	}{
		{dashboard.Tile{}, "Sin termostato"},
		{dashboard.Tile{Entity: "climate.house", Gone: true}, "Sin conexi\u00f3n"},
		{dashboard.Tile{Entity: "climate.house"}, "Apagado"},
		{dashboard.Tile{Entity: "climate.house", On: true}, "Temperatura objetivo"},
	} {
		if got := studioClimateSubtitle(tc.tile); got != tc.want {
			t.Errorf("subtitle=%q, want %q", got, tc.want)
		}
	}
}

func dialFixture(t *testing.T) (*Display, *scene, *[]float64) {
	t.Helper()
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	if err := config.Set().Dashboard().Path("echo-panel/casa"); err != nil {
		t.Fatal(err)
	}
	d := studioTestDisplay(t, "home")
	tile := dashboard.Tile{Entity: "light.focos_de_la_casa", On: true, Adjust: &dashboard.Adjust{Entity: "light.focos_de_la_casa", Kind: "brightness", Value: 50, Max: 100, Step: 1}}
	d.r.publishLightDial(tile)
	s := &scene{now: time.Now(), phase: "idle", showDash: true, drawn: dashboard.Drawn{Sections: []dashboard.Section{{Blocks: []dashboard.Block{{Tiles: []dashboard.Tile{tile}}}}}}}
	var sent []float64
	old, oldPower, oldToggle := studioSetBrightness, studioSetPower, studioTogglePower
	studioSetBrightness = func(a dashboard.Adjust, v float64) bool {
		if a.Entity != "light.focos_de_la_casa" || a.Kind != "brightness" {
			t.Fatal("wrong brightness target")
		}
		sent = append(sent, v)
		return true
	}
	studioSetPower = func(dashboard.Adjust, bool) bool { t.Fatal("unexpected power command"); return false }
	studioTogglePower = func(dashboard.Adjust) bool { t.Fatal("unexpected power toggle"); return false }
	t.Cleanup(func() { studioSetBrightness, studioSetPower, studioTogglePower = old, oldPower, oldToggle })
	return d, s, &sent
}

func climateDialFixture(t *testing.T, step float64) (*Display, *scene, *[]float64) {
	d, s, _ := dialFixture(t)
	tile := dashboard.Tile{Entity: "climate.termostato_ecolink", On: false, Adjust: &dashboard.Adjust{Entity: "climate.termostato_ecolink", Kind: "temperature", Value: 68, Min: 50, Max: 90, Step: step}}
	d.r.publishClimateDial(tile)
	s.drawn.Sections[0].Blocks[0].Tiles = append(s.drawn.Sections[0].Blocks[0].Tiles, tile)
	var sent []float64
	old := studioSetTemperature
	studioSetTemperature = func(a dashboard.Adjust, v float64) {
		if a.Entity != "climate.termostato_ecolink" || a.Kind != "temperature" {
			t.Fatal("wrong climate target")
		}
		sent = append(sent, v)
	}
	t.Cleanup(func() { studioSetTemperature = old })
	return d, s, &sent
}

func dialPoint(cx, cy, r, f float64) image.Point {
	a := (220 + 280*f) * math.Pi / 180
	return image.Pt(int(math.Round(cx+r*math.Sin(a))), int(math.Round(cy-r*math.Cos(a))))
}

func dialMove(d *Display, kind touch.Kind, p image.Point) {
	d.studioDialGesture(touch.Gesture{Kind: kind, X: p.X, Y: p.Y})
}

func TestStudioDialCircularTrackingAndFinalRelease(t *testing.T) {
	d, s, sent := dialFixture(t)
	d.studioDialPress(dialPoint(205, 218, 112, .5))
	dialMove(d, touch.Drag, dialPoint(205, 218, 112, .75))
	s.now = time.Now().Add(20 * time.Millisecond)
	d.studioDialFrame(s)
	if d.studioDial.value != 75 || len(*sent) != 0 {
		t.Fatalf("circular preview %v", *sent)
	}
	if s.studioDial.geometry != 0 || s.studioDial.value != d.studioDial.raw {
		t.Fatal("ring moved under finger or visual lag")
	}
	dialMove(d, touch.Drag, dialPoint(205, 218, 112, .85))
	s.now = s.now.Add(20 * time.Millisecond)
	d.studioDialFrame(s)
	if len(*sent) != 0 {
		t.Fatal("whole-house preview sent an intermediate value")
	}
	dialMove(d, touch.Release, image.Pt(205, 218))
	s.now = s.now.Add(20 * time.Millisecond)
	d.studioDialFrame(s)
	if len(*sent) != 1 || (*sent)[0] != 85 || d.studioDial.active {
		t.Fatalf("release over center toggled/lost final %v", *sent)
	}
	d.studioDialFrame(s)
	if len(*sent) != 1 {
		t.Fatal("duplicate final")
	}
}

func TestStudioDialLongDragDoesNotBuildPhysicalBacklog(t *testing.T) {
	d, s, sent := dialFixture(t)
	d.studioDialPress(dialPoint(205, 218, 112, .5))
	for i := 0; i < 60; i++ {
		f := .5 + .4*math.Sin(float64(i)*.1)
		dialMove(d, touch.Drag, dialPoint(205, 218, 112, f))
		s.now = s.now.Add(200 * time.Millisecond)
		d.studioDialFrame(s)
		if len(*sent) != 0 {
			t.Fatal("long drag streamed house commands")
		}
	}
	want := d.studioDial.value
	dialMove(d, touch.Release, image.Pt(205, 218))
	s.now = s.now.Add(time.Millisecond)
	d.studioDialFrame(s)
	if len(*sent) != 1 || (*sent)[0] != want {
		t.Fatal("only final target should be committed")
	}
}

func TestStudioAngularDragWrapGapAndCenter(t *testing.T) {
	a := studioAngularDrag{cx: 480, cy: 245, radius: 155, last: 220}
	for _, f := range []float64{0, .1, .2, .3, .4, .49, .51, .6, .7, .8, .9, 1, .9, .8, .7, .6, .51, .49, .4, .3, .2, .1, 0} {
		v, ok := a.sample(dialPoint(480, 245, 155, f))
		if !ok || math.Abs(v-f) > .003 {
			t.Fatalf("angle %v got %v %v", f, v, ok)
		}
	}
	a.last = 500
	if v, ok := a.sample(image.Pt(480, 400)); !ok || v != 1 {
		t.Fatal("gap must hold max")
	}
	if v, _ := a.sample(dialPoint(480, 245, 155, .02)); v != 1 {
		t.Fatal("gap wrapped max to min")
	}
	if v, _ := a.sample(dialPoint(480, 245, 155, .98)); v < .97 {
		t.Fatal("reverse did not release gap latch")
	}
	if _, ok := a.sample(image.Pt(480, 245)); ok {
		t.Fatal("center produced angular input")
	}
	a = studioAngularDrag{cx: 480, cy: 245, radius: 155, last: 225}
	if v, _ := a.sample(dialPoint(480, 245, 155, .99)); v != 0 {
		t.Fatal("skipped gap jumped min to max")
	}
}

func TestStudioDialTapFocusAndStableExpandedRing(t *testing.T) {
	d, s, sent := dialFixture(t)
	d.studioDialPress(image.Pt(205, 106))
	dialMove(d, touch.Tap, image.Pt(205, 106))
	s.now = time.Now().Add(time.Second)
	d.studioDialFrame(s)
	if len(*sent) != 0 || !d.studioDial.open {
		t.Fatal("focus tap actuated")
	}
	d.studioDial.geometry = 1
	d.studioDial.focus = 1
	d.studioDialPress(dialPoint(480, 245, 155, .5))
	dialMove(d, touch.Drag, dialPoint(480, 245, 155, .6))
	if d.studioDial.value != 60 {
		t.Fatal("large ring did not follow actual angle")
	}
	d.cancelStudioDialContact()
}

func TestStudioDialCenterPowerLightsAndClimate(t *testing.T) {
	for _, climate := range []bool{false, true} {
		t.Run(map[bool]string{false: "lights", true: "climate"}[climate], func(t *testing.T) {
			d, s, _ := dialFixture(t)
			p := image.Pt(205, 106)
			if climate {
				d, s, _ = climateDialFixture(t, .5)
				p = image.Pt(510, 106)
			}
			dialMove(d, touch.Tap, p)
			d.studioDial.geometry = 1
			d.studioDial.focus = 1
			var powers []bool
			studioSetPower = func(a dashboard.Adjust, on bool) bool { powers = append(powers, on); return true }
			initial := d.studioDial.on
			for i := 0; i < 2; i++ {
				d.studioDialPress(image.Pt(480, 245))
				dialMove(d, touch.Tap, image.Pt(480, 245))
				s.now = time.Now().Add(time.Duration(i+1) * time.Millisecond)
				d.studioDialFrame(s)
			}
			if len(powers) != 2 || powers[0] == initial || powers[1] != initial {
				t.Fatalf("toggle sequence %v", powers)
			}
			if climate && d.studioDial.value != 68 {
				t.Fatal("power changed climate target")
			}
		})
	}
}

func TestStudioDialCenterDragCannotToggleOrAdjust(t *testing.T) {
	d, s, sent := dialFixture(t)
	dialMove(d, touch.Tap, image.Pt(205, 106))
	d.studioDial.geometry = 1
	d.studioDialPress(image.Pt(480, 245))
	dialMove(d, touch.Drag, image.Pt(635, 245))
	dialMove(d, touch.Release, image.Pt(635, 245))
	s.now = time.Now()
	d.studioDialFrame(s)
	if len(*sent) != 0 || d.studioDial.dirty || d.studioDial.value != 50 {
		t.Fatal("center drag became ring gesture")
	}
}

func TestStudioDialCancellationAndProtectedPage(t *testing.T) {
	for _, how := range []string{"lost", "protected", "gone"} {
		t.Run(how, func(t *testing.T) {
			d, s, sent := dialFixture(t)
			d.studioDialPress(dialPoint(205, 218, 112, .5))
			dialMove(d, touch.Drag, dialPoint(205, 218, 112, .75))
			switch how {
			case "lost":
				d.cancelStudioDialContact()
			case "protected":
				s.setupAsking = true
			case "gone":
				s.drawn.Sections[0].Blocks[0].Tiles[0].Gone = true
			}
			s.now = time.Now()
			d.studioDialFrame(s)
			if len(*sent) != 0 || d.studioDial.dirty {
				t.Fatal("canceled/protected contact actuated")
			}
		})
	}
}

func TestStudioClimateReleaseOnlyAndPrecision(t *testing.T) {
	d, s, sent := climateDialFixture(t, .5)
	d.studioDialPress(dialPoint(510, 218, 112, .45))
	dialMove(d, touch.Drag, dialPoint(510, 218, 112, .5125))
	s.now = time.Now().Add(time.Second)
	d.studioDialFrame(s)
	if len(*sent) != 0 || d.studioDial.value != 70.5 {
		t.Fatalf("climate preview %v %v", d.studioDial.value, *sent)
	}
	dialMove(d, touch.Release, image.Pt(510, 218))
	s.now = s.now.Add(time.Millisecond)
	d.studioDialFrame(s)
	if len(*sent) != 1 || (*sent)[0] != 70.5 {
		t.Fatal("climate final lost")
	}
}

func TestStudioDialSteppersAndRetryRejectedFinal(t *testing.T) {
	d, s, sent := dialFixture(t)
	dialMove(d, touch.Tap, image.Pt(205, 106))
	d.studioDial.geometry = 1
	dialMove(d, touch.Tap, image.Pt(812, 251))
	good := studioSetBrightness
	studioSetBrightness = func(dashboard.Adjust, float64) bool { return false }
	s.now = time.Now()
	d.studioDialFrame(s)
	if !d.studioDial.dirty || !d.studioDial.final {
		t.Fatal("unaccepted final silently discarded")
	}
	studioSetBrightness = good
	d.studioDialFrame(s)
	if len(*sent) != 1 || (*sent)[0] != 55 || d.studioDial.dirty {
		t.Fatal("accepted retry failed")
	}
}

func TestStudioDialDisabledContactAndOverviewCenter(t *testing.T) {
	d, s, sent := climateDialFixture(t, .5)
	var targets []string
	studioTogglePower = func(a dashboard.Adjust) bool { targets = append(targets, a.Entity); return true }
	if !d.studioDialGesture(touch.Gesture{Kind: touch.Tap, X: 205, Y: 218}) || !d.studioDialGesture(touch.Gesture{Kind: touch.Tap, X: 510, Y: 218}) {
		t.Fatal("overview center power not consumed")
	}
	if len(targets) != 2 || targets[0] != "light.focos_de_la_casa" || targets[1] != "climate.termostato_ecolink" {
		t.Fatal("overview wrong power targets")
	}
	d.r.studioClimateDial.enabled = false
	for _, g := range []touch.Gesture{{Kind: touch.Hold, X: 510, Y: 106}, {Kind: touch.Drag, X: 600, Y: 218}, {Kind: touch.Release, X: 205, Y: 218}} {
		if !d.studioDialGesture(g) {
			t.Fatal("disabled contact leaked")
		}
	}
	d.studioDialFrame(s)
	if len(*sent) != 0 {
		t.Fatal("unavailable climate actuated")
	}
}

func TestStudioDialCloseFlushesPowerAndReleasedTemperature(t *testing.T) {
	d, _, sent := climateDialFixture(t, .5)
	dialMove(d, touch.Tap, image.Pt(510, 106))
	d.studioDial.geometry = 1
	dialMove(d, touch.Tap, image.Pt(812, 251))
	d.closeStudioDial()
	if len(*sent) != 1 || (*sent)[0] != 68.5 {
		t.Fatal("closing lost final temperature")
	}
	d.studioDial.focus = 0
	dialMove(d, touch.Tap, image.Pt(510, 106))
	d.studioDial.geometry = 1
	count := 0
	studioSetPower = func(a dashboard.Adjust, on bool) bool {
		count++
		if !on {
			t.Fatal("off thermostat must turn on")
		}
		return true
	}
	d.studioDialPress(image.Pt(480, 245))
	dialMove(d, touch.Tap, image.Pt(480, 245))
	d.closeStudioDial()
	if count != 1 {
		t.Fatal("closing lost or duplicated power")
	}
}
