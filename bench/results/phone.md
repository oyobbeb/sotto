# First call on a phone

2026-12-19. An iPhone 12 on iOS 27.0 with the `sotto` build 0.1.0, in a call with the iOS simulator on a Mac at the same
place. Both sides sent everything through Cloudflare's managed TURN service, over Wi-Fi, with 5 ms packets and Opus at
48 kbps. Two calls, 5 minutes 33 seconds together. The numbers are WebRTC's own statistics on the phone, read every 5 s:
63 readings ([data](phone.json)).

| | On the phone |
|---|---|
| Sound block | 2.5 ms, as asked for, in 62 of 63 readings. The same on the earpiece and on the speaker |
| Delay of the sound hardware, as iOS states it | 1.4 ms at the microphone, 1.5 ms at the earpiece and at the speaker |
| Jitter buffer | 9.3 ms in the middle one of the 53 quiet readings |
| Packets | 65,198 received, none lost |
| Round trip to the other caller | 9 ms |
| Round trip to the relay | 4.2 ms |

- **The jitter buffer jumps to about 100 ms and needs 5 to 10 s to come back.** It did so after four of the six switches
  between earpiece and speaker, once with no switch on the phone, and at the start of the second call, which began on the
  speaker. The two switches without a jump came in the last 7 s of the first call. One of them shows 44% made-up sound and
  a block of 21.3 ms in its reading.
- Made-up sound was 0.6% in the middle reading and above 5% in 12 of 63, most of them next to a jump.
- The person at the Mac heard the phone clearly. No score was taken.
- Not measured: mouth to ear, since nothing here listened to a speaker. Two phones. Mobile networks. Echo with the speaker on.
- The simulator has no voice processing and no real sound blocks, so the Mac's side of the call says nothing about phones.
