package main

import (
	"math/rand/v2"
	"reflect"
	"testing"
)

func TestSameSeedSameNetwork(t *testing.T) {
	for _, p := range profiles {
		a, b := p.Weather(7, 30), p.Weather(7, 30)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%s: two runs of one seed differ", p.Name)
		}
		if p.Loss > 0 && reflect.DeepEqual(a.lost, p.Weather(8, 30).lost) {
			t.Errorf("%s: two seeds give the same losses", p.Name)
		}
	}
}

func TestPacketsOverTurn(t *testing.T) {
	const a, b = 7, 9
	p := func(in int32, ssrc, seq byte, ns, waited int64) passed {
		return passed{Ns: ns, Waited: waited, Size: 50, In: in, Start: [16]byte{0x80, 111, 2: 0, 3: seq, 7: 240, 11: ssrc}}
	}
	control := p(0, a, 4, 1, 0)
	control.Start[1] = 200
	logs := overTurn([]passed{
		p(1, a, 1, 105, 5), // WebRTC had it before the sender's side got to write it down
		p(0, a, 1, 100, 0), p(0, a, 2, 110, 0), p(0, a, 3, 120, 0), p(0, b, 1, 125, 0), control,
		p(1, a, 3, 130, 0), p(1, a, 3, 170, 0), p(1, b, 1, 140, 0),
	}, a)
	var got [2][][4]int64
	for i, l := range logs {
		for _, k := range l {
			got[i] = append(got[i], [4]int64{int64(k.Seq), k.In, k.Due, k.Out})
			if k.Lost != (k.Out == 0) {
				t.Errorf("packet %d: lost %v, came in at %d", k.Seq, k.Lost, k.Out)
			}
		}
	}
	want := [2][][4]int64{{{1, 100, 100, 105}, {2, 110, 0, 0}, {3, 120, 130, 130}}, {{1, 125, 140, 140}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestConnectSteps(t *testing.T) {
	const ms, ofA, ofB = 1_000_000, 7, 9
	m := meta{T0: 100 * ms, B: sideMeta{PlayPhaseNs: 2 * ms}}
	m.Stats = append(m.Stats, struct {
		T    float64
		A, B statSet
	}{A: statSet{"outbound-rtp": {"ssrc": float64(ofA)}}})
	event := func(at int64, side, what string) {
		m.Events = append(m.Events, struct {
			Ns         int64
			Side, What string
		}{at * ms, side, what})
	}
	event(100, "", "begin")
	event(102, "a", "offer")
	event(103, "b", "answer")
	event(150, "a", "connected")
	event(151, "b", "connected")
	event(300, "", "speak")
	packet := func(at int64, in int32, thread uint64, kind uint16, start ...byte) passed {
		p := passed{Ns: at * ms, In: in, Thread: thread, Type: kind}
		copy(p.Start[:], start)
		return p
	}
	sound := func(ssrc byte) []byte { return []byte{0x80, 111, 0, 1, 0, 0, 0, 0, 0, 0, 0, ssrc} }
	list := []passed{
		packet(110, 0, 2, allocate, 1), packet(111, 0, 1, allocate, 2), // side b asks first, and is still side b
		packet(116, 1, 2, allocate|refused, 1), packet(116, 1, 1, allocate|refused, 2),
		packet(120, 1, 2, allocate|answered, 3), packet(122, 1, 1, allocate|answered, 4),
		packet(130, 1, 1, dataIndication, 1, 1), packet(133, 1, 2, dataIndication, 1, 1),
		packet(155, 0, 1, sendIndication, sound(ofA)...), packet(156, 0, 2, 0, sound(ofB)...),
		packet(160, 1, 2, 0, sound(ofA)...), packet(161, 1, 1, 0, sound(ofB)...),
		packet(180, 1, 2, 0, sound(ofA)...), packet(200, 0, 2, 0, sound(ofB)...),
	}
	var heard [2][]float32
	for i, loud := range [2][2]int{{64, 222}, {63, 221}} { // ms after T0 and the side's phase
		heard[i] = make([]float32, rate)
		for k := loud[0] * rate / 1000; k < 100*rate/1000; k++ {
			heard[i][k] = 0.3
		}
		for k := loud[1] * rate / 1000; k < rate; k++ {
			heard[i][k] = 0.3
		}
	}
	c, err := reach(m, list, heard)
	if err != nil {
		t.Fatal(err)
	}
	want := [len(steps)][2]float64{{2, 3}, {11, 10}, {22, 20}, {30, 33}, {50, 51}, {61, 60}, {64, 65}}
	if c.Reached != want {
		t.Errorf("got %v, want %v", c.Reached, want)
	}
	if want := [2]float64{22, 23}; c.Left != want || c.Trip != 5.5 {
		t.Errorf("left %v, want %v. Trip %v, want 5.5", c.Left, want, c.Trip)
	}
	if want := [2]float64{39, 20}; c.Silent != want {
		t.Errorf("silent %v, want %v", c.Silent, want)
	}
}

func TestStoiRanksDamage(t *testing.T) {
	said, err := readS16("../signal/speech.s16")
	if err != nil {
		t.Skip("run signal/make.sh first: ", err)
	}
	said = said[:10*rate]
	damaged := func(noise float64) []float32 {
		r := rand.New(rand.NewPCG(1, 1))
		out := make([]float32, len(said))
		for i, v := range said {
			out[i] = v + float32(r.NormFloat64()*noise)
		}
		return out
	}
	same, light, heavy := stoi(said, said), stoi(said, damaged(0.02)), stoi(said, damaged(0.2))
	if same < 0.9999 || light >= same || heavy >= light || heavy > 0.8 {
		t.Errorf("untouched %.4f, light noise %.3f, heavy noise %.3f", same, light, heavy)
	}
}

// A Mac counts time from when it was switched on. After a bit more than two days, that many ns times the sample rate no
// longer fit in 64 bits, and the search for the first sound used to start anywhere.
func TestFirstSoundOnAMacThatIsOnForDays(t *testing.T) {
	const t0 = 17 * 24 * 3600 * int64(1e9)
	heard := make([]float32, 1000)
	heard[481] = 0.5
	at := t0 + 481*int64(1e9)/rate
	for _, c := range []struct{ from, want int64 }{{0, at}, {t0, at}, {t0 + 5e6, at}, {t0 + 11e6, 0}} {
		if got := firstSound(heard, t0, sideMeta{}, c.from); got != c.want {
			t.Errorf("from %d: first sound at %d, want %d", c.from, got, c.want)
		}
	}
}
