package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"testing"
)

type heardCall struct {
	guessed float64 // s of made-up sound, not counting the first 6 s
	delay   func(from, to float64) float64
	back    func(normal, from, to float64) float64 // how long from `from` until the delay is normal again, s, or -1
	memory  float64                                // the most that the player's process had at one time, MB
}

// listen runs the player alone on the test speech, with 5 ms packets and 2.5 ms blocks. way says how long a packet takes
// that leaves at `ms`, less than 0 if it is lost. ppm is how much slower the speaker's clock runs than the microphone's.
// stop is when the speaker stops and for how long, in ms.
func listen(t *testing.T, seed uint64, seconds int, ppm float64, way func(ms float64) float64, stop ...float64) heardCall {
	return listenTo(t, "../signal/speech.s16", seed, seconds, ppm, way, stop...)
}

// steadyNoise is 30 s of noise with no pause in it, as loud as the speech, so the delay shows at every moment. In speech
// a pause hides the delay until the next word, and where the pauses are differs from one Mac's voices to the next.
// Most of it is low, below 400 Hz: right after a stop the player runs one percent fast for a moment, and high notes drift
// too far inside one window to match then.
func steadyNoise(t *testing.T) string {
	r, low, high := rand.New(rand.NewPCG(1, 1)), 0.0, 0.0
	b := make([]byte, 0, 2*30*rate)
	for range 30 * rate {
		w := r.NormFloat64()
		low += 0.05 * (w - low)   // below about 400 Hz
		high += 0.30 * (w - high) // below about 2.7 kHz
		b = binary.LittleEndian.AppendUint16(b, uint16(int16(13500*(0.8*low+0.2*high))))
	}
	path := filepath.Join(t.TempDir(), "noise.s16")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// listenTo is listen with any sound, 48 kHz and 16 bits.
func listenTo(t *testing.T, sound string, seed uint64, seconds int, ppm float64, way func(ms float64) float64, stop ...float64) heardCall {
	const frame, block = 240, 120
	if _, err := os.Stat("../" + simBin); err != nil {
		t.Skip("run webrtc/build.sh first: ", err)
	}
	dir := t.TempDir()
	in, out := filepath.Join(dir, "arrivals"), filepath.Join(dir, "heard.s16")
	f, _ := os.Create(in)
	r := rand.New(rand.NewPCG(seed, 1))
	last := 0.0
	for k := 0; (k+1)*frame <= seconds*rate; k++ {
		ms := float64(k+1) * frame / 48 * (1 + ppm*1e-6)
		if w := way(ms); w < 0 {
			fmt.Fprintln(f, -1)
		} else {
			last = max(last, ms+w+1.5*r.ExpFloat64())
			fmt.Fprintf(f, "%.3f\n", last)
		}
	}
	f.Close()
	args := []string{sound, "0", fmt.Sprint(seconds * rate), fmt.Sprint(frame), "48000", fmt.Sprint(block),
		"1.2", os.Getenv("TRIAL"), in, out}
	for _, ms := range stop {
		args = append(args, fmt.Sprint(ms))
	}
	sim := exec.Command("../"+simBin, args...)
	b, err := sim.Output()
	var said struct{ Concealed float64 }
	if err == nil {
		err = json.Unmarshal(b, &said)
	}
	if err != nil {
		t.Fatal(err)
	}
	heard, _ := readS16(out)
	wav, _ := readS16(sound)
	spoken := make([]float32, len(heard))
	for i := range spoken {
		spoken[i] = wav[i%len(wav)]
	}
	return heardCall{said.Concealed * float64(seconds-6), func(from, to float64) float64 {
		var lag []float64
		for _, w := range track(spoken, heard, int(from*rate), int(to*rate), 0, 3500*rate/1000) {
			lag = append(lag, w.Lag*1000/rate)
		}
		return quantile(lag, .5)
	}, func(normal, from, to float64) float64 {
		var when, lag []float64
		for _, w := range track(spoken, heard, int(from*rate), int(to*rate), 0, 1700*rate/1000) {
			when, lag = append(when, float64(w.At)/rate), append(lag, w.Lag*1000/rate)
		}
		return backAfter(when, lag, normal, from)
	}, float64(sim.ProcessState.SysUsage().(*syscall.Rusage).Maxrss) / 1e6} // macOS counts in bytes
}

const at = 12000 // ms into the call, when things happen

func quietLine(float64) float64 { return 17 }

// When the way gets longer for good, the gap may last as long as the way got longer, plus 0.2 s to be sure of it.
func TestWayGetsLonger(t *testing.T) {
	steady := listen(t, 1, 26, 0, quietLine).guessed
	for _, x := range []float64{10, 30, 60, 100, 200, 500, 1000, 3000} {
		h := listen(t, 1, 26, 0, func(ms float64) float64 {
			if ms >= at {
				return 17 + x
			}
			return 17
		})
		gap, after := h.guessed-steady, h.delay(22, 25)
		t.Logf("%4.0f ms longer: %.2f s guessed, then %.0f ms", x, gap, after)
		if gap > (x+200)/1000 || !(after > x+17 && after < x+17+20) {
			t.Errorf("out of bounds")
		}
	}
}

// A stall ends with everything at once. Its sound is given up, and the delay must not stay up.
func TestStall(t *testing.T) {
	steady := listen(t, 1, 30, 0, quietLine).guessed
	for _, x := range []float64{40, 100, 300, 500, 1300, 2500, 5000} {
		h := listen(t, 1, 30, 0, func(ms float64) float64 {
			if ms >= at && ms < at+x {
				return 17 + at + x - ms
			}
			return 17
		})
		before, after := h.delay(8, 11), h.delay((at+x)/1000+2, (at+x)/1000+5)
		t.Logf("%4.0f ms stall: %.2f s guessed, delay %.1f ms before and %.1f ms 2 s after", x, h.guessed-steady, before, after)
		if h.guessed-steady > x/1000+0.1 || !(after < before+3) {
			t.Errorf("out of bounds")
		}
	}
}

// Many random lines, because whether the player lands between two packets is chance.
func TestWayGetsShorter(t *testing.T) {
	for _, x := range []float64{30, 130} {
		for seed := range uint64(12) {
			h := listen(t, seed, 22, 0, func(ms float64) float64 {
				if ms >= at {
					return 17
				}
				return 17 + x
			})
			if h.guessed > 0.5 || !(h.delay(19, 21) < 17+20) {
				t.Errorf("%3.0f ms shorter, seed %d: %.2f s guessed, delay %.0f ms, 2 s later %.0f, 7 s later %.0f", x, seed, h.guessed, h.delay(8, 11), h.delay(14, 16), h.delay(19, 21))
			}
		}
	}
}

// As when a phone changes from the earpiece to the speaker: for a moment nobody asks for sound, and packets keep coming in.
// They must not wait in the buffer after that, nor when the speaker starts later than the packets do. On noise, because a
// pause in speech hides the delay. Stops at many moments, because whether the player lands between two packets is chance.
func TestSpeakerStops(t *testing.T) {
	noise := steadyNoise(t)
	steady := listenTo(t, noise, 1, 24, 0, quietLine)
	normal := steady.delay(8, 11)
	for _, c := range []struct{ from, stop float64 }{{0, 100}, {at, 100}, {at, 200}, {at, 300}, {at, 1500}, {at, 2500}} {
		back, guessed := make([]float64, 12), make([]float64, 12)
		slots := make(chan struct{}, max(1, runtime.NumCPU()/2))
		var wg sync.WaitGroup
		for i := range back {
			slots <- struct{}{}
			wg.Go(func() {
				from := c.from
				if from > 0 {
					from += float64(317 * i)
				}
				h := listenTo(t, noise, uint64(i), 24, 0, quietLine, from, c.stop)
				back[i], guessed[i] = h.back(normal, (from+c.stop)/1000, 23), h.guessed-steady.guessed
				<-slots
			})
		}
		wg.Wait()
		t.Logf("%4.0f ms without a speaker from %2.0f s on: delay up for %.2f s, at most %.2f, and at most %.2f s guessed", c.stop, c.from/1000, quantile(back, .5), slices.Max(back), slices.Max(guessed))
		if slices.Min(back) < 0 || slices.Max(back) > 0.2 || slices.Max(guessed) > 0.1 {
			t.Errorf("out of bounds")
		}
	}
}

// A phone can leave the speaker off for minutes, as when a phone call cuts in. What comes in meanwhile is never played, so
// it must not be kept either, and the sound is back as soon as the speaker is.
func TestSpeakerStopsForMinutes(t *testing.T) {
	const seconds, stop = 200, 180_000
	noise := steadyNoise(t)
	steady := listenTo(t, noise, 1, seconds, 0, quietLine)
	h := listenTo(t, noise, 1, seconds, 0, quietLine, at, stop)
	back, kept := h.back(steady.delay(8, 11), (at+stop)/1000, seconds-1), h.memory-steady.memory
	t.Logf("3 min without a speaker: delay up for %.2f s, %.1f MB kept", back, kept)
	if back < 0 || back > 0.2 || kept > 1 {
		t.Errorf("out of bounds")
	}
}

func TestNothingForAWhile(t *testing.T) {
	h := listen(t, 1, 26, 0, func(ms float64) float64 {
		if ms >= at && ms < at+3000 {
			return -1
		}
		return 17
	})
	if h.guessed > 3.3 || !(h.delay(17, 20) < h.delay(8, 11)+3) {
		t.Errorf("%.2f s guessed, then %.0f ms", h.guessed, h.delay(17, 20))
	}
}

// No two sound cards run equally fast.
func TestTwoClocks(t *testing.T) {
	if testing.Short() {
		t.Skip("takes 10 s")
	}
	for _, ppm := range []float64{50, 100, -100} {
		h := listen(t, 1, 600, ppm, quietLine)
		t.Logf("%4.0f ppm, 10 min: %.2f%% guessed", ppm, 100*h.guessed/594)
		if h.guessed/594 > 0.01 {
			t.Errorf("out of bounds")
		}
	}
}
