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
	Started   bool    // whether the call connected at all
	Again     bool    // whether a new call with the same credentials connected right after this one. Not tried if they were still good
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

type endingPlan struct {
	what    string
	ttl     int
	revoke  string        // whose credential
	after   time.Duration // from the start of the call to the revoke
	before  time.Duration // or from a revoke, if there is one, to the start of the call
	seconds int
}

// endings runs calls with credentials good for 60 s, calls whose credentials are revoked, and some that nobody disturbs.
func endings() error {
	const outlive = 400 // s. A client renews its permission after 240
	runsOut := endingPlan{what: "runs out", ttl: 60, seconds: outlive}
	control := endingPlan{what: "good all the time", ttl: 1800, seconds: outlive}
	early := endingPlan{what: "revoked early", ttl: 1800, revoke: "ab", after: 30 * time.Second, seconds: outlive}
	late := endingPlan{what: "revoked late", ttl: 1800, revoke: "ab", after: 120 * time.Second, seconds: outlive}
	half := endingPlan{what: "revoked on one side", ttl: 1800, revoke: "a", after: 30 * time.Second, seconds: outlive}
	return runEndings("ending", []endingPlan{runsOut, early, late, control, runsOut, early, late, half, runsOut, early, late, control, half})
}

// revokes does the same with credentials good for 48 hours, as for calls without a limit: revoked in a call that is old
// already, and revoked before the call even starts. The last ones start with credentials that have run out.
func revokes() error {
	const ttl = 48 * 3600
	at400 := endingPlan{what: "revoked after 400 s", ttl: ttl, revoke: "ab", after: 400 * time.Second, seconds: 1100}
	at700 := endingPlan{what: "revoked after 700 s", ttl: ttl, revoke: "ab", after: 700 * time.Second, seconds: 1400}
	control := endingPlan{what: "good all the time", ttl: ttl, seconds: 1100}
	before := func(s int) endingPlan {
		return endingPlan{what: fmt.Sprintf("revoked %d s before the call", s), ttl: ttl, revoke: "ab", before: time.Duration(s) * time.Second, seconds: 400}
	}
	stale := func(s int) endingPlan {
		return endingPlan{what: fmt.Sprintf("ran out %d s before the call", s), ttl: 60, before: time.Duration(60+s) * time.Second, seconds: 400}
	}
	runsOut := endingPlan{what: "runs out", ttl: 60, seconds: 400}
	return runEndings("revoke", []endingPlan{at400, at700, before(5), control, at400, at700, before(60), at400, at700, before(5), before(300), before(900),
		stale(15), runsOut, stale(300), stale(15), runsOut, stale(300)})
}

// runEndings runs the calls at the same time, 5 s apart: seconds are asked for here, not milliseconds.
func runEndings(name string, plans []endingPlan) error {
	all, errs := make([]Ending, len(plans)), make([]error, len(plans))
	var wg sync.WaitGroup
	for i, p := range plans {
		wg.Go(func() {
			all[i], errs[i] = ending(with(ours, fmt.Sprintf("bench-%s-%02d", name, i+1), "sotto", 5, "may_fail=1"), p)
		})
		time.Sleep(5 * time.Second)
	}
	wg.Wait()
	for i, e := range all {
		if errs[i] != nil {
			fmt.Fprintln(os.Stderr, "left out:", errs[i])
			continue
		}
		if !e.Started {
			fmt.Printf("%s, %s and %s: did not connect\n", e.What, e.Names[0], e.Names[1])
			continue
		}
		fmt.Printf("%s, %s and %s: began at %.1f s, connected at %.1f, ended at %.2f and %.2f, last packet %.2f and %.2f, longest gap %.0f and %.0f ms, over at %.1f, another call with the same: %v\n",
			e.What, e.Names[0], e.Names[1], e.Began, e.Connected, e.Ends[0], e.Ends[1], e.Packets[0], e.Packets[1], e.Gap[0], e.Gap[1], e.Over, e.Again)
		for _, l := range [][]Moment{e.States, e.Server} {
			for _, m := range l {
				fmt.Printf("  %8.2f  %s  %s\n", m.At, m.Side, m.What)
			}
		}
	}
	b, _ := json.MarshalIndent(all, "", " ")
	return os.WriteFile("results/"+name+"s.json", b, 0o644)
}

func ending(c Config, p endingPlan) (e Ending, err error) {
	call := Call{Config: c, Profile: Profile{Name: "ending", Turn: true}, Seconds: p.seconds}
	var cred [2]credential
	var ends [2]int64
	for i, side := range []string{"a", "b"} {
		if cred[i], err = issue(http.DefaultClient, c.Name+side, p.ttl); err != nil {
			return e, err
		}
		call.env = append(call.env, cred[i].lend(strings.ToUpper(side), 1)...)
		ends[i] = (cred[i].Asked+cred[i].Issued)/2 + int64(p.ttl)*1e9
		e.Names[i] = cred[i].Name
	}
	e.What = p.what
	revoked := make(chan error, 1)
	revoke := func() {
		var err error
		if p.revoke != "" {
			time.Sleep(p.after)
		}
		for i, side := range []string{"a", "b"} {
			if strings.Contains(p.revoke, side) && err == nil {
				err = cred[i].revoke()
				ends[i] = nowNs()
			}
		}
		revoked <- err
	}
	if p.before > 0 {
		revoke()
		time.Sleep(p.before)
	} else {
		go revoke()
	}
	m, list, _, failed := overRelay(call)
	if err = <-revoked; err != nil {
		return e, err
	}
	if failed != nil && p.before > 0 {
		fmt.Fprintln(os.Stderr, failed)
		return e, nil
	}
	for i, side := range []string{"a", "b"} {
		if p.ttl > 60 && !strings.Contains(p.revoke, side) { // nothing that still works is left behind
			if err = cred[i].revoke(); err != nil {
				return e, err
			}
			if failed == nil {
				ends[i] = m.Events[0].Ns
			}
		}
	}
	if failed != nil {
		return e, failed
	}
	e.Started = true
	e.read(m, list, ends)
	if p.revoke == "ab" || p.ttl == 60 {
		call.Seconds = 5
		_, _, _, failed = overRelay(call)
		e.Again = failed == nil
	}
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
