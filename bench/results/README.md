# Results

Measured on 2026-12-19 with WebRTC M150, built from source, on one Mac over emulated networks. Delay is from one caller's
microphone to the other's speaker, without the sound hardware of the phones. That part is not measured here.

## How close is 50 ms?

Mean delay in ms, 16 measurements per cell. In brackets, the range over single calls.

| Network, both callers | WebRTC as it comes | Best settings from outside | Changed values | Own player | Own player, 5 ms packets | Left of 50 ms for the phones |
|---|---|---|---|---|---|---|
| Wired, 17 ms one way | 77 (69 to 87) | 54 (48 to 68) | 41 (34 to 50) | 36 (32 to 40) | **27** (27 to 29) | 23 |
| Wi-Fi, measured line | 112 (106 to 117) | 81 (76 to 86) | 67 (60 to 71) | 44 (40 to 46) | **37** (36 to 39) | 13 |
| 5G, partly guessed | 99 (91 to 106) | 81 (68 to 90) | 66 (62 to 71) | 59 (54 to 63) | **52** (51 to 54) | none, 2 over |
| LTE, measured line | 173 (154 to 185) | 141 (125 to 148) | 123 (117 to 128) | 86 (82 to 91) | **79** (78 to 81) | none, 29 over |
| LTE with stalls | 186 (168 to 209) | 153 (147 to 165) | 138 (128 to 152) | 87 (84 to 92) | **81** (79 to 83) | none, 31 over |
| LTE while the phone also uploads | 423 (407 to 443) | 314 (299 to 339) | 307 (291 to 337) | 87 (83 to 91) | 81 (80 to 83), but the sound suffers | none, 31 over |
| Wired, 1% of packets lost | 78 (60 to 90) | not run | 46 (37 to 52) | 36 (31 to 40) | **28** (27 to 29) | 22 |
| Wired, 3% of packets lost | 85 (77 to 96) | not run | 47 (41 to 53) | 36 (31 to 41) | **28** (26 to 29) | 22 |

- *Changed values* is WebRTC with a lower buffer and Opus in low-delay mode. *Own player* also replaces the jitter buffer.
  Each step contains the ones before it. [webrtc/README.md](../../webrtc/README.md) says what each one does.
- The last step turns off WebRTC's own echo cancelling. Read [what that means](../../webrtc/README.md) before using it.
- 2.5 ms packets save 2 to 3 ms more, for 253 kbps instead of 142 and 400 packets a second.

## Why LTE does not reach 50 ms

Mean ms with the own player and 5 ms packets.

| | Filling a packet | Opus look-ahead | Network | Waiting for late packets and the speaker | Total |
|---|---|---|---|---|---|
| Wired | 5.0 | 2.5 | 17.3 | 2.6 | 27.5 |
| Wi-Fi | 5.0 | 2.5 | 21.3 | 7.8 | 37.3 |
| 5G | 5.0 | 2.5 | 34.2 | 9.9 | 51.8 |
| LTE | 5.0 | 2.5 | 51.0 | 20.7 | 79.3 |

- On LTE the network alone takes 51 ms on average, and 15 of them are the line between the cities. Nothing done on the
  phone can win that back. Even with the rest at zero, LTE to LTE is above 50.
- The wait of 21 ms is there because LTE holds packets and lets them go together. On the measured line half the round
  trips took 34 ms, 95 of 100 at most 46, 99 of 100 at most 59.
- Another network helps. One caller on Wi-Fi and one on LTE should land near 58 ms, halfway between the two rows. That is
  inferred, not run. Both callers sending over two LTE networks at once get 69 ms offline, if the two do not disturb each
  other ([table](player-ways.md)).
- 5G ends at 52 with 5 ms packets and 49 with 2.5. That leaves nothing for the phones. The 5G line is partly a guess
  (`bench/lab/plans.go` says which part), so a real one has to be measured first: `bench/run.sh line`.

## How it sounds

Listening is ViSQOL in speech mode, from 1 to 5. Opus alone gets 4.4 to 4.5. Guessed is the share of sound that was made
up because the real one was late.

| Network | As it comes: guessed, listening | Changed values | Own player | Own player, 5 ms packets |
|---|---|---|---|---|
| Wired | 0.00%, 4.17 | 0.00%, 4.47 | 0.07%, 4.47 | 0.08%, 4.52 |
| Wi-Fi | 0.18%, 4.12 | 0.61%, 4.28 | 1.42%, 4.37 | 1.72%, 4.41 |
| 5G | 0.00%, 4.16 | 0.05%, 4.44 | 0.26%, 4.46 | 0.36%, 4.50 |
| LTE | 0.21%, 4.13 | 0.61%, 4.29 | 1.40%, 4.34 | 1.33%, 4.40 |
| LTE with stalls | 0.09%, 4.16 | 0.81%, 4.20 | 2.70%, 4.30 | 2.84%, 4.31 |
| LTE while the phone also uploads | 0.14%, 4.16 | 3.74%, 3.76 | 9.97%, 3.44 | 10.15%, 3.47 |

- **The own player guesses more sound on every network.** That is how it gets its delay. The listening score is still as
  good or better, except while the phone uploads: there a tenth of the sound is missing and one hears it. An app should not
  upload during a call.
- WebRTC stretches sound as often as it guesses it. The player hardly does: 0.1% at most.
- STOI falls a little where more is guessed: 0.985 instead of 0.988 on LTE, 0.983 instead of 0.989 on Wi-Fi.
- ViSQOL's second score looks at the whole band, music included. With Opus in low-delay mode at 32 kbps it falls from 4.5
  to 4.2, while the speech score rises. With 48 kbps and 5 ms packets it is back at 4.5.
- The last column also has 48 instead of 32 kbps. Compare the two before it to see the player alone.
- No person has listened to these calls yet.

`late_cost` in `webrtc/player/player.h` sets the trade ([table](player-late.md)). It is 500. Below 350 the player guesses
far more to save a few ms. Above 1000 the delay on Wi-Fi and LTE runs away. Only on LTE with stalls does a long wait sound
better: 4.39 instead of 4.19, at 154 ms instead of 81.

## When the line breaks

One event in a quiet wired call ([table](events.md)). Delay is 2 to 4 s after it.

| Event | As it comes: silence, delay after | Changed values | Own player, 5 ms packets |
|---|---|---|---|
| Nothing | 77 ms | 41 ms | 28 ms |
| Stall of 0.1 s | 0.08 s, 166 ms | 0.10 s, 51 ms | 0.11 s, 28 ms |
| Stall of 0.6 s | 0.61 s, 664 ms | 0.63 s, 231 ms | 0.64 s, 28 ms |
| Stall of 1.3 s | 1.34 s, 450 ms | 1.37 s, 725 ms | 1.38 s, 28 ms |
| Way 30 ms longer for good | 0.02 s, 125 ms | 0.03 s, 92 ms | 0.15 s, 58 ms |
| Way 100 ms longer for good | 0.08 s, 264 ms | 0.11 s, 230 ms | 0.22 s, 128 ms |
| The speaker stops for 0.1 s | none, 83 ms | none, 52 ms | none, 28 ms |
| The speaker stops for 0.2 s | none, 141 ms | none, 57 ms | 0.01 s, 28 ms |
| The speaker stops for 0.3 s | none, 160 ms | none, 78 ms | none, 28 ms |

"Silence" is made-up sound, which fades out after a moment. The price for being back at once: WebRTC plays the words of a
stall late, the player drops them.

A phone's speaker stops when the sound moves from the earpiece to the loudspeaker. Up to build 0.1.0 the player needed 2 s to
more than 12 to recover from that, since 0.1.1 it goes on where it was ([before and after](speaker-stops.md)).

## Over a real relay

Calls through Cloudflare's managed TURN service, in place of the emulated network. Measured from one Mac on one Wi-Fi line
with both callers at the same place, so no distance between two people is in these numbers. 16 measurements per cell from 8
calls, the range over single calls in brackets ([table](turn.md),
[how to run it](../README.md#through-a-real-turn-server)).

| | Delay, ms | Network alone | Waiting for late packets and the speaker | Made-up sound | Packets lost | Listening |
|---|---|---|---|---|---|---|
| Own player, 5 ms packets, real relay | **21** (15 to 28) | 5.2 | 7.8 | 1.02% | 0 of 62,080 | 4.46 |
| The same on an emulated line | **17** (16 to 18) | 4.7 | 4.1 | 0.16% | none | 4.51 |
| WebRTC as it comes, real relay | 63 (54 to 69) | 4.8 | 31.0 | 0.00% | 0 of 15,664 | 4.17 |
| The same on an emulated line | 65 (53 to 72) | 4.8 | 33.1 | 0.00% | none | 4.17 |

- **Slow packets on the Wi-Fi limit the number.** The one call without any took 15 ms. In four more calls the Mac also pinged
  its own router. Next to 76 to 87% of the packets that took over 10 ms, a ping to the router was slow too (over 5 ms).
  Next to the quick packets it was 1 to 2%.
- The emulated line is 4 ms faster because it is smoother than the real one was. It has the times of bare packets sent
  earlier that day, 99 of 100 within 7 ms. During the calls that was 14 ms on average, and 5 to 24 in single ones. Given the
  exact packet times of the real calls, the emulator gets 20.8 ms, at most 1.1 ms off in any of the 16 measurements.
- No packet overtook another. The four calls with the pings had a mean of 20.8 ms as well.
- Not measured: phones, mobile networks, two callers at different places, another hour.

**Connecting and ending** ([table](relay-facts.md)). From nothing to the first sound takes 132 ms (111 to 216) on this line,
and 41 more to get a credential. In a call that is connected before it takes 26. A credential that runs out ends the call 68
to 107 s later, and nobody gets in with it again. A revoked one ends it after 51 to 272 s, but the same two can connect again
at once. New credentials in the middle of a call cannot be heard, unless the old line is gone: then 259 ms are missing (201
to 356).

## What each step buys

Mean ms saved by each step, on top of the one before.

| Step | Wired | Wi-Fi | 5G | LTE | LTE with stalls | Price |
|---|---|---|---|---|---|---|
| Best settings from outside: 10 ms packets, a buffer that forgets quickly, no bandwidth estimation | 23 | 31 | 18 | 31 | 34 | 19 kbps more. More guessed sound on Wi-Fi and LTE |
| Changed values: lower buffer, Opus in low-delay mode | 12 | 14 | 15 | 19 | 14 | The whole-band score falls, see above |
| Own player | 6 | 23 | 8 | 36 | 51 | More guessed sound, see above |
| 5 ms packets, blocks of 2.5 ms | 8 | 7 | 7 | 7 | 7 | 63 kbps more. WebRTC's echo cancelling is off |

Smaller findings:

- **From outside WebRTC** ([table](settings.md)) only packet length and the buffer settings help. Fast accelerate, a
  shorter packet limit, a lower quantile alone, no FEC and another Opus bitrate all stay within the 3 ms these numbers vary
  by. Asking for 5 ms packets does nothing, WebRTC sends 10 ms anyway.
- **The phone's sound block** ([table](player-block.md)) matters more than packets do. Wired, with 5 ms packets: 27 ms with
  blocks of 2.5 ms, 29 with 5, 34 with 5.3, 36 with 10, 42 with 10.7. Sizes that fit into 2.5 ms steps are better than
  smaller ones that do not.
- **Bitrate** ([table](player-bitrate.md)): 5 ms packets need 48 kbps of Opus to sound like 10 ms packets at 32. 2.5 ms
  packets need 64.
- **Every packet twice (RED)** with WebRTC's own buffer cuts guessed sound at 3% loss from 2.3% to 0.1%, for 43 kbps and
  about 3 to 5 ms ([table](loss.md)). The own player cannot use it yet. At 3% loss it guesses 3.2%, as much as was lost.

## How far to trust this

- The tool finds known delays with an error of 0.000 ms (`bench/run.sh ruler`).
- The parts add up to the measured total within 0.7 ms. Two cases are worse: up to 4 ms where packets get lost, and 14 ms
  with the own player while the phone uploads, because the parts then count sound that was never played.
- *As it comes* was measured twice and *changed values* three times. The means agree within 1.7 ms.
- The own player was also run offline. That agrees with the calls within 0.5 ms on all five networks.
- Wi-Fi and LTE replay one phone and one home at one moment, 10 to 23 s long, as round trips. Another place or hour will
  differ. 5G and the stalls are partly guesses.
- Not checked: phone hardware, iOS and Android builds, real 5G, calls longer than 26 s with real WebRTC (the player alone
  ran 10 minutes offline), two people talking at once.

## Tables

[networks](networks.md) · [loss](loss.md) · [events](events.md) · [settings](settings.md) · [processing](processing.md) ·
[codec](codec.md) · [floor](floor.md) · [quick](quick.md) · [relay](turn.md),
[connecting through it](relay-facts.md) · player: [speaker stops](speaker-stops.md),
[late cost](player-late.md), [speaker block](player-block.md), [bitrate](player-bitrate.md), [two lines at once](player-ways.md)
