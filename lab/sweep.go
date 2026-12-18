package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// Row is one config on one network, all runs together.
type Row struct {
	Config, Profile string
	Runs            int // directions, two per call
	Thrown          int // calls repeated because this Mac stalled
	Median, P95     float64
	Lo, Hi          float64 // lowest and highest median of a single direction
	Early           float64 // median over the first 3 s of a call
	Concealed       float64
	Stretched       float64
	Target          float64
	Stoi            float64
	StoiLo          float64
	Kbps            float64
	Match           float64
	Found           float64
	Split           Split
}

type job struct {
	config  Config
	profile Profile
}

func sweep(name string, jobs []job, calls, seconds, parallel int) ([]Row, error) {
	type result struct {
		dirs   []Direction
		thrown int
		err    error
	}
	for _, j := range jobs {
		if b := j.config.Build; b != "" {
			if err := patch(b); err != nil {
				return nil, err
			}
		}
	}
	res := make([][]result, len(jobs))
	slots := make(chan int, parallel)
	for i := range parallel {
		slots <- i
	}
	var wg sync.WaitGroup
	start := time.Now()
	for r := range calls { // all jobs once, then all again: a slow minute on this Mac hits everyone
		for j, jb := range jobs {
			if r == 0 {
				res[j] = make([]result, calls)
			}
			slot := <-slots
			wg.Go(func() {
				defer func() { slots <- slot }()
				// Microphone and speaker clocks of two phones sit anywhere against each other. Spread the runs evenly.
				c := Call{Config: jb.config, Profile: jb.profile, Seed: uint64(r + 1), Seconds: seconds,
					PhaseMs: 5 * (float64(r) + 0.5) / float64(calls)}
				x := &res[j][r]
				for {
					x.dirs, x.err = c.run()
					bad := x.err != nil || slices.ContainsFunc(x.dirs, jb.config.disturbed)
					if !bad || x.thrown == 4 {
						if bad && x.err == nil {
							x.err = fmt.Errorf("%s on %s: this Mac stalled in 5 tries", jb.config.Name, jb.profile.Name)
						}
						return
					}
					x.thrown++
					if os.Getenv("DBG") != "" {
						for _, d := range x.dirs {
							fmt.Fprintf(os.Stderr, "redo %s/%s: send %.1f link %.1f ticks %.1f\n", jb.config.Name, jb.profile.Name, d.SendMax, d.LinkLate, d.DevLate)
						}
					}
				}
			})
			time.Sleep(200 * time.Millisecond) // start apart, so calls do not do the same thing at the same moment
		}
	}
	wg.Wait()
	var rows []Row
	for j, jb := range jobs {
		row := Row{Config: jb.config.Name, Profile: jb.profile.Name, StoiLo: 1}
		var all, med []float64
		for _, x := range res[j] {
			row.Thrown += x.thrown
			if x.err != nil {
				fmt.Fprintln(os.Stderr, "left out:", x.err)
				continue
			}
			for _, d := range x.dirs {
				row.Runs++
				all = append(all, d.Delay...)
				med = append(med, quantile(d.Delay, .5))
				row.Early += d.Early
				row.Concealed += d.Concealed
				row.Stretched += d.Stretched
				row.Target += d.Target
				row.Stoi += d.Stoi
				row.StoiLo = min(row.StoiLo, d.Stoi)
				row.Kbps += d.Kbps
				row.Match += d.Match
				row.Found += d.Found
				for k, p := range row.Split.parts() {
					*p += *d.Split.parts()[k]
				}
			}
		}
		if row.Runs == 0 {
			continue
		}
		n := float64(row.Runs)
		for _, p := range append(row.Split.parts(), &row.Early, &row.Concealed, &row.Stretched, &row.Target, &row.Stoi, &row.Kbps, &row.Match, &row.Found) {
			*p /= n
		}
		row.Median, row.P95 = quantile(all, .5), quantile(all, .95)
		row.Lo, row.Hi = slices.Min(med), slices.Max(med)
		rows = append(rows, row)
	}
	os.MkdirAll("results", 0o755)
	b, _ := json.MarshalIndent(rows, "", " ")
	if err := os.WriteFile("results/"+name+".json", b, 0o644); err != nil {
		return nil, err
	}
	text := table(rows) + fmt.Sprintf("\n%d calls of %d s per row, both directions measured. %s, took %s.\n", calls, seconds,
		start.Format("2006-01-02 15:04"), time.Since(start).Round(time.Second))
	fmt.Print(text)
	return rows, os.WriteFile("results/"+name+".md", []byte(text), 0o644)
}

func (s *Split) parts() []*float64 {
	return []*float64{&s.Framing, &s.Look, &s.Send, &s.Net, &s.Buffer, &s.Rest, &s.Total}
}

func table(rows []Row) string {
	var b strings.Builder
	b.WriteString("| network | setting | median ms | p95 ms | single runs | first 3 s | concealed % | stretched % | STOI (worst) | wire kbps | frame | codec | send | network | buffer | not explained | mean | target | redone |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, r := range rows {
		s := r.Split
		fmt.Fprintf(&b, "| %s | %s | **%.1f** | %.1f | %.0f to %.0f | %.0f | %.2f | %.2f | %.3f (%.3f) | %.0f | %.1f | %.1f | %.1f | %.1f | %.1f | %.1f | %.1f | %.0f | %d |\n",
			r.Profile, r.Config, r.Median, r.P95, r.Lo, r.Hi, r.Early, 100*r.Concealed, 100*r.Stretched, r.Stoi, r.StoiLo, r.Kbps,
			s.Framing, s.Look, s.Send, s.Net, s.Buffer, s.Rest, s.Total, r.Target, r.Thrown)
		if math.Abs(r.Found-1) > 0.05 {
			fmt.Fprintf(&b, "| | ^ delay found in only %.0f%% of speech | | | | | | | | | | | | | | | | | |\n", 100*r.Found)
		}
	}
	return b.String()
}
