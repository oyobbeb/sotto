# Bench

Measures how long speech takes from one caller's microphone to the other caller's speaker inside WebRTC, on one Mac,
over an emulated network or through a real TURN server. Run it from this folder. Each run writes its tables to
[`results`](results).

```
./run.sh ruler       # 15 s. Proves the measuring tool on delays known beforehand. Fails above 0.1 ms error
./run.sh quick       # 35 s. Before and after on three networks
./run.sh codec       # 25 s. Opus alone: look-ahead and quality, also in modes WebRTC does not offer
./run.sh floor       # 1 s. Arithmetic, no calls: the least delay each network allows
./run.sh processing  # 1 min. What WebRTC's own echo cancelling and noise suppression cost
./run.sh player      # 2 min. The numbers inside our own player, and the sound block of the phone. Offline, no calls
./run.sh events      # 8 min. A stall, a way that gets longer, or a speaker that stops: how much sound is lost, how long the delay stays up
./run.sh settings    # 9 min. One setting at a time, all reachable from an app
./run.sh loss        # 7 min. What protects against lost packets, and at what price
./run.sh networks    # 15 min. Each step from WebRTC as it comes to the end, on every network
./run.sh full        # all of the above, about 40 min
./run.sh turn        # 8 min. Calls over this Mac's own line through a real TURN server, see below
./run.sh connect     # 3 min. From nothing to the first sound through Cloudflare's TURN service, step by step
./run.sh restart     # 4 min. New credentials in the middle of a call: how long the sound is gone
./run.sh endings     # 8 min. What becomes of a call whose credentials run out or are revoked
./run.sh revokes     # 23 min. The same in calls that are old already, and whether a new call gets through after it
./run.sh line <server near Seoul> <server near Tokyo>   # 25 s. Measures a real line, see line.py
```

A sweep takes about one core.

`DBG=1` prints why a call was repeated. `KEEP=1` keeps the recorded sound in `out/`.

## Through a real TURN server

Set three variables, then run `./run.sh turn`. Any TURN server will do.

- `SOTTO_TURN_URLS`: its addresses with commas between them, such as `turn:<server>:3478?transport=udp`. Only UDP is used
- `SOTTO_TURN_USERNAME`
- `SOTTO_TURN_CREDENTIAL`

Both callers are on this Mac, and all sound between them goes through the server. Next to each real call runs the same call
over an emulated line, whose numbers are in `turn` in `lab/plans.go`. Change them when you measure another server. Real
calls run one at a time. Each run writes over `results/turn.md` and `results/turn.json`.

## With credentials from Cloudflare

`connect`, `restart`, `endings` and `revokes` ask [Cloudflare's TURN service](https://developers.cloudflare.com/realtime/turn/)
for new credentials for every call, two each time, as two phones would have. Set the id of a TURN key and its API token:

- `SOTTO_TURN_KEY_ID`
- `SOTTO_TURN_KEY_TOKEN`

Each writes its own file, such as `results/connect.json`. These hold the names the bench gives its credentials, such as
`bench-connect-01a`, and neither user names nor passwords. `DBG=1` prints what each call waited for, message by message.

## Files

| file | what it does |
|---|---|
| `main.m` | Two WebRTC peers in one process, each with a fake sound card. No real microphone or speaker is opened |
| `shim.c` | Sits between WebRTC and macOS, so that other work on the Mac does not count as delay. Writes down when each packet to and from a TURN server passed. Can make the line longer, or cut it |
| `lab/link.go` | Delay, jitter and loss from a seed, hooked into the relay. Same seed, same network |
| `relay/` | Passes sound between two callers. Neither one sees the other's address |
| `lab/call.go` | Runs one call and splits its delay into parts |
| `lab/audio.go` | Finds the delay by matching what was heard with what was said. Also STOI, written from the 2011 paper |
| `lab/sweep.go`, `lab/plans.go` | Networks, settings, tables |
| `lab/connect.go`, `lab/restart.go`, `lab/endings.go` | The four commands with credentials from Cloudflare |
| `lab/cloudflare.go` | Gets a credential and revokes it |
| `lab/sim.go` | The same as a call, but offline: real Opus and the real player on a clock that does not wait. Agrees with calls within 1 ms |
| `lab/score.go` | Listening quality from ViSQOL, optional |
| `lab/player_test.go` | Breaks the line in ways the player has to survive: stalls, longer and shorter ways, a speaker that stops, two clocks |
| `lab/lines/` | Real lines, as measured: how long each packet took |
| `line.py` | Measures such a line, for example that of a phone with its hotspot on |
| `lab/codec.go` | Opus on its own |
| `lab/floor.go` | The least delay each network allows |

## What it needs

- The libraries in `vendor/` in the top folder, which [`webrtc/build.sh`](../webrtc) makes. `vendor/` is not in git and must
  stay out.
- Go, Homebrew's `opus` for `lab/codec.go`, and `ffmpeg` for `signal/make.sh`, which makes the test speech on first use.
  The speech is not in git: Apple licenses what its voices say for personal use only.

- For the two listening columns: [ViSQOL](https://github.com/google/visqol), the Python version in its `jax` folder. Set
  `VISQOL` to the path of its `visqol-jax` command. Without it the columns say "not asked". It makes a sweep about twice as
  long, because it runs after the calls.

## How the sound is judged

- *Listening* is a score from 1 to 5 that ViSQOL predicts, 1 for bad and 5 for excellent. The first column looks at speech
  up to 8 kHz, the second at the whole band. Two pieces of 9 s from each direction of each call, from the same places in
  the speech for every setting. Identical files get 4.6 to 4.7, Opus alone 4.4 to 4.5.
- *STOI* says whether words stay clear, from 0 to 1. It hardly moves for damage that one can hear.
- *Concealed* is the share of sound that was made up because the real one was not there in time.

## How the time is taken

- The fake microphone speaks on a fixed grid and the fake speaker plays on another. Both grids use the one hardware clock
  that the relay also uses. Their step is the sound block of the phone: 10 ms, or 2.5 ms with the settings that ship.
- Sample `n` counts as spoken when a real microphone would have picked it up, so the time it takes to fill a block is
  part of the delay. Sample `k` counts as heard when its block starts to play.
- The delay of each 40 ms window of speech is the shift at which heard and said match best.
- Two phones' clocks sit anywhere against each other, which moves the delay by up to 10 ms. The runs spread evenly over
  those positions.
- Nothing from the first 6 s counts, apart from the `first 3 s` column. The jitter buffer is still settling then.
- On an emulated network packets travel over Unix sockets, which WebRTC takes for UDP. On UDP loopback macOS held single
  packets for up to 27 ms while other programs ran. On Unix sockets the worst was 0.03 ms.
- A call is thrown away and repeated when an audio tick or the relay ran more than 3 ms late, or a packet left more than
  one frame plus 5 ms late. With a real TURN server also when a packet lay in this Mac for more than 3 ms after it came in.
  The table shows how often (`redone`).
- The same seed gives the same network, not the same delay. WebRTC's jitter buffer settles in a different place each
  time, often 15 ms apart. `single runs` shows the range. Compare the `mean` column, which repeats within about 2 ms.
- Networks with a measured line replay what real packets took, one after the other, each call from another place in the
  list. A packet never overtakes another. The list has one value for each 10 ms, so packets in the same 10 ms share it.
- `buffer` in the tables is what WebRTC's older statistics say the jitter buffer holds, asked every 97 ms. Our own player
  says exactly how long packets waited.
  `not explained` is the measured total minus all the parts, so it is the error of the split.
- The sound hardware of a phone is not in any number here.
