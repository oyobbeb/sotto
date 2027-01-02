# When the speaker stops for a moment

2026-12-19. On [the first phone call](phone.md) the jitter buffer jumped to about 100 ms after a switch between earpiece and
speaker and needed 5 to 10 s to come back. Here the same happens on purpose: in a wired call the speaker asks for no sound
for 0.1 to 0.3 s while packets keep coming in. Build 0.1.0 next to 0.1.1, in real calls on one Mac, taking turns
([data](speaker-stops.json)).

| The speaker stops for | Build | Delay before, ms | Delay 2 to 4 s after, ms | Back within 5 ms after |
|---|---|---|---|---|
| 100 ms | 0.1.0 | 28 | 128 | 4.0 s in five of 8 measurements, not before the call ended, 12 s later, in three |
| 100 ms | **0.1.1** | 28 | 28 | **0.02 s**, at most 0.04 |
| 200 ms | 0.1.0 | 28 | 145 | 3.1 s, at most 3.2 |
| 200 ms | **0.1.1** | 28 | 28 | **0.01 s**, at most 0.02 |
| 300 ms | 0.1.0 | 28 | 28 | 2.0 s, at most 2.3 |
| 300 ms | **0.1.1** | 28 | 28 | **0.02 s**, at most 0.04 |

The ruler needs speech to measure, so a pause in it counts as delay. In [the table of events](events.md) the stops come at
another moment of the call, and there the same 0.1.1 shows up to 0.44 s. Offline, the player's own position is at most 4.7 ms
off from the first block after the stop on, in 96 calls.

The other way round, when the line holds the packets for 200 ms and then lets them all go, both builds are back after 0.03 s,
at most 0.28.

**Why it took so long.** The player compares each packet with those of the last 5 s. It counted the time in samples that the
speaker had taken, and that count stood still with the speaker. So after the stop every packet looked early, next to up to
1000 that did not, and the player believed the 1000. It did not shorten the delay at all for 2 to 4 s. Then it skipped the
backlog at once if that was 100 ms or more. Below that it played 1% faster, which takes 10 s for 100 ms. Now the count runs on
while the speaker stands still, and the backlog is dropped when the speaker comes back.

**Is that what the phone did?** It fits. Read every 5 s, as on the phone, build 0.1.0 shows 87 to 135 ms after a stop here. The
phone showed 87 to 120 after its switches. How long iOS really stopped the sound is not measured. The size and the length of
the jumps point to 0.2 to 0.3 s.

**A speaker that starts late** had the same trouble: 0.1 s later than the first packets, and the delay was up for 6.9 s. Now it
is 0.08 s, at most 0.12 (offline). The second call on the phone began with 89 and 70 ms, perhaps for this reason.

## Nothing else changed

The same two builds in normal calls, taking turns. 16 measurements per cell from 8 calls.

| Network | Build | Mean delay, ms | Made-up sound | Listening, speech (worst) | Listening, all | STOI |
|---|---|---|---|---|---|---|
| Wired | 0.1.0 | 27.5 | 0.09% | 4.51 (4.40) | 4.50 | 0.992 |
| Wired | 0.1.1 | 27.5 | 0.08% | 4.51 (4.40) | 4.50 | 0.992 |
| Wi-Fi | 0.1.0 | 37.0 | 1.73% | 4.41 (4.22) | 4.46 | 0.981 |
| Wi-Fi | 0.1.1 | 37.0 | 1.72% | 4.42 (4.21) | 4.47 | 0.980 |
| 5G | 0.1.0 | 51.7 | 0.36% | 4.49 (4.35) | 4.49 | 0.990 |
| 5G | 0.1.1 | 51.7 | 0.37% | 4.48 (4.35) | 4.49 | 0.990 |
| LTE | 0.1.0 | 79.2 | 1.32% | 4.39 (4.04) | 4.46 | 0.985 |
| LTE | 0.1.1 | 79.3 | 1.32% | 4.40 (4.09) | 4.47 | 0.986 |

Offline, where nothing is left to chance, the two players make the same sound to the last bit as long as the speaker does not
stop: 140 runs on 7 networks with 5 sizes of the sound block. For this both counted from the same number. Otherwise 6 of the 140
differ by rounding.

## Where it ends

Tried offline, on a wired line.

- A stop of less than 50 ms is not noticed. The delay goes up by that much and stays up for seconds, as before. The 50 are a
  guess: more than two of the longest blocks the phone has asked for, 21 ms, so that one late block is not taken for a stop.
- If the phone was late by 60 ms or more but its hardware still had sound to play, the rule is wrong. That costs up to
  0.2 s of made-up sound, and the delay is back after 0.5 s at most.
- A speaker that asks for 80 ms of sound at once is fine. At 160 ms each time looks like a stop, and a third of the sound is
  made up.
- After more than 2 s the player starts over, as in a new call. That takes up to 1 s, in both builds.
- A speaker that stays off for minutes cost memory up to build 0.1.1: the player kept every packet that came in, about
  2.6 MB a minute with 5 ms packets, 8.0 MB after 3 min. Since 0.1.2 it keeps the last 2 s, 0.1 MB after the same 3 min.
- No phone has run a build after 0.1.0 yet.
