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
		return passed{Ns: ns, Waited: waited, Size: 50, In: in, RTP: [16]byte{0x80, 111, 2: 0, 3: seq, 7: 240, 11: ssrc}}
	}
	control := p(0, a, 4, 1, 0)
	control.RTP[1] = 200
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
