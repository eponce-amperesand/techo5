//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"image/color/palette"
	"image/draw"
	"image/gif"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
)

func expandedScene(t *testing.T) scene {
	t.Helper()
	config.Use(filepath.Join(t.TempDir(), "state.json"))
	previewFont(t)
	_ = config.Set().Dashboard().Path("echo-panel/casa")
	_ = config.Set().Screen().Language("es")
	old := studioEnabled
	studioEnabled = true
	t.Cleanup(func() { studioEnabled = old })
	s := scene{now: time.Date(2026, 11, 8, 10, 30, 0, 0, time.Local), phase: "idle", showDash: true, dashMode: config.DashboardDrawn}
	s.drawn.Sections = []dashboard.Section{{Blocks: []dashboard.Block{{Tiles: []dashboard.Tile{
		{Entity: "light.focos_de_la_casa", On: true, Adjust: &dashboard.Adjust{Entity: "light.focos_de_la_casa", Kind: "brightness", Value: 70, Max: 100, Step: 1}},
		{Entity: "climate.termostato_ecolink", On: true, Adjust: &dashboard.Adjust{Entity: "climate.termostato_ecolink", Kind: "temperature", Value: 72, Min: 50, Max: 90, Step: 1}},
		{Entity: "cover.opengarage", Value: "closed"},
	}}}}}
	return s
}

func expandedFrame(s scene, kind string, focus float64, open bool) *image.RGBA {
	tile := studioTiles(s.drawn)["light.focos_de_la_casa"]
	if kind == "climate" {
		tile = studioTiles(s.drawn)["climate.termostato_ecolink"]
	}
	s.studioDial = studioDialView{entity: tile.Entity, adjust: *tile.Adjust, expanded: open, show: open, active: open, value: tile.Adjust.Value, focus: focus, geometry: focus, on: tile.On}
	img := image.NewRGBA(image.Rect(0, 0, 960, 480))
	r := newRenderer(img)
	r.draw(s)
	return img
}

func TestStudioExpandedDialPaintAndPreview(t *testing.T) {
	s := expandedScene(t)
	for _, mode := range []struct{ name, value string }{{"light", config.ThemeModeLight}, {"dark", ""}} {
		_ = config.Set().Screen().ThemeMode(mode.value)
		p := studioPalette()
		for _, kind := range []string{"lights", "climate"} {
			img := expandedFrame(s, kind, 1, true)
			if img.Bounds() != image.Rect(0, 0, 960, 480) {
				t.Fatal("wrong frame bounds")
			}
			if studioColorCount(img, image.Rect(315, 170, 645, 320), p.fg) < 1500 {
				t.Fatal("large value missing")
			}
			if studioColorCount(img, image.Rect(315, 80, 645, 420), p.rule) < 100 {
				t.Fatal("expanded track missing")
			}
			r := newRenderer(img)
			r.useFont()
			for _, text := range []string{"100%", "68.5\u00b0", "22.5\u00b0"} {
				size := r.studioValueSize(106, text, 266)
				if r.width(r.styleFace(true, size), text) > r.s(266) || size < 72 {
					t.Fatal("expanded numeric value does not fit legibly")
				}
			}
			for _, tc := range []struct {
				p    image.Point
				want int
			}{{image.Pt(148, 251), -1}, {image.Pt(812, 251), 1}, {image.Pt(480, 245), 0}} {
				if got := r.studioDialButton(tc.p); got != tc.want {
					t.Fatal("stepper hit area mismatch")
				}
			}
			if dir := os.Getenv("SHOW_PREVIEW"); dir != "" {
				f, err := os.Create(filepath.Join(dir, "expanded-"+kind+"-"+mode.name+".png"))
				if err != nil {
					t.Fatal(err)
				}
				if err = png.Encode(f, img); err != nil {
					_ = f.Close()
					t.Fatal(err)
				}
				if err = f.Close(); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestStudioExpandedDialAnimationPreview(t *testing.T) {
	dir := os.Getenv("SHOW_PREVIEW")
	if dir == "" {
		t.Skip("SHOW_PREVIEW not set")
	}
	s := expandedScene(t)
	_ = config.Set().Screen().ThemeMode(config.ThemeModeLight)
	p := studioPalette()
	colors := append(color.Palette{p.bg, p.fg, p.rule, p.yellow, p.accent, p.sub}, palette.Plan9[:250]...)
	for _, kind := range []string{"lights", "climate"} {
		animation := &gif.GIF{LoopCount: 0}
		add := func(focus float64, open bool, delay int) {
			frame := expandedFrame(s, kind, focus, open)
			indexed := image.NewPaletted(frame.Bounds(), colors)
			draw.FloydSteinberg.Draw(indexed, indexed.Bounds(), frame, image.Point{})
			animation.Image = append(animation.Image, indexed)
			animation.Delay = append(animation.Delay, delay)
		}
		add(0, false, 80)
		for i := 0; i <= 9; i++ {
			add(1-math.Exp(-float64(i)*.03/.065), true, 3)
		}
		add(1, true, 120)
		for i := 0; i <= 9; i++ {
			add(math.Exp(-float64(i)*.03/.065), true, 3)
		}
		add(0, false, 80)
		file, err := os.Create(filepath.Join(dir, "expanded-"+kind+".gif"))
		if err != nil {
			t.Fatal(err)
		}
		if err = gif.EncodeAll(file, animation); err != nil {
			_ = file.Close()
			t.Fatal(err)
		}
		if err = file.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
