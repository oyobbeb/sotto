# Sotto

Low-latency, one-on-one voice calls built on WebRTC.

**Goal:** 50 ms mouth to ear between Seoul and Tokyo.

| Both callers on | Stock WebRTC | Sotto | Network alone |
|---|---:|---:|---:|
| Wired | 77 ms | **27 ms** | 17 ms |
| Wi-Fi | 112 ms | **37 ms** | 21 ms |
| 5G | 99 ms | **52 ms** | 34 ms |
| LTE | 173 ms | **79 ms** | 51 ms |

Real calls with WebRTC M150 on one Mac, over emulated networks: 15 ms between the two cities, Wi-Fi and LTE lines replayed
from measurements, and a 5G line that is partly a guess. Mean of 16 measurements. The phones' own sound hardware is not in
these numbers. [All results](bench/results/README.md).

> Early work. An iPhone made its first call on 2026-12-19, to a Mac over Wi-Fi and a TURN relay: sound blocks of 2.5 ms,
> a jitter buffer near 9 ms, none of 65,198 packets lost ([numbers](bench/results/phone.md)). Mouth to ear between
> two phones is not measured yet. The Android library is not here yet.

## How it gets there

Milliseconds saved by each step, on top of the one before:

| Step | Wired | Wi-Fi | 5G | LTE |
|---|---:|---:|---:|---:|
| Settings alone: 10 ms packets, a jitter buffer that forgets quickly, no bandwidth estimation | 23 | 31 | 18 | 31 |
| Lower limits in NetEq, Opus in restricted low-delay mode | 12 | 14 | 15 | 19 |
| A jitter buffer of our own in place of NetEq | 6 | 23 | 8 | 36 |
| 5 ms packets, sound in blocks of 2.5 ms | 8 | 7 | 7 | 7 |

The price: 142 kbps on the wire instead of 59, and more sound made up for late packets, 0.1 to 1.7% instead of 0 to 0.2%.
ViSQOL rates the speech 4.4 to 4.5, against 4.1 to 4.2 for stock WebRTC. The last step turns off WebRTC's own echo
cancelling. On iPhones the system does that job. [What each step costs](bench/results/README.md#what-each-step-buys).

## What's inside

| Folder | What it does |
|---|---|
| [`webrtc`](webrtc) | Five patches to WebRTC, a jitter buffer of our own, the call settings that go with them, and the script that builds it all for macOS and iPhones |
| [`sdk/ios`](sdk/ios) | SottoKit, a Swift package that makes a call between two iPhones |
| [`sdk/android`](sdk/android) | The same kit in Kotlin. Its parts are tested, but it has not made a call yet |
| [`sdk/wire`](sdk/wire) | The signals that two phones send each other, and a real offer. Both kits read them in their tests |
| [`bench`](bench) | Measures mouth to ear in real calls on one Mac, over an emulated network or a real TURN server. Holds all results |

## Measure it

```sh
bench/run.sh quick
```

Takes about 30 seconds. [What you need first](bench/README.md#what-it-needs).

## The name

*Sotto voce* is Italian for "in a low voice". そっと (*sotto*) is Japanese for "softly".

## License

[Apache 2.0](LICENSE). The patches quote lines of WebRTC, and what `webrtc/build.sh` builds is WebRTC, which keeps
[its own licence](webrtc/LICENSE.webrtc). [NOTICE](NOTICE) says what that asks of you.
