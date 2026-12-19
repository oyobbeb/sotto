# Sotto

Voice calls between two people with as little delay as possible. Built on Google's WebRTC.

**Goal:** 50 ms from one person's microphone to the other's speaker, between Seoul and Tokyo.

So far 27 ms on a wired line, 37 on Wi-Fi, 52 on 5G and 79 on LTE, without the phones' own sound hardware.
[All results](results/README.md).

> Early work. The iOS library builds and runs in the simulator, but no phone has run it. The Android library is not here yet.

## What's inside

| Folder | What it does |
|---|---|
| [`relay`](relay) | Passes sound between two callers. Neither one sees the other's address |
| [`settings`](settings) | WebRTC settings tuned for low delay |
| [`webrtc`](webrtc) | Our changes to WebRTC, as patches, and a script that builds it |
| [`bench`](bench) | Measures the delay from mouth to ear on one Mac |

## Measure it

```sh
./run.sh quick
```

Takes about 30 seconds. [What you need first](bench/README.md#what-it-needs).

## The name

*Sotto voce* is Italian for "in a low voice". そっと (*sotto*) is Japanese for "softly".

## License

[Apache 2.0](LICENSE)
