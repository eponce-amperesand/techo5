//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/touch"
)

func studioTestDisplay(t *testing.T, page string) *Display {
	t.Helper()
	old := studioEnabled
	studioEnabled = true
	t.Cleanup(func() { studioEnabled = old })
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 960, 480)))
	r.studio.page = page
	return &Display{r: r, poke: make(chan struct{}, 1)}
}

func TestStudioNavigationOneContactOneAction(t *testing.T) {
	d := studioTestDisplay(t, "clock")
	for _, kind := range []touch.Kind{touch.SwipeDown, touch.SwipeDown, touch.SwipeUp} {
		if !d.studioNavigate(touch.Gesture{Kind: kind, X: 480, Y: 50}) {
			t.Fatal("top-edge contact leaked to volume")
		}
	}
	if d.studioPending != studioOpenHome {
		t.Fatal("down must queue Casa exactly once")
	}
}

func TestStudioNavigationDoesNotStealControls(t *testing.T) {
	d := studioTestDisplay(t, "home")
	for _, g := range []touch.Gesture{
		{Kind: touch.Tap, X: 205, Y: 218},
		{Kind: touch.Hold, X: 205, Y: 218},
		{Kind: touch.Drag, X: 300, Y: 230},
		{Kind: touch.Release, X: 300, Y: 230},
	} {
		if d.studioNavigate(g) {
			t.Fatalf("tile gesture was stolen: %v", g)
		}
	}
	if d.studioPending != studioNone {
		t.Fatal("touching a control navigated")
	}
}

func TestStudioContactStartedDuringSlideCannotReachControls(t *testing.T) {
	d := studioTestDisplay(t, "home")
	d.r.studio.busy = true
	if !d.studioNavigate(touch.Gesture{Kind: touch.Hold, X: 205, Y: 218}) {
		t.Fatal("slide did not consume hold")
	}
	d.r.studio.busy = false
	for _, g := range []touch.Gesture{{Kind: touch.Drag, X: 205, Y: 240}, {Kind: touch.Release, X: 205, Y: 240}} {
		if !d.studioNavigate(g) {
			t.Fatal("contact leaked after slide finished")
		}
	}
	if d.studioPending != studioNone || d.studioContact.active {
		t.Fatal("blocked contact was not safely completed")
	}
}

func TestStudioNavigationClockAndGear(t *testing.T) {
	for _, page := range []string{"clock", "home", "settings"} {
		d := studioTestDisplay(t, page)
		if !d.studioNavigate(touch.Gesture{Kind: touch.Tap, X: 915, Y: 40}) || d.studioPending != studioOpenSettings {
			t.Fatalf("gear missing on %s", page)
		}
	}
	for _, tc := range []struct {
		kind touch.Kind
		want studioAction
	}{{touch.SwipeLeft, studioNextClock}, {touch.SwipeRight, studioPreviousClock}} {
		d := studioTestDisplay(t, "clock")
		if !d.studioNavigate(touch.Gesture{Kind: tc.kind, X: 500, Y: 240}) || d.studioPending != tc.want {
			t.Fatal("sideways must select a clock/weather view")
		}
	}
}

func TestStudioNavigationFollowAndReturn(t *testing.T) {
	d := studioTestDisplay(t, "home")
	for _, g := range []touch.Gesture{{Kind: touch.Hold, X: 480, Y: 20}, {Kind: touch.Drag, X: 482, Y: 140}, {Kind: touch.Release, X: 482, Y: 160}} {
		if !d.studioNavigate(g) {
			t.Fatal("follow-mode top pull lost")
		}
	}
	if d.studioPending != studioOpenHome || d.studioContact.active {
		t.Fatal("follow-mode contact not completed")
	}
	d.studioPending = studioNone
	for _, g := range []touch.Gesture{{Kind: touch.Hold, X: 480, Y: 478}, {Kind: touch.Drag, X: 482, Y: 340}, {Kind: touch.Release, X: 482, Y: 320}} {
		if !d.studioNavigate(g) {
			t.Fatal("bottom-edge return lost")
		}
	}
	if d.studioPending != studioOpenClock {
		t.Fatal("up from bottom must return to clock")
	}
}

func TestStudioProtectionCancelsMotion(t *testing.T) {
	d := studioTestDisplay(t, "clock")
	for _, s := range []scene{
		{phase: "idle", pin: pinView{open: true}},
		{phase: "idle", setupAsking: true},
		{phase: "idle", showVideo: true},
		{phase: "idle", showCamera: true},
		{phase: "idle", updateActive: true},
		{phase: "idle", call: phone.State{Phase: phone.Ringing}},
		{phase: "idle", showNotification: true},
		{phase: "idle", redClock: true},
	} {
		d.r.studio.page, d.r.studio.busy, d.r.studio.key, d.r.studio.at = "clock", true, "clock/0", time.Now()
		d.r.studioPrepare(s)
		if page, busy := d.r.studioIdentity(); page != "" || busy || d.r.studioBusy(time.Now()) {
			t.Fatalf("protected scene retained navigation: %+v", s)
		}
	}
}

func TestStudioPageMatchesVisibleLayer(t *testing.T) {
	_ = studioTestDisplay(t, "clock")
	for _, tc := range []struct {
		s    scene
		want string
	}{
		{scene{phase: "idle", showSheet: true, showDash: true, nowPlaying: true}, "settings"},
		{scene{phase: "idle", showDash: true, nowPlaying: true}, "home"},
		{scene{phase: "idle", showWeather: true, nowPlaying: true}, "clock"},
		{scene{phase: "idle", nowPlaying: true}, ""},
	} {
		if got := studioPage(tc.s); got != tc.want {
			t.Fatalf("page %q, want %q", got, tc.want)
		}
	}
}

func TestStudioSlideCoverageAndDirection(t *testing.T) {
	red, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	bounds := image.Rect(0, 0, 96, 48)
	old, next, dst := image.NewRGBA(bounds), image.NewRGBA(bounds), image.NewRGBA(bounds)
	draw.Draw(old, bounds, image.NewUniform(red), image.Point{}, draw.Src)
	draw.Draw(next, bounds, image.NewUniform(blue), image.Point{}, draw.Src)
	for _, delta := range []image.Point{{96, 0}, {-96, 0}, {0, 48}, {0, -48}} {
		for _, p := range []float64{0, .1, .5, .9, 1} {
			clear(dst.Pix)
			studioSlide(dst, old, next, delta, p)
			for y := 0; y < 48; y++ {
				for x := 0; x < 96; x++ {
					c := dst.RGBAAt(x, y)
					if c != red && c != blue {
						t.Fatalf("blank slide pixel %v %v %d,%d: %v", delta, p, x, y, c)
					}
				}
			}
		}
	}
	if studioEase(0) != 0 || studioEase(studioSlideTime) != 1 || studioEase(studioSlideTime/2) <= .5 {
		t.Fatal("invalid easing")
	}
	if studioShift("clock/2", "clock/0", 96, 48).X != 96 || studioShift("clock/0", "clock/2", 96, 48).X != -96 {
		t.Fatal("wrap must follow swipe direction")
	}
}

func TestStudioSlidePreservesStationaryHeader(t *testing.T) {
	bounds, body := image.Rect(0, 0, 96, 48), image.Rect(0, 7, 96, 48)
	old, next, dst := image.NewRGBA(bounds), image.NewRGBA(bounds), image.NewRGBA(bounds)
	red, blue, green := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{0, 255, 0, 255}
	draw.Draw(old, bounds, image.NewUniform(red), image.Point{}, draw.Src)
	draw.Draw(next, bounds, image.NewUniform(blue), image.Point{}, draw.Src)
	for _, delta := range []image.Point{{96, 0}, {-96, 0}, {0, 41}, {0, -41}} {
		for _, p := range []float64{0, .1, .5, .9, 1} {
			draw.Draw(dst, bounds, image.NewUniform(green), image.Point{}, draw.Src)
			studioSlide(dst.SubImage(body).(*image.RGBA), old.SubImage(body).(*image.RGBA), next.SubImage(body).(*image.RGBA), delta, p)
			for y := 0; y < 48; y++ {
				for x := 0; x < 96; x++ {
					c := dst.RGBAAt(x, y)
					if (y < 7 && c != green) || (y >= 7 && c != red && c != blue) {
						t.Fatalf("bad clipped slide at %d,%d: %v", x, y, c)
					}
				}
			}
		}
	}
}
