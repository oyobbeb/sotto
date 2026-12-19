package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"strings"
)

// Restart is one direction of a call that gets new credentials and new addresses while it runs.
type Restart struct {
	What          string
	Gap           float64 // the longest time without a packet around it, ms. Packets come every 5 ms
	Lost          int     // packets that never came
	Guessed       float64 // made-up sound from a second before to 3 s after, ms
	GuessedBefore float64 // the same in as many seconds before that
	Before, After float64 // median delay, ms: until then, and from 2 s after it on
	Back          float64 // s until the delay is within 5 ms of before, or -1
}

const restartAt = 10

// restart gives calls new credentials in the middle. With the old line still there, as for a call that goes on longer than
// planned. With the old line gone at that moment, as when a phone leaves its Wi-Fi. And the same with a client that always
// checks its addresses as often as it does at the start.
func restart() error {
	var all []Restart
	for r := range 5 {
		for j, s := range []Config{
			with(ours, "old line stays", "sotto", 5),
			with(ours, "old line gone", "sotto", 5, "cut=1"),
			with(ours, "old line gone, checks every 48 ms", "sotto", 5, "cut=1", "check_ms=48"),
		} {
			s.Args["restart_at"] = fmt.Sprint(restartAt)
			call := Call{Config: s, Seed: uint64(r + 1), Profile: Profile{Name: "restart", Turn: true}, PhaseMs: float64(r) + 0.5, Seconds: 15}
			for round := range 2 {
				for _, side := range []string{"A", "B"} {
					c, err := issue(http.DefaultClient, fmt.Sprintf("bench-restart-%d%d%s%d", j, r+1, strings.ToLower(side), round+1), 60)
					if err != nil {
						return err
					}
					call.env = append(call.env, c.lend(side, round+1)...)
				}
			}
			got, err := restarted(call)
			if err != nil {
				return err
			}
			for _, x := range got {
				fmt.Printf("%-34s gap %6.1f ms, lost %3d, guessed %4.0f ms (%.0f before), delay %5.1f then %5.1f, back after %.2f s\n",
					x.What, x.Gap, x.Lost, x.Guessed, x.GuessedBefore, x.Before, x.After, x.Back)
			}
			all = append(all, got...)
		}
	}
	b, _ := json.MarshalIndent(all, "", " ")
	return os.WriteFile("results/restart.json", b, 0o644)
}

func restarted(c Call) (out []Restart, err error) {
	if err = c.record(); err != nil {
		return nil, err
	}
	m, list, err := readTurn(c.dir())
	if err != nil {
		return nil, err
	}
	if os.Getenv("DBG") != "" {
		show(m, list)
	}
	dirs, err := c.analyze(c.dir())
	if err != nil {
		return nil, err
	}
	logs := overTurn(list, uint32(num(m.Stats[len(m.Stats)-1].A["outbound-rtp"]["ssrc"])))
	at := m.T0 + restartAt*1e9
	for i, d := range dirs {
		x := Restart{What: c.Config.Name}
		last := int64(0)
		for _, k := range logs[i] {
			if k.In < at-1e9 || k.In > at+4e9 {
				continue
			}
			if k.Lost {
				x.Lost++
				continue
			}
			if last > 0 {
				x.Gap = math.Max(x.Gap, float64(k.Out-last)/1e6)
			}
			last = max(last, k.Out)
		}
		made := func(from, to float64) float64 {
			var first, then float64
			for _, s := range m.Stats {
				n := num([]statSet{s.B, s.A}[i]["inbound-rtp"]["concealedSamples"]) * 1000 / rate
				if s.T <= from {
					first = n
				}
				if s.T <= to {
					then = n
				}
			}
			return then - first
		}
		x.Guessed, x.GuessedBefore = made(restartAt-1, restartAt+3), made(restartAt-5, restartAt-1)
		x.Before, x.After = d.around(warmup, restartAt), d.around(restartAt+2, 15)
		x.Back = backAfter(d.At, d.Delay, x.Before, restartAt)
		out = append(out, x)
	}
	return out, nil
}
