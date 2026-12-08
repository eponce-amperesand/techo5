//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"image/draw"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/phone"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/touch"
)

const studioSlideTime = 240 * time.Millisecond

type studioAction uint8

const (
	studioNone studioAction = iota
	studioOpenHome
	studioOpenClock
	studioOpenSettings
	studioNextClock
	studioPreviousClock
)

type studioContact struct {
	start              image.Point
	active, done, back bool
}

type studioMotion struct {
	// Buffers and timing belong exclusively to the render loop. Published
	// identity/busy are read by touch under the renderer's existing zmu.
	last, from, target *image.RGBA
	key                string
	at                 time.Time
	delta              image.Point
	page               string
	busy               bool
}

func studioPage(s scene) string {
	if !studioEnabled || s.phase != "idle" || s.cue != "" || s.redClock || s.nightDim ||
		s.ring.any() || s.call.Phase != phone.Idle || s.pin.open || s.updateActive ||
		s.setupAsking || s.showVideo || s.showVideoAsk || s.bt.Pairing || s.showWifi ||
		s.camtest != nil || s.showNotification || s.showReminder || s.popup != nil ||
		s.announceRecording || s.showAnnouncement || s.showVolume || s.sunrise != 0 {
		return ""
	}
	if s.showSheet {
		return "settings"
	}
	if s.showCamera || s.showDrawer || s.showCalendar || s.showRadar || s.showAlert || s.showDeck || s.custom.name != "" {
		return ""
	}
	if s.showWeather {
		return "clock"
	}
	if s.showDash {
		if s.dashColor != nil || s.dashMedia != nil || s.dashClimate != nil || s.dashFan != nil {
			return ""
		}
		return "home"
	}
	if s.nowPlaying || s.slideshowScreensaver != nil {
		return ""
	}
	return "clock"
}

func (r *renderer) studioIdentity() (string, bool) {
	r.zmu.Lock()
	defer r.zmu.Unlock()
	return r.studio.page, r.studio.busy
}

func (r *renderer) studioPrepare(s scene) {
	if studioPage(s) != "" {
		return
	}
	// Never keep an alarm, permission prompt, camera frame or privacy overlay
	// inside an outgoing animation snapshot.
	r.studio.key, r.studio.at = "", time.Time{}
	r.zmu.Lock()
	r.studio.page, r.studio.busy = "", false
	r.zmu.Unlock()
}

func studioShift(previous, next string, w, h int) image.Point {
	switch {
	case strings.HasPrefix(previous, "clock/") && strings.HasPrefix(next, "clock/"):
		var a, b int
		_, _ = fmt.Sscanf(previous, "clock/%d", &a)
		_, _ = fmt.Sscanf(next, "clock/%d", &b)
		if (b-a+3)%3 == 1 {
			return image.Pt(w, 0)
		}
		return image.Pt(-w, 0)
	case next == "settings" || strings.HasPrefix(next, "home/"):
		return image.Pt(0, -h)
	default:
		return image.Pt(0, h)
	}
}

func studioEase(elapsed time.Duration) float64 {
	p := min(max(float64(elapsed)/float64(studioSlideTime), 0), 1)
	return 1 - (1-p)*(1-p)*(1-p)
}

func studioSlide(dst, outgoing, incoming *image.RGBA, delta image.Point, p float64) {
	shift := image.Pt(int(float64(delta.X)*p), int(float64(delta.Y)*p))
	draw.Draw(dst, outgoing.Bounds().Sub(shift), outgoing, outgoing.Bounds().Min, draw.Src)
	draw.Draw(dst, incoming.Bounds().Add(delta).Sub(shift), incoming, incoming.Bounds().Min, draw.Src)
}

func (r *renderer) studioFinish(s scene) {
	page := studioPage(s)
	if page == "" {
		return
	}
	key := page
	if page == "clock" {
		key = fmt.Sprintf("clock/%d", studioVariant())
	} else if page == "home" {
		key += "/" + config.Get().Dashboard.Path
	}
	m := &r.studio
	if m.last == nil || m.last.Bounds() != r.dst.Bounds() {
		m.last, m.from, m.target = image.NewRGBA(r.dst.Bounds()), image.NewRGBA(r.dst.Bounds()), image.NewRGBA(r.dst.Bounds())
	}
	// Private Estado may contain camera tiles: no retained frame or transition.
	private := page == "home" && strings.HasSuffix(key, "/estado")
	if !private && m.key != "" && m.key != key {
		copy(m.from.Pix, m.last.Pix)
		copy(m.target.Pix, r.dst.Pix)
		m.at, m.delta = s.now, studioShift(m.key, key, r.w, r.h-r.s(72))
	}
	if private {
		m.key, m.at = "", time.Time{}
	} else {
		m.key = key
	}
	busy := !m.at.IsZero() && s.now.Sub(m.at) < studioSlideTime
	if busy {
		body := image.Rect(0, r.s(72), r.w, r.h)
		studioSlide(r.dst.SubImage(body).(*image.RGBA), m.from.SubImage(body).(*image.RGBA),
			m.target.SubImage(body).(*image.RGBA), m.delta, studioEase(s.now.Sub(m.at)))
	} else {
		m.at = time.Time{}
		if !private {
			copy(m.last.Pix, r.dst.Pix)
		}
	}
	// Stationary, consistently sized chrome, above the moving ordinary pages.
	p := studioPalette()
	if page == "clock" {
		r.roundButton(r.studioRect(720, 10, 792, 67), 8, p.bg)
		r.mdiIcon("weather-night", r.s(741), r.s(22), 30, p.sub)
	}
	r.roundButton(r.studioRect(879, 10, 950, 67), 8, p.bg)
	r.mdiIcon("cog-outline", r.s(900), r.s(22), 30, p.accent)
	// A subtle pull handle provides the same top-edge affordance in every view.
	r.roundButton(r.studioRect(453, 6, 507, 9), 1.5, p.sub)
	r.zmu.Lock()
	m.page, m.busy = page, busy
	r.zmu.Unlock()
}

func (r *renderer) studioBusy(now time.Time) bool {
	return studioEnabled && !r.studio.at.IsZero() && now.Sub(r.studio.at) < studioSlideTime
}

func (d *Display) queueStudio(action studioAction) {
	d.mu.Lock()
	if d.studioPending == studioNone {
		d.studioPending = action
	}
	d.mu.Unlock()
	d.wake()
}

func (d *Display) runStudioNavigation() {
	if !studioEnabled {
		return
	}
	d.mu.Lock()
	action := d.studioPending
	d.studioPending = studioNone
	d.mu.Unlock()
	if action == studioNone || d.r == nil {
		return
	}
	page, _ := d.r.studioIdentity()
	if page == "" {
		return
	}
	d.closeStudioDial()
	switch action {
	case studioOpenHome:
		d.studioHome()
	case studioOpenSettings:
		d.showSheet(true)
	case studioOpenClock:
		d.showSheet(false)
		d.closeDashboard()
	case studioNextClock, studioPreviousClock:
		step := 1
		if action == studioPreviousClock {
			step = -1
		}
		values := []string{styleClassic, styleBig, styleDashboard}
		value := values[(studioVariant()+step+3)%3]
		d.mu.Lock()
		d.weatherUntil, d.calUntil = time.Time{}, time.Time{}
		d.mu.Unlock()
		for i, style := range clockStyles {
			if style.value == value {
				d.setClockStyle(i)
				break
			}
		}
	}
}

func (d *Display) studioNavigate(g touch.Gesture) bool {
	if !studioEnabled || d.r == nil {
		return false
	}
	page, busy := d.r.studioIdentity()
	if page == "" {
		d.mu.Lock()
		d.studioContact = studioContact{}
		d.mu.Unlock()
		return false
	}
	r := d.r
	d.mu.Lock()
	moon := page == "clock" && !busy && g.Kind == touch.Tap && image.Pt(g.X, g.Y).In(r.studioRect(716, 0, 797, 72))
	if moon {
		d.studioSleep = studioSleepTaps{woke: time.Now(), at: image.Pt(g.X, g.Y)}
		d.mu.Unlock()
		d.apply(false, d.ceilingOrDefault(), true)
		return true
	}
	c := &d.studioContact
	if busy {
		c.active, c.done = true, true
		if g.Kind == touch.Release {
			*c = studioContact{}
		}
		d.mu.Unlock()
		return true
	}
	action := studioNone
	owned := c.active
	bottom := page == "home" && g.Y >= r.h-r.s(20)
	if g.Kind == touch.Hold && !c.active && (g.Y <= r.s(64) || bottom) {
		*c = studioContact{start: image.Pt(g.X, g.Y), active: true, back: bottom}
		owned = true
	}
	if c.active && (g.Kind == touch.Drag || g.Kind == touch.Release) {
		dx, dy := abs(g.X-c.start.X), g.Y-c.start.Y
		if !c.done && dy >= r.s(64) && dy > dx*3/2 {
			c.done, action = true, studioOpenHome
		}
		if !c.done && c.back && -dy >= r.s(64) && -dy > dx*3/2 {
			c.done, action = true, studioOpenClock
		}
		if g.Kind == touch.Release {
			*c = studioContact{}
		}
	}
	// Ordinary clock swipes are notch events; their coordinates are the
	// contact's origin. Latch so the remainder cannot open menus or alter volume.
	if g.Kind == touch.SwipeDown && g.Y <= r.s(64) {
		if !c.done {
			c.active, c.done, action = true, true, studioOpenHome
		}
		owned = true
	}
	d.mu.Unlock()
	if action != studioNone {
		d.queueStudio(action)
	}
	if owned || busy {
		return true
	}
	if g.Kind == touch.Tap && g.Y < r.s(72) {
		if g.X >= r.s(880) {
			d.queueStudio(studioOpenSettings)
			return true
		}
		if g.X >= r.s(800) && page != "settings" {
			action = studioOpenHome
			if page == "home" {
				action = studioOpenClock
			}
			d.queueStudio(action)
			return true
		}
	}
	if page == "clock" && (g.Kind == touch.SwipeLeft || g.Kind == touch.SwipeRight) {
		action = studioNextClock
		if g.Kind == touch.SwipeRight {
			action = studioPreviousClock
		}
		d.queueStudio(action)
		return true
	}
	if page == "home" && g.Kind == touch.SwipeUp && g.Y >= r.h-r.s(64) {
		d.queueStudio(studioOpenClock)
		return true
	}
	return false
}
