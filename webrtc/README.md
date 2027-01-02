# WebRTC, changed for low delay

Nothing of WebRTC itself is in this repo. Here are five small patches, a jitter buffer of our own, and one script that
puts them into a checkout and builds the library, for the [bench](../bench) on macOS and for iPhones.

```sh
# Once. About 12 GB and half an hour. Needs Xcode, and depot_tools in the PATH.
mkdir webrtc-checkout && cd webrtc-checkout
cat > .gclient <<'END'
solutions = [{"name": "src", "url": "https://webrtc.googlesource.com/src.git@refs/branch-heads/7871", "deps_file": "DEPS",
              "managed": False, "custom_deps": {}}]
target_os = ["ios", "mac"]
END
gclient sync --no-history

# Then, from the top folder of this repo. About 15 minutes the first time.
webrtc/build.sh <path>/webrtc-checkout/src
```

It builds four libraries into `vendor/`, each with one thing more than the one before:

| Build | What is in it |
|---|---|
| `stock` | WebRTC as it comes |
| `known` | Lower values in its jitter buffer, and Opus in its low-delay mode (patches 2 and 3) |
| `player` | Our own player in place of the jitter buffer (patch 4) |
| `sotto` | Sound moves in blocks of 2.5 ms instead of 10 (patch 5) |

WebRTC is branch 7871, which is M150. Every patch can be left out on its own, except that 5 needs 4.

## On iOS

```sh
webrtc/build.sh <path>/webrtc-checkout/src ios
```

This puts `WebRTC.xcframework` into `vendor/ios`: the `sotto` build for iPhones and for the simulator on Apple silicon,
from iOS 14 on. The module is called `WebRTC`, as Google's is, so an app can have only one of the two.

Inside it is `LICENSE.md` with the licences of WebRTC and of every library built into it. An app that ships the library
has to show them, and so does anyone who passes the library on. [NOTICE](../NOTICE) has the short version.

If an app stops at `ld: mis-aligned LINKEDIT string pool`, the library was stripped with LLVM's `llvm-strip`. Build it
again and strip it with Xcode's. A second strip does not repair it.

An app has to set three things.

**1. The sound block.** Every block of the phone is waiting time, once at the microphone and once at the speaker. WebRTC
asks for 20 ms, this build asks for 5. The phone decides what it really gives, so look at what came out. The simulator
gives 10.7 ms whatever you ask for, and can say 2.7. Set it before the call starts:

```swift
let sound = RTCAudioSessionConfiguration.webRTC()
sound.ioBufferDuration = 0.0025  // the default here is 0.005
RTCAudioSessionConfiguration.setWebRTC(sound)
// in the call
print(AVAudioSession.sharedInstance().ioBufferDuration)
```

On the bench, on a wired line and without real sound hardware, the size changes the delay and not the sound
([measured](../bench/results/player-block.md)):

| samples in a block | 120 | 128 | 256 | 512 |
|---|---|---|---|---|
| length, ms | 2.5 | 2.7 | 5.3 | 10.7 |
| mouth to ear, ms | 27 | 30 | 34 | 42 |
| ViSQOL, speech | 4.51 | 4.52 | 4.52 | 4.51 |

Leave the rest of it alone: category `playAndRecord`, mode `voiceChat`, 48 kHz, one channel. WebRTC applies all of it when
the sound starts. An app that sets up the audio session by itself has to set the same values.

**2. 5 ms packets.** The sender uses what the other side's description asks for. So change the description that comes in,
on both phones, before `setRemoteDescription`. `111` stands for the number in the line `a=rtpmap:111 opus/48000/2`.

```
a=fmtp:111 minptime=3;useinbandfec=0;maxaveragebitrate=48000
a=ptime:5
```

Replace the `a=fmtp` line of Opus and any `a=ptime` that is there. `minptime` must not be above 5, or WebRTC raises `ptime`
to it when it writes the description again. Take out the lines with `transport-cc`, `transport-wide-cc` and
`abs-send-time` as well, which turns bandwidth estimation off. These are the values in
[`low-delay.json`](low-delay.json).

**3. CallKit only.** There the system starts the audio session, not WebRTC. Set `useManualAudio` of
`RTCAudioSession.sharedInstance()` to true before the call. When CallKit says that the session is active, call
`audioSessionDidActivate` and set `isAudioEnabled` to true. When it ends, `audioSessionDidDeactivate` and false.

**Echo.** iOS cancels it, not WebRTC. The sound goes through Apple's voice-processing unit, which also does the volume
control. WebRTC turns its own echo cancelling, noise suppression and volume control off on iPhones anyway, so patch 5 takes
away only its filter for very low tones. The option to force WebRTC's own echo cancelling has no effect in this build.

## Decide this first: patch 5 turns off WebRTC's echo cancelling

WebRTC's own echo cancelling, noise suppression and volume control only take blocks of 10 ms. With patch 5 they are out of
the path, and the phone has to do all three. iOS does, and WebRTC already uses that on iPhones. Android phones differ, and a
phone without good echo cancelling sends the other person their own voice back. What the phone's own processing adds to the
delay is not measured yet.

Such a phone can use the `player` build, which keeps WebRTC's processing. The price is 10 ms packets and blocks, 7
to 8 ms more on every network, plus what the processing itself takes: roughly 15 ms for everything, 10 for echo cancelling
alone ([measured](../bench/results/processing.md)). A call between the two builds has not been tried.

## What each change does, and why it works

Delay in a call is waiting. A sound waits until a packet is full, until the packet has crossed the network, until slower
packets have had a chance to arrive too, and until the speaker asks for its next block.

| Patch | What waits less |
|---|---|
| `1-export-sound-card-header` | Nothing. The bench needs it to plug in its own microphone and speaker |
| `2-lower-jitter-buffer` | WebRTC's jitter buffer starts at 80 ms and moves in steps of 20. Now it starts at 20 and moves in steps of 5. Only used by `known`, as a comparison |
| `3-opus-low-delay` | Opus normally looks 6.5 ms ahead, so that it can switch to a mode for very low bitrates. A call never uses that mode at 32 kbps and up. In the restricted mode it looks 2.5 ms ahead |
| `4-own-player` | Puts `player/` in the place of WebRTC's jitter buffer |
| `5-short-blocks` | WebRTC moves sound in blocks of 10 ms, and everything waits for a full block. Now the block is 2.5 ms, and the speaker gets exactly as many samples as it asks for, 128 or 512 on an iPhone. On iOS it also asks the phone for blocks of 5 ms instead of 20 |

## The player

`player/lead.h` decides how long to wait, `player/player.cc` does the rest.

**How long to wait.** WebRTC's buffer works out a good delay and then cannot get there. On a wired line it wants 5 to 8 ms,
sits at 20 and asks to shorten on every block. But shortening needs 30 ms of sound in stock, and a call with low delay
never has that. So each call keeps the delay it happened to start with, anywhere from 33 to 50 ms in total.
The player asks a simpler question of every packet: *how early could I have started to play and
still have had you in time?* Over the last 5 seconds that gives one number per packet, and the answer is a choice among
them. Waiting for the slowest one is safe and slow. Skipping the slowest few is faster and costs a little made-up sound.
The rule takes the delay with the best sum of the two.

**How to get there.** WebRTC changes its delay by cutting out or doubling a whole pitch period, for which it needs 30 ms
of sound in stock. The player plays 1% faster or slower until it is right, which needs no stock. That shifts the pitch by a
sixth of a semitone while it lasts. While sound is missing anyway, the player moves at once instead.

**What if a packet is late.** Opus makes up sound that continues what was there. When the packet comes in a moment later its
sound is not played any more, but it still repairs the decoder, because each Opus packet builds on the one before. Without
that repair the damage goes on after the gap: at 6% late packets STOI is 0.92 instead of 0.97.

**What if the way gets longer for good**, as from Wi-Fi to a mobile network. After a stall the held packets come all at
once, and then one that is in time. If only late ones keep coming for 0.1 s, the way has changed. The player then goes back
to the sound that just came in and plays on from there. A way that gets X ms longer costs X plus about 0.1 s of made-up
sound.

**What if the line stalls.** The sound of the stall is given up. This is a choice. Playing it late, as WebRTC does, loses
no words but keeps the delay up for seconds afterwards. A stall of 0.5 s costs 0.5 s of sound here, and the delay is back
to normal at once.

**What if the speaker stops.** A phone asks for no sound for a moment when it changes from the earpiece to the loudspeaker.
Packets keep coming in, and without a rule for it they would all wait in front of the speaker from then on. The player
notices that the speaker is more than 50 ms late, drops what came in meanwhile and goes on at the delay it had
([measured](../bench/results/speaker-stops.md)). While the speaker stays off, as in a phone call that cuts in, the player
keeps the last 2 s of packets and no more.

`bench/lab/player_test.go` checks all of these, and two sound cards that do not run equally fast.

## Limits

- The player takes mono Opus only, so WebRTC's way to send every packet twice (RED) does not work with it. The speaker has
  to run at 48 kHz or a simple fraction of it. At 44.1 kHz the sound is right, but the delay is 20 ms longer. On iOS the
  phone converts to 48 kHz in that case.
- With patch 5 the sounds of two people talking to one phone are added up and clipped if that gets too loud. WebRTC's
  limiter, which avoids the clipping, only takes blocks that divide by 20 and would stop the app at 128.
- When the way gets shorter, the delay follows slowly: 4 s to be sure, then 1% faster. 60 ms less take about 10 s. Only
  100 ms and more are skipped at once.
- The player guesses more sound than WebRTC's buffer does, because it waits less. `late_cost` in `player.h` sets the
  trade, and [results](../bench/results) show it.
- If the speaker stops for less than 50 ms, the delay goes up by that much and comes down as slowly as when the way gets
  shorter. A speaker that asks for 160 ms of sound at once looks as if it stopped each time, and the sound breaks. 80 ms at
  once works.
- One iPhone has run it, and its delay from mouth to ear is not measured. The numbers come from macOS. The iOS simulator
  carries sound through its own audio unit at the same quality, with blocks of 512 samples, and with those cut to 128 and
  256. Echo is not tested.
- In the simulator, turn the audio session to `playAndRecord` a second before the first call. Otherwise iOS can wait for
  itself and stop the app after 9 s.
- There is no Android library yet. Its two fast ways to reach the sound hardware (AAudio, OpenSL ES) go through the code
  that patch 5 changes. The third, AudioRecord, insists on 10 ms.
