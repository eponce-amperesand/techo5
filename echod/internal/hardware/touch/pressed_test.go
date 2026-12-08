//go:build !dot && !spot && !panel

package touch

import (
	"context"
	"image"
	"io"
	"slices"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/lib/input"
)

func TestPressedAtFirstCompleteReport(t *testing.T) {
	defer func(w, h int) { Width, Height = w, h }(Width, Height)
	Width, Height = 960, 480

	type notification struct {
		kind string
		at   image.Point
	}
	type step struct {
		event input.Event
		want  []notification
	}
	abs := func(code uint16, v int32, want ...notification) step {
		return step{input.Event{Type: input.EvAbs, Code: code, Value: v}, want}
	}
	key := func(v int32, want ...notification) step {
		return step{input.Event{Type: input.EvKey, Code: btnTouch, Value: v}, want}
	}
	report := func(want ...notification) step {
		return step{input.Event{Type: input.EvSyn, Code: synReport}, want}
	}
	dropped := step{event: input.Event{Type: input.EvSyn, Code: synDropped}}
	down, up := notification{kind: "down"}, notification{kind: "up"}
	press := func(x, y int) notification { return notification{"pressed", image.Pt(x, y)} }
	gesture := func(k Kind, x, y int) notification { return notification{string(k), image.Pt(x, y)} }

	for _, tc := range []struct {
		name  string
		steps []step
	}{
		{"wait for both axes and a report", []step{
			abs(absMTTrackingID, 1, down), report(),
			abs(absMTPositionX, 100), report(),
			abs(absMTPositionY, 200), report(press(200, 379)), report(),
			abs(absMTTrackingID, -1, gesture(Tap, 200, 379), up), report(),
		}},
		{"cached axes and one changed axis", []step{
			abs(absMTTrackingID, 1, down), abs(absMTPositionX, 100), abs(absMTPositionY, 200),
			report(press(200, 379)), abs(absMTTrackingID, -1, gesture(Tap, 200, 379), up),
			abs(absMTTrackingID, 2, down), report(press(200, 379)),
			abs(absMTTrackingID, -1, gesture(Tap, 200, 379), up),
			abs(absMTTrackingID, 3, down), abs(absMTPositionX, 110), report(press(200, 369)),
			abs(absMTTrackingID, -1, gesture(Tap, 200, 369), up),
			abs(absMTTrackingID, 4, down), abs(absMTPositionY, 210), report(press(210, 369)),
			abs(absMTTrackingID, -1, gesture(Tap, 210, 369), up),
		}},
		{"coordinates before tracking id", []step{
			abs(absMTPositionX, 100), abs(absMTPositionY, 200), report(),
			abs(absMTTrackingID, 1, down), report(press(200, 379)),
			abs(absMTTrackingID, -1, gesture(Tap, 200, 379), up),
		}},
		{"second finger cannot supply missing axes or press", []step{
			abs(absMTTrackingID, 1, down), abs(absMTPositionX, 100), report(),
			abs(absMTSlot, 1), abs(absMTTrackingID, 2),
			abs(absMTPositionX, 300), abs(absMTPositionY, 400), report(),
			abs(absMTSlot, 0), abs(absMTPositionY, 200), report(press(200, 379)),
			abs(absMTSlot, 1), abs(absMTPositionY, 450), report(),
			abs(absMTSlot, 0), abs(absMTTrackingID, -1, gesture(Tap, 200, 379)), report(),
			abs(absMTSlot, 1), report(), abs(absMTTrackingID, -1, up), report(),
		}},
		{"lift without coordinates never presses", []step{
			abs(absMTTrackingID, 1, down), report(),
			abs(absMTTrackingID, -1, up), report(),
			abs(absMTTrackingID, 2, down), abs(absMTPositionX, 100), report(),
			abs(absMTTrackingID, -1, up), report(),
		}},
		{"lost sync cancels and forgets cached coordinates", []step{
			abs(absMTTrackingID, 1, down), abs(absMTPositionX, 100), abs(absMTPositionY, 200),
			report(press(200, 379)),
			{dropped.event, []notification{up}},
			abs(absMTPositionX, 300), abs(absMTPositionY, 400), abs(absMTTrackingID, 8), report(),
			abs(absMTTrackingID, 2, down), report(), abs(absMTPositionX, 110), report(),
			abs(absMTPositionY, 210), report(press(210, 369)),
			abs(absMTTrackingID, -1, gesture(Tap, 210, 369), up),
		}},
		{"lost sync before coordinates cancels pending press", []step{
			abs(absMTTrackingID, 1, down), abs(absMTPositionX, 100), report(),
			{dropped.event, []notification{up}}, abs(absMTPositionY, 200), report(),
			abs(absMTTrackingID, 2, down), abs(absMTPositionY, 210), report(),
			abs(absMTPositionX, 110), report(press(210, 369)),
			abs(absMTTrackingID, -1, gesture(Tap, 210, 369), up),
		}},
		{"press precedes follow hold drag and release", []step{
			abs(absMTTrackingID, 1, down), abs(absMTPositionX, 100), abs(absMTPositionY, 200),
			report(press(200, 379)), abs(absMTPositionX, 80),
			report(gesture(Hold, 200, 379), gesture(Drag, 200, 399)),
			report(gesture(Drag, 200, 399)),
			abs(absMTTrackingID, -1, gesture(Release, 200, 399), up),
		}},
		{"BTN_TOUCH and tracking id do not double press", []step{
			key(1, down), abs(absMTTrackingID, 1), abs(absMTPositionX, 100), abs(absMTPositionY, 200),
			report(press(200, 379)), key(0, gesture(Tap, 200, 379), up), abs(absMTTrackingID, -1),
			abs(absMTTrackingID, 2, down), key(1), report(press(200, 379)),
			abs(absMTTrackingID, -1, gesture(Tap, 200, 379), up), key(0),
		}},
		{"landscape coordinates are clamped", []step{
			abs(absMTTrackingID, 1, down), abs(absMTPositionX, 500), abs(absMTPositionY, 1000),
			report(press(959, 0)), abs(absMTTrackingID, -1, gesture(Tap, 959, 0), up),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, listen := range []bool{true, false} {
				name := "subscribed"
				if !listen {
					name = "unsubscribed"
				}
				t.Run(name, func(t *testing.T) {
					s := &Screen{rawW: 480, rawH: 960}
					s.SetFollow(true) // Exercise Hold/Drag without a timer or sleeps.
					var got []notification
					s.Down.Listen(func(v bool) {
						if v {
							got = append(got, down)
						} else {
							got = append(got, up)
						}
					})
					s.Gestures.Listen(func(g Gesture) { got = append(got, gesture(g.Kind, g.X, g.Y)) })
					if listen {
						s.Landed.Listen(func(p Point) {
							if !s.Touched() {
								t.Error("Pressed fired while not touched")
							}
							s.SetFollow(true) // Hook callbacks must run outside s.mu.
							got = append(got, press(p.X, p.Y))
						})
					}
					i := 0
					read := func() (input.Event, error) {
						if i > 0 {
							want := slices.Clone(tc.steps[i-1].want)
							if !listen {
								want = slices.DeleteFunc(want, func(n notification) bool { return n.kind == "pressed" })
							}
							if !slices.Equal(got, want) {
								t.Fatalf("event %d: got %v, want %v", i-1, got, want)
							}
							got = nil
						}
						if i == len(tc.steps) {
							return input.Event{}, io.EOF
						}
						e := tc.steps[i].event
						i++
						return e, nil
					}
					_ = s.track(context.Background(), "test", read)
					if s.Touched() {
						t.Error("contact was not released")
					}
				})
			}
		})
	}
}
