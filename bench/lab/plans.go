package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
)

// One way between data centres in Seoul and Tokyo, in ms. Measured as half of what the round trip to Tokyo took longer than
// the one to Seoul: 15.1 over a phone on LTE, 15.5 over home Wi-Fi.
const toTokyo = 15.3

// All one way, mouth side to ear side. "Guess" means nobody measured it for this bench.
var profiles = []Profile{
	{Name: "ideal", Source: "by definition"},
	{Name: "wired", Base: 17, Legs: 1, Exp: 0.3,
		Source: "the line plus 0.85 ms of wire at each end, which is a guess. Jitter: the fast part of the pings over Wi-Fi"},
	{Name: "wifi", Base: toTokyo, Line: "wifi",
		Source: "measured: 1000 round trips between one home Wi-Fi and Seoul, plus the line"},
	{Name: "5g", Base: toTokyo + 13, Legs: 2, Slot: 5, RetxP: 0.08, Retx: 5,
		Source: "mean of 9.4 ms per phone = half of the 18.5 and 19.2 ms round trips reported for two networks in Korea's 2025 evaluation (second hand). How it spreads is a guess"},
	{Name: "lte", Base: toTokyo, Line: "lte",
		Source: "measured: 2200 round trips between one phone on LTE and Seoul, plus the line"},
	{Name: "lte-busy", Base: toTokyo, Line: "lte-busy",
		Source: "measured on the same phone while something else on it was sending too, plus the line"},
	{Name: "lte-stalls", Base: toTokyo, Line: "lte", Stalls: 0.5, StallLo: 40, StallHi: 150,
		Source: "lte plus a stall of 40 to 150 ms every 2 s on average. The stalls are a guess"},
	{Name: "wifi+lte", Base: toTokyo, Line: "wifi lte",
		Source: "the two measured lines, every packet sent over both, as if one did not know of the other"},
	{Name: "lte+lte", Base: toTokyo, Line: "lte lte",
		Source: "the same with two phone lines on two networks"},
	{Name: "loss1", Base: 17, Legs: 1, Exp: 0.3, Loss: 0.01, Source: "wired plus 1% independent loss"},
	{Name: "loss3", Base: 17, Legs: 1, Exp: 0.3, Loss: 0.03, Source: "wired plus 3% independent loss"},
}

// Opus look-ahead in ms, measured by `lab codec`: in the mode WebRTC uses, and in restricted low delay.
const opusLook, lowLook = 6.4, 2.5

func cfg(name string, ptime int, kv ...string) Config {
	c := Config{Name: name, Ptime: float64(ptime), Look: opusLook, Args: map[string]string{}}
	for _, s := range kv {
		k, v, _ := strings.Cut(s, "=")
		c.Args[k] = v
	}
	return c
}

func neteq(s string) string { return "trials=WebRTC-Audio-NetEqDelayManagerConfig/" + s + "/" }

func cross(cs []Config, names ...string) []job {
	var out []job
	for _, n := range names {
		for _, p := range profiles {
			if p.Name == n {
				for _, c := range cs {
					out = append(out, job{c, p})
				}
			}
		}
	}
	return out
}

const opusDefault = "fmtp=minptime=10;useinbandfec=1"

var (
	stock = cfg("as it comes, 20 ms packets", 20)
	ten   = cfg("as it comes, 10 ms packets", 10)
	// The best an app can do from outside.
	tuned = cfg("best from outside", 10, opusDefault, "tcc=0", neteq("quantile:0.80,forget_factor:0.95,resample_interval_ms:100,use_reorder_optimizer:false"))
	known = with(tuned, "lower buffer and look-ahead", "known", 10)
	// Our own jitter buffer alone, and with shorter packets and blocks. settings/low-delay.json has the numbers of the second.
	ours10 = with(tuned, "own player", "player", 10)
	ours   = with(lowDelay(), "own player, 5 ms packets", "sotto", 5)
	ours2  = with(ours, "own player, 2.5 ms packets", "sotto", 2.5, "fmtp=minptime=3;maxaveragebitrate=64000")
)

// with is a copy of c with another library, packet length and bench options.
func with(c Config, name, build string, ptime float64, kv ...string) Config {
	c.Name, c.Build, c.Ptime, c.Args = name, build, ptime, maps.Clone(c.Args)
	if build != "" {
		c.Look = lowLook
	}
	maps.Copy(c.Args, cfg("", 0, kv...).Args)
	return c
}

// lowDelay reads the settings that are meant to ship, so that what is measured here is what an app would use.
func lowDelay() Config {
	var f struct {
		Packet float64 `json:"packet_ms"`
		Fmtp   string  `json:"opus_fmtp"`
		Bwe    bool    `json:"bandwidth_estimation"`
		Block  int     `json:"speaker_block_samples"`
	}
	const name = "../settings/low-delay.json"
	b, err := os.ReadFile(name)
	if err != nil { // go test runs one folder down
		b, err = os.ReadFile("../" + name)
	}
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	if err != nil {
		panic(err)
	}
	c := cfg("", 0, "fmtp="+f.Fmtp, fmt.Sprint("io=", f.Block))
	c.Ptime = f.Packet
	if !f.Bwe {
		c.Args["tcc"] = "0"
	}
	return c
}

func quick() error {
	_, err := sweep("quick", cross([]Config{stock, ours}, "ideal", "wired", "5g"), 1, 20, 6)
	return err
}

// settings tries one change at a time on top of 10 ms packets, all of them reachable from an app.
func settings() error {
	_, err := sweep("settings", cross([]Config{
		stock,
		ten,
		cfg("ask for 5 ms", 5, "fmtp=minptime=5;useinbandfec=1"),
		cfg("no bandwidth estimate", 10, "tcc=0"),
		cfg("fast accelerate", 10, "fastaccel=1"),
		cfg("max 1 packet", 10, "maxpackets=1"),
		cfg("quantile 0.80", 10, neteq("quantile:0.80")),
		cfg("quantile 0.50", 10, neteq("quantile:0.50")),
		cfg("quantile 0.50, no reorder wait", 10, neteq("quantile:0.50,use_reorder_optimizer:false")),
		tuned,
		cfg("no FEC", 10, "fmtp=minptime=10;useinbandfec=0"),
		cfg("Opus 24 kbps", 10, opusDefault+";maxaveragebitrate=24000"),
		cfg("Opus 64 kbps", 10, opusDefault+";maxaveragebitrate=64000"),
		cfg("phone buffer 5.3 ms", 10, "io=256"),
		cfg("phone buffer 2.7 ms", 10, "io=128"),
		cfg("speaker clock +100 ppm", 10, "play_ppm=100"),
		cfg("speaker clock -100 ppm", 10, "play_ppm=-100"),
	}, "wired", "5g"), 4, 26, 10)
	return err
}

// player shows what the numbers inside our own player and the sound block of the phone do. Offline, see sim.go.
func player() error {
	var late, block, rateOf []Config
	for _, ms := range []int{50, 120, 200, 350, 500, 1000, 5000} {
		late = append(late, with(ours, fmt.Sprintf("all in time is worth %d ms", ms), "sotto", 5, fmt.Sprintf("trials=Sotto-Player/late_cost:%d/", ms)))
	}
	for _, n := range []int{120, 128, 240, 256, 480, 512} {
		for _, p := range []Config{ours, ours2} {
			block = append(block, with(p, fmt.Sprintf("%g ms packets, %d samples to the speaker", p.Ptime, n), "sotto", p.Ptime, fmt.Sprint("io=", n)))
		}
	}
	for _, k := range []int{32, 48, 64, 96} {
		for _, p := range []Config{ours, ours2} {
			rateOf = append(rateOf, with(p, fmt.Sprintf("%g ms packets, Opus %d kbps", p.Ptime, k), "sotto", p.Ptime, fmt.Sprintf("fmtp=minptime=3;maxaveragebitrate=%d", k*1000)))
		}
	}
	for _, s := range []struct {
		name string
		jobs []job
	}{
		{"player-late", cross(late, "wired", "wifi", "5g", "lte", "lte-stalls", "loss3")},
		{"player-block", cross(block, "wired", "5g")},
		{"player-bitrate", cross(rateOf, "wired")},
		{"player-ways", cross([]Config{ours}, "wifi", "lte", "wifi+lte", "lte+lte")},
	} {
		if _, err := simulated(s.name, s.jobs, 10, 26); err != nil {
			return err
		}
	}
	return nil
}

// turn makes calls over the real line this Mac is on, through the TURN server that the environment names. Next to each runs
// the same call over an emulated line, to see whether the emulator can be believed.
func turn() error {
	for _, name := range []string{"SOTTO_TURN_URLS", "SOTTO_TURN_USERNAME", "SOTTO_TURN_CREDENTIAL"} {
		if os.Getenv(name) == "" {
			return fmt.Errorf("%s is not set, see bench/README.md", name)
		}
	}
	real := Profile{Name: "turn", Turn: true, Source: "this Mac's own line"}
	same := Profile{Name: "turn-emulated", Base: 4.1, Legs: 1, Exp: 0.63,
		Source: "measured with bare packets over two allocations of one TURN server: half within 4.1 to 5.0 ms, 99 of 100 within 6.8 to 7.2"}
	// Two at a time in this order: one real call and one emulated, so that real calls do not share the line.
	_, err := sweep("turn", []job{{ours, real}, {ours, same}, {stock, real}, {stock, same}}, 8, 26, 2)
	return err
}

// networks takes the settings that matter over every network.
func networks() error {
	_, err := sweep("networks", cross([]Config{stock, tuned, known, ours10, ours, ours2},
		"wired", "wifi", "5g", "lte", "lte-stalls", "lte-busy"), 8, 26, 10)
	return err
}

// loss tries what protects against lost packets, and at what price.
func loss() error {
	_, err := sweep("loss", cross([]Config{
		stock, ten, cfg("10 ms, no FEC", 10, "fmtp=minptime=10;useinbandfec=0"), cfg("10 ms, every packet twice (RED)", 10, "red=1"), known, ours10, ours,
	}, "loss1", "loss3"), 6, 26, 10)
	return err
}

// events breaks a quiet line once per call and shows what that costs: made-up sound, and how long the delay stays up.
func events() error {
	var jobs []job
	for _, p := range []Profile{
		{Name: "one stall of 100 ms", Stall: 100}, {Name: "one stall of 600 ms", Stall: 600}, {Name: "one stall of 1300 ms", Stall: 1300},
		{Name: "30 ms longer for good", Longer: 30}, {Name: "100 ms longer for good", Longer: 100},
		{Name: "the speaker stops for 100 ms", Stop: 100}, {Name: "the speaker stops for 200 ms", Stop: 200}, {Name: "the speaker stops for 300 ms", Stop: 300},
	} {
		p.Base, p.Legs, p.Exp, p.At = 17, 1, 0.3, 14000
		for _, c := range []Config{stock, tuned, known, ours10, ours} {
			jobs = append(jobs, job{c, p})
		}
	}
	rows, err := sweep("events", jobs, 4, 26, 10)
	if err != nil {
		return err
	}
	text := "| event | setting | made-up sound, s | delay before, ms | 2 to 4 s after it | within 5 ms of before again, s after it |\n|---|---|---|---|---|---|\n"
	for _, r := range rows {
		back := "not in every call"
		if slices.Min(r.Back) >= 0 {
			back = fmt.Sprintf("%.2f (at most %.2f)", quantile(r.Back, .5), slices.Max(r.Back))
		}
		text += fmt.Sprintf("| %s | %s | %.2f | %.0f | %.0f | %s |\n", r.Profile, r.Config, r.Lost, r.Before, r.After, back)
	}
	fmt.Print("\n", text)
	return os.WriteFile("results/events.md", []byte(text), 0o644)
}

// processing prices WebRTC's own echo cancelling and noise suppression. Only A speaks, so nothing is there to cancel.
func processing() error {
	var cs []Config
	for _, v := range []string{"", "hpf", "ns", "aec", "agc", "aec,ns,agc,hpf"} {
		cs = append(cs, cfg("software: "+v, 10, "apm="+v, "mute_b=1"))
	}
	_, err := sweep("processing", cross(cs, "ideal"), 4, 22, 10)
	return err
}
