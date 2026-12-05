package voice

import (
	"bytes"
	"context"
	"testing"
	"time"

	esphome "github.com/ygelfand/go-esphome-device"
	"github.com/ygelfand/go-esphome-device/api"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/activity"
	"github.com/HuskerMinion/techo5/echod/internal/lib/agc"
)

func TestVerificationNegotiatesWithHomeAssistant(t *testing.T) {
	c := idleTurn(t)
	t.Setenv("TECHO5_WAKE_VERIFICATION", "0")
	if Wanted()&esphome.FeatureWakeWordAudio != 0 {
		t.Fatal("verification was advertised without opt-in")
	}
	t.Setenv("TECHO5_WAKE_VERIFICATION", "1")
	if Wanted()&esphome.FeatureWakeWordAudio == 0 {
		t.Fatal("verification was not advertised")
	}
	words := []string{"okay_nabu", "hey_jarvis"}
	c.words.Store(&words)
	if _, ok := c.verificationID(0); ok {
		t.Fatal("verified without an Assist subscription")
	}
	conn := &esphome.Conn{}
	flags := uint32(api.VoiceAssistantSubscribeFlag_VOICE_ASSISTANT_SUBSCRIBE_WAKE_WORD_AUDIO)
	if err := c.vs.Handle(context.Background(), conn, &api.SubscribeVoiceAssistantRequest{Subscribe: true, Flags: flags}); err != nil {
		t.Fatal(err)
	}
	if id, ok := c.verificationID(1); !ok || id != "hey_jarvis" {
		t.Fatalf("second slot: %q, %v", id, ok)
	}
	mixed := []string{"okay_nabu", "nova"}
	c.words.Store(&mixed)
	if id, ok := c.verificationID(1); !ok || id != "nova" {
		t.Fatal("ignored negotiated support for a custom wake word")
	}
	// The current stock verifier will withdraw the flag for these words.
	if err := c.vs.Handle(context.Background(), conn, &api.SubscribeVoiceAssistantRequest{Subscribe: true}); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.verificationID(0); ok {
		t.Fatal("verified without the subscription flag")
	}
}

func TestVerificationBoundaryLeavesCommandAfterElectionInTheStream(t *testing.T) {
	age := 300 * time.Millisecond
	buffer := samplesIn(verificationPrefix + age)
	if got := verificationBoundary(buffer, age); got != samplesIn(verificationPrefix) {
		t.Fatalf("prefix %d includes part of the election window", got)
	}
	if got := verificationBoundary(samplesIn(100*time.Millisecond), age); got != 0 {
		t.Fatalf("incomplete history has a prefix of %d", got)
	}
}

func TestVerifiedPumpKeepsPrefixAndCommandOnNegotiatedChannels(t *testing.T) {
	c := idleTurn(t)
	ch := &channels{}
	prefix, _ := voiced(1.5, -40)
	command, frames := voiced(.32, -30)
	in := make(chan []int16, len(frames))
	for _, f := range frames {
		in <- f
	}
	close(in)
	full := append(append([]int16{}, prefix...), command...)
	captured := &wakeCapture{prefix: len(prefix), leveler: agc.New(16000, -18, agc.State{})}
	c.pump(context.Background(), ch.backend(), 0, false, false, false, "test", -1, 0, full, in, captured)
	for len(c.out) > 0 {
		if err := (<-c.out)(); err != nil {
			t.Fatal(err)
		}
	}
	if want := pcm(append(full, command...)); !bytes.Equal(ch.data2, want) || len(ch.data) != len(want) {
		t.Fatalf("stream has %d/%d bytes; want %d on each channel", len(ch.data), len(ch.data2), len(want))
	}
}

func TestVerifiedVerdictRevealsOnlyAcceptedTurns(t *testing.T) {
	original := verifiedChime
	t.Cleanup(func() { verifiedChime = original })
	for _, tt := range []struct {
		accept bool
		tone   config.Tone
		chimes int
	}{{true, config.ToneChirp, 1}, {false, config.ToneChirp, 0}, {true, config.ToneNone, 0}} {
		accept := tt.accept
		c := idleTurn(t)
		if err := config.Set().Wake(0).Tone(tt.tone); err != nil {
			t.Fatal(err)
		}
		chimes := 0
		verifiedChime = func() { chimes++ }
		c.phase = phaseListening
		c.verifying = true
		c.be = c.ha
		c.turn = c.log.Begin(1, "Okay Nabu", activity.WakeWord)
		eventType := api.VoiceAssistantEvent_VOICE_ASSISTANT_WAKE_WORD_REJECTED
		if accept {
			eventType = api.VoiceAssistantEvent_VOICE_ASSISTANT_WAKE_WORD_END
		}
		c.pipeline(esphome.PipelineEvent{Type: eventType})
		select {
		case event := <-c.events:
			c.handle(event)
		case <-time.After(time.Second):
			t.Fatal("the ESPHome verdict did not reach the conversation")
		}
		if c.verifying {
			t.Fatalf("verdict not handled: %v", accept)
		}
		if (c.phase == phaseListening) != accept || (c.shown.Phase == phaseListening.String()) != accept {
			t.Fatalf("verdict %v showed %q, phase %v", accept, c.shown.Phase, c.phase)
		}
		c.handle(event{kind: evWakeEnd}) // A duplicate or late verdict must not chime.
		if chimes != tt.chimes {
			t.Fatalf("accepted %v, tone %v: made %d chimes, want %d", accept, tt.tone, chimes, tt.chimes)
		}
		if accept {
			c.idle("test", activity.Canceled)
		}
	}
}
