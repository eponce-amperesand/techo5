//go:build !dot && !spot

package display

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/home"
	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

// This local skin is opt-in and leaves the signed release untouched. Removing
// the marker and restarting the daemon returns to the upstream interface.
var studioEnabled = func() bool {
	_, err := os.Stat("/data/techo5-linux/studio.enabled")
	if err == nil {
		clockStyles = []struct{ label, value string }{
			{"Editorial", styleClassic}, {"Instrumento", styleBig}, {"Semana", styleDashboard},
		}
	}
	return err == nil
}()

//go:embed studio_assets/weather.png
var studioAtlas []byte

var studioArt struct {
	once  sync.Once
	image image.Image
	cache sync.Map
}

var (
	studioWhite  = color.RGBA{248, 249, 247, 255}
	studioInk    = color.RGBA{22, 25, 27, 255}
	studioDark   = color.RGBA{16, 19, 21, 255}
	studioMuted  = color.RGBA{126, 139, 143, 255}
	studioOrange = color.RGBA{244, 111, 49, 255}
	studioYellow = color.RGBA{244, 195, 57, 255}
	studioTeal   = color.RGBA{72, 204, 181, 255}
)

type studioColors struct {
	light                bool
	bg, fg, sub, rule    color.RGBA
	accent, teal, yellow color.RGBA
}

func studioPalette() studioColors {
	if lightThemeShown() {
		return studioColors{
			light: true, bg: studioWhite, fg: studioInk,
			sub: color.RGBA{103, 116, 118, 255}, rule: color.RGBA{218, 224, 223, 255},
			accent: color.RGBA{187, 66, 18, 255}, teal: color.RGBA{18, 113, 99, 255}, yellow: color.RGBA{158, 105, 9, 255},
		}
	}
	return studioColors{
		bg: studioDark, fg: studioWhite, sub: studioMuted, rule: color.RGBA{48, 57, 60, 255},
		accent: studioOrange, teal: studioTeal, yellow: studioYellow,
	}
}

func studioVariant() int {
	switch clockStyle() {
	case styleBig:
		return 1
	case styleDashboard:
		return 2
	default:
		return 0
	}
}

func (r *renderer) studioArtAt(condition string, box image.Rectangle) {
	i := studioWeatherIndex(condition)
	if i < 0 {
		return
	}
	studioArt.once.Do(func() { studioArt.image, _ = png.Decode(bytes.NewReader(studioAtlas)) })
	if studioArt.image == nil {
		return
	}
	key := [3]int{i, box.Dx(), box.Dy()}
	var art *image.RGBA
	if cached, ok := studioArt.cache.Load(key); ok {
		art = cached.(*image.RGBA)
	} else {
		atlas := studioArt.image
		w, h := atlas.Bounds().Dx()/3, atlas.Bounds().Dy()/2
		cell := image.Rect((i%3)*w, (i/3)*h, (i%3+1)*w, (i/3+1)*h)
		art = image.NewRGBA(image.Rect(0, 0, box.Dx(), box.Dy()))
		xdraw.CatmullRom.Scale(art, art.Bounds(), atlas, cell, draw.Src, nil)
		studioArt.cache.Store(key, art)
	}
	draw.Draw(r.dst, box, art, image.Point{}, draw.Over)
}

func (r *renderer) studioText(size int, bold bool, text string, x, y int, c color.RGBA) {
	f := r.styleFace(bold, size)
	r.text(f, text, r.s(x), r.s(y), c)
}

func (r *renderer) studioCentered(size int, bold bool, text string, cx, y int, c color.RGBA) {
	f := r.styleFace(bold, size)
	r.text(f, text, r.s(cx)-r.width(f, text)/2, r.s(y), c)
}

func (r *renderer) studioRect(x0, y0, x1, y1 int) image.Rectangle {
	return image.Rect(r.s(x0), r.s(y0), r.s(x1), r.s(y1))
}

func (r *renderer) studioHeader(title string, p studioColors) {
	r.studioText(32, true, title, 32, 52, p.fg)
	r.mdiIcon("clock-outline", r.s(820), r.s(22), 32, p.sub)
	r.mdiIcon("cog-outline", r.s(900), r.s(22), 32, p.accent)
}

func (r *renderer) studioDots(variant int, p studioColors) {
	for i := 0; i < 3; i++ {
		x, half, c := 460+i*20, 3, p.sub
		if i == variant {
			half, c = 8, p.accent
		}
		r.roundFill(r.studioRect(x-half, 463, x+half, 469), 3, c, c)
	}
}

func studioDays(s scene) []hass.Day {
	if len(s.style.days) != 0 {
		return s.style.days
	}
	return home.Get().Forecast()
}

func (r *renderer) studioClock(s scene) {
	variant := studioVariant()
	if variant == 2 {
		r.studioWeek(s)
		return
	}
	p := studioPalette()
	fillCanvas(r.dst, p.bg)
	r.mdiIcon("home-outline", r.s(822), r.s(22), 30, p.sub)
	r.mdiIcon("cog-outline", r.s(900), r.s(22), 30, p.accent)
	r.studioText(16, true, "CASA / RELOJ", 34, 38, p.sub)
	days := studioDays(s)
	condition, caption := studioSky(s.weather.Condition, s.now, days)
	temp := s.weather.Temp
	if temp == "" {
		temp = "--"
	}
	words := conditionWords(condition)
	if words == "" {
		words = "Sin datos"
	}
	if variant == 1 {
		r.studioCentered(164, true, clockHM(s.now), 480, 203, p.fg)
		r.studioCentered(23, false, locale.ShortDate(s.now, screenLang()), 480, 244, p.sub)
		r.studioArtAt(condition, r.studioRect(230, 250, 302, 322))
		f := r.styleFace(true, 48)
		r.text(f, r.fit(f, temp, r.s(140)), r.s(322), r.s(305), p.fg)
		f = r.styleFace(false, 20)
		r.text(f, r.fit(f, words, r.s(260)), r.s(486), r.s(280), p.sub)
		r.studioText(18, false, caption, 486, 306, p.sub)
		r.setWeatherAt(r.studioRect(220, 250, 760, 320))
		r.setDateAt(r.studioRect(230, 217, 730, 248))
	} else {
		r.studioText(144, true, clockHM(s.now), 28, 205, p.fg)
		r.studioText(25, false, locale.ShortDate(s.now, screenLang()), 36, 253, p.sub)
		r.studioArtAt(condition, r.studioRect(535, 56, 755, 276))
		f := r.styleFace(true, 65)
		r.text(f, r.fit(f, temp, r.s(180)), r.s(748), r.s(183), p.fg)
		f = r.styleFace(false, 20)
		r.text(f, r.fit(f, words, r.s(194)), r.s(740), r.s(218), p.sub)
		r.studioText(18, false, caption, 748, 247, p.sub)
		r.setWeatherAt(r.studioRect(530, 65, 930, 440))
		r.setDateAt(r.studioRect(32, 222, 510, 270))
	}
	r.studioForecast(days, p)
	r.studioDots(variant, p)
	if len(runningTimers(s)) > 0 {
		r.timersFoot(s, r.s(442))
	}
}

func (r *renderer) studioWeek(s scene) {
	p := studioPalette()
	fillCanvas(r.dst, p.bg)
	r.studioText(16, true, "CASA / SEMANA", 34, 38, p.sub)
	r.mdiIcon("home-outline", r.s(822), r.s(22), 30, p.sub)
	r.mdiIcon("cog-outline", r.s(900), r.s(22), 30, p.accent)
	r.studioText(92, true, clockHM(s.now), 32, 144, p.fg)
	r.studioText(23, false, locale.ShortDate(s.now, screenLang()), 36, 190, p.sub)
	days := studioDays(s)
	condition, caption := studioSky(s.weather.Condition, s.now, days)
	r.studioArtAt(condition, r.studioRect(545, 40, 705, 200))
	temp := s.weather.Temp
	if temp == "" {
		temp = "--"
	}
	f := r.styleFace(true, 52)
	r.text(f, r.fit(f, temp, r.s(188)), r.s(740), r.s(133), p.fg)
	r.studioText(18, false, caption, 744, 172, p.sub)
	draw.Draw(r.dst, r.studioRect(32, 217, 928, 218), image.NewUniform(p.rule), image.Point{}, draw.Src)
	if len(days) == 0 {
		r.studioCentered(24, false, "Pron\u00f3stico no disponible", 480, 340, p.sub)
	}
	for i, d := range days[:min(len(days), 7)] {
		x := 96 + 128*i
		r.studioCentered(24, true, locale.ShortWeekday(d.When, screenLang()), x, 254, p.fg)
		r.studioArtAt(d.Condition, r.studioRect(x-53, 268, x+53, 374))
		r.studioCentered(22, true, studioTemps(d), x, 408, p.fg)
		if d.Rain >= 0 {
			r.studioCentered(17, false, fmt.Sprintf("Lluvia %d%%", d.Rain), x, 441, p.sub)
		}
	}
	r.studioDots(2, p)
	r.setWeatherAt(r.studioRect(535, 64, 930, 448))
	r.setDateAt(r.studioRect(32, 158, 430, 200))
	if len(runningTimers(s)) > 0 {
		r.timersFoot(s, r.s(461))
	}
}

func (r *renderer) studioForecast(days []hass.Day, p studioColors) {
	draw.Draw(r.dst, r.studioRect(32, 327, 928, 328), image.NewUniform(p.rule), image.Point{}, draw.Src)
	if len(days) == 0 {
		r.studioCentered(20, false, "Pron\u00f3stico no disponible", 480, 395, p.sub)
		return
	}
	for i, d := range days[:min(len(days), 7)] {
		x := 96 + i*128
		r.studioCentered(20, true, locale.ShortWeekday(d.When, screenLang()), x, 350, p.fg)
		r.studioArtAt(d.Condition, r.studioRect(x-34, 356, x+34, 424))
		r.studioCentered(19, false, studioTemps(d), x, 443, p.sub)
		if i == 0 {
			r.roundButton(r.studioRect(x-27, 450, x+27, 453), 1, p.accent)
		}
	}
}

func studioTemps(d hass.Day) string {
	number := func(v float64) string {
		if math.IsNaN(v) {
			return "--"
		}
		return fmt.Sprintf("%.0f\u00b0", v)
	}
	return number(d.High) + " / " + number(d.Low)
}

func studioTiles(v dashboard.Drawn) map[string]dashboard.Tile {
	out := map[string]dashboard.Tile{}
	for _, s := range v.Sections {
		for _, b := range s.Blocks {
			for _, t := range append(append([]dashboard.Tile{}, b.Tiles...), b.Rows...) {
				out[t.Entity] = t
			}
		}
	}
	return out
}

func (r *renderer) studioDashboard(s scene) bool {
	if config.Get().Dashboard.Path != "echo-panel/casa" {
		return false
	}
	tiles := studioTiles(s.drawn)
	if _, ok := tiles["light.focos_de_la_casa"]; !ok {
		return false
	}
	p := studioPalette()
	fillCanvas(r.dst, p.bg)
	r.studioHeader("Casa", p)
	r.publishLightDial(tiles["light.focos_de_la_casa"])
	r.publishClimateDial(tiles["climate.termostato_ecolink"])
	var zones []dashTile
	for _, spec := range []struct {
		entity, label string
		cx            int
	}{
		{"light.focos_de_la_casa", "Todas las luces", 205},
		{"climate.termostato_ecolink", "Clima", 510},
	} {
		t := tiles[spec.entity]
		expanded := s.studioDial.expanded && s.studioDial.entity == t.Entity
		if strings.HasPrefix(t.Entity, "light.") {
			if !expanded {
				r.studioLightRing(t, s.studioDial, p)
			}
			// The ring owns brightness scrubbing. Keep the center's ordinary
			// toggle/color actions, without the old whole-tile slider.
			t.Adjust = nil
		} else {
			if !expanded {
				r.studioClimateRing(t, s.studioDial, p)
			}
			t.Adjust = nil
		}
		r.studioCentered(25, true, spec.label, spec.cx, 351, p.fg)
		b := r.studioRect(spec.cx-132, 90, spec.cx+132, 363)
		r.zone(&zones, b, t)
	}
	for i, item := range []struct{ label, icon, path string }{
		{"Habitaciones", "view-grid-outline", "luces"},
		{"M\u00fasica", "music-note-outline", "musica"},
		{"Estado", "shield-home-outline", "estado"},
	} {
		y := 92 + i*92
		r.mdiIcon(item.icon, r.s(744), r.s(y+12), 30, p.teal)
		r.studioText(22, false, item.label, 791, y+36, p.fg)
		zones = append(zones, dashTile{r: r.studioRect(720, y, 948, y+76), action: &dashboard.Action{View: "echo-panel/" + item.path}})
	}
	draw.Draw(r.dst, r.studioRect(32, 386, 928, 387), image.NewUniform(p.rule), image.Point{}, draw.Src)
	r.mdiIcon("garage", r.s(42), r.s(408), 38, p.teal)
	garage := tiles["cover.opengarage"]
	state := garage.Value
	switch strings.ToLower(garage.Value) {
	case "closed":
		state = "Cerrado"
	case "open":
		state = "Abierto"
	case "opening":
		state = "Abriendo"
	case "closing":
		state = "Cerrando"
	}
	if state == "" {
		state = "Estado desconocido"
	}
	if garage.Gone {
		state = "Sin conexi\u00f3n"
	}
	r.studioText(25, true, "Garaje", 98, 433, p.fg)
	r.studioText(22, false, state, 222, 433, p.sub)
	r.studioText(21, false, "Controles", 768, 433, p.teal)
	r.mdiIcon("chevron-right", r.s(884), r.s(407), 32, p.teal)
	zones = append(zones, dashTile{r: r.studioRect(30, 392, 932, 463), action: &dashboard.Action{View: "echo-panel/garaje"}})
	r.setDash(zones, r.h)
	return true
}

func (r *renderer) studioSettings(sel category, v cardView, pick *pickerView, pickScroll int) {
	r.flat = true
	defer func() { r.flat = false }()
	v.rows = append([]settingRow(nil), v.rows...)
	translations := map[string][2]string{
		"dimmest":    {"Brillo m\u00ednimo", "Nivel en una habitaci\u00f3n oscura"},
		"idledim":    {"Atenuar al descansar", "Recuperar brillo al interactuar"},
		"roomlights": {"Pantalla independiente", "No apagarla con las luces de la casa"},
		"auto":       {"Brillo autom\u00e1tico", "Seg\u00fan la luz de la habitaci\u00f3n"},
		"night":      {"Horario nocturno", ""},
		"clockstyle": {"Dise\u00f1o del reloj", ""},
		"clock":      {"Formato de hora", ""},
	}
	if screenLang() == "es" {
		for i := range v.rows {
			if words, ok := translations[v.rows[i].id]; ok {
				v.rows[i].label, v.rows[i].sub = words[0], words[1]
			}
		}
	}
	p := studioPalette()
	old := []color.RGBA{walnut, amber, cream, dim, ember}
	walnut, amber, cream, dim, ember = p.bg, p.accent, p.fg, p.sub, p.rule
	defer func() { walnut, amber, cream, dim, ember = old[0], old[1], old[2], old[3], old[4] }()
	fillCanvas(r.dst, p.bg)
	r.pending = r.pending[:0]
	r.mdiIcon("arrow-left", r.s(25), r.s(19), 32, p.fg)
	r.studioText(30, true, "Ajustes", 80, 46, p.fg)
	r.addZone(zone{r: r.studioRect(10, 6, 212, 65), kind: zoneDone})
	labels := []string{"Pantalla", "Audio y voz", "Alarmas", "Conexiones", "Privacidad", "General"}
	for c := category(0); c < categories; c++ {
		y := 84 + int(c)*59
		fg := dim
		if c == sel {
			fg = p.fg
			r.roundButton(r.studioRect(18, y+4, 22, y+43), 2, p.accent)
		}
		r.icon(c, r.s(44), r.s(y+23), fg)
		r.studioText(21, c == sel, labels[c], 76, y+31, fg)
		r.addZone(zone{r: r.studioRect(14, y, 219, y+53), kind: zoneCat, cat: c})
	}
	draw.Draw(r.dst, r.studioRect(232, 80, 233, 458), image.NewUniform(ember), image.Point{}, draw.Src)
	r.studioText(27, true, labels[sel], 258, 108, p.fg)
	card := r.studioRect(242, 34, 946, 469)
	list := r.studioRect(242, 130, 946, 461)
	base := append([]byte(nil), r.dst.Pix...)
	maxScroll := r.rowList(card, list, v.rows, v.scroll, p.bg, base)
	x := r.s(926)
	for _, a := range v.actions {
		left := r.pillButton(x, r.s(103), a.label, a.style)
		r.addZone(zone{r: image.Rect(left-r.s(4), r.s(80), x+r.s(4), r.s(126)), kind: zoneAction, id: a.id})
		x = left - r.s(12)
	}
	pickMax := 0
	if pick != nil {
		pickMax = r.picker(*pick, pickScroll)
	}
	r.zmu.Lock()
	r.zones, r.pending = r.pending, r.zones
	r.cardMax, r.pickMax = maxScroll, pickMax
	r.zmu.Unlock()
}

func (d *Display) studioHome() {
	home.Get().HideCamera()
	d.mu.Lock()
	d.sheet, d.drawer, d.deckUp, d.wifiOpen = false, false, false, false
	d.customs.up = ""
	d.weatherUntil, d.calUntil = time.Time{}, time.Time{}
	d.calDetail = nil
	d.radar = false
	d.closeAlert()
	d.dashColor, d.dashMedia, d.dashClimate, d.dashFan = nil, nil, nil, nil
	d.dashDrag = drawnDrag{}
	d.mu.Unlock()
	dashboard.Get().Tap(dashboard.Action{View: "echo-panel/casa"})
	d.openDashboard()
}
