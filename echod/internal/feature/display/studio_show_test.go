//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/home"
	"github.com/HuskerMinion/techo5/echod/internal/lib/hass"
)

func TestStudioMissingTemperatures(t *testing.T) {
	if got := studioTemps(hass.Day{High: math.NaN(), Low: 36}); got != "-- / 36\u00b0" {
		t.Fatal(got)
	}
	if studioWeatherIndex("unknown") != -1 {
		t.Fatal("unknown weather must not show sun")
	}
}

func TestStudioPaletteFollowsRoom(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	oldSensor := hasLightSensor
	hasLightSensor = func() bool { return true }
	t.Cleanup(func() {
		hasLightSensor = oldSensor
		room.forget()
	})
	if err := config.Set().Screen().ThemeMode(config.ThemeModeAuto); err != nil {
		t.Fatal(err)
	}
	for _, lit := range []bool{false, true} {
		room.forget()
		lux := 0.0
		if lit {
			lux = themeLightLux
		}
		room.step(lux, time.Now())
		for _, style := range []string{styleClassic, styleBig, styleDashboard} {
			if err := config.Set().Screen().ClockStyle(style); err != nil {
				t.Fatal(err)
			}
			p := studioPalette()
			bg, fg := studioDark, studioWhite
			if lit {
				bg, fg = studioWhite, studioInk
			}
			if p.light != lit || p.bg != bg || p.fg != fg {
				t.Fatalf("style %q, room light=%t: palette %+v", style, lit, p)
			}
		}
	}
}

func TestStudioPreviewsAndTargets(t *testing.T) {
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	previewFont(t)
	if err := config.Set().Screen().Language("es"); err != nil {
		t.Fatal(err)
	}
	if err := config.Set().Dashboard().Path("echo-panel/casa"); err != nil {
		t.Fatal(err)
	}
	old := studioEnabled
	studioEnabled = true
	t.Cleanup(func() { studioEnabled = old })
	at := time.Date(2026, 11, 7, 10, 42, 0, 0, time.Local)
	s := scene{now: at, phase: "idle", weather: home.Weather{Condition: "partlycloudy", Temp: "68\u00b0"}}
	for i, c := range []string{"partlycloudy", "sunny", "cloudy", "rainy", "snowy", "sunny", "cloudy"} {
		s.style.days = append(s.style.days, hass.Day{When: at.AddDate(0, 0, i), Condition: c, High: 68 + float64(i), Low: 42 + float64(i)})
	}
	s.drawn.Sections = []dashboard.Section{{Blocks: []dashboard.Block{{Tiles: []dashboard.Tile{
		{Entity: "light.focos_de_la_casa", On: true, Adjust: &dashboard.Adjust{Entity: "light.focos_de_la_casa", Kind: "brightness", Value: 70, Max: 100}, Tap: &dashboard.Action{Entity: "light.focos_de_la_casa", Service: "light.toggle"}},
		{Entity: "climate.termostato_ecolink", Adjust: &dashboard.Adjust{Entity: "climate.termostato_ecolink", Kind: "temperature", Value: 72, Min: 45, Max: 95}},
		{Entity: "cover.opengarage"},
	}}}}}
	for _, mode := range []struct{ name, value string }{{"dark", ""}, {"light", config.ThemeModeLight}} {
		for _, name := range []string{"editorial", "instrument", "week", "home", "settings"} {
			t.Run(name+"-"+mode.name, func(t *testing.T) {
				if err := config.Set().Screen().ThemeMode(mode.value); err != nil {
					t.Fatal(err)
				}
				p := studioPalette()
				img := image.NewRGBA(image.Rect(0, 0, 960, 480))
				r := newRenderer(img)
				r.useFont()
				ruleAt := image.Pt(32, 327)
				frame := s
				variant := 0
				switch name {
				case "home":
					frame.showDash = true
					if !r.studioDashboard(s) {
						t.Fatal("custom dashboard not selected")
					}
					zones, _ := r.dash()
					if len(zones) != 6 {
						t.Fatalf("zones=%d", len(zones))
					}
					garage := false
					for _, z := range zones {
						if (z.entity == "light.focos_de_la_casa" || z.entity == "climate.termostato_ecolink") && z.adjust != nil {
							t.Fatal("old whole-tile slider must not compete with the dials")
						}
						if image.Pt(480, 430).In(z.r) {
							garage = true
							if z.action == nil || z.action.View != "echo-panel/garaje" || z.action.Service != "" {
								t.Fatal("garage strip must only navigate to explicit controls")
							}
						}
						if z.action != nil && z.action.Service != "" && z.entity == "cover.opengarage" {
							t.Fatal("home must never move garage")
						}
					}
					if !garage {
						t.Fatal("missing garage navigation")
					}
					ruleAt = image.Pt(32, 386)
				case "settings":
					frame.showSheet = true
					s.sheet = settings{cat: catDisplay, brightness: 60, auto: true, now: at}
					before := [5]color.RGBA{walnut, amber, cream, dim, ember}
					r.settingsScreen(s)
					if after := [5]color.RGBA{walnut, amber, cream, dim, ember}; after != before {
						t.Fatal("settings leaked its temporary palette")
					}
					ruleAt = image.Pt(232, 100)
				default:
					value := styleClassic
					if name == "instrument" {
						value, variant = styleBig, 1
					}
					if name == "week" {
						value, variant = styleDashboard, 2
						ruleAt = image.Pt(32, 217)
					}
					if err := config.Set().Screen().ClockStyle(value); err != nil {
						t.Fatal(err)
					}
					r.studioClock(s)
					for i := 0; i < 3; i++ {
						want := p.sub
						if i == variant {
							want = p.accent
						}
						if got := img.RGBAAt(460+i*20, 466); got != want {
							t.Errorf("page dot %d: got %v, want %v", i, got, want)
						}
					}
					leftTime := studioColorCount(img, image.Rect(32, 80, 180, 200), p.fg)
					if name == "instrument" && leftTime != 0 {
						t.Error("instrument time must be centered, not in the Editorial column")
					}
					if name == "editorial" && leftTime == 0 {
						t.Error("Editorial time missing from left column")
					}
					if name == "instrument" && studioColorCount(img, image.Rect(220, 80, 740, 203), p.fg) == 0 {
						t.Error("centered instrument time missing")
					}
				}
				r.studioFinish(frame)
				if got := img.RGBAAt(0, 0); got != p.bg {
					t.Errorf("background: got %v, want %v", got, p.bg)
				}
				if got := img.RGBAAt(ruleAt.X, ruleAt.Y); got != p.rule {
					t.Errorf("divider: got %v, want %v", got, p.rule)
				}
				if studioColorCount(img, img.Rect, p.fg) < 100 || studioColorCount(img, img.Rect, p.sub) < 50 {
					t.Error("missing themed foreground or secondary text")
				}
				colors := map[uint32]bool{}
				for y := 0; y < 480; y += 8 {
					for x := 0; x < 960; x += 8 {
						rr, gg, bb, _ := img.At(x, y).RGBA()
						colors[rr<<16|gg<<8|bb] = true
					}
				}
				if len(colors) < 20 {
					t.Fatal("blank preview")
				}
				if dir := os.Getenv("SHOW_PREVIEW"); dir != "" {
					f, err := os.Create(filepath.Join(dir, "studio-"+name+"-"+mode.name+".png"))
					if err != nil {
						t.Fatal(err)
					}
					err = png.Encode(f, img)
					closeErr := f.Close()
					if err != nil {
						t.Fatal(err)
					}
					if closeErr != nil {
						t.Fatal(closeErr)
					}
				}
			})
		}
	}
}

func studioColorCount(img *image.RGBA, box image.Rectangle, c color.RGBA) int {
	n := 0
	box = box.Intersect(img.Rect)
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			if img.RGBAAt(x, y) == c {
				n++
			}
		}
	}
	return n
}
