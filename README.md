# Sotto

Voice calls between two people with as little delay as possible. Built on Google's WebRTC.

**Goal:** 50 ms from one person's microphone to the other's speaker, between Seoul and Tokyo.

> Early work. The iOS and Android libraries are not here yet.

## What's inside

| Folder | What it does |
|---|---|
| [`relay`](relay) | Passes sound between two callers. Neither one sees the other's address |
| [`settings`](settings) | WebRTC settings tuned for low delay |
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
