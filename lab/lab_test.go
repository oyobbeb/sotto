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
