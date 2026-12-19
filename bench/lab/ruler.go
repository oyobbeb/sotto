package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// ruler checks the measuring tool against delays that are known beforehand. No WebRTC runs here.
func ruler() error {
	type check struct {
		call Call
		want func(phase float64) float64
		say  string
	}
	var checks []check
	for i, n := range []int{480, 1111, 2400, 9600} {
		checks = append(checks, check{
			Call{Config: Config{Name: "queue"}, Seed: uint64(n), Direct: n, PhaseMs: []float64{0.5, 2.5, 4, 7.3}[i], Seconds: 13},
			func(phase float64) float64 { return 10 + float64(n)/48 + phase },
			fmt.Sprintf("queue of %d samples", n)})
	}
	for _, ms := range []float64{0, 10, 17, 20, 40, 100} {
		// The speakers tick 0.3 ms before a packet is due, so one that comes up to 4.7 ms late still makes the next tick.
		phase := math.Mod(ms+4.7, 5)
		checks = append(checks, check{
			Call{Config: Config{Name: "pcm", Ptime: 10}, Profile: Profile{Name: fmt.Sprint("net", ms), Base: ms}, Pcm: true, PhaseMs: phase, Seconds: 13},
			// One block of framing, then the first speaker tick after the packet is in.
			func(phase float64) float64 { return 10 + phase + 10*math.Ceil((ms+0.05-phase)/10) },
			fmt.Sprintf("relay adds %.0f ms", ms)})
	}
	out := make([][]Direction, len(checks))
	errs := make([]error, len(checks))
	var wg sync.WaitGroup
	for i, c := range checks {
		wg.Go(func() {
			for range 5 { // a later packet than that really does add 10 ms, but says nothing about the ruler
				out[i], errs[i] = c.call.run()
				if !slices.ContainsFunc(out[i], func(d Direction) bool { return d.DevLate > 4 || d.LinkLate > 4 }) {
					return
				}
			}
		})
	}
	wg.Wait()
	worst := 0.0
	for i, c := range checks {
		if errs[i] != nil {
			return errs[i]
		}
		for k, d := range out[i] {
			phase := c.call.PhaseMs
			if k == 1 { // A is listening, its speaker runs half a tick away from B's
				phase = math.Mod(phase+5, 10)
			}
			want, lo, hi := c.want(phase), quantile(d.Delay, 0), quantile(d.Delay, 1)
			worst = max(worst, math.Abs(lo-want), math.Abs(hi-want))
			fmt.Printf("%-24s want %8.3f  got %8.3f  range %8.3f to %8.3f  in %d windows, worst host lateness %.1f ms\n", c.say, want, quantile(d.Delay, .5), lo, hi, len(d.Delay), max(d.DevLate, d.LinkLate))
		}
	}
	fmt.Printf("worst error of any window: %.3f ms\n", worst)
	if worst > 0.1 {
		return fmt.Errorf("the ruler is off by more than 0.1 ms")
	}
	return firstSoundRuler()
}

// firstSoundRuler checks the clock that stops a connect: a tone behind a known number of silent samples.
func firstSoundRuler() error {
	wav, err := tone()
	if err != nil {
		return err
	}
	for _, n := range []int{480, 1111, 9600} {
		c := Call{Config: Config{Name: "first", Args: map[string]string{"wav": wav}}, Seed: uint64(n), Direct: n, PhaseMs: 2.5, Seconds: 2}
		if err := c.record(); err != nil {
			return err
		}
		m, err := readMeta(c.dir())
		if err != nil {
			return err
		}
		for i, ear := range []sideMeta{m.A, m.B} {
			heard, err := readS16(filepath.Join(c.dir(), "heard_by_"+"ab"[i:i+1]+".s16"))
			if err != nil {
				return err
			}
			want := float64(n+1) / 48 // the tone itself starts at 0
			got := float64(firstSound(heard, m.T0, ear, 0)-m.T0-ear.PlayPhaseNs) / 1e6
			fmt.Printf("first sound behind %4d silent samples: want %8.3f  got %8.3f\n", n, want, got)
			if math.Abs(got-want) > 0.1 {
				return fmt.Errorf("the first sound is off by more than 0.1 ms")
			}
		}
		os.RemoveAll(c.dir())
	}
	return nil
}
