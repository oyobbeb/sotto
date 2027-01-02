# Connecting through Cloudflare, and what ends a call

2026-12-19. Two callers on one Mac, on one Wi-Fi line, with nothing but relay addresses, as in the iOS kit. The server is
Cloudflare's TURN service, about 6 ms away and back. Build 0.1.1, own player, 5 ms packets. No phone, no mobile network.
[How to run it](../README.md#with-credentials-from-cloudflare).

| Question | Answer | Limited by |
|---|---|---|
| How long from nothing to the first sound? | **132 ms** (111 to 216), and 41 more for the credential | 8 round trips and a fixed pause of 50 ms in WebRTC |
| And in a call that is connected before? | **26 ms** (16 to 36) | Filling a packet, the line, the player |
| When does a credential that runs out end the call? | **75 to 107 s** after it ran out | Cloudflare |
| When does a revoked one? | **51 to 272 s** after it was revoked. Then the same two can connect again at once | Cloudflare |
| What does a new credential cost in the middle of a call? | Nothing one can hear | |
| And when the line is gone at that moment? | **259 ms** without packets (201 to 356) | WebRTC checks its addresses every 480 ms |

## From nothing to the first sound

20 calls ([data](connect.json)). Each step ends when both sides have got that far. *At* is the median, *took* has the range
over the calls in brackets.

| Step | At, ms | Took, ms | Round trips to the relay |
|---|---|---|---|
| Offer and answer, handed over inside one program | 5 | 4.9 (2.3 to 30.8) | 0 |
| First question to the relay | 62 | 56.7 (54.6 to 62.3) | 0 |
| An address at the relay | 77 | 15.0 (9.7 to 59.0) | 2 |
| Found each other (ICE) | 97 | 17.9 (12.5 to 63.9) | 2 |
| Agreed on keys (DTLS) | 119 | 20.8 (13.8 to 39.8) | 3 |
| First packet of sound | 130 | 12.3 (10.5 to 23.0) | 1 |
| First sound from the speaker | **132** | 1.8 (0.8 to 3.8) | 0 |

- **No call was under 100 ms.** Two runs earlier that evening, 20 calls each, had 116 (107 to 173) and 115 (107 to 175). The
  Wi-Fi was calmer then. Signalling between two phones comes on top, it costs nothing here.
- **The credential** took 41 ms on a new connection to Cloudflare's API (33 to 69) and 21 on one that was open (12 to 40), in
  50 calls each. With it in front the first sound comes after 178 ms (147 to 262) or 152 (133 to 238). This is from the Mac.
  Nobody has measured it from a server.
- **50 ms are a pause.** WebRTC looks for direct addresses first and waits that long before it asks the relay, even if only
  relays are allowed. An app cannot turn this off. Gathering addresses before the call avoids it, and so would a patch.
- **The slow calls waited for a second check.** In 5 of 20 one side's first check reached the relay before the relay let it
  through. The next one goes out 48 ms later.
- **Mobile networks take far longer.** With an LTE round trip of 34 ms instead of 6, eight of them make it about 350 ms. That
  is calculated, not measured.

**Does the clock tell the truth?** Every packet was sent 40 and 60 ms later on purpose, four calls each. Eight trips should
add 320 and 480 ms. The median went up by 309 and 480. Step by step it was 1.8 to 1.9, 1.9 to 2.0, 3.0 and 1.0 to 1.1 trips,
where 2, 2, 3 and 1 belong. With 20 ms it was 189 instead of 160, because two of those four calls waited for a second check.
The clock that stops at the first sound finds a tone behind known silence without an error (`./run.sh ruler`).

**One setting helps.** With `shouldPresumeWritableWhenFullyRelayed` the keys do not wait for the checks. That saves two trips:
112 ms (106 to 161) in 10 calls here, and 360 instead of 441 ms on the line that is 40 ms longer. Next to connecting early
it is worth little. `SottoKit` sets it.

## A call that is connected before

The same 20 calls stood still with the microphone off and were switched on after 3.5 s. Sound came out on the other side
after **26 ms** (16 to 36), in 39 measurements. The two earlier runs had 22 and 21.

- Connecting early takes away the credential, offer and answer, the addresses, the checks and the keys.
- What is left is the delay of the call itself. 7.5 ms go into filling and encoding a packet and 5 into the line, the rest is
  the player. On another network it is the number in [the first table](README.md) of results.
- **Waiting costs bytes.** With the microphone off a side still sends 200 packets a second, 7.4 kB instead of 13.0 in a call
  with sound.

**The 40th measurement is a call that went silent one way.** 0.3 s after the start nothing got to side b any more, for 3.7 s,
while side a heard b all the time. Cloudflare counted all bytes of a coming in and as many going out to b. They never got to
the program. WebRTC stayed on this path until its checks had failed for seconds, then it changed to another one and packets
came through.

- It happened in 3 of about 300 calls that evening, once for 5.1 s. 120 calls made to look for it had none.
- The cause is open. It can be this home's router, the Mac, or the last stretch from Cloudflare.
- A call that is connected before could notice while nobody is waiting, as packets come every 5 ms, and start ICE again. That
  is not tried.

## When a credential ends during a call

31 calls, some at the same time ([13 with short](endings.json), [18 with long time limits and with new calls](revokes.json)).

| What happens to the credentials | Calls | Last packet, s after that | Age of the call then, s |
|---|---|---|---|
| They run out after 60 s | 5 | 68, 75, 82, 82, 107 | 128, 134, 141, 142, 167 |
| Both are revoked after 30 s | 3 | 226, 237, 272 | 256, 268, 302 |
| Both are revoked after 120 s | 3 | 132, 144, 158 | 253, 265, 278 |
| One of the two is revoked after 30 s | 2 | 219, 261 | 249, 291 |
| Both are revoked after 400 s | 3 | 51, 148, 149 | 452, 549, 550 |
| Both are revoked after 700 s | 3 | 69, 71, 74 | 769, 772, 775 |
| Nothing | 3 | none, they were hung up after 400, 400 and 1100 s | |

- **Both directions stop together**, within 6 ms, even if only one side's credential has ended. In one call of 24 there were
  6 s between them. Until then the packets come as before.
- **The relay does not say why.** During a call it never refuses anything, it just falls silent. The client notices 5 to 8 s
  after the last packet (`disconnected`) and gives up 15 to 18 s after it (`failed`).
- **The time limit is not in the answer either.** With a credential good for 60 s the relay still grants an address for 600 s.
- **How long a revoke takes is hard to foresee.** It was 132 to 272 s in young calls and 51 to 149 in old ones. Until then the
  relay even renews addresses and permissions of revoked credentials.
- Two shorter runs the same evening agree: 69 to 102 s after running out in 6 calls, 220 to 260 s after a revoke at 30 s in 8.

**Can the same two start a new call after that?**

| Credentials | New calls | Connected | Packets came through for, s |
|---|---|---|---|
| Revoked 5, 5, 60, 300 and 900 s before | 5 | **all** | 148, 122, 146, 133, 131 |
| Revoked, right after the relay had cut a call with them | 11 | **all** | not measured, hung up after 5 s |
| Ran out 15, 15, 300 and 300 s before | 4 | **none** | |
| Ran out, right after the relay had cut a call with them | 2 | **none** | |

- **A revoke does not stop anyone who wants to go on.** The same revoked credentials still got new addresses 17 minutes later,
  and a call with them lasts about two minutes before it is cut again. Later than that was not tried.
- **Running out does.** A short time limit, with new credentials before it ends, is the only real limit found here.

## New credentials in the middle of a call

Both sides get a new credential after 10 s, start ICE again and go on. Five calls each, both directions
([data](restart.json)).

| | Longest time without a packet, ms | Packets lost | Made-up sound, ms in 4 s | Delay before, ms | Delay after, ms |
|---|---|---|---|---|---|
| The old line stays | 16 (11 to 20) | 0 | 43 (15 to 55), 18 before | 18.9 | 19.7 |
| The old line is gone at that moment | **259** (201 to 356) | 0 or 1 | 278 (205 to 360), 28 before | 19.5 | 18.5 |
| The same, with checks every 48 ms | **134** (101 to 211) | 0 or 1 | 185 (125 to 280), 30 before | 18.9 | 19.8 |

- **For a longer call this is free.** The old way carries the sound until the new one is ready. 16 ms without a packet is
  what this Wi-Fi does anyway.
- **The delay comes back.** In 27 of 30 directions it was within 5 ms of before after 0.4 s at most. The other three took 2.4
  to 4.3 s and were off by less than 8 ms.
- **From Wi-Fi to LTE the gap is at least a quarter of a second.** The new addresses are there after 65 ms, 50 of them the
  pause from above. Then nothing happens for 117 to 186 ms: the old way still looks healthy, so WebRTC checks only every
  480 ms. With `iceCheckIntervalStrongConnectivity` at 48 ms that wait is 10 to 34 ms.
- This starts when the app knows that the line is gone. How long a phone takes to notice is not in here, and neither are the
  longer round trips of LTE.

## What Cloudflare counts

Usage per `customIdentifier` can be read from Cloudflare's GraphQL API, dataset `callsTurnUsageAdaptiveGroups`, with
`egressBytes` and `ingressBytes` by the minute.

- **The bytes show up after one to three minutes.** Asked every 15 s during the calls above, the numbers were 107 s behind the
  call, at best 47 and at worst 169. Ask with a changing start time. The same question again gets the old answer.
- **They are right to about 10 s of a call.** A calm call counts 13.6 kB a second to each caller and 13.1 from each. The
  relay seems to report every 10 s, and sometimes a report is missing or counted twice: 7 of 8 calm callers matched their call
  within 0.4 s, one had 10 s too much.
- **A credential that ran out is still counted until the last packet**, in 15 of 16 cases to the second.
  [Cloudflare says](https://developers.cloudflare.com/realtime/turn/faq/) that it stops counting and billing at once. The
  counting did not stop. What is billed, the numbers do not say.
- **A revoked one is counted until shortly before the last packet**, in most cases up to a minute less.
- **Calls that start with a revoked credential are not counted at all.** Five calls of two minutes, and 0 bytes 8 to 24 minutes
  later. Whoever goes on with a revoked credential does not show up in the usage.

## Where it ends

- One Mac, one Wi-Fi, one evening, both callers at the same place.
- The line that went away was cut inside the program. The new addresses came over the same Wi-Fi.
- Cloudflare promises neither the time after which an ended credential stops working nor the time after which its bytes show
  up. Both can change.
