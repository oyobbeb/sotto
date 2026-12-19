package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// What becomes of a call when its credential ends or changes.

// Ending is one call that outlives its credentials. Seconds count from the moment the credential of side a ended, or from the
// start of the call if that did not happen.
type Ending struct {
	What      string
	Names     [2]string
	Connected float64 // when both sides were connected
	Began     float64
	Ends      [2]float64 // when the credential of each side ended. The same as Began if it did not
	Packets   [2]float64 // when the last packet got to b, and to a
	Gap       [2]float64 // the longest time without a packet before that, ms
	Over      float64    // when the call was hung up
	States    []Moment   // what the two clients said
	Server    []Moment   // what the server said to their requests: how long it grants, or why not
}

type Moment struct {
	At         float64
	Side, What string
}

const outlive = 400 // s. A client renews its permission after 240

// endings runs calls with credentials good for 60 s, calls whose credentials are revoked, and some that nobody disturbs. They
// run at the same time, 5 s apart: seconds are asked for here, not milliseconds.
func endings() error {
	type plan struct {
		what   string
		ttl    int
		revoke string // whose
		after  time.Duration
	}
	runsOut, control := plan{"runs out", 60, "", 0}, plan{"good all the time", 1800, "", 0}
	early, late := plan{"revoked early", 1800, "ab", 30 * time.Second}, plan{"revoked late", 1800, "ab", 120 * time.Second}
	half := plan{"revoked on one side", 1800, "a", 30 * time.Second}
	plans := []plan{runsOut, early, late, control, runsOut, early, late, half, runsOut, early, late, control, half}
	all, errs := make([]Ending, len(plans)), make([]error, len(plans))
	var wg sync.WaitGroup
	for i, p := range plans {
		wg.Go(func() {
			name := fmt.Sprintf("bench-ending-%02d", i+1)
			all[i], errs[i] = ending(with(ours, name, "sotto", 5, "may_fail=1"), p.what, p.ttl, p.revoke, p.after)
		})
		time.Sleep(5 * time.Second)
	}
	wg.Wait()
	for i, e := range all {
		if errs[i] != nil {
			fmt.Fprintln(os.Stderr, "left out:", errs[i])
			continue
		}
		fmt.Printf("%s, %s and %s: began at %.1f s, connected at %.1f, ended at %.2f and %.2f, last packet %.2f and %.2f, longest gap %.0f and %.0f ms, over at %.1f\n",
			e.What, e.Names[0], e.Names[1], e.Began, e.Connected, e.Ends[0], e.Ends[1], e.Packets[0], e.Packets[1], e.Gap[0], e.Gap[1], e.Over)
		for _, l := range [][]Moment{e.States, e.Server} {
			for _, m := range l {
				fmt.Printf("  %8.2f  %s  %s\n", m.At, m.Side, m.What)
			}
		}
	}
	b, _ := json.MarshalIndent(all, "", " ")
	return os.WriteFile("results/endings.json", b, 0o644)
}

func ending(c Config, what string, ttl int, revoke string, after time.Duration) (e Ending, err error) {
	call := Call{Config: c, Profile: Profile{Name: "ending", Turn: true}, Seconds: outlive}
	var cred [2]credential
	var ends [2]int64
	for i, side := range []string{"a", "b"} {
		if cred[i], err = issue(http.DefaultClient, c.Name+side, ttl); err != nil {
			return e, err
		}
		call.env = append(call.env, cred[i].lend(strings.ToUpper(side), 1)...)
		ends[i] = (cred[i].Asked+cred[i].Issued)/2 + int64(ttl)*1e9
		e.Names[i] = cred[i].Name
	}
	revoked := make(chan error, 1)
	go func() {
		var err error
		if revoke != "" {
			time.Sleep(after)
		}
		for i, side := range []string{"a", "b"} {
			if strings.Contains(revoke, side) && err == nil {
				err = cred[i].revoke()
				ends[i] = nowNs()
			}
		}
		revoked <- err
	}()
	m, list, _, err := overRelay(call)
	if err != nil {
		return e, err
	}
	for i, side := range []string{"a", "b"} {
		if ttl > 60 && !strings.Contains(revoke, side) {
			ends[i] = m.Events[0].Ns
		}
	}
	if err = <-revoked; err != nil {
		return e, err
	}
	e.What = what
	for i, side := range []string{"a", "b"} {
		if ttl > 60 && !strings.Contains(revoke, side) { // nothing that still works is left behind
			if err = cred[i].revoke(); err != nil {
				return e, err
			}
		}
	}
	e.read(m, list, ends)
	return e, nil
}

func (e *Ending) read(m meta, list []passed, ends [2]int64) {
	at := func(ns int64) float64 { return float64(ns-ends[0]) / 1e9 }
	side, connected := sides(m, list), 0
	for _, x := range m.Events {
		switch x.What {
		case "begin", "offer", "answer", "candidate":
			continue
		case "connected":
			if connected++; connected <= 2 {
				e.Connected = at(x.Ns)
			}
		}
		e.States = append(e.States, Moment{at(x.Ns), x.Side, x.What})
	}
	var last [2]int64 // by the side that listens
	for _, p := range list {
		s := side[p.Thread]
		if _, _, ok := p.rtp(); ok && p.In == 1 {
			to := 1 - s // b first, as the sound of a
			if last[to] > 0 {
				e.Gap[to] = math.Max(e.Gap[to], float64(p.Ns-last[to])/1e6)
			}
			last[to] = p.Ns
		}
		if p.In == 0 || p.Type < answered || p.Type&^refused == 1 {
			continue
		}
		text := p.kind()
		switch {
		case p.Refused > 0:
			text += fmt.Sprint(" refused, ", p.Refused)
		case p.Lifetime > 0:
			text += fmt.Sprint(" granted for ", p.Lifetime, " s")
		default:
			text += " ok"
		}
		if n := len(e.Server); n > 0 && e.Server[n-1].What == text && e.Server[n-1].Side == "ab"[s:s+1] {
			continue // one for each address of the other side
		}
		e.Server = append(e.Server, Moment{at(p.Ns), "ab"[s : s+1], text})
	}
	for i := range 2 {
		e.Ends[i], e.Packets[i] = at(ends[i]), at(last[i])
	}
	e.Began = at(m.Events[0].Ns)
	e.Over = at(m.T0 + int64(m.Seconds*1e9))
}
