package main

import (
	"encoding/binary"
	"math"
	"math/cmplx"
	"os"
	"slices"
)

const rate = 48000

func readS16(path string) ([]float32, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	x := make([]float32, len(b)/2)
	for i := range x {
		x[i] = float32(int16(binary.LittleEndian.Uint16(b[2*i:]))) / 32768
	}
	return x, nil
}

// resample converts by up/down with a windowed-sinc low-pass, output sample k sits at input time k*down/up.
func resample(x []float32, up, down int) []float32 {
	cut := math.Min(1, float64(up)/float64(down)) * 0.95
	half := int(16 / cut)
	taps := make([][]float32, up) // one filter per fractional position
	for f := range taps {
		t := make([]float32, 2*half+1)
		sum := 0.0
		for i := range t {
			d := float64(i-half) - float64(f)/float64(up)
			v := cut
			if d != 0 {
				v = math.Sin(math.Pi*cut*d) / (math.Pi * d)
			}
			v *= 0.5 + 0.5*math.Cos(math.Pi*d/float64(half+1))
			t[i] = float32(v)
			sum += v
		}
		for i := range t {
			t[i] /= float32(sum)
		}
		taps[f] = t
	}
	y := make([]float32, len(x)*up/down)
	for k := range y {
		c, t := k*down/up, taps[k*down%up]
		var s float32
		for i, w := range t {
			if j := c + i - half; j >= 0 && j < len(x) {
				s += x[j] * w
			}
		}
		y[k] = s
	}
	return y
}

// Heard is the delay found for one short window of what the ear got.
type Heard struct {
	At    int     // centre of the window, sample index in what was heard
	Lag   float64 // how many samples earlier the mouth's copy sits: heard[i] matches said[i-Lag]
	Match float64 // normalised correlation, 1 = same waveform
}

const (
	winLen    = rate * 40 / 1000
	winHop    = rate * 20 / 1000
	coarse    = 6     // first search at 8 kHz
	quiet     = 0.004 // about -48 dBFS RMS: below this nobody is speaking
	minMatch  = 0.6
	jumpPrice = 0.004 // cost of 1 ms of change between neighbouring windows
)

// track finds, for every window with speech in it, which moment of `said` is being heard.
// Voiced speech repeats itself every pitch period, so one window alone can match at several lags. The path with the
// best match and the fewest jumps wins (Viterbi over the five best lags of each window).
func track(said, heard []float32, from, to, minLag, maxLag int) []Heard {
	s8, h8 := resample(said, 1, coarse), resample(heard, 1, coarse)
	w, lo, hi := winLen/coarse, minLag/coarse, maxLag/coarse
	type cand struct {
		lag   int
		match float64
		cost  float64
		prev  int
	}
	var at []int
	var cands [][]cand
	corr := make([]float64, hi-lo+1)
	for m := from; m+winLen < to; m += winHop {
		if rms(heard[m:m+winLen]) < quiet {
			continue
		}
		a := h8[m/coarse : m/coarse+w]
		var ea float64
		for _, v := range a {
			ea += float64(v * v)
		}
		for l := lo; l <= hi; l++ {
			corr[l-lo] = 0
			k := m/coarse - l
			if k < 0 || k+w > len(s8) {
				continue
			}
			b := s8[k : k+w]
			var ab, eb float32
			for i, v := range a {
				ab += v * b[i]
				eb += b[i] * b[i]
			}
			if eb > 0 {
				corr[l-lo] = float64(ab) / math.Sqrt(ea*float64(eb))
			}
		}
		var c []cand
		for i := 1; i < len(corr)-1; i++ {
			if corr[i] > minMatch && corr[i] >= corr[i-1] && corr[i] > corr[i+1] {
				c = append(c, cand{lag: i + lo, match: corr[i]})
			}
		}
		if len(c) == 0 {
			continue
		}
		slices.SortFunc(c, func(x, y cand) int { return cmpDesc(x.match, y.match) })
		c = c[:min(5, len(c))]
		for i := range c {
			c[i].cost = 1 - c[i].match
			if n := len(cands); n > 0 {
				best := math.Inf(1)
				for j, p := range cands[n-1] {
					v := p.cost + jumpPrice*math.Abs(float64(p.lag-c[i].lag))*coarse*1000/rate
					if v < best {
						best, c[i].prev = v, j
					}
				}
				c[i].cost += best
			}
		}
		at, cands = append(at, m), append(cands, c)
	}
	if len(cands) == 0 {
		return nil
	}
	last := cands[len(cands)-1]
	j := 0
	for i := range last {
		if last[i].cost < last[j].cost {
			j = i
		}
	}
	out := make([]Heard, len(cands))
	for n := len(cands) - 1; n >= 0; n-- {
		c := cands[n][j]
		lag, match := refine(said, heard[at[n]:at[n]+winLen], at[n], c.lag*coarse)
		out[n] = Heard{At: at[n] + winLen/2, Lag: lag, Match: match}
		j = c.prev
	}
	return out
}

// refine looks around a coarse lag at the full 48 kHz rate, then between samples.
func refine(said, a []float32, m, lag int) (float64, float64) {
	const r = coarse + 2
	v := make([]float64, 2*r+1)
	for i := range v {
		k := m - lag - (i - r)
		if k < 0 || k+len(a) > len(said) {
			continue
		}
		b := said[k : k+len(a)]
		var ab, ea, eb float64
		for n, x := range a {
			ab += float64(x * b[n])
			ea += float64(x * x)
			eb += float64(b[n] * b[n])
		}
		if ea > 0 && eb > 0 {
			v[i] = ab / math.Sqrt(ea*eb)
		}
	}
	i := 0
	for k := range v {
		if v[k] > v[i] {
			i = k
		}
	}
	frac := 0.0
	if i > 0 && i < len(v)-1 {
		if d := v[i-1] - 2*v[i] + v[i+1]; d != 0 {
			frac = 0.5 * (v[i-1] - v[i+1]) / d
		}
	}
	return float64(lag+i-r) + frac, v[i]
}

// backAfter is how long after `from` the delay is within 5 ms of normal again, in s, or -1 if that does not happen. Now
// and then a window matches one pitch period off, so it asks for three in four windows over the next second and not for all.
func backAfter(at, delay []float64, normal, from float64) float64 {
	near := func(i int) bool { return math.Abs(delay[i]-normal) <= 5 }
	for i := range at {
		if at[i] < from || !near(i) {
			continue
		}
		n, good := 0, 0
		for k := i; k < len(at) && at[k] < at[i]+1; k++ {
			n++
			if near(k) {
				good++
			}
		}
		if 4*good >= 3*n {
			return at[i] - from
		}
	}
	return -1
}

// alignTo rebuilds what the ear should have got: the mouth's signal, moved by the delay found at each moment.
func alignTo(said []float32, h []Heard, from, to int) []float32 {
	out := make([]float32, to-from)
	j := 0
	for i := range out {
		m := from + i
		for j+1 < len(h) && abs(h[j+1].At-m) < abs(h[j].At-m) {
			j++
		}
		if k := m - int(math.Round(h[j].Lag)); k >= 0 && k < len(said) {
			out[i] = said[k]
		}
	}
	return out
}

// stoi is the short-time objective intelligibility measure (Taal et al., 2011): 1 = every word as clear as in the
// original. It compares 15 third-octave bands up to 4.3 kHz, so it says nothing about brightness or beauty.
func stoi(clean, got []float32) float64 {
	const n, hop, bands, seg = 256, 128, 15, 30
	x, y := resample(clean, 5, 24), resample(got, 5, 24)
	win := make([]float64, n)
	for i := range win {
		win[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i+1)/(n+1))
	}
	// Drop frames more than 40 dB under the loudest one, in both signals.
	var keep []int
	var loud float64
	energy := func(i int) (e float64) {
		for k := range n {
			v := float64(x[i+k]) * win[k]
			e += v * v
		}
		return 10 * math.Log10(e+1e-20)
	}
	for i := 0; i+n <= len(x); i += hop {
		loud = math.Max(loud, energy(i)+200)
	}
	for i := 0; i+n <= len(x); i += hop {
		if energy(i)+200 > loud-40 {
			keep = append(keep, i)
		}
	}
	squeeze := func(s []float32) []float64 {
		o := make([]float64, len(keep)*hop+n)
		for k, i := range keep {
			for j := range n {
				o[k*hop+j] += float64(s[i+j]) * win[j]
			}
		}
		return o
	}
	spec := func(s []float64) [][bands]float64 {
		var out [][bands]float64
		buf := make([]complex128, 512)
		for i := 0; i+n <= len(s); i += hop {
			clear(buf)
			for k := range n {
				buf[k] = complex(s[i+k]*win[k], 0)
			}
			fft(buf)
			var b [bands]float64
			for j := range b {
				c := 150 * math.Pow(2, float64(j)/3)
				lo := int(math.Round(c * math.Pow(2, -1.0/6) * 512 / 10000))
				hi := int(math.Round(c * math.Pow(2, 1.0/6) * 512 / 10000))
				for k := lo; k < hi; k++ {
					b[j] += real(buf[k])*real(buf[k]) + imag(buf[k])*imag(buf[k])
				}
				b[j] = math.Sqrt(b[j])
			}
			out = append(out, b)
		}
		return out
	}
	X, Y := spec(squeeze(x)), spec(squeeze(y))
	clip := 1 + math.Pow(10, 15.0/20)
	sum, cnt := 0.0, 0
	for m := seg; m <= len(X); m++ {
		for j := range bands {
			var ex, ey float64
			for k := m - seg; k < m; k++ {
				ex += X[k][j] * X[k][j]
				ey += Y[k][j] * Y[k][j]
			}
			g := math.Sqrt(ex / (ey + 1e-20))
			var a, b [seg]float64
			var ma, mb float64
			for k := range seg {
				a[k] = X[m-seg+k][j]
				b[k] = math.Min(Y[m-seg+k][j]*g, a[k]*clip)
				ma += a[k] / seg
				mb += b[k] / seg
			}
			var ab, aa, bb float64
			for k := range seg {
				ab += (a[k] - ma) * (b[k] - mb)
				aa += (a[k] - ma) * (a[k] - ma)
				bb += (b[k] - mb) * (b[k] - mb)
			}
			sum += ab / (math.Sqrt(aa*bb) + 1e-20)
			cnt++
		}
	}
	return sum / float64(max(cnt, 1))
}

func fft(a []complex128) {
	n := len(a)
	if n == 1 {
		return
	}
	e, o := make([]complex128, n/2), make([]complex128, n/2)
	for i := range e {
		e[i], o[i] = a[2*i], a[2*i+1]
	}
	fft(e)
	fft(o)
	for k := range e {
		t := cmplx.Rect(1, -2*math.Pi*float64(k)/float64(n)) * o[k]
		a[k], a[k+n/2] = e[k]+t, e[k]-t
	}
}

func rms(x []float32) float64 {
	var e float64
	for _, v := range x {
		e += float64(v * v)
	}
	return math.Sqrt(e / float64(len(x)))
}

func abs(a int) int { return max(a, -a) }

func cmpDesc(a, b float64) int {
	if a > b {
		return -1
	}
	if a < b {
		return 1
	}
	return 0
}

// quantile of unsorted data, q in [0,1].
func quantile(v []float64, q float64) float64 {
	if len(v) == 0 {
		return math.NaN()
	}
	s := slices.Sorted(slices.Values(v))
	p := q * float64(len(s)-1)
	i := int(p)
	if i+1 >= len(s) {
		return s[i]
	}
	return s[i] + (p-float64(i))*(s[i+1]-s[i])
}

func mean(v []float64) float64 {
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(max(len(v), 1))
}
