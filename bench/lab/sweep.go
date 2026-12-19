package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"runtime"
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
	Speech, Audio   float64      // listening quality, see score.go
	SpeechLo        float64      // the worst single piece
	Each            [][2]float64 // mean delay and concealed share of each direction
	Before, After   float64      // networks with one event: delay before it, and 2 to 4 s after
	Back            []float64    // and how long after it the delay is normal again, s. For each direction, -1 if never
	Lost            float64      // s of made-up sound in the whole call
	Dropped         float64      // share of packets that never arrived
	Kbps            float64
	Match           float64
	Found           float64
	Split           Split
}

type result struct {
	dirs   []Direction
	thrown int
	err    error
}

type job struct {
	config  Config
	profile Profile
}

func sweep(name string, jobs []job, calls, seconds, parallel int) ([]Row, error) {
	res := make([][]result, len(jobs))
	slots := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	start := time.Now()
	for r := range calls { // all jobs once, then all again: a slow minute on this Mac hits everyone
		for j, jb := range jobs {
			if r == 0 {
				res[j] = make([]result, calls)
			}
			x := &res[j][r]
			// Microphone and speaker clocks of two phones sit anywhere against each other. Spread the runs evenly.
			c := Call{Config: jb.config, Profile: jb.profile, Seed: uint64(r + 1), Seconds: seconds,
				PhaseMs: 5 * (float64(r) + 0.5) / float64(calls)}
			slots <- struct{}{}
			wg.Go(func() {
				for {
					x.err = c.record()
					<-slots
					if x.err == nil {
						x.dirs, x.err = c.analyze(c.dir())
					}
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
					slots <- struct{}{}
				}
			})
			time.Sleep(200 * time.Millisecond) // start apart, so calls do not do the same thing at the same moment
		}
	}
	wg.Wait()
	return report(name, jobs, res, fmt.Sprintf("%d calls of %d s per row, both directions measured.", calls, seconds), start)
}

// simulated is sweep without real time, see sim.go.
func simulated(name string, jobs []job, calls, seconds int) ([]Row, error) {
	res := make([][]result, len(jobs))
	slots := make(chan struct{}, max(1, runtime.NumCPU()/2)) // the Mac stays usable
	var wg sync.WaitGroup
	start := time.Now()
	for j, jb := range jobs {
		res[j] = make([]result, calls)
		for r := range calls {
			slots <- struct{}{}
			wg.Go(func() {
				x := &res[j][r]
				x.dirs, x.err = Call{Config: jb.config, Profile: jb.profile, Seed: uint64(r + 1), Seconds: seconds}.simulate(float64(r)+0.5, calls)
				<-slots
			})
		}
	}
	wg.Wait()
	return report(name, jobs, res, fmt.Sprintf("Offline: %d times %d s per row, one direction.", calls, seconds), start)
}

func report(name string, jobs []job, res [][]result, what string, start time.Time) ([]Row, error) {
	var dirs []*Direction
	for j := range res {
		for r := range res[j] {
			for i := range res[j][r].dirs {
				dirs = append(dirs, &res[j][r].dirs[i])
			}
		}
	}
	if err := score(dirs); err != nil {
		return nil, err
	}
	var rows []Row
	for j, jb := range jobs {
		row := Row{Config: jb.config.Name, Profile: jb.profile.Name, StoiLo: 1, SpeechLo: 5}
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
				if at := jb.profile.At / 1000; at > 0 {
					end := d.Began + at + jb.profile.Stall/1000 // the line counts from the first packet, the sound from the start of the call
					if jb.profile.Stop > 0 {
						end = 1 + at + jb.profile.Stop/1000
					}
					before := d.around(warmup, at)
					row.Before += before
					row.After += d.around(end+2, end+4)
					row.Back = append(row.Back, backAfter(d.At, d.Delay, before, end))
					row.Lost += d.Concealed * (d.At[len(d.At)-1] - d.At[0])
				}
				row.Speech += mean(d.Speech)
				row.Audio += mean(d.Audio)
				row.SpeechLo = min(row.SpeechLo, quantile(append([]float64{5}, d.Speech...), 0))
				row.Each = append(row.Each, [2]float64{mean(d.Delay), d.Concealed})
				row.StoiLo = min(row.StoiLo, d.Stoi)
				row.Kbps += d.Kbps
				row.Dropped += float64(d.Lost) / float64(max(d.Packets, 1))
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
		for _, p := range append(row.Split.parts(), &row.Early, &row.Concealed, &row.Stretched, &row.Target, &row.Stoi, &row.Before, &row.After, &row.Lost, &row.Dropped, &row.Speech, &row.Audio, &row.Kbps, &row.Match, &row.Found) {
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
	text := table(rows) + fmt.Sprintf("\n%s %s, took %s.\n", what, start.Format("2006-01-02 15:04"), time.Since(start).Round(time.Second))
	fmt.Print(text)
	return rows, os.WriteFile("results/"+name+".md", []byte(text), 0o644)
}

// around is the median delay from one second of the call to another.
func (d Direction) around(from, to float64) float64 {
	var in []float64
	for i, at := range d.At {
		if at >= from && at < to {
			in = append(in, d.Delay[i])
		}
	}
	return quantile(in, .5)
}

func (s *Split) parts() []*float64 {
	return []*float64{&s.Framing, &s.Look, &s.Send, &s.Net, &s.Buffer, &s.Rest, &s.Total}
}

func table(rows []Row) string {
	var b strings.Builder
	b.WriteString("| network | setting | median ms | p95 ms | single runs | first 3 s | concealed % | packets lost % | stretched % | STOI (worst) | listening, speech (worst) | listening, all | wire kbps | frame | codec | send | network | buffer | not explained | mean | target | redone |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, r := range rows {
		s := r.Split
		heard := "not asked | "
		if r.Speech > 0 {
			heard = fmt.Sprintf("%.2f (%.2f) | %.2f", r.Speech, r.SpeechLo, r.Audio)
		}
		fmt.Fprintf(&b, "| %s | %s | **%.1f** | %.1f | %.0f to %.0f | %.0f | %.2f | %.2f | %.2f | %.3f (%.3f) | %s | %.0f | %.1f | %.1f | %.1f | %.1f | %.1f | %.1f | %.1f | %.0f | %d |\n",
			r.Profile, r.Config, r.Median, r.P95, r.Lo, r.Hi, r.Early, 100*r.Concealed, 100*r.Dropped, 100*r.Stretched, r.Stoi, r.StoiLo, heard, r.Kbps,
			s.Framing, s.Look, s.Send, s.Net, s.Buffer, s.Rest, s.Total, r.Target, r.Thrown)
		if math.Abs(r.Found-1) > 0.05 {
			fmt.Fprintf(&b, "| | ^ delay found in only %.0f%% of speech | | | | | | | | | | | | | | | | | | | | |\n", 100*r.Found)
		}
	}
	return b.String()
}
