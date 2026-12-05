package voice

import (
	"os"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/wakeword"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/led"
	"github.com/HuskerMinion/techo5/echod/internal/hardware/speaker"
	"github.com/HuskerMinion/techo5/echod/internal/lib/agc"
)

const (
	verificationPrefix = 1500 * time.Millisecond
	verificationMaxAge = time.Second
	verificationMinPCM = 800 * time.Millisecond
)

func verificationEnabled() bool { return os.Getenv("TECHO5_WAKE_VERIFICATION") == "1" }

func (c *conversation) verificationID(slot int) (string, bool) {
	if !verificationEnabled() || c.vs == nil || !c.vs.WakeWordAudio() {
		return "", false
	}
	if _, ok := c.backendFor(slot).(ha); !ok {
		return "", false
	}
	words := c.activeWords()
	if slot < 0 || slot >= len(words) {
		return "", false
	}
	// Home Assistant only sets the subscription flag when the verifier can
	// handle every active word. The word list belongs to the verifier.
	return words[slot], words[slot] != ""
}

type wakeCapture struct {
	frames  <-chan []int16
	pre     []int16
	close   func()
	prefix  int // Samples before the local detection, excluding arbitration wait.
	request esphome.WakeWordAudio
	leveler *agc.AGC
}

func verificationBoundary(buffered int, age time.Duration) int {
	return min(samplesIn(verificationPrefix), max(0, buffered-samplesIn(max(0, age-captureLag))))
}

// captureVerification takes history and subscribes to live audio at one boundary.
// The prefix length sent on the wire must describe that same history.
func (c *conversation) captureVerification(n nextTurn, be backend) *wakeCapture {
	if !n.woke || n.followUp || n.continued || n.confirmed || n.at.IsZero() || !n.chimed.IsZero() {
		return nil
	}
	id, ok := c.verificationID(n.slot)
	age := time.Since(n.at)
	if !ok || age < 0 || age > verificationMaxAge {
		return nil
	}
	prefixDuration := verificationPrefix
	if !c.busyAt.IsZero() {
		prefixDuration = min(prefixDuration, n.at.Sub(c.busyAt))
	}
	if prefixDuration < verificationMinPCM {
		return nil
	}
	frames, pre, closeCapture := c.source.ListenHistory("verified turn", prefixDuration+age)
	prefix := verificationBoundary(len(pre), time.Since(n.at))
	if prefix < samplesIn(verificationMinPCM) {
		closeCapture()
		return nil
	}
	cutoff := config.Get().Wake.Slot(n.slot).Threshold
	probability := cutoff
	if c.scores.peak > 0 && c.scores.peakSlot == n.slot && near(c.scores.peakAt, n.at) {
		probability = c.scores.peak
	}
	size := uint32(2 * prefix)
	request := esphome.WakeWordAudio{ID: id, Probability: float32(probability), Cutoff: float32(cutoff), Bytes: size, Bytes2: size}
	leveler := c.assistLeveler(be)
	return &wakeCapture{frames: frames, pre: pre, close: closeCapture, prefix: prefix, request: request, leveler: leveler}
}

func (c *conversation) acceptVerifiedWake() {
	c.verifying = false
	c.hold(true)
	c.enter(phaseListening)
	c.showListeningEffect()
	if wakeword.Tones(c.slot, false) {
		verifiedChime()
	}
}

// Overlay a short confirmation without pausing or trimming incoming speech.
var verifiedChime = func() { speaker.Get().Beep(1170, 65, 0.11) }

func (c *conversation) showListeningEffect() {
	if effect := wakeword.Effect(c.slot); effect != "" {
		c.claim.Play(led.LookFor(effect, c.phase.String()), c.ring.Base())
	}
}
