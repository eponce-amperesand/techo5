# Next-generation voice

This experimental branch supports Home Assistant's buffered wake-word
verification. Keep the current firmware to hand before testing.

- Opt in with `TECHO5_WAKE_VERIFICATION=1` in the echod process environment,
  then restart the daemon so Home Assistant reads the new feature flag.
- Enable Next-generation voice in Home Assistant Labs and check Voice Support is
  running. Use only Okay Nabu, Hey Jarvis or Hey Mycroft on each participating
  device. Keep the legacy server-side streaming wake option off for this test.
- The local detector and nearest-device selection still run first. If Home
  Assistant requested wake audio, only the winning Echo sends a short slice of
  microphone history with the command that follows. The verifier adds no
  continuous audio stream.
- The Echo shows listening and ducks media after acceptance. If the slot has a
  wake tone enabled, it plays a short confirmation without pausing the stream.
  A rejected wake ends quietly. Button and direct-pipeline turns keep
  their existing behavior. The legacy wake-confirmation path stays available
  when Home Assistant does not request wake audio.

This branch is for bench testing first. Check a true wake with no pause before
the command, similar-sounding TV dialogue, a long command with a pause, an
action-button turn, and two eligible devices in earshot. Test both Show and Dot.
Unsetting the environment variable and restarting restores the legacy behavior.
