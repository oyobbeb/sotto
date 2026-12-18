package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"strings"
)

// All one way, mouth side to ear side. "Guess" means nobody measured it for this bench.
var profiles = []Profile{
	{Name: "ideal", Source: "by definition"},
	{Name: "wired", Base: 17, Legs: 1, Exp: 0.3,
		Source: "17 ms is assumed for a good wired path. Over one Wi-Fi line in Korea, half the round trip to a Tokyo data centre was 15.6 ms and later 19.2 ms. Jitter: from the same pings"},
	{Name: "wifi", Base: 19, Legs: 2, Exp: 0.4, RetxP: 0.006, Retx: 6,
		Source: "jitter fitted to 548 pings over one Wi-Fi line (p95 +1.6, p99 +5.4, max +9.7 ms). 1 ms per Wi-Fi hop is a guess"},
	{Name: "5g", Base: 29, Legs: 2, Slot: 5, RetxP: 0.08, Retx: 5,
		Source: "mean of 9 ms per phone = half of the 18.5 and 19.2 ms round trips reported for SKT and KT in Korea's 2025 evaluation (second hand). How it spreads is a guess"},
	{Name: "lte", Base: 35, Legs: 2, Slot: 10, RetxP: 0.10, Retx: 8,
		Source: "8 ms per radio retransmission and 10% of them come from the LTE design. The 15 ms per phone and the 10 ms wait for a slot are guesses"},
	{Name: "lte-burst", Base: 35, Legs: 2, Slot: 10, RetxP: 0.10, Retx: 8, Stalls: 0.5, StallLo: 40, StallHi: 150,
		Source: "lte plus a stall of 40 to 150 ms every 2 s on average. A guess"},
	{Name: "loss1", Base: 17, Legs: 1, Exp: 0.3, Loss: 0.01, Source: "wired plus 1% independent loss"},
	{Name: "loss3", Base: 17, Legs: 1, Exp: 0.3, Loss: 0.03, Source: "wired plus 3% independent loss"},
}

// Opus look-ahead in ms, measured by `lab codec`: in the mode WebRTC uses, and in restricted low delay.
const opusLook, lowLook = 6.4, 2.5

func cfg(name string, ptime int, kv ...string) Config {
	c := Config{Name: name, Ptime: ptime, Look: opusLook, Args: map[string]string{}}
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

var stock = cfg("stock 20 ms", 20)

func quick() error {
	_, err := sweep("quick", cross([]Config{stock, cfg("10 ms", 10)}, "ideal", "wired", "5g"), 1, 20, 6)
	return err
}

// settings tries one change at a time on top of 10 ms frames.
func settings() error {
	_, err := sweep("settings", cross([]Config{
		stock,
		cfg("10 ms", 10),
		cfg("ask for 5 ms", 5, "fmtp=minptime=5;useinbandfec=1"),
		cfg("10 ms, no bandwidth estimate", 10, "tcc=0"),
		cfg("fast accelerate", 10, "fastaccel=1"),
		cfg("max 1 packet", 10, "maxpackets=1"),
		cfg("quantile 0.80", 10, neteq("quantile:0.80")),
		cfg("quantile 0.50", 10, neteq("quantile:0.50")),
		cfg("quantile 0.50, no reorder wait", 10, neteq("quantile:0.50,use_reorder_optimizer:false")),
		lowDelay(false),
		cfg("no FEC", 10, "fmtp=minptime=10;useinbandfec=0"),
		cfg("RED", 10, "red=1"),
		cfg("Opus 24 kbps", 10, opusDefault+";maxaveragebitrate=24000"),
		cfg("Opus 64 kbps", 10, opusDefault+";maxaveragebitrate=64000"),
		cfg("phone buffer 5.3 ms", 10, "io=256"),
		cfg("phone buffer 2.7 ms", 10, "io=128"),
		cfg("speaker clock +100 ppm", 10, "play_ppm=100"),
		cfg("speaker clock -100 ppm", 10, "play_ppm=-100"),
	}, "wired", "5g"), 4, 26, 10)
	return err
}

// source tries what only a changed library can do, see patch.go.
func source() error {
	_, err := sweep("source", cross([]Config{
		cfg("10 ms", 10),
		built("Opus low delay", "low"),
		built("5 ms steps", "step5"),
		built("slack 5", "slack5"),
		built("start at 20", "start20"),
		built("5 ms steps, slack 5", "step5,slack5"),
		built("5 ms steps, slack 5, start at 20", "step5,slack5,start20"),
		lowDelay(true),
	}, "wired", "5g"), 8, 26, 10)
	return err
}

func built(name, build string, kv ...string) Config {
	c := cfg(name, 10, kv...)
	c.Build = build
	if strings.Contains(build, "low") {
		c.Look = lowLook
	}
	return c
}

// lowDelay reads the settings that are meant to ship, so that what is measured here is what an app would use.
// Without the changes inside WebRTC it is the best an app can do with a stock library.
func lowDelay(changed bool) Config {
	var f struct {
		Frame   int      `json:"frame_ms"`
		Fmtp    string   `json:"opus_fmtp"`
		Bwe     bool     `json:"bandwidth_estimation"`
		Trials  string   `json:"field_trials"`
		Changes []string `json:"webrtc_changes"`
	}
	b, err := os.ReadFile("settings/low-delay.json")
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	if err != nil {
		panic(err)
	}
	kv := []string{"fmtp=" + f.Fmtp, "trials=" + f.Trials}
	if !f.Bwe {
		kv = append(kv, "tcc=0")
	}
	name, build := "best without a source build", ""
	if changed {
		name, build = "best with changed numbers", strings.Join(f.Changes, ",")
	}
	c := built(name, build, kv...)
	c.Ptime = f.Frame
	return c
}

func withRed(c Config) Config {
	c.Name = fmt.Sprint(c.Name, ", RED")
	c.Args = maps.Clone(c.Args)
	c.Args["red"] = "1"
	return c
}

// networks takes the settings that matter over every network.
func networks() error {
	_, err := sweep("networks", cross([]Config{stock, cfg("10 ms", 10), lowDelay(false), lowDelay(true)},
		"ideal", "wired", "wifi", "5g", "lte", "lte-burst"), 8, 26, 10)
	return err
}

// loss tries what protects against lost packets, and at what price.
func loss() error {
	_, err := sweep("loss", cross([]Config{
		stock, cfg("10 ms", 10), cfg("10 ms, no FEC", 10, "fmtp=minptime=10;useinbandfec=0"), withRed(cfg("10 ms", 10)),
		lowDelay(false), lowDelay(true), withRed(lowDelay(true)),
	}, "loss1", "loss3"), 8, 26, 10)
	return err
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
