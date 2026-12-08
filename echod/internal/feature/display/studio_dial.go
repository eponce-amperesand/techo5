//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/touch"
)

const studioDialSendEvery = 150 * time.Millisecond

type studioDialTarget struct {
	center               image.Point
	radius, slop, span   int
	travel               float64
	adjust               dashboard.Adjust
	present, enabled, on bool
}

func (t studioDialTarget) hit(x, y int) bool {
	if !t.present {
		return false
	}
	dx, dy := float64(x-t.center.X), float64(y-t.center.Y)
	distance := math.Hypot(dx, dy)
	if distance < float64(t.radius-t.slop) || distance > float64(t.radius+t.slop) {
		return false
	}
	angle := math.Atan2(dx, -dy) * 180 / math.Pi
	if angle < 0 {
		angle += 360
	}
	return angle <= 140 || angle >= 220
}

type studioDialState struct {
	adjust                                   dashboard.Adjust
	active, moved, dirty, final, open        bool
	lastX, span                              int
	travel                                   float64
	raw, value, drawn, focus                 float64
	frameAt, focusedUntil, sentAt            time.Time
	geometry                                 float64
	angle                                    studioAngularDrag
	centerContact, on, powerPending, powerOn bool
	lastNonzero                              float64
}

type studioDialView struct {
	entity                  string
	adjust                  dashboard.Adjust
	expanded                bool
	show, active, animating bool
	value, focus            float64
	geometry                float64
	on                      bool
}

func (r *renderer) lightDialTarget() studioDialTarget {
	r.zmu.Lock()
	defer r.zmu.Unlock()
	return r.studioLightDial
}

func (r *renderer) publishLightDial(t dashboard.Tile) {
	a := studioDialTarget{center: image.Pt(r.s(205), r.s(218)), radius: r.s(112), slop: r.s(27), span: r.s(240), present: true, on: t.On}
	if t.Adjust != nil && t.Adjust.Kind == "brightness" && t.Adjust.Entity == "light.focos_de_la_casa" && t.Adjust.Max > t.Adjust.Min {
		a.adjust = *t.Adjust
		a.travel = a.adjust.Max - a.adjust.Min
		a.enabled = !t.Gone
	}
	r.zmu.Lock()
	r.studioLightDial = a
	r.zmu.Unlock()
}

func (r *renderer) publishClimateDial(t dashboard.Tile) {
	a := studioDialTarget{center: image.Pt(r.s(510), r.s(218)), radius: r.s(112), slop: r.s(27), span: r.s(240), present: true, on: t.On}
	if t.Adjust != nil && t.Adjust.Kind == "temperature" && t.Adjust.Entity == "climate.termostato_ecolink" &&
		!math.IsNaN(t.Adjust.Value) && !math.IsInf(t.Adjust.Value, 0) &&
		!math.IsNaN(t.Adjust.Min) && !math.IsInf(t.Adjust.Min, 0) &&
		!math.IsNaN(t.Adjust.Max) && !math.IsInf(t.Adjust.Max, 0) && t.Adjust.Max > t.Adjust.Min {
		a.adjust = *t.Adjust
		if a.adjust.Step <= 0 || math.IsNaN(a.adjust.Step) || math.IsInf(a.adjust.Step, 0) {
			a.adjust.Step = 1
		}
		a.travel = 12 * a.adjust.Step
		a.enabled = !t.Gone
	}
	r.zmu.Lock()
	r.studioClimateDial = a
	r.zmu.Unlock()
}

func (r *renderer) studioDialAt(x, y int) studioDialTarget {
	r.zmu.Lock()
	defer r.zmu.Unlock()
	for _, t := range []studioDialTarget{r.studioLightDial, r.studioClimateDial} {
		if t.hit(x, y) {
			return t
		}
	}
	return studioDialTarget{}
}

func (r *renderer) studioDialCenter(p image.Point) studioDialTarget {
	r.zmu.Lock()
	defer r.zmu.Unlock()
	for _, t := range []studioDialTarget{r.studioLightDial, r.studioClimateDial} {
		if t.present && t.enabled && math.Hypot(float64(p.X-t.center.X), float64(p.Y-t.center.Y)) < float64(t.radius)*.55 {
			return t
		}
	}
	return studioDialTarget{}
}

func (d *Display) cancelStudioDialContact() {
	d.mu.Lock()
	d.studioDial.centerContact = false
	if d.studioDial.active {
		d.studioDial.active, d.studioDial.dirty, d.studioDial.final = false, false, false
		d.studioDial.focusedUntil = time.Time{}
		d.studioDial.open = false
	}
	d.mu.Unlock()
}

func (d *Display) closeStudioDial() {
	d.mu.Lock()
	m := &d.studioDial
	a, value, commit := m.adjust, m.value, m.dirty && m.final && !m.active
	power, on := m.powerPending, m.powerOn
	m.powerPending = false
	m.open, m.active, m.dirty, m.final = false, false, false, false
	m.focusedUntil = time.Time{}
	d.mu.Unlock()
	if commit {
		studioSendDial(a, value)
	}
	if power {
		studioSetPower(a, on)
	}
	d.wake()
}

func (d *Display) studioDialPress(p image.Point) {
	if !studioEnabled || d.r == nil {
		return
	}
	page, busy := d.r.studioIdentity()
	if page != "home" || busy || config.Get().Dashboard.Path != "echo-panel/casa" {
		return
	}
	d.mu.Lock()
	m := &d.studioDial
	if m.open {
		cx, cy, rad := studioDialGeometry(m.adjust.Kind, m.geometry)
		cx, cy, rad = cx*d.r.sk(), cy*d.r.sk(), rad*d.r.sk()
		distance := math.Hypot(float64(p.X)-cx, float64(p.Y)-cy)
		m.centerContact = distance < rad*.55
		if distance >= rad*.70 && distance <= rad*1.30 && studioAngle(p, cx, cy) <= 500 {
			m.active, m.moved, m.final = true, m.dirty, false
			m.angle = studioAngularDrag{cx: cx, cy: cy, radius: rad, last: studioAngle(p, cx, cy)}
		}
		d.dashTouched = time.Now()
	} else if m.focus <= .01 {
		t := d.r.studioDialAt(p.X, p.Y)
		if t.present && t.enabled {
			d.beginStudioDialLocked(t, p.X, true, time.Now())
			m.angle.last = studioAngle(p, m.angle.cx, m.angle.cy)
		}
	} else {
		// A contact begun during collapse must not reach a control when
		// the closing animation finishes before that finger lifts.
		d.studioContact.active, d.studioContact.done = true, true
	}
	d.mu.Unlock()
	d.wake()
}

func (d *Display) beginStudioDialLocked(t studioDialTarget, x int, active bool, now time.Time) {
	value := t.adjust.Value
	if !t.on && t.adjust.Kind == "brightness" {
		value = t.adjust.Min
	}
	d.studioDial = studioDialState{adjust: t.adjust, active: active, open: true, lastX: x, span: t.span, travel: t.travel,
		raw: value, value: value, drawn: value, frameAt: now, on: t.on, lastNonzero: t.adjust.Value,
		angle: studioAngularDrag{cx: float64(t.center.X), cy: float64(t.center.Y), radius: float64(t.radius), last: 360}}
	d.dashTouched = now
}

// Buttons are outside the expanded ring and have generous, fixed touch bounds.
func (r *renderer) studioDialButton(p image.Point) int {
	if p.In(r.studioRect(80, 183, 216, 319)) {
		return -1
	}
	if p.In(r.studioRect(744, 183, 880, 319)) {
		return 1
	}
	return 0
}

func (d *Display) studioDialGesture(g touch.Gesture) bool {
	if !studioEnabled || d.r == nil {
		return false
	}
	page, busy := d.r.studioIdentity()
	if page != "home" || busy || config.Get().Dashboard.Path != "echo-panel/casa" {
		d.cancelStudioDialContact()
		return false
	}
	t := d.r.studioDialAt(g.X, g.Y)
	now := time.Now()
	d.mu.Lock()
	m := &d.studioDial
	owned := m.active
	if !owned && !m.open && m.focus <= .01 && g.Kind == touch.Tap {
		center := d.r.studioDialCenter(image.Pt(g.X, g.Y))
		if center.present {
			d.dashTouched = now
			d.mu.Unlock()
			studioTogglePower(center.adjust)
			return true
		}
	}
	if !owned && (m.open || m.focus > .01) {
		if g.Kind == touch.Tap && image.Pt(g.X, g.Y).In(d.r.studioRect(8, 4, 84, 70)) {
			m.open = false
			if !m.final {
				m.dirty = false
			}
			d.mu.Unlock()
			d.wake()
			return true
		}
		if g.Y < d.r.s(72) {
			d.mu.Unlock()
			return false
		}
		if !m.open {
			d.mu.Unlock()
			return true
		}
		owned = true
		if g.Kind == touch.Tap {
			if m.centerContact {
				cx, cy, rad := studioDialGeometry(m.adjust.Kind, m.geometry)
				if math.Hypot(float64(g.X)/d.r.sk()-cx, float64(g.Y)/d.r.sk()-cy) < rad*.55 {
					if m.value > 0 {
						m.lastNonzero = m.value
					}
					m.on = !m.on
					m.powerPending, m.powerOn, m.dirty, m.final = true, m.on, false, false
					if m.adjust.Kind == "brightness" {
						m.value = 0
						if m.on {
							m.value = max(m.lastNonzero, 1)
						}
						m.raw, m.drawn = m.value, m.value
					}
				}
			} else if step := d.r.studioDialButton(image.Pt(g.X, g.Y)); step != 0 && m.geometry > .95 {
				amount := 5.0
				if m.adjust.Kind == "temperature" {
					amount = max(m.adjust.Step, .1)
				}
				m.raw = min(max(m.value+float64(step)*amount, m.adjust.Min), m.adjust.Max)
				value := m.adjust.Snap(m.raw)
				if value != m.value {
					m.value, m.dirty, m.final = value, true, true
					if m.adjust.Kind == "brightness" {
						m.on = value > 0
					}
					m.powerPending = false
				}
			}
		}
		if g.Kind == touch.Tap || g.Kind == touch.Release {
			m.centerContact = false
		}
	} else if !owned && (g.Kind == touch.Tap || g.Kind == touch.Hold) && t.present {
		owned = true
		if !t.enabled {
			*m = studioDialState{active: g.Kind == touch.Hold}
			d.mu.Unlock()
			return true
		}
		d.beginStudioDialLocked(t, g.X, g.Kind == touch.Hold, now)
		m.angle.last = studioAngle(image.Pt(g.X, g.Y), m.angle.cx, m.angle.cy)
	}
	if m.active && (g.Kind == touch.Drag || g.Kind == touch.Release || g.Kind == touch.Tap) {
		if g.Kind != touch.Tap {
			if fraction, ok := m.angle.sample(image.Pt(g.X, g.Y)); ok {
				m.raw = m.adjust.Min + fraction*(m.adjust.Max-m.adjust.Min)
			}
		}
		value := m.adjust.Snap(m.raw)
		if value != m.value {
			m.moved, m.dirty, m.value = true, true, value
			if m.adjust.Kind == "brightness" {
				m.on = value > 0
			}
			m.powerPending = false
		}
		if g.Kind == touch.Release || g.Kind == touch.Tap {
			m.active, m.final = false, m.moved || m.dirty
			m.dirty = m.dirty || m.moved
			m.focusedUntil = now.Add(800 * time.Millisecond)
		}
	}
	if owned {
		d.dashTouched = now
	}
	d.mu.Unlock()
	if owned {
		d.wake()
	}
	return owned
}

// Kept replaceable for deterministic tests: no test sends house commands.
var studioSetBrightness = func(a dashboard.Adjust, v float64) bool { return dashboard.Get().SetBrightnessLatest(a, v) }
var studioSetPower = func(a dashboard.Adjust, on bool) bool { return dashboard.Get().SetPowerLatest(a, on) }
var studioTogglePower = func(a dashboard.Adjust) bool { return dashboard.Get().TogglePowerLatest(a) }
var studioSetTemperature = func(a dashboard.Adjust, v float64) { dashboard.Get().SetLevel(a, v) }

func studioSendDial(a dashboard.Adjust, value float64) bool {
	if a.Kind == "temperature" {
		studioSetTemperature(a, value)
		return true
	} else {
		return studioSetBrightness(a, value)
	}
}

func (d *Display) studioDialFrame(s *scene) {
	if !studioEnabled {
		return
	}
	now := s.now
	d.mu.Lock()
	m := &d.studioDial
	if studioPage(*s) != "home" || config.Get().Dashboard.Path != "echo-panel/casa" {
		*m = studioDialState{}
		d.mu.Unlock()
		return
	}
	if m.adjust.Entity == "" {
		d.mu.Unlock()
		return
	}
	// A disconnected lamp cannot receive delayed commands from a previous frame.
	if t, ok := studioTiles(s.drawn)[m.adjust.Entity]; !ok || t.Gone || t.Adjust == nil {
		*m = studioDialState{active: m.active}
		d.mu.Unlock()
		return
	}
	if m.active {
		d.dashTouched = now
	}
	if m.open && !m.active && !m.dirty && !m.powerPending && now.Sub(m.sentAt) > 2*time.Second {
		t := studioTiles(s.drawn)[m.adjust.Entity]
		actual := t.Adjust.Value
		if m.adjust.Kind == "brightness" && !t.On {
			actual = m.adjust.Min
		}
		m.raw, m.value = actual, m.adjust.Snap(actual)
		m.on = t.On
	}
	dt := min(max(now.Sub(m.frameAt).Seconds(), 0), .1)
	m.frameAt = now
	weight := 1 - math.Exp(-dt/.035)
	m.drawn += (m.value - m.drawn) * weight
	if m.active {
		m.drawn = m.raw
	}
	focus := 0.0
	if m.open || m.active {
		focus = 1
	}
	m.focus += (focus - m.focus) * (1 - math.Exp(-dt/.065))
	if !m.active {
		m.geometry += (focus - m.geometry) * (1 - math.Exp(-dt/.065))
	}
	if math.Abs(focus-m.geometry) < .01 && !m.active {
		m.geometry = focus
	}
	if !m.active && math.Abs(m.value-m.drawn) < .05 {
		m.drawn = m.value
	}
	if math.Abs(focus-m.focus) < .01 {
		m.focus = focus
	}
	// The whole-house group fans out to multiple integrations. Preview locally;
	// streaming its intermediate values makes physical lights replay stale steps.
	releaseOnly := m.adjust.Kind == "temperature" || m.adjust.Entity == "light.focos_de_la_casa"
	s.studioDial = studioDialView{entity: m.adjust.Entity, adjust: m.adjust, expanded: m.open || m.focus > .01, show: m.open || m.active || m.focus > .01,
		active: m.active, value: m.drawn, focus: m.focus, geometry: m.geometry, on: m.on,
		animating: math.Abs(m.value-m.drawn) > .05 || math.Abs(focus-m.focus) > .01 || (!m.active && math.Abs(focus-m.geometry) > .01) || m.powerPending || (m.dirty && (!releaseOnly || m.final))}
	send := m.dirty && (m.final || m.sentAt.IsZero() || now.Sub(m.sentAt) >= studioDialSendEvery)
	if releaseOnly {
		send = m.dirty && m.final
	}
	a, value := m.adjust, m.value
	power, on := m.powerPending, m.powerOn
	if power {
		send = false
	}
	if send {
		m.dirty, m.final, m.sentAt = false, false, now
	}
	d.mu.Unlock()
	if send {
		if !studioSendDial(a, value) {
			d.mu.Lock()
			if d.studioDial.adjust.Entity == a.Entity && d.studioDial.value == value {
				d.studioDial.dirty, d.studioDial.final = true, true
			}
			d.mu.Unlock()
		}
	}
	if power && studioSetPower(a, on) {
		d.mu.Lock()
		if d.studioDial.adjust.Entity == a.Entity && d.studioDial.powerOn == on {
			d.studioDial.powerPending = false
			d.studioDial.sentAt = now
		}
		d.mu.Unlock()
	}
}

func (r *renderer) studioLightRing(t dashboard.Tile, v studioDialView, p studioColors) {
	if v.entity != "" && v.entity != t.Entity {
		v = studioDialView{}
	}
	value := 0.0
	if t.On && t.Adjust != nil {
		value = t.Adjust.Value
	}
	if v.show {
		value = v.value
	}
	value = min(max(value, 0), 100)
	r.studioRingTrack(205, value/100, v.focus, t.Gone, p.yellow, p)
	r.mdiIcon("lightbulb-outline", r.s(187), r.s(157), 36, p.yellow)
	label := "--"
	if !t.Gone && t.Adjust != nil {
		label = t.Adjust.Label(value)
	}
	r.studioCentered(45, true, label, 205, 252, p.fg)
	state := "Apagadas"
	if value > 0 {
		state = "Encendidas"
	}
	if t.Gone {
		state = "Sin conexi\u00f3n"
	}
	r.studioCentered(17, false, state, 205, 282, p.sub)
}

func (r *renderer) studioRingTrack(center int, fraction, focus float64, gone bool, accent color.RGBA, p studioColors) {
	r.studioRingAt(float64(center), 218, 112, 9, 8+3*focus, fraction, focus, gone, accent, p)
}

func (r *renderer) studioRingAt(centerX, centerY, radius, track, thumb, fraction, focus float64, gone bool, accent color.RGBA, p studioColors) {
	fraction = min(max(fraction, 0), 1)
	scale := r.sk()
	cx, cy := centerX*scale, centerY*scale
	rad := radius * scale
	if focus > .01 {
		c := accent
		c.A = uint8(65 * focus)
		c.R, c.G, c.B = uint8(uint16(c.R)*uint16(c.A)/255), uint8(uint16(c.G)*uint16(c.A)/255), uint8(uint16(c.B)*uint16(c.A)/255)
		r.arcBand(cx, cy, rad, (track+20*focus)*scale, 220, 500, c)
	}
	r.arcBand(cx, cy, rad, track*scale, 220, 500, p.rule)
	end := 220 + 280*fraction
	if fraction > 0 && !gone {
		r.arcBand(cx, cy, rad, (track+1)*scale, 220, end, accent)
	}
	angle := (end - 90) * math.Pi / 180
	x, y := int(cx+rad*math.Cos(angle)), int(cy+rad*math.Sin(angle))
	if !gone {
		r.disc(x, y, int(thumb*scale), accent)
		r.disc(x, y, int(max(thumb*.3, 3)*scale), p.bg)
	}
}

func studioAlpha(c color.RGBA, opacity float64) color.RGBA {
	opacity = min(max(opacity, 0), 1)
	c.A = uint8(float64(c.A) * opacity)
	c.R, c.G, c.B = uint8(uint16(c.R)*uint16(c.A)/255), uint8(uint16(c.G)*uint16(c.A)/255), uint8(uint16(c.B)*uint16(c.A)/255)
	return c
}

func studioMix(a, b, p float64) float64 { return a + (b-a)*p }

func (r *renderer) studioValueSize(size int, text string, width int) int {
	for size > 24 && r.width(r.styleFace(true, size), text) > r.s(width) {
		size--
	}
	return size
}

func (r *renderer) studioExpandedDial(s scene) {
	v := s.studioDial
	if !v.expanded || studioPage(s) != "home" {
		return
	}
	p := studioPalette()
	q := min(max(v.focus, 0), 1)
	q = q * q * (3 - 2*q)
	draw.Draw(r.dst, r.dst.Bounds(), image.NewUniform(studioAlpha(p.bg, q)), image.Point{}, draw.Over)
	light := v.adjust.Kind == "brightness"
	origin, title, accent := 510.0, "Clima", p.accent
	if light {
		origin, title, accent = 205, "Todas las luces", p.yellow
	}
	_ = origin
	cx, cy, rad := studioDialGeometry(v.adjust.Kind, v.geometry)
	a := v.adjust
	value := a.Snap(v.value)
	fraction := (v.value - a.Min) / max(a.Max-a.Min, 1)
	r.studioRingAt(cx, cy, rad, studioMix(9, 16, q), studioMix(8, 17, q), fraction, q, false, accent, p)
	fg, sub := p.fg, p.sub
	label := a.Label(value)
	room := int(2 * (rad - 22))
	if light {
		size := int(studioMix(36, 42, q))
		r.mdiIcon("lightbulb-outline", r.s(int(cx)-size/2), r.s(int(studioMix(157, 143, q))), size, accent)
		r.studioCentered(r.studioValueSize(int(studioMix(45, 96, q)), label, room), true, label, int(cx), int(studioMix(252, 276, q)), fg)
		state := "Encendidas"
		if value <= 0 {
			state = "Apagadas"
		}
		r.studioCentered(int(studioMix(17, 22, q)), false, state, int(cx), int(studioMix(282, 317, q)), sub)
	} else {
		r.mdiIcon("power", r.s(int(cx)-16), r.s(143), 32, accent)
		r.studioCentered(r.studioValueSize(int(studioMix(62, 106, q)), label, room), true, label, int(cx), int(studioMix(237, 268, q)), fg)
		state := "Temperatura objetivo"
		if !v.on {
			state = "Apagado"
		}
		r.studioCentered(int(studioMix(18, 22, q)), false, state, int(cx), int(studioMix(278, 312, q)), sub)
	}
	if q > .01 {
		fadeFg, fadeSub := studioAlpha(p.fg, q), studioAlpha(p.sub, q)
		draw.Draw(r.dst, r.studioRect(0, 12, 780, 68), image.NewUniform(p.bg), image.Point{}, draw.Src)
		r.mdiIcon("arrow-left", r.s(28), r.s(22), 32, fadeFg)
		r.studioText(30, true, title, 104, 49, fadeFg)
		r.mdiIcon("clock-outline", r.s(820), r.s(22), 30, fadeSub)
		if v.geometry > .95 {
			for _, item := range []struct {
				x    int
				icon string
			}{{96, "minus"}, {760, "plus"}} {
				fill := studioAlpha(p.rule, q)
				r.roundFill(r.studioRect(item.x, 199, item.x+104, 303), 8, fill, fill)
				r.mdiIcon(item.icon, r.s(item.x+29), r.s(228), 46, fadeFg)
			}
		}
		r.studioCentered(18, false, a.Label(a.Min), 350, 447, fadeSub)
		r.studioCentered(18, false, a.Label(a.Max), 610, 447, fadeSub)
	}
}

func (r *renderer) studioClimateRing(t dashboard.Tile, v studioDialView, p studioColors) {
	if v.entity != t.Entity {
		v = studioDialView{}
	}
	value, fraction, label := 0.0, 0.0, "--"
	if t.Adjust != nil && !t.Gone {
		a := *t.Adjust
		if a.Step <= 0 {
			a.Step = 1
		}
		value = a.Value
		if v.show {
			value = v.value
		}
		fraction = (value - a.Min) / max(a.Max-a.Min, 1)
		label = a.Label(a.Snap(value))
	}
	r.studioRingTrack(510, fraction, v.focus, t.Gone || t.Adjust == nil, p.accent, p)
	size := 62
	if t.ClimateRange != "" && !t.Gone && t.Adjust == nil {
		label, size = t.ClimateRange, 43
	}
	r.studioCentered(size, true, label, 510, 237, p.fg)
	r.studioCentered(18, false, studioClimateSubtitle(t), 510, 278, p.sub)
}

func studioClimateSubtitle(t dashboard.Tile) string {
	if t.Entity == "" {
		return "Sin termostato"
	}
	if t.Gone {
		return "Sin conexi\u00f3n"
	}
	if !t.On {
		return "Apagado"
	}
	return "Temperatura objetivo"
}
