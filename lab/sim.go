package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// simBin is built by webrtc/build.sh, next to the library.
const simBin = "bin/sim"

// simulate is one direction of a call without real time: the real Opus and the real player, but no other part of WebRTC.
// It answers in a second what a bench call answers in half a minute. What ships is always confirmed in real calls.
// run spreads the speaker's clock over the runs.
func (c Call) simulate(run float64, runs int) ([]Direction, error) {
	io, err := strconv.ParseFloat(c.Config.Args["io"], 64)
	if err != nil {
		return nil, err
	}
	n := math.Round(c.Config.Ptime * 48)
	phase := io / 48 * run / float64(runs)
	first := int(c.Seed) * 97 * rate / 10
	total := c.Seconds * rate
	weather := c.Profile.Weather(c.Seed*2, c.Seconds+1)

	var d Direction
	var arrivals strings.Builder
	var framing, net []float64
	last := 0.0
	for k := 0; (k+1)*int(n) <= total; k++ {
		spoken := float64(k) * n / 48
		ready := math.Ceil(float64(k+1)*n/io) * io / 48
		slot := int(spoken / slotMs)
		d.Packets++
		if weather.lost[slot] {
			d.Lost++
			fmt.Fprintln(&arrivals, -1)
			continue
		}
		last = max(last, ready+0.1+c.Profile.Base+weather.extra[slot])
		framing, net = append(framing, ready-spoken), append(net, last-ready-0.1)
		fmt.Fprintf(&arrivals, "%.3f\n", last)
	}
	dir := filepath.Join("out", "sim_"+filepath.Base(c.dir()))
	os.MkdirAll(dir, 0o755)
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "arrivals"), filepath.Join(dir, "heard.s16")
	if err := os.WriteFile(in, []byte(arrivals.String()), 0o644); err != nil {
		return nil, err
	}
	_, trial, _ := strings.Cut(strings.TrimSuffix(c.Config.Args["trials"], "/"), "Sotto-Player/")
	_, bitrate, _ := strings.Cut(c.Config.Args["fmtp"], "maxaveragebitrate=")
	if bitrate == "" {
		bitrate = "32000" // what WebRTC picks
	}
	cmd := exec.Command(simBin, "signal/speech.s16", fmt.Sprint(first), fmt.Sprint(total), fmt.Sprint(n),
		bitrate, fmt.Sprint(io), fmt.Sprint(phase), trial, in, out)
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("sim: %w", err)
	}
	var said struct{ Concealed, Stretched, Buffer, Bytes float64 }
	if err := json.Unmarshal(b, &said); err != nil {
		return nil, err
	}
	heard, err := readS16(out)
	if err != nil {
		return nil, err
	}
	wav, err := readS16("signal/speech.s16")
	if err != nil {
		return nil, err
	}
	mouth := make([]float32, len(heard))
	for i := range mouth {
		mouth[i] = wav[(first+i)%len(wav)]
	}
	from, to := warmup*rate, len(heard)-rate/2
	h := track(mouth, heard, from, to, 0, 600*rate/1000)
	var early []float64
	for _, w := range track(mouth, heard, rate/4, 3*rate, 0, 600*rate/1000) {
		early = append(early, w.Lag*1000/rate+phase)
	}
	d.Early = quantile(early, .5)
	for _, w := range h {
		d.Delay = append(d.Delay, w.Lag*1000/rate+phase)
		d.At = append(d.At, float64(w.At)/rate)
		d.Match += w.Match / float64(len(h))
	}
	d.Found = 1
	d.Stoi = stoi(alignTo(mouth, h, from, to), heard[from:to])
	if err := d.cut(filepath.Base(dir), mouth, heard, h); err != nil {
		return nil, err
	}
	d.Concealed, d.Stretched = said.Concealed, said.Stretched
	d.Kbps = (said.Bytes + 58) * 8 / c.Config.Ptime
	s := Split{Framing: mean(framing), Look: c.Config.Look, Send: 0.1, Net: mean(net), Buffer: said.Buffer, Total: mean(d.Delay)}
	s.Rest = s.Total - s.Framing - s.Look - s.Send - s.Net - s.Buffer
	d.Split = s
	return []Direction{d}, nil
}
