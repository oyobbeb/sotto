# Bench

Measures how long speech takes from one caller's microphone to the other caller's speaker inside WebRTC, on one Mac,
over an emulated network. Run it from the top folder. Each run writes its tables to [`results`](../results).

```
./run.sh ruler       # 15 s. Proves the measuring tool on delays known beforehand. Fails above 0.1 ms error
./run.sh quick       # 35 s. Two settings on three networks
./run.sh codec       # 25 s. Opus alone: look-ahead and quality, also in modes WebRTC does not offer
./run.sh floor       # 1 s. Arithmetic, no calls: the least delay each network allows
./run.sh processing  # 1 min. What WebRTC's own echo cancelling and noise suppression cost
./run.sh source      # 8 min. Numbers inside WebRTC changed, which needs a build of our own
./run.sh settings    # 9 min. One setting at a time, all reachable from an app
./run.sh loss        # 7 min. What protects against lost packets, and at what price
./run.sh networks    # 12 min. The best settings on every network
./run.sh full        # all of it, about 40 min
```

A sweep takes about one core.

`DBG=1` prints why a call was repeated. `KEEP=1` keeps the recorded sound in `out/`.

## Files

| file | what it does |
|---|---|
| `bench/main.m` | Two WebRTC peers in one process, each with a fake sound card. No real microphone or speaker is opened |
| `bench/shim.c` | Sits between WebRTC and macOS, so that other work on the Mac does not count as delay |
| `lab/link.go` | Delay, jitter and loss from a seed, hooked into the relay. Same seed, same network |
| `lab/call.go` | Runs one call and splits its delay into parts |
| `lab/audio.go` | Finds the delay by matching what was heard with what was said. Also STOI, written from the 2011 paper |
| `lab/sweep.go`, `lab/plans.go` | Networks, settings, tables |
| `lab/patch.go` | Copies of the library with single numbers changed, to see what a source build would buy. Never shipped |
| `lab/codec.go` | Opus on its own |
| `lab/floor.go` | The least delay each network allows |

## What it needs

- `vendor/LiveKitWebRTC.framework`, the macOS part of release 150.7871.08 of livekit/webrtc-xcframework, which is WebRTC
  M150 under other names. A stand-in until there is a build of our own. `vendor/` is not in git and must stay out.
- Go, Homebrew's `opus` for `lab/codec.go`, and `ffmpeg` for `signal/make.sh`, which makes the test speech on first use.
  The speech is not in git: Apple licenses what its voices say for personal use only.

## How the time is taken

- The fake microphone speaks on a fixed 10 ms grid and the fake speaker plays on another. Both grids use the one
  hardware clock that the relay also uses.
- Sample `n` counts as spoken when a real microphone would have picked it up, so the 10 ms it takes to fill a block is
  part of the delay. Sample `k` counts as heard when its block starts to play.
- The delay of each 40 ms window of speech is the shift at which heard and said match best.
- Two phones' clocks sit anywhere against each other, which moves the delay by up to 10 ms. The runs spread evenly over
  those positions.
- Nothing from the first 6 s counts, apart from the `first 3 s` column. The jitter buffer is still settling then.
- Packets travel over Unix sockets, which WebRTC takes for UDP. On UDP loopback macOS held single packets for up to
  27 ms while other programs ran. On Unix sockets the worst was 0.03 ms.
- A call is thrown away and repeated when an audio tick or the relay ran more than 3 ms late, or a packet left more than
  one frame plus 5 ms late. The table shows how often (`redone`).
- The same seed gives the same network, not the same delay. WebRTC's jitter buffer settles in a different place each
  time, often 15 ms apart. `single runs` shows the range. Compare the `mean` column, which repeats within about 2 ms.
- `buffer` in the tables is what WebRTC's older statistics say the jitter buffer holds, asked every 97 ms.
  `not explained` is the measured total minus all the parts, so it is the error of the split.
- The sound hardware of a phone is not in any number here.
