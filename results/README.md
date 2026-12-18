# Results

Measured on 2026-12-19 with WebRTC M150 on one Mac, over emulated networks. Delay is from one caller's microphone to the
other's speaker, without the sound hardware of the phones. That part is not measured here.

## How close is 50 ms?

Mean delay in ms. In brackets, the range over single calls.

| Network, both callers | WebRTC as it comes | Best settings, stock library | Best settings, changed library | Left of 50 ms for the phones |
|---|---|---|---|---|
| Wired, 17 ms one way | 74 | 57 | **43** (33 to 50) | 7 |
| Good Wi-Fi | 80 | 61 | **51** (48 to 57) | none |
| Wired, 1% of packets lost | 80 | 61 | **47** (42 to 53) | 3 |
| Wired, 3% of packets lost | 85 | 62 | **49** (43 to 55) | 1 |
| 5G | 99 | 86 | **67** (59 to 78) | none, 17 over |
| LTE | 128 | 98 | **88** (83 to 95) | none, 38 over |
| LTE with stalls | 200 | 158 | **145** (91 to 192) | none, 95 over |

- Wired, the goal is in reach. Both phones together may then add 7 ms.
- On 5G and LTE the network alone takes 35 and 47 ms on average. Even on paper the least is 53 and 71 ms, before any
  phone hardware (`floor.md`). So 50 ms is not realistic there.
- The 5G and LTE numbers rest partly on guesses. `lab/plans.go` gives the source of each one.
- The rows with packet loss use RED in the changed library.

## Where the time goes

Mean ms. Each part is measured on its own, and the last column is what they fail to explain.

| | Filling a frame | Opus look-ahead | Sending | Network | Jitter buffer | Total | Unexplained |
|---|---|---|---|---|---|---|---|
| Wired, as it comes | 20.0 | 6.4 | 0.2 | 17.3 | 29.8 | 74.0 | 0.3 |
| Wired, best with stock library | 10.0 | 6.4 | 0.1 | 17.3 | 22.7 | 56.9 | 0.4 |
| Wired, best with changed library | 10.0 | 2.5 | 0.1 | 17.3 | 13.4 | 43.3 | 0.0 |
| 5G, as it comes | 20.0 | 6.4 | 0.2 | 34.8 | 36.9 | 98.5 | 0.2 |
| 5G, best with changed library | 10.0 | 2.5 | 0.1 | 34.8 | 19.8 | 67.2 | 0.0 |

The jitter buffer includes the wait for the next 10 ms tick of the speaker, 5 ms on average.

## What each setting buys today

With any WebRTC library. Compared on the wired and the 5G network.

| Setting | Gain, ms | Price |
|---|---|---|
| 10 ms frames instead of 20 | 10 wired, 6 on 5G | 25 kbps more per direction |
| Jitter buffer that forgets quickly, no bandwidth estimation (`settings/low-delay.json`) | 7 wired, 6 on 5G, 26 on LTE | More filled-in sound when the network stalls: 0.9% instead of 0.1% |
| Fast accelerate, a shorter packet limit, a lower quantile alone, FEC off, another Opus bitrate | none that stands out from the 2 ms these numbers vary by | |
| Asking for 5 ms frames | none | WebRTC sends 10 ms frames anyway |

- **RED** costs 3 to 4 ms and 37 kbps. At 3% loss it cuts filled-in sound from 3.2% to 0.1%. Use it only when packets get lost.
- **Opus FEC** does little with 10 ms frames: 2.4% filled in instead of 3.2%.
- **Speaker buffer:** 5.3 ms blocks cost 7 ms more than 10 ms blocks. WebRTC works in steps of 10 ms, and 5.3 does not fit.
- **WebRTC's own echo cancelling** adds about 10 ms, noise suppression about 8, everything together about 15. These are
  rough, because the filters bend the sound and the tool then misses 13% of it.

## What needs a WebRTC build of our own

In order of gain. "Measured" means on a copy of the library with the number changed.

| Change | Gain, ms | Evidence |
|---|---|---|
| Jitter buffer: start at 20 ms instead of 80, allow 5 ms of slack instead of 20, move in steps of 5 ms instead of 20 | 14 wired, 18 on 5G | Measured |
| 5 ms frames through the whole chain, speaker tick included | 7.5 | Inferred. Costs about 40 kbps. Speech score 0.984 instead of 0.991 at the same bitrate |
| A jitter buffer rule of our own that holds only what the network needs | up to 7 | Inferred from `floor.md` |
| Opus in restricted low-delay mode | 3.9 | Measured. The speech score does not drop |

With all four, `floor.md` puts wired at 29 ms, Wi-Fi at 35, 5G at 53 and LTE at 71. That is arithmetic, not a measurement.

## Sound quality

The speech score is STOI, from 0 to 1. WebRTC as it comes scores 0.990, the changed library 0.991. Both fill in less than
0.1% of the sound on wired, Wi-Fi, 5G and LTE. STOI tells whether words stay clear, not whether they sound pleasant. No
person has listened to these calls yet.

## How far to trust this

- The tool finds known delays with an error of 0.000 ms (`./run.sh ruler`).
- The parts add up to the measured total within 0.8 ms. Two cases are worse: 2.5 ms with a 5.3 ms speaker buffer, and up
  to 4 ms where packets get lost.
- The whole networks table was measured twice. The means agree within 2.1 ms. Medians can jump by 9 ms, because the jitter
  buffer settles at one of a few levels. Compare means.
- Not checked: phone hardware, real 5G and LTE, iOS and Android builds, calls longer than 26 s, two people talking at once.

## Tables

[networks](networks.md) · [loss](loss.md) · [settings](settings.md) · [source](source.md) · [processing](processing.md) ·
[codec](codec.md) · [floor](floor.md) · [quick](quick.md)
